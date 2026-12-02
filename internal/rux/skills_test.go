package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
)

// skillHome makes a home-shaped folder with skills in it: path → contents.
func skillHome(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := dataTempDir(t)
	for p, data := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func skillMD(desc string) string { return "---\ndescription: " + desc + "\n---\n" }

func info(names ...string) []rix.SkillInfo {
	var out []rix.SkillInfo
	for _, n := range names {
		out = append(out, rix.SkillInfo{Name: n})
	}
	return out
}

func TestResolveSkills(t *testing.T) {
	host := append(info("a", "b", "go-testing"), rix.SkillInfo{Name: "huge", TooLarge: true})
	repo := info("go-testing")
	cases := []struct {
		name string
		p    skillPolicy
		want []string
	}{
		{"all: every skill but the too large and the repo's clash", skillPolicy{Mode: "all"}, []string{"a", "b"}},
		{"choose: only the enabled", skillPolicy{Mode: "choose", Enabled: []string{"b", "huge", "go-testing"}}, []string{"b"}},
		{"choose none", skillPolicy{Mode: "choose"}, []string{}},
	}
	for _, c := range cases {
		if got := resolveSkills(c.p, host, repo); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// New skills are off in choose mode, and flagged; never in all mode.
	p := skillPolicy{Mode: "choose", Enabled: []string{"a"}, Known: []string{"a", "b"}}
	if !p.isNew("c") || p.isNew("b") || p.isNew("a") || p.on("c") {
		t.Error("a skill found after saving should be new and off")
	}
	if (skillPolicy{Mode: "all"}).isNew("c") {
		t.Error("all mode has no new skills")
	}
	if _, err := (skillPolicy{Mode: "some"}).normalize(); err == nil {
		t.Error("accepted a bad mode")
	}
	if _, err := (skillPolicy{Mode: "choose", Enabled: []string{"../x"}}).normalize(); err == nil {
		t.Error("accepted a bad name")
	}
}

func TestRepoSkillsFromTree(t *testing.T) {
	tree := "100644 blob aaa     120\t.claude/skills/shop-money/SKILL.md\n" +
		"100644 blob bbb    2000\t.claude/skills/shop-money/table.md\n" +
		"100644 blob ccc      50\t.agents/skills/shop-money/SKILL.md\n" +
		"100644 blob ddd      10\t.agents/skills/no-md/README\n"
	got := repoSkillsFromTree(tree, func(p string) string { return skillMD("Money is int64 minor units.") })
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	s := got[0]
	if s.Name != "shop-money" || s.Files != 3 || s.Size != 2170 || s.Description != "Money is int64 minor units." ||
		!reflect.DeepEqual(s.Engines, []string{rix.EngineClaude, rix.EngineCodex}) {
		t.Errorf("%+v", s)
	}
}

// skillsAPI serves the routes the settings page uses.
func skillsAPI(t *testing.T, s *server) func(method, path, body string) (int, string) {
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/projects/{id}", s.handleProjectUpdate)
	mux.HandleFunc("GET /api/projects/{id}", s.handleProjectGet)
	mux.HandleFunc("GET /api/skills", s.handleSkills)
	mux.HandleFunc("POST /api/skills/rescan", s.handleSkillsRescan)
	mux.HandleFunc("PUT /api/skills/default", s.handleSkillsDefault)
	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)
	return func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, api.URL+path, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		b.ReadFrom(resp.Body)
		return resp.StatusCode, b.String()
	}
}

// dirProject adds a local-directory project whose checkout has skills of its own.
func dirProject(t *testing.T, s *server, files map[string]string) *project {
	dir := skillHome(t, files)
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &project{ID: "acme-shop", Name: "acme/shop", Dir: dir, Repo: "https://github.com/acme/shop.git", Created: time.Now(), Updated: time.Now()}
	s.projects[p.ID] = p
	return p
}

func TestSkillsSettingsAPI(t *testing.T) {
	s := dirServer(t)
	s.skillsHome = skillHome(t, map[string]string{
		".agents/skills/go-testing/SKILL.md":    skillMD("Table-driven tests."),
		".claude/skills/release-notes/SKILL.md": skillMD("Drafts release notes."),
		".codex/skills/infra-deploy/SKILL.md":   skillMD("Deploys staging."),
		".codex/skills/infra-deploy/.env":       "AWS_SECRET_ACCESS_KEY=" + strings.Repeat("Zz9+", 10),
	})
	p := dirProject(t, s, map[string]string{
		".claude/skills/shop-money/SKILL.md": skillMD("Money."),
		".agents/skills/go-testing/SKILL.md": skillMD("The repo's own."),
	})
	call := skillsAPI(t, s)
	get := func() skillsView {
		t.Helper()
		code, body := call("GET", "/api/skills?project="+p.ID, "")
		if code != 200 {
			t.Fatalf("GET: %d %s", code, body)
		}
		var v skillsView
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	row := func(v skillsView, source, name string) skillRow {
		for _, r := range v.Skills {
			if r.Source == source && r.Name == name {
				return r
			}
		}
		t.Fatalf("no %s row %s in %+v", source, name, v.Skills)
		return skillRow{}
	}

	// No setting: the authority's default, which is all (as rix always synced).
	v := get()
	if v.Following != "authority" || v.Policy.Mode != "all" || v.Total != 5 || v.On != 4 {
		t.Errorf("default view: following %s mode %s total %d on %d", v.Following, v.Policy.Mode, v.Total, v.On)
	}
	if r := row(v, "host", "go-testing"); r.On || !reflect.DeepEqual(r.Clash, []string{".agents/skills"}) {
		t.Errorf("the repo's go-testing should win: %+v", r)
	}
	if r := row(v, "repo", "go-testing"); !r.AlwaysOn || !reflect.DeepEqual(r.Clash, []string{".agents/skills"}) {
		t.Errorf("repo row %+v", r)
	}
	if r := row(v, "host", "infra-deploy"); r.Secrets != 1 || !r.On || !reflect.DeepEqual(r.Engines, []string{"codex"}) {
		t.Errorf("infra-deploy %+v", r)
	}

	// Choose for this project: only what's enabled.
	if code, body := call("PATCH", "/api/projects/"+p.ID, `{"skills":{"mode":"choose","enabled":["release-notes"]}}`); code != 200 {
		t.Fatalf("PATCH: %d %s", code, body)
	}
	v = get()
	if v.Following != "project" || !row(v, "host", "release-notes").On || row(v, "host", "infra-deploy").On || v.On != 3 {
		t.Errorf("choose view: %+v", v)
	}
	if !slices.Contains(v.Policy.Known, "infra-deploy") {
		t.Errorf("saving should record the skills there are: %v", v.Policy.Known)
	}
	// A skill found later is new, and off.
	os.MkdirAll(filepath.Join(s.skillsHome, ".claude/skills/pdf-forms"), 0o755)
	os.WriteFile(filepath.Join(s.skillsHome, ".claude/skills/pdf-forms/SKILL.md"), []byte(skillMD("PDFs.")), 0o644)
	if code, body := call("POST", "/api/skills/rescan?project="+p.ID, ""); code != 200 {
		t.Fatalf("rescan: %d %s", code, body)
	}
	if r := row(get(), "host", "pdf-forms"); r.On || !r.New {
		t.Errorf("new skill %+v", r)
	}
	for _, bad := range []string{`{"mode":"some"}`, `{"mode":"choose","enabled":["../etc"]}`, `"x"`} {
		if code, body := call("PATCH", "/api/projects/"+p.ID, `{"skills":`+bad+`}`); code != 400 {
			t.Errorf("%s: %d %s", bad, code, body)
		}
	}

	// The authority default: a project that follows it gets it.
	if code, body := call("PUT", "/api/skills/default", `{"mode":"choose","enabled":["go-testing","infra-deploy"]}`); code != 200 {
		t.Fatalf("PUT default: %d %s", code, body)
	}
	if code, body := call("PATCH", "/api/projects/"+p.ID, `{"skills":null}`); code != 200 {
		t.Fatalf("PATCH null: %d %s", code, body)
	}
	v = get()
	if v.Following != "authority" || v.Policy.Mode != "choose" || !row(v, "host", "infra-deploy").On || row(v, "host", "release-notes").On {
		t.Errorf("following the default: %+v", v)
	}
	if code, body := call("GET", "/api/skills", ""); code != 200 || !strings.Contains(body, `"following":"authority"`) {
		t.Errorf("authority view: %d %s", code, body)
	}
}

func TestThreadStartPassesSkills(t *testing.T) {
	s, log := resourceServer(t)
	t.Cleanup(func() { settle(t, s) })
	s.skillsHome = skillHome(t, map[string]string{
		".claude/skills/a/SKILL.md": "x", ".claude/skills/b/SKILL.md": "x", ".claude/skills/shop-money/SKILL.md": "x",
	})
	p := dirProject(t, s, map[string]string{".claude/skills/shop-money/SKILL.md": "x"})
	p.Skills = &skillPolicy{Mode: "choose", Enabled: []string{"b", "shop-money"}}
	th, err := s.createThread(createReq{Project: p.ID, Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rox up", func() bool { return strings.Contains(readLog(log), "up ") })
	if args := readLog(log); !strings.Contains(args, "--skills b ") || strings.Contains(args, "--skills-from") {
		t.Errorf("rox up args:\n%s", args)
	}
	settled(t, th)
	if m := th.view(); m.SkillSync == nil || !reflect.DeepEqual(m.SkillSync.Skills, []string{"b"}) {
		t.Errorf("skill sync %+v", m.SkillSync)
	}
}

// fakeRixApply records rix apply calls.
func fakeRixApply(t *testing.T) func() [][]string {
	var mu sync.Mutex
	var calls [][]string
	old := rixApply
	rixApply = func(_ string, args ...string) ([]byte, error) {
		mu.Lock()
		calls = append(calls, args)
		mu.Unlock()
		return nil, nil
	}
	oldSettle := skillSyncSettle
	skillSyncSettle = 10 * time.Millisecond
	t.Cleanup(func() { rixApply, skillSyncSettle = old, oldSettle })
	return func() [][]string {
		mu.Lock()
		defer mu.Unlock()
		return append([][]string{}, calls...)
	}
}

func TestSkillsSyncBetweenTurns(t *testing.T) {
	calls := fakeRixApply(t)
	s := dirServer(t)
	s.skillsHome = skillHome(t, map[string]string{".claude/skills/a/SKILL.md": "x", ".claude/skills/b/SKILL.md": "x"})
	p := dirProject(t, s, nil)
	mk := func(id, status string) *thread {
		th, err := openThread(filepath.Join(s.dataDir, "threads", id), &threadMeta{ID: id, Project: p.ID, Status: status, Connected: true,
			Guest: "rv-" + id + "-0123456789ab", Backend: "rox", LocalDir: p.Dir, SkillSync: &skillSync{Skills: []string{"a", "b"}, At: time.Now()}})
		if err != nil {
			t.Fatal(err)
		}
		s.threads[id] = th
		return th
	}
	idle, busy := mk("idle", "idle"), mk("busy", "running")
	p.Skills = &skillPolicy{Mode: "choose", Enabled: []string{"a"}}
	s.skillsChanged(p.ID)
	waitFor(t, "the idle guest to sync", func() bool { return len(calls()) == 1 })
	got := calls()[0]
	if want := []string{"rv-idle-0123456789ab", "--setup-only", "--quiet", "--skills=a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rix apply %v, want %v", got, want)
	}
	if m := idle.view(); m.SkillSync.Pending || !reflect.DeepEqual(m.SkillSync.Skills, []string{"a"}) {
		t.Errorf("idle %+v", m.SkillSync)
	}
	// Mid-turn: it waits, and the settings show it.
	if m := busy.view(); !m.SkillSync.Pending {
		t.Error("the busy guest should be waiting")
	}
	states := map[string]string{}
	for _, g := range s.skillGuests(p.ID) {
		states[g.Thread] = g.State
	}
	if states["busy"] != "waiting" || states["idle"] != "synced" {
		t.Errorf("guest states %v", states)
	}
	// The turn ends: the next pass takes it.
	busy.mu.Lock()
	busy.setStatusLocked("idle")
	busy.mu.Unlock()
	s.syncPendingSkills()
	if len(calls()) != 2 || calls()[1][0] != "rv-busy-0123456789ab" {
		t.Errorf("calls %v", calls())
	}
}

// While rix changes a guest's skills, the thread's next message waits; it goes once the sync
// is done.
func TestSkillSyncHoldsTheNextMessage(t *testing.T) {
	s, th, srv := testServer(t)
	_ = s
	th.mu.Lock()
	th.skillSyncing = true
	th.mu.Unlock()
	r := dialRunner(t, srv, true)
	select {
	case m := <-r.user:
		t.Fatalf("delivered %q during a skills sync", m.Text)
	case <-time.After(300 * time.Millisecond):
	}
	th.mu.Lock()
	th.skillSyncing = false
	th.kickLocked()
	th.mu.Unlock()
	select {
	case m := <-r.user:
		if m.Text != "do it" {
			t.Errorf("got %q", m.Text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the message never went after the sync")
	}
}

// In a pack, a member's guests get the vault host's skills: the list comes from there, and the
// skills chosen are fetched from there into a folder rix reads, without the secrets.
func TestSkillsComeFromTheVaultHost(t *testing.T) {
	a, b, _, _ := vaultPack(t)
	vaultHome := skillHome(t, map[string]string{
		".claude/skills/vh-only/SKILL.md":  skillMD("On the vault host."),
		".claude/skills/vh-only/.env":      "K=1",
		".claude/skills/vh-other/SKILL.md": skillMD("Not chosen."),
	})
	a.s.skillsHome = vaultHome
	a.s.node.SetSkillsHome(func() string { return vaultHome })
	b.s.skillsHome = skillHome(t, map[string]string{".claude/skills/member-only/SKILL.md": skillMD("On the member.")})

	ctx := context.Background()
	m := &threadMeta{ID: "t-pack", Vault: "leader", SkillPolicy: &skillPolicy{Mode: "choose", Enabled: []string{"vh-only", "member-only"}}}
	if v := b.s.skillVault(m); v != "leader" {
		t.Fatalf("vault %s", v)
	}
	host, where, err := b.s.hostSkills(ctx, "leader")
	if err != nil || where != "the vault host a" || len(host) != 2 || host[0].Name != "vh-only" {
		t.Fatalf("listing %v %q %+v", err, where, host)
	}
	names, from, err := b.s.skillsFor(ctx, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names, []string{"vh-only"}) || from != b.s.stagedSkillsDir("t-pack") {
		t.Errorf("names %v from %s", names, from)
	}
	staged := rix.ListSkills(from)
	if len(staged) != 1 || staged[0].Name != "vh-only" || staged[0].Description != "On the vault host." {
		t.Errorf("staged %+v", staged)
	}
	if _, err := os.Stat(filepath.Join(from, ".claude/skills/vh-only/.env")); err == nil {
		t.Error("the vault host sent a secret")
	}
	if !strings.Contains(audit(t, a), `"secret":"skills"`) {
		t.Errorf("the vault host didn't audit it: %s", audit(t, a))
	}
	// A thread on the member's own vault keeps the member's skills.
	if v := b.s.skillVault(&threadMeta{Vault: "local"}); v != "local" {
		t.Errorf("local vault: %s", v)
	}
	if _, err := b.s.node.VaultSkills(ctx); err != nil {
		t.Fatal(err)
	}
}
