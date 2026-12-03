package rux

import (
	"sort"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// ---- rounds of agents ----
//
// A task's agents come in rounds: the agents the orchestrator started together, which the web app
// and the TUI show as one block in the conversation (its own filter, timeline and results). The
// rule, from the task's own log (its timeline digest), is deterministic:
//
//  1. Each agent starts where the task's log has its spawn (a rux_agent "spawn" event). An agent
//     with no spawn in the log (an old task, or one past the digest's reach) starts at its
//     creation time instead.
//  2. Starts are taken in order of time, then of event id.
//  3. A start joins the round of the start before it when, between the two in the task's log,
//     a. there's no user message and no end of the orchestrator's turn ("one lead turn"), or
//     b. they're at most roundWindow apart and there's no user message and no orchestrator text
//     ("a short window with no lead message in between").
//     Otherwise it opens the next round.
//  4. Rounds are numbered from 1 in that order.
//
// Wakes (rux's "[rux] wake" turns) aren't user messages, so they don't split a round by
// themselves; the turn end before them does.

// roundWindow is how far apart two starts with nothing said between them may be and still be one
// round.
const roundWindow = 2 * time.Minute

// taskRound is one round, as the roster and the timeline give it.
type taskRound struct {
	N int `json:"n"`
	// Start is when its first agent started (unix ms); Ev the spawn event of the task's log that
	// started it, 0 when the start is inferred from the agent's creation.
	Start  int64        `json:"start_ts"`
	Ev     int64        `json:"start_ev,omitempty"`
	Agents []roundAgent `json:"agents"`
}

// roundAgent is an agent of a round, in the order they started.
type roundAgent struct {
	Name string `json:"name"`
	ID   string `json:"id,omitempty"`
	TS   int64  `json:"ts"`           // its start, unix ms
	Ev   int64  `json:"ev,omitempty"` // its spawn's event id; 0 when inferred
}

// roundKid is what the rule needs of an agent with no spawn in the log.
type roundKid struct {
	ID, Name string
	Created  int64 // unix ms
}

// computeRounds groups a task's agents into rounds by the rule above. digest is the task's own
// timeline digest (its log, oldest first); kids its agents, for those with no spawn in it.
func computeRounds(digest []tlItem, kids []roundKid) []taskRound {
	type point struct {
		roundAgent
		inferred bool
	}
	var pts []point
	seen := map[string]bool{}
	key := func(a roundAgent) string { return cmpOr(a.ID, "name:"+a.Name) }
	for _, it := range digest {
		if it.Kind != "spawn" {
			continue
		}
		a := roundAgent{Name: it.To, ID: it.AgentID, TS: it.TS, Ev: it.Ev}
		if a.Name == "" && a.ID == "" || seen[key(a)] {
			continue
		}
		seen[key(a)] = true
		seen["name:"+a.Name] = true
		pts = append(pts, point{roundAgent: a})
	}
	for _, k := range kids {
		if seen[k.ID] || k.ID == "" && seen["name:"+k.Name] {
			continue
		}
		seen[k.ID] = true
		pts = append(pts, point{roundAgent: roundAgent{Name: cmpOr(k.Name, k.ID), ID: k.ID, TS: k.Created}, inferred: true})
	}
	before := func(ts1, ev1, ts2, ev2 int64) bool { return ts1 < ts2 || ts1 == ts2 && ev1 < ev2 }
	sort.SliceStable(pts, func(i, j int) bool { return before(pts[i].TS, pts[i].Ev, pts[j].TS, pts[j].Ev) })
	// splits says whether anything in the log between starts p and q splits them into two rounds.
	splits := func(p, q roundAgent) bool {
		turnEnded, spoke := false, false
		for _, it := range digest {
			if !before(p.TS, p.Ev, it.TS, it.Ev) || !before(it.TS, it.Ev, q.TS, q.Ev) {
				continue
			}
			switch it.Kind {
			case "user":
				return true
			case "end":
				turnEnded = true
			case "text":
				spoke = true
			}
		}
		if !turnEnded {
			return false // one lead turn
		}
		return spoke || time.Duration(q.TS-p.TS)*time.Millisecond > roundWindow
	}
	var out []taskRound
	for i, p := range pts {
		if i == 0 || splits(pts[i-1].roundAgent, p.roundAgent) {
			r := taskRound{N: len(out) + 1, Start: p.TS}
			if !p.inferred {
				r.Ev = p.Ev
			}
			out = append(out, r)
		}
		out[len(out)-1].Agents = append(out[len(out)-1].Agents, p.roundAgent)
	}
	return out
}

// roundDigest is what of a task's digest the rule reads: spawns, user messages, its text and its
// turns' ends. t.mu is held.
func (t *thread) roundDigestLocked() []tlItem {
	var out []tlItem
	for _, it := range t.digestLocked() {
		switch it.Kind {
		case "spawn", "user", "end", "text":
			out = append(out, it)
		}
	}
	return out
}

// roundsOf is task's rounds, its agents (local or not) being agents.
func (s *server) roundsOf(task *thread, agents []authapi.AgentSummary) []taskRound {
	task.mu.Lock()
	d := task.roundDigestLocked()
	task.mu.Unlock()
	kids := make([]roundKid, 0, len(agents))
	for _, a := range agents {
		var ms int64
		if t, err := time.Parse(time.RFC3339Nano, a.Created); err == nil {
			ms = t.UnixMilli()
		}
		kids = append(kids, roundKid{ID: a.ID, Name: a.Name, Created: ms})
	}
	return computeRounds(d, kids)
}

// roundIndex maps an agent's id and name to its round.
type roundIndex struct{ byID, byName map[string]int }

func indexRounds(rs []taskRound) roundIndex {
	x := roundIndex{byID: map[string]int{}, byName: map[string]int{}}
	for _, r := range rs {
		for _, a := range r.Agents {
			if a.ID != "" {
				x.byID[a.ID] = r.N
			}
			x.byName[a.Name] = r.N // a name used again later is the later agent's
		}
	}
	return x
}

func (x roundIndex) of(id, name string) int {
	if n, ok := x.byID[id]; ok && id != "" {
		return n
	}
	return x.byName[name]
}

// latest is the last round started at or before ts (unix ms), 0 for none.
func latestRound(rs []taskRound, ts int64) int {
	n := 0
	for _, r := range rs {
		if r.Start <= ts {
			n = r.N
		}
	}
	return n
}

// labelRounds sets each of agents' Round, and returns the rounds.
func (s *server) labelRounds(task *thread, agents []authapi.AgentSummary) []taskRound {
	if len(agents) == 0 {
		return []taskRound{}
	}
	rs := s.roundsOf(task, agents)
	x := indexRounds(rs)
	for i := range agents {
		agents[i].Round = x.of(agents[i].ID, agents[i].Name)
	}
	return rs
}
