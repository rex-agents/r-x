package authapi

// Days: the daily view's data. The authority buckets threads into days in its own local time zone
// (the TZ of `rux serve`, or RUX_TZ). A day's threads are the threads created that day or active
// that day: anything happened in their log (a message, a turn, a tool call, a status change).
// Managers and leads aren't counted as threads; a day's lead session is its own field.
//
//	GET  /api/days               Days: today first, then each earlier day with threads, newest first
//	GET  /api/days/{date}        Day, with its recap; a past day without one starts generating it
//	POST /api/days/{date}/recap  Day; generates the past day's recap again
//
// When a recap is ready the pack feed sends a "day" event carrying the Day.
type Days struct {
	TZ    string `json:"tz"`    // the IANA name of the authority's zone, e.g. Europe/London
	Today string `json:"today"` // YYYY-MM-DD in TZ
	Days  []Day  `json:"days"`
}

// Day is one local day.
type Day struct {
	Date  string `json:"date"`  // YYYY-MM-DD in the authority's zone
	Label string `json:"label"` // "today", "yesterday", "thursday", "last thursday", or "nov 12"
	Short string `json:"short"` // "fri, nov 27"
	Long  string `json:"long"`  // "friday, november 27"
	// Threads are the day's threads, newest activity first.
	Threads []DayThread `json:"threads"`
	// Projects are the projects the day's threads belong to, by name ("" is threads with no project).
	Projects []DayProject `json:"projects"`
	// Lead is the day's lead session, if one was started that day.
	Lead *DayLead `json:"lead,omitempty"`
	// Recap is the day's recap; absent in the Days list unless it's ready.
	Recap *Recap `json:"recap,omitempty"`
}

// DayThread is a thread as a day saw it.
type DayThread struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Project   string `json:"project"`
	Status    string `json:"status"` // its status now
	Archived  bool   `json:"archived,omitempty"`
	Authority string `json:"authority,omitempty"`
	Guest     string `json:"guest,omitempty"`
	Created   string `json:"created,omitempty"` // RFC 3339
	// Last is its last activity on that day (RFC 3339); for today, its last activity.
	Last string `json:"last"`
	// Parent is the thread that started it: its project's manager (the current one: a
	// replaced manager's workers move to the new one), a task, or "" for a thread the user started.
	Parent string `json:"parent,omitempty"`
	// New: it was created that day (rather than carried over from an earlier one).
	New bool `json:"new,omitempty"`
}

// DayProject is a project a day touched.
type DayProject struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Threads int    `json:"threads"`
	// Manager is the project's manager status now ("" when it has none).
	Manager string `json:"manager,omitempty"`
	// ManagerActive: one of its managers was active that day. The project row stands for its manager
	// (there is one per project, per authority), so a day lists the project even with no threads.
	ManagerActive bool `json:"manager_active,omitempty"`
}

// DayLead is a day's lead session. Only today's takes messages; an earlier day's is kept, read-only.
type DayLead struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

// Recap is the lead's end-of-day recap of a past day.
type Recap struct {
	// Status is RecapReady, RecapPending (being written), RecapNone (today, or a day with nothing
	// to recap) or RecapFailed.
	Status  string   `json:"status"`
	Text    string   `json:"text,omitempty"` // the recap as markdown
	Shipped []string `json:"shipped,omitempty"`
	Open    []string `json:"open,omitempty"`
	Next    []string `json:"next,omitempty"`
	// Source is "model" (written by a model, Model says which) or "summary" (put together from the
	// threads' statuses when no model was reachable).
	Source    string `json:"source,omitempty"`
	Model     string `json:"model,omitempty"`
	Generated string `json:"generated,omitempty"` // RFC 3339
	Error     string `json:"error,omitempty"`
}

// Recap statuses.
const (
	RecapReady   = "ready"
	RecapPending = "pending"
	RecapNone    = "none"
	RecapFailed  = "failed"
)

// EventDay is the pack feed event sent when a day's recap is ready; its payload is the Day.
const EventDay = "day"

// LeadPastKind is the kind a lead thread reports once its day is over: an earlier day's lead
// session, kept read-only. Only today's lead reports kind "lead".
const LeadPastKind = "lead.past"
