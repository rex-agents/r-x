package rux

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestAccountsDemoServe serves the web app with named accounts on RUX_ACCOUNTS_DEMO (an
// address such as 127.0.0.1:7799) until killed, for screenshots of the account pickers, a
// thread header and the monitor's spend by account. Skipped unless the variable is set.
func TestAccountsDemoServe(t *testing.T) {
	addr := os.Getenv("RUX_ACCOUNTS_DEMO")
	if addr == "" {
		t.Skip("set RUX_ACCOUNTS_DEMO=127.0.0.1:PORT to serve the demo")
	}
	withAccounts(t, []rixAccount{
		{Provider: "anthropic", Name: "work", Kind: "oauth", Agent: "claude"},
		{Provider: "anthropic", Name: "client-x", Kind: "api_key", Secret: "ANTHROPIC_API_KEY"},
		{Provider: "openai", Name: "client-x", Kind: "api_key", Agent: "codex"},
		{Provider: "GEMINI_API_KEY", Name: "research", Kind: "secret", Secret: "GEMINI_API_KEY"},
	})
	s, th, _ := testServer(t)
	s.name = "friday"
	s.projects = map[string]*project{}
	s.mu.Lock()
	p := s.ensureProjectLocked("https://github.com/acme/web.git")
	p.Accounts = map[string]string{"anthropic": "work", "openai": "client-x"}
	p.Notes = "Run make test before pushing."
	s.ensureProjectLocked("")
	s.mu.Unlock()
	now := time.Now()
	th.meta.Title, th.meta.Project, th.meta.Repo, th.meta.Branch = "Fix the login redirect loop", p.ID, p.Repo, "fix/login"
	th.meta.Accounts, th.meta.Status, th.meta.Connected, th.meta.Guest = map[string]string{"anthropic": "work"}, "idle", true, "rv-web-1a2b3c4d5e6f"
	th.meta.Created, th.meta.Updated = now.Add(-3*time.Hour), now.Add(-5*time.Minute)
	th.saveMeta()
	add := func(id, title string, meta threadMeta, costs ...float64) {
		meta.ID, meta.Title, meta.Project, meta.Status, meta.Token, meta.Backend = id, title, p.ID, "idle", "tok-"+id, "rox"
		meta.Created, meta.Updated = now.Add(-2*time.Hour), now.Add(-20*time.Minute)
		x, err := openThread(filepath.Join(s.dataDir, "threads", id), &meta)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range costs {
			line, _ := json.Marshal(storedEvent{TS: now.AddDate(0, 0, -i).UnixMilli(), Ev: json.RawMessage(fmt.Sprintf(`{"type":"result","total_cost_usd":%g}`, c))})
			x.addCost(line)
		}
		s.threads[id] = x
	}
	for i, c := range []float64{2.10, 3.40, 4.05, 1.25} {
		line, _ := json.Marshal(storedEvent{TS: now.AddDate(0, 0, -i).UnixMilli(), Ev: json.RawMessage(fmt.Sprintf(`{"type":"result","total_cost_usd":%g}`, c))})
		th.addCost(line)
	}
	add("t2", "Upgrade the payments SDK", threadMeta{Accounts: map[string]string{"anthropic": "client-x"}}, 0.85, 4.2)
	add("t3", "Draft the release notes", threadMeta{}, 1.6, 1.5)
	add("t4", "Port the CLI tests", threadMeta{Model: "codex/gpt-5.5", Accounts: map[string]string{"openai": "client-x"}})
	add("t5", "Summarise the research papers", threadMeta{Engine: "harness", Model: "gemini/gemini-3-pro", Accounts: map[string]string{"gemini": "research"}})
	app, _ := s.routes()
	t.Logf("serving on http://%s", addr)
	if err := http.ListenAndServe(addr, app); err != nil {
		t.Fatal(err)
	}
}
