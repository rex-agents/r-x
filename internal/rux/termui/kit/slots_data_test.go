package kit

import (
	"strings"
	"testing"
)

// The data views' template slots with the kit drawing (termui/blocks_data.go): a Table's cell
// template inside the kit's table, a LogStream's line template under the kit's filter bar (which
// the toolbar slot replaces), and a header slot over the Sources frame.
func TestDataSlotsWithKit(t *testing.T) {
	got := convFrame(t, `{"workspaces":[{"name":"W","layout":"p","panels":{"p":{"title":"P","spec":{"root":"s","elements":{
	  "s":{"type":"Stack","children":["tb","lg","lg2","src"]},
	  "tb":{"type":"Table","props":{"rows":[{"id":"a","title":"Alpha","n":3},{"id":"b","title":"Beta","n":5}],"columns":[{"key":"title","label":"Title"},{"key":"n","label":"N","kind":"number"}]},
	        "slots":{"cell":["cellT"]}},
	  "cellT":{"type":"Text","props":{"text":{"$template":"<${column}=${value}>"}}},
	  "lg":{"type":"LogStream","props":{"source":"static","lines":[{"time":"09:00","text":"built"}]},"slots":{"line":["lineT"]}},
	  "lineT":{"type":"Text","props":{"text":{"$template":"LINE ${time} ${text}"}}},
	  "lg2":{"type":"LogStream","props":{"source":"static","lines":[{"time":"09:02","text":"shipped"}]},"slots":{"toolbar":["barT"]}},
	  "barT":{"type":"Text","props":{"text":"MY FILTERS"}},
	  "src":{"type":"SourcesPanel","props":{"items":[{"name":"github","kind":"service","state":"connected"}]},"slots":{"header":["srcH"]}},
	  "srcH":{"type":"Text","props":{"text":"WHERE AGENTS READ"}}
	}}}}}]}`, 100, 60)
	for _, want := range []string{"<title=Alpha>", "<n=5>", "TITLE", "filter:", "LINE 09:00 built", "MY FILTERS", "shipped", "WHERE AGENTS READ", "github"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
	// The toolbar slot replaced the kit's bar in the second log (the first keeps its own).
	if strings.Count(got, "filter:") != 1 {
		t.Fatalf("toolbar slot should replace one filter bar:\n%s", got)
	}
}
