package rux

import (
	"strings"
	"testing"
)

// /bake-off is rux's: a message starting with it reaches the agent as the skill and the request;
// other slash words and plain text pass through.
func TestBakeOffSkill(t *testing.T) {
	body := builtinSkill("bake-off")
	for _, want := range []string{"start_thread", "impl-claude", "impl-codex", "wait_agents", "report_result", "review", "task_results", "pick_result", "Never merge"} {
		if !strings.Contains(body, want) {
			t.Errorf("the skill lacks %q", want)
		}
	}
	if strings.HasPrefix(body, "---") {
		t.Error("front matter left in")
	}
	got := expandSkill("/bake-off fix the cart rounding")
	if !strings.HasPrefix(got, "/bake-off fix the cart rounding\n\n<rux-skill name=\"bake-off\">") || !strings.Contains(got, body) {
		t.Errorf("expanded: %.200s", got)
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
	if p := firstPrompt(createReq{Prompt: "/bake-off x"}); !strings.Contains(p, "<rux-skill") {
		t.Error("a new task's prompt isn't expanded")
	}
	if p := firstPrompt(createReq{Prompt: "/bake-off x", Parent: "T"}); p != "/bake-off x" {
		t.Error("an agent's prompt was expanded")
	}
	if p := firstPrompt(createReq{Prompt: "/bake-off x", Kind: "manager"}); p != "/bake-off x" {
		t.Error("a manager's prompt was expanded")
	}
}
