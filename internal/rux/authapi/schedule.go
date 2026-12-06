package authapi

import "time"

// Schedule kinds.
const (
	ScheduleAction = "action" // a rux action, run on the authority's host for a project
	ScheduleThread = "thread" // a thread in a project, started with a fixed prompt
)

// Schedule is a cron on an authority (GET /api/schedules): at each time its schedule names, the
// authority runs a rux action on its host or starts a thread in a project. See
// docs/rux/schedules.md.
type Schedule struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Cron      string `json:"cron"` // five cron fields, @daily-style macros, or @every DURATION; the host's local time
	Kind      string `json:"kind"` // action or thread
	Project   string `json:"project"`
	Authority string `json:"authority,omitempty"` // the authority that keeps and fires it (filled in on reads)
	Paused    bool   `json:"paused,omitempty"`

	// An action: its name and arguments (strings and bools; file arguments can't be scheduled).
	Action string            `json:"action,omitempty"`
	Args   map[string]string `json:"args,omitempty"`

	// A thread: the prompt it starts with, and optionally its title, model and effort.
	Prompt string `json:"prompt,omitempty"`
	Title  string `json:"title,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`

	CreatedBy string    `json:"created_by,omitempty"` // "user", or the agent that made it ("lead")
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`

	Next time.Time    `json:"next,omitzero"` // when it fires next (zero when paused)
	Last *ScheduleRun `json:"last,omitempty"`
}

// ScheduleRun is one firing of a schedule.
type ScheduleRun struct {
	At     time.Time `json:"at"`
	State  string    `json:"state"`            // started, skipped or failed
	Detail string    `json:"detail,omitempty"` // why it was skipped or failed
	Thread string    `json:"thread,omitempty"` // the thread it started, or the one an action ran in
	Run    string    `json:"run,omitempty"`    // an action's run id
	Manual bool      `json:"manual,omitempty"` // run now, not by the clock
}

// ScheduleOp is one request on schedules, as the API takes it and as an authority forwards it to
// another member of the pack (POST /quorum/schedules).
type ScheduleOp struct {
	Op        string    `json:"op"` // list, add, update, pause, resume, remove, run
	ID        string    `json:"id,omitempty"`
	Schedule  *Schedule `json:"schedule,omitempty"` // add; update: the fields to change (args merge by name)
	Authority string    `json:"authority,omitempty"`
	// Update only: Clear empties fields (name, title, model, effort, args); DropArgs removes
	// action arguments by name. They apply before Schedule's fields.
	Clear    []string `json:"clear,omitempty"`
	DropArgs []string `json:"drop_args,omitempty"`
}

// ScheduleClearable are the fields an update can clear.
var ScheduleClearable = []string{"name", "title", "model", "effort", "args"}
