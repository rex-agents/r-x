package termui

// The default workspaces: today's fixed TUI screens rebuilt from catalog blocks. They are valid
// /next documents (the web app renders them too), used when the authority has no workspace yet.

import (
	"encoding/json"

	"github.com/rex-agents/r-x/internal/rux/wsspec"
)

// DefaultDoc is the document tui-next starts from when the authority has none.
const DefaultDoc = `{
  "summary": "The classic TUI's screens as workspaces: today's threads, the lead, projects, the agent tree, the monitor and settings.",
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
      "name": "Lead",
      "layout": {"split": "row", "sizes": [70, 30], "children": ["lead", "fleet"]},
      "panels": {
        "lead": {"title": "Lead", "icon": "crown", "spec": {"root": "l", "elements": {"l": {"type": "AgentSession", "props": {"agent": "lead", "widgets": true}}}}},
        "fleet": {"title": "Fleet", "icon": "activity", "spec": {"root": "f", "elements": {"f": {"type": "Fleet", "props": {}}}}}
      }
    },
    {
      "name": "Projects",
      "layout": {"split": "row", "sizes": [25, 30, 45], "children": ["projects", "threads", "chat"]},
      "panels": {
        "projects": {"title": "Projects", "icon": "folder", "spec": {"root": "p", "elements": {"p": {"type": "Projects", "props": {}}}}},
        "threads": {"title": "Threads", "icon": "threads", "spec": {"root": "t", "elements": {"t": {"type": "ThreadList", "props": {"filter": "active", "project": {"$state": "/selection/project"}}}}}},
        "chat": {"title": "Chat", "icon": "chat", "spec": {"root": "c", "elements": {"c": {"type": "Chat", "props": {}}}}}
      }
    },
    {
      "name": "Tree",
      "layout": {"split": "row", "sizes": [35, 65], "children": ["tree", "chat"]},
      "panels": {
        "tree": {"title": "Agents", "icon": "tree", "spec": {"root": "t", "elements": {"t": {"type": "ThreadTree", "props": {}}}}},
        "chat": {"title": "Chat", "icon": "chat", "spec": {"root": "c", "elements": {"c": {"type": "Chat", "props": {}}}}}
      }
    },
    {
      "name": "Monitor",
      "layout": {"split": "row", "sizes": [40, 60], "children": ["host", {"tabs": ["pulse", "activity", "load", "spend"]}]},
      "panels": {
        "host": {"title": "Host", "icon": "server", "spec": {"root": "h", "elements": {"h": {"type": "HostMonitor", "props": {"showGuests": true}}}}},
        "pulse": {"title": "Pulse", "icon": "activity", "spec": {"root": "p", "elements": {"p": {"type": "Pulse", "props": {}}}}},
        "activity": {"title": "Activity", "icon": "activity", "spec": {"root": "s", "elements": {
          "s": {"type": "Stack", "props": {"gap": 2}, "children": ["a", "b"]},
          "a": {"type": "ActivityChart", "props": {"range": "14d", "kind": "bar"}},
          "b": {"type": "ProjectActivity", "props": {}}}}},
        "load": {"title": "Load", "icon": "server", "spec": {"root": "l", "elements": {"l": {"type": "HostCharts", "props": {}}}}},
        "spend": {"title": "Spend", "icon": "dollar", "spec": {"root": "s", "elements": {
          "s": {"type": "Stack", "props": {"gap": 2}, "children": ["u", "x"]},
          "u": {"type": "Usage", "props": {}},
          "x": {"type": "SubscriptionUsage", "props": {}}}}}
      }
    },
    {
      "name": "Settings",
      "layout": {"split": "row", "sizes": [50, 50], "children": ["theme", "history"]},
      "panels": {
        "theme": {"title": "Theme", "icon": "palette", "spec": {"root": "t", "elements": {"t": {"type": "ThemeStudio", "props": {}}}}},
        "history": {"title": "Versions", "icon": "history", "spec": {"root": "h", "elements": {"h": {"type": "WorkspaceHistory", "props": {}}}}}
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
