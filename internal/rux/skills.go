package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
)

// Per-project skills (docs/rux/projects-and-managers.md, docs/rix/agent-setup-sync.md).
//
// A skill is a folder with a SKILL.md that an agent loads on demand. rix copies skills from the
// machine whose vault a thread uses (this one, or in a pack the vault host) into the thread's
// guest; the repo's own skills (.claude/skills, .agents/skills) come with the checkout.
//
// Which of the machine's skills go in is a policy: "all" (every skill, as rix always did) or
// "choose" (only the ones listed). The authority has a default policy, in skills.json; a project
// with no policy of its own follows it. In choose mode a skill that wasn't there when the policy
// was saved is new, and off until switched on.
//
// A repo skill with the same name as one of the machine's wins inside that project: the
// machine's copy isn't sent to its guests (Claude Code would otherwise prefer the personal one).
//
// The list a guest gets is resolved when its thread starts (rox up --skills) and again when the
// policy, or the skills, change: rux then runs rix apply --setup-only between turns, holding the
// thread's next message until it's done. A guest that's asleep syncs when it wakes.

const (
	skillModeAll    = "all"
	skillModeChoose = "choose"
)

// skillPolicy is which of the machine's skills a project's guests get.
type skillPolicy struct {
	Mode    string   `json:"mode"`              // "all" or "choose"
	Enabled []string `json:"enabled,omitempty"` // in choose mode, the skills that go in
	Known   []string `json:"known,omitempty"`   // the skills there were when it was saved: any other is new
}

func (p skillPolicy) normalize() (skillPolicy, error) {
	switch p.Mode {
	case "":
		p.Mode = skillModeAll
	case skillModeAll, skillModeChoose:
	default:
		return p, fmt.Errorf(`skills.mode is "all" or "choose", not %q`, p.Mode)
	}
	var err error
	if p.Enabled, err = rix.ParseSkillList(strings.Join(p.Enabled, ",")); err != nil {
		return p, fmt.Errorf("skills.enabled: %v", err)
	}
	if p.Known, err = rix.ParseSkillList(strings.Join(p.Known, ",")); err != nil {
		return p, fmt.Errorf("skills.known: %v", err)
	}
	sort.Strings(p.Enabled)
	sort.Strings(p.Known)
	if len(p.Enabled) == 0 {
		p.Enabled = nil
	}
	if len(p.Known) == 0 {
		p.Known = nil
	}
	return p, nil
}

// on reports whether the policy sends a skill of the machine's.
func (p skillPolicy) on(name string) bool {
	return p.Mode != skillModeChoose || slices.Contains(p.Enabled, name)
}

// isNew reports whether a skill appeared after a choose policy was saved.
func (p skillPolicy) isNew(name string) bool {
	return p.Mode == skillModeChoose && !slices.Contains(p.Known, name) && !slices.Contains(p.Enabled, name)
}

func skillsPolicyPath(dir string) string { return filepath.Join(dir, "skills.json") }

// loadDefaultSkills is the authority-wide default; none saved is "all".
func loadDefaultSkills(dir string) skillPolicy {
	p := skillPolicy{Mode: skillModeAll}
	if b, err := os.ReadFile(skillsPolicyPath(dir)); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	if n, err := p.normalize(); err == nil {
		return n
	}
	return skillPolicy{Mode: skillModeAll}
}

func saveDefaultSkills(dir string, p skillPolicy) error {
	b, _ := json.MarshalIndent(p, "", "  ")
	return writeFileAtomic(skillsPolicyPath(dir), append(b, '\n'))
}

// projectSkillPolicy is a project's policy and whose it is: "project" or "authority".
func (s *server) projectSkillPolicy(pid string) (skillPolicy, string) {
	s.mu.Lock()
	p := s.projects[pid]
	var own *skillPolicy
	if p != nil && p.Skills != nil {
		c := *p.Skills
		own = &c
	}
	s.mu.Unlock()
	if own != nil {
		return *own, "project"
	}
	return loadDefaultSkills(s.dataDir), "authority"
}

// threadSkillPolicy is the policy for a thread's guest: the one a placed thread brought from the
// authority whose project it is, else its project's here.
func (s *server) threadSkillPolicy(m *threadMeta) skillPolicy {
	if m.SkillPolicy != nil {
		return *m.SkillPolicy
	}
	p, _ := s.projectSkillPolicy(m.Project)
	return p
}

// ---- where skills come from ----

// skillsCache keeps the listings for a while: they read every skill's files.
type skillsCache struct {
	mu   sync.Mutex
	host map[string]skillsListing // by vault: "local" or "leader"
	repo map[string]skillsListing // by repo|branch or dir
}

type skillsListing struct {
	at     time.Time
	skills []rix.SkillInfo
	where  string
	err    error
}

const (
	hostSkillsTTL = time.Minute
	repoSkillsTTL = 10 * time.Minute
)

func (c *skillsCache) clear() {
	c.mu.Lock()
	c.host, c.repo = nil, nil
	c.mu.Unlock()
}

// skillVault is where a thread's (or a project's) skills come from: the vault host's machine
// for the leader vault in a pack, else this one.
func (s *server) skillVault(m *threadMeta) string {
	if s.vaultFor(m) == "leader" && s.node != nil && s.node.InPack() && s.node.Config().VaultHost != s.node.Name() {
		return "leader"
	}
	return "local"
}

// hostSkills lists the skills of the machine a vault's guests get theirs from, and says which.
func (s *server) hostSkills(ctx context.Context, vault string) ([]rix.SkillInfo, string, error) {
	s.skills.mu.Lock()
	if l, ok := s.skills.host[vault]; ok && time.Since(l.at) < hostSkillsTTL {
		s.skills.mu.Unlock()
		return l.skills, l.where, l.err
	}
	s.skills.mu.Unlock()
	var l skillsListing
	if vault == "leader" {
		l.where = "the vault host " + s.node.Config().VaultHost
		l.skills, l.err = s.node.VaultSkills(ctx)
	} else {
		l.where = "this machine"
		if s.node != nil && s.node.InPack() {
			l.where = "this machine (" + s.authName() + ")"
		}
		l.skills = rix.ListSkills(s.skillsHome)
	}
	l.at = time.Now()
	s.skills.mu.Lock()
	if s.skills.host == nil {
		s.skills.host = map[string]skillsListing{}
	}
	s.skills.host[vault] = l
	s.skills.mu.Unlock()
	return l.skills, l.where, l.err
}

// repoSkillRoots are the folders in a checkout that engines read skills from.
func repoSkillRoots(dir string) []rix.SkillRoot {
	return []rix.SkillRoot{
		{Dir: filepath.Join(dir, ".claude", "skills"), Guest: ".claude/skills", Agent: "claude"},
		{Dir: filepath.Join(dir, ".agents", "skills"), Guest: ".agents/skills", Agent: "codex"},
	}
}

// repoSkillsFromTree reads git ls-tree -r -l output for .claude/skills and .agents/skills into
// skill listings; skillMD reads a SKILL.md at a path in the tree.
func repoSkillsFromTree(tree string, skillMD func(path string) string) []rix.SkillInfo {
	byName := map[string]*rix.SkillInfo{}
	has := map[string]bool{} // root/name with a SKILL.md
	for _, line := range strings.Split(tree, "\n") {
		meta, p, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta) // mode type sha size
		if len(f) < 4 || f[1] != "blob" {
			continue
		}
		parts := strings.SplitN(p, "/", 4)
		if len(parts) < 4 || parts[1] != "skills" {
			continue
		}
		root, name, rel := parts[0]+"/skills", parts[2], parts[3]
		info := byName[name]
		if info == nil {
			info = &rix.SkillInfo{Name: name}
			byName[name] = info
		}
		if !slices.Contains(info.Roots, root) {
			info.Roots = append(info.Roots, root)
			e := rix.EngineClaude
			if root == ".agents/skills" {
				e = rix.EngineCodex
			}
			if !slices.Contains(info.Engines, e) {
				info.Engines = append(info.Engines, e)
			}
		}
		info.Files++
		var size int64
		fmt.Sscan(f[3], &size)
		info.Size += size
		if rel == "SKILL.md" {
			has[name] = true
			if info.Description == "" && len(has) <= 50 {
				fm := rix.Frontmatter([]byte(skillMD(p)))
				info.Title, info.Description = fm["name"], fm["description"]
			}
		}
	}
	var out []rix.SkillInfo
	for name, info := range byName {
		if has[name] {
			sort.Strings(info.Engines)
			out = append(out, *info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// repoSkills lists a project's own skills: in its directory, or on its branch.
func (s *server) repoSkills(ctx context.Context, p project) ([]rix.SkillInfo, error) {
	if p.Repo == "" && p.Dir == "" {
		return nil, nil
	}
	key := p.Dir
	if key == "" {
		key = p.Repo + "|" + p.Branch
	}
	s.skills.mu.Lock()
	if l, ok := s.skills.repo[key]; ok && time.Since(l.at) < repoSkillsTTL {
		s.skills.mu.Unlock()
		return l.skills, l.err
	}
	s.skills.mu.Unlock()
	var l skillsListing
	if p.Dir != "" {
		l.skills = rix.ListSkillsIn(repoSkillRoots(p.Dir))
	} else {
		token := ""
		if s.gh.enabled() && strings.HasPrefix(p.Repo, githubGitURL+"/") {
			token, _ = s.gh.tokenFrom(ctx, s.vaultFor(&threadMeta{}), "")
		}
		f, err := readRoxFiles(p.Repo, p.Branch, token)
		switch {
		case err != nil:
			l.err = err
		case !f.SkillsRead:
			l.err = errors.New("couldn't list the branch's skill folders")
		default:
			l.skills = f.Skills
		}
	}
	l.at = time.Now()
	s.skills.mu.Lock()
	if s.skills.repo == nil {
		s.skills.repo = map[string]skillsListing{}
	}
	s.skills.repo[key] = l
	s.skills.mu.Unlock()
	return l.skills, l.err
}

// resolveSkills is the list of the machine's skills a guest gets: the ones the policy has on,
// that aren't too large to copy, and that the repo has no skill of the same name as.
func resolveSkills(p skillPolicy, host, repo []rix.SkillInfo) []string {
	out := []string{}
	for _, h := range host {
		if !p.on(h.Name) || h.TooLarge || h.Error != "" || slices.ContainsFunc(repo, func(r rix.SkillInfo) bool { return r.Name == h.Name }) {
			continue
		}
		out = append(out, h.Name)
	}
	sort.Strings(out)
	return out
}

// ---- the API ----

// skillRow is one skill in the settings list.
type skillRow struct {
	rix.SkillInfo
	Source   string   `json:"source"`              // "host", "repo" or "rux" (a built-in workflow: /NAME expands it, nothing is copied)
	On       bool     `json:"on"`                  // goes into this project's guests
	AlwaysOn bool     `json:"always_on,omitempty"` // a repo skill: comes with the checkout
	New      bool     `json:"new,omitempty"`       // appeared after a choose policy was saved
	Clash    []string `json:"clash,omitempty"`     // a host skill: the repo's folders with the same name; a repo skill: the machine's
	Secrets  int      `json:"secrets,omitempty"`   // files left out because they look like credentials
}

// skillGuest is one guest's sync status.
type skillGuest struct {
	Guest   string    `json:"guest"`
	Thread  string    `json:"thread"`
	Title   string    `json:"title,omitempty"`
	State   string    `json:"state"` // synced, waiting, asleep, syncing, failed, starting
	Skills  int       `json:"skills"`
	At      time.Time `json:"at,omitempty"`
	Error   string    `json:"error,omitempty"`
	Remote  bool      `json:"remote,omitempty"`  // on Fly, Railway or Proxmox: the files leave this machine
	Pending bool      `json:"pending,omitempty"` // a change is waiting for it
}

type skillsView struct {
	Project   string       `json:"project,omitempty"`
	Policy    skillPolicy  `json:"policy"`    // the one in effect
	Following string       `json:"following"` // "project" or "authority"
	Default   skillPolicy  `json:"default"`   // the authority's
	From      string       `json:"from"`      // "this machine" or "the vault host NAME"
	Vault     string       `json:"vault"`     // "local" or "leader"
	HostError string       `json:"host_error,omitempty"`
	RepoError string       `json:"repo_error,omitempty"`
	Repo      string       `json:"repo,omitempty"`
	Skills    []skillRow   `json:"skills"`
	On        int          `json:"on"`    // how many go into the project's guests (repo skills included)
	Total     int          `json:"total"` // how many there are
	Guests    []skillGuest `json:"guests"`
	MaxMB     int          `json:"max_mb"`
}

// skillsViewFor builds the settings list for a project, or for the authority default ("").
func (s *server) skillsViewFor(ctx context.Context, pid string) (*skillsView, error) {
	v := &skillsView{Project: pid, Default: loadDefaultSkills(s.dataDir), MaxMB: rix.MaxSkillBytes >> 20, Skills: []skillRow{}, Guests: []skillGuest{}}
	var p project
	if pid != "" {
		s.mu.Lock()
		pp := s.projects[pid]
		if pp != nil {
			p = *pp
		}
		s.mu.Unlock()
		if pp == nil {
			return nil, &reqError{404, "no such project"}
		}
		v.Policy, v.Following = s.projectSkillPolicy(pid)
		v.Repo = cmpOr(repoDisplayName(p.Repo), p.Dir)
	} else {
		v.Policy, v.Following = v.Default, "authority"
	}
	v.Vault = s.skillVault(&threadMeta{})
	host, where, err := s.hostSkills(ctx, v.Vault)
	v.From = where
	if err != nil {
		v.HostError = err.Error()
	}
	var repo []rix.SkillInfo
	if pid != "" {
		if repo, err = s.repoSkills(ctx, p); err != nil {
			v.RepoError = err.Error()
		}
	}
	on := resolveSkills(v.Policy, host, repo)
	for _, h := range host {
		r := skillRow{SkillInfo: h, Source: "host", On: slices.Contains(on, h.Name), New: v.Policy.isNew(h.Name)}
		for _, k := range h.Skipped {
			if k.Why == "secret" {
				r.Secrets++
			}
		}
		for _, rs := range repo {
			if rs.Name == h.Name {
				r.Clash = rs.Roots
			}
		}
		v.Skills = append(v.Skills, r)
	}
	for _, rs := range repo {
		r := skillRow{SkillInfo: rs, Source: "repo", On: true, AlwaysOn: true}
		for _, h := range host {
			if h.Name == rs.Name {
				r.Clash = h.Roots
			}
		}
		v.Skills = append(v.Skills, r)
	}
	v.Total = len(v.Skills)
	v.On = len(on) + len(repo)
	// rux's own workflows (builtin_skills.go), always there: rux expands /NAME in a message itself.
	for _, n := range builtinSkills {
		desc, _ := builtinSkillInfo(n)
		v.Skills = append(v.Skills, skillRow{SkillInfo: rix.SkillInfo{Name: n, Description: desc, Roots: []string{}, Engines: []string{"claude-code", "codex", "harness"}}, Source: "rux", On: true, AlwaysOn: true})
	}
	if pid != "" {
		v.Guests = s.skillGuests(pid)
	}
	return v, nil
}

// skillGuests is the sync status of a project's guests.
func (s *server) skillGuests(pid string) []skillGuest {
	out := []skillGuest{}
	seen := map[string]bool{}
	for _, t := range s.threadList() {
		t.mu.Lock()
		m, syncing := t.meta, t.skillSyncing
		t.mu.Unlock()
		if m.Project != pid || m.SkillSync == nil || m.Guest == "" || seen[m.Guest] || m.Archived ||
			m.Status == "destroyed" || m.Status == "destroying" || m.Status == "failed" || m.Status == "lost" {
			continue
		}
		seen[m.Guest] = true
		g := skillGuest{Guest: m.Guest, Thread: m.ID, Title: m.Title, Skills: len(m.SkillSync.Skills), At: m.SkillSync.At,
			Error: m.SkillSync.Error, Remote: remoteRuntime(cmpOr(m.Runtime, "container")), Pending: m.SkillSync.Pending}
		switch {
		case syncing:
			g.State = "syncing"
		case m.Status == "provisioning" || m.Status == "starting":
			g.State = "starting"
		case m.SkillSync.Pending && asleepStatus(m.Status):
			g.State = "asleep"
		case m.SkillSync.Pending:
			g.State = "waiting"
		case m.SkillSync.Error != "":
			g.State = "failed"
		case asleepStatus(m.Status):
			g.State = "asleep"
		default:
			g.State = "synced"
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Guest < out[j].Guest })
	return out
}

func (s *server) threadList() []*thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*thread, 0, len(s.threads))
	for _, t := range s.threads {
		out = append(out, t)
	}
	return out
}

// handleSkills is GET /api/skills?project=ID: the skills list for a project's settings, or
// without a project, for the authority default.
func (s *server) handleSkills(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	v, err := s.skillsViewFor(ctx, r.URL.Query().Get("project"))
	if err != nil {
		httpErr(w, errorCode(err), err.Error())
		return
	}
	writeJSONResp(w, 200, v)
}

// handleSkillsRescan is POST /api/skills/rescan?project=ID: read the skills again, and sync
// guests whose list changed.
func (s *server) handleSkillsRescan(w http.ResponseWriter, r *http.Request) {
	s.skills.clear()
	s.skillsChanged("")
	s.handleSkills(w, r)
}

// handleSkillsDefault is PUT /api/skills/default {mode, enabled}: the authority-wide default.
func (s *server) handleSkillsDefault(w http.ResponseWriter, r *http.Request) {
	var p skillPolicy
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&p); err != nil {
		httpErr(w, 400, `bad JSON: send {"mode": "all"|"choose", "enabled": [...]}`)
		return
	}
	p, err := s.withKnown(r.Context(), p, &threadMeta{})
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	if err := saveDefaultSkills(s.dataDir, p); err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	s.skillsChanged("")
	writeJSONResp(w, 200, p)
}

// withKnown normalizes a policy and records the skills there are now, so later ones show as new.
func (s *server) withKnown(ctx context.Context, p skillPolicy, m *threadMeta) (skillPolicy, error) {
	p, err := p.normalize()
	if err != nil {
		return p, err
	}
	if p.Mode == skillModeChoose {
		known := append([]string{}, p.Known...)
		if host, _, err := s.hostSkills(ctx, s.skillVault(m)); err == nil {
			for _, h := range host {
				known = append(known, h.Name)
			}
		}
		p.Known = known
		return p.normalize()
	}
	p.Enabled, p.Known = nil, nil
	return p, nil
}

// parseProjectSkills reads a project update's "skills": null follows the authority default.
func (s *server) parseProjectSkills(ctx context.Context, raw json.RawMessage) (*skillPolicy, error) {
	if string(bytes.TrimSpace(raw)) == "null" {
		return nil, nil
	}
	var p skillPolicy
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, errors.New(`skills: send {"mode": "all"|"choose", "enabled": [...]}, or null for the authority's default`)
	}
	p, err := s.withKnown(ctx, p, &threadMeta{})
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ---- getting skills into guests ----

// stagedSkillsDir is where rux keeps the vault host's skills for a thread's guest.
func (s *server) stagedSkillsDir(threadID string) string {
	return filepath.Join(s.dataDir, "skills-staged", threadID)
}

// skillsFor resolves the skills a thread's guest gets now. In a pack whose vault host is another
// authority, it stages them from there and returns the folder rix reads them from.
func (s *server) skillsFor(ctx context.Context, m *threadMeta, repo []rix.SkillInfo) (names []string, from string, err error) {
	vault := s.skillVault(m)
	host, where, err := s.hostSkills(ctx, vault)
	if err != nil {
		return []string{}, "", fmt.Errorf("couldn't list the skills on %s: %v", where, err)
	}
	names = resolveSkills(s.threadSkillPolicy(m), host, repo)
	if vault != "leader" {
		return names, "", nil
	}
	a, err := s.node.VaultSkillsArchive(ctx, m.ID, names)
	if err != nil {
		return []string{}, "", fmt.Errorf("couldn't fetch the skills from %s: %v", where, err)
	}
	dir := s.stagedSkillsDir(m.ID)
	tmp := dir + ".new"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return []string{}, "", err
	}
	if err := rix.ExtractSkillsArchive(bytes.NewReader(a.Tar), tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return []string{}, "", err
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		return []string{}, "", err
	}
	return names, dir, nil
}

// roxSkillArgs are rox up's skill flags for a new guest, resolved now and recorded on the thread.
// When the skills can't be listed, the guest gets none rather than this machine's: in a pack,
// the vault host's are the ones a project chose from.
func (s *server) roxSkillArgs(t *thread, m *threadMeta, files roxFiles) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// The repo's skills came with the read for .rox.json (none when that failed).
	names, from, err := s.skillsFor(ctx, m, files.Skills)
	t.mu.Lock()
	t.meta.SkillSync = &skillSync{Skills: names, From: from}
	if err != nil {
		t.meta.SkillSync.Error = err.Error()
	}
	t.saveMeta()
	t.mu.Unlock()
	if err != nil {
		t.event(ruxEv("rux_setup", "text", err.Error()+", so the guest starts without them"))
	} else if len(names) > 0 {
		t.event(ruxEv("rux_setup", "text", fmt.Sprintf("skills for the guest: %s", strings.Join(names, ", "))))
	}
	args := []string{"--skills", cmpOr(strings.Join(names, ","), "none")}
	if from != "" {
		args = append(args, "--skills-from", from)
	}
	return args
}

// skillsSynced records that a new guest got its skills.
func (t *thread) skillsSyncedLocked() {
	if t.meta.SkillSync != nil && t.meta.SkillSync.Error == "" {
		t.meta.SkillSync.At = time.Now()
		t.saveMeta()
	}
}

// skillSync is what a thread's guest has of the skills.
type skillSync struct {
	Skills  []string  `json:"skills"`
	From    string    `json:"from,omitempty"` // the staged folder, in a pack
	At      time.Time `json:"at,omitempty"`   // last synced
	Pending bool      `json:"pending,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// skillsChanged marks the guests of a project (or every project, for "") whose skills may have
// changed, and syncs the ones that are between turns now; the loop takes the others later.
func (s *server) skillsChanged(pid string) {
	for _, t := range s.threadList() {
		t.mu.Lock()
		if t.meta.SkillSync != nil && (pid == "" || t.meta.Project == pid) {
			t.meta.SkillSync.Pending = true
			t.saveMeta()
		}
		t.mu.Unlock()
	}
	go s.syncPendingSkills()
}

// skillSyncLoop syncs pending guests once their thread is between turns.
func (s *server) skillSyncLoop() {
	for range time.Tick(10 * time.Second) {
		s.syncPendingSkills()
	}
}

var skillSyncAll sync.Mutex // one pass at a time

func (s *server) syncPendingSkills() {
	if !skillSyncAll.TryLock() {
		return
	}
	defer skillSyncAll.Unlock()
	for _, t := range s.threadList() {
		t.mu.Lock()
		ready := t.meta.SkillSync != nil && t.meta.SkillSync.Pending && t.meta.Status == "idle" && t.meta.Connected &&
			len(t.outbox) == 0 && t.meta.Guest != "" && !t.meta.SharedGuest
		t.mu.Unlock()
		if ready {
			s.syncThreadSkills(t, false)
		}
	}
}

// rixApply runs rix apply; a variable for tests.
var rixApply = func(roxBin string, args ...string) ([]byte, error) {
	bin, err := rixBin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append([]string{"apply"}, args...)...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "ROX_BIN="+roxBin)
	cmd.Stdin = nil
	return cmd.CombinedOutput()
}

// syncThreadSkills brings a guest's skills up to date with its project's policy. It runs only
// between turns: the thread must be idle (or, with waking, have its guest just started and no
// runner yet), and its next message is held until the sync is done.
func (s *server) syncThreadSkills(t *thread, waking bool) {
	t.mu.Lock()
	m := t.meta
	if m.SkillSync == nil || !m.SkillSync.Pending || t.skillSyncing || (!waking && (m.Status != "idle" || len(t.outbox) > 0)) {
		t.mu.Unlock()
		return
	}
	t.skillSyncing = true // flush holds the outbox from here
	t.mu.Unlock()
	if !waking {
		// A message the runner had queued starts the next turn right after a result: let it.
		time.Sleep(skillSyncSettle)
		t.mu.Lock()
		busy := t.meta.Status != "idle"
		if busy {
			t.skillSyncing = false
			t.kickLocked()
		}
		t.mu.Unlock()
		if busy {
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	repo, _ := s.repoSkills(ctx, project{Repo: m.Repo, Branch: m.Branch, Dir: m.LocalDir})
	names, from, err := s.skillsFor(ctx, &m, repo)
	cancel()
	if err == nil {
		args := []string{m.Guest, "--setup-only", "--quiet", "--skills=" + cmpOr(strings.Join(names, ","), "none")}
		if from != "" {
			args = append(args, "--skills-from="+from)
		}
		var out []byte
		if out, err = rixApply(s.roxBin, args...); err != nil {
			err = errors.New(outputLine(string(out), err))
		}
	}
	t.mu.Lock()
	t.skillSyncing = false
	t.kickLocked()
	if t.meta.SkillSync != nil {
		was := t.meta.SkillSync.Skills
		t.meta.SkillSync.Pending = false
		if err != nil {
			t.meta.SkillSync.Error = err.Error()
		} else {
			t.meta.SkillSync.Skills, t.meta.SkillSync.From, t.meta.SkillSync.At, t.meta.SkillSync.Error = names, from, time.Now(), ""
			if !slices.Equal(was, names) {
				t.appendLocked("rux", 0, ruxEv("rux_setup", "text", "skills synced between turns: "+cmpOr(strings.Join(names, ", "), "none")))
			}
		}
		t.saveMeta()
	}
	t.mu.Unlock()
}

// skillSyncSettle is how long a sync waits after a turn ends, for the runner's next message.
var skillSyncSettle = 2 * time.Second
