package rox

import (
	"strings"
	"testing"
)

func TestAccountFlag(t *testing.T) {
	got, err := ParseAccountFlag([]string{"claude=work", "codex=client-x"})
	if err != nil || got["claude"] != "work" || got["codex"] != "client-x" {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"claude", "gemini=work", "claude=default", "claude=Work"} {
		if _, err := ParseAccountFlag([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	o := &UpOptions{Accounts: []string{"claude=work"}}
	if l := o.launch(""); l.Accounts["claude"] != "work" {
		t.Errorf("launch accounts %v", l.Accounts)
	}
	if !strings.Contains(strings.Join(remoteOptions(o), " "), "--account=claude=work") {
		t.Errorf("remote options %v", remoteOptions(o))
	}
}
