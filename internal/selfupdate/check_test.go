package selfupdate

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeGitHub serves /repos/rex-agents/r-x/releases/latest with an ETag.
type fakeGitHub struct {
	tag, etag   string
	prerelease  bool
	noSignature bool
	noAssets    bool // published, files not uploaded yet
	rateLimited atomic.Bool
	calls       atomic.Int32
	conditional atomic.Int32 // requests with a matching If-None-Match
	userAgent   atomic.Value
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls.Add(1)
	f.userAgent.Store(r.Header.Get("User-Agent"))
	if f.rateLimited.Load() {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(30*time.Minute).Unix(), 10))
		http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
		return
	}
	if r.Header.Get("If-None-Match") == f.etag {
		f.conditional.Add(1)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("ETag", f.etag)
	pre := "false"
	if f.prerelease {
		pre = "true"
	}
	assets := `[{"name":"checksums.txt"},{"name":"` + archiveName(f.tag) + `"}]`
	if !f.noSignature {
		assets = strings.TrimSuffix(assets, "]") + `,{"name":"checksums.txt.sig"}]`
	}
	if f.noAssets {
		assets = `[]`
	}
	w.Write([]byte(`{"tag_name":"` + f.tag + `","html_url":"https://github.com/rex-agents/r-x/releases/tag/` + f.tag +
		`","draft":false,"prerelease":` + pre + `,"published_at":"2026-11-30T10:00:00Z","assets":` + assets + `}`))
}

func newChecker(t *testing.T, url string) (*Checker, *time.Time) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return &Checker{API: url, CachePath: filepath.Join(t.TempDir(), "release-check.json"), UserAgent: "r-x/v0.9.0",
		Client: &http.Client{Timeout: 2 * time.Second}, Now: func() time.Time { return now }}, &now
}

func TestCheckerETagAndCache(t *testing.T) {
	gh := &fakeGitHub{tag: "v0.10.0", etag: `"abc"`}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	c, now := newChecker(t, srv.URL)
	ctx := context.Background()

	rel, err := c.Latest(ctx, 6*time.Hour)
	if err != nil || rel.Tag != "v0.10.0" || rel.URL == "" || rel.Checked.IsZero() {
		t.Fatalf("first check: %+v, %v", rel, err)
	}
	if ua, _ := gh.userAgent.Load().(string); ua != "r-x/v0.9.0" {
		t.Errorf("User-Agent %q", ua)
	}
	// Within maxAge: from the cache, GitHub isn't asked.
	if rel, err = c.Latest(ctx, 6*time.Hour); err != nil || rel.Tag != "v0.10.0" || gh.calls.Load() != 1 {
		t.Fatalf("cached check: %+v %v, %d calls", rel, err, gh.calls.Load())
	}
	// Later: a conditional request, answered 304, keeps the release and moves Checked on.
	*now = now.Add(7 * time.Hour)
	rel, err = c.Latest(ctx, 6*time.Hour)
	if err != nil || rel.Tag != "v0.10.0" || gh.conditional.Load() != 1 || !rel.Checked.Equal(*now) {
		t.Fatalf("304 check: %+v %v, %d conditional", rel, err, gh.conditional.Load())
	}
	// A new release changes the ETag.
	gh.tag, gh.etag = "v0.11.0", `"def"`
	if rel, err = c.Latest(ctx, 0); err != nil || rel.Tag != "v0.11.0" {
		t.Fatalf("new release: %+v %v", rel, err)
	}
	if cached, err := c.Cached(); err != nil || cached.Tag != "v0.11.0" {
		t.Fatalf("Cached: %+v %v", cached, err)
	}
}

func TestCheckerOffline(t *testing.T) {
	gh := &fakeGitHub{tag: "v0.10.0", etag: `"abc"`}
	srv := httptest.NewServer(gh)
	c, now := newChecker(t, srv.URL)
	if _, err := c.Latest(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	srv.Close() // offline from here
	*now = now.Add(8 * time.Hour)
	start := time.Now()
	rel, err := c.Latest(context.Background(), 6*time.Hour)
	if err == nil {
		t.Fatal("expected an error offline")
	}
	if rel.Tag != "v0.10.0" {
		t.Errorf("offline should keep the cached release, got %+v", rel)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("offline check took %s", time.Since(start))
	}
	// The failed attempt counts, so the next caller within maxAge doesn't retry (or wait).
	if _, err := c.Latest(context.Background(), 6*time.Hour); err == nil {
		t.Error("the cached failure should be reported")
	}
	st := StatusFor("v0.9.0", MethodArchive, rel, err)
	if !st.Available || st.Error == "" || st.Command != "rux update" {
		t.Errorf("status offline: %+v", st)
	}
}

func TestCheckerRateLimited(t *testing.T) {
	gh := &fakeGitHub{tag: "v0.10.0", etag: `"abc"`}
	gh.rateLimited.Store(true)
	srv := httptest.NewServer(gh)
	defer srv.Close()
	c, _ := newChecker(t, srv.URL)
	c.Now = time.Now
	_, err := c.Latest(context.Background(), 0)
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("want rate limit, got %v", err)
	}
	// Until the reset, GitHub isn't asked again, even with maxAge 0.
	gh.rateLimited.Store(false)
	if _, err := c.Latest(context.Background(), 0); !errors.Is(err, ErrRateLimited) || gh.calls.Load() != 1 {
		t.Fatalf("during the limit: %v, %d calls", err, gh.calls.Load())
	}
	// After it: asked again.
	c.Now = func() time.Time { return time.Now().Add(time.Hour) }
	if rel, err := c.Latest(context.Background(), 0); err != nil || rel.Tag != "v0.10.0" {
		t.Fatalf("after the limit: %+v %v", rel, err)
	}
}

func TestCheckerRefusesPrerelease(t *testing.T) {
	srv := httptest.NewServer(&fakeGitHub{tag: "v1.0.0-rc.1", etag: `"x"`, prerelease: true})
	defer srv.Close()
	c, _ := newChecker(t, srv.URL)
	if rel, err := c.Latest(context.Background(), 0); err == nil || rel.Tag != "" {
		t.Fatalf("prerelease accepted: %+v %v", rel, err)
	}
}

func TestStatusFor(t *testing.T) {
	rel := Release{Tag: "v0.10.0", URL: "https://example/notes"}
	if st := StatusFor("v0.9.0", MethodHomebrew, rel, nil); !st.Available || st.Command != BrewCommand {
		t.Errorf("brew: %+v", st)
	}
	if st := StatusFor("v0.10.0", MethodArchive, rel, nil); st.Available || st.Command != "" {
		t.Errorf("current: %+v", st)
	}
	if st := StatusFor("development", MethodDev, rel, nil); st.Available {
		t.Errorf("dev: %+v", st)
	}
	if st := StatusFor("v0.9.0", MethodArchive, Release{Tag: "v0.10.0"}, nil); st.URL != Releases+"/tag/v0.10.0" {
		t.Errorf("default notes URL: %q", st.URL)
	}
}

func TestChecksDisabled(t *testing.T) {
	for v, want := range map[string]bool{"": false, "0": false, "false": false, "1": true, "yes": true, "true": true} {
		t.Setenv(NoCheckEnv, v)
		if ChecksDisabled() != want {
			t.Errorf("%s=%q: got %v", NoCheckEnv, v, !want)
		}
	}
}

// A release whose files aren't uploaded yet (GoReleaser publishes first) isn't offered, and
// the previous answer stands until they are.
func TestCheckerWaitsForAssets(t *testing.T) {
	gh := &fakeGitHub{tag: "v0.9.0", etag: `"a"`}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	c, _ := newChecker(t, srv.URL)
	if rel, err := c.Latest(context.Background(), 0); err != nil || rel.Tag != "v0.9.0" {
		t.Fatalf("first: %+v %v", rel, err)
	}
	gh.tag, gh.etag, gh.noAssets = "v0.9.1", `"b"`, true
	if rel, err := c.Latest(context.Background(), 0); err != nil || rel.Tag != "v0.9.0" {
		t.Fatalf("without files: %+v %v", rel, err)
	}
	gh.noAssets, gh.etag = false, `"c"`
	if rel, err := c.Latest(context.Background(), 0); err != nil || rel.Tag != "v0.9.1" {
		t.Fatalf("with files: %+v %v", rel, err)
	}
}

// A build with a release key doesn't offer a release until its checksums.txt.sig is up.
func TestCheckerWaitsForSignature(t *testing.T) {
	old := releaseKey
	releaseKey = "set"
	t.Cleanup(func() { releaseKey = old })
	gh := &fakeGitHub{tag: "v0.10.0", etag: `"abc"`, noSignature: true}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	c, _ := newChecker(t, srv.URL)
	if rel, err := c.Latest(context.Background(), 0); err != nil || rel.Tag != "" {
		t.Fatalf("without checksums.txt.sig: %+v, %v", rel, err)
	}
}
