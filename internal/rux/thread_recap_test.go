package rux

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The daily brief (web ThreadRecap) reads needs_input and last from GET /api/threads and the
// pack's thread summaries; they come from the thread's latest assistant message.
func TestThreadSummaryNeedsInputAndLast(t *testing.T) {
	s, th, _ := testServer(t)
	say := func(text string) {
		ev, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}})
		th.mu.Lock()
		th.statusFromEventLocked(ev)
		th.mu.Unlock()
	}

	// Nothing said yet: no snippet, not waiting.
	sum := s.summaryOf(th)
	if sum.Last != "" || sum.NeedsInput {
		t.Fatalf("fresh thread: last %q, needs_input %v", sum.Last, sum.NeedsInput)
	}

	// A question with markdown, a code block and a secret: one masked line, waiting for the user.
	say("**Done.** I pushed `fix/login`.\n\n```sh\ngo test ./...\n```\nThe token is token=ghp_abcdefghijklmnopqrstuvwxyz0123. Shall I open the PR?")
	sum = s.summaryOf(th)
	if !sum.NeedsInput {
		t.Error("a turn ending with a question should need input")
	}
	if strings.Contains(sum.Last, "ghp_") || strings.ContainsAny(sum.Last, "*`\n") || strings.Contains(sum.Last, "go test") {
		t.Errorf("last isn't a clean masked line: %q", sum.Last)
	}
	if !strings.HasPrefix(sum.Last, "Done. I pushed fix/login.") || !strings.HasSuffix(sum.Last, "Shall I open the PR?") {
		t.Errorf("last = %q", sum.Last)
	}

	// Long messages are clipped with an ellipsis; a statement doesn't need input.
	say(strings.Repeat("All tests pass and the branch is pushed. ", 10))
	sum = s.summaryOf(th)
	if sum.NeedsInput {
		t.Error("a statement shouldn't need input")
	}
	if n := utf8.RuneCountInString(sum.Last); n != authapi.LastSnippetMax+1 || !strings.HasSuffix(sum.Last, "…") {
		t.Errorf("clipped last has %d runes: %q", n, sum.Last)
	}

	// The same fields in the pack's summaries and in GET /api/threads.
	say("Which branch should I use?")
	for _, x := range s.threadSummaries() {
		if x.ID == "t1" && (!x.NeedsInput || x.Last != "Which branch should I use?") {
			t.Errorf("threadSummaries: needs_input %v, last %q", x.NeedsInput, x.Last)
		}
	}
	rec := httptest.NewRecorder()
	s.handleList(rec, httptest.NewRequest("GET", "/api/threads", nil))
	var list []struct {
		ID         string `json:"id"`
		NeedsInput bool   `json:"needs_input"`
		Last       string `json:"last"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	if len(list) != 1 || !list[0].NeedsInput || list[0].Last != "Which branch should I use?" {
		t.Errorf("GET /api/threads = %s", rec.Body.String())
	}
}
