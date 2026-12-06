package rux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Schedules are crons on an authority (docs/rux/schedules.md). At each time a schedule names,
// the authority that keeps it either runs a rux action on its host for a project (in the
// project manager's thread, else the lead's, where its run card shows and whose agent is told
// how it ended), or starts a thread in a project with the schedule's prompt.
//
// They're kept by the pack leader unless another authority is asked for: rux schedule and the
// lead's schedules tool go through scheduleDo, which forwards to that member over the pack's
// authenticated channel (POST /quorum/schedules). A run that's due while the authority is down
// is skipped, not caught up. A schedule whose last thread is still working, or whose last action
// run hasn't ended, skips its turn rather than piling up.

// scheduleNow is the clock (tests set it).
var scheduleNow = time.Now

type scheduleStore struct {
	mu    sync.Mutex
	path  string
	items map[string]*authapi.Schedule
	specs map[string]cronSpec
}

// schedules is the server's store, read from the data dir the first time it's used.
func (s *server) schedules() *scheduleStore {
	s.schedOnce.Do(func() {
		st := &scheduleStore{path: filepath.Join(s.dataDir, "schedules.json"), items: map[string]*authapi.Schedule{}, specs: map[string]cronSpec{}}
		var file struct {
			Schedules []*authapi.Schedule `json:"schedules"`
		}
		if b, err := os.ReadFile(st.path); err == nil {
			if err := json.Unmarshal(b, &file); err != nil {
				log.Printf("schedules: can't read %s: %v", st.path, err)
			}
		}
		now := scheduleNow()
		for _, sc := range file.Schedules {
			spec, err := parseCron(sc.Cron)
			if sc.ID == "" || err != nil {
				log.Printf("schedules: dropping %q: %v", sc.ID, err)
				continue
			}
			st.items[sc.ID], st.specs[sc.ID] = sc, spec
			st.plan(sc, now) // runs missed while it was down are skipped
		}
		s.sched = st
	})
	return s.sched
}

// plan sets when sc fires next, after now.
func (st *scheduleStore) plan(sc *authapi.Schedule, now time.Time) {
	sc.Next = time.Time{}
	if sc.Paused {
		return
	}
	var last time.Time
	if sc.Last != nil {
		last = sc.Last.At
	}
	sc.Next = st.specs[sc.ID].next(now, last)
}

func (st *scheduleStore) saveLocked() error {
	list := st.sortedLocked()
	b, _ := json.MarshalIndent(map[string]any{"schedules": list}, "", "  ")
	return writeFileAtomic(st.path, b)
}

func (st *scheduleStore) sortedLocked() []*authapi.Schedule {
	list := make([]*authapi.Schedule, 0, len(st.items))
	for _, sc := range st.items {
		list = append(list, sc)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.Before(list[j].Created) })
	return list
}

// findLocked is the schedule with this id, or the one schedule with this name.
func (st *scheduleStore) findLocked(ref string) (*authapi.Schedule, error) {
	ref = strings.TrimSpace(ref)
	if sc := st.items[ref]; sc != nil {
		return sc, nil
	}
	var hit *authapi.Schedule
	for _, sc := range st.items {
		if sc.Name != "" && strings.EqualFold(sc.Name, ref) {
			if hit != nil {
				return nil, &reqError{409, fmt.Sprintf("two schedules are named %q: use the id", ref)}
			}
			hit = sc
		}
	}
	if hit == nil {
		return nil, &reqError{404, fmt.Sprintf("no schedule %q (rux schedule ls lists them)", ref)}
	}
	return hit, nil
}

// ---- where schedules live ----

// scheduleHome is the authority that keeps schedules when none is asked for: the pack's leader,
// else this one.
func (s *server) scheduleHome() (string, error) {
	if s.node != nil && s.node.InPack() {
		if l, _ := s.node.Leader(); l != "" {
			return l, nil
		}
		return "", &reqError{503, "the pack has no leader right now; name the authority that keeps the schedule (--authority)"}
	}
	return s.authName(), nil
}

// scheduleDo runs op on the authority it names (default: scheduleHome), forwarding it there
// when that's another member of the pack.
func (s *server) scheduleDo(ctx context.Context, op authapi.ScheduleOp) (json.RawMessage, error) {
	target := strings.TrimSpace(op.Authority)
	if target == "" {
		var err error
		if target, err = s.scheduleHome(); err != nil {
			return nil, err
		}
	}
	if target == s.authName() || s.node == nil || !s.node.InPack() {
		if target != s.authName() {
			return nil, &reqError{404, fmt.Sprintf("no authority %s: this one (%s) isn't in a pack", target, s.authName())}
		}
		out, err := s.scheduleLocal(ctx, op)
		if err != nil {
			return nil, err
		}
		b, _ := json.Marshal(out)
		return b, nil
	}
	op.Authority = target
	var out json.RawMessage
	if err := s.quorumCall(ctx, target, "/quorum/schedules", op, &out); err != nil {
		return nil, fmt.Errorf("on %s: %w", target, err)
	}
	return out, nil
}

// handleQuorumSchedules is POST /quorum/schedules: an op another member of the pack forwards to
// the schedules kept here.
func (s *server) handleQuorumSchedules(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.node.Authenticate(r); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var op authapi.ScheduleOp
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&op) != nil {
		httpErr(w, 400, "bad request")
		return
	}
	out, err := s.scheduleLocal(r.Context(), op)
	if err != nil {
		httpErr(w, errorCode(err), err.Error())
		return
	}
	writeJSONResp(w, 200, out)
}

// handleSchedules is GET /api/schedules[?authority=NAME] (the list) and POST /api/schedules with
// an authapi.ScheduleOp.
func (s *server) handleSchedules(w http.ResponseWriter, r *http.Request) {
	op := authapi.ScheduleOp{Op: "list", Authority: r.URL.Query().Get("authority")}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&op); err != nil {
			httpErr(w, 400, "bad JSON")
			return
		}
		if op.Schedule != nil && op.Op == "add" {
			op.Schedule.CreatedBy = "user"
		}
	}
	out, err := s.scheduleDo(r.Context(), op)
	if err != nil {
		httpErr(w, errorCode(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(out)
}

// ---- the ops ----

// scheduleLocal runs op on the schedules kept here. list returns []Schedule, run a ScheduleRun,
// the others the schedule.
func (s *server) scheduleLocal(ctx context.Context, op authapi.ScheduleOp) (any, error) {
	st := s.schedules()
	now := scheduleNow()
	switch op.Op {
	case "", "list":
		st.mu.Lock()
		list := st.sortedLocked()
		out := make([]authapi.Schedule, len(list))
		for i, sc := range list {
			out[i] = *sc
			out[i].Authority = s.authName()
		}
		st.mu.Unlock()
		return out, nil
	case "add":
		if op.Schedule == nil {
			return nil, &reqError{400, "add needs a schedule"}
		}
		sc := *op.Schedule
		spec, err := s.checkSchedule(&sc)
		if err != nil {
			return nil, err
		}
		sc.ID, sc.Created, sc.Updated, sc.Last, sc.Authority = "sch-"+randHex(4), now, now, nil, ""
		sc.CreatedBy = cmpOr(sc.CreatedBy, "user")
		st.mu.Lock()
		defer st.mu.Unlock()
		if sc.Name != "" {
			for _, o := range st.items {
				if strings.EqualFold(o.Name, sc.Name) {
					return nil, &reqError{409, fmt.Sprintf("a schedule is already named %q", sc.Name)}
				}
			}
		}
		st.items[sc.ID], st.specs[sc.ID] = &sc, spec
		st.plan(&sc, now)
		if err := st.saveLocked(); err != nil {
			return nil, err
		}
		out := sc
		out.Authority = s.authName()
		return out, nil
	case "update", "pause", "resume":
		st.mu.Lock()
		defer st.mu.Unlock()
		sc, err := st.findLocked(op.ID)
		if err != nil {
			return nil, err
		}
		next := *sc
		switch op.Op {
		case "pause":
			next.Paused = true
		case "resume":
			next.Paused = false
		default:
			if op.Schedule == nil && len(op.Clear) == 0 && len(op.DropArgs) == 0 {
				return nil, &reqError{400, "update needs the fields to change"}
			}
			if err := clearSchedule(&next, op.Clear, op.DropArgs); err != nil {
				return nil, err
			}
			if op.Schedule != nil {
				mergeSchedule(&next, op.Schedule)
			}
		}
		spec, err := s.checkSchedule(&next)
		if err != nil {
			return nil, err
		}
		if next.Name != "" {
			for _, o := range st.items {
				if o.ID != next.ID && strings.EqualFold(o.Name, next.Name) {
					return nil, &reqError{409, fmt.Sprintf("a schedule is already named %q", next.Name)}
				}
			}
		}
		next.Updated = now
		*sc = next
		st.specs[sc.ID] = spec
		st.plan(sc, now)
		if err := st.saveLocked(); err != nil {
			return nil, err
		}
		out := *sc
		out.Authority = s.authName()
		return out, nil
	case "remove":
		st.mu.Lock()
		defer st.mu.Unlock()
		sc, err := st.findLocked(op.ID)
		if err != nil {
			return nil, err
		}
		delete(st.items, sc.ID)
		delete(st.specs, sc.ID)
		if err := st.saveLocked(); err != nil {
			return nil, err
		}
		out := *sc
		out.Authority = s.authName()
		return out, nil
	case "run":
		st.mu.Lock()
		sc, err := st.findLocked(op.ID)
		var id string
		if err == nil {
			id = sc.ID
		}
		st.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return s.fireSchedule(ctx, id, true), nil
	}
	return nil, &reqError{400, fmt.Sprintf("unknown op %q (list, add, update, pause, resume, remove, run)", op.Op)}
}

// clearSchedule empties the fields named in clear and drops the named action arguments.
func clearSchedule(sc *authapi.Schedule, clear, drop []string) error {
	for _, f := range clear {
		switch strings.ToLower(strings.TrimSpace(f)) {
		case "name":
			sc.Name = ""
		case "title":
			sc.Title = ""
		case "model":
			sc.Model = ""
		case "effort":
			sc.Effort = ""
		case "args":
			sc.Args = nil
		default:
			return &reqError{400, fmt.Sprintf("can't clear %q: only %s (change cron, project, prompt or action instead)", f, strings.Join(authapi.ScheduleClearable, ", "))}
		}
	}
	if len(drop) > 0 && len(sc.Args) > 0 {
		args := map[string]string{}
		for k, v := range sc.Args {
			args[k] = v
		}
		for _, k := range drop {
			k = strings.TrimPrefix(strings.TrimSpace(k), "--")
			if _, ok := args[k]; !ok {
				return &reqError{400, fmt.Sprintf("the schedule has no argument %q", k)}
			}
			delete(args, k)
		}
		sc.Args = args
	} else if len(drop) > 0 {
		return &reqError{400, "the schedule has no arguments to drop"}
	}
	return nil
}

// mergeSchedule sets the fields of patch that are set on sc. Args merge by name; switching kind
// (an action for a prompt, or the other way) leaves the old kind's fields to checkSchedule to drop.
func mergeSchedule(sc, patch *authapi.Schedule) {
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	switched := patch.Kind != "" && patch.Kind != sc.Kind
	if switched {
		sc.Args = nil // the old action's arguments don't carry over
	}
	set(&sc.Name, patch.Name)
	set(&sc.Cron, patch.Cron)
	set(&sc.Kind, patch.Kind)
	set(&sc.Project, patch.Project)
	set(&sc.Action, patch.Action)
	set(&sc.Prompt, patch.Prompt)
	set(&sc.Title, patch.Title)
	set(&sc.Model, patch.Model)
	set(&sc.Effort, patch.Effort)
	if len(patch.Args) > 0 {
		args := map[string]string{}
		for k, v := range sc.Args { // empty after a switch of kind
			args[k] = v
		}
		for k, v := range patch.Args {
			args[k] = v
		}
		sc.Args = args
	}
}

// checkSchedule validates sc, and resolves its project to an id.
func (s *server) checkSchedule(sc *authapi.Schedule) (cronSpec, error) {
	sc.Name, sc.Cron, sc.Kind = strings.TrimSpace(sc.Name), strings.TrimSpace(sc.Cron), strings.TrimSpace(sc.Kind)
	spec, err := parseCron(sc.Cron)
	if err != nil {
		return spec, &reqError{400, "cron: " + err.Error()}
	}
	pid, err := s.scheduleProject(sc.Project)
	if err != nil {
		return spec, err
	}
	sc.Project = pid
	switch sc.Kind {
	case authapi.ScheduleThread:
		sc.Prompt = strings.TrimSpace(sc.Prompt)
		if sc.Prompt == "" {
			return spec, &reqError{400, "a thread schedule needs the prompt the thread starts with"}
		}
		sc.Action, sc.Args = "", nil
	case authapi.ScheduleAction:
		sc.Prompt, sc.Title, sc.Model, sc.Effort = "", "", "", ""
		if _, err := s.scheduledAction(sc); err != nil {
			return spec, err
		}
	default:
		return spec, &reqError{400, `kind is "action" (a rux action on the host) or "thread" (a thread with a prompt)`}
	}
	return spec, nil
}

// scheduleProject resolves a project by id or name.
func (s *server) scheduleProject(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", &reqError{400, "say which project it's for (its id, such as owner/repo, or its name)"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.projects[ref]; p != nil {
		return p.ID, nil
	}
	for _, p := range s.projects {
		if strings.EqualFold(p.Name, ref) {
			return p.ID, nil
		}
	}
	return "", &reqError{404, fmt.Sprintf("no project %q on authority %s (rux project ls lists them)", ref, s.authName())}
}

// scheduledAction is the action sc runs, checked: enabled for its project, with its secrets, and
// arguments the manifest takes (file arguments can't be scheduled: there's no guest to send them).
func (s *server) scheduledAction(sc *authapi.Schedule) (*toolSpec, error) {
	sc.Action = strings.TrimSpace(sc.Action)
	if sc.Action == "" {
		return nil, &reqError{400, "an action schedule needs the action's name (rux action lists them)"}
	}
	tools, _ := s.toolsFor(sc.Project)
	var spec *toolSpec
	for _, t := range tools {
		if t.Name == sc.Action {
			spec = t
		}
	}
	if spec == nil {
		return nil, &reqError{404, fmt.Sprintf("no action %q is enabled for project %s (turn it on in the project's settings)", sc.Action, sc.Project)}
	}
	if len(spec.Missing) > 0 {
		return nil, &reqError{412, fmt.Sprintf("action %s needs the secret %s, which rix on the host doesn't have (rix secret set %s)", spec.Name, strings.Join(spec.Missing, ", "), spec.Missing[0])}
	}
	for k := range sc.Args {
		found := false
		for _, a := range spec.Args {
			if a.Name == k {
				found = true
				if a.Type == "file" {
					return nil, &reqError{400, fmt.Sprintf("--%s is a file from a guest, which a schedule can't send", k)}
				}
			}
		}
		if !found {
			return nil, &reqError{400, fmt.Sprintf("%s has no argument %q", spec.Name, k)}
		}
	}
	for _, a := range spec.Args {
		if _, ok := sc.Args[a.Name]; a.Required && !ok {
			if a.Type == "file" {
				return nil, &reqError{400, fmt.Sprintf("%s needs --%s, a file from a guest, so it can't be scheduled", spec.Name, a.Name)}
			}
			return nil, &reqError{400, fmt.Sprintf("%s needs --%s", spec.Name, a.Name)}
		}
	}
	return spec, nil
}

// ---- firing ----

// scheduleLoop fires the schedules that are due.
func (s *server) scheduleLoop() {
	for range time.Tick(15 * time.Second) {
		s.fireDue(context.Background())
	}
}

// fireDue fires every schedule whose time has come.
func (s *server) fireDue(ctx context.Context) {
	st := s.schedules()
	now := scheduleNow()
	var due []string
	st.mu.Lock()
	for _, sc := range st.items {
		if !sc.Paused && !sc.Next.IsZero() && !sc.Next.After(now) {
			due = append(due, sc.ID)
		}
	}
	st.mu.Unlock()
	for _, id := range due {
		s.fireSchedule(ctx, id, false)
	}
}

// threadBusy are the statuses of a thread that's still at it.
var threadBusy = map[string]bool{"provisioning": true, "starting": true, "running": true, "native": true}

// fireSchedule runs schedule id once, records how it went and plans its next time.
func (s *server) fireSchedule(ctx context.Context, id string, manual bool) authapi.ScheduleRun {
	st := s.schedules()
	st.mu.Lock()
	sc := st.items[id]
	if sc == nil {
		st.mu.Unlock()
		return authapi.ScheduleRun{At: scheduleNow(), State: "failed", Detail: "the schedule was removed"}
	}
	snap := *sc
	if !manual {
		sc.Next = time.Time{} // not fired again while this runs
	}
	st.mu.Unlock()

	run := authapi.ScheduleRun{At: scheduleNow(), Manual: manual}
	switch snap.Kind {
	case authapi.ScheduleThread:
		s.fireThread(ctx, &snap, &run)
	case authapi.ScheduleAction:
		s.fireAction(&snap, &run)
	}
	if run.State == "failed" {
		log.Printf("schedule %s (%s): %s", snap.ID, cmpOr(snap.Name, snap.Kind), run.Detail)
	}

	st.mu.Lock()
	if sc := st.items[id]; sc != nil {
		r := run
		sc.Last = &r
		st.plan(sc, scheduleNow())
		st.saveLocked()
	}
	st.mu.Unlock()
	return run
}

func (s *server) fireThread(ctx context.Context, sc *authapi.Schedule, run *authapi.ScheduleRun) {
	if sc.Last != nil && sc.Last.Thread != "" {
		if t := s.get(sc.Last.Thread); t != nil && threadBusy[t.view().Status] {
			run.State, run.Detail, run.Thread = "skipped", "its last thread is still working", sc.Last.Thread
			return
		}
	}
	title := cmpOr(sc.Title, sc.Name)
	req := createReq{Project: sc.Project, Prompt: sc.Prompt, Title: title, Model: sc.Model, Effort: sc.Effort}
	view, err := s.createPlaced(ctx, req)
	if err != nil {
		run.State, run.Detail = "failed", err.Error()
		return
	}
	var v struct{ ID string }
	b, _ := json.Marshal(view)
	json.Unmarshal(b, &v)
	run.State, run.Thread = "started", v.ID
}

func (s *server) fireAction(sc *authapi.Schedule, run *authapi.ScheduleRun) {
	if sc.Last != nil && sc.Last.Run != "" {
		s.tools.mu.Lock()
		prev := s.tools.runs[sc.Last.Run]
		s.tools.mu.Unlock()
		if prev != nil {
			prev.mu.Lock()
			ended := prev.ended
			prev.mu.Unlock()
			if !ended {
				run.State, run.Detail, run.Run, run.Thread = "skipped", "its last run hasn't ended", sc.Last.Run, sc.Last.Thread
				return
			}
		}
	}
	spec, err := s.scheduledAction(sc)
	if err != nil {
		run.State, run.Detail = "failed", err.Error()
		return
	}
	_, proj := s.toolsFor(sc.Project)
	// The run shows in the project manager's thread, else the lead's; its agent is told how it
	// ended, and its approval card (when the action asks) is there.
	t := s.managerFor(sc.Project)
	if t == nil {
		t = s.leadThread()
	}
	if t == nil || proj == nil {
		run.State, run.Detail = "failed", "no thread to run it in: the project has no manager and there's no lead today (send either a message)"
		return
	}
	rid := time.Now().Format("20060102-150405") + "-" + randHex(3)
	work := filepath.Join(s.tools.runsDir, rid)
	if err := os.MkdirAll(filepath.Join(work, "in"), 0o700); err != nil {
		run.State, run.Detail = "failed", err.Error()
		return
	}
	vals := map[string]string{}
	for k, v := range sc.Args {
		vals[k] = v
	}
	tr := &toolRun{ID: rid, Tool: spec.Name, Thread: t.meta.ID, notify: make(chan struct{}), state: "starting", token: randHex(24), detached: true}
	s.tools.mu.Lock()
	s.tools.pruneRunsLocked(time.Now())
	s.tools.runs[rid] = tr
	s.tools.mu.Unlock()
	t.event(ruxEv("rux_schedule", "schedule", sc.ID, "name", sc.Name, "action", spec.Name, "run", rid))
	go s.execRun(tr, spec, proj, t, work, vals, &runRequest{Args: vals})
	run.State, run.Run, run.Thread = "started", rid, t.meta.ID
}

// ---- the lead's tool ----

const scheduleToolName = "schedules"

var scheduleTool = mcpTool{scheduleToolName, "The lead only: crons on an authority (the pack leader unless authority names another). " +
	"A schedule either runs a rux action on the host for a project (kind action: action and its args; it runs in the project manager's thread, else yours, and that agent is told how it ended; the action's approval rules still apply) " +
	"or starts a thread in a project with a fixed prompt (kind thread). cron is five fields in the host's local time (\"0 9 * * mon-fri\"), @hourly/@daily/@weekly/@monthly, or @every DURATION (at least 1m). " +
	"A schedule whose last thread is still working, or whose last action run hasn't ended, skips its turn. Ops: list, add, update (only the fields given change; args merge by name, drop_args removes some, clear empties name, title, model, effort or args; giving action switches it to an action, prompt to a thread), pause, resume, remove (delete it), run (fire it now). " +
	"Each firing starts a guest or runs on the host and may spend: add one only when the user asks for it, and tell them its schedule.",
	obj(map[string]any{
		"op":        str("list (default), add, update, pause, resume, remove or run"),
		"id":        str("update, pause, resume, remove, run: the schedule's id or name"),
		"authority": str("the authority that keeps it (default: the pack leader)"),
		"name":      str("add/update: a short name, unique on the authority"),
		"cron":      str("add/update: when it fires"),
		"kind":      str("add: action or thread"),
		"project":   str("add/update: the project (id such as owner/repo, or name)"),
		"action":    str("kind action: the rux action's name"),
		"args":      map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "kind action: its arguments by name (bools as \"true\"); file arguments can't be scheduled"},
		"prompt":    str("kind thread: the prompt, written for a fresh agent with no other context"),
		"title":     str("kind thread: the threads' title (default: the name)"),
		"model":     str("kind thread: model alias (default: the project's)"),
		"effort":    str("kind thread: low, medium, high, xhigh or max (default: the project's)"),
		"clear":     map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": authapi.ScheduleClearable}, "description": "update: fields to empty"},
		"drop_args": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "update: action arguments to remove, by name"},
	})}

func (s *server) callScheduleTool(ctx context.Context, boss *thread, raw json.RawMessage) ([]any, error) {
	if boss.meta.Kind != "lead" {
		return nil, errors.New("only the lead manages schedules; ask the user, or the lead")
	}
	var a struct {
		// Tagged like the embedded Schedule's id and authority, so these win (the shallower field).
		Op        string `json:"op"`
		ID        string `json:"id"`
		Authority string `json:"authority"`
		Clear     []string
		DropArgs  []string `json:"drop_args"`
		authapi.Schedule
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("bad arguments: %v", err)
		}
	}
	op := authapi.ScheduleOp{Op: cmpOr(a.Op, "list"), ID: a.ID, Authority: a.Authority}
	switch op.Op {
	case "add", "update":
		sc := a.Schedule
		sc.ID, sc.Authority, sc.CreatedBy = "", "", "lead"
		if op.Op == "update" {
			sc.CreatedBy = ""
			if sc.Action != "" && sc.Kind == "" {
				sc.Kind = authapi.ScheduleAction
			} else if sc.Prompt != "" && sc.Kind == "" {
				sc.Kind = authapi.ScheduleThread
			}
			op.Clear, op.DropArgs = a.Clear, a.DropArgs
		}
		op.Schedule = &sc
	case "delete", "rm":
		op.Op = "remove"
	case "edit", "change":
		op.Op = "update"
	}
	out, err := s.scheduleDo(ctx, op)
	if err != nil {
		return nil, err
	}
	return textContent(string(out)), nil
}

func init() { managerTools = append(managerTools, scheduleTool) }
