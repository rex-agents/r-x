package rux

import (
	"strings"
	"testing"
)

func TestSandboxProfile(t *testing.T) {
	home := "/Users/sam"
	dir := home + "/.rux/action-runs/r1/src"
	p, err := sandboxProfile(sandboxSpec{dir: dir, home: home, reads: []string{home}, agentSock: "/private/tmp/com.apple.launchd.x/Listeners"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(p, "(") != strings.Count(p, ")") {
		t.Fatalf("unbalanced profile:\n%s", p)
	}
	for _, want := range []string{
		"(deny network*)\n",
		`(allow network-outbound (literal "/private/var/run/syslog") (literal "/private/var/run/asl_input") (literal "/private/var/run/mDNSResponder"))`,
		`(allow network-bind network-inbound network-outbound (subpath "` + dir + `"))`,
		`(deny network-outbound (literal "/private/tmp/com.apple.launchd.x/Listeners"))`,
		`(allow file-read-metadata (literal "/Users/sam/.rux/action-runs"))`,
		`(allow file-read* file-write* (subpath "` + dir + `"))`,
	} {
		if !strings.Contains(p, want) {
			t.Errorf("profile lacks %s:\n%s", want, p)
		}
	}
	for _, s := range []string{".rux", ".ssh", "Library/Keychains", ".config/gh", ".aws", ".netrc"} {
		if !strings.Contains(p, `(subpath "`+home+"/"+s+`")`) {
			t.Errorf("profile doesn't deny ~/%s", s)
		}
	}
	// Unix sockets aren't allowed wholesale, and there's no TCP without --net.
	for _, bad := range []string{"(local unix)", "(remote ip)", "com.apple.SystemConfiguration.configd"} {
		if strings.Contains(p, bad) {
			t.Errorf("profile has %s:\n%s", bad, p)
		}
	}
	// The secrets' deny comes after the --read allow (later rules win), and DIR's re-allow after that.
	deny := strings.Index(p, `(deny file-read* file-write* (subpath "/Users/sam/.rux")`)
	read := strings.Index(p, `(subpath "/Users/sam"))`)
	again := strings.LastIndex(p, `(allow file-read* file-write* (subpath "`+dir+`"))`)
	if deny < 0 || read < 0 || !(read < deny && deny < again) {
		t.Errorf("rule order: --read %d, secrets %d, DIR %d\n%s", read, deny, again, p)
	}
	if !strings.Contains(p[deny:], `(literal "/private/tmp/com.apple.launchd.x/Listeners")`) {
		t.Error("the ssh-agent socket isn't denied for files")
	}
}

func TestSandboxProfileNet(t *testing.T) {
	p, err := sandboxProfile(sandboxSpec{dir: "/w/src", home: "/Users/sam", net: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(allow network-outbound (remote ip))", `(global-name "com.apple.SystemConfiguration.configd")`} {
		if !strings.Contains(p, want) {
			t.Errorf("--net profile lacks %s", want)
		}
	}
	if strings.Contains(p, "(local unix)") || strings.Contains(p, "(allow network*") {
		t.Errorf("--net allows more than TCP/UDP out:\n%s", p)
	}
}

// DIR stays writable, so it can't be the home folder or hold a credential folder.
func TestSandboxProfileRefusesDirAroundSecrets(t *testing.T) {
	for _, dir := range []string{"/Users/sam", "/Users/sam/.config", "/Users/sam/Library", "/Users/sam/.rux"} {
		if _, err := sandboxProfile(sandboxSpec{dir: dir, home: "/Users/sam"}); err == nil {
			t.Errorf("DIR %s was accepted", dir)
		}
	}
	if _, err := sandboxProfile(sandboxSpec{dir: "/Users/sam/.rux/action-runs/r1", home: "/Users/sam"}); err != nil {
		t.Errorf("an action run's folder: %v", err)
	}
}
