package rux

// Multi-agent threads, phase 2 (#53; docs/rux/lead-and-sub-agents.md): results, the compare view
// and picking.
//
// After a fan-out each agent has reported its result (report_result). The compare view puts them
// side by side (authapi.BuildResults: tests, diff size, the reviewer's verdict and risks, cost and
// time), and a pick keeps one agent's work: it opens a PR from the branch rux made for that agent
// (or, for an agent in the task's guest, from the task's own ref rux/task-<id>; or it only marks
// it chosen), interrupts the other agents and leaves their branches alone. Nothing here merges a
// PR or deletes a branch. What a pick rests on (the user's consent, the pinned base and refs, the
// evidence rux works out itself, one pick at a time) is in pick.go.
//
// Auto-pick is a project setting, off by default. When a wait_agents call sees a fan-out finish
// (two or more results, nobody still working), rux either picks the clear winner (the setting is
// on and authapi.Decide finds one on rux's own evidence), asks the user to confirm the winner the
// agents' reports suggest, or asks the user to pick, with a notification and the compare link,
// once per set of results. The orchestrator's pick_result asks the user the same way.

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
	res := authapi.BuildResults(authapi.ResultsInput{Task: m.ID, Agents: r.Agents, Pick: m.Pick, Settings: set, Repo: repo, Base: base})
	if m.PickPin != nil {
		res.BaseCommit = m.PickPin.BaseCommit
	}
	for _, c := range res.Columns {
		if c.Agent.Placement == "shared" {
			res.TaskRef = taskRef(m.ID)
		}
	}
	if ap := m.PickApproval; ap != nil {
		if at, err := time.Parse(time.RFC3339, ap.Created); err == nil && time.Since(at) <= approvalTTL {
			res.Approval = ap
		}
	}
	res.Picking = s.picking(m.ID)
	return res
}

// pickTarget is where a pick's PR goes for task m: the GitHub repo (owner/name, or ""), the base
// branch ("" for the repo's default), as the task pinned them when it started (else as its
// project says now), and the project's auto-pick settings.
func (s *server) pickTarget(m *threadMeta) (repo, base string, set authapi.PickSettings) {
	repo, base = s.projectTarget(m)
	if p := m.PickPin; p != nil {
		repo, base = p.Repo, p.Base
	}
	s.mu.Lock()
	if p := s.projects[m.Project]; p != nil {
		set = authapi.PickSettings{Auto: p.AutoPick, MaxLines: p.AutoPickMaxLines, TrustReviewer: p.AutoPickReviewer}
	}
	s.mu.Unlock()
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

// handlePick is POST /api/threads/{id}/pick, the user's pick, on the owner's listener (friends and
// guests can't reach it):
//   - {"agent": NAME, "reason": "…", "pr": true, "commit": SHA}: pick an agent's work. pr false
//     only marks it chosen; by default a PR is opened. commit, when given, is the agent's commit
//     the user saw: the pick is refused if it moved.
//   - {"approval": ID} confirms the pick the orchestrator (or auto-pick) asked for, as it was
//     shown; with "decline": true it's declined. Either way the approval is used up.
func (s *server) handlePick(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	var req struct {
		Agent, Reason, Commit, Approval string
		Decline                         bool
		PR                              *bool `json:"pr"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	var p *authapi.TaskPick
	var err error
	if req.Approval != "" {
		p, err = s.confirmPick(r.Context(), t, req.Approval, req.Decline)
		if err == nil && p == nil {
			writeJSONResp(w, 200, map[string]any{"declined": true})
			return
		}
	} else {
		p, err = s.pick(r.Context(), t, pickRequest{Agent: req.Agent, By: "user", Reason: strings.TrimSpace(req.Reason), PR: req.PR == nil || *req.PR,
			Commit: strings.TrimSpace(req.Commit)})
	}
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

// pickAgent picks agent name's work in task: pick, with the commit as it is now.
func (s *server) pickAgent(ctx context.Context, task *thread, name, by, reason string, wantPR bool) (*authapi.TaskPick, error) {
	return s.pick(ctx, task, pickRequest{Agent: name, By: by, Reason: reason, PR: wantPR})
}

// pick makes a pick, one at a time per task.
func (s *server) pick(ctx context.Context, task *thread, req pickRequest) (*authapi.TaskPick, error) {
	release, err := s.lockPick(ctx, task.meta.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	return s.pickLocked(ctx, task, req)
}

// pickLocked keeps an agent's work in task; the task's pick lock is held. It works out the agent's
// commit itself (refused if it isn't the one the picker saw), and:
//   - for an agent in the task's guest, builds the task's ref from the pinned base and that commit
//     in a worktree of its own, and pushes that ref alone (to the pinned repo);
//   - for one with its own guest, takes the branch rux made for it as the PR's head.
//
// Then it opens a PR into the pinned base (when wanted, on GitHub, with a head), or updates the
// task's PR when the head is the same and closes the earlier PR with a note when it isn't;
// interrupts the other agents' turns, keeps their branches, and records the pick with a note in
// the task's log (which notifies the user, unless they picked). The same commit picked again is
// the same pick. It never merges a PR.
func (s *server) pickLocked(ctx context.Context, task *thread, req pickRequest) (*authapi.TaskPick, error) {
	c, a, err := s.pickableAgent(task, req.Agent)
	if err != nil {
		return nil, err
	}
	pin := s.ensurePin(ctx, task)
	cand, err := s.candidateOf(ctx, task, c, pin)
	if err != nil {
		return nil, err
	}
	if req.Commit != "" && req.Commit != cand.Commit {
		return nil, fmt.Errorf("%s's work changed since (its commit is %s now, not %s): look again, then pick", a.Name, cmpOr(shortSHA(cand.Commit), "unknown"), shortSHA(req.Commit))
	}
	head := cand.Head
	if cand.Shared {
		head = taskRef(task.meta.ID)
	}
	if ap := req.Approval; ap != nil && (ap.AgentID != a.ID || ap.Commit != cand.Commit || ap.Head != head || ap.Base != pin.Base || ap.Repo != pin.Repo) {
		return nil, fmt.Errorf("picking %s isn't what you confirmed any more (its commit, branch or the PR's base changed): look again, then pick", a.Name)
	}
	m := task.view()
	prev := m.Pick
	if prev != nil && prev.AgentID == a.ID && cand.Commit != "" && prev.Commit == cand.Commit && (prev.PR > 0 || !req.PR) {
		return prev, nil // already picked: the same commit is the same pick
	}
	task.mu.Lock()
	cutShort := task.meta.PickBusy
	task.meta.PickBusy = &pickBusy{Agent: a.Name, By: req.By, Started: time.Now().UTC()}
	task.saveMeta()
	task.mu.Unlock()
	defer func() {
		task.mu.Lock()
		task.meta.PickBusy = nil
		task.saveMeta()
		task.mu.Unlock()
	}()
	if cutShort != nil {
		task.event(ruxEv("rux_setup", "text", "the last pick (of "+cutShort.Agent+") was cut short; this one starts over from the base"))
	}
	p := &authapi.TaskPick{Agent: a.Name, AgentID: a.ID, Commit: cand.Commit, Base: pin.Base, By: req.By, Asked: req.Asked,
		Reason: clipText(req.Reason, 500), At: time.Now().UTC().Format(time.RFC3339)}
	if prev != nil && prev.Agent != a.Name {
		p.Previous = prev.Agent
	}
	wantPR := req.PR
	if cand.Shared {
		if pin.BaseCommit == "" {
			return nil, errors.New("rux couldn't pin the task's base commit (its checkout isn't readable now): wake the task and pick again")
		}
		if cand.Commit == "" {
			return nil, fmt.Errorf("rux can't find %s's commit on %s in the task's checkout", a.Name, cand.Head)
		}
		mr, err := s.buildTaskRef(ctx, task, a.Name, cand.Head, head, pin.BaseCommit, cand.Commit)
		if err != nil {
			var ce *conflictError
			if errors.As(err, &ce) && req.By != "auto" { // auto-pick asks the user itself (afterFanIn)
				task.event(ruxEv("rux_pick_needed", "text", "picking "+a.Name+" stopped: "+err.Error(), "why", "conflict"))
				s.taskPoke(task.meta.ID)
			}
			return nil, err
		}
		p.From, p.Merged, p.Branch, p.Head = cand.Head, mr.How, head, mr.Head
		if wantPR && pin.Repo != "" && s.gh.enabled() {
			if err := s.pushTaskRef(ctx, task, pin, head, mr.Head, pin.Pushed); err != nil {
				p.Error, wantPR = "couldn't push "+head+": "+err.Error(), false
			}
		}
	} else {
		p.Branch, p.Head = head, cand.Commit
		if head != "" {
			if err := s.checkPickRef(task, pin, head, false); err != nil {
				p.Error, wantPR = err.Error(), false
			}
		}
	}
	if wantPR {
		switch {
		case pin.Repo == "":
			p.Error = "the project isn't a GitHub repo, so it's marked chosen"
		case head == "":
			p.Error = a.Name + " has no branch rux made for it, so it's marked chosen"
		case !s.gh.enabled():
			p.Error = "GitHub is off on this authority, so it's marked chosen"
		case prev != nil && prev.PR > 0 && prev.Branch == head:
			// The same head (the task's ref, rebuilt): its PR now shows the new pick.
			p.PR, p.PRURL, p.Base = prev.PR, prev.PRURL, prev.Base
			s.notePR(ctx, pin.Repo, prev.PR, "rux: the pick changed to "+a.Name+"'s work (commit "+shortSHA(cand.Commit)+"); this branch was rebuilt from the base and that commit.",
				map[string]any{"title": prTitle(&m, a), "body": prBody(&m, a, p)})
		default:
			n, u, b, err := s.openPR(ctx, pin.Repo, head, pin.Base, prTitle(&m, a), prBody(&m, a, p))
			if err != nil {
				p.Error = "couldn't open a PR: " + err.Error()
			} else {
				p.PR, p.PRURL, p.Base = n, u, b
				if prev != nil && prev.PR > 0 && prev.PR != n {
					s.closePR(ctx, pin.Repo, prev.PR, fmt.Sprintf("rux: the pick changed to %s's work, in #%d; closing this one (nothing was merged).", a.Name, n))
				}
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
	if ap := task.meta.PickApproval; ap != nil && ap.AgentID != a.ID {
		task.meta.PickApproval = nil // a pick asked for another agent is moot now
	}
	task.saveMeta()
	task.mu.Unlock()
	task.event(ruxEv("rux_pick", "agent", p.Agent, "id", p.AgentID, "by", p.By, "reason", p.Reason, "branch", p.Branch, "commit", p.Commit,
		"pr", p.PR, "pr_url", p.PRURL, "error", p.Error, "previous", p.Previous, "text", pickText(p)))
	s.taskPoke(task.meta.ID)
	if s.hub.active() {
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(task)})
	}
	return p, nil
}

// notePR comments on PR n and updates its title and body (patch); errors are only logged in the
// pick's PR, since the pick stands.
func (s *server) notePR(ctx context.Context, repo string, n int, note string, patch map[string]any) {
	token, err := s.gh.ghToken()
	if err != nil {
		return
	}
	if patch != nil {
		ghSend(ctx, token, "PATCH", fmt.Sprintf("repos/%s/pulls/%d", repo, n), patch, &struct{}{})
	}
	ghSend(ctx, token, "POST", fmt.Sprintf("repos/%s/issues/%d/comments", repo, n), map[string]any{"body": note}, &struct{}{})
}

// closePR closes PR n with a note. It never merges it.
func (s *server) closePR(ctx context.Context, repo string, n int, note string) {
	s.notePR(ctx, repo, n, note, map[string]any{"state": "closed"})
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
		s += fmt.Sprintf(" · on %s · PR #%d", p.Branch, p.PR)
	case p.PR > 0:
		s += fmt.Sprintf(" · PR #%d", p.PR)
	case p.Merged != "" && p.Error == "":
		s += " · on " + p.Branch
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
		fmt.Fprintf(&b, "\nThis branch is the task's own: the task's base plus `%s` at %s (%s), built by rux in a worktree of its own. ", p.From, shortSHA(p.Commit), p.Merged)
	} else if p.Commit != "" {
		fmt.Fprintf(&b, "\nPicked at commit %s. ", shortSHA(p.Commit))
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
	return ghSend(ctx, token, "POST", path, in, v)
}

// ghSend sends JSON to a GitHub REST path with method, decoding the answer into v.
func ghSend(ctx context.Context, token, method, path string, in, v any) (int, error) {
	b, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, method, ghRESTURL+strings.TrimPrefix(path, "/"), bytes.NewReader(b))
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
// dealt with, it works out each agent's commit and diff (and, with auto-pick on, runs the tests
// itself when it simply can), then auto-picks a clear winner on that evidence, asks the user to
// confirm the winner the agents' own reports suggest, or asks the user to pick. It returns a note
// for the orchestrator ("" when there's nothing to say).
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
	verifyNote := s.gatherEvidence(ctx, task, res.Settings.Auto)
	res = s.taskResults(task)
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
	if verifyNote != "" && res.Settings.Auto {
		why += " (" + verifyNote + ")"
	}
	if res.Settings.Auto && res.Decision.Suggest != "" {
		if _, err := s.requestPick(ctx, task, res.Decision.Suggest, res.Decision.SuggestReason, "auto"); err == nil {
			return fmt.Sprintf("\n\nThe fan-out is in. By the agents' own reports %s looks like the winner (%s), but auto-pick picks only on evidence rux works out itself (%s), so the user was asked to confirm picking %s, with %s to compare. Summarize the comparison for them and link it; only their confirmation picks.",
				res.Decision.Suggest, res.Decision.SuggestReason, why, res.Decision.Suggest, link)
		}
	}
	if !res.Settings.Auto {
		why = "auto-pick is off for this project"
		if res.Decision.Suggest != "" {
			why += fmt.Sprintf("; %s looks like the winner (%s)", res.Decision.Suggest, res.Decision.SuggestReason)
		}
	}
	task.event(ruxEv("rux_pick_needed", "text", "needs your pick: "+why, "why", why))
	s.taskPoke(task.meta.ID)
	if s.hub.active() {
		s.hub.publish(authapi.PackEvent{Type: authapi.EventThreadStatus, Data: s.summaryOf(task)})
	}
	return "\n\nThe fan-out is in; the user picks (" + why + "). They were notified, with " + link + " to compare. Summarize the comparison for them and link it; don't pick for them. If they tell you which agent's work to keep, call pick_result with it: that puts a confirm card in front of them, and only their tap picks."
}

// gatherEvidence works out the commit and diff of each implementer of task that reported, and
// with tests (auto-pick on) runs their tests itself when it simply can. It returns why it didn't
// run the tests, or "".
func (s *server) gatherEvidence(ctx context.Context, task *thread, tests bool) string {
	pin := s.ensurePin(ctx, task)
	cands := map[*thread]candidate{}
	for _, c := range s.childrenOf(task) {
		m := c.view()
		c.mu.Lock()
		a := s.agentSummaryLocked(c)
		c.mu.Unlock()
		if m.Result == nil || m.Archived || authapi.IsReviewer(a) {
			continue
		}
		cand, err := s.candidateOf(ctx, task, c, pin)
		if err != nil {
			c.mu.Lock()
			c.meta.Evidence = &authapi.PickEvidence{Error: err.Error(), At: time.Now().UTC().Format(time.RFC3339)}
			c.saveMeta()
			c.mu.Unlock()
			return err.Error()
		}
		cands[c] = cand
	}
	if !tests || len(cands) < 2 {
		return ""
	}
	return s.verifyTests(ctx, task, cands)
}

// pickResultTool is the orchestrator's pick_result. Only the user picks: without auto it asks
// them to confirm picking agent (a card in the app; their tap picks). With auto it picks by the
// project's auto-pick rules when the setting is on and rux's own evidence makes agent the clear
// winner, and otherwise asks the user the same way. Nothing the orchestrator or an agent writes
// counts as the user's consent.
func (s *server) pickResultTool(ctx context.Context, task *thread, agent, reason string, auto bool) (string, error) {
	agent = strings.TrimPrefix(strings.TrimSpace(agent), "@")
	if agent == "" {
		return "", errors.New("agent is required: the name of the agent whose work to keep")
	}
	if len(s.childrenOf(task)) == 0 {
		return "", errors.New("this thread has no agents to pick from")
	}
	asked := "orchestrator"
	if auto {
		res := s.taskResults(task)
		if !res.Settings.Auto {
			return "", fmt.Errorf("auto-pick is off for this project: the user picks in the compare view ([the results](rux:thread/%s)). Ask them; once they name an agent, call pick_result without auto to put a confirm card in front of them", task.meta.ID)
		}
		if res.Decision.Clear && res.Decision.Agent != agent {
			return "", fmt.Errorf("by the auto-pick rules the winner is %s (%s), not %s; ask the user if you disagree", res.Decision.Agent, res.Decision.Reason, agent)
		}
		if res.Decision.Clear {
			p, err := s.pickAgent(ctx, task, agent, "auto", res.Decision.Reason, true)
			if err != nil {
				return "", err
			}
			return pickToolText(p), nil
		}
		asked = "auto"
	}
	ap, err := s.requestPick(ctx, task, agent, reason, asked)
	if err != nil {
		return "", err
	}
	out := "Asked the user to confirm picking " + approvalText(ap) + ". "
	if asked == "auto" {
		out = "Auto-pick picks only on evidence rux works out itself, and that doesn't make " + agent + " the clear winner, so the user was asked to confirm picking " + approvalText(ap) + ". "
	}
	return out + fmt.Sprintf("Nothing is picked until they tap confirm in the app ([the results](rux:thread/%s)); you'll get a message when they answer. Don't ask again meanwhile, and never merge.", task.meta.ID), nil
}

// pickToolText is a pick as pick_result tells the orchestrator.
func pickToolText(p *authapi.TaskPick) string {
	out := "Picked " + p.Agent + "."
	if p.Merged != "" {
		out += fmt.Sprintf(" Its commit %s (on %s) went onto the task's branch %s, built from the base in a worktree of its own (%s); your checkout wasn't touched.", shortSHA(p.Commit), p.From, p.Branch, p.Merged)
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
	return out + " The other agents' branches are kept. Never merge: that's the user's."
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
			fmt.Fprintf(&b, "  tests (as it reported them): %s", testsText(res.Tests))
			if len(res.Tests.Failing) > 0 {
				fmt.Fprintf(&b, "; failing: %s", strings.Join(res.Tests.Failing, ", "))
			}
			b.WriteString("\n")
		}
		if c.Verified != nil {
			v := "fail"
			if *c.Verified {
				v = "pass"
			}
			fmt.Fprintf(&b, "  tests (rux ran %s): %s\n", a.Evidence.Tests.Cmd, v)
		}
		switch {
		case c.Diff.Known:
			fmt.Fprintf(&b, "  diff (from git): +%d -%d in %d files (%d lines)", c.Diff.Added, c.Diff.Deleted, c.Diff.Files, c.Diff.Lines())
			if res.DiffStat != "" {
				fmt.Fprintf(&b, "; it reported %s", res.DiffStat)
			}
			b.WriteString("\n")
		case res.DiffStat != "":
			fmt.Fprintf(&b, "  diff (as it reported it): %s\n", res.DiffStat)
		}
		if a.WorkBranch != "" {
			fmt.Fprintf(&b, "  branch: %s", a.WorkBranch)
			if a.Evidence != nil && a.Evidence.Commit != "" {
				fmt.Fprintf(&b, " at %s", shortSHA(a.Evidence.Commit))
			}
			b.WriteString("\n")
		} else if res.Branch != "" {
			fmt.Fprintf(&b, "  branch (as it reported it): %s\n", res.Branch)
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
	case r.Approval != nil:
		fmt.Fprintf(&b, "Waiting for the user to confirm picking %s.\n", approvalText(r.Approval))
	case r.Settings.Auto && r.Decision.Clear:
		fmt.Fprintf(&b, "Auto-pick is on: %s is the clear winner on rux's own evidence (%s); pick_result with auto: true keeps it.\n", r.Decision.Agent, r.Decision.Reason)
	case r.Settings.Auto:
		fmt.Fprintf(&b, "Auto-pick is on, but there's no clear winner on rux's own evidence: %s. The user picks.\n", r.Decision.Why)
	default:
		b.WriteString("Auto-pick is off for this project: the user picks in the compare view.\n")
	}
	if r.Pick == nil && r.Decision.Suggest != "" {
		fmt.Fprintf(&b, "By the agents' own reports (advisory) %s looks like the winner: %s.\n", r.Decision.Suggest, r.Decision.SuggestReason)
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
