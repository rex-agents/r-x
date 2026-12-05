package rux

import (
	"encoding/json"
	"strings"
	"testing"
)

// higWorkspace is a workspace whose one panel's spec has the given elements and root.
func higWorkspace(root, elements string) json.RawMessage {
	return json.RawMessage(`[{"name":"Settings","layout":"p","panels":{"p":{"title":"Settings","spec":{"root":"` + root + `","elements":` + elements + `}}}}]`)
}

func higGuide(t *testing.T) *nextGuideFile {
	t.Helper()
	g := realGuide(t)
	for _, b := range []string{"TabView", "NavigationStack", "Toolbar", "Sheet", "Alert", "ConfirmationDialog", "ContextMenu", "ListSection", "ListRow", "Collection",
		"SegmentedControl", "Toggle", "Slider", "Stepper", "Picker", "DatePicker", "TextField", "SearchField", "MenuButton", "Progress", "Gauge", "Label", "DisclosureGroup", "PageView"} {
		if g.Schemas[b] == nil {
			t.Fatalf("guide.json has no %s schema: rebuild the web app (make web)", b)
		}
	}
	return g
}

const goodHIG = `{
  "tabs": {"type":"TabView","props":{"label":"Sections","tabs":[{"label":"Home","icon":"house"},{"label":"Inbox","icon":"tray","badge":2}]},"children":["nav","inbox"]},
  "nav": {"type":"NavigationStack","props":{"title":"Home","searchPlaceholder":"Search","searchState":"/search/home",
          "actions":[{"icon":"plus","label":"New thread","shortcut":"mod+shift+n","action":{"action":"openBlock","params":{"block":"NewThread"}}}]},"children":["sec","ctl"]},
  "sec": {"type":"ListSection","props":{"header":"Agents","footer":"Live.","style":"insetGrouped"},"children":["row","wifi"]},
  "row": {"type":"ListRow","props":{"title":"Working","icon":"bolt","value":"3","accessory":"disclosure",
          "swipeActions":[{"label":"Archive","icon":"tray","tone":"accent","action":{"action":"askAgent","params":{"prompt":"archive"}}}]}},
  "wifi": {"type":"Toggle","props":{"label":"Notifications","value":{"$bindState":"/settings/notify"},"style":"automatic"}},
  "ctl": {"type":"Stack","props":{"gap":3},"children":["seg","step","pick","date","gauge","prog","alert","sheet","menu"]},
  "seg": {"type":"SegmentedControl","props":{"label":"View","options":[{"id":"l","label":"List"},{"id":"b","label":"Board"}],"value":{"$bindState":"/view"}}},
  "step": {"type":"Stepper","props":{"label":"Agents","min":1,"max":8,"value":3}},
  "pick": {"type":"Picker","props":{"label":"Engine","style":"wheel","options":[{"id":"c","label":"Claude"},{"id":"x","label":"Codex"}]}},
  "date": {"type":"DatePicker","props":{"label":"Due","value":"2026-12-05","style":"graphical"}},
  "gauge": {"type":"Gauge","props":{"label":"CPU","value":40,"unit":"%","tone":"success"}},
  "prog": {"type":"Progress","props":{"label":"Waking"}},
  "alert": {"type":"Alert","props":{"triggerLabel":"Delete","triggerVariant":"danger","title":"Delete?","actions":[{"label":"Cancel","role":"cancel"},{"label":"Delete","role":"destructive"}]}},
  "sheet": {"type":"Sheet","props":{"triggerLabel":"New","title":"New thread","detents":["medium","large"]},"children":["field"]},
  "field": {"type":"TextField","props":{"label":"Prompt","multiline":true}},
  "menu": {"type":"MenuButton","props":{"label":"Sort","title":"Sort by","items":[{"label":"Name","shortcut":"mod+1","action":{"action":"setState","params":{"path":"/sort","value":"name"}}}]}},
  "inbox": {"type":"PageView","props":{"label":"Tips"},"children":["t1","t2"]},
  "t1": {"type":"Label","props":{"title":"One","icon":"star"}},
  "t2": {"type":"Label","props":{"title":"Two","icon":"star"}}
}`

func TestNextValidateAcceptsHIGBlocks(t *testing.T) {
	g := higGuide(t)
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("tabs", goodHIG)}, g)
	if err != nil || len(probs) > 0 {
		t.Fatalf("good HIG blocks were refused: %v\n%s", err, strings.Join(probs, "\n"))
	}
}

func TestNextValidateReportsBadHIGBlocks(t *testing.T) {
	g := higGuide(t)
	bad := `{
	  "tabs": {"type":"TabView","props":{"label":"S","tabs":[{"label":"A","icon":"house"},{"label":"B","icon":"rocket"}],"style":"floating"},"children":["nav"]},
	  "nav": {"type":"NavigationStack","props":{"title":"Home","searchState":"/q","titleDisplay":"huge",
	          "actions":[{"icon":"plus","label":"Both","action":{"action":"askAgent"},"menu":[{"label":"x","action":{"action":"askAgent"}}]}]},"children":["sec"]},
	  "sec": {"type":"ListSection","props":{"style":"grouped"},"children":["row"]},
	  "row": {"type":"ListRow","props":{"title":"Wi-Fi","accessory":"arrow"},"children":["sec"]},
	  "pages": {"type":"PageView","props":{"label":"P"},"children":["row"]},
	  "alert": {"type":"Alert","props":{"triggerLabel":"x","title":"x","actions":[{"label":"No","role":"cancel"},{"label":"Nope","role":"cancel"}]}},
	  "cd": {"type":"ConfirmationDialog","props":{"triggerLabel":"x","actions":[{"label":"Cancel","role":"cancel"}]}},
	  "sheet": {"type":"Sheet","props":{"triggerLabel":"x","title":"x","detents":["tiny"]}},
	  "slider": {"type":"Slider","props":{"label":"V","min":10,"max":5}},
	  "tb": {"type":"Toolbar","props":{"label":"T","items":[{"icon":"plus","label":"Nothing"}]}},
	  "btn": {"type":"Button","props":{"label":"Save","size":"xl","shortcut":"cmd+s"}}
	}`
	_, probs, err := mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("tabs", bad)}, g)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{
		`TabView.tabs[1].icon: "rocket" isn't one of the`,
		`TabView.style must be one of "automatic", "tabBar", "sidebar"`,
		`TabView "tabs" has 2 tabs but 1 children`,
		`NavigationStack.titleDisplay must be one of "automatic", "large", "inline"`,
		`NavigationStack "nav": actions[0] needs exactly one of action or menu`,
		`NavigationStack "nav" has searchState but no searchPlaceholder`,
		`ListSection.style must be one of "insetGrouped", "plain", "sidebar"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
	// Problems are capped at 20 (+1 summary); check the rest on their own.
	rest := `{
	  "row": {"type":"ListRow","props":{"title":"Wi-Fi","accessory":"arrow"},"children":["pages"]},
	  "pages": {"type":"PageView","props":{"label":"P"},"children":["alert"]},
	  "alert": {"type":"Alert","props":{"triggerLabel":"x","title":"x","actions":[{"label":"No","role":"cancel"},{"label":"Nope","role":"cancel"}]}},
	  "cd": {"type":"ConfirmationDialog","props":{"triggerLabel":"x","actions":[{"label":"Cancel","role":"cancel"}]}},
	  "sheet": {"type":"Sheet","props":{"triggerLabel":"x","title":"x","detents":["tiny"]}},
	  "slider": {"type":"Slider","props":{"label":"V","min":10,"max":5}},
	  "tb": {"type":"Toolbar","props":{"label":"T","items":[{"icon":"plus","label":"Nothing"}]}},
	  "btn": {"type":"Button","props":{"label":"Save","size":"xl","shortcut":"cmd+s"}}
	}`
	_, probs, _ = mergeAgentDoc(wsDoc{}, map[string]json.RawMessage{"workspaces": higWorkspace("row", rest)}, g)
	all = strings.Join(probs, "\n")
	for _, want := range []string{
		`ListRow.accessory must be one of "none", "disclosure", "checkmark", "badge"`,
		`ListRow "row" takes no children`,
		`PageView "pages" needs 2-10 children (one per page), not 1`,
		`Alert "alert" has 2 cancel buttons`,
		`ConfirmationDialog "cd" adds its own Cancel`,
		`Sheet.detents[0] must be one of "medium", "large"`,
		`Sheet "sheet" has no children`,
		`Slider "slider": min 10 must be less than max 5`,
		`Toolbar "tb": items[0] needs exactly one of action or menu`,
		`Button.size must be one of "sm", "md", "lg"`,
		`Button.shortcut "cmd+s" doesn't match`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing problem %q in:\n%s", want, all)
		}
	}
}
