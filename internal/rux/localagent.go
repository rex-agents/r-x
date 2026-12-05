package rux

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/rex-agents/r-x/internal/termtext"
)

// rux claude and rux codex run Claude Code or Codex in this terminal, on this machine, as the
// authority's lead or, inside a project's checkout, as that project's manager: a local session
// with the same name, instructions and rux MCP tools as the lead or manager thread in the app
// (see localsession.go for how it gets them). rux statusline is Claude Code's status line for it.

// localOpts are rux claude's and rux codex's arguments.
type localOpts struct {
	prompt, model, project string
	lead                   bool
}

func parseLocalOpts(cmd string, args []string) localOpts {
	fs := flag.NewFlagSet("rux "+cmd, flag.ExitOnError)
	var o localOpts
	fs.StringVar(&o.model, "model", "", "the model")
	fs.StringVar(&o.project, "project", "", "be this project's manager (id or name; default: this directory's project, if any)")
	fs.BoolVar(&o.lead, "lead", false, "be the lead, even in a project's checkout")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: rux %s [PROMPT] [--model M] [--project ID | --lead]\n\n"+
			"Runs %s here as your authority's lead, or as the manager of the project this directory\n"+
			"belongs to, with the authority's rux tools for running threads.\n\n", cmd, localAgentName(cmd))
		fs.PrintDefaults()
	}
	fs.Parse(interleave(args))
	o.prompt = strings.TrimSpace(strings.Join(fs.Args(), " "))
	if o.lead && o.project != "" {
		fail("rux %s: give --project or --lead, not both", cmd)
	}
	return o
}

// interleave moves flags ahead of the prompt's words, so rux claude fix the build --model opus works.
func interleave(args []string) []string {
	var flags, words []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			words = append(words, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(a, "-") && a != "-":
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if (name == "model" || name == "project") && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
		default:
			words = append(words, a)
		}
	}
	return append(append(flags, "--"), words...)
}

func localAgentName(cmd string) string {
	if cmd == "codex" {
		return "Codex"
	}
	return "Claude Code"
}

// runLocalAgent is rux claude (cmd "claude") and rux codex (cmd "codex").
func runLocalAgent(cmd string, args []string) {
	o := parseLocalOpts(cmd, args)
	bin, err := exec.LookPath(cmd)
	if err != nil {
		hint := "https://code.claude.com/docs/en/setup"
		if cmd == "codex" {
			hint = "npm install -g @openai/codex, or brew install --cask codex"
		}
		fail("rux %s runs %s, which isn't installed. Install it: %s", cmd, localAgentName(cmd), hint)
	}
	base, err := ensureAuthority()
	if err != nil {
		fail("rux %s: starting the authority: %v", cmd, err)
	}
	cwd, _ := os.Getwd()
	origin, _ := gitOut(cwd, "remote", "get-url", "origin")
	var sess localSessionView
	req := localSessionReq{Project: o.project, Lead: o.lead, Dir: cwd, Repo: origin, Client: "rux " + cmd}
	if err := localCall(base, "POST", "/api/local/sessions", "", req, &sess); err != nil {
		fail("rux %s: %v", cmd, err)
	}
	end := func() { localCall(base, "DELETE", "/api/local/sessions", sess.Token, nil, nil) }
	tmp, err := os.MkdirTemp("", "rux-"+cmd+"-")
	if err != nil {
		end()
		fail("rux %s: %v", cmd, err)
	}
	var argv, env []string
	if cmd == "codex" {
		argv = codexArgv(sess, base, o)
		env = append(os.Environ(), "RUX_MCP_TOKEN="+sess.Token)
	} else {
		// The token goes in a file only the user can read, not on the command line.
		cfg := filepath.Join(tmp, "mcp.json")
		if err := os.WriteFile(cfg, claudeMCPConfig(sess, base), 0o600); err != nil {
			end()
			fail("rux claude: %v", err)
		}
		argv = claudeArgv(sess, cfg, shQuote(selfExe()), o)
		env = os.Environ()
	}
	fmt.Fprintf(os.Stderr, "rux: %s as %s\n", localAgentName(cmd), sessionLabel(sess))
	code := runForeground(bin, argv, env)
	os.RemoveAll(tmp)
	end()
	os.Exit(code)
}

// localCall makes a request of the local authority: over its socket when it's this machine's,
// else to base. token, when set, is the session's bearer token.
func localCall(base, method, path, token string, in, out any) error {
	c := &http.Client{Timeout: 30 * time.Second}
	target := strings.TrimRight(base, "/") + path
	if os.Getenv("RUX_AUTHORITY_URL") == "" {
		if sock := authorityPath(authorityHome(), "sock"); fileExists(sock) {
			c = socketClient(sock)
			c.Timeout = 30 * time.Second
			target = "http://authority" + path
		}
	}
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	data = termtext.CleanJSON(data) // no terminal control sequences in what gets printed
	if resp.StatusCode/100 != 2 {
		var e struct{ Error string }
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		if resp.StatusCode == 404 && method == "POST" {
			return fmt.Errorf("the running authority is older than this rux; restart it (rux authority stop)")
		}
		return fmt.Errorf("%s", termtext.Clean(resp.Status+": "+strings.TrimSpace(string(data))))
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// sessionLabel is who a session is: "jarvis, the lead" or "jarvis, manager of app".
func sessionLabel(s localSessionView) string {
	who := cmpOr(s.Name, "rux")
	if s.Kind == "manager" {
		return who + ", manager of " + cmpOr(s.ProjectName, s.Project)
	}
	return who + ", the lead"
}

// mcpToolNames are a session's tools as an agent CLI names them: prefix + tool.
func mcpToolNames(s localSessionView, prefix string) []string {
	out := make([]string, len(s.Tools))
	for i, t := range s.Tools {
		out[i] = prefix + t
	}
	return out
}

func claudeMCPConfig(s localSessionView, base string) []byte {
	b, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"rux": map[string]any{
		"type": "http", "url": strings.TrimRight(base, "/") + s.MCPPath, "headers": map[string]string{"Authorization": "Bearer " + s.Token}}}})
	return b
}

// statusArgs are rux statusline's arguments for a session's scope.
func statusArgs(s localSessionView) []string {
	if s.Kind == "manager" {
		return []string{"--project", s.Project, "--label", cmpOr(s.ProjectName, s.Project)}
	}
	return []string{"--lead"}
}

// claudeArgv is the Claude Code command line for a session: mcpFile holds its MCP config, and
// self is this rux, shell-quoted, for the status line.
func claudeArgv(s localSessionView, mcpFile, self string, o localOpts) []string {
	status := self + " statusline"
	for _, a := range statusArgs(s) {
		status += " " + shQuote(a)
	}
	settings, _ := json.Marshal(map[string]any{
		"statusLine": map[string]any{"type": "command", "command": status, "padding": 0},
	})
	name := cmpOr(s.Name, "rux")
	if s.Kind == "manager" {
		name += " · " + cmpOr(s.ProjectName, s.Project)
	}
	argv := []string{"claude"}
	if o.prompt != "" {
		argv = append(argv, o.prompt)
	}
	argv = append(argv, "-n", name, "--append-system-prompt", s.SystemPrompt,
		"--mcp-config", mcpFile, "--allowedTools", strings.Join(mcpToolNames(s, "mcp__rux__"), ","),
		"--settings", string(settings))
	if o.model != "" {
		argv = append(argv, "--model", o.model)
	}
	return argv
}

// tomlValue renders v for codex -c KEY=VALUE, which parses VALUE as TOML; JSON strings and
// arrays of strings are valid TOML.
func tomlValue(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return strings.TrimSpace(b.String())
}

// codexArgv is the Codex command line for a session. The bearer token comes from the
// environment (RUX_MCP_TOKEN), and the instructions go in as developer instructions, on top of
// Codex's own. The rux tools are approved, as claudeArgv allows them: otherwise Codex asks
// before every call, and in a sandbox that never asks (approval_policy="never") the call fails.
func codexArgv(s localSessionView, base string, o localOpts) []string {
	argv := []string{"codex",
		"-c", "mcp_servers.rux.url=" + tomlValue(strings.TrimRight(base, "/")+s.MCPPath),
		"-c", "mcp_servers.rux.bearer_token_env_var=" + tomlValue("RUX_MCP_TOKEN"),
		"-c", "mcp_servers.rux.enabled_tools=" + tomlValue(s.Tools),
		"-c", "mcp_servers.rux.default_tools_approval_mode=" + tomlValue("approve"),
		"-c", "developer_instructions=" + tomlValue(s.SystemPrompt),
	}
	if o.model != "" {
		argv = append(argv, "--model", o.model)
	}
	if o.prompt != "" {
		argv = append(argv, o.prompt)
	}
	return argv
}

// runForeground runs the agent CLI in this terminal and returns its exit code. rux stays
// behind it to end the session afterwards: ctrl+c is the agent's, so rux only waits.
func runForeground(bin string, argv, env []string) int {
	cmd := exec.Command(bin, argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Env = os.Stdin, os.Stdout, os.Stderr, env
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "rux: starting %s: %v\n", argv[0], err)
		return 1
	}
	go func() {
		for s := range sig {
			if s == syscall.SIGTERM || s == syscall.SIGHUP {
				cmd.Process.Signal(s) // the terminal's ctrl+c and ctrl+\ already reach it
			}
		}
	}()
	err := cmd.Wait()
	if ee, ok := err.(*exec.ExitError); ok {
		return max(ee.ExitCode(), 1)
	}
	if err != nil {
		return 1
	}
	return 0
}

// runLeadAlias is the deprecated rux lead.
// ---- the status line ----

// runStatusLine is rux statusline [--lead | --project ID --label NAME]: Claude Code's status
// line for rux claude. It reads (and ignores) Claude Code's JSON on stdin and asks the
// authority, briefly, how the session's threads are doing.
func runStatusLine(args []string) {
	fs := flag.NewFlagSet("rux statusline", flag.ExitOnError)
	project := fs.String("project", "", "the project whose threads to count (default: the lead's, every thread)")
	label := fs.String("label", "", "the project's name, to show")
	fs.Bool("lead", false, "the lead's scope: every thread")
	fs.Parse(args)
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		_, _ = io.Copy(io.Discard, io.LimitReader(os.Stdin, 1<<20))
	}
	base := strings.TrimSpace(os.Getenv("RUX_AUTHORITY_URL"))
	if base == "" {
		base = authorityURL(authorityHome())
	}
	name := hostName() // the authority on this machine is named after it
	fmt.Println(statusLine(&http.Client{Timeout: 800 * time.Millisecond}, base, name, *project, *label))
}

// scopeCounts are a scope's threads by state, for the status line.
type scopeCounts struct{ total, working, waiting, starting, done, failed int }

// countScope counts the threads a lead (project "") or a project's manager has in scope, as its
// MCP tools see them: the lead every thread but leads, a manager its project's workers.
func countScope(ts []threadView, project string) scopeCounts {
	var c scopeCounts
	for _, t := range ts {
		if t.Archived || t.Status == "destroyed" || t.Status == "destroying" || t.Kind == "lead" {
			continue
		}
		if project != "" && (t.Project != project || t.Kind != "") {
			continue
		}
		c.total++
		switch t.Status {
		case "running":
			c.working++
		case "idle":
			c.waiting++ // its turn is done: it waits for a reply
		case "provisioning", "starting", "waking":
			c.starting++
		case "asleep", "sleeping":
			c.done++
		case "failed", "lost":
			c.failed++
		}
	}
	return c
}

// statusLine renders the line: the authority's name, the scope, and its threads' states, or a dim
// "authority offline" when base doesn't answer in time.
func statusLine(c *http.Client, base, name, project, label string) string {
	const (
		purple = "\x1b[38;5;141m"
		green  = "\x1b[38;5;78m"
		yellow = "\x1b[38;5;221m"
		red    = "\x1b[38;5;203m"
		dim    = "\x1b[2m"
		reset  = "\x1b[0m"
	)
	scope := "lead"
	if project != "" {
		scope = cmpOr(label, project)
	}
	line := purple + "◆ " + cmpOr(name, "rux") + reset + dim + " · " + reset + scope
	var ts []threadView
	err := errors.New("no authority")
	if base != "" {
		var resp *http.Response
		if resp, err = c.Get(strings.TrimRight(base, "/") + "/api/threads"); err == nil {
			if resp.StatusCode != 200 {
				err = errors.New(resp.Status)
			} else {
				err = json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&ts)
			}
			resp.Body.Close()
		}
	}
	if err != nil {
		return line + "  " + dim + "authority offline" + reset
	}
	n := countScope(ts, project)
	if n.total == 0 {
		return line + "  " + dim + "no threads yet" + reset
	}
	parts := []string{fmt.Sprintf("%d thread%s", n.total, plural(n.total))}
	add := func(k int, color, text string) {
		if k > 0 {
			parts = append(parts, color+fmt.Sprintf("%d %s", k, text)+reset)
		}
	}
	add(n.working, green, "working")
	add(n.waiting, yellow, "waiting for you")
	add(n.starting, dim, "starting")
	add(n.done, green, "done")
	add(n.failed, red, "failed")
	return line + "  " + strings.Join(parts, dim+" · "+reset)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
