package authtui

import (
	"encoding/json"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Options configure `rux agent`'s chat (RunChat).
type Options struct {
	// Logo renders an animated logo at the given shimmer phase (rux passes none). Nil means
	// a plain wordmark.
	Logo func(phase float64) string
	// Run runs the program (rux passes one that reports shift+enter); nil: tea's own.
	Run func(m tea.Model, opts ...tea.ProgramOption) (tea.Model, error)
}

// Messages.
type (
	packMsg   struct{ pack authapi.Pack }
	feedMsg   struct{ ev SSE }
	errMsg    struct{ err error }
	eventsMsg struct {
		id  string
		evs []StoredEvent
	}
	sentMsg struct{ err error }
)

func appendEvent(evs []StoredEvent, e StoredEvent) []StoredEvent {
	if e.ID != 0 && len(evs) > 0 && evs[len(evs)-1].ID >= e.ID {
		return evs
	}
	evs = append(evs, e)
	if len(evs) > 400 {
		evs = evs[len(evs)-400:]
	}
	return evs
}

// decodeStored reads a stored event record: {"id","ts","ev"}.
func decodeStored(v any) (StoredEvent, bool) {
	b, err := json.Marshal(v)
	if err != nil {
		return StoredEvent{}, false
	}
	var se StoredEvent
	return se, json.Unmarshal(b, &se) == nil && len(se.Ev) > 0
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func trim(s string) string { return strings.TrimSpace(s) }

// runProgram runs m full screen with the mouse, through o.Run when rux gave one.
func runProgram(o Options, m tea.Model) (tea.Model, error) {
	opts := []tea.ProgramOption{tea.WithAltScreen(), tea.WithMouseCellMotion()}
	if o.Run != nil {
		return o.Run(m, opts...)
	}
	return tea.NewProgram(m, opts...).Run()
}
