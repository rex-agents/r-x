package authapi

// Results and decisions of a task's agents (#53; docs/rux/lead-and-sub-agents.md).
//
// The core is deliberately generic: rux doesn't know what kinds of agents a task starts.
//
//   - An agent ends with report_result: a summary, plus whatever fields it (or the skill that
//     started it) chooses, links, files it shares and its branch. AgentResult holds that; Fields
//     keep the order they were reported in.
//   - TaskResults is the results view: a column per agent, a row per field key (the union of what
//     they reported), plus links, files, rux's own diff size, cost and time. BuildResults assembles
//     it in one place, for the web app, the TUI and the task_results tool.
//   - A Decision is a question the orchestrator puts to the user with request_decision: options,
//     each maybe with an action rux performs safely once the user taps it (open_pr, stop_agents).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Field is one key and value an agent reported: the value is a string, a number or a bool.
type Field struct {
	Key   string
	Value any
}

// Fields are an agent's reported fields, in the order it reported them. They travel as a JSON
// object (keys in that order).
type Fields []Field

// Get is the value of key, or nil.
func (f Fields) Get(key string) any {
	for _, x := range f {
		if x.Key == key {
			return x.Value
		}
	}
	return nil
}

// Text is a field's value as text: "12", "true", "ok"; "" for a missing one.
func FieldText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	}
	return fmt.Sprint(v)
}

// MarshalJSON writes the fields as an object, in order.
func (f Fields) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, x := range f {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(x.Key)
		v, err := json.Marshal(x.Value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// UnmarshalJSON reads an object, keeping its order. Values that aren't a string, number or bool
// are an error (CleanFields says which key); null is skipped.
func (f *Fields) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		*f = nil
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return errors.New("fields is an object of names and values")
	}
	var out Fields
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		k, _ := kt.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		v, err := fieldValue(raw)
		if err != nil {
			return fmt.Errorf("fields.%s: %v", k, err)
		}
		if v == nil {
			continue
		}
		out = append(out, Field{Key: k, Value: v})
	}
	*f = out
	return nil
}

// fieldValue is a reported value: a string, number or bool; an array of those is joined with
// "; " (agents often list things); objects are refused.
func fieldValue(raw json.RawMessage) (any, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string, bool:
		return x, nil
	case json.Number:
		n, err := x.Float64()
		if err != nil {
			return x.String(), nil
		}
		return n, nil
	case []any:
		var parts []string
		for _, e := range x {
			switch e.(type) {
			case string, bool, json.Number:
				parts = append(parts, FieldText(e))
			default:
				return nil, errors.New("a list may hold only strings, numbers and bools")
			}
		}
		return strings.Join(parts, "; "), nil
	}
	return nil, errors.New("a value is a string, a number or a bool (not an object)")
}

// Limits on what a report holds.
const (
	MaxFields     = 40
	MaxFieldKey   = 64
	MaxFieldValue = 2000
	MaxLinks      = 20
	MaxFiles      = 20
)

var fieldKeyRe = regexp.MustCompile(`^[\pL\pN][\pL\pN _./-]*$`)

// CleanFields checks and bounds reported fields: keys are words (letters, digits, space, _ . / -),
// unique, at most MaxFieldKey long; at most MaxFields; strings clipped to MaxFieldValue.
func CleanFields(f Fields) (Fields, error) {
	if len(f) > MaxFields {
		return nil, fmt.Errorf("at most %d fields", MaxFields)
	}
	seen := map[string]bool{}
	var out Fields
	for _, x := range f {
		k := strings.TrimSpace(x.Key)
		if k == "" || len(k) > MaxFieldKey || !fieldKeyRe.MatchString(k) {
			return nil, fmt.Errorf("field name %q: use up to %d letters, digits, spaces, '_', '.', '/' or '-'", x.Key, MaxFieldKey)
		}
		if seen[k] {
			return nil, fmt.Errorf("field %q is given twice", k)
		}
		seen[k] = true
		switch v := x.Value.(type) {
		case string:
			v = strings.TrimSpace(v)
			if len(v) > MaxFieldValue {
				v = v[:MaxFieldValue] + "…"
			}
			x.Value = v
		case bool, float64:
		case int:
			x.Value = float64(v)
		case int64:
			x.Value = float64(v)
		default:
			return nil, fmt.Errorf("field %q: a value is a string, a number or a bool", k)
		}
		out = append(out, Field{Key: k, Value: x.Value})
	}
	return out, nil
}

// ResultLink is a link an agent reported: a PR, a doc, a dashboard.
type ResultLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// ResultFile is a file an agent asked to share with its result: the path it gave (in its
// workspace) and, once rux shared it, the shared file's name and URL; or why it couldn't.
type ResultFile struct {
	Path  string `json:"path"`
	File  string `json:"file,omitempty"` // the shared file's name, as read_thread and view_file know it
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
}

// AgentResult is what an agent reported with report_result. Only Summary is required; the rest
// is the agent's choice. Branch is what it said (display only): a PR only ever comes from the
// branch rux made for it (AgentSummary.WorkBranch).
type AgentResult struct {
	Summary  string       `json:"summary"`
	Status   string       `json:"status,omitempty"` // free text: done, failed, partial, …
	Fields   Fields       `json:"fields,omitempty"`
	Links    []ResultLink `json:"links,omitempty"`
	Files    []ResultFile `json:"files,omitempty"`
	Branch   string       `json:"branch,omitempty"`
	Reported string       `json:"reported"` // RFC 3339
}

// UnmarshalJSON reads a result, including ones saved before results were free-form: their tests,
// diff_stat, risks and a reviewer's review become fields, and their file list becomes paths.
func (r *AgentResult) UnmarshalJSON(b []byte) error {
	var raw struct {
		Summary, Status, Branch, Reported string
		Fields                            Fields
		Links                             []ResultLink
		Files                             []json.RawMessage
		// before free-form results
		Tests    json.RawMessage
		DiffStat string `json:"diff_stat"`
		Risks    []string
		Review   *struct {
			Recommend     string
			ClearlyBetter bool `json:"clearly_better"`
			Take          []string
		}
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*r = AgentResult{Summary: raw.Summary, Status: raw.Status, Branch: raw.Branch, Reported: raw.Reported, Fields: raw.Fields, Links: raw.Links}
	for _, f := range raw.Files {
		var p string
		if json.Unmarshal(f, &p) == nil {
			r.Files = append(r.Files, ResultFile{Path: p})
			continue
		}
		var rf ResultFile
		if json.Unmarshal(f, &rf) == nil {
			r.Files = append(r.Files, rf)
		}
	}
	add := func(k string, v any) {
		if r.Fields.Get(k) == nil && v != nil && v != "" {
			r.Fields = append(r.Fields, Field{Key: k, Value: v})
		}
	}
	if len(raw.Tests) > 0 && string(raw.Tests) != "null" {
		var t struct {
			Passed, Failed int
			Cmd, Text      string
		}
		var s string
		switch {
		case json.Unmarshal(raw.Tests, &s) == nil:
			add("tests", s)
		case json.Unmarshal(raw.Tests, &t) == nil:
			txt := t.Text
			if t.Passed > 0 || t.Failed > 0 || txt == "" {
				txt = fmt.Sprintf("%d passed, %d failed", t.Passed, t.Failed)
			}
			add("tests", txt)
		}
	}
	add("diff", raw.DiffStat)
	if len(raw.Risks) > 0 {
		add("risks", strings.Join(raw.Risks, "; "))
	}
	if rv := raw.Review; rv != nil && rv.Recommend != "" {
		add("recommends", rv.Recommend)
	}
	return nil
}

// AgentWork is what rux worked out itself about an agent's work, rather than what it reported:
// its commit on the branch rux made for it, and the diff's size against the task's base (git).
type AgentWork struct {
	Commit string   `json:"commit,omitempty"`
	Base   string   `json:"base,omitempty"` // the base commit the diff is against
	Diff   DiffSize `json:"diff"`
	At     string   `json:"at,omitempty"`
	Error  string   `json:"error,omitempty"` // why rux couldn't work it out
}

// DiffSize is a change's size, parsed from a diff stat.
type DiffSize struct {
	Added   int  `json:"added"`
	Deleted int  `json:"deleted"`
	Files   int  `json:"files"`
	Known   bool `json:"known"` // the diff stat could be read
}

// Lines is the lines added and deleted.
func (d DiffSize) Lines() int { return d.Added + d.Deleted }

var (
	diffInsRe   = regexp.MustCompile(`(\d+)\s+insertions?`)
	diffDelRe   = regexp.MustCompile(`(\d+)\s+deletions?`)
	diffFilesRe = regexp.MustCompile(`(\d+)\s+files?`)
)

// ParseDiffStat reads git diff --shortstat: "2 files changed, 97 insertions(+), 7 deletions(-)".
func ParseDiffStat(s string) DiffSize {
	var d DiffSize
	num := func(re *regexp.Regexp) (int, bool) {
		m := re.FindStringSubmatch(s)
		if m == nil {
			return 0, false
		}
		n, err := strconv.Atoi(m[1])
		return n, err == nil
	}
	ins, okI := num(diffInsRe)
	del, okD := num(diffDelRe)
	d.Added, d.Deleted = ins, del
	d.Files, _ = num(diffFilesRe)
	d.Known = okI || okD
	return d
}

// ---- decisions ----

// Decision actions: what rux may do once the user taps an option.
const (
	ActionNone       = "none"
	ActionOpenPR     = "open_pr"     // a PR from an agent's work (the task's own ref, or the branch rux made); never merged
	ActionStopAgents = "stop_agents" // interrupt the named agents' turns
)

// DecisionAction is an option's action.
type DecisionAction struct {
	Type  string   `json:"type"`
	Agent string   `json:"agent,omitempty"` // open_pr
	Names []string `json:"names,omitempty"` // stop_agents
}

// PRBinding is what an open_pr option will do, worked out when the decision was asked and shown
// on the card: the agent, its commit and the PR's head and base. The tap is refused if any of it
// changed since.
type PRBinding struct {
	Agent   string `json:"agent"`
	AgentID string `json:"agent_id"`
	Commit  string `json:"commit"`
	Head    string `json:"head,omitempty"` // the PR's head: the task's ref, or the branch rux made for the agent
	Base    string `json:"base,omitempty"` // "" for the repo's default branch
	Repo    string `json:"repo,omitempty"`
	PR      bool   `json:"pr"`              // it opens (or updates) a PR; false: it only builds the ref
	Merge   bool   `json:"merge,omitempty"` // it builds the task's ref from the base and the commit
}

// DecisionOption is one answer the user can give.
type DecisionOption struct {
	ID     string          `json:"id"`
	Label  string          `json:"label"`
	Detail string          `json:"detail,omitempty"`
	Action *DecisionAction `json:"action,omitempty"`
	// Does says what the action does, as the card shows it; Bind is an open_pr's binding.
	Does string     `json:"does,omitempty"`
	Bind *PRBinding `json:"bind,omitempty"`
}

// Decision is a question the orchestrator asked the user with request_decision. Only the
// signed-in owner's answer (a tap in the app, or POST /api/threads/{id}/decision with its id)
// completes it, once; nothing an agent writes counts.
type Decision struct {
	ID       string           `json:"id"`
	Question string           `json:"question"`
	Options  []DecisionOption `json:"options"`
	Default  string           `json:"default,omitempty"` // the option the orchestrator suggests
	Created  string           `json:"created"`           // RFC 3339
}

// DecisionOutcome is how the user answered a decision, and what its action did.
type DecisionOutcome struct {
	ID       string `json:"id"`
	Question string `json:"question"`
	Option   string `json:"option,omitempty"`
	Label    string `json:"label,omitempty"`
	Declined bool   `json:"declined,omitempty"`
	Action   string `json:"action,omitempty"` // the action's type
	Result   string `json:"result,omitempty"` // what it did, in a sentence
	Error    string `json:"error,omitempty"`  // why it didn't
	At       string `json:"at"`
}

// TaskPR is the PR rux opened for a task with an open_pr action: from the task's own ref,
// rux/task-<id> (built from the base the task pinned plus the agent's commit), or from the branch
// rux made for an agent with a guest of its own. Opening another agent's PR rebuilds the ref and
// updates that PR (or closes the earlier one with a note). It's never merged: that's the user's.
type TaskPR struct {
	Agent   string `json:"agent"`
	AgentID string `json:"agent_id"`
	Branch  string `json:"branch,omitempty"` // the PR's head
	Commit  string `json:"commit,omitempty"` // the agent's commit
	Head    string `json:"head,omitempty"`   // the commit Branch is at
	From    string `json:"from,omitempty"`   // the agent's worktree branch, for the task's ref
	Merged  string `json:"merged,omitempty"` // how the commit went onto the ref: fast forward, merge, up to date
	Base    string `json:"base,omitempty"`
	PR      int    `json:"pr,omitempty"`
	PRURL   string `json:"pr_url,omitempty"`
	At      string `json:"at"`
	// Previous is the agent whose work the PR had before.
	Previous string `json:"previous,omitempty"`
	// Error says why no PR was opened (the ref may still have been built).
	Error string `json:"error,omitempty"`
}

// ---- the results view ----

// ResultColumn is one agent's column.
type ResultColumn struct {
	Agent AgentSummary `json:"agent"`
	// Working: it hasn't reported yet and is still at it.
	Working bool `json:"working,omitempty"`
	// ElapsedMS is from its start to its result (or its last turn, or now).
	ElapsedMS int64 `json:"elapsed_ms"`
	// Diff is its diff's size as rux computed it from git (Known false when it hasn't, or the
	// agent has no branch of its own).
	Diff DiffSize `json:"diff"`
	// DiffURL is its branch's diff on GitHub, for an agent with a guest of its own.
	DiffURL string `json:"diff_url,omitempty"`
	// PR: the task's PR has this agent's work.
	PR bool `json:"pr,omitempty"`
}

// TaskResults is the results view: GET /api/threads/{id}/results.
type TaskResults struct {
	Task    string         `json:"task"`
	Columns []ResultColumn `json:"columns"`
	// Keys are the field names any agent reported, in the order they first appear: the rows.
	Keys []string `json:"keys"`
	// Compare: two or more agents reported; the view shows itself.
	Compare bool `json:"compare"`
	// Settled: no agent of the task is still working.
	Settled bool `json:"settled"`
	// Decision is the question waiting for the user; Last how the last one was answered; PR the
	// task's PR, once an open_pr action opened one.
	Decision *Decision       `json:"decision,omitempty"`
	Last     *DecisionOutcome `json:"last_decision,omitempty"`
	PR       *TaskPR          `json:"pr,omitempty"`
	Repo     string           `json:"repo,omitempty"` // owner/name, when on GitHub
	Base     string           `json:"base,omitempty"` // the branch a PR would go to
	// BaseCommit is the base's commit the task pinned when it started; TaskRef the task's own
	// branch an open_pr builds for an agent in the task's guest.
	BaseCommit string `json:"base_commit,omitempty"`
	TaskRef    string `json:"task_ref,omitempty"`
	// Busy: a decision's action is under way.
	Busy bool `json:"busy,omitempty"`
}

// ResultsInput is what BuildResults works from.
type ResultsInput struct {
	Task   string
	Agents []AgentSummary
	PR     *TaskPR
	Repo   string // owner/name on GitHub, or ""
	Base   string
	Now    time.Time
}

func active(status string) bool {
	switch status {
	case "running", "provisioning", "starting", "waking":
		return true
	}
	return false
}

// BuildResults assembles the results view: a column per agent that reported (or is still
// working), and the union of their field keys.
func BuildResults(in ResultsInput) TaskResults {
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	out := TaskResults{Task: in.Task, Columns: []ResultColumn{}, Keys: []string{}, PR: in.PR, Repo: in.Repo, Base: in.Base, Settled: true}
	seen := map[string]bool{}
	reported := 0
	for _, a := range in.Agents {
		if active(a.Status) {
			out.Settled = false
		}
		if a.Result == nil && !active(a.Status) {
			continue // never reported, and done: nothing to show
		}
		c := ResultColumn{Agent: a, Working: a.Result == nil}
		end := in.Now
		if a.Result != nil {
			reported++
			for _, f := range a.Result.Fields {
				if !seen[f.Key] {
					seen[f.Key] = true
					out.Keys = append(out.Keys, f.Key)
				}
			}
			if t, err := time.Parse(time.RFC3339, a.Result.Reported); err == nil {
				end = t
			}
		} else if t, err := time.Parse(time.RFC3339, a.Replied); err == nil && !active(a.Status) {
			end = t
		}
		if w := a.Work; w != nil && w.Commit != "" && w.Diff.Known {
			c.Diff = w.Diff
		}
		if in.Repo != "" && a.WorkBranch != "" && a.Workspace == WorkspaceOwnGuest {
			if in.Base != "" {
				c.DiffURL = "https://github.com/" + in.Repo + "/compare/" + in.Base + "..." + a.WorkBranch
			} else {
				c.DiffURL = "https://github.com/" + in.Repo + "/compare/" + a.WorkBranch
			}
		}
		if t, err := time.Parse(time.RFC3339Nano, a.Created); err == nil && end.After(t) {
			c.ElapsedMS = end.Sub(t).Milliseconds()
		}
		c.PR = in.PR != nil && in.PR.AgentID == a.ID
		out.Columns = append(out.Columns, c)
	}
	out.Compare = reported >= 2
	return out
}

// Workspaces: where a task's agent works (start_thread's workspace).
const (
	WorkspaceWorktree = "worktree"  // its own git worktree and branch of the task's checkout, in the task's guest
	WorkspaceShared   = "shared"    // the task's checkout itself, in the task's guest
	WorkspaceNone     = "none"      // no checkout: an empty folder in the task's guest
	WorkspaceOwnGuest = "own-guest" // a guest of its own, with its own clone
)

// Access: what an agent may do to its workspace.
const (
	AccessWrite = "write"
	AccessRead  = "read"
)

