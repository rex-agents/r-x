package rux

import (
	"context"
	"strings"
	"testing"
)

// rux's built-in skills are plain prompts on the generic tools: each names the fields it asks
// agents to report, none uses the removed pick_result or a fixed review schema, and each expands.
func TestBuiltinSkills(t *testing.T) {
	want := map[string][]string{
		"bake-off":    {"impl-claude", "impl-codex", "access=`read`", "`recommend`", "open_pr", "request_decision"},
		"split":       {"part-1", "`merged`", "`conflicts`", `"agent": "merge"`, "request_decision"},
		"research":    {"workspace=`none`", "`confidence`", "`open questions`", "links", "files"},
		"review-loop": {"`verdict`", "`must fix`", "access=`read`", `"agent": "impl"`, "round limit"},
	}
	for name, words := range want {
		body := builtinSkill(name)
		if body == "" {
			t.Fatalf("no built-in skill %s", name)
		}
		if strings.HasPrefix(body, "---") {
			t.Errorf("%s: front matter left in", name)
		}
		for _, w := range append(words, "start_thread", "wait_agents", "report_result", "task_results", "fields") {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
		for _, gone := range []string{"pick_result", "clearly_better", "auto-pick", "diff_stat"} {
			if strings.Contains(body, gone) {
				t.Errorf("%s still says %q", name, gone)
			}
		}
		if desc, ok := builtinSkillInfo(name); !ok || len(desc) < 40 {
			t.Errorf("%s's description: %q", name, desc)
		}
		got := expandSkill("/" + name + " the request")
		if !strings.HasPrefix(got, "/"+name+" the request\n\n<rux-skill name=\""+name+"\">") || !strings.Contains(got, body) {
			t.Errorf("%s expanded: %.200s", name, got)
		}
	}
	if len(builtinSkills) != len(want) {
		t.Errorf("built-in skills %v, tested %d", builtinSkills, len(want))
	}
	if got := expandSkill("/bake-off\nfix it"); !strings.HasPrefix(got, "/bake-off fix it") {
		t.Errorf("newline after the name: %.60q", got)
	}
	for _, s := range []string{"fix the cart", "/compact", "/bake-offs x", "/rux x", " not /bake-off"} {
		if got := expandSkill(s); got != s {
			t.Errorf("%q expanded", s)
		}
	}
	// The first prompt of a thread the user starts; not a manager's or an agent's.
	if p := firstPrompt(createReq{Prompt: "/research x"}); !strings.Contains(p, "<rux-skill") {
		t.Error("a new task's prompt isn't expanded")
	}
	if p := firstPrompt(createReq{Prompt: "/split x", Parent: "T"}); p != "/split x" {
		t.Error("an agent's prompt was expanded")
	}
	if p := firstPrompt(createReq{Prompt: "/bake-off x", Kind: "manager"}); p != "/bake-off x" {
		t.Error("a manager's prompt was expanded")
	}
}

// They're listed under "from rux" in a project's Skills, and in the authority's default list.
func TestBuiltinSkillsListed(t *testing.T) {
	s, _, _ := testServer(t)
	v, err := s.skillsViewFor(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range v.Skills {
		if r.Source == "rux" {
			if !r.On || !r.AlwaysOn || r.Description == "" {
				t.Errorf("%s: %+v", r.Name, r)
			}
			got[r.Name] = true
		}
	}
	for _, n := range builtinSkills {
		if !got[n] {
			t.Errorf("%s isn't listed from rux", n)
		}
	}
}
