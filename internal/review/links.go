package review

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Reviewer links: a named link the developer sends someone outside the tailnet. The first
// browser to open it (and run its page's script) claims it and gets a session cookie; after
// MaxDevices claims the link is used up. Tokens and session cookies are stored only as hashes.

var (
	// ErrNoLink is a token that matches no link.
	ErrNoLink = errors.New("this review link isn't valid")
	// ErrLinkUsed is a link already claimed by as many devices as it allows.
	ErrLinkUsed = errors.New("this review link was already opened on another device")
	// ErrLinkExpired is a link past its expiry.
	ErrLinkExpired = errors.New("this review link has expired")
	// ErrLinkRevoked is a link the developer revoked, or whose review stopped.
	ErrLinkRevoked = errors.New("this review link was turned off")
	// ErrNoSession is a cookie that matches no live session.
	ErrNoSession = errors.New("no review session")
)

// Link is a reviewer link, without its token.
type Link struct {
	ID         string        `json:"id"`
	Review     string        `json:"review"`
	Thread     string        `json:"thread,omitempty"`
	Name       string        `json:"name"`
	Created    time.Time     `json:"created"`
	Expires    time.Time     `json:"expires"`
	MaxDevices int           `json:"max_devices"`
	Revoked    bool          `json:"revoked,omitempty"`
	TokenHash  string        `json:"token_hash"`
	Sessions   []LinkSession `json:"sessions,omitempty"`
}

// LinkSession is one device that claimed a link.
type LinkSession struct {
	Hash    string    `json:"hash"`
	Created time.Time `json:"created"`
	UA      string    `json:"ua,omitempty"`
}

// LinkView is a link as the app shows it.
type LinkView struct {
	ID         string    `json:"id"`
	Review     string    `json:"review"`
	Name       string    `json:"name"`
	Created    time.Time `json:"created"`
	Expires    time.Time `json:"expires"`
	MaxDevices int       `json:"max_devices"`
	Devices    int       `json:"devices"`
	State      string    `json:"state"` // "open", "claimed", "used", "expired" or "revoked"
}

func (l *Link) view(now time.Time) LinkView {
	v := LinkView{ID: l.ID, Review: l.Review, Name: l.Name, Created: l.Created, Expires: l.Expires, MaxDevices: l.MaxDevices, Devices: len(l.Sessions)}
	switch {
	case l.Revoked:
		v.State = "revoked"
	case !now.Before(l.Expires):
		v.State = "expired"
	case len(l.Sessions) >= l.MaxDevices:
		v.State = "used"
	case len(l.Sessions) > 0:
		v.State = "claimed"
	default:
		v.State = "open"
	}
	return v
}

// Session is a review and who is using it.
type Session struct {
	Review string
	Who    Identity

	// A Render session's note and the reviewer's app cookies.
	note    Feedback
	cookies []*http.Cookie
}

// Sessions resolves public-listener visitors. Links implements it; a review host in a guest
// implements it by asking the authority.
type Sessions interface {
	// Peek finds a link by its token without claiming it, for the page that claims it.
	Peek(token string) (LinkView, error)
	// Claim exchanges a link token for a new session cookie value.
	Claim(token, userAgent string) (cookie string, s Session, err error)
	// Session resolves a session cookie value.
	Session(cookie string) (Session, error)
}

// Links is the file store of reviewer links.
type Links struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
	all  []*Link
}

// OpenLinks loads the store at path, which needn't exist yet.
func OpenLinks(path string) (*Links, error) {
	l := &Links{path: path, now: time.Now}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &l.all); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
}

func (l *Links) saveLocked() error {
	data, err := json.MarshalIndent(l.all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}

// Secret returns 128 random bits as hex.
func Secret() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Create makes a link for review (of thread) named name, good for ttl and devices devices. It
// returns the link and its token, which is shown once and not kept.
func (l *Links) Create(review, thread, name string, ttl time.Duration, devices int) (LinkView, string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return LinkView{}, "", errors.New("name the reviewer the link is for")
	}
	if len([]rune(name)) > 60 {
		return LinkView{}, "", errors.New("the reviewer's name is too long (60 characters at most)")
	}
	if ttl <= 0 || ttl > 90*24*time.Hour {
		return LinkView{}, "", errors.New("a link lasts from a minute to 90 days")
	}
	if devices < 1 || devices > 10 {
		return LinkView{}, "", errors.New("a link may be opened on 1 to 10 devices")
	}
	token := Secret()
	now := l.now()
	link := &Link{ID: "l-" + Secret()[:8], Review: review, Thread: thread, Name: name, Created: now, Expires: now.Add(ttl),
		MaxDevices: devices, TokenHash: hash(token)}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all = append(l.all, link)
	if err := l.saveLocked(); err != nil {
		l.all = l.all[:len(l.all)-1]
		return LinkView{}, "", err
	}
	return link.view(now), token, nil
}

// List returns the links of a review, or of every review ("").
func (l *Links) List(review string) []LinkView {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	out := []LinkView{}
	for _, link := range l.all {
		if review == "" || link.Review == review {
			out = append(out, link.view(now))
		}
	}
	return out
}

// Get returns one link.
func (l *Links) Get(id string) (LinkView, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, link := range l.all {
		if link.ID == id {
			return link.view(l.now()), true
		}
	}
	return LinkView{}, false
}

// Revoke turns a link off and ends its sessions.
func (l *Links) Revoke(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, link := range l.all {
		if link.ID == id {
			link.Revoked = true
			return l.saveLocked()
		}
	}
	return ErrNoLink
}

// RevokeReview turns off every link of a review, for when it stops.
func (l *Links) RevokeReview(review string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, link := range l.all {
		if link.Review == review {
			link.Revoked = true
		}
	}
	return l.saveLocked()
}

// usable is why a link can't be used now, or nil.
func (link *Link) usable(now time.Time) error {
	switch {
	case link.Revoked:
		return ErrLinkRevoked
	case !now.Before(link.Expires):
		return ErrLinkExpired
	}
	return nil
}

func (l *Links) byTokenLocked(token string) *Link {
	h := hash(token)
	for _, link := range l.all {
		if link.TokenHash == h {
			return link
		}
	}
	return nil
}

// Peek implements Sessions.
func (l *Links) Peek(token string) (LinkView, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	link := l.byTokenLocked(token)
	if link == nil {
		return LinkView{}, ErrNoLink
	}
	now := l.now()
	if err := link.usable(now); err != nil {
		return link.view(now), err
	}
	return link.view(now), nil
}

// Claim implements Sessions.
func (l *Links) Claim(token, userAgent string) (string, Session, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	link := l.byTokenLocked(token)
	if link == nil {
		return "", Session{}, ErrNoLink
	}
	now := l.now()
	if err := link.usable(now); err != nil {
		return "", Session{}, err
	}
	if len(link.Sessions) >= link.MaxDevices {
		return "", Session{}, ErrLinkUsed
	}
	cookie := Secret() + Secret()
	link.Sessions = append(link.Sessions, LinkSession{Hash: hash(cookie), Created: now, UA: cut(userAgent, 200)})
	if err := l.saveLocked(); err != nil {
		link.Sessions = link.Sessions[:len(link.Sessions)-1]
		return "", Session{}, err
	}
	return cookie, link.session(), nil
}

func (link *Link) session() Session {
	return Session{Review: link.Review, Who: Identity{Kind: "link", Name: link.Name, Link: link.ID}}
}

// Session implements Sessions.
func (l *Links) Session(cookie string) (Session, error) {
	if cookie == "" {
		return Session{}, ErrNoSession
	}
	h := hash(cookie)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, link := range l.all {
		for _, s := range link.Sessions {
			if s.Hash == h {
				if err := link.usable(now); err != nil {
					return Session{}, err
				}
				return link.session(), nil
			}
		}
	}
	return Session{}, ErrNoSession
}
