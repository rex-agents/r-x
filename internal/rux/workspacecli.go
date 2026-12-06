package rux

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// rux workspace: the lead reads and changes the user's /next app workspace from its guest. The
// server keeps every version, so the user can undo whatever the lead does (next_workspace.go).

func workspaceURL(q url.Values) (string, string, error) {
	endpoint, tok, err := uiEndpoint()
	if err != nil {
		return "", "", err
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", "", err
	}
	u.Path = "/workspace"
	vals := u.Query()
	for k, v := range q {
		vals[k] = v
	}
	u.RawQuery = vals.Encode()
	return u.String(), tok, nil
}

func workspaceCall(method string, q url.Values, body any) ([]byte, int, error) {
	u, tok, err := workspaceURL(q)
	if err != nil {
		return nil, 0, err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, u, rd)
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: time.Minute}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return b, resp.StatusCode, nil
}

func workspaceDie(err any) {
	fmt.Fprintln(os.Stderr, "rux workspace:", err)
	os.Exit(1)
}

func runWorkspace(args []string) {
	usage := usageLine("workspace")
	label, dry, wsName, wait, done := "", false, "", true, false
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "-h", "--help":
			fmt.Println(usage)
			return
		case "--catalog":
			rest = append([]string{"--catalog"}, rest...)
		case "--dry-run", "-n":
			dry = true
		case "--no-wait":
			wait = false
		case "--done":
			done = true
		case "-w", "--workspace":
			i++
			if i >= len(args) {
				usageExit(usage)
			}
			wsName = args[i]
		case "-m", "--label":
			i++
			if i >= len(args) {
				usageExit(usage)
			}
			label = args[i]
		default:
			rest = append(rest, a)
		}
	}
	cmd := ""
	if len(rest) > 0 {
		cmd = rest[0]
	}
	switch cmd {
	case "", "show":
		b, code, err := workspaceCall("GET", nil, nil)
		if err != nil || code != 200 {
			workspaceDie(cmpOr(strings.TrimSpace(string(b)), fmt.Sprint(err)))
		}
		var out struct {
			Version int             `json:"version"`
			Setup   json.RawMessage `json:"setup"`
		}
		json.Unmarshal(b, &out)
		if out.Version == 0 {
			fmt.Println("The user hasn't set up the app's workspace yet. rux workspace --catalog shows how to write one; rux workspace set FILE applies it.")
			return
		}
		var pretty bytes.Buffer
		json.Indent(&pretty, out.Setup, "", "  ")
		fmt.Printf("# version %d (rux workspace set takes this shape; give only what changes)\n%s\n", out.Version, pretty.String())
	case "--catalog":
		b, code, err := workspaceCall("GET", url.Values{"catalog": {"1"}}, nil)
		if err != nil || code != 200 {
			workspaceDie(cmpOr(strings.TrimSpace(string(b)), fmt.Sprint(err)))
		}
		fmt.Println(workspaceCatalogHead + string(b))
	case "history":
		b, code, err := workspaceCall("GET", url.Values{"history": {"1"}}, nil)
		if err != nil || code != 200 {
			workspaceDie(cmpOr(strings.TrimSpace(string(b)), fmt.Sprint(err)))
		}
		var h wsHistory
		json.Unmarshal(b, &h)
		on := map[int]bool{}
		for _, v := range h.Lineage {
			on[v] = true
		}
		for _, e := range h.Entries {
			mark := "  "
			switch {
			case e.V == h.Cursor:
				mark = "▶ "
			case !on[e.V]:
				mark = "· " // on another branch (after an undo)
			}
			who := e.By
			if e.Who != "" {
				who += " (" + e.Who + ")"
			}
			fmt.Printf("%s%4d  %s  %-22s %s  [%d workspaces, %d panels, theme %s]\n", mark, e.V, e.At.Local().Format("Jan 2 15:04"), who, e.Label, e.Stats.Workspaces, e.Stats.Panels, cmpOr(e.Stats.Theme, "-"))
		}
		if len(h.Entries) == 0 {
			fmt.Println("no versions yet")
		}
	case "undo", "redo", "restore":
		v := 0
		if cmd == "restore" {
			if len(rest) < 2 {
				usageExit(usage)
			}
			var err error
			if v, err = strconv.Atoi(rest[1]); err != nil {
				usageExit(usage)
			}
		}
		b, code, err := workspaceCall("POST", nil, map[string]any{"op": cmd, "v": v})
		if err != nil || code != 200 {
			workspaceDie(cmpOr(strings.TrimSpace(string(b)), fmt.Sprint(err)))
		}
		var out struct{ Version int }
		json.Unmarshal(b, &out)
		fmt.Printf("now at version %d; the user's app shows it\n", out.Version)
	case "set":
		if len(rest) < 2 {
			usageExit(usage)
		}
		var b []byte
		var err error
		if rest[1] == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(rest[1])
		}
		if err != nil {
			workspaceDie(err)
		}
		if !json.Valid(b) {
			workspaceDie("that isn't valid JSON")
		}
		resp, code, err := workspaceCall("POST", nil, map[string]any{"setup": json.RawMessage(b), "label": label, "dryRun": dry})
		if err != nil {
			workspaceDie(err)
		}
		switch code {
		case 200:
			var out struct{ Version int }
			json.Unmarshal(resp, &out)
			if dry {
				fmt.Println("valid: rux workspace set without --dry-run applies it")
				return
			}
			fmt.Printf("applied as version %d: the user's app changes now, and they can undo it\n", out.Version)
		case 422:
			var out struct{ Problems []string }
			json.Unmarshal(resp, &out)
			fmt.Fprintln(os.Stderr, "rux workspace: not applied; fix these and run it again:")
			for _, p := range out.Problems {
				fmt.Fprintln(os.Stderr, "  -", p)
			}
			os.Exit(1)
		default:
			workspaceDie(strings.TrimSpace(string(resp)))
		}
	case "building":
		if len(rest) < 2 {
			usageExit(usage)
		}
		name := strings.Join(rest[1:], " ")
		b, code, err := workspaceCall("POST", nil, map[string]any{"building": buildingReq{Name: name, Done: done}})
		if err != nil || code != 200 {
			workspaceDie(cmpOr(strings.TrimSpace(string(b)), fmt.Sprint(err)))
		}
		if done {
			fmt.Printf("their screens stop waiting for %s\n", name)
		} else {
			fmt.Printf("their screens open %s with a loading skeleton; rux workspace set with a workspace named %q ends it (or rux workspace building %q --done)\n", name, name, name)
		}
	case "design":
		if len(rest) < 2 {
			usageExit(usage)
		}
		workspaceDesign(strings.Join(rest[1:], " "), wsName, wait)
	default:
		usageExit(usage)
	}
}

const workspaceCatalogHead = `rux workspace: the user's rux app (its /next interface) is a workspace they shape by asking.
You change it with rux workspace set FILE, a JSON object with any of "theme", "workspaces" and
"summary": what you leave out stays as it is. Read the current one first (rux workspace), change
only what they asked for, keep their own customizations, and say what you changed with -m. Every
change is a version they can undo (rux workspace history, undo, redo, restore N).

The reference below is the app composer's own brief: the same format, blocks and rules.
----------------------------------------------------------------------------------------------
`

// workspaceDesign asks the app's composer for a change (next_design.go) and, with wait, prints
// its answer when it's done.
func workspaceDesign(prompt, ws string, wait bool) {
	b, code, err := workspaceCall("POST", nil, map[string]any{"design": map[string]any{"prompt": prompt, "workspace": ws}})
	if err != nil || code != 202 {
		workspaceDie(cmpOr(strings.TrimSpace(string(b)), fmt.Sprint(err)))
	}
	var start struct{ Conversation string }
	json.Unmarshal(b, &start)
	if !wait {
		fmt.Printf("the composer is working on it (conversation %s); rux workspace history shows the result\n", start.Conversation)
		return
	}
	deadline := time.Now().Add(composeTimeout + 30*time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		b, code, err := workspaceCall("GET", url.Values{"design": {start.Conversation}}, nil)
		if err != nil || code != 200 {
			continue
		}
		var c designConv
		json.Unmarshal(b, &c)
		if c.Status == "composing" || len(c.Turns) == 0 {
			continue
		}
		t := c.Turns[len(c.Turns)-1]
		if t.Error != "" {
			workspaceDie("the composer failed: " + t.Error)
		}
		fmt.Println(t.Text)
		for _, p := range t.Problems {
			fmt.Println("  repaired:", p)
		}
		if t.Version > 0 {
			fmt.Printf("applied as version %d (scope %s); the user can undo it\n", t.Version, t.Scope)
		}
		return
	}
	workspaceDie("the composer took too long")
}
