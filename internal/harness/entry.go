package harness

import (
	"errors"
	"time"
)

// Status is where an agent is.
type Status string

const (
	Starting Status = "starting" // its guest is being set up
	Working  Status = "working"
	Waiting  Status = "waiting" // its turn is over; it waits for a message
	Failed   Status = "failed"
	Stopped  Status = "stopped"
)

// ErrInterrupted is the error OnTurnEnd gets when the user interrupted the turn.
var ErrInterrupted = errors.New("interrupted by the user")

// Entry is one item in an agent's transcript.
type Entry struct {
	// Kind is user, text, thinking, tool, note, error or ui (a rux ui block: Text is its spec,
	// Label its title, UI its id, Ask that it's a question, Result the answer once given).
	Kind string
	// From is who sent a user message: "you" or an agent's name.
	From string
	Text string
	// For tools:
	Tool    string
	Label   string
	Result  string
	IsError bool
	Running bool
	At      time.Time
	UI      string
	Ask     bool
	// Queued is a user message that's sent but not yet handed to the agent; UI is its id.
	Queued bool
	// Files are a user message's attachments, one a line: "name · size" ("name" for an image).
	// A string, not a slice, so an Entry stays comparable (the transcript caches by it).
	Files string
}

// Snapshot is a copy of what the UI shows.
type Snapshot struct {
	Status  Status
	Detail  string
	Entries []Entry
	Usage   Usage
	Last    string
	Turns   int
	Err     string
	Started time.Time
	Changed time.Time
	Queued  int
}
