package rux

// Built-in skills: the ones rux ships (skills/*, embedded). Today that's bake-off (#53 phase 2).
//
// Until per-project skills sync them into guests (#53 phase 5, PR #56), rux expands them itself:
// a message to a worker or task thread that starts with /NAME (a built-in skill's name) reaches
// the agent as the skill's instructions followed by the request, whatever its engine.

import (
	"strings"
)

// builtinSkills are the skills rux ships for threads, by name.
var builtinSkills = []string{"bake-off"}

// builtinSkill is a built-in skill's instructions (its SKILL.md without the front matter), or "".
func builtinSkill(name string) string {
	ok := false
	for _, n := range builtinSkills {
		ok = ok || n == name
	}
	if !ok {
		return ""
	}
	b, err := skillFS.ReadFile("skills/" + name + "/SKILL.md")
	if err != nil {
		return ""
	}
	s := string(b)
	if strings.HasPrefix(s, "---\n") {
		if i := strings.Index(s[4:], "\n---\n"); i >= 0 {
			s = s[4+i+5:]
		}
	}
	return strings.TrimSpace(s)
}

// expandSkill turns "/bake-off REQUEST" into the skill's instructions and the request; any other
// text comes back as it is.
func expandSkill(text string) string {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, "/") {
		return text
	}
	name, rest, _ := strings.Cut(t[1:], " ")
	if i := strings.IndexAny(name, "\n\t"); i >= 0 {
		name, rest = name[:i], name[i+1:]+" "+rest
	}
	body := builtinSkill(name)
	if body == "" {
		return text
	}
	return "/" + name + " " + strings.TrimSpace(rest) + "\n\n<rux-skill name=\"" + name + "\">\nThe user ran rux's built-in /" + name +
		" skill on the request above. Follow it:\n\n" + body + "\n</rux-skill>"
}

// firstPrompt is a new thread's first message: a built-in skill expanded, for a worker or task
// the user starts (not a manager, the lead or another thread's agent).
func firstPrompt(req createReq) string {
	if req.Kind != "" || req.Parent != "" {
		return req.Prompt
	}
	return expandSkill(req.Prompt)
}
