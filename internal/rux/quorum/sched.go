package quorum

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// candidate is an authority a placement could go to.
type candidate struct {
	Name string
	URL  string
	Host HostInfo
}

func (c candidate) free() int {
	if c.Host.GuestsMax <= 0 {
		return 0
	}
	return c.Host.GuestsMax - c.Host.GuestsUsed
}

// slotMem is the memory a guest slot stands for (rux's default guest size); a host reports its slots
// used as one per guest, or one per slotMem for a bigger guest.
const slotMem = 4 << 30

// slotsNeeded is the free slots a request needs here: one per slotMem it asks for, rounded up,
// at least one, and at most all of the host's (an idle host takes anything that fits).
func (c candidate) slotsNeeded(req PlaceRequest) int {
	return min(max(1, int((req.Mem+slotMem-1)/slotMem)), max(c.Host.GuestsMax, 1))
}

// fits reports whether the host has the CPUs and memory a request asks for. A host that
// doesn't report them is taken to fit.
func (c candidate) fits(req PlaceRequest) bool {
	return (req.CPUs <= 0 || c.Host.CPUs <= 0 || c.Host.CPUs >= req.CPUs) &&
		(req.Mem == 0 || c.Host.Mem == 0 || c.Host.Mem >= req.Mem)
}

// size describes a host's CPUs and memory for an error.
func (c candidate) size() string {
	return fmt.Sprintf("%s has %d CPUs and %.1fG of memory", c.Name, c.Host.CPUs, float64(c.Host.Mem)/(1<<30))
}

// offHostKinds are the kinds of guest that run on another machine (Fly.io, Railway, a Proxmox
// node) or are no guest at all (host): they take none of the authority's slots or room.
var offHostKinds = []string{"fly", "railway", "proxmox", "proxmox-vm", "host"}

// offHost reports whether every kind the request may use that this authority can run takes none
// of its room: an authority that only drives Proxmox, say. Its slots and size don't limit the
// request then. One that hasn't reported its capabilities, or a request with no kinds, is taken
// to run the guest here.
func (c candidate) offHost(req PlaceRequest) bool {
	if len(req.Kinds) == 0 || c.Host.Caps == nil {
		return false
	}
	for _, k := range req.Kinds {
		if slices.Contains(c.Host.Caps, k) && !slices.Contains(offHostKinds, k) {
			return false
		}
	}
	return true
}

// capsText is what a candidate can run, for an error.
func (c candidate) capsText() string {
	switch {
	case c.Host.Caps == nil:
		return c.Name + " hasn't reported what it can run"
	case len(c.Host.Caps) == 0:
		return c.Name + " can run nothing"
	}
	return c.Name + " can run " + strings.Join(c.Host.Caps, ", ")
}

// slotsText is a candidate's slots, for an error.
func (c candidate) slotsText(req PlaceRequest) string {
	s := fmt.Sprintf("%s has %d of %d guest slots used", c.Name, c.Host.GuestsUsed, c.Host.GuestsMax)
	if need := c.slotsNeeded(req); need > 1 {
		s += fmt.Sprintf(" and the guest needs %d", need)
	}
	return s
}

// schedule picks the authority. A request with Kinds only goes to an authority that can run one
// of them; one that hasn't reported its capabilities (an older rux, or before its first check) is
// skipped for a zoned project, and assumed able for an unzoned one, whose thread it refuses itself
// if it can't. A request with CPUs or Mem only goes to a host at least that big; a host that
// doesn't report its size is taken to be big enough. Neither size nor slots limit an authority
// that would run the request off-host (offHost). Pinned wins if it passes both; otherwise,
// among the hosts that pass, the most free guest slots, then the lowest load, then the requester
// (locality), then the name. An error names every authority and why it can't take the request.
func schedule(cands []candidate, req PlaceRequest) (candidate, error) {
	if req.Pinned != "" {
		for _, c := range cands {
			if c.Name == req.Pinned {
				if req.Zoned && len(req.Kinds) > 0 && c.Host.Caps == nil {
					return candidate{}, fmt.Errorf("%w: %s hasn't reported what it can run yet (an older rux, or it just started), so it can't take a zoned project's thread",
						ErrIncapable, c.Name)
				}
				if !c.canRun(req.Kinds, req.Zoned) {
					return candidate{}, fmt.Errorf("%w: %s can run %s, and this thread needs one of %s",
						ErrIncapable, c.Name, strings.Join(c.Host.Caps, ", "), strings.Join(req.Kinds, ", "))
				}
				if !c.offHost(req) && !c.fits(req) {
					return candidate{}, fmt.Errorf("%w: %s", ErrTooSmall, c.size())
				}
				return c, nil
			}
		}
		return candidate{}, ErrUnknownAuthority
	}
	if len(cands) == 0 {
		return candidate{}, ErrNoneOnline
	}
	var why []string // why each authority dropped out
	if len(req.Kinds) > 0 {
		var able []candidate
		for _, c := range cands {
			if c.canRun(req.Kinds, req.Zoned) {
				able = append(able, c)
			} else {
				why = append(why, c.capsText())
			}
		}
		if len(able) == 0 {
			return candidate{}, fmt.Errorf("%w: it needs one of %s; %s", ErrIncapable, strings.Join(req.Kinds, ", "), strings.Join(why, "; "))
		}
		cands = able
	}
	var big []candidate
	var sizes []string
	for _, c := range cands {
		if c.offHost(req) || c.fits(req) {
			big = append(big, c)
		} else {
			sizes = append(sizes, c.size())
		}
	}
	if len(big) == 0 { // naming the capable hosts: what's too small is the request for them
		return candidate{}, fmt.Errorf("%w: %s", ErrTooSmall, strings.Join(sizes, "; "))
	}
	why = append(why, sizes...)
	var ok []candidate
	for _, c := range big {
		if c.offHost(req) || c.Host.GuestsMax <= 0 || c.free() >= c.slotsNeeded(req) {
			ok = append(ok, c)
		} else {
			why = append(why, c.slotsText(req))
		}
	}
	if len(ok) == 0 {
		sort.Strings(why)
		return candidate{}, fmt.Errorf("%w: %s", ErrNoCapacity, strings.Join(why, "; "))
	}
	sort.SliceStable(ok, func(i, j int) bool {
		a, b := ok[i], ok[j]
		if a.free() != b.free() {
			return a.free() > b.free()
		}
		if a.Host.Load != b.Host.Load {
			return a.Host.Load < b.Host.Load
		}
		if (a.Name == req.Requester) != (b.Name == req.Requester) {
			return a.Name == req.Requester
		}
		return a.Name < b.Name
	})
	return ok[0], nil
}

// errNotReady is a placement the leader can't answer yet; the requester retries.
var errNotReady = errors.New("the pack leader hasn't heard from that authority yet")

// placeAsLeader decides on this node, which must be the leader.
func (n *Node) placeAsLeader(req PlaceRequest) (Placement, error) {
	if !n.IsLeader() {
		return Placement{}, ErrNotLeader
	}
	cfg := n.fsm.get()
	snap := n.pack.Snapshot()
	var cands []candidate
	var away []string // the members that aren't online, and why
	for _, a := range snap.Authorities {
		if a.Status == "online" {
			cands = append(cands, candidate{a.Name, cfg.Members[a.Name].URL, a.Host})
		} else {
			away = append(away, n.pack.awayText(a.Name, a.Status))
		}
	}
	if m, ok := cfg.Members[req.Pinned]; ok && req.Pinned != "" {
		found := false
		for _, c := range cands {
			found = found || c.Name == req.Pinned
		}
		if !found {
			_ = m
			return Placement{}, errNotReady
		}
	} else if req.Pinned != "" {
		return Placement{}, ErrUnknownAuthority
	}
	c, err := schedule(cands, req)
	switch {
	case err == nil:
	case errors.Is(err, ErrNoneOnline) && len(away) > 0:
		return Placement{}, fmt.Errorf("%w: %s", ErrNoneOnline, strings.Join(away, ", "))
	case len(away) > 0 && req.Pinned == "":
		return Placement{}, fmt.Errorf("%w; not online, so not considered: %s", err, strings.Join(away, ", "))
	default:
		return Placement{}, err
	}
	term := n.Term()
	n.observeTerm(term)
	p := Placement{ID: randomToken(8), Authority: c.Name, URL: c.URL, Term: term, Requester: req.Requester}
	n.issued.add(p)
	return p, nil
}

// Place asks the pack leader where new work runs: (authority, term). Without a leader the
// request queues and retries with backoff, up to PlaceTimeout, so a failover only delays it.
func (n *Node) Place(ctx context.Context, req PlaceRequest) (Placement, error) {
	if !n.InPack() {
		return Placement{}, ErrNotInPack
	}
	if req.Requester == "" {
		req.Requester = n.Name()
	}
	ctx, cancel := context.WithTimeout(ctx, n.cfg.PlaceTimeout)
	defer cancel()
	delay := 100 * time.Millisecond
	var last error
	for {
		p, err := n.placeOnce(ctx, req)
		if err == nil {
			return p, nil
		}
		last = err
		if !retryable(err) {
			return Placement{}, err
		}
		select {
		case <-ctx.Done():
			if errors.Is(last, errNotReady) {
				return Placement{}, last
			}
			return Placement{}, ErrNoLeader
		case <-time.After(delay):
		}
		if delay *= 2; delay > 2*time.Second {
			delay = 2 * time.Second
		}
	}
}

func retryable(err error) bool {
	if errors.Is(err, ErrNoCapacity) || errors.Is(err, ErrNoneOnline) || errors.Is(err, ErrIncapable) || errors.Is(err, ErrTooSmall) || errors.Is(err, ErrUnknownAuthority) || errors.Is(err, ErrNotInPack) {
		return false
	}
	return true // no leader, leader changed, network errors, errNotReady
}

func (n *Node) placeOnce(ctx context.Context, req PlaceRequest) (Placement, error) {
	if n.IsLeader() {
		return n.placeAsLeader(req)
	}
	_, url := n.Leader()
	if url == "" {
		return Placement{}, ErrNoLeader
	}
	var p Placement
	err := n.call(ctx, url, http.MethodPost, "/quorum/place", req, &p)
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.Status == http.StatusServiceUnavailable && ae.Code == "" {
			return Placement{}, err
		}
		return Placement{}, err
	}
	if p.Term <= n.Term() { // the fence only moves to terms raft has seen
		n.observeTerm(p.Term)
	}
	return p, nil
}

// observeTerm records the newest leader term seen.
func (n *Node) observeTerm(t uint64) {
	for {
		cur := n.maxTerm.Load()
		if t <= cur || n.maxTerm.CompareAndSwap(cur, t) {
			return
		}
	}
}

// Execute runs the placement p on its authority, with payload for the thread or sub-agent.
// The target rejects p if its term is older than one it has already seen.
func (n *Node) Execute(ctx context.Context, p Placement, payload json.RawMessage) (json.RawMessage, error) {
	p.Payload = payload
	if p.Authority == n.Name() || p.URL == "" {
		return n.AcceptPlacement(ctx, p)
	}
	var out struct {
		Result json.RawMessage `json:"result"`
	}
	if err := n.call(ctx, p.URL, http.MethodPost, "/quorum/execute", p, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// AcceptPlacement is the executor: it fences on the term, then calls Config.Execute.
func (n *Node) AcceptPlacement(ctx context.Context, p Placement) (json.RawMessage, error) {
	if err := n.CheckTerm(p.Term); err != nil {
		return nil, err
	}
	if n.cfg.Execute == nil {
		return nil, errors.New("this authority can't execute placements")
	}
	return n.cfg.Execute(ctx, p)
}

// CheckTerm is the fence: a placement from a term older than the newest seen, from a
// placement or from raft itself, is rejected with ErrStaleTerm. So is one from a term raft
// hasn't reached here (after a moment for it to catch up): taking it would move the fence past
// every real placement.
func (n *Node) CheckTerm(term uint64) error {
	if !n.InPack() {
		return nil
	}
	if r := n.raftNode(); r != nil && term > n.Term() {
		deadline := time.Now().Add(termWait)
		for term > n.Term() && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if term > n.Term() {
			return fmt.Errorf("%w: term %d is ahead of the pack's (%d)", ErrStaleTerm, term, n.Term())
		}
	}
	n.observeTerm(n.Term())
	if term < n.maxTerm.Load() {
		return ErrStaleTerm
	}
	n.observeTerm(term)
	return nil
}

// termWait is how long CheckTerm waits for raft to reach a placement's term.
var termWait = 2 * time.Second

func timeNow() time.Time { return time.Now().UTC() }

// canRun reports whether the candidate can run one of kinds: any, when kinds is empty; when it
// hasn't reported its capabilities, only for an unzoned project.
func (c candidate) canRun(kinds []string, zoned bool) bool {
	if len(kinds) == 0 {
		return true
	}
	if c.Host.Caps == nil {
		return !zoned
	}
	for _, k := range kinds {
		if slices.Contains(c.Host.Caps, k) {
			return true
		}
	}
	return false
}

// placementLog is the placements this leader made and their executors haven't confirmed yet.
// An executor confirms each one once, within placementTTL, before it runs it (verifyPlacement).
type placementLog struct {
	mu sync.Mutex
	m  map[string]issuedPlacement
}

type issuedPlacement struct {
	p  Placement
	at time.Time
}

const placementTTL = 2 * time.Minute

func (l *placementLog) add(p Placement) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]issuedPlacement{}
	}
	now := time.Now()
	for id, e := range l.m {
		if now.Sub(e.at) > placementTTL {
			delete(l.m, id)
		}
	}
	l.m[p.ID] = issuedPlacement{p: p, at: now}
}

// take returns and drops the placement id if this leader made it for authority.
func (l *placementLog) take(id, authority string) (Placement, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.m[id]
	if !ok || e.p.Authority != authority {
		return Placement{}, false
	}
	delete(l.m, id)
	if time.Since(e.at) > placementTTL {
		return Placement{}, false
	}
	return e.p, true
}

// verifyPlacement checks a placement another member brought for this authority to run: the
// current leader made it, for this authority, at that member's request, in that term. The
// leader answers for each placement once.
func (n *Node) verifyPlacement(ctx context.Context, from string, p Placement) error {
	me := n.Name()
	switch {
	case p.ID == "":
		return fmt.Errorf("%w: it has no id", ErrNotPlaced)
	case p.Authority != me:
		return fmt.Errorf("%w: it is for %s, not %s", ErrNotPlaced, p.Authority, me)
	case p.Requester != from:
		return fmt.Errorf("%w: %s asked for it, not %s", ErrNotPlaced, p.Requester, from)
	}
	var got Placement
	if n.IsLeader() {
		var ok bool
		if got, ok = n.issued.take(p.ID, me); !ok {
			return ErrNotPlaced
		}
	} else {
		_, url := n.Leader()
		if url == "" {
			return ErrNoLeader
		}
		if err := n.call(ctx, url, http.MethodPost, "/quorum/placement", map[string]string{"id": p.ID}, &got); err != nil {
			return fmt.Errorf("%w: %v", ErrNotPlaced, err)
		}
	}
	if got.ID != p.ID || got.Authority != p.Authority || got.Term != p.Term || got.Requester != p.Requester {
		return ErrNotPlaced
	}
	return nil
}
