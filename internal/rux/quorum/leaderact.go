package quorum

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// LeaderTermHeader carries the raft term in which the pack leader sends a request for its user:
// an action on a thread another member runs. The member that runs the thread carries it out
// only if, in its own view of the pack, the sender leads in exactly that term (CheckLeader).
const LeaderTermHeader = "X-Rux-Leader-Term"

var (
	// ErrNotPackLeader is a request for the leader's user from an authority that isn't the leader.
	ErrNotPackLeader = errors.New("not the pack leader")
	// ErrStaleLeaderTerm is such a request in a term the pack has moved past, or hasn't reached.
	ErrStaleLeaderTerm = errors.New("stale leader term")
)

// LeaderTerm confirms with a quorum of the pack that this authority still leads, and returns
// the term it leads in. An authority that lost leadership without noticing yet (cut off from
// the rest) gets an error instead of a term the others have moved past.
func (n *Node) LeaderTerm(ctx context.Context) (uint64, error) {
	r := n.raftNode()
	if r == nil || !n.IsLeader() {
		return 0, ErrNotPackLeader
	}
	term := n.Term()
	done := make(chan error, 1)
	go func() { done <- r.VerifyLeader().Error() }()
	select {
	case err := <-done:
		if err != nil {
			return 0, fmt.Errorf("%w: %v", ErrNotPackLeader, err)
		}
	case <-ctx.Done():
		return 0, fmt.Errorf("%w: couldn't confirm leadership with the pack: %v", ErrNotPackLeader, ctx.Err())
	}
	if n.Term() != term || !n.IsLeader() {
		return 0, ErrNotPackLeader
	}
	return term, nil
}

// CheckLeader reports whether member from leads the pack in term, as this authority's raft sees
// it. A term behind this authority's is over (ErrStaleLeaderTerm); one ahead, or a leader this
// authority hasn't heard of yet, gets a short wait for raft to catch up (termWait), then is
// refused. In a term, raft has at most one leader, so from leading in this authority's current
// term is from being the leader now.
func (n *Node) CheckLeader(from string, term uint64) error {
	if !n.InPack() || n.raftNode() == nil || from == "" {
		return ErrNotPackLeader
	}
	deadline := time.Now().Add(termWait)
	for {
		cur := n.Term()
		leader, _ := n.Leader()
		switch {
		case term < cur:
			return fmt.Errorf("%w: term %d is over, the pack is in term %d", ErrStaleLeaderTerm, term, cur)
		case term == cur && leader == from:
			return nil
		case term == cur && leader != "":
			return fmt.Errorf("%w: %s doesn't lead the pack in term %d, %s does", ErrNotPackLeader, from, term, leader)
		}
		if !time.Now().Before(deadline) {
			if term > cur {
				return fmt.Errorf("%w: term %d is ahead of the pack's (%d)", ErrStaleLeaderTerm, term, cur)
			}
			return fmt.Errorf("%w: this authority knows no leader in term %d", ErrNotPackLeader, term)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
