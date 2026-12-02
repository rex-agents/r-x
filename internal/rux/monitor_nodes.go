package rux

import (
	"fmt"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The monitor's Proxmox nodes (nodes.go): a host in Connections with its guests under it, and a
// host card like an authority's.

// nodeDisk is the node's guest storage, or its root disk when the storage can't be read.
func nodeDisk(n authapi.NodeInfo) (size, used uint64) {
	if n.Disk > 0 {
		return n.Disk, n.DiskUsed
	}
	return n.RootFS, n.RootFSUsed
}

func nodeKeyOf(nodes []authapi.NodeInfo, name string) string {
	for _, n := range nodes {
		if n.Name == name {
			return n.Key
		}
	}
	return ""
}

// nodeVia says how the pack reaches the node: "via friday, jarvis", and who can't.
func nodeVia(n authapi.NodeInfo) string {
	var parts []string
	if len(n.Via) > 0 {
		parts = append(parts, "via "+strings.Join(n.Via, ", "))
	}
	if len(n.Down) > 0 {
		parts = append(parts, "unreachable from "+strings.Join(n.Down, ", "))
	}
	return strings.Join(parts, " · ")
}

func nodeStatusDot(n authapi.NodeInfo) string {
	switch n.Status {
	case "up":
		return "running"
	case "partial":
		return "waiting"
	}
	return "failed"
}

// nodeGraph is the node and its guests for Connections. Rox's guests are listed one by one,
// with the thread using each; the rest are one "other guests" box.
func nodeGraph(n authapi.NodeInfo, threads map[string]authapi.ThreadSummary) (nodes, edges []any) {
	id := "n:" + n.Key
	nodes = append(nodes, P{"id": id, "label": n.Name, "sub": strings.TrimSuffix("proxmox · "+nodeVia(n), " · "), "status": nodeStatusDot(n), "col": 1, "badge": "PVE", "anchor": "node:" + n.Key})
	var others []string
	for _, g := range sortedNodeGuests(n.Guests) {
		if !g.Rox {
			others = append(others, g.Name)
			continue
		}
		sub := g.Status
		if t, ok := threads[g.Thread]; ok {
			sub = clipText(cmpOr(t.Title, t.ID), 40)
		} else if g.Thread == "" {
			sub += " · no thread"
		}
		gid := id + "/" + g.Name
		nodes = append(nodes, P{"id": gid, "label": g.Name, "sub": sub, "status": map[string]string{"running": "running", "stopped": "idle", "paused": "waiting"}[g.Status], "col": 2})
		edges = append(edges, P{"from": id, "to": gid, "live": g.Status == "running", "dashed": g.Status != "running"})
	}
	if len(others) > 0 {
		gid := id + "/+others"
		nodes = append(nodes, P{"id": gid, "label": otherGuests(len(others)), "sub": clipText(strings.Join(others, ", "), 40), "status": "idle", "col": 2})
		edges = append(edges, P{"from": id, "to": gid, "dashed": true})
	}
	return nodes, edges
}

func otherGuests(n int) string {
	if n == 1 {
		return "1 other guest"
	}
	return fmt.Sprintf("%d other guests", n)
}

// nodeCard is the node's host card: what it is and who reaches it, the last six hours, its CPU,
// memory, storage and root disk, its guests with their threads, and what can run there.
func nodeCard(n authapi.NodeInfo, hist []monSample, threads map[string]authapi.ThreadSummary, now time.Time) any {
	sub := []string{"Proxmox VE"}
	if n.Version != "" {
		sub[0] += " " + n.Version
	}
	if n.CPUs > 0 {
		sub = append(sub, fmt.Sprintf("%d CPUs", n.CPUs))
	}
	if n.Mem > 0 {
		sub = append(sub, gb(n.Mem))
	}
	if n.Uptime > 0 {
		sub = append(sub, "up "+monUptime(time.Duration(n.Uptime)*time.Second))
	}
	head := []any{el("Badge", P{"text": "proxmox node", "tone": map[string]string{"up": "green", "partial": "warn"}[n.Status]})}
	if v := nodeVia(n); v != "" {
		head = append(head, el("Text", P{"text": v, "tone": "muted"}))
	}
	kids := []any{el("Stack", P{"direction": "horizontal", "gap": 1, "wrap": true, "align": "center"}, head...)}
	tone := ""
	switch n.Status {
	case "unreachable":
		tone = "error"
		kids = append(kids, el("Text", P{"text": "unreachable: " + cmpOr(n.Error, "no answer"), "tone": "error"}))
	case "partial":
		tone = "warn"
	}
	if n.Status != "unreachable" || len(hist) > 0 {
		labels, data := series(hist, func(x monSample) int64 { return x.T }, now, 6*time.Hour, 72,
			func(x monSample) float64 { return x.CPU },
			func(x monSample) float64 {
				if x.Mem == 0 {
					return 0
				}
				return 100 * float64(x.MemUsed) / float64(x.Mem)
			},
			func(x monSample) float64 {
				if x.Disk == 0 {
					return 0
				}
				return 100 * float64(x.Disk-x.Free) / float64(x.Disk)
			})
		kids = append(kids, el("Chart", P{"kind": "area", "labels": labels, "series": []any{P{"name": "CPU %", "data": data[0]}, P{"name": "memory %", "data": data[1]}, P{"name": "disk %", "data": data[2]}}, "max": 100, "height": 120, "yUnit": "%"}))
	}
	if n.CPUs > 0 {
		kids = append(kids, el("Meter", P{"label": "CPU", "value": n.CPU, "max": 100,
			"sub": fmt.Sprintf("%.0f%% of %d CPUs · load %.2f %.2f %.2f", n.CPU, n.CPUs, n.Load[0], n.Load[1], n.Load[2])}))
	}
	if n.Mem > 0 {
		s := gb(n.MemUsed) + " used of " + gb(n.Mem)
		if n.Swap > 0 {
			s += fmt.Sprintf(" · swap %s of %s", gb(n.SwapUsed), gb(n.Swap))
		}
		kids = append(kids, el("Meter", P{"label": "memory", "value": n.MemUsed, "max": n.Mem, "sub": s}))
	}
	if n.Disk > 0 {
		label := "storage " + n.Storage
		if n.StorageType != "" {
			label += " (" + n.StorageType + ")"
		}
		s := gb(n.Disk-n.DiskUsed) + " free of " + gb(n.Disk)
		switch diskTone(n.Disk, n.Disk-n.DiskUsed) {
		case "error":
			s += " · nearly full: guests can't start"
		case "warn":
			s += " · getting full"
		}
		kids = append(kids, el("Meter", P{"label": label, "value": n.DiskUsed, "max": n.Disk, "sub": s}))
	}
	if n.RootFS > 0 {
		kids = append(kids, el("Meter", P{"label": "root disk", "value": n.RootFSUsed, "max": n.RootFS, "sub": gb(n.RootFS-n.RootFSUsed) + " free of " + gb(n.RootFS)}))
	}
	running := n.Running()
	if len(n.Guests) > 0 || n.Status != "unreachable" {
		kids = append(kids, el("Meter", P{"label": "guests running", "value": running, "max": max(len(n.Guests), 1),
			"sub": fmt.Sprintf("%d running · %d stopped", running, len(n.Guests)-running)}))
	}
	var rows []any
	var others []string
	for _, g := range sortedNodeGuests(n.Guests) {
		if !g.Rox {
			others = append(others, g.Name)
			continue
		}
		thread := "-"
		if t, ok := threads[g.Thread]; ok {
			thread = clipText(cmpOr(t.Title, t.ID), 40)
		} else if g.Thread != "" {
			thread = g.Thread
		}
		mem := "-"
		if g.Mem > 0 {
			mem = humanMem(g.Mem)
			if g.MaxMem > 0 {
				mem += " / " + humanMem(g.MaxMem)
			}
		}
		rows = append(rows, P{"vmid": g.VMID, "guest": g.Name, "type": map[string]string{"lxc": "LXC", "qemu": "VM"}[g.Type], "status": g.Status,
			"cpu": fmt.Sprintf("%.0f%%", g.CPU), "mem": mem, "thread": thread, "via": cmpOr(g.Authority, "-")})
	}
	if len(rows) > 0 {
		kids = append(kids, el("Table", P{"columns": []any{P{"key": "vmid", "label": "ID", "align": "right", "mono": true}, "guest", "type", "status",
			P{"key": "cpu", "label": "CPU", "align": "right"}, P{"key": "mem", "label": "memory", "align": "right"}, "thread", "via"}, "rows": rows}))
	}
	if len(others) > 0 {
		kids = append(kids, el("Text", P{"text": fmt.Sprintf("%s rox didn't make: %s", otherGuests(len(others)), strings.Join(others, ", ")), "tone": "muted"}))
	}
	canRun := []any{el("Text", P{"text": "can run", "tone": "muted"})}
	for _, c := range n.Caps {
		canRun = append(canRun, el("Badge", P{"text": c, "tone": "muted"}))
	}
	if len(n.Caps) == 0 {
		canRun = append(canRun, el("Text", P{"text": "nothing yet: set proxmox.template or vm_template, and run Tailscale", "tone": "faint"}))
	}
	kids = append(kids, el("Stack", P{"direction": "horizontal", "gap": 1, "wrap": true, "align": "center"}, canRun...))
	if len(n.Missing) > 0 {
		kids = append(kids, el("Text", P{"text": "the API token can't read " + strings.Join(n.Missing, "; ") + ". See docs/rox/proxmox.md for the role it needs", "tone": "warn"}))
	}
	if t, err := time.Parse(time.RFC3339, n.Checked); err == nil {
		kids = append(kids, el("Text", P{"text": "read " + strings.TrimSuffix(now.Sub(t).Round(time.Second).String(), "0s") + " ago, every 10s", "tone": "faint"}))
	}
	return el("Card", P{"title": n.Name, "subtitle": strings.Join(sub, " · "), "tone": tone, "anchor": "node:" + n.Key}, el("Stack", P{"gap": 2}, kids...))
}
