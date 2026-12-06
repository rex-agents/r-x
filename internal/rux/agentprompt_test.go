package rux

import (
	"strings"
	"testing"
)

func TestAgentPrompt(t *testing.T) {
	guest := agentPrompt{Role: "manager", Project: "web", Authority: "jarvis", Notes: "run go test"}.String()
	for _, want := range []string{"You work for jarvis", "manager for the rux project web", "your own guest", `"[rux]"`, "rux share", "run go test"} {
		if !strings.Contains(guest, want) {
			t.Errorf("guest manager prompt lacks %q", want)
		}
	}
	local := agentPrompt{Role: "manager", Project: "web", Authority: "jarvis", Notes: "run go test", Local: true, Client: "rux codex"}.String()
	for _, want := range []string{"You work for jarvis", "manager for the rux project web", "rux codex", "own checkout", "start_thread gives a fresh agent", "update_notes", "run go test"} {
		if !strings.Contains(local, want) {
			t.Errorf("local manager prompt lacks %q", want)
		}
	}
	for _, bad := range []string{"your own guest", "rux share", "rux ui", "Then review", "PROJECT", "CLIENT"} {
		if strings.Contains(local, bad) {
			t.Errorf("local manager prompt has %q", bad)
		}
	}
	lead := agentPrompt{Role: "lead", Local: true}.String()
	if !strings.HasPrefix(lead, leadRole) || !strings.Contains(lead, leadToolsText) || !strings.Contains(lead, "rux claude") ||
		strings.Contains(lead, "rux share") || strings.Contains(lead, "own guest") || strings.Contains(lead, "You work for") {
		t.Errorf("local lead prompt:\n%s", lead)
	}
	for _, p := range []agentPrompt{{}, {Role: "lead"}, {Role: "manager", Project: "web"}} {
		if s := p.String(); !strings.Contains(s, agentLinks) || !strings.Contains(s, "rux:thread/ID/SUB") || !strings.Contains(s, "rux:project/NAME") {
			t.Errorf("%q prompt doesn't tell it to link agents", p.Role)
		}
	}
	for _, p := range []agentPrompt{{Role: "lead", Local: true}, {Role: "manager", Local: true}} {
		if strings.Contains(p.String(), "rux:thread") {
			t.Errorf("local %s prompt links agents; its terminal can't draw them", p.Role)
		}
	}
	if g := (agentPrompt{Role: "lead"}).String(); !strings.Contains(g, `{"type": "Notifications"}`) || !strings.Contains(g, "rux ui") {
		t.Error("the lead isn't told to send the notification setup")
	}
	if l := (agentPrompt{Role: "lead", Local: true}).String(); strings.Contains(l, "rux ui") || !strings.Contains(l, "open rux on their phone") {
		t.Error("the local lead's notifications line")
	}
	if w := (agentPrompt{}).String(); w != shareSystemPrompt+"\n\n"+spawnSystemPrompt+" "+agentLinks+"\n\n"+screenBrief {
		t.Errorf("worker prompt changed")
	}
	for _, p := range []agentPrompt{{Role: "lead"}, {Role: "lead", Local: true}} {
		if s := p.String(); !strings.Contains(s, leadScreen) || !strings.Contains(s, "screen_look") || !strings.Contains(s, "Never confirm") {
			t.Errorf("lead (local %v) isn't told about the screen", p.Local)
		}
	}
	for _, p := range []agentPrompt{{}, {Role: "manager"}, {Role: "manager", Local: true}} {
		if s := p.String(); !strings.Contains(s, screenBrief) || strings.Contains(s, leadScreen) {
			t.Errorf("%q (local %v) prompt: the screen brief", p.Role, p.Local)
		}
	}
}
