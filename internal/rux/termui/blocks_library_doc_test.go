package termui

// The documents-and-code library blocks in the terminal (stream C): a Wiki (Document with its
// footer byline, Outline, PropertiesCard, SuggestedEdit) and a Code IDE (CodeEditor with an
// agent's presence over a RunLog and a Terminal), with goldens at 160×40 and 80×24.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

const libWikiMD = `---
maintainer: r-x
edited: splitview
project: r-x
tags: [design, workspaces]
agents: [lead: read + write, splitview: read only]
---
# Workspaces DSL

A workspace is a **surface**: a backdrop, a scene of blocks and a token theme. Your @lead is the same in every one.

## Surfaces

| Workspace | Layers | On a phone |
|---|---|---|
| Void | backdrop + scene | Input first |
| Messages | list beside chat | Stack |

## Example

` + "```json" + `
{ "name": "Messages", "theme": "daylight" }
` + "```" + `

## Breakpoints

Layouts are fluid. ==Phones stack the panes.== On tv, rows keep the desktop height.

- [x] Phone
- [ ] TV

> [!agent] r-x · project agent note
> The SplitView PR already uses 66pt rows on TV.`

const libSplitView = `import { useBreakpoint } from '@rx/hig';

// One split view, four breakpoints
export function SplitView({ collapseBelow = 900 }) {
  const bp = useBreakpoint();
  const isTV = bp.name === 'tv';
  return <Detail minTarget={isTV ? 66 : 44} />;
}`

func libDoc(t *testing.T, js string) wsspec.Doc {
	t.Helper()
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(js), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

const libWikiWS = `{"workspaces":[{"id":"wiki","name":"Wiki",
  "layout":{"split":"row","sizes":[66,34],"children":["page",{"split":"column","sizes":[30,70],"children":["outline","side"]}]},
  "panels":{
    "page":{"title":"Workspaces DSL","spec":{"root":"d","elements":{"d":{"type":"Document","props":{"path":"docs/workspaces.md"}}}}},
    "outline":{"title":"Outline","spec":{"root":"o","elements":{"o":{"type":"Outline","props":{}}}}},
    "side":{"title":"Page","spec":{"root":"s","elements":{
      "s":{"type":"Stack","props":{"gap":1},"children":["p","e"]},
      "p":{"type":"PropertiesCard","props":{"fields":["project","tags","agents"]}},
      "e":{"type":"SuggestedEdit","props":{"path":"docs/workspaces.md","section":"Breakpoints","from":"r-x","by":"splitview",
        "reason":"PR #97 changed the tv row height.","before":"On tv, rows keep the desktop height.","after":"On tv, rows grow to 66pt."}}}}}}}]}`

const libCodeWS = `{"workspaces":[{"id":"code","name":"Code",
  "layout":{"split":"column","sizes":[60,20,20],"children":["code","run","term"]},
  "panels":{
    "code":{"title":"Editor","spec":{"root":"e","elements":{"e":{"type":"CodeEditor","props":{"path":"packages/hig/SplitView.tsx",
      "presence":{"agent":"splitview","lines":[5],"cursor":{"line":7}}}}}}},
    "run":{"title":"Run","spec":{"root":"r","elements":{"r":{"type":"RunLog","props":{"owner":"splitview","command":"pnpm test SplitView",
      "steps":[{"text":"collapses to a sheet below 900px","detail":"phone, tablet","status":"done"},{"text":"focus lift and 66pt rows","detail":"tv","status":"running"}]}}}}},
    "term":{"title":"Shell","spec":{"root":"s","elements":{"s":{"type":"Terminal","props":{"target":"thread"}}}}}}}]}`

func libIDE() *fakeIDE {
	f := newFakeIDE()
	f.bufs["t1:docs/workspaces.md"] = &FileBuf{Path: "docs/workspaces.md", Lines: strings.Split(libWikiMD, "\n")}
	f.bufs["t1:packages/hig/SplitView.tsx"] = &FileBuf{Path: "packages/hig/SplitView.tsx", Lines: strings.Split(libSplitView, "\n")}
	return f
}

func TestLibraryDocsGolden(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	for _, tc := range []struct{ name, js string }{{"lib-wiki", libWikiWS}, {"lib-code", libCodeWS}} {
		for _, sz := range [][2]int{{160, 40}, {80, 24}} {
			c := NewCtx(libIDE(), nil)
			c.State.Set("/selection/thread", "t1")
			out := frame(t, c, libDoc(t, tc.js), 0, sz[0], sz[1])
			golden(t, tc.name+"-"+itoa(sz[0])+"x"+itoa(sz[1]), out)
		}
	}
}


func TestLibraryDocsRead(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	f := libIDE()
	c := NewCtx(f, nil)
	c.State.Set("/selection/thread", "t1")
	d := libDoc(t, libWikiWS)
	out := frame(t, c, d, 0, 160, 40)
	for _, want := range []string{
		"• maintained by ◆ r-x · last edit by splitview", // the kit's Markdown footer, from the frontmatter
		"Workspace  Layers            On a phone",         // an aligned table
		"  1 { \"name\": \"Messages\"",                     // numbered code
		"[x] Phone", "[ ] TV",                             // tasks
		"▌ ◆ r-x · project agent note",                    // an agent's note
		"ON THIS PAGE", "› Surfaces",                      // the outline, reading the first section
		"tags     #design #workspaces", "agents   ◉ lead: read + write",
		"? Decision · r-x · from the splitview thread", "− On tv, rows keep the desktop height.", "+ On tv, rows grow to 66pt.",
		"1  Write to file", "0  Dismiss",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "---") || strings.Contains(out, "maintainer:") || strings.Contains(out, "==") || strings.Contains(out, "[!agent]") {
		t.Errorf("frontmatter or markers leaked:\n%s", out)
	}
	// Scrolling the page moves the outline to the section being read.
	c.Focus = "page/d"
	frame(t, c, d, 0, 160, 16)
	for i := 0; i < 14; i++ {
		c.Key("down")
	}
	frame(t, c, d, 0, 160, 16) // the outline reads what the page drew last
	out = frame(t, c, d, 0, 160, 16)
	if strings.Contains(out, "› Surfaces") {
		t.Errorf("the outline didn't follow the page (top %d):\n%s", c.Local["page/d#top"], out)
	}

	// 1 on the suggested edit writes it into the file; it's answered after.
	frame(t, c, d, 0, 160, 40)
	c.Focus = "side/e"
	if ok, _ := c.Key("1"); !ok {
		t.Fatal("1 should write the edit")
	}
	if len(f.saved) != 1 || !strings.Contains(f.saved[0], "On tv, rows grow to 66pt.") || strings.Contains(f.saved[0], "keep the desktop") {
		t.Fatalf("saved: %v", f.saved)
	}
	if out := frame(t, c, d, 0, 160, 40); !strings.Contains(out, "Wrote the change to docs/workspaces.md") {
		t.Errorf("not answered:\n%s", out)
	}
	if ok, _ := c.Key("0"); ok {
		t.Error("an answered edit takes no more keys")
	}
	// A second edit whose text has moved is refused, not written.
	c2 := NewCtx(f, nil)
	c2.State.Set("/selection/thread", "t1")
	frame(t, c2, d, 0, 160, 40)
	c2.Focus = "side/e"
	c2.Key("1")
	if len(f.saved) != 1 || !strings.Contains(c2.State.Str("/decisions/"+sessionKey(c2.nodes["side/e"])), "no longer has the text") {
		t.Errorf("a stale edit: saved %d, %q", len(f.saved), c2.State.Str("/decisions/"+sessionKey(c2.nodes["side/e"])))
	}
}

func TestLibraryCodePresenceAndRun(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	c := NewCtx(libIDE(), nil)
	c.State.Set("/selection/thread", "t1")
	out := frame(t, c, libDoc(t, libCodeWS), 0, 120, 40)
	for _, want := range []string{
		"SplitView.tsx · 8 lines · tsx", "● splitview editing", // TUIKit 05's header
		"  5+  const bp = useBreakpoint();", "  7+  return <Detail", "  6   const isTV", // presence marks
		"Terminal  ● splitview  zsh", "splitview $ pnpm test SplitView", "✓ collapses to a sheet below 900px phone, tablet", "⠋ focus lift and 66pt rows tv",
		"Terminal  ● Fix the login bug  guest rux-t1", // the owner header on a live shell
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestCodeUsesTheThemeSyntax(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	th := ResolveTheme(nil, true)
	b := &FileBuf{Path: "a.ts", Lines: []string{"const s = 'x'; // c"}}
	line := drawSegs(highlight(b, "a.ts", th.Syntax)[0], 0, 80, -1)
	kw := lipgloss.NewStyle().Foreground(th.Syntax.Keyword).Render("const")
	str := lipgloss.NewStyle().Foreground(th.Syntax.String).Render("'x'")
	if !strings.Contains(line, kw) || !strings.Contains(line, str) {
		t.Fatalf("keyword and string should use Theme.Syntax: %q", line)
	}
}

func TestFrontmatter(t *testing.T) {
	f, start := frontmatter(strings.Split("---\na: b\ntags: [x, \"y\"]\nlist:\n  - one\n  - two\n---\n\nbody", "\n"))
	if start != 8 || len(f) != 3 || frontGet(f, "a") != "b" || frontGet(f, "tags") != "x, y" || frontGet(f, "list") != "one, two" {
		t.Fatalf("%v %d", f, start)
	}
	if f, s := frontmatter([]string{"---", "open"}); f != nil || s != 0 {
		t.Fatal("an unclosed frontmatter is text")
	}
}
