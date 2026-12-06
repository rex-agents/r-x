package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDesigner replaces the compose agent with answers in order, recording the prompts.
func fakeDesigner(t *testing.T, answers ...string) *[]string {
	t.Helper()
	var mu sync.Mutex
	var prompts []string
	saved := designRun
	t.Cleanup(func() { designRun = saved })
	designRun = func(ctx context.Context, agent, system, prompt, model string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.Contains(system, "You design the interface of rux") {
			t.Errorf("the system prompt should be the catalog's guide")
		}
		prompts = append(prompts, prompt)
		if len(answers) == 0 {
			return "", nil
		}
		a := answers[0]
		answers = answers[1:]
		return a, nil
	}
	return &prompts
}

func designPost(t *testing.T, s *server, body map[string]any) (int, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	s.handleDesignStart(w, httptest.NewRequest("POST", "/api/next/design", bytes.NewReader(b)))
	var out struct{ Conversation string }
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Conversation
}

func designWait(t *testing.T, s *server, id string) designConv {
	t.Helper()
	for i := 0; i < 300; i++ {
		r := httptest.NewRequest("GET", "/api/next/design/"+id, nil)
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		s.handleDesignGet(w, r)
		var c designConv
		json.Unmarshal(w.Body.Bytes(), &c)
		if w.Code != 200 {
			t.Fatalf("get: %d %s", w.Code, w.Body)
		}
		if c.Status == "idle" {
			return c
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the design run never finished")
	return designConv{}
}

const designAnswer = `Here you go:
{"summary": "A calm review workspace.", "scope": "workspace", "workspaces": [{"name": "Review", "layout": "chat",
 "panels": {"chat": {"title": "Chat", "icon": "chat", "spec": {"root": "c", "elements": {"c": {"type": "Chat", "props": {"bogus": 1}}, "x": {"type": "Nope"}}}}}}]}`

func TestDesignConversationComposesValidatesAndCommits(t *testing.T) {
	s := &server{dataDir: dataTempDir(t)}
	prompts := fakeDesigner(t, designAnswer, "not json", `{"summary": "Darker.", "theme": {"name": "Night", "colors": {"background": "#000000"}}, "workspaces": []}`)

	code, id := designPost(t, s, map[string]any{"prompt": "make me a review workspace", "client": map[string]any{"kind": "terminal", "cols": 80, "rows": 24}})
	if code != 202 || id == "" {
		t.Fatalf("start: %d %q", code, id)
	}
	c := designWait(t, s, id)
	last := c.Turns[len(c.Turns)-1]
	if len(c.Turns) != 2 || last.Role != "agent" || last.Text != "A calm review workspace." || last.Version == 0 {
		t.Fatalf("turns: %+v", c.Turns)
	}
	if !strings.Contains(strings.Join(last.Problems, "\n"), `"Nope" isn't a block`) {
		t.Errorf("the repairs should be reported: %v", last.Problems)
	}
	if !strings.Contains((*prompts)[0], "terminal UI, 80×24") || !strings.Contains((*prompts)[0], "phone design applies") {
		t.Errorf("the composer should hear about the terminal: %s", (*prompts)[0])
	}
	st, _ := s.workspaceStore().state(0)
	var doc struct {
		Workspaces []struct {
			Name   string
			Panels map[string]struct {
				Spec struct{ Elements map[string]json.RawMessage }
			}
		}
	}
	json.Unmarshal(st.Doc, &doc)
	if len(doc.Workspaces) != 1 || doc.Workspaces[0].Name != "Review" || len(doc.Workspaces[0].Panels["chat"].Spec.Elements) != 1 {
		t.Fatalf("committed doc: %s", st.Doc)
	}
	if st.Entry.By != "composer" || st.Entry.Who != "terminal design chat" {
		t.Errorf("entry: %+v", st.Entry)
	}

	// A follow-up in the same conversation: the earlier turns go along, a bad answer is retried,
	// and a theme-only answer restyles the workspace on screen.
	code, id2 := designPost(t, s, map[string]any{"conversation": id, "prompt": "darker", "workspace": "Review"})
	if code != 202 || id2 != id {
		t.Fatalf("follow-up: %d %q", code, id2)
	}
	c = designWait(t, s, id)
	if last := c.Turns[len(c.Turns)-1]; last.Text != "Darker." || last.Version == 0 {
		t.Fatalf("follow-up turn: %+v", last)
	}
	if len(*prompts) != 3 || !strings.Contains((*prompts)[1], "You answered: A calm review workspace.") || !strings.Contains((*prompts)[2], "couldn't be used") {
		t.Errorf("prompts: %q", *prompts)
	}
	st, _ = s.workspaceStore().state(0)
	if !strings.Contains(string(st.Doc), `"Night"`) {
		t.Errorf("the theme should land on the workspace: %s", st.Doc)
	}
	// Undo goes back to the first design.
	if err := s.workspaceStore().move("undo", 0); err != nil {
		t.Fatal(err)
	}

	// Unknown conversations and empty prompts are refused.
	if code, _ := designPost(t, s, map[string]any{"conversation": "nope", "prompt": "x"}); code != 400 {
		t.Errorf("unknown conversation: %d", code)
	}
	if code, _ := designPost(t, s, map[string]any{"prompt": "  "}); code != 400 {
		t.Errorf("empty prompt: %d", code)
	}
}

func TestDesignConversationReportsFailures(t *testing.T) {
	s := &server{dataDir: dataTempDir(t)}
	fakeDesigner(t, "no json here", "still none")
	_, id := designPost(t, s, map[string]any{"prompt": "anything"})
	c := designWait(t, s, id)
	if last := c.Turns[len(c.Turns)-1]; last.Error == "" || last.Version != 0 {
		t.Fatalf("want an error turn: %+v", last)
	}
	if st, _ := s.workspaceStore().state(0); st.Cursor != 0 {
		t.Errorf("nothing should be committed: %d", st.Cursor)
	}
	// Conversations survive a restart.
	dir := s.designStore().dir
	designStoresMu.Lock()
	delete(designStores, dir)
	designStoresMu.Unlock()
	if c2, ok := s.designStore().get(id); !ok || len(c2.Turns) != 2 || c2.Status != "idle" {
		t.Fatalf("reloaded: %v %+v", ok, c2)
	}
	w := httptest.NewRecorder()
	s.handleDesignList(w, httptest.NewRequest("GET", "/api/next/design", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), id) {
		t.Errorf("list: %s", w.Body)
	}
}
