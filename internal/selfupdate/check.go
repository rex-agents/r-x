package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/sys"
)

// API is the GitHub API's latest release of rex-agents/r-x. GitHub answers it with the most
// recent release that is neither a draft nor a prerelease.
var API = "https://api.github.com/repos/rex-agents/r-x/releases/latest"

// NoCheckEnv turns automatic update checks off when set to anything but "", 0 or false.
const NoCheckEnv = "RUX_NO_UPDATE_CHECK"

// ChecksDisabled reports whether NoCheckEnv turns update checks off.
func ChecksDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(NoCheckEnv))) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

// Release is the latest release, as the last check found it.
type Release struct {
	Tag       string    `json:"tag,omitempty"`       // such as v0.9.0
	URL       string    `json:"url,omitempty"`       // its release notes page
	Published time.Time `json:"published,omitempty"` // when it was published
	Checked   time.Time `json:"checked,omitempty"`   // when GitHub last answered
}

// ErrRateLimited is GitHub refusing more unauthenticated API calls for now.
var ErrRateLimited = errors.New("GitHub's API rate limit is used up for now")

// Checker asks GitHub for the latest release, at most once per MaxAge, remembering the answer
// (and its ETag, so an unchanged answer doesn't count against the rate limit) in CachePath.
type Checker struct {
	API       string       // default: API
	CachePath string       // the JSON cache file
	UserAgent string       // default: r-x
	Client    *http.Client // default: a client with a 10s timeout
	Now       func() time.Time
}

// checkCache is the cache file.
type checkCache struct {
	Release
	ETag  string    `json:"etag,omitempty"`
	Tried time.Time `json:"tried,omitempty"` // the last attempt, answered or not
	// RetryAfter is when GitHub said to come back, after a rate limit.
	RetryAfter time.Time `json:"retry_after,omitempty"`
	Error      string    `json:"error,omitempty"` // why the last attempt failed
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Checker) load() checkCache {
	var cc checkCache
	if b, err := os.ReadFile(c.CachePath); err == nil {
		_ = json.Unmarshal(b, &cc)
	}
	return cc
}

func (c *Checker) save(cc checkCache) {
	if c.CachePath == "" {
		return
	}
	b, err := json.MarshalIndent(cc, "", "  ")
	if err == nil {
		_ = sys.WritePrivate(c.CachePath, string(b)+"\n")
	}
}

// Cached is the last answer, without asking anyone; its error is why the last attempt failed.
func (c *Checker) Cached() (Release, error) {
	cc := c.load()
	if cc.Error != "" {
		return cc.Release, errors.New(cc.Error)
	}
	return cc.Release, nil
}

// Latest returns the latest release. It asks GitHub unless the last attempt is younger than
// maxAge (0: always ask), and never while a rate limit lasts. When GitHub can't be reached it
// returns the cached release and the error, so a caller offline can carry on quietly.
func (c *Checker) Latest(ctx context.Context, maxAge time.Duration) (Release, error) {
	cc := c.load()
	now := c.now()
	if maxAge > 0 && !cc.Tried.IsZero() && now.Sub(cc.Tried) >= 0 && now.Sub(cc.Tried) < maxAge {
		return c.Cached()
	}
	if now.Before(cc.RetryAfter) {
		return cc.Release, fmt.Errorf("%w; trying again after %s", ErrRateLimited, cc.RetryAfter.Local().Format("15:04"))
	}
	cc.Tried = now
	rel, etag, retry, err := c.fetch(ctx, cc)
	if err != nil {
		cc.Error = err.Error()
		cc.RetryAfter = retry
		c.save(cc)
		return cc.Release, err
	}
	cc.Error, cc.RetryAfter = "", time.Time{}
	if rel != nil { // nil: 304, unchanged
		cc.Release = *rel
		cc.ETag = etag
	}
	cc.Checked = now
	c.save(cc)
	return cc.Release, nil
}

func (c *Checker) fetch(ctx context.Context, cc checkCache) (rel *Release, etag string, retry time.Time, err error) {
	api := c.API
	if api == "" {
		api = API
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", api, nil)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	ua := c.UserAgent
	if ua == "" {
		ua = "r-x"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if cc.ETag != "" && cc.Tag != "" {
		req.Header.Set("If-None-Match", cc.ETag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified:
		return nil, "", time.Time{}, nil
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return nil, "", rateLimitReset(resp.Header, c.now()), ErrRateLimited
	default:
		return nil, "", time.Time{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var body struct {
		TagName     string    `json:"tag_name"`
		HTMLURL     string    `json:"html_url"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return nil, "", time.Time{}, fmt.Errorf("unexpected answer from GitHub: %v", err)
	}
	v, ok := ParseVersion(body.TagName)
	if !ok || body.Draft || body.Prerelease || v.Prerelease() {
		return nil, "", time.Time{}, fmt.Errorf("GitHub's latest release %q isn't a release version", body.TagName)
	}
	// GoReleaser publishes the release, then uploads its files: until checksums.txt and this
	// platform's archive are there, it can't be installed, so it isn't offered yet. The answer
	// isn't kept, nor its ETag, so the next check sees the release again once they are.
	have := map[string]bool{}
	for _, a := range body.Assets {
		have[a.Name] = true
	}
	// A build that checks signatures waits for checksums.txt.sig too: every release after the
	// first signed one has it. (rux update --version TAG --allow-unsigned still installs one
	// without, past this check.)
	if !have["checksums.txt"] || !have[archiveName(body.TagName)] || signed() && !have["checksums.txt.sig"] {
		return nil, "", time.Time{}, nil
	}
	return &Release{Tag: body.TagName, URL: body.HTMLURL, Published: body.PublishedAt}, resp.Header.Get("ETag"), time.Time{}, nil
}

// rateLimitReset is when a rate-limited client may ask again: Retry-After, X-RateLimit-Reset,
// or in an hour.
func rateLimitReset(h http.Header, now time.Time) time.Time {
	if s, err := strconv.Atoi(h.Get("Retry-After")); err == nil && s > 0 {
		return now.Add(time.Duration(s) * time.Second)
	}
	if s, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && s > 0 {
		if t := time.Unix(s, 0); t.After(now) {
			return t
		}
	}
	return now.Add(time.Hour)
}

// Status is what an authority knows about updates for the binaries it runs.
type Status struct {
	Current   string    // the running version
	Latest    string    // the latest release, "" before a successful check
	Available bool      // Latest is newer than Current
	Method    Method    // how these binaries were installed
	Command   string    // the command that updates them, when Available
	URL       string    // Latest's release notes
	Checked   time.Time // when GitHub last answered
	Error     string    // why the last check failed, if it did
}

// StatusFor combines the running version, its install and the latest release.
func StatusFor(current string, m Method, rel Release, checkErr error) Status {
	st := Status{Current: current, Method: m, Latest: rel.Tag, URL: rel.URL, Checked: rel.Checked}
	if checkErr != nil {
		st.Error = checkErr.Error()
	}
	if m != MethodDev && IsNewer(rel.Tag, current) {
		st.Available = true
		st.Command = UpdateCommand(m)
	}
	if st.URL == "" && rel.Tag != "" {
		st.URL = Releases + "/tag/" + rel.Tag
	}
	return st
}

// DefaultCachePath is where rux keeps the last check, under its data directory.
func DefaultCachePath(dataDir string) string { return filepath.Join(dataDir, "release-check.json") }
