package rux

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

func call(t *testing.T, method, url string, in, out any) int {
	t.Helper()
	var body bytes.Buffer
	if in != nil {
		json.NewEncoder(&body).Encode(in)
	}
	req, _ := http.NewRequest(method, url, &body)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

// fakeHostName makes the machine's name *name, read afresh on every use, for the test.
func fakeHostName(t *testing.T, name *string) {
	t.Helper()
	src, ttl := hostNameSource, hostNameTTL
	hostNameSource, hostNameTTL = func() string { return *name }, 0
	t.Cleanup(func() {
		hostNameSource, hostNameTTL = src, ttl
		hostNameCache.Lock()
		hostNameCache.name = ""
		hostNameCache.Unlock()
	})
}

func TestHumanHostName(t *testing.T) {
	for in, want := range map[string]string{
		"mac-mini":                  "mac-mini",
		"Chriss-MacBook-Pro.local":  "Chriss-MacBook-Pro",
		"Chriss-MacBook-Pro.local.": "Chriss-MacBook-Pro",
		"box.tail1234.ts.net":       "box",
		"  studio\n":                "studio", // scutil's answer ends in a newline
		"10.0.0.5":                  "10.0.0.5",
		"fd7a:115c::1":              "fd7a:115c::1",
		"":                          "local",
		".local":                    "local",
	} {
		if got := humanHostName(in); got != want {
			t.Errorf("humanHostName(%q) = %q, want %q", in, got, want)
		}
	}
}

// The name is the host's, read when it's used: renaming the machine renames the authority, with
// nothing saved and nothing to restart.
func TestAuthorityNameFollowsTheHost(t *testing.T) {
	host := "mac-mini.local"
	fakeHostName(t, &host)
	s := &server{dataDir: t.TempDir()}
	if got := s.authName(); got != "mac-mini" {
		t.Fatalf("authName = %q", got)
	}
	host = "studio.local"
	if got := s.authName(); got != "studio" {
		t.Errorf("after the host's rename, authName = %q", got)
	}
	// A name left in authority.json by an older rux means nothing now.
	if err := saveAuthoritySetting(s.dataDir, "name", "jarvis"); err != nil {
		t.Fatal(err)
	}
	if got := s.authName(); got != "studio" {
		t.Errorf("authority.json's name won: %q", got)
	}
}

// The cache is short: a rename shows within hostNameTTL without reading the host on every call.
func TestHostNameCached(t *testing.T) {
	reads, name := 0, "a"
	src, ttl := hostNameSource, hostNameTTL
	hostNameSource, hostNameTTL = func() string { reads++; return name }, time.Hour
	t.Cleanup(func() {
		hostNameSource, hostNameTTL = src, ttl
		hostNameCache.Lock()
		hostNameCache.name = ""
		hostNameCache.Unlock()
	})
	hostNameCache.Lock()
	hostNameCache.name = ""
	hostNameCache.Unlock()
	hostName()
	name = "b"
	if got := hostName(); got != "a" || reads != 1 {
		t.Errorf("hostName = %q after %d reads", got, reads)
	}
	hostNameTTL = 0
	if got := hostName(); got != "b" {
		t.Errorf("after the TTL, hostName = %q", got)
	}
}

// A pack knows its members by name, so an authority takes its host's name as it is when it
// creates or joins one (not as it was when it started), and keeps that name while it's in the pack.
func TestPackTakesTheHostNameAtCreate(t *testing.T) {
	host := "box-one.local"
	fakeHostName(t, &host)
	a := newTestAuthority(t, "", &hostVault{base: &fakeRix{}, local: newLocalVault()})
	if got := a.s.node.Name(); got != "box-one" {
		t.Fatalf("the quorum node starts as %q", got)
	}
	host = "box-two.local"
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "leader", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	if a.s.node.Name() != "box-two" || a.s.authName() != "box-two" {
		t.Errorf("pack name %q, authName %q; want box-two", a.s.node.Name(), a.s.authName())
	}
	host = "box-three.local"
	if got := a.s.authName(); got != "box-two" {
		t.Errorf("in the pack, authName followed the host to %q", got)
	}
	var p authapi.Persona
	if code := call(t, "GET", a.app.URL+"/api/persona", nil, &p); code != 200 || p.Name != "box-two" {
		t.Errorf("GET /api/persona: %d %+v", code, p)
	}
}

// What's left of the persona API is a read of the name; naming and mascots are gone.
func TestPersonaIsOnlyTheName(t *testing.T) {
	host := "studio.local"
	fakeHostName(t, &host)
	a := newTestAuthority(t, "", &hostVault{base: &fakeRix{}, local: newLocalVault()})
	var raw map[string]any
	if code := call(t, "GET", a.app.URL+"/api/persona", nil, &raw); code != 200 || raw["name"] != "studio" || len(raw) != 1 {
		t.Errorf("GET /api/persona: %d %v", code, raw)
	}
	for _, r := range []struct{ method, path string }{
		{"PUT", "/api/persona/name"}, {"POST", "/api/persona/mascot"}, {"PUT", "/api/persona/mascot"}, {"DELETE", "/api/persona/mascot"},
	} {
		if code := call(t, r.method, a.app.URL+r.path, map[string]string{"name": "jarvis", "prompt": "a robot"}, nil); code/100 == 2 {
			t.Errorf("%s %s still answers %d", r.method, r.path, code)
		}
	}
	if guestSettings["PUT /api/persona/name"] || guestSettings["POST /api/persona/mascot"] || !guestSettings["GET /api/persona"] {
		t.Errorf("agents' settings: %v", guestSettings)
	}
}

func TestThreadsKnowTheirAuthority(t *testing.T) {
	if l := authorityLine("studio"); !strings.Contains(l, "studio") || !strings.Contains(l, "machine") {
		t.Errorf("authority line = %q", l)
	}
}
