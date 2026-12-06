package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

func tvGuide(t *testing.T) *nextGuideFile {
	t.Helper()
	g := realGuide(t)
	for _, b := range tvBlocks {
		if g.Schemas[b] == nil {
			t.Fatalf("guide.json has no %s schema: rebuild the web app (make web)", b)
		}
	}
	return g
}

// tvWorkspace is a workspace with an ordinary base panel and a TV design whose one panel has the
// given elements and root.
func tvWorkspace(root, elements string) json.RawMessage {
	return json.RawMessage(`[{"name":"Fleet","layout":"p","panels":{"p":{"title":"Pulse","spec":{"root":"m","elements":{"m":{"type":"Pulse","props":{}}}}}},
	  "adapt":{"tv":{"layout":"tv","panels":{"tv":{"title":"Fleet on TV","spec":{"root":"` + root + `","elements":` + elements + `}}}}}}]`)
}

const goodTV = `{
  "screen": {"type":"TVScreen","props":{"label":"Agent fleet"},"children":["tabs"]},
  "tabs": {"type":"TVTabBar","props":{"label":"Fleet","tabs":[{"label":"Overview","icon":"house"},{"label":"Threads","icon":"threads","badge":3},{"label":"Hosts","icon":"server"}]},"children":["over","list","hosts"]},
  "over": {"type":"TVSection","props":{},"children":["stats","working","shelf","charts","alert"]},
  "stats": {"type":"TVSection","props":{"columns":4},"children":["s1","s2","s3"]},
  "s1": {"type":"TVStatTile","props":{"label":"Working","live":"working","icon":"bolt","tone":"success"}},
  "s2": {"type":"TVStatTile","props":{"label":"Spend","value":"$12","delta":"today","trend":[1,2,3]}},
  "s3": {"type":"TVStatTile","props":{"label":"Guests","value":9,"action":{"action":"openBlock","params":{"block":"HostMonitor"}}}},
  "working": {"type":"TVShelf","props":{"title":"Working now","source":"threads","filter":"working","cardSize":"large"}},
  "shelf": {"type":"TVShelf","props":{"title":"Pinned"},"children":["c1","c2"]},
  "c1": {"type":"TVCard","props":{"title":"Fix login","subtitle":"r-x","icon":"bolt","tone":"success","progress":0.4,"badge":"LIVE","autofocus":true,
         "action":{"action":"selectThread","params":{"threadId":"abc"}}}},
  "c2": {"type":"TVCard","props":{"title":"Docs","style":"tile","size":"small","status":"Done"}},
  "charts": {"type":"TVSection","props":{"title":"Activity","columns":2},"children":["ch1","ch2"]},
  "ch1": {"type":"TVChart","props":{"title":"Turns","source":"turns14d","kind":"bar"}},
  "ch2": {"type":"TVChart","props":{"title":"Load","labels":["9","10","11"],"data":[20,40,35],"unit":"%","kind":"area"}},
  "alert": {"type":"TVAlert","props":{"title":"Night look?","triggerLabel":"Night look","triggerIcon":"moon","actions":[{"label":"Switch","action":{"action":"applyThemePreset","params":{"preset":"midnight"}}},{"label":"Cancel","role":"cancel"}]}},
  "list": {"type":"TVList","props":{"title":"Threads","source":"threads","limit":10}},
  "hosts": {"type":"TVHero","props":{"title":"Hosts","eyebrow":"Fleet","summary":"Live load","icon":"server","tone":"info"},"children":["btns"]},
  "btns": {"type":"TVButtonRow","props":{"label":"Actions","buttons":[{"label":"Refresh","icon":"refresh","role":"primary"},{"label":"Map","action":{"action":"openBlock","params":{"block":"AgentMap"}}}]}}
}`

func TestNextValidateAcceptsTVBlocks(t *testing.T) {
	g := tvGuide(t)
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": tvWorkspace("screen", goodTV)}, g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("a good TV design was refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
}

func TestNextValidateReportsBadTVProps(t *testing.T) {
	g := tvGuide(t)
	bad := `{
	  "screen": {"type":"TVScreen","props":{"label":"TV"},"children":["tabs","shelf","sec"]},
	  "tabs": {"type":"TVTabBar","props":{"label":"T","tabs":[{"label":"Only"}]},"children":["sec"]},
	  "shelf": {"type":"TVShelf","props":{"cardSize":"huge","source":"files"},"children":["card"]},
	  "card": {"type":"TVCard","props":{"title":"x","progress":1.5,"style":"poster","icon":"rocket"}},
	  "sec": {"type":"TVSection","props":{"columns":8},"children":["tile"]},
	  "tile": {"type":"TVStatTile","props":{"label":"L","live":"cpu"}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": tvWorkspace("screen", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{
		`TVTabBar.tabs needs at least 2 items`,
		`TVShelf.cardSize must be one of "small", "medium", "large"`,
		`TVShelf.source must be one of "threads", "projects"`,
		`TVCard.progress must be at most 1`,
		`TVCard.style must be one of "lockup", "tile", "agent", "project-pill", "project-tile", "create"`,
		`TVCard.icon: "rocket" isn't one of the`,
		`TVSection.columns must be at most 6`,
		`TVStatTile.live must be one of "working", "waiting", "threads", "guests", "load"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
}

func TestNextValidateReportsTVStructure(t *testing.T) {
	g := tvGuide(t)
	bad := `{
	  "screen": {"type":"TVScreen","props":{"label":"TV"},"children":["tabs","empty","both","chart","nochart","list","tile","alert","alert2","btns","inner","field","row"]},
	  "tabs": {"type":"TVTabBar","props":{"label":"T","tabs":[{"label":"A"},{"label":"B"}]},"children":["list"]},
	  "empty": {"type":"TVShelf","props":{"title":"Nothing"}},
	  "both": {"type":"TVShelf","props":{"source":"threads"},"children":["metric"]},
	  "metric": {"type":"Metric","props":{"label":"x","value":1}},
	  "chart": {"type":"TVChart","props":{"title":"C","labels":["a","b"],"data":[1,2,3]}},
	  "nochart": {"type":"TVChart","props":{"title":"Empty"}},
	  "list": {"type":"TVList","props":{"title":"L"}},
	  "tile": {"type":"TVStatTile","props":{"label":"No number"}},
	  "alert": {"type":"TVAlert","props":{"title":"A","triggerLabel":"Go","actions":[{"label":"No","role":"cancel"},{"label":"Nope","role":"cancel"}]}},
	  "alert2": {"type":"TVAlert","props":{"title":"Hidden","actions":[{"label":"OK"}]}},
	  "btns": {"type":"TVButtonRow","props":{"label":"B","buttons":[{"label":"1","role":"primary"},{"label":"2","role":"primary"},{"label":"3","role":"primary"}]},"children":["metric"]},
	  "inner": {"type":"TVScreen","props":{"label":"Nested"},"children":["metric"]},
	  "field": {"type":"TextField","props":{"label":"Name"}},
	  "row": {"type":"Row","props":{},"children":["card"]},
	  "card": {"type":"TVCard","props":{"title":"Lost"}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": tvWorkspace("screen", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	// Problems are capped at 20; these are the first ones in element order.
	for _, want := range []string{
		`TVAlert "alert" has 2 cancel buttons`,
		`TVAlert "alert2" can't be presented; give "triggerLabel" or bind "open"`,
		`TVShelf "both" has both a source and children`,
		`TVShelf "both": child "metric" is a Metric; a shelf holds TVCard elements`,
		`TVButtonRow "btns" has 3 primary buttons`,
		`TVButtonRow "btns" takes no children`,
		`TVCard "card" is inside a Row; put cards in a TVShelf`,
		`TVChart "chart" has 2 labels for 3 data points`,
		`TVShelf "empty" has no cards`,
		`TextField "field" is too dense for a TV screen`,
		`TVScreen "inner" must be the panel's root`,
		`TVList "list" has no rows`,
		`TVChart "nochart" has no data`,
		`TVTabBar "tabs" has 2 tabs but 1 children`,
		`TVStatTile "tile" has no number`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
}

func TestNextValidateTVBlocksOnlyInTVDesigns(t *testing.T) {
	g := tvGuide(t)
	ws := json.RawMessage(`[{"name":"Desk","layout":"p","panels":{"p":{"title":"Shelf","spec":{"root":"s","elements":{
	    "s":{"type":"Stack","props":{},"children":["shelf"]},
	    "shelf":{"type":"TVShelf","props":{"source":"threads"}}}}}},
	  "adapt":{"phone":{"panels":{"q":{"title":"Card","spec":{"root":"c","elements":{"c":{"type":"TVCard","props":{"title":"x"}}}}}}}}}]`)
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": ws}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{
		`Desk/p: TVShelf "shelf" is a TV block; use TV blocks only in the workspace's "adapt": {"tv": ...} design`,
		`Desk › phone/q: TVCard "c" is a TV block`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
	// Dense controls are fine in a TV design that isn't a TVScreen (a tiling layout on a TV).
	ok := json.RawMessage(`[{"name":"Fleet","layout":"p","panels":{"p":{"title":"Pulse","spec":{"root":"m","elements":{"m":{"type":"Pulse","props":{}}}}}},
	  "adapt":{"tv":{"panels":{"t":{"title":"Search","spec":{"root":"f","elements":{"f":{"type":"SearchField","props":{"label":"Find"}}}}}}}}}]`)
	if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": ok}, g); err != nil || len(probs) > 0 {
		t.Fatalf("refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
}

// The design library's two TV rooms, composed only from TV blocks: a tvOS living room (lift focus,
// orbit backdrop, a hero that follows focus, agent cards, project pills, a voice hint) and a
// Fire TV den (ring focus, the bar, a banner brief, project tiles with a create card, compact
// agent cards, captions that follow focus).
const livingRoomTV = `{
  "screen": {"type":"TVScreen","props":{"label":"Living Room","title":"Living Room","subtitle":"on jarvis","backdrop":"orbit","focusStyle":"lift"},"children":["tabs"]},
  "tabs": {"type":"TVTabBar","props":{"label":"Living Room","tabs":[{"label":"Home"},{"label":"Threads"}]},"children":["home","all"]},
  "home": {"type":"TVSection","props":{"gap":"tight"},"children":["hero","threads","pills","voice"]},
  "hero": {"type":"TVHero","props":{"variant":"focus","title":"Your agents","askAction":{"action":"openBlock","params":{"block":"LeadChat"}}}},
  "threads": {"type":"TVShelf","props":{"title":"Threads","source":"threads","cardStyle":"agent"}},
  "pills": {"type":"TVShelf","props":{"source":"projects","cardStyle":"project-pill"}},
  "voice": {"type":"TVVoiceHint","props":{}},
  "all": {"type":"TVShelf","props":{"title":"Pinned"},"children":["c1","c2"]},
  "c1": {"type":"TVCard","props":{"title":"SplitView","style":"agent","glyph":"rx","project":"r-x","status":"working","line":"Making rows 66pt","progress":0.8,"description":"Lifts on focus."}},
  "c2": {"type":"TVCard","props":{"title":"rox-macos","style":"project-pill","glyph":"rm","status":"waiting"}}
}`

const denTV = `{
  "screen": {"type":"TVScreen","props":{"label":"Den","focusStyle":"ring","backdrop":"none"},"children":["tabs"]},
  "tabs": {"type":"TVTabBar","props":{"label":"Den","variant":"bar","avatar":"C","tabs":[{"label":"Home"},{"label":"Find","icon":"search"}],
    "actions":[{"icon":"gear","label":"Settings","action":{"action":"openBlock","params":{"block":"ThemeStudio"}}}]},"children":["home","find"]},
  "home": {"type":"TVSection","props":{"gap":"tight"},"children":["brief","tiles","voice","threads"]},
  "brief": {"type":"TVHero","props":{"eyebrow":"From your lead agent · on jarvis","title":"Tonight's brief","source":"brief","pages":3},"children":["btns"]},
  "btns": {"type":"TVButtonRow","props":{"label":"Brief","buttons":[{"label":"Listen to brief","role":"primary","waveform":true},{"label":"Ask your agent","agent":true}]}},
  "tiles": {"type":"TVShelf","props":{"title":"Your projects","caption":"Each tile is a project agent","source":"projects","cardStyle":"project-tile","create":true}},
  "voice": {"type":"TVVoiceHint","props":{"placement":"inline","label":"Press and hold the voice button to ask your agent"}},
  "threads": {"type":"TVShelf","props":{"title":"Threads","caption":"Agents working for your projects","source":"threads","cardStyle":"agent","cardSize":"small"}},
  "find": {"type":"TVShelf","props":{"title":"Make one"},"children":["new","tile"]},
  "new": {"type":"TVCard","props":{"title":"New project","style":"create"}},
  "tile": {"type":"TVCard","props":{"title":"home-lab","style":"project-tile","glyph":"hl","tint":3,"status":"failed"}}
}`

func TestNextValidateAcceptsTheLibraryTVRooms(t *testing.T) {
	g := tvGuide(t)
	for name, els := range map[string]string{"living room": livingRoomTV, "den": denTV} {
		if _, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": tvWorkspace("screen", els)}, g); err != nil || len(probs) > 0 {
			t.Errorf("%s was refused: %v\n%s", name, err, strings.Join(probs, "\n"))
		}
	}
}

func TestNextValidateReportsTVLibraryRules(t *testing.T) {
	g := tvGuide(t)
	bad := `{
	  "screen": {"type":"TVScreen","props":{"label":"TV","focusStyle":"glow"},"children":["tabs","h1","h2","banner","v1","v2","s1","s2","s3","s4"]},
	  "tabs": {"type":"TVTabBar","props":{"label":"T","avatar":"C","tabs":[{"label":"A"},{"label":"B"}]},"children":["s1","s2"]},
	  "h1": {"type":"TVHero","props":{"variant":"focus"},"children":["btns"]},
	  "h2": {"type":"TVHero","props":{"variant":"focus"}},
	  "btns": {"type":"TVButtonRow","props":{"label":"B","buttons":[{"label":"Go"}]}},
	  "banner": {"type":"TVHero","props":{"summary":"No title"}},
	  "v1": {"type":"TVVoiceHint","props":{}},
	  "v2": {"type":"TVVoiceHint","props":{"placement":"top"}},
	  "s1": {"type":"TVShelf","props":{"source":"threads","cardStyle":"project-tile","create":true}},
	  "s2": {"type":"TVShelf","props":{"cardStyle":"agent"},"children":["c1","c2","c3"]},
	  "s3": {"type":"TVShelf","props":{"source":"projects","cardStyle":"agent"}},
	  "s4": {"type":"TVShelf","props":{"title":"x"},"children":["c4"]},
	  "c1": {"type":"TVCard","props":{"title":"x","style":"agent","status":"busy"}},
	  "c2": {"type":"TVCard","props":{"title":"y","style":"create","status":"working"}},
	  "c3": {"type":"TVCard","props":{"title":"z","style":"lockup","tint":2}},
	  "c4": {"type":"TVCard","props":{"title":"w","style":"project-tile","tint":9}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": tvWorkspace("screen", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{
		`TVScreen.focusStyle must be one of "lift", "ring"`,
		`TVVoiceHint.placement must be one of "corner", "inline"`,
		`TVCard.tint must be at most 4`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
	// The structure rules run on what the schema let through.
	structure := checkTVBlocks("Fleet › tv/tv", "screen", mustElements(t, bad), true)
	all = strings.Join(structure, "\n")
	for _, want := range []string{
		`TVHero "banner" has no title`,
		`TVHero "h1" (variant focus) takes no children`,
		`2 TVHeroes follow focus (h1, h2)`,
		`TVTabBar "tabs": "avatar" and "actions" only show in the bar`,
		`2 TVVoiceHints (v1, v2)`,
		`TVShelf "s1": source "threads" draws agent, lockup, tile cards, not "project-tile"`,
		`TVShelf "s1": "create" adds a New project card to "source": "projects" only`,
		`TVShelf "s2": "cardStyle" styles live cards`,
		`TVShelf "s3": source "projects" draws project-pill, project-tile cards, not "agent"`,
		`TVCard "c1" (style agent): status "busy" isn't a status`,
		`TVCard "c2" (style create) has a status`,
		`TVCard "c3": "tint" colors project tiles only`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
	// A focus hero with nothing to follow.
	lone := checkTVBlocks("x", "s", map[string]specElement{
		"s": {Type: "TVScreen", Children: []string{"h"}},
		"h": {Type: "TVHero", Props: json.RawMessage(`{"variant":"focus"}`)},
	}, true)
	if !strings.Contains(strings.Join(lone, "\n"), `TVHero "h" follows focus but there's nothing to follow`) {
		t.Errorf("a lone focus hero passed: %v", lone)
	}
}

func mustElements(t *testing.T, s string) map[string]specElement {
	t.Helper()
	var els map[string]specElement
	if err := json.Unmarshal([]byte(s), &els); err != nil {
		t.Fatal(err)
	}
	return els
}
