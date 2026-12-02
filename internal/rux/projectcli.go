package rux

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// runProject is `rux project`. It talks to the authority on this machine: a project's zone is
// the user's to set, so agents in threads can't change it.
func runProject(args []string) {
	usage := func() { helpExit("project") }
	if len(args) == 0 {
		usage()
	}
	switch args[0] {
	case "ls", "list":
		var ps []projectView
		projectCall("GET", "/api/projects", nil, &ps)
		for _, p := range ps {
			if p.Archived {
				continue
			}
			flag := ""
			if n := len(p.Flagged); n > 0 {
				flag = transcript.StAccent.Render(fmt.Sprintf("  ⚑ %d outside the zone", n))
			}
			fmt.Printf("%-32s %-28s %s%s\n", p.ID, p.Name, transcript.StDim.Render(zoneText(p.Zone)), flag)
		}
	case "zone":
		projectZoneCmd(args[1:], func() { helpExit("project", "zone") })
	case "accounts":
		projectAccountsCmd(args[1:], func() { helpExit("project", "accounts") })
	case "autopick", "auto-pick":
		projectAutoPickCmd(args[1:], func() { helpExit("project", "autopick") })
	case "budget":
		projectBudgetCmd(args[1:], func() { helpExit("project", "budget") })
	case "skills":
		projectSkillsCmd(args[1:], false, func() { helpExit("project", "skills") })
	default:
		usage()
	}
}

func projectZoneCmd(args []string, usage func()) {
	var clear, asJSON bool
	var pos []string
	for _, a := range args {
		switch a {
		case "--clear":
			clear = true
		case "--json":
			asJSON = true
		default:
			if strings.HasPrefix(a, "-") {
				usage()
			}
			pos = append(pos, a)
		}
	}
	// The first argument is the project when it names one (by id or name, not a prefix, which a
	// guest type could be); otherwise every argument is a type.
	var ps []project
	projectCall("GET", "/api/projects", nil, &ps)
	id := ""
	if len(pos) > 0 {
		for _, p := range ps {
			if p.ID == pos[0] || (!isZoneKind(pos[0]) && strings.EqualFold(p.Name, pos[0])) {
				id, pos = p.ID, pos[1:]
				break
			}
		}
	}
	if id == "" {
		if len(pos) > 0 {
			if _, err := parseZone(pos[:1]); err != nil {
				fail("rux project zone: there's no project %q, and it isn't a guest type (rux project ls lists projects)", pos[0])
			}
		}
		if id = checkoutProject(); id == "" {
			fail("rux project zone: name a project (rux project ls); this directory has no origin remote to pick one from")
		}
		if !slices.ContainsFunc(ps, func(p project) bool { return p.ID == id }) {
			fail("rux project zone: this checkout's project, %s, isn't on the authority yet (rux project ls lists those that are)", id)
		}
	}
	if clear && len(pos) > 0 {
		fail("rux project zone: give types or --clear, not both")
	}
	path := "/api/projects/" + url.PathEscape(id)
	var p projectView
	if clear || len(pos) > 0 {
		zone, err := parseZone(pos)
		if err != nil {
			fail("rux project zone: %v", err)
		}
		if zone == nil {
			zone = []string{}
		}
		projectCall("PATCH", path, map[string]any{"zone": zone}, &p)
	} else {
		projectCall("GET", path, nil, &p)
	}
	if asJSON {
		b, _ := json.MarshalIndent(p, "", "  ")
		fmt.Println(string(b))
		return
	}
	mark := ""
	if clear || len(pos) > 0 {
		mark = transcript.StAccent.Render("◆") + " "
	}
	fmt.Printf("%s%s: %s\n", mark, p.ID, zoneText(p.Zone))
	for _, f := range p.Flagged {
		fmt.Printf("  %s %s  %s  %s\n", transcript.StAccent.Render("⚑"), f.ID, f.Title, transcript.StDim.Render(f.Flag))
	}
}

// checkoutProject is the project id for this directory's origin remote, or "".
func checkoutProject() string {
	out, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	repo, err := normalizeRepo(strings.TrimSpace(string(out)))
	if err != nil {
		return ""
	}
	return projectIDFor(repo)
}

func projectCall(method, path string, in, out any) {
	if _, _, _, inThread := guestSettingsBase(); inThread {
		fail("rux project: a project's zone and accounts are set on the authority's machine or in the app, not from a thread")
	}
	if err := callAuthority(method, path, in, out); err != nil {
		fail("rux project: %v", err)
	}
}

// authorityCaps is `rux authority caps`: the guest types this authority can run, and why not the rest.
func authorityCaps(args []string) {
	var refresh, asJSON bool
	for _, a := range args {
		switch a {
		case "--refresh":
			refresh = true
		case "--json":
			asJSON = true
		default:
			helpExit("authority", "caps")
		}
	}
	var c authapi.Capabilities
	method := "GET"
	if refresh {
		method = "POST"
	}
	if err := callAuthority(method, "/api/capabilities", nil, &c); err != nil {
		fail("rux authority caps: %v", err)
	}
	if asJSON {
		b, _ := json.MarshalIndent(c, "", "  ")
		fmt.Println(string(b))
		return
	}
	if c.Checked == "" {
		fmt.Printf("%s hasn't finished checking yet; try again in a moment, or with --refresh\n", c.Authority)
		return
	}
	fmt.Printf("%s can run (checked %s):\n", transcript.StBold.Render(c.Authority), c.Checked)
	for _, k := range allKinds {
		if slices.Contains(c.Kinds, k) {
			fmt.Printf("  %s %s\n", transcript.StAccent.Render("✓"), k)
		} else {
			fmt.Printf("  %s %-17s %s\n", transcript.StDim.Render("·"), k, transcript.StDim.Render(c.Missing[k]))
		}
	}
}

// isZoneKind reports whether s is a guest type a zone can list.
func isZoneKind(s string) bool {
	_, err := parseZone([]string{s})
	return err == nil
}

// projectAccountsCmd is `rux project accounts`: the named model accounts a project's new threads use.
func projectAccountsCmd(args []string, usage func()) {
	var clear, asJSON bool
	var pos []string
	for _, a := range args {
		switch a {
		case "--clear":
			clear = true
		case "--json":
			asJSON = true
		default:
			if strings.HasPrefix(a, "-") {
				usage()
			}
			pos = append(pos, a)
		}
	}
	var ps []project
	projectCall("GET", "/api/projects", nil, &ps)
	var cur *project
	if len(pos) > 0 && !strings.Contains(pos[0], "=") {
		for i := range ps {
			if ps[i].ID == pos[0] || strings.EqualFold(ps[i].Name, pos[0]) {
				cur, pos = &ps[i], pos[1:]
				break
			}
		}
		if cur == nil {
			fail("rux project accounts: there's no project %q (rux project ls lists them)", pos[0])
		}
	}
	if cur == nil {
		id := checkoutProject()
		for i := range ps {
			if ps[i].ID == id {
				cur = &ps[i]
			}
		}
		if cur == nil {
			fail("rux project accounts: name a project (rux project ls); this directory isn't one of the authority's")
		}
	}
	if clear && len(pos) > 0 {
		fail("rux project accounts: give PROVIDER=ACCOUNT or --clear, not both")
	}
	path := "/api/projects/" + url.PathEscape(cur.ID)
	var p projectView
	if clear || len(pos) > 0 {
		next := map[string]string{}
		for k, v := range cur.Accounts {
			next[k] = v
		}
		if clear {
			next = map[string]string{}
		}
		for _, a := range pos {
			provider, account, ok := strings.Cut(a, "=")
			if !ok || provider == "" {
				fail("rux project accounts: expected PROVIDER=ACCOUNT, such as anthropic=work, not %q", a)
			}
			if account == "" || account == "default" {
				delete(next, provider)
			} else {
				next[provider] = account
			}
		}
		projectCall("PATCH", path, map[string]any{"accounts": next}, &p)
	} else {
		projectCall("GET", path, nil, &p)
	}
	if asJSON {
		b, _ := json.MarshalIndent(p, "", "  ")
		fmt.Println(string(b))
		return
	}
	mark := ""
	if clear || len(pos) > 0 {
		mark = transcript.StAccent.Render("◆") + " "
	}
	text := accountsText(p.Accounts)
	if text == "" {
		text = "every provider uses its default account"
	}
	fmt.Printf("%s%s: %s\n", mark, p.ID, text)
	if mark != "" {
		fmt.Println(transcript.StDim.Render("  new threads use these; running ones keep the accounts they started with"))
	}
}

// projectAutoPickCmd is rux project autopick [PROJECT] [on|off] [--max-lines N] [--json]: whether
// rux keeps a fan-out's clear winner without asking (results.go), and the largest diff it keeps.
func projectAutoPickCmd(args []string, usage func()) {
	var asJSON bool
	var pos []string
	maxLines := -1
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--json":
			asJSON = true
		case a == "--max-lines" && i+1 < len(args):
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 {
				fail("rux project autopick: --max-lines takes a number of lines (0: the default, %d)", authapi.DefaultPickMaxLines)
			}
			maxLines, i = n, i+1
		case strings.HasPrefix(a, "-"):
			usage()
		default:
			pos = append(pos, a)
		}
	}
	var ps []project
	projectCall("GET", "/api/projects", nil, &ps)
	id := ""
	if len(pos) > 0 && pos[0] != "on" && pos[0] != "off" {
		for _, p := range ps {
			if p.ID == pos[0] || strings.EqualFold(p.Name, pos[0]) {
				id = p.ID
			}
		}
		if id == "" {
			fail("rux project autopick: there's no project %q (rux project ls lists them)", pos[0])
		}
		pos = pos[1:]
	}
	if id == "" {
		if id = checkoutProject(); id == "" {
			fail("rux project autopick: name a project (rux project ls); this directory has no origin remote to pick one from")
		}
	}
	if len(pos) > 1 || len(pos) == 1 && pos[0] != "on" && pos[0] != "off" {
		usage()
	}
	path := "/api/projects/" + url.PathEscape(id)
	patch := map[string]any{}
	if len(pos) == 1 {
		patch["auto_pick"] = pos[0] == "on"
	}
	if maxLines >= 0 {
		patch["auto_pick_max_lines"] = maxLines
	}
	var p projectView
	if len(patch) > 0 {
		projectCall("PATCH", path, patch, &p)
	} else {
		projectCall("GET", path, nil, &p)
	}
	if asJSON {
		b, _ := json.MarshalIndent(map[string]any{"project": p.ID, "auto_pick": p.AutoPick, "max_lines": cmp.Or(p.AutoPickMaxLines, authapi.DefaultPickMaxLines)}, "", "  ")
		fmt.Println(string(b))
		return
	}
	state := "off: the user picks after every fan-out"
	if p.AutoPick {
		state = fmt.Sprintf("on: rux keeps a clear winner on its own evidence (only its tests pass when rux runs them; no reviewer risks; at most %d diff lines from git); otherwise it asks you to confirm", cmp.Or(p.AutoPickMaxLines, authapi.DefaultPickMaxLines))
	}
	fmt.Printf("%s: auto-pick %s\n", p.ID, state)
}

// projectSkillsCmd is `rux project skills` (pid from the arguments) and, with forAuthority,
// `rux authority skills`: the skills a project's guests get, or the authority's default list.
func projectSkillsCmd(args []string, forAuthority bool, usage func()) {
	var asJSON bool
	mode, verb := "", ""
	var pos []string
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "--all", "--choose", "--default":
			if mode != "" {
				usage()
			}
			mode = strings.TrimPrefix(a, "--")
		default:
			if strings.HasPrefix(a, "-") {
				usage()
			}
			pos = append(pos, a)
		}
	}
	what := "rux project skills"
	pid := ""
	if forAuthority {
		what = "rux authority skills"
		if mode == "default" {
			usage()
		}
	} else {
		var ps []project
		projectCall("GET", "/api/projects", nil, &ps)
		if len(pos) > 0 && pos[0] != "on" && pos[0] != "off" {
			for _, p := range ps {
				if p.ID == pos[0] || strings.EqualFold(p.Name, pos[0]) {
					pid, pos = p.ID, pos[1:]
					break
				}
			}
			if pid == "" {
				fail("%s: there's no project %q (rux project ls lists them)", what, pos[0])
			}
		}
		if pid == "" {
			id := checkoutProject()
			if slices.ContainsFunc(ps, func(p project) bool { return p.ID == id }) {
				pid = id
			} else {
				fail("%s: name a project (rux project ls); this directory isn't one of the authority's", what)
			}
		}
	}
	if len(pos) > 0 {
		verb, pos = pos[0], pos[1:]
		if (verb != "on" && verb != "off") || len(pos) == 0 || mode != "" {
			usage()
		}
	}
	var v skillsView
	projectCall("GET", "/api/skills?project="+url.QueryEscape(pid), nil, &v)
	if mode != "" || verb != "" {
		next := v.Policy
		switch {
		case mode == "default":
			next = skillPolicy{}
		case mode == "all":
			next = skillPolicy{Mode: skillModeAll}
		case next.Mode != skillModeChoose:
			// Choosing starts from what goes in now: the default's list, or every skill.
			next = skillPolicy{Mode: skillModeChoose, Enabled: chosenNow(v)}
		}
		for _, n := range pos {
			if !slices.ContainsFunc(v.Skills, func(r skillRow) bool { return r.Name == n && r.Source == "host" }) {
				fail("%s: %s has no skill named %s", what, v.From, n)
			}
			next.Enabled = slices.DeleteFunc(next.Enabled, func(e string) bool { return e == n })
			if verb == "on" {
				next.Enabled = append(next.Enabled, n)
			}
		}
		switch {
		case forAuthority:
			projectCall("PUT", "/api/skills/default", next, nil)
		case mode == "default":
			projectCall("PATCH", "/api/projects/"+url.PathEscape(pid), map[string]any{"skills": nil}, nil)
		default:
			projectCall("PATCH", "/api/projects/"+url.PathEscape(pid), map[string]any{"skills": next}, nil)
		}
		projectCall("GET", "/api/skills?project="+url.QueryEscape(pid), nil, &v)
	}
	if asJSON {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
		return
	}
	fmt.Print(skillsText(&v))
	if mode != "" || verb != "" {
		if forAuthority {
			fmt.Println(transcript.StDim.Render("  projects that follow the default get it; new guests now, running ones between turns"))
		} else {
			fmt.Println(transcript.StDim.Render("  new guests get it now; running ones between turns, asleep ones when they wake"))
		}
	}
}

// chosenNow is the host skills that go in under the current policy, for choose mode to start from.
func chosenNow(v skillsView) []string {
	var out []string
	for _, r := range v.Skills {
		if r.Source == "host" && v.Policy.on(r.Name) {
			out = append(out, r.Name)
		}
	}
	return out
}

// skillsText is the terminal listing of a skills view.
func skillsText(v *skillsView) string {
	var b strings.Builder
	mode := "all on"
	if v.Policy.Mode == skillModeChoose {
		mode = "chosen"
	}
	whose := "this project's own choice"
	if v.Following == "authority" {
		whose = "the authority's default"
	}
	if v.Project == "" {
		fmt.Fprintf(&b, "%s: %s · %d of %d skills from %s\n", transcript.StBold.Render("authority default"), mode, v.On, v.Total, v.From)
	} else {
		fmt.Fprintf(&b, "%s: %s (%s) · %d of %d go into its guests\n", transcript.StBold.Render(v.Project), mode, whose, v.On, v.Total)
	}
	for _, src := range []string{"host", "repo"} {
		for _, r := range v.Skills {
			if r.Source != src {
				continue
			}
			mark := transcript.StDim.Render("·")
			if r.On {
				mark = transcript.StAccent.Render("✓")
			}
			where := strings.Join(r.Roots, ", ")
			if src == "repo" {
				where = "repo · always on"
			}
			var notes []string
			if r.New {
				notes = append(notes, "new")
			}
			if r.Secrets > 0 {
				notes = append(notes, fmt.Sprintf("secret found: %d file(s) never copied", r.Secrets))
			}
			if r.TooLarge {
				notes = append(notes, fmt.Sprintf("over %d MB: not copied", v.MaxMB))
			}
			if len(r.Clash) > 0 && src == "host" {
				notes = append(notes, "same name in the repo: the repo's wins")
			}
			fmt.Fprintf(&b, "  %s %-24s %s %s\n", mark, r.Name, transcript.StDim.Render(where), transcript.StAccent.Render(strings.Join(notes, " · ")))
		}
	}
	if v.HostError != "" {
		fmt.Fprintf(&b, "  %s\n", transcript.StAccent.Render("couldn't list "+v.From+"'s skills: "+v.HostError))
	}
	for _, g := range v.Guests {
		fmt.Fprintf(&b, "  guest %s: %s · %d skills\n", g.Guest, g.State, g.Skills)
	}
	return b.String()
}

const skillsLong = `Skills are folders (a SKILL.md plus files) an agent loads on demand. rix copies the chosen ones from
~/.claude/skills, ~/.codex/skills and ~/.agents/skills on the machine whose vault the thread uses (this one,
or in a pack the vault host) into each guest; the repo's own .claude/skills and .agents/skills come with the
checkout, and win over a skill of the same name. Skills can run code: switch on only what you'd let the
project's agents run. In choose mode, skills found later start off. Files that look like credentials are
never copied. New guests get changes at once; running ones between turns, asleep ones when they wake.
See docs/rux/projects-and-managers.md.`
