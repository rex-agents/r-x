package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

const goodConversation = `{
  "root": {"type":"Stack","props":{},"children":["head","conv","chat","lead","sess","cmp","pr","link","insp","plan","todo","md","pill"]},
  "head": {"type":"ConversationHeader","props":{"variant":"channel","subject":"project/r-x","glyph":"rx","chips":[{"kind":"service","label":"linear","health":"needs"}]}},
  "conv": {"type":"Conversation","props":{"thread":"selected","density":"channel","header":"none","composer":"boxed","limit":3}},
  "chat": {"type":"Chat","props":{}},
  "lead": {"type":"LeadChat","props":{"density":"byline"}},
  "sess": {"type":"AgentSession","props":{"agent":"project/r-x","density":"channel"}},
  "cmp": {"type":"Composer","props":{"variant":"boxed","target":"lead","mention":true}},
  "pr": {"type":"AttachmentCard","props":{"kind":"pr","thread":"selected"}},
  "link": {"type":"AttachmentCard","props":{"kind":"link","title":"Release notes","href":"https://example.com/notes"}},
  "insp": {"type":"ThreadInspector","props":{"sections":["started","plan","reply"]}},
  "plan": {"type":"Checklist","props":{"source":"plan","thread":"t1","title":"Plan"}},
  "todo": {"type":"Checklist","props":{"variant":"checkbox","items":[{"label":"Changelog reviewed","state":"done"}]}},
  "md": {"type":"Checklist","props":{"markdown":"- [x] One\n- [ ] Two"}},
  "pill": {"type":"StatusPill","props":{"agent":"lead"}}
}`

func TestConversationStructureChecks(t *testing.T) {
	if probs := checkConversationBlocks("W/p", signalEls(t, goodConversation)); len(probs) > 0 {
		t.Fatalf("good conversation blocks were refused:\n%s", strings.Join(probs, "\n"))
	}
	bad := `{
	  "kids": {"type":"Conversation","props":{},"children":["x"]},
	  "two": {"type":"Checklist","props":{"items":[{"label":"a","state":"done"}],"markdown":"- [ ] b"}},
	  "notasks": {"type":"Checklist","props":{"markdown":"just prose"}},
	  "noitems": {"type":"Checklist","props":{"source":"items"}},
	  "tickplan": {"type":"Checklist","props":{"variant":"checkbox","thread":"t1"}},
	  "livefile": {"type":"AttachmentCard","props":{"kind":"file","thread":"t1"}},
	  "notitle": {"type":"AttachmentCard","props":{"kind":"link"}},
	  "badhref": {"type":"AttachmentCard","props":{"title":"x","href":"javascript:alert(1)"}},
	  "twice": {"type":"ThreadInspector","props":{"sections":["plan","plan"]}},
	  "glyph": {"type":"ConversationHeader","props":{"variant":"centered","glyph":"rx"}},
	  "meta": {"type":"ConversationHeader","props":{"variant":"channel","meta":"x"}},
	  "at": {"type":"Composer","props":{"variant":"pill","mention":true}},
	  "peek": {"type":"Conversation","props":{"limit":2,"decision":"pinned"}},
	  "x": {"type":"Text","props":{"text":"x"}}
	}`
	all := strings.Join(checkConversationBlocks("W/p", signalEls(t, bad)), "\n")
	for _, want := range []string{
		`Conversation "kids" takes no children`,
		`Checklist "two" has more than one source`,
		`Checklist "notasks": its markdown has no task lines`,
		`Checklist "noitems" has source items but no items`,
		`Checklist "tickplan": a thread's plan can't be ticked`,
		`AttachmentCard "livefile": thread is for kind pr`,
		`AttachmentCard "notitle" needs a title`,
		`AttachmentCard "badhref": href must be an https URL`,
		`ThreadInspector "twice" lists section "plan" twice`,
		`ConversationHeader "glyph": glyph is drawn only by the channel and project variants`,
		`ConversationHeader "meta": meta is drawn only by the inspector and lead variants`,
		`Composer "at": the @ button`,
		`Conversation "peek" peeks at its last messages`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, `"x"`) {
		t.Errorf("a Text block was checked:\n%s", all)
	}
}

// The built guide's schemas take the good spec, and refuse bad enums (skipped until guide.json
// has the conversation blocks: make web).
func TestNextValidateConversation(t *testing.T) {
	g := realGuide(t)
	if g.Schemas["Conversation"] == nil {
		t.Skip("guide.json has no Conversation schema yet: rebuild the web app (make web)")
	}
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", goodConversation)}, g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("good conversation blocks were refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	// The old props keep working: a Chat with threadId and showTools, an empty LeadChat.
	old := `{"root":{"type":"Stack","props":{},"children":["c","l","s"]},"c":{"type":"Chat","props":{"threadId":"t1","showTools":false}},"l":{"type":"LeadChat","props":{}},"s":{"type":"AgentSession","props":{"agent":"lead","widgets":true}}}`
	if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", old)}, g); err != nil || len(probs) > 0 {
		t.Fatalf("older conversation props were refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
	bad := `{
	  "root": {"type":"Stack","props":{},"children":["a","b","c","d","e"]},
	  "a": {"type":"Conversation","props":{"density":"cozy"}},
	  "b": {"type":"Composer","props":{"variant":"round"}},
	  "c": {"type":"Checklist","props":{"items":[{"label":"a","state":"maybe"}]}},
	  "d": {"type":"AttachmentCard","props":{"kind":"video","title":"x"}},
	  "e": {"type":"Chat","props":{"header":"floating"}}
	}`
	_, probs, err = mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("root", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{`Conversation.density`, `Composer.variant`, `Checklist.items`, `AttachmentCard.kind`, `Chat.header`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing a problem with %s in:\n%s", want, all)
		}
	}
}
