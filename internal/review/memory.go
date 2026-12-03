package review

import (
	"context"
	"net/url"
	"sync"
)

// Memory is a Reviews kept in memory, for tests and cmd/review-poc.
type Memory struct {
	mu       sync.Mutex
	reviews  map[string]Review
	upstream map[string]*url.URL
	notes    map[string][]Feedback
	tokens   map[string]string
	// OnNote, when set, is called with each stored note.
	OnNote func(Feedback)
}

// NewMemory returns an empty Memory.
func NewMemory() *Memory {
	return &Memory{reviews: map[string]Review{}, upstream: map[string]*url.URL{}, notes: map[string][]Feedback{}, tokens: map[string]string{}}
}

// Add starts a review of the app at upstream.
func (m *Memory) Add(rv Review, upstream *url.URL) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reviews[rv.ID] = rv
	m.upstream[rv.ID] = upstream
}

// SetSimToken sets the launch token the host sends to a sim review's helper.
func (m *Memory) SetSimToken(id, token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[id] = token
}

// SimToken is the launch token set with SetSimToken, or "".
func (m *Memory) SimToken(_ context.Context, id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tokens[id], nil
}

// SetStatus changes a note's status, as the developer's queue would.
func (m *Memory) SetStatus(review, note, status string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.notes[review] {
		if m.notes[review][i].ID == note {
			m.notes[review][i].Status = status
		}
	}
}

func (m *Memory) Review(id string) (Review, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rv, ok := m.reviews[id]
	if !ok {
		return Review{}, ErrNoReview
	}
	return rv, nil
}

func (m *Memory) Upstream(_ context.Context, id string) (*url.URL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.upstream[id]
	if !ok {
		return nil, ErrNoReview
	}
	return u, nil
}

func (m *Memory) AddNote(id string, f Feedback) (Feedback, error) {
	m.mu.Lock()
	rv, ok := m.reviews[id]
	if !ok {
		m.mu.Unlock()
		return Feedback{}, ErrNoReview
	}
	f.ID, f.Status, f.Round = "n-"+Secret()[:8], StatusNew, rv.Round
	m.notes[id] = append(m.notes[id], f)
	on := m.OnNote
	m.mu.Unlock()
	if on != nil {
		on(f)
	}
	return f, nil
}

func (m *Memory) Notes(id string) ([]Feedback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Feedback{}, m.notes[id]...), nil
}
