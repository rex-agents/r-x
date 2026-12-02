package rux

// Multi-agent threads, phase 2 (#53; docs/rux/lead-and-sub-agents.md): results, the compare view
// and picking.
//
// After a fan-out each agent has reported its result (report_result). The compare view puts them
// side by side (authapi.BuildResults: tests, diff size, the reviewer's verdict and risks, cost and
// time), and a pick keeps one agent's work: it opens a PR from that agent's branch (or only marks
// it chosen), interrupts the other agents and leaves their branches alone. Nothing here merges,
// deletes a branch or closes a PR: those stay with the user. (A shared agent's pick merges its worktree
// branch into the task's own branch first, worktree.go's mergePick; the PR is still the user's to merge.)
//
// Auto-pick is a project setting, off by default. When a wait_agents call sees a fan-out finish
// (two or more results, nobody still working), rux either picks the clear winner (the setting is
// on and authapi.Decide finds one) or asks the user, with a notification and the compare link,
// once per set of results. The orchestrator's pick_result honours the same setting.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// taskResults assembles a task's compare view.
func (s *server) taskResults(task *thread) authapi.TaskResults {
	r := s.rosterOf(task)
	m := task.view()
	repo, base, set := s.pickTarget(&m)
	return authapi.BuildResults(authapi.ResultsInput{Task: m.ID, Agents: r.Agents, Pick: m.Pick, Settings: set, Repo: repo, Base: base})
}

// pickTarget is where a pick's PR goes for task m: the GitHub repo (owner/name, or ""), the base
// branch ("" for the repo's default) and the project's auto-pick settings.
func (s *server) pickTarget(m *threadMeta) (repo, base string, set authapi.PickSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	repo = repoSlug(m.Repo)
	if p := s.projects[m.Project]; p != nil {
		repo = cmpOr(repoSlug(p.Repo), repo)
		base = p.Branch
		set = authapi.PickSettings{Auto: p.AutoPick, MaxLines: p.AutoPickMaxLines}
	}
	if set.MaxLines <= 0 {
		set.MaxLines = authapi.DefaultPickMaxLines
	}
	return repo, base, set
}

// handleResults is GET /api/threads/{id}/results: the task's compare view.
func (s *server) handleResults(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	writeJSONResp(w, 200, s.taskResults(t))
}

// handlePick is POST /api/threads/{id}/pick {"agent": NAME, "reason": "…", "pr": true}: the user
// picks an agent's work. pr false only marks it chosen; by default a PR is opened from its branch.
func (s *server) handlePick(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct {
		Agent, Reason string
		PR            *bool `json:"pr"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	p, err := s.pickAgent(r.Context(), t, req.Agent, "user", strings.TrimSpace(req.Reason), req.PR == nil || *req.PR)
	if err != nil {
		code := 400
		if ce := (*conflictError)(nil); errors.As(err, &ce) {
			code = 409 // the merge conflicts: nothing was picked
		}
		httpErr(w, code, err.Error())
		return
	}
	writeJSONResp(w, 200, p)
}

// pickAgent keeps agent name's work in task: it opens a PR from the agent's branch when wantPR
// (and the repo is on GitHub, and the agent has a branch), interrupts the other agents' turns,
// keeps their branches, and records the pick on the task with a note in its log (which notifies
// the user, unless they picked). It never merges. Picking another agent later switches the pick;
// the earlier PR stays open for the user to close.
func (s *server) pickAgent(ctx context.Context, task *thread, name, by, reason string, wantPR bool) (*authapi.TaskPick, error) {
	c := s.agentOfTask(task, name)
	if c == nil {
		return nil, fmt.Errorf("no agent %q in this task", name)
	}
	c.mu.Lock()
	a := s.agentSummaryLocked(c)
	c.mu.Unlock()
	if authapi.IsReviewer(a) {
		return nil, fmt.Errorf("%s is a reviewer: pick one of the agents whose work it reviewed", a.Name)
	}
	m := task.view()
	if prev := m.Pick; prev != nil && prev.Agent == a.Name && (prev.PR > 0 || !wantPR) {
		return prev, nil // already picked
	}
	branch := a.Branch
	if a.Result != nil && a.Result.Branch != "" {
		branch = a.Result.Branch
	}
	repo, base, _ := s.pickTarget(&m)
	p := &authapi.TaskPick{Agent: a.Name, AgentID: a.ID, Branch: branch, Base: base, By: by, Reason: clipText(reason, 500),
		At: time.Now().UTC().Format(time.RFC3339)}
	if m.Pick != nil && m.Pick.Agent != a.Name {
		p.Previous = m.Pick.Agent
	}
	if cm := c.view(); cm.Placement == "shared" && cm.Worktree != "" && !cm.ReadOnly && cm.Branch != "" {
		// A shared agent's branch is in the task's checkout: it's merged into the task's branch
		// there, and the PR is the task's. A conflict stops the pick, for the user to decide.
		mr, err := s.mergePick(ctx, task, c, base)
		if err != nil {
			var ce *conflictError
			if errors.As(err, &ce) && by != "auto" { // auto-pick asks the user itself (afterFanIn)
				task.event(ruxEv("rux_pick_needed", "text", "picking "+a.Name+" stopped: "+err.Error(), "why", "conflict"))
				s.taskPoke(task.meta.ID)
			}
			return nil, err
		}
		p.From, p.Merged, branch, p.Branch = cm.Branch, mr.How, mr.Branch, mr.Branch
		if wantPR && repo != "" && s.gh.enabled() {
			if err := s.pushTaskBranch(ctx, task, mr.Branch); err != nil {
				p.Error, wantPR = "couldn't push "+mr.Branch+": "+err.Error(), false
			}
		}
	}
	if wantPR {
		switch {
		case repo == "":
			p.Error = "the project isn't a GitHub repo, so it's marked chosen"
		case branch == "":
			p.Error = a.Name + " reported no branch, so it's marked chosen"
		case !s.gh.enabled():
			p.Error = "GitHub is off on this authority, so it's marked chosen"
		default:
			n, u, b, err := s.openPR(ctx, repo, branch, base, prTitle(&m, a), prBody(&m, a, p))
			if err != nil {
				p.Error = "couldn't open a PR: " + err.Error()
			} else {
				p.PR, p.PRURL, p.Base = n, u, b
			}
		}
	}
	// The others stop; their guests and branches stay.
	for _, o := range s.childrenOf(task) {
		if o == c {
			continue
		}
		if interruptTurn(o) == "interrupted" {
			p.Stopped = append(p.Stopped, cmpOr(o.view().Name, o.meta.ID))
		}
	}
	task.mu.Lock()
	task.meta.Pick = p
	task.saveMeta()
	task.mu.Unlock()
	task.event(ruxEv("rux_pick", "agent", p.Agent, "id", p.AgentID, "by", by, "reason", p.Reason, "branch", p.Branch,
		"pr", p.PR, "pr_url", p.PRURL, "error", p.Error, "previous", p.Previous, "text", pickText(p)))
	s.taskPoke(task.meta.ID)
	if s.hub.active() {
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(task)})
	}
	return p, nil
}

// pickText is a pick as a notification and the timeline say it: "picked impl-claude: tests pass,
// impl-codex's fail · PR #12".
func pickText(p *authapi.TaskPick) string {
	who := "picked "
	switch p.By {
	case "auto":
		who = "auto-picked "
	case "user":
		who = "you picked "
	}
	s := who + p.Agent
	if p.Reason != "" {
		s += ": " + p.Reason
	}
	switch {
	case p.Merged != "" && p.PR > 0:
		s += fmt.Sprintf(" · merged into %s · PR #%d", p.Branch, p.PR)
	case p.PR > 0:
		s += fmt.Sprintf(" · PR #%d", p.PR)
	case p.Merged != "" && p.Error == "":
		s += " · merged into " + p.Branch
	case p.Error != "":
		s += " · " + p.Error
	}
	return s
}

func prTitle(m *threadMeta, a authapi.AgentSummary) string {
	return clipText(cmpOr(m.Title, "rux task "+m.ID), 200)
}

// prBody describes the picked work for the PR: the agent, its result, and the others.
func prBody(m *threadMeta, a authapi.AgentSummary, p *authapi.TaskPick) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Picked from the rux task **%s**: the work of agent `%s`", cmpOr(m.Title, m.ID), a.Name)
	if a.Model != "" {
		fmt.Fprintf(&b, " (%s)", a.Model)
	}
	b.WriteString(".\n\n")
	if p.Reason != "" {
		fmt.Fprintf(&b, "Why: %s\n\n", p.Reason)
	}
	if r := a.Result; r != nil {
		b.WriteString(r.Summary + "\n\n")
		if r.Tests != nil {
			fmt.Fprintf(&b, "- tests: %s\n", testsText(r.Tests))
		}
		if r.DiffStat != "" {
			fmt.Fprintf(&b, "- diff: %s\n", r.DiffStat)
		}
		for _, k := range r.Risks {
			fmt.Fprintf(&b, "- risk: %s\n", k)
		}
	}
	if p.Merged != "" {
		fmt.Fprintf(&b, "\n`%s` was merged into this branch (%s) in the task's checkout. ", p.From, p.Merged)
	}
	b.WriteString("\nThe other agents' branches are kept. rux never merges the PR: that's yours.\n")
	return b.String()
}

// openPR opens a pull request on repo from head into base (the repo's default branch when ""),
// or finds the open one there already is. It returns its number, URL and base. It never merges.
func (s *server) openPR(ctx context.Context, repo, head, base, title, body string) (int, string, string, error) {
	token, err := s.gh.ghToken()
	if err != nil {
		return 0, "", base, err
	}
	if base == "" {
		var r struct {
			DefaultBranch string `json:"default_branch"`
		}
		if _, err := ghAPI(token, "repos/"+repo, &r); err != nil {
			return 0, "", base, err
		}
		base = r.DefaultBranch
	}
	if base == head {
		return 0, "", base, fmt.Errorf("its branch is %s, the PR's base", head)
	}
	var pr struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
		Message string `json:"message"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	code, err := ghPost(ctx, token, "repos/"+repo+"/pulls", map[string]any{"title": title, "head": head, "base": base, "body": body}, &pr)
	if err != nil {
		return 0, "", base, err
	}
	if code == 201 {
		return pr.Number, pr.HTMLURL, base, nil
	}
	msg := pr.Message
	for _, e := range pr.Errors {
		msg += ": " + e.Message
	}
	if code == 422 && strings.Contains(strings.ToLower(msg), "already exists") {
		owner, _, _ := strings.Cut(repo, "/")
		var open []struct {
			Number  int    `json:"number"`
			HTMLURL string `json:"html_url"`
		}
		q := url.Values{"head": {owner + ":" + head}, "base": {base}, "state": {"open"}}
		if _, err := ghAPI(token, "repos/"+repo+"/pulls?"+q.Encode(), &open); err == nil && len(open) > 0 {
			return open[0].Number, open[0].HTMLURL, base, nil
		}
	}
	return 0, "", base, fmt.Errorf("GitHub %d: %s", code, cmpOr(msg, http.StatusText(code)))
}

// ghPost POSTs JSON to a GitHub REST path, decoding the answer (an error's too) into v.
func ghPost(ctx context.Context, token, path string, in, v any) (int, error) {
	b, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, "POST", ghRESTURL+strings.TrimPrefix(path, "/"), bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", "application/json")
	resp, err := ghClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("GitHub: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	json.Unmarshal(body, v)
	return resp.StatusCode, nil
}

// resultsKey identifies a set of results: who reported, and when.
func resultsKey(r authapi.TaskResults) string {
	var k []string
	for _, c := range r.Columns {
		if c.Agent.Result != nil {
			k = append(k, c.Agent.Name+"@"+c.Agent.Result.Reported)
		}
	}
	for _, c := range r.Reviewers {
		k = append(k, c.Agent.Name+"@"+c.Agent.Result.Reported)
	}
	sort.Strings(k)
	return strings.Join(k, ",")
}

// afterFanIn runs when wait_agents saw the agents it waited for settle. When the task's fan-out
// is in (two or more results, nobody working, nothing picked) and this set of results hasn't been
// dealt with, it auto-picks a clear winner (the project's setting) or asks the user. It returns a
// note for the orchestrator ("" when there's nothing to say).
func (s *server) afterFanIn(ctx context.Context, task *thread) string {
	res := s.taskResults(task)
	if !res.Compare || !res.Settled || res.Pick != nil {
		return ""
	}
	key := resultsKey(res)
	task.mu.Lock()
	if task.meta.PickAsked == key {
		task.mu.Unlock()
		return ""
	}
	task.meta.PickAsked = key
	task.saveMeta()
	task.mu.Unlock()
	link := fmt.Sprintf("[the results](rux:thread/%s)", task.meta.ID)
	if res.Settings.Auto && res.Decision.Clear {
		p, err := s.pickAgent(ctx, task, res.Decision.Agent, "auto", res.Decision.Reason, true)
		if err == nil {
			out := fmt.Sprintf("\n\nAuto-pick (on for this project) kept %s's work: %s.", p.Agent, p.Reason)
			if p.PRURL != "" {
				out += " It opened PR #" + fmt.Sprint(p.PR) + ": " + p.PRURL + "."
			} else if p.Error != "" {
				out += " No PR: " + p.Error + "."
			}
			return out + " The other agents were stopped; their branches are kept. The user was notified and can switch the pick in " + link + ". Never merge: that's the user's."
		}
		res.Decision.Why = "auto-pick couldn't pick: " + err.Error()
	}
	why := res.Decision.Why
	if !res.Settings.Auto {
		why = "auto-pick is off for this project"
		if res.Decision.Clear {
			why += fmt.Sprintf("; %s looks like the winner (%s)", res.Decision.Agent, res.Decision.Reason)
		}
	}
	task.event(ruxEv("rux_pick_needed", "text", "needs your pick: "+why, "why", why))
	s.taskPoke(task.meta.ID)
	if s.hub.active() {
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(task)})
	}
	return "\n\nThe fan-out is in; the user picks (" + why + "). They were notified, with " + link + " to compare. Summarize the comparison for them and link it; don't pick for them: call pick_result only with the agent they name."
}

// userNamedLocked: the user's latest message in t names agent (as a word). t.mu is held.
func (t *thread) userNamedLocked(agent string) bool {
	for i := len(t.events) - 1; i >= 0 && i >= len(t.events)-2000; i-- {
		var se storedEvent
		if json.Unmarshal(t.events[i], &se) != nil || !bytes.Contains(se.Ev, []byte(`"rux_user"`)) {
			continue
		}
		var e struct{ Type, Text string }
		if json.Unmarshal(se.Ev, &e) != nil || e.Type != "rux_user" || strings.HasPrefix(e.Text, wakePrefix) {
			continue
		}
		return containsWord(strings.ToLower(e.Text), strings.ToLower(agent))
	}
	return false
}

// containsWord: w is in s, not as part of a longer name.
func containsWord(s, w string) bool {
	if w == "" {
		return false
	}
	isName := func(r byte) bool {
		return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.'
	}
	for i := 0; ; {
		j := strings.Index(s[i:], w)
		if j < 0 {
			return false
		}
		j += i
		end := j + len(w)
		before := j == 0 || !isName(s[j-1])
		after := end == len(s) || !isName(s[end]) || (s[end] == '.' && (end+1 == len(s) || !isName(s[end+1])))
		if before && after {
			return true
		}
		i = j + 1
	}
}

// pickResultTool is the orchestrator's pick_result. auto asks rux to pick by the project's
// auto-pick rules, which refuses when the setting is off or the winner isn't clear (or isn't
// agent). Without auto it relays the user's choice, and is refused unless the user's latest
// message names the agent.
func (s *server) pickResultTool(ctx context.Context, task *thread, agent, reason string, auto bool) (string, error) {
	agent = strings.TrimPrefix(strings.TrimSpace(agent), "@")
	if agent == "" {
		return "", errors.New("agent is required: the name of the agent whose work to keep")
	}
	if len(s.childrenOf(task)) == 0 {
		return "", errors.New("this thread has no agents to pick from")
	}
	res := s.taskResults(task)
	by := "orchestrator"
	if auto {
		if !res.Settings.Auto {
			return "", fmt.Errorf("auto-pick is off for this project: the user picks in the compare view ([the results](rux:thread/%s)). Ask them, and call pick_result without auto once they name an agent", task.meta.ID)
		}
		if !res.Decision.Clear {
			return "", fmt.Errorf("no clear winner (%s): ask the user to pick in [the results](rux:thread/%s)", res.Decision.Why, task.meta.ID)
		}
		if res.Decision.Agent != agent {
			return "", fmt.Errorf("by the auto-pick rules the winner is %s (%s), not %s; ask the user if you disagree", res.Decision.Agent, res.Decision.Reason, agent)
		}
		by, reason = "auto", cmpOr(res.Decision.Reason, reason)
	} else {
		task.mu.Lock()
		named := task.userNamedLocked(agent)
		task.mu.Unlock()
		if !named {
			return "", fmt.Errorf("only the user picks, unless auto-pick is on: ask them which agent's work to keep (the compare view is at [the results](rux:thread/%s)), then call pick_result with the agent they name", task.meta.ID)
		}
	}
	p, err := s.pickAgent(ctx, task, agent, by, reason, true)
	if err != nil {
		return "", err
	}
	out := "Picked " + p.Agent + "."
	if p.Merged != "" {
		out += fmt.Sprintf(" Its branch %s was merged into the task's branch %s in your checkout (%s).", p.From, p.Branch, p.Merged)
	}
	switch {
	case p.PRURL != "":
		out += fmt.Sprintf(" PR #%d is open from %s into %s: %s.", p.PR, p.Branch, p.Base, p.PRURL)
	case p.Error != "":
		out += " No PR: " + p.Error + "."
	}
	if len(p.Stopped) > 0 {
		out += " Stopped " + strings.Join(p.Stopped, ", ") + "."
	}
	return out + " The other agents' branches are kept. Never merge: that's the user's.", nil
}

// resultsText is the compare view as text, for task_results.
func resultsText(r authapi.TaskResults) string {
	var b strings.Builder
	if len(r.Columns) == 0 {
		return "No agent of this task has reported a result yet (agents call report_result when they finish)."
	}
	for _, rv := range r.Reviewers {
		fmt.Fprintf(&b, "Reviewer %s: %s\n", rv.Agent.Name, rv.Agent.Result.Summary)
		if v := rv.Review; v != nil {
			if v.Recommend != "" {
				fmt.Fprintf(&b, "  recommends %s", v.Recommend)
				if v.ClearlyBetter {
					b.WriteString(" (clearly better)")
				}
				b.WriteString("\n")
			}
			for _, t := range v.Take {
				fmt.Fprintf(&b, "  take: %s\n", t)
			}
		}
	}
	for _, c := range r.Columns {
		a := c.Agent
		fmt.Fprintf(&b, "\n%s (%s", a.Name, engineOfSummary(a))
		if a.Model != "" {
			b.WriteString(" · " + a.Model)
		}
		b.WriteString(")")
		if c.Picked {
			b.WriteString(" · PICKED")
		}
		if c.Recommended {
			b.WriteString(" · recommended")
		}
		b.WriteString("\n")
		if c.Working {
			b.WriteString("  still working, no result yet\n")
			continue
		}
		res := a.Result
		fmt.Fprintf(&b, "  %s: %s\n", cmpOr(res.Status, "reported"), strings.ReplaceAll(res.Summary, "\n", " "))
		if res.Tests != nil {
			fmt.Fprintf(&b, "  tests: %s", testsText(res.Tests))
			if len(res.Tests.Failing) > 0 {
				fmt.Fprintf(&b, "; failing: %s", strings.Join(res.Tests.Failing, ", "))
			}
			b.WriteString("\n")
		}
		if res.DiffStat != "" {
			fmt.Fprintf(&b, "  diff: %s", res.DiffStat)
			if c.Diff.Known {
				fmt.Fprintf(&b, " (%d lines)", c.Diff.Lines())
			}
			b.WriteString("\n")
		}
		if res.Branch != "" {
			fmt.Fprintf(&b, "  branch: %s\n", res.Branch)
		}
		if c.Score != nil {
			fmt.Fprintf(&b, "  score: %.1f\n", *c.Score)
		}
		for _, k := range c.ReviewRisks {
			fmt.Fprintf(&b, "  reviewer's risk: %s\n", k)
		}
		for _, k := range res.Risks {
			fmt.Fprintf(&b, "  own risk: %s\n", k)
		}
		cost := fmt.Sprintf("cost %s est.", usdText(a.Cost))
		if a.Usage != nil && covered(a.Usage.Plan) {
			cost += " (covered by plan)"
		}
		fmt.Fprintf(&b, "  %s · %s tokens · %s\n", cost, tokText(a.Tokens), (time.Duration(c.ElapsedMS) * time.Millisecond).Round(time.Second))
	}
	b.WriteString("\n")
	switch {
	case r.Pick != nil:
		fmt.Fprintf(&b, "%s.\n", strings.ToUpper(pickText(r.Pick)[:1])+pickText(r.Pick)[1:])
	case r.Settings.Auto && r.Decision.Clear:
		fmt.Fprintf(&b, "Auto-pick is on: %s is the clear winner (%s); pick_result with auto: true keeps it.\n", r.Decision.Agent, r.Decision.Reason)
	case r.Settings.Auto:
		fmt.Fprintf(&b, "Auto-pick is on, but there's no clear winner: %s. The user picks.\n", r.Decision.Why)
	default:
		b.WriteString("Auto-pick is off for this project: the user picks in the compare view.\n")
	}
	fmt.Fprintf(&b, "Link the comparison for the user as [the results](rux:thread/%s).", r.Task)
	return b.String()
}

// engineOfSummary is an agent's engine as start_thread names them.
func engineOfSummary(a authapi.AgentSummary) string {
	switch a.Engine {
	case "codex", "harness":
		return a.Engine
	}
	return "claude-code"
}

// clipList keeps at most n items of l, each at most w characters.
func clipList(l []string, n, w int) []string {
	var out []string
	for _, x := range l {
		if x = strings.TrimSpace(x); x != "" && len(out) < n {
			out = append(out, clipText(x, w))
		}
	}
	return out
}

// cleanReview bounds a reviewer's verdict; nil when it says nothing.
func cleanReview(r *authapi.AgentReview) *authapi.AgentReview {
	if r == nil {
		return nil
	}
	r.Recommend = strings.TrimPrefix(strings.TrimSpace(r.Recommend), "@")
	r.Take = clipList(r.Take, 20, 500)
	if len(r.Scores) > 20 {
		r.Scores = nil
	}
	for k, v := range r.Scores {
		r.Scores[k] = min(max(v, 0), 10)
	}
	if len(r.Risks) > 20 {
		r.Risks = nil
	}
	for k, v := range r.Risks {
		if v = clipList(v, 20, 500); len(v) == 0 {
			delete(r.Risks, k)
		} else {
			r.Risks[k] = v
		}
	}
	if r.Recommend == "" && len(r.Scores) == 0 && len(r.Risks) == 0 && len(r.Take) == 0 {
		return nil
	}
	return r
}
