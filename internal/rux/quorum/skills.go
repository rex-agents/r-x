package quorum

import (
	"bytes"
	"context"
	"fmt"
	"net/http"

	"github.com/rex-agents/r-x/internal/rix"
)

// Skills in a pack come from the vault host's machine: its ~/.claude/skills, ~/.codex/skills and
// ~/.agents/skills, where rix syncs from. A member asks the vault host for the list, and for an
// archive of the skills a guest of its gets, which rix on the vault host builds under the same
// hardening rules as any sync (no links out of a skill's folder, no credential-looking files,
// a size cap). Any member may ask: skills aren't secrets, and nothing that looks like one is
// sent. Every archive request is audited on the vault host as "skills".

// SkillsArchive is the vault host's answer to an archive request.
type SkillsArchive struct {
	Tar      []byte   `json:"tar"`
	Warnings []string `json:"warnings,omitempty"`
}

type skillsRequest struct {
	Thread string   `json:"thread,omitempty"`
	Names  []string `json:"names"`
}

// skillsHome is the home-shaped folder the vault host reads skills from: "" for its own.
func (n *Node) skillsHome() string {
	n.mu.RLock()
	f := n.cfg.SkillsHome
	n.mu.RUnlock()
	if f != nil {
		return f()
	}
	return ""
}

// SetSkillsHome changes the folder this authority, as the vault host, lists and sends skills from.
func (n *Node) SetSkillsHome(f func() string) {
	n.mu.Lock()
	n.cfg.SkillsHome = f
	n.mu.Unlock()
}

// vaultHostURL is the vault host's quorum URL, or "" when this authority is the vault host.
func (n *Node) vaultHostURL() (string, error) {
	if !n.InPack() {
		return "", ErrNotInPack
	}
	host := n.fsm.get().VaultHost
	if host == n.Name() {
		return "", nil
	}
	m, ok := n.memberByName(host)
	if !ok {
		return "", fmt.Errorf("%w: no vault host in the pack", ErrVaultUnreachable)
	}
	return m.URL, nil
}

// VaultSkills lists the skills on the vault host's machine.
func (n *Node) VaultSkills(ctx context.Context) ([]rix.SkillInfo, error) {
	url, err := n.vaultHostURL()
	if err != nil {
		return nil, err
	}
	if url == "" {
		return rix.ListSkills(n.skillsHome()), nil
	}
	var out struct {
		Skills []rix.SkillInfo `json:"skills"`
	}
	if err := n.call(ctx, url, http.MethodGet, "/quorum/skills", nil, &out); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrVaultUnreachable, n.fsm.get().VaultHost, err)
	}
	return out.Skills, nil
}

// VaultSkillsArchive fetches the named skills from the vault host, as a tar for
// rix.ExtractSkillsArchive.
func (n *Node) VaultSkillsArchive(ctx context.Context, thread string, names []string) (*SkillsArchive, error) {
	url, err := n.vaultHostURL()
	if err != nil {
		return nil, err
	}
	if url == "" {
		return n.buildSkillsArchive(n.Name(), thread, names)
	}
	var out SkillsArchive
	if err := n.call(ctx, url, http.MethodPost, "/quorum/skills/archive", skillsRequest{Thread: thread, Names: names}, &out); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrVaultUnreachable, n.fsm.get().VaultHost, err)
	}
	return &out, nil
}

func (n *Node) buildSkillsArchive(member, thread string, names []string) (*SkillsArchive, error) {
	var buf bytes.Buffer
	warnings, err := rix.WriteSkillsArchive(&buf, n.skillsHome(), names)
	result := "ok"
	if err != nil {
		result = "error"
	}
	n.vhost.audit(AuditEntry{Member: member, Thread: thread, Secret: "skills", Result: result})
	if err != nil {
		return nil, err
	}
	return &SkillsArchive{Tar: buf.Bytes(), Warnings: warnings}, nil
}

// vaultHostOnly authenticates a member and checks this authority is the vault host.
func (n *Node) vaultHostOnly(w http.ResponseWriter, r *http.Request) (string, bool) {
	member, ok := n.authenticate(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return "", false
	}
	if cfg := n.fsm.get(); cfg.VaultHost != n.Name() {
		writeJSON(w, http.StatusMisdirectedRequest, &apiError{Code: "not_vault_host", Msg: "this authority isn't the vault host, " + cfg.VaultHost + " is"})
		return "", false
	}
	return member, true
}

func (n *Node) handleSkills(w http.ResponseWriter, r *http.Request) {
	if _, ok := n.vaultHostOnly(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": rix.ListSkills(n.skillsHome())})
}

func (n *Node) handleSkillsArchive(w http.ResponseWriter, r *http.Request) {
	member, ok := n.vaultHostOnly(w, r)
	if !ok {
		return
	}
	var req skillsRequest
	if err := readJSON(r, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	a, err := n.buildSkillsArchive(member, req.Thread, req.Names)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, &apiError{Code: "error", Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, a)
}
