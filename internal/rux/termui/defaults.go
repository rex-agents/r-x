package termui

// The default workspaces: today's fixed TUI screens rebuilt from catalog blocks. They are valid
// /next documents (the web app renders them too), used when the authority has no workspace yet.

import (
	"encoding/json"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// DefaultDoc is the document tui-next starts from when the authority has none.
const DefaultDoc = `{
  "summary": "Today: your threads beside the conversation, the way the classic TUI shows them.",
  "workspaces": [
    {
      "name": "Today",
      "layout": "today",
      "panels": {
        "today": {
          "title": "Today", "icon": "home",
          "spec": {
            "root": "split",
            "elements": {
              "split": {"type": "SplitView", "props": {"label": "Today"}, "children": ["side", "main", "info"]},
              "side": {"type": "SplitPane", "props": {"role": "sidebar", "title": "Threads", "width": 280}, "children": ["list"]},
              "list": {"type": "ThreadList", "props": {"filter": "active"}},
              "main": {"type": "SplitPane", "props": {"role": "content"}, "children": ["chat"]},
              "chat": {"type": "Chat", "props": {}},
              "info": {"type": "SplitPane", "props": {"role": "inspector", "title": "Thread", "width": 260}, "children": ["details"]},
              "details": {"type": "ThreadInfo", "props": {}}
            }
          }
        }
      }
    },
    {
      "name": "Tree",
      "layout": {"split": "row", "sizes": [35, 65], "children": ["tree", "chat"]},
      "panels": {
        "tree": {"title": "Agents", "icon": "tree", "spec": {"root": "t", "elements": {"t": {"type": "ThreadTree", "props": {}}}}},
        "chat": {"title": "Chat", "icon": "chat", "spec": {"root": "c", "elements": {"c": {"type": "Chat", "props": {}}}}}
      }
    }
  ]
}`

// Default is DefaultDoc decoded.
func Default() wsspec.Doc {
	var d wsspec.Doc
	if err := json.Unmarshal([]byte(DefaultDoc), &d); err != nil {
		panic("termui: bad default workspace: " + err.Error())
	}
	return d
}
