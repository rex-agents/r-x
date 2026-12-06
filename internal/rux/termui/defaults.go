package termui

// The default workspaces: the old classic TUI's screens rebuilt from catalog blocks and data sources
// (defaults.json). They are valid /next documents (the web app renders them too), used when the
// authority has no workspace yet. The live views (the fleet, the host, pulse, activity, spend,
// the agent tree) are data sources drawn with plain blocks and Graph: the presets the old fixed
// blocks became (web/src/data/presets.ts), expanded once with wsdata.ExpandLegacy.

import (
	_ "embed"
	"encoding/json"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// DefaultDoc is the document the terminal UI starts from when the authority has none.
//
//go:embed defaults.json
var DefaultDoc string

// Default is DefaultDoc decoded.
func Default() wsspec.Doc {
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(DefaultDoc), &d); err != nil {
		panic("termui: bad default workspace: " + err.Error())
	}
	return d
}
