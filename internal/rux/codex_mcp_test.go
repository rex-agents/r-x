package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rex-agents/r-x/internal/harness"
)

func TestCodexMCPConfig(t *testing.T) {
	if got := codexMCPConfig(" "); got != nil {
		t.Errorf("no URL: %v", got)
	}
	want := []string{
		`mcp_servers.rux.url="http://192.168.64.1:7701/mcp"`,
		`mcp_servers.rux.bearer_token_env_var="RUX_THREAD_TOKEN"`,
		`mcp_servers.rux.default_tools_approval_mode="approve"`,
	}
	if got := codexMCPConfig("http://192.168.64.1:7701/mcp"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("config\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A Codex thread is started with the authority's /mcp, and the prompt that tells it about the
// tools; the token is only in the environment, never in the arguments.
func TestRunnerCodexBridgeMCP(t *testing.T) {
	r := &runner{stateDir: "/state", httpBase: "http://192.168.64.1:7701", token: "secret-tok", role: "manager", project: "web", notes: "be brief"}
	_, args := r.codexBridge("")
	j := strings.Join(args, " ")
	for _, want := range []string{"--mcp http://192.168.64.1:7701/mcp", "start_thread", "be brief"} {
		if !strings.Contains(j, want) {
			t.Errorf("args lack %q: %v", want, args)
		}
	}
	if strings.Contains(j, "secret-tok") {
		t.Errorf("the thread token is in the arguments: %v", args)
	}
	r = &runner{stateDir: "/state", notes: "be brief"} // no authority to reach: no tools
	_, args = r.codexBridge("")
	if j := strings.Join(args, " "); strings.Contains(j, "--mcp") || strings.Contains(j, "start_thread") || !strings.Contains(j, "be brief") {
		t.Errorf("without an authority: %v", args)
	}
}

// scriptedResponses is a model provider speaking the Responses API that scripts one tool call,
// as a model would make it: it searches for the tool if Codex deferred it behind tool_search,
// calls it, and says done once it has the result.
type scriptedResponses struct {
	tool string
	mu   sync.Mutex
	reqs []map[string]any
}

func (f *scriptedResponses) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/responses") {
		http.NotFound(w, r)
		return
	}
	var req map[string]any
	json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	n := len(f.reqs)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(v map[string]any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v["type"], b)
	}
	id := fmt.Sprintf("resp_%d", n)
	send(map[string]any{"type": "response.created", "response": map[string]any{"id": id}})
	item := map[string]any{"type": "message", "id": "msg_" + id, "role": "assistant",
		"content": []any{map[string]any{"type": "output_text", "text": "done"}}}
	input, _ := req["input"].([]any)
	tools, _ := req["tools"].([]any)
	searched, called := false, false
	for _, in := range input {
		m, _ := in.(map[string]any)
		switch m["type"] {
		case "tool_search_output":
			searched = true
			more, _ := m["tools"].([]any)
			tools = append(tools, more...)
		case "function_call_output":
			called = true
		}
	}
	if name, ns := f.toolName(tools); !called && name != "" {
		item = map[string]any{"type": "function_call", "id": "fc_1", "call_id": "call_1", "name": name, "arguments": `{}`}
		if ns != "" {
			item["namespace"] = ns
		}
	} else if !called && !searched && f.offers(tools, "tool_search") {
		item = map[string]any{"type": "tool_search_call", "id": "ts_1", "call_id": "ts_1", "execution": "client",
			"status": "completed", "arguments": map[string]any{"query": strings.ReplaceAll(f.tool, "_", " ")}}
	}
	send(map[string]any{"type": "response.output_item.done", "item": item})
	send(map[string]any{"type": "response.completed", "response": map[string]any{"id": id,
		"usage": map[string]any{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}})
}

func (f *scriptedResponses) offers(tools []any, typ string) bool {
	for _, t := range tools {
		if m, _ := t.(map[string]any); m["type"] == typ {
			return true
		}
	}
	return false
}

// toolName finds the tool in tools: a function, or one in a namespace.
func (f *scriptedResponses) toolName(tools []any) (name, namespace string) {
	for _, t := range tools {
		m, _ := t.(map[string]any)
		if n, _ := m["name"].(string); strings.HasSuffix(n, f.tool) {
			return n, ""
		}
		inner, _ := m["tools"].([]any)
		for _, it := range inner {
			im, _ := it.(map[string]any)
			if n, _ := im["name"].(string); strings.HasSuffix(n, f.tool) {
				ns, _ := m["name"].(string)
				return n, ns
			}
		}
	}
	return "", ""
}

// The real Codex CLI, pointed at a model that calls list_threads: it calls the tool on the
// authority's /mcp with the token, without asking anyone. As a thread's bridge runs it (the
// guest is the sandbox), and as rux codex runs the lead (Codex's read-only sandbox, where a
// call that needed approval would fail with no one to ask). Skipped when codex isn't installed.
func TestCodexCallsRuxMCPTool(t *testing.T) {
	bin := codexBin(t)
	t.Run("thread", func(t *testing.T) {
		realCodexMCP(t, bin, true, "RUX_THREAD_TOKEN", func(url string) []string { return codexMCPConfig(url + "/mcp") })
	})
	t.Run("local lead", func(t *testing.T) {
		realCodexMCP(t, bin, false, "RUX_MCP_TOKEN", func(url string) []string {
			// rux codex's own -c flags, minus its instructions.
			argv := codexArgv(localSessionView{MCPPath: "/mcp", Tools: []string{"list_threads", "start_thread"}}, url, localOpts{})
			var cfg []string
			for i := 1; i+1 < len(argv); i += 2 {
				if argv[i] == "-c" && strings.HasPrefix(argv[i+1], "mcp_servers.") {
					cfg = append(cfg, argv[i+1])
				}
			}
			return cfg
		})
	})
}

func realCodexMCP(t *testing.T, bin string, bypass bool, tokenVar string, mcpConfig func(url string) []string) {
	s, _ := mcpServer(t)
	var mu sync.Mutex
	var calls []string // "token method tool"
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		json.Unmarshal(body, &req)
		mu.Lock()
		calls = append(calls, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")+" "+req.Method+" "+req.Params.Name)
		mu.Unlock()
		r.Body = io.NopCloser(bytes.NewReader(body))
		s.handleMCP(w, r)
	})
	model := &scriptedResponses{tool: "list_threads"}
	mux.Handle("/proxy/openai/v1/", model)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	// The environment and config a thread's runner gives the bridge, and the bridge gives Codex.
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".codex"), 0o700)
	r := &runner{token: "tok", modelProxy: srv.URL, httpBase: srv.URL}
	env := append(r.modelEnv(append(os.Environ(), "HOME="+home, "CODEX_HOME="+filepath.Join(home, ".codex"))), tokenVar+"=tok")
	cfg := mcpConfig(srv.URL)
	for _, kv := range cfg {
		if strings.Contains(kv, "=tok") || strings.Contains(kv, "\"tok\"") {
			t.Fatalf("the token is in Codex's config: %s", kv)
		}
	}
	c := &harness.Codex{Bypass: bypass, Model: "gpt-5.5",
		Config: append(codexProxyConfig(srv.URL), cfg...),
		Command: func(a []string) *exec.Cmd {
			cmd := exec.Command(bin, a...)
			cmd.Dir, cmd.Env = home, env
			return cmd
		}}
	in := strings.NewReader(`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"list the threads"}]}}` + "\n")
	var out bytes.Buffer
	if err := bridgeLoop(in, &out, c, "gpt-5.5", func(context.CancelFunc) {}, func() {}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	model.mu.Lock()
	defer model.mu.Unlock()
	dump := func() string {
		var b strings.Builder
		for i, r := range model.reqs {
			in, _ := json.Marshal(r["input"])
			fmt.Fprintf(&b, "request %d input: %.3000s\n", i+1, in)
		}
		return b.String()
	}
	called := false
	for _, c := range calls {
		if !strings.HasPrefix(c, "tok ") {
			t.Errorf("an MCP request without the token: %q", c)
		}
		called = called || c == "tok tools/call list_threads"
	}
	if !called {
		t.Fatalf("Codex didn't call list_threads on /mcp: %q\nbridge output:\n%s\n%s", calls, out.String(), dump())
	}
	got := out.String()
	for _, want := range []string{`"type":"tool_use"`, `"name":"list_threads"`, `"type":"tool_result"`, `"is_error":false`, `"text":"done"`, `"subtype":"success"`} {
		if !strings.Contains(got, want) {
			t.Errorf("bridge output lacks %s:\n%s", want, got)
		}
	}
	t.Logf("MCP requests: %q; model requests: %d", calls, len(model.reqs))
}
