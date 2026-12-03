package quorum

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The vault host's own policy. The policy in the replicated config is a copy, for every member
// to read and for a new vault host to start from when the old one is gone for good; the vault
// host answers only from its own, kept in ~/.rux/quorum-vault-policy.json, which only its
// operator changes (rux quorum policy on the vault host). What the pack leader, or anything
// else that writes the replicated config, puts there doesn't change what a member may read.
//
// When the role moves, the new vault host takes the policy from the previous one: the previous
// one hands it over only to the member it moved the role to itself (rux quorum vault-host on
// the vault host). A previous vault host that can't be reached (the documented way out when it
// is gone) leaves the new one with the replicated copy. An authority that loses the role
// without handing it over keeps its own policy, and takes it up again if the role comes back.

type vaultPolicyState struct {
	Policy Policy `json:"policy"`
	// Tokens are the credential hash each member's entry was written for. An entry applies only
	// to that credential, so a name that joins again (with a new credential) starts from the
	// defaults, like any new member.
	Tokens map[string]string `json:"tokens"`
	// Active: this authority is the vault host and answers from Policy.
	Active bool `json:"active"`
	// HandedTo is the member this authority handed the role to, with Policy.
	HandedTo string `json:"handed_to,omitempty"`
	// Lost: the role moved away without this authority handing it over.
	Lost bool `json:"lost,omitempty"`
	// Refused says why this authority, made vault host, doesn't answer yet.
	Refused string `json:"refused,omitempty"`
}

type vaultPolicy struct {
	n       *Node
	mu      sync.Mutex
	st      *vaultPolicyState // nil until loaded
	lastTry time.Time
}

func vaultPolicyPath(dir string) string { return filepath.Join(dir, "quorum-vault-policy.json") }

func (v *vaultPolicy) loadLocked() *vaultPolicyState {
	if v.st != nil {
		return v.st
	}
	st := &vaultPolicyState{}
	if data, err := os.ReadFile(vaultPolicyPath(v.n.cfg.Dir)); err == nil {
		if err := json.Unmarshal(data, st); err != nil {
			v.n.logf("quorum: reading the vault policy: %v", err)
			st = &vaultPolicyState{Refused: "this authority's vault policy file is unreadable"}
		}
	}
	if st.Policy.Members == nil {
		st.Policy.Members = map[string]MemberPolicy{}
	}
	if st.Tokens == nil {
		st.Tokens = map[string]string{}
	}
	v.st = st
	return st
}

func (v *vaultPolicy) saveLocked() {
	data, _ := json.MarshalIndent(v.st, "", "  ")
	path := vaultPolicyPath(v.n.cfg.Dir)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		v.n.logf("quorum: saving the vault policy: %v", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		v.n.logf("quorum: saving the vault policy: %v", err)
	}
}

// reset drops the policy (a new pack, or this authority left).
func (v *vaultPolicy) reset() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.st = nil
	os.Remove(vaultPolicyPath(v.n.cfg.Dir))
}

// sync brings the local state in line with the replicated vault host: it takes up the role
// (with the policy it's handed) or gives it up.
func (v *vaultPolicy) sync(ctx context.Context) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.syncLocked(ctx)
}

func (v *vaultPolicy) syncLocked(ctx context.Context) {
	n := v.n
	st := n.getState()
	if st == nil {
		return
	}
	cfg := n.fsm.get()
	me := st.Name
	s := v.loadLocked()
	if cfg.VaultHost != me {
		if s.Active || s.Refused != "" {
			if s.Active && s.HandedTo != cfg.VaultHost {
				s.Lost = true
				n.logf("quorum: the vault host role moved to %s without this authority handing it over; it keeps its policy", cfg.VaultHost)
			}
			s.Active, s.Refused = false, ""
			v.saveLocked()
		}
		return
	}
	if s.Active || cfg.VaultHost == "" {
		return
	}
	v.lastTry = time.Now()
	if mine, ok := cfg.Members[me]; !ok || mine.TokenHash != hashToken(st.Token) {
		s.Refused = "this authority's own membership in the replicated config doesn't match its credential"
		v.saveLocked()
		return
	}
	adopt := func(p Policy, tokens map[string]string) {
		s.Policy, s.Tokens = p, tokens
		if s.Policy.Members == nil {
			s.Policy.Members = map[string]MemberPolicy{}
		}
		if s.Tokens == nil {
			s.Tokens = map[string]string{}
		}
	}
	replicated := func() (Policy, map[string]string) {
		tokens := map[string]string{}
		for name := range cfg.Policy.Members {
			if m, ok := cfg.Members[name]; ok {
				tokens[name] = m.TokenHash
			}
		}
		return cfg.Policy, tokens
	}
	switch {
	case s.Lost:
		// It had the role and lost it without handing it over: it goes on with its own policy.
	case cfg.PrevVaultHost == "" || cfg.PrevVaultHost == me || cfg.PrevVaultHostURL == "":
		// The pack's creator, or a vault host that kept its policy only in the replicated
		// config (rux before the policy file): it starts from that copy, once. From then on
		// it answers from its own file.
		p, tokens := replicated()
		adopt(p, tokens)
		n.logf("quorum: this authority is the vault host and had no policy file; it starts from the pack's copy of the policy (%d member entries), kept from now on in %s",
			len(p.Members), vaultPolicyPath(n.cfg.Dir))
	default:
		var h vaultHandover
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := n.call(cctx, cfg.PrevVaultHostURL, http.MethodPost, "/quorum/vault/handover", nil, &h)
		cancel()
		var ae *apiError
		switch {
		case err == nil:
			adopt(h.Policy, h.Tokens)
		case errors.As(err, &ae) && ae.Status == http.StatusConflict:
			s.Refused = fmt.Sprintf("%s made this authority the vault host without handing over its policy (%s). On %s, run: rux quorum vault-host %s",
				cfg.PrevVaultHost, ae.Msg, cfg.PrevVaultHost, me)
			v.saveLocked()
			n.logf("quorum: %s", s.Refused)
			return
		default:
			n.logf("quorum: the previous vault host %s didn't hand over its policy (%v); this authority starts from the pack's copy", cfg.PrevVaultHost, err)
			adopt(replicated())
		}
	}
	s.Active, s.Lost, s.Refused, s.HandedTo = true, false, "", ""
	v.saveLocked()
}

// ensureLocked makes sure this authority, as the vault host, has taken up the role, and says
// why not if it hasn't.
func (v *vaultPolicy) ensureLocked(ctx context.Context) (*vaultPolicyState, error) {
	s := v.loadLocked()
	if !s.Active && (s.Refused == "" || time.Since(v.lastTry) > 3*time.Second) {
		v.syncLocked(ctx)
	}
	if !s.Active {
		msg := s.Refused
		if msg == "" {
			msg = "this authority isn't the vault host"
		}
		return nil, fmt.Errorf("%w: %s", ErrVaultDenied, msg)
	}
	return s, nil
}

// entry is member's allowance in s: its own entry when it was written for the credential the
// member has now, else the defaults a new member gets.
func (s *vaultPolicyState) entry(member, tokenHash string) MemberPolicy {
	if mp, ok := s.Policy.Members[member]; ok && s.Tokens[member] == tokenHash {
		return mp
	}
	return MemberPolicy{Allow: append([]string(nil), DefaultAllow...)}
}

// allows reports whether member may read secret, by this vault host's own policy. An error
// means this authority doesn't answer as the vault host (yet).
func (v *vaultPolicy) allows(ctx context.Context, member string, secrets ...string) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s, err := v.ensureLocked(ctx)
	if err != nil {
		return false, err
	}
	m, ok := v.n.memberByName(member)
	if !ok {
		return false, nil
	}
	p := Policy{Members: map[string]MemberPolicy{member: s.entry(member, m.TokenHash)}}
	for _, secret := range secrets {
		if p.Allows(member, secret) {
			return true, nil
		}
	}
	return false, nil
}

// effective is the policy as this vault host applies it, one entry per member.
func (v *vaultPolicy) effectiveLocked(s *vaultPolicyState) Policy {
	cfg := v.n.fsm.get()
	p := Policy{Members: map[string]MemberPolicy{}}
	for name, m := range cfg.Members {
		p.Members[name] = s.entry(name, m.TokenHash)
	}
	return p
}

// Effective is the vault host's policy, or false when this authority isn't the vault host.
func (v *vaultPolicy) Effective(ctx context.Context) (Policy, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s, err := v.ensureLocked(ctx)
	if err != nil {
		return Policy{}, false
	}
	return v.effectiveLocked(s), true
}

// update changes the vault host's policy with fn and returns the result.
func (v *vaultPolicy) update(ctx context.Context, fn func(*Policy) error) (Policy, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s, err := v.ensureLocked(ctx)
	if err != nil {
		return Policy{}, err
	}
	p := v.effectiveLocked(s)
	if err := fn(&p); err != nil {
		return Policy{}, err
	}
	for name, mp := range p.Members {
		m, ok := v.n.memberByName(name)
		if !ok {
			continue
		}
		s.Policy.Members[name] = mp
		s.Tokens[name] = m.TokenHash
	}
	v.saveLocked()
	return v.effectiveLocked(s), nil
}

// handOver records that this authority hands the role to name ("" takes that back).
func (v *vaultPolicy) handOver(name string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s := v.loadLocked()
	s.HandedTo = name
	if name != "" {
		s.Lost = false
	}
	v.saveLocked()
}

type vaultHandover struct {
	Policy Policy            `json:"policy"`
	Tokens map[string]string `json:"tokens"`
}

// handleVaultHandover answers the vault host this authority handed the role to with its policy.
func (n *Node) handleVaultHandover(w http.ResponseWriter, r *http.Request, from string) {
	v := n.vpol
	v.mu.Lock()
	defer v.mu.Unlock()
	cfg := n.fsm.get()
	if cfg.VaultHost == n.Name() || cfg.VaultHost != from {
		writeJSON(w, http.StatusConflict, &apiError{Msg: from + " isn't the vault host"})
		return
	}
	v.syncLocked(r.Context()) // notes a move it didn't make before answering
	s := v.loadLocked()
	switch {
	case s.HandedTo == from:
		writeJSON(w, http.StatusOK, vaultHandover{Policy: s.Policy, Tokens: s.Tokens})
	case s.Lost || s.HandedTo != "":
		writeJSON(w, http.StatusConflict, &apiError{Msg: n.Name() + " didn't hand the role over"})
	default:
		writeJSON(w, http.StatusNotFound, &apiError{Msg: n.Name() + " has no record of the vault host role"})
	}
}
