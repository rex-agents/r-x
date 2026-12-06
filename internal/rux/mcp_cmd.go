package rux

// rux mcp: tokens for remote MCP clients (remote_mcp.go) and the skill that teaches agents to use
// them (skills/rux-mcp).

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func runMCPCmd(args []string) {
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, "rux:", err)
		os.Exit(1)
	}
	if len(args) == 0 {
		args = []string{"token", "ls"}
	}
	switch args[0] {
	case "token", "tokens":
		rest := args[1:]
		if len(rest) == 0 {
			rest = []string{"ls"}
		}
		switch rest[0] {
		case "create", "new", "add":
			if err := mcpTokenCreate(rest[1:]); err != nil {
				fail(err)
			}
		case "ls", "list":
			if err := mcpTokenList(len(rest) > 1 && rest[1] == "--json"); err != nil {
				fail(err)
			}
		case "revoke", "rm", "delete":
			if len(rest) != 2 {
				fail(errors.New("usage: rux mcp token revoke NAME"))
			}
			if err := callAuthority("DELETE", "/api/mcp/tokens/"+rest[1], nil, nil); err != nil {
				fail(err)
			}
			fmt.Printf("Revoked %s: clients using it are refused from now on.\n", rest[1])
		default:
			fail(fmt.Errorf("unknown: rux mcp token %s (create, ls, revoke)", rest[0]))
		}
	case "skill":
		if err := mcpSkill(args[1:]); err != nil {
			fail(err)
		}
	default:
		fail(fmt.Errorf("unknown: rux mcp %s (token, skill)", args[0]))
	}
}

func mcpTokenCreate(args []string) error {
	fs := flag.NewFlagSet("rux mcp token create", flag.ContinueOnError)
	project := fs.String("project", "", "scope it to this project's manager (its id or name); default: the lead, every project")
	ttl := fs.String("ttl", "", "how long it lasts: 30d (default), 7d, 12h; at most 90d")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	var name string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	if name == "" {
		return errors.New("usage: rux mcp token create NAME [--project P] [--ttl 30d]")
	}
	var out mcpMinted
	if err := callAuthority("POST", "/api/mcp/tokens", map[string]any{"name": name, "project": *project, "ttl": *ttl}, &out); err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	scope := "the lead (every project)"
	if out.Scope == "project" {
		scope = "the manager of " + cmpOr(out.ProjectName, out.Project)
	}
	fmt.Printf("Token %s: %s, until %s. It's shown only now.\n\n", out.Name, scope, out.Expires.Local().Format("2006-01-02 15:04"))
	fmt.Printf("  token       %s\n", out.Token)
	if out.URL != "" {
		fmt.Printf("  URL         %s   (send Authorization: Bearer <token>)\n", out.URL)
		fmt.Printf("  secret URL  %s   (for claude.ai connectors; the URL is the credential)\n\n", out.SecretURL)
		fmt.Printf("Claude Code:  claude mcp add --transport http rux %s --header \"Authorization: Bearer %s\"\n", out.URL, out.Token)
		fmt.Printf("Codex:        [mcp_servers.rux] url = %q, bearer_token_env_var = \"RUX_MCP_TOKEN\" in ~/.codex/config.toml\n", out.URL)
		fmt.Println("claude.ai:    Settings → Connectors → Add custom connector → the secret URL")
	} else {
		fmt.Printf("\n  Not on the internet yet: %s\n", cmpOr(out.FunnelErr, "Tailscale Funnel isn't serving it"))
		fmt.Println("  The token works once Funnel does (the tailnet policy must allow funnel for this machine); rux mcp token ls shows the URL then.")
	}
	fmt.Println("\nTeach your agent to use it: rux mcp skill --install (Claude Code and Codex), or give it rux mcp skill's output.")
	return nil
}

func mcpTokenList(asJSON bool) error {
	var out struct {
		Tokens      []mcpTokenView `json:"tokens"`
		URL         string         `json:"url"`
		FunnelError string         `json:"funnel_error"`
	}
	if err := callAuthority("GET", "/api/mcp/tokens", nil, &out); err != nil {
		return err
	}
	if asJSON {
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	switch {
	case out.URL != "":
		fmt.Println("Remote MCP: " + out.URL)
	case out.FunnelError != "":
		fmt.Println("Remote MCP isn't on the internet: " + out.FunnelError)
	default:
		fmt.Println("Remote MCP goes on the internet with the first token: rux mcp token create NAME")
	}
	if len(out.Tokens) == 0 {
		fmt.Println("No tokens.")
		return nil
	}
	fmt.Println()
	for _, t := range out.Tokens {
		scope := "lead"
		if t.Scope == "project" {
			scope = "project " + cmpOr(t.ProjectName, t.Project)
		}
		state := "until " + t.Expires.Local().Format("2006-01-02")
		if t.Expired {
			state = "EXPIRED " + t.Expires.Local().Format("2006-01-02")
		}
		used := "never used"
		if !t.LastUsed.IsZero() {
			used = fmt.Sprintf("used %s ago from %s, %d tool calls", time.Since(t.LastUsed).Round(time.Minute), t.LastFrom, t.Calls)
		}
		fmt.Printf("  %-20s %-22s %-18s %s\n", t.Name, scope, state, used)
	}
	return nil
}

// mcpSkill prints the rux-mcp skill, or installs it where Claude Code and Codex look for skills.
func mcpSkill(args []string) error {
	b, err := skillFS.ReadFile("skills/rux-mcp/SKILL.md")
	if err != nil {
		return err
	}
	install := false
	var only []string
	for _, a := range args {
		switch a {
		case "--install":
			install = true
		case "--claude", "--codex":
			install, only = true, append(only, strings.TrimPrefix(a, "--"))
		default:
			return fmt.Errorf("unknown flag %s (rux mcp skill [--install | --claude | --codex])", a)
		}
	}
	if !install {
		os.Stdout.Write(b)
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dirs := map[string]string{"claude": filepath.Join(home, ".claude", "skills", "rux-mcp"), "codex": filepath.Join(home, ".codex", "skills", "rux-mcp")}
	if len(only) == 0 {
		only = []string{"claude", "codex"}
	}
	for _, k := range only {
		if err := os.MkdirAll(dirs[k], 0o755); err != nil {
			return err
		}
		p := filepath.Join(dirs[k], "SKILL.md")
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
		fmt.Println("Installed " + p)
	}
	return nil
}
