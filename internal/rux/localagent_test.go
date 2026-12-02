package rux

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	leadSess = localSessionView{Token: "s3cr3t", Kind: "lead", Name: "jarvis", MCPPath: "/api/local/mcp", SystemPrompt: "be the lead",
		Tools: []string{"list_threads", "start_thread"}}
	mgrSess = localSessionView{Token: "s3cr3t", Kind: "manager", Project: "acme-app", ProjectName: "app", Name: "jarvis",
		MCPPath: "/api/local/mcp", SystemPrompt: "manage app", Tools: []string{"list_threads", "update_notes"}}
)

// flagValue is the argument after flag in argv.
func flagValue(t *testing.T, argv []string, flag string) string {
	t.Helper()
	i := slices.Index(argv, flag)
	if i < 0 || i+1 >= len(argv) {
		t.Fatalf("no %s in %q", flag, argv)
	}
	return argv[i+1]
}

func TestClaudeArgv(t *testing.T) {
	lead := claudeArgv(leadSess, "/tmp/x/mcp.json", "'/bin/rux'", localOpts{prompt: "hi there", model: "opus"})
	if lead[0] != "claude" || lead[1] != "hi there" {
		t.Errorf("argv starts %q", lead[:2])
	}
	if v := flagValue(t, lead, "-n"); v != "jarvis" {
		t.Errorf("name %q", v)
	}
	if v := flagValue(t, lead, "--append-system-prompt"); v != "be the lead" {
		t.Errorf("prompt %q", v)
	}
	if v := flagValue(t, lead, "--mcp-config"); v != "/tmp/x/mcp.json" {
		t.Errorf("mcp config %q", v)
	}
	if v := flagValue(t, lead, "--allowedTools"); v != "mcp__rux__list_threads,mcp__rux__start_thread" {
		t.Errorf("allowed tools %q", v)
	}
	if v := flagValue(t, lead, "--model"); v != "opus" {
		t.Errorf("model %q", v)
	}
	var settings struct{ StatusLine struct{ Command string } }
	json.Unmarshal([]byte(flagValue(t, lead, "--settings")), &settings)
	if settings.StatusLine.Command != "'/bin/rux' statusline '--lead'" {
		t.Errorf("lead status line %q", settings.StatusLine.Command)
	}
	if strings.Contains(strings.Join(lead, " "), "s3cr3t") {
		t.Error("the token is on the command line")
	}

	mgr := claudeArgv(mgrSess, "/f", "rux", localOpts{})
	if mgr[1] != "-n" || slices.Contains(mgr, "--model") {
		t.Errorf("no prompt or model: %q", mgr)
	}
	if v := flagValue(t, mgr, "-n"); v != "jarvis · app" {
		t.Errorf("manager name %q", v)
	}
	json.Unmarshal([]byte(flagValue(t, mgr, "--settings")), &settings)
	if settings.StatusLine.Command != "rux statusline '--project' 'acme-app' '--label' 'app'" {
		t.Errorf("manager status line %q", settings.StatusLine.Command)
	}
	var cfg struct {
		McpServers map[string]struct {
			Type, URL string
			Headers   map[string]string
		}
	}
	json.Unmarshal(claudeMCPConfig(mgrSess, "http://127.0.0.1:7700/"), &cfg)
	if r := cfg.McpServers["rux"]; r.Type != "http" || r.URL != "http://127.0.0.1:7700/api/local/mcp" || r.Headers["Authorization"] != "Bearer s3cr3t" {
		t.Errorf("mcp config %+v", cfg)
	}
}

func TestCodexArgv(t *testing.T) {
	argv := codexArgv(mgrSess, "http://127.0.0.1:7700", localOpts{prompt: "status?", model: "gpt-5"})
	joined := strings.Join(argv, "\n")
	for _, want := range []string{
		`mcp_servers.rux.url="http://127.0.0.1:7700/api/local/mcp"`,
		`mcp_servers.rux.bearer_token_env_var="RUX_MCP_TOKEN"`,
		`mcp_servers.rux.enabled_tools=["list_threads","update_notes"]`,
		`mcp_servers.rux.default_tools_approval_mode="approve"`,
		`developer_instructions="manage app"`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("codex argv lacks %s:\n%s", want, joined)
		}
	}
	if argv[0] != "codex" || argv[len(argv)-1] != "status?" || flagValue(t, argv, "--model") != "gpt-5" || strings.Contains(joined, "s3cr3t") {
		t.Errorf("codex argv %q", argv)
	}
	// Quotes and newlines in the prompt stay one TOML string.
	if v := tomlValue("say \"hi\"\nthen <go>"); v != `"say \"hi\"\nthen <go>"` {
		t.Errorf("toml %s", v)
	}
}

func TestParseLocalOpts(t *testing.T) {
	o := parseLocalOpts("claude", []string{"fix", "the", "build", "--model", "opus", "--project", "app"})
	if o.prompt != "fix the build" || o.model != "opus" || o.project != "app" || o.lead {
		t.Errorf("%+v", o)
	}
	if o := parseLocalOpts("codex", []string{"--lead", "--", "--not-a-flag"}); !o.lead || o.prompt != "--not-a-flag" {
		t.Errorf("%+v", o)
	}
}

var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestStatusLine(t *testing.T) {
	ts := []threadView{
		{threadMeta: threadMeta{ID: "l", Kind: "lead", Status: "running"}},
		{threadMeta: threadMeta{ID: "m", Kind: "manager", Project: "app", Status: "idle"}},
		{threadMeta: threadMeta{ID: "a1", Project: "app", Status: "running"}},
		{threadMeta: threadMeta{ID: "a2", Project: "app", Status: "idle"}},
		{threadMeta: threadMeta{ID: "a3", Project: "app", Status: "provisioning"}},
		{threadMeta: threadMeta{ID: "a4", Project: "app", Status: "failed"}},
		{threadMeta: threadMeta{ID: "a5", Project: "app", Status: "asleep"}},
		{threadMeta: threadMeta{ID: "a6", Project: "app", Status: "running", Archived: true}},
		{threadMeta: threadMeta{ID: "a7", Project: "app", Status: "destroyed"}},
		{threadMeta: threadMeta{ID: "w1", Project: "web", Status: "running"}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/threads" {
			http.NotFound(w, r)
			return
		}
		writeJSONResp(w, 200, ts)
	}))
	defer srv.Close()
	c := &http.Client{Timeout: time.Second}

	got := sgr.ReplaceAllString(statusLine(c, srv.URL, "jarvis", "app", "app"), "")
	if want := "◆ jarvis · app  5 threads · 1 working · 1 waiting for you · 1 starting · 1 done · 1 failed"; got != want {
		t.Errorf("manager:\n got %q\nwant %q", got, want)
	}
	got = sgr.ReplaceAllString(statusLine(c, srv.URL, "jarvis", "", ""), "")
	if want := "◆ jarvis · lead  7 threads · 2 working · 2 waiting for you · 1 starting · 1 done · 1 failed"; got != want {
		t.Errorf("lead:\n got %q\nwant %q", got, want)
	}
	if got := sgr.ReplaceAllString(statusLine(c, srv.URL, "", "none", "none"), ""); got != "◆ rux · none  no threads yet" {
		t.Errorf("empty: %q", got)
	}

	// An authority that doesn't answer in time, or at all, is offline; the line doesn't wait.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(2 * time.Second) }))
	defer slow.Close()
	start := time.Now()
	got = sgr.ReplaceAllString(statusLine(&http.Client{Timeout: 200 * time.Millisecond}, slow.URL, "jarvis", "", ""), "")
	if got != "◆ jarvis · lead  authority offline" || time.Since(start) > time.Second {
		t.Errorf("slow: %q after %v", got, time.Since(start))
	}
	srv.Close()
	if got := sgr.ReplaceAllString(statusLine(c, srv.URL, "jarvis", "", ""), ""); !strings.HasSuffix(got, "authority offline") {
		t.Errorf("down: %q", got)
	}
	if got := sgr.ReplaceAllString(statusLine(c, "", "jarvis", "", ""), ""); !strings.HasSuffix(got, "authority offline") {
		t.Errorf("no URL: %q", got)
	}
}
