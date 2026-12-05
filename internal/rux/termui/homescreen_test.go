package termui

// The homescreen canvas's example workspaces (web/src/shell/starterHomescreen.ts, written to
// testdata/homescreen.json by `npm run examples`) in the terminal: each one's terminal design
// (adapt.terminal) at 160×40 and 80×24, with the files the examples open (the preview mock's
// web/scripts/fixtures/homescreen-files.json). Goldens: testdata/golden/homescreen-*.txt; compare
// them with the TUIVoid, TUIChat, TUICompact and TUIKit artboards (scripts/term-shot.mjs pairs them).

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// homescreenIDE is the fake data with the examples' files in thread t1's workspace.
func homescreenIDE(t *testing.T) *fakeIDE {
	t.Helper()
	b, err := os.ReadFile("../../../web/scripts/fixtures/homescreen-files.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx map[string]map[string]string
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	f := newFakeIDE()
	tree := f.files["t1"]
	for path, text := range fx["rx"] {
		f.bufs["t1:"+path] = &FileBuf{Path: path, Lines: strings.Split(strings.TrimRight(text, "\n"), "\n")}
		tree.Paths = append(tree.Paths, path)
	}
	sort.Strings(tree.Paths)
	return f
}

func TestHomescreenExamplesGolden(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	g := loadGuide(t)
	d := loadDoc(t, "homescreen.json")
	if len(d.Workspaces) != 8 {
		t.Fatalf("want the 8 examples, got %d", len(d.Workspaces))
	}
	for wi, ws := range d.Workspaces {
		if _, ok := ws.Adapt["terminal"]; !ok {
			t.Errorf("%s has no terminal design", ws.Name)
			continue
		}
		for _, sz := range [][2]int{{160, 40}, {80, 24}} {
			c := NewCtx(homescreenIDE(t), g)
			c.State.Set("/selection/thread", "t1")
			c.State.Set("/counts/waiting", 1)
			frame(t, c, d, wi, sz[0], sz[1]) // a first frame finds the focusables
			out := frame(t, c, d, wi, sz[0], sz[1])
			golden(t, fmt.Sprintf("homescreen-%s-%dx%d", ws.ID, sz[0], sz[1]), out)
			if len(c.Problems) > 0 {
				t.Errorf("%s %dx%d: %v", ws.Name, sz[0], sz[1], c.Problems)
			}
			if strings.Contains(out, "Unknown block") || strings.Contains(out, "unknown block") {
				t.Errorf("%s %dx%d draws an unknown block:\n%s", ws.Name, sz[0], sz[1], out)
			}
		}
	}
}
