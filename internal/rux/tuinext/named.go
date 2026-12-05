package tuinext

// Named workspaces as apps of their own: rux tui-next NAME opens one workspace in isolation (no
// workspace tabs; the design chat changes only it), and rux tui-next --file PATH runs a
// workspace document from a file, reloading it when the file changes, so an agent can build a
// terminal app by writing JSON.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rux/authtui"
	"github.com/rex-agents/r-x/internal/rux/termui"
	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// LoadFile reads a workspace document from a file: a whole document ({workspaces: [...]}), one
// workspace ({name, layout, panels}), one panel ({title, spec}) or one spec ({root, elements}).
func LoadFile(path string) (wsspec.Doc, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return wsspec.Doc{}, err
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(b, &probe); err != nil {
		return wsspec.Doc{}, fmt.Errorf("%s isn't a JSON object: %v", path, err)
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	var d wsspec.Doc
	switch {
	case probe["workspaces"] != nil:
		err = json.Unmarshal(b, &d)
	case probe["layout"] != nil:
		var w wsspec.Workspace
		err = json.Unmarshal(b, &w)
		d.Workspaces = []wsspec.Workspace{w}
	case probe["spec"] != nil:
		var p wsspec.Panel
		err = json.Unmarshal(b, &p)
		d.Workspaces = []wsspec.Workspace{{Name: name, Layout: wsspec.Layout{Panel: "main"}, Panels: map[string]wsspec.Panel{"main": p}}}
	case probe["root"] != nil:
		var s wsspec.Spec
		err = json.Unmarshal(b, &s)
		d.Workspaces = []wsspec.Workspace{{Name: name, Layout: wsspec.Layout{Panel: "main"}, Panels: map[string]wsspec.Panel{"main": {Title: name, Spec: s}}}}
	default:
		return d, fmt.Errorf("%s: expected a workspace document, a workspace, a panel or a spec", path)
	}
	if err != nil {
		return d, fmt.Errorf("%s: %v", path, err)
	}
	if len(d.Workspaces) == 0 {
		return d, fmt.Errorf("%s has no workspaces", path)
	}
	for i := range d.Workspaces {
		if d.Workspaces[i].Name == "" {
			d.Workspaces[i].Name = name
		}
	}
	return d, nil
}

// List is the names of the workspaces: the file's, or the authority's (the built-in ones when
// it has none yet).
func List(url, file string) ([]string, error) {
	var d wsspec.Doc
	if file != "" {
		var err error
		if d, err = LoadFile(file); err != nil {
			return nil, err
		}
	} else {
		st, err := authtui.NewClient(url).Workspace(0)
		if err != nil {
			return nil, err
		}
		d = termui.Default()
		if st.Cursor != 0 && len(st.Doc) > 0 {
			json.Unmarshal(st.Doc, &d)
		}
	}
	var out []string
	for _, w := range d.Workspaces {
		out = append(out, w.Name)
	}
	return out, nil
}

// findWorkspace is the index of the workspace named name (any case), or -1.
func findWorkspace(d wsspec.Doc, name string) int {
	for i, w := range d.Workspaces {
		if strings.EqualFold(w.Name, name) {
			return i
		}
	}
	return -1
}

type fileMsg struct {
	doc wsspec.Doc
	mod time.Time
	err error
}

// fetchFile reloads the workspace file when it changed.
func (m *Model) fetchFile() tea.Cmd {
	path, since := m.file, m.fileMod
	return func() tea.Msg {
		st, err := os.Stat(path)
		if err != nil {
			return fileMsg{err: err}
		}
		if !st.ModTime().After(since) {
			return nil
		}
		d, err := LoadFile(path)
		return fileMsg{doc: d, mod: st.ModTime(), err: err}
	}
}

var errFileMode = errors.New("this workspace comes from a file: edit the file (it reloads), or open it from the authority to design it here")

// fetchDoc fetches the document: the file's, or the authority's version in use.
func (m *Model) fetchDoc() tea.Cmd {
	if m.file != "" {
		return m.fetchFile()
	}
	return m.fetchWorkspace()
}

// selectActive shows the workspace named name after the document changed (the first when it's gone).
func (m *Model) selectActive(name string) {
	m.active = 0
	if i := findWorkspace(m.doc, name); i >= 0 {
		m.active = i
	}
}

// missingWorkspace stands in for a named workspace that doesn't exist (yet).
func missingWorkspace(name string) wsspec.Workspace {
	return wsspec.Workspace{Name: name, Layout: wsspec.Layout{Panel: "missing"}, Panels: map[string]wsspec.Panel{"missing": {Title: name, Spec: wsspec.Spec{Root: "s", Elements: map[string]wsspec.Element{
		"s": {Type: "Stack", Props: map[string]any{"padding": 3.0, "gap": 4.0}, Children: []string{"h", "t"}},
		"h": {Type: "Heading", Props: map[string]any{"text": "No workspace called " + name + " yet"}},
		"t": {Type: "Text", Props: map[string]any{"text": "rux tui-next --list shows the workspaces. Or press ctrl+e and describe it: the composer makes **" + name + "** for you.", "tone": "muted"}},
	}}}}}
}

// ErrOldAuthority explains a 404/405 from an endpoint tui-next needs: the authority running is
// an older build (a POST to a path it doesn't know falls through to the web app's GET route).
func ErrOldAuthority(err error) error {
	if e, ok := err.(*authtui.APIError); ok && (strings.HasPrefix(e.Status, "404") || strings.HasPrefix(e.Status, "405")) {
		return fmt.Errorf("the authority that's running is older than this rux: it has no %s (%s). Restart it with this build: rux authority stop, then rux authority start", e.Path, e.Status)
	}
	return err
}

// starter is a new workspace before anyone designs it: what it is, and how to design it.
func starter(name string) wsspec.Workspace {
	return wsspec.Workspace{Name: name, Layout: wsspec.Layout{Panel: "main"}, Panels: map[string]wsspec.Panel{"main": {Title: name, Icon: "sparkle", Spec: wsspec.Spec{Root: "s", Elements: map[string]wsspec.Element{
		"s": {Type: "Stack", Props: map[string]any{"padding": 3.0, "gap": 3.0}, Children: []string{"h", "t", "a"}},
		"h": {Type: "Heading", Props: map[string]any{"text": name}},
		"t": {Type: "Text", Props: map[string]any{"text": "A new workspace. Press ctrl+e (or the field below) and describe what it should show: the composer builds it here.", "tone": "muted"}},
		"a": {Type: "AskUI", Props: map[string]any{"placeholder": "Describe " + name + "…"}},
	}}}}}
}

// Create adds a workspace called name to the authority's document, as a new version. With a
// prompt the composer designs it (Create waits for it and returns its answer); without, it's
// a starter to design later. It fails when a workspace has that name already.
func Create(url, name, prompt string, cols, rows int) (string, error) {
	c := authtui.NewClient(url)
	st, err := c.Workspace(0)
	if err != nil {
		return "", err
	}
	d := termui.Default()
	if st.Cursor != 0 && len(st.Doc) > 0 {
		json.Unmarshal(st.Doc, &d)
	}
	if findWorkspace(d, name) >= 0 {
		return "", fmt.Errorf("there's a workspace called %s already: open it with rux ws %s", name, name)
	}
	if strings.TrimSpace(prompt) == "" {
		d.Workspaces = append(d.Workspaces, starter(name))
		b, _ := json.Marshal(d)
		if _, err := c.CommitWorkspace(b, "New workspace "+name); err != nil {
			return "", err
		}
		return "Made " + name + ". Describe it with ctrl+e when it opens.", nil
	}
	id, err := c.Design("", prompt, name, authtui.DesignClient{Kind: "terminal", Cols: cols, Rows: rows})
	if err != nil {
		return "", ErrOldAuthority(err)
	}
	for start := time.Now(); time.Since(start) < 5*time.Minute; time.Sleep(time.Second) {
		conv, err := c.DesignConversation(id)
		if err != nil {
			return "", ErrOldAuthority(err)
		}
		if conv.Status != "idle" || len(conv.Turns) == 0 {
			continue
		}
		last := conv.Turns[len(conv.Turns)-1]
		if last.Error != "" {
			return "", errors.New(last.Error)
		}
		return last.Text, nil
	}
	return "", fmt.Errorf("the composer is still working on %s: rux ws %s opens it when it's done", name, name)
}
