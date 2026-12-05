package rux

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// The homescreen canvas's example workspaces (web/src/shell/starterHomescreen.ts, written to
// termui/testdata/homescreen.json by `npm run examples`) pass the same checks the server runs on
// what an agent writes, and the Go composer's parser keeps them whole, chrome included.
func TestHomescreenExamplesAreValid(t *testing.T) {
	b, err := os.ReadFile("termui/testdata/homescreen.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Workspaces []wsWorkspace `json:"workspaces"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	g, err := loadNextGuide()
	if err != nil {
		t.Skip(err)
	}
	if probs := checkAgentWorkspaces(doc.Workspaces, &g); len(probs) > 0 {
		t.Fatalf("the examples don't validate:\n%s", strings.Join(probs, "\n"))
	}
	gb, _ := json.Marshal(g)
	wg, err := wsspec.ParseGuide(gb)
	if err != nil {
		t.Fatal(err)
	}
	s, probs, err := wsspec.ParseSetup(string(b), wg)
	if err != nil || len(probs) > 0 {
		t.Fatalf("ParseSetup: %v %v", err, probs)
	}
	var none []string
	for _, w := range s.Workspaces {
		if w.Chrome == "none" {
			none = append(none, w.Name)
		}
	}
	if got := strings.Join(none, ","); got != "Messages,Release Room,Team,Code,Wiki,Notebook" {
		t.Fatalf("chrome none: %s", got)
	}
}
