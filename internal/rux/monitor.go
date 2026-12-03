package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/uispec"
)

// The monitor dashboard. The authority samples the pack every 30 seconds and keeps a day of it
// (each host's load, memory and guests; each guest's CPU and memory), counts the agents' turns from
// the threads' result events, and asks Anthropic how much of the Claude subscription is used. (No
// spend: on a subscription the per-turn price is an API estimate, which misleads.) GET
// /api/monitor builds all of it into one rux ui spec (uispec), which the web app and the TUI each
// render their own way.

const (
	monEvery = 30 * time.Second
	monKeep  = int(24 * time.Hour / monEvery)
)

type monSample struct {
	T            int64 // unix ms
	Load         float64
	CPUs         int
	Mem, MemUsed uint64
	Disk, Free   uint64
	Guests       int
	Up           bool
	CPU          float64 // percent of all CPUs, where the host reports it (Proxmox nodes)
}

type monGuestSample struct {
	T   int64
	CPU float64
	Mem int64
}

// monitorHist is the sampled history, by host and by "host/guest".
type monitorHist struct {
	mu     sync.Mutex
	hosts  map[string][]monSample
	guests map[string][]monGuestSample
	nodes  map[string][]monSample // Proxmox nodes, by NodeInfo.Key

	activityAt time.Time
	activity   monActivity
	usageAt    time.Time
	usage      monUsage
	accountsAt time.Time
	accounts   map[string][]string // named model accounts, from rix
}

func (h *monitorHist) record(p authapi.Pack, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.hosts == nil {
		h.hosts, h.guests = map[string][]monSample{}, map[string][]monGuestSample{}
	}
	if h.nodes == nil {
		h.nodes = map[string][]monSample{}
	}
	t := now.UnixMilli()
	for _, a := range p.Authorities {
		h.hosts[a.Name] = keep(append(h.hosts[a.Name], monSample{T: t, Load: a.Host.Load, CPUs: a.Host.CPUs, Mem: a.Host.Mem,
			MemUsed: a.Host.MemUsed, Disk: a.Host.Disk, Free: a.Host.DiskFree, Guests: a.Host.GuestsUsed, Up: a.Status == "up"}))
		for _, g := range a.Guests {
			k := a.Name + "/" + g.Name
			h.guests[k] = keep(append(h.guests[k], monGuestSample{T: t, CPU: g.CPU, Mem: g.MemBytes}))
		}
	}
	for _, n := range p.Nodes {
		disk, used := nodeDisk(n)
		h.nodes[n.Key] = keep(append(h.nodes[n.Key], monSample{T: t, Load: n.Load[0], CPUs: n.CPUs, Mem: n.Mem, MemUsed: n.MemUsed,
			Disk: disk, Free: disk - used, Guests: n.Running(), Up: n.Status != "unreachable", CPU: n.CPU}))
		for _, g := range n.Guests {
			k := "node:" + n.Key + "/" + g.Name
			h.guests[k] = keep(append(h.guests[k], monGuestSample{T: t, CPU: g.CPU, Mem: g.Mem}))
		}
	}
	for k, ns := range h.nodes {
		if len(ns) > 0 && t-ns[len(ns)-1].T > int64(24*time.Hour/time.Millisecond) {
			delete(h.nodes, k)
		}
	}
	// Forget guests that stopped being sampled a day ago.
	for k, gs := range h.guests {
		if len(gs) > 0 && t-gs[len(gs)-1].T > int64(24*time.Hour/time.Millisecond) {
			delete(h.guests, k)
		}
	}
}

func keep[T any](s []T) []T {
	if len(s) > monKeep {
		return append(s[:0:0], s[len(s)-monKeep:]...)
	}
	return s
}

func (s *server) monitorLoop() {
	tick := time.NewTicker(monEvery)
	defer tick.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if p, err := s.packSource().Pack(ctx); err == nil {
			s.mon.record(p, time.Now())
		}
		cancel()
		<-tick.C
	}
}

// ---- activity ----

// monActivity counts the agents' turns (result events).
type monActivity struct {
	Days     [14]int // oldest first, the last is today
	Hours    [24]int // the last 24 hours, oldest first
	Projects map[string]int
	Total    int
}

// activity counts the threads' turns, cached for a minute.
func (s *server) activity(now time.Time) monActivity {
	s.mon.mu.Lock()
	if now.Sub(s.mon.activityAt) < time.Minute {
		sp := s.mon.activity
		s.mon.mu.Unlock()
		return sp
	}
	s.mon.mu.Unlock()
	sp := monActivity{Projects: map[string]int{}}
	s.mu.Lock()
	ts := make([]*thread, 0, len(s.threads))
	for _, t := range s.threads {
		ts = append(ts, t)
	}
	s.mu.Unlock()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	hourStart := now.Truncate(time.Hour)
	for _, t := range ts {
		t.mu.Lock()
		proj := t.meta.Project
		for _, l := range t.events {
			if !bytes.Contains(l, []byte(`"total_cost_usd"`)) {
				continue
			}
			var se struct {
				TS int64 `json:"ts"`
				Ev struct {
					Type string  `json:"type"`
					Cost float64 `json:"total_cost_usd"`
				} `json:"ev"`
			}
			if json.Unmarshal(l, &se) != nil || se.Ev.Type != "result" {
				continue
			}
			at := time.UnixMilli(se.TS).In(now.Location())
			sp.Total++
			sp.Projects[proj]++
			if d := int(today.Sub(time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())).Hours() / 24); d >= 0 && d < len(sp.Days) {
				sp.Days[len(sp.Days)-1-d]++
			}
			if hr := int(hourStart.Sub(at.Truncate(time.Hour)) / time.Hour); hr >= 0 && hr < len(sp.Hours) {
				sp.Hours[len(sp.Hours)-1-hr]++
			}
		}
		t.mu.Unlock()
	}
	s.mon.mu.Lock()
	s.mon.activity, s.mon.activityAt = sp, now
	s.mon.mu.Unlock()
	return sp
}

// ---- the subscription ----

type monWindow struct {
	Name        string
	Utilization float64 // percent
	ResetsAt    time.Time
}

type monUsage struct {
	Windows []monWindow
	Note    string // why there are none
}

const usageURL = "https://api.anthropic.com/api/oauth/usage"

// usage asks Anthropic how much of the Claude subscription's limits are used (what Claude Code's
// /usage shows), cached for a minute. It needs the authority's credential to be a subscription
// (OAuth) token; with an API key there are no such limits.
func (s *server) usage(ctx context.Context, now time.Time) monUsage {
	s.mon.mu.Lock()
	if now.Sub(s.mon.usageAt) < time.Minute {
		u := s.mon.usage
		s.mon.mu.Unlock()
		return u
	}
	s.mon.mu.Unlock()
	u := s.fetchUsage(ctx)
	s.mon.mu.Lock()
	s.mon.usage, s.mon.usageAt = u, now
	s.mon.mu.Unlock()
	return u
}

func (s *server) fetchUsage(ctx context.Context) monUsage {
	vault := s.vaultFor(&threadMeta{})
	s.mu.Lock()
	src := s.vaults[vault]
	s.mu.Unlock()
	if src == nil {
		return monUsage{Note: "no credentials on this authority"}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cred, err := src.Credential(ctx, "monitor", "anthropic", "")
	if err != nil {
		return monUsage{Note: "couldn't read the Anthropic credential: " + err.Error()}
	}
	if cred.Kind != "oauth" {
		return monUsage{Note: "the Anthropic credential is an API key: usage limits apply to Claude subscriptions"}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", cmpOr(os.Getenv("RUX_USAGE_URL"), usageURL), nil)
	if err != nil {
		return monUsage{Note: err.Error()}
	}
	injectCredential(req.Header, "x-api-key", cred)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return monUsage{Note: "couldn't reach Anthropic: " + err.Error()}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct{ Message string }
		}
		json.Unmarshal(data, &e)
		note := fmt.Sprintf("Anthropic didn't share usage (%s)", resp.Status)
		if e.Error.Message != "" {
			note += ": " + e.Error.Message
		}
		if resp.StatusCode == 403 {
			note += ". The token in rix can run models but isn't allowed to read usage; a token from claude login (with the user:profile scope) can"
		}
		return monUsage{Note: note}
	}
	return parseUsage(data)
}

var usageNames = map[string]string{
	"five_hour": "5-hour", "seven_day": "weekly", "seven_day_opus": "weekly · Opus", "seven_day_sonnet": "weekly · Sonnet",
	"seven_day_oauth_apps": "weekly · apps",
}

// parseUsage reads {"five_hour": {"utilization": 23, "resets_at": "..."}, "seven_day": ...}.
func parseUsage(data []byte) monUsage {
	var m map[string]json.RawMessage
	if json.Unmarshal(data, &m) != nil {
		return monUsage{Note: "couldn't read Anthropic's answer"}
	}
	var u monUsage
	for k, raw := range m {
		var w struct {
			Utilization *float64 `json:"utilization"`
			ResetsAt    string   `json:"resets_at"`
		}
		if json.Unmarshal(raw, &w) != nil || w.Utilization == nil {
			continue
		}
		name := usageNames[k]
		if name == "" {
			name = strings.ReplaceAll(k, "_", " ")
		}
		t, _ := time.Parse(time.RFC3339, w.ResetsAt)
		u.Windows = append(u.Windows, monWindow{Name: name, Utilization: *w.Utilization, ResetsAt: t})
	}
	order := map[string]int{"5-hour": 0, "weekly": 1}
	sort.Slice(u.Windows, func(i, j int) bool {
		oi, ok := order[u.Windows[i].Name]
		if !ok {
			oi = 9
		}
		oj, ok := order[u.Windows[j].Name]
		if !ok {
			oj = 9
		}
		return oi < oj || oi == oj && u.Windows[i].Name < u.Windows[j].Name
	})
	if len(u.Windows) == 0 {
		u.Note = "no usage limits reported"
	}
	return u
}

// ---- the dashboard ----

// el is a nested uispec element.
func el(typ string, props map[string]any, kids ...any) map[string]any {
	e := map[string]any{"type": typ}
	if len(props) > 0 {
		e["props"] = props
	}
	var cs []any
	for _, k := range kids {
		if k != nil {
			cs = append(cs, k)
		}
	}
	if len(cs) > 0 {
		e["children"] = cs
	}
	return e
}

type P = map[string]any

func gb(b uint64) string { return fmt.Sprintf("%.0f GB", float64(b)/(1<<30)) }

func until(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := t.Sub(now).Round(time.Minute)
	if d <= 0 {
		return "resets now"
	}
	if d >= 48*time.Hour {
		return "resets " + t.Local().Format("Mon 15:04")
	}
	return "resets in " + strings.TrimSuffix(d.String(), "0s")
}

// series buckets samples into n points over the last span, averaging each bucket; buckets with
// no samples carry the previous value. It returns the labels and one series per f.
func series[T any](samples []T, at func(T) int64, now time.Time, span time.Duration, n int, fs ...func(T) float64) ([]any, [][]any) {
	start := now.Add(-span).UnixMilli()
	step := span.Milliseconds() / int64(n)
	labels := make([]any, n)
	out := make([][]any, len(fs))
	for i := range out {
		out[i] = make([]any, n)
	}
	sums := make([][]float64, len(fs))
	counts := make([]int, n)
	for i := range sums {
		sums[i] = make([]float64, n)
	}
	for _, s := range samples {
		b := int((at(s) - start) / step)
		if b < 0 || b >= n {
			continue
		}
		counts[b]++
		for i, f := range fs {
			sums[i][b] += f(s)
		}
	}
	for b := 0; b < n; b++ {
		labels[b] = time.UnixMilli(start + int64(b)*step).Local().Format("15:04")
		for i := range fs {
			switch {
			case counts[b] > 0:
				out[i][b] = round1(sums[i][b] / float64(counts[b]))
			case b > 0:
				out[i][b] = out[i][b-1]
			default:
				out[i][b] = 0.0
			}
		}
	}
	return labels, out
}

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

// monitorSpec builds the dashboard.
func (s *server) monitorSpec(ctx context.Context, now time.Time, view string) (json.RawMessage, error) {
	p, err := s.packSource().Pack(ctx)
	if err != nil {
		return nil, err
	}
	sp := s.activity(now)
	us := s.usage(ctx, now)
	s.mon.mu.Lock()
	hosts := map[string][]monSample{}
	for k, v := range s.mon.hosts {
		hosts[k] = append([]monSample(nil), v...)
	}
	nodeHist := map[string][]monSample{}
	for k, v := range s.mon.nodes {
		nodeHist[k] = append([]monSample(nil), v...)
	}
	guests := map[string][]monGuestSample{}
	for k, v := range s.mon.guests {
		guests[k] = append([]monGuestSample(nil), v...)
	}
	s.mon.mu.Unlock()

	pnodes := p.Nodes
	if pnodes == nil {
		pnodes = authapi.MergeNodes(p.Authorities)
	}
	onNode := nodeHosted(pnodes) // rox lists Proxmox guests too: they show under their node
	threads := map[string]authapi.ThreadSummary{}
	working, total := 0, 0
	up, guestsRunning := 0, 0
	exposedN, publicN := 0, 0
	for _, a := range p.Authorities {
		if a.Status == "up" {
			up++
		}
		for _, t := range a.Threads {
			threads[t.ID] = t
			if t.Status != "archived" && !t.Archived {
				total++
				if t.Status == "running" || t.Status == "working" {
					working++
				}
			}
		}
		for _, g := range a.Guests {
			if g.Phase == "running" && !onNode[g.Name] {
				guestsRunning++
			}
			for _, e := range g.Exposed {
				exposedN++
				if e.Access == "public" {
					publicN++
				}
			}
		}
	}
	hostsN := len(p.Authorities) + len(pnodes)
	for _, n := range pnodes {
		if n.Status != "unreachable" {
			up++
		}
		for _, g := range n.Guests {
			if g.Rox && g.Status == "running" {
				guestsRunning++
			}
		}
	}
	live := 0
	for _, c := range p.Clients {
		if t, err := time.Parse(time.RFC3339, c.LastSeen); err == nil && now.Sub(t) < 2*time.Minute {
			live++
		}
	}

	// Summary tiles.
	week := 0
	for _, d := range sp.Days[len(sp.Days)-7:] {
		week += d
	}
	hostTile := el("Stat", P{"label": "hosts up", "value": fmt.Sprintf("%d/%d", up, hostsN), "tone": map[bool]string{true: "green", false: "warn"}[up == hostsN]})
	threadTile := el("Stat", P{"label": "threads working", "value": fmt.Sprintf("%d/%d", working, total)})
	turnTile := el("Stat", P{"label": "turns today", "value": sp.Days[len(sp.Days)-1], "sub": fmt.Sprintf("%d this week", week)})
	secondary := []any{
		el("Stat", P{"label": "devices connected", "value": live, "sub": fmt.Sprintf("%d client%s", len(p.Clients), map[bool]string{true: "", false: "s"}[len(p.Clients) == 1])}),
		el("Stat", P{"label": "guests running", "value": guestsRunning}),
		exposedTile(exposedN, publicN),
	}
	tiles := append([]any{hostTile}, secondary...)
	tiles = append(tiles, threadTile, turnTile)
	primary := []any{threadTile, turnTile, hostTile}
	// The fullest disk: when it fills, guests can't start and their disks turn read-only.
	// A Proxmox node's guest storage counts too.
	type disk struct {
		name        string
		size, avail uint64
	}
	var low *disk
	for _, a := range p.Authorities {
		if a.Host.Disk > 0 && (low == nil || a.Host.DiskFree < low.avail) {
			low = &disk{a.Name, a.Host.Disk, a.Host.DiskFree}
		}
	}
	for _, n := range pnodes {
		if size, used := nodeDisk(n); size > 0 && (low == nil || size-used < low.avail) {
			low = &disk{n.Name, size, size - used}
		}
	}
	if low != nil {
		sub := fmt.Sprintf("of %s", gb(low.size))
		if hostsN > 1 {
			sub += " on " + low.name
		}
		tile := el("Stat", P{"label": "disk free", "value": gb(low.avail), "sub": sub, "tone": diskTone(low.size, low.avail)})
		tiles = append(tiles, tile)
		primary = append(primary, tile)
	}
	if len(us.Windows) > 0 {
		w := us.Windows[0]
		tone := "green"
		if w.Utilization >= 90 {
			tone = "error"
		} else if w.Utilization >= 70 {
			tone = "warn"
		}
		tile := el("Stat", P{"label": "subscription · " + w.Name, "value": fmt.Sprintf("%.0f%%", w.Utilization), "tone": tone, "sub": until(w.ResetsAt, now)})
		tiles = append(tiles, tile)
		secondary = append(secondary, tile)
	}

	// The subscription.
	var subKids []any
	for _, w := range us.Windows {
		subKids = append(subKids, el("Meter", P{"label": w.Name, "value": w.Utilization, "max": 100, "sub": until(w.ResetsAt, now)}))
	}
	if len(subKids) == 0 {
		subKids = append(subKids, el("Text", P{"text": cmpOr(us.Note, "no usage reported"), "tone": "muted"}))
	}
	subscription := el("Card", P{"title": "Claude subscription", "subtitle": "how much of your plan's limits is used"}, el("Stack", P{"gap": 3}, subKids...))

	// Spend.
	var dayLabels, dayData []any
	for i := range sp.Days {
		d := now.AddDate(0, 0, i-len(sp.Days)+1)
		dayLabels = append(dayLabels, d.Format("Mon 2"))
		dayData = append(dayData, sp.Days[i])
	}
	type pc struct {
		name string
		v    int
	}
	var pcs []pc
	for k, v := range sp.Projects {
		pcs = append(pcs, pc{cmpOr(s.projectName(k), "scratch"), v})
	}
	sort.Slice(pcs, func(i, j int) bool { return pcs[i].v > pcs[j].v })
	if len(pcs) > 8 {
		pcs = pcs[:8]
	}
	var pLabels, pData []any
	for _, x := range pcs {
		pLabels, pData = append(pLabels, x.name), append(pData, x.v)
	}
	activityKids := []any{
		el("Chart", P{"kind": "bar", "labels": dayLabels, "series": []any{P{"name": "turns", "data": dayData}}, "height": 150, "yLabel": "agent turns per day, last two weeks"}),
	}
	if len(pcs) > 0 {
		activityKids = append(activityKids, el("Chart", P{"kind": "bar", "labels": pLabels, "series": []any{P{"name": "by project", "data": pData}}, "height": 130, "yLabel": "turns by project, all time"}))
	}
	activity := el("Card", P{"title": "Activity", "subtitle": fmt.Sprintf("%d agent turns in all", sp.Total)}, el("Stack", P{"gap": 3}, activityKids...))

	// Connections: devices → hosts → guests.
	var nodes, edges []any
	for _, c := range p.Clients {
		st, sub := "idle", c.Kind
		if t, err := time.Parse(time.RFC3339, c.LastSeen); err == nil {
			if now.Sub(t) < 2*time.Minute {
				st = "running"
			}
			sub += " · seen " + strings.TrimSuffix(now.Sub(t).Round(time.Second).String(), "0s") + " ago"
		}
		id := "c:" + c.ID
		nodes = append(nodes, P{"id": id, "label": cmpOr(c.Device, "unknown"), "sub": sub, "status": st, "col": 0})
		edges = append(edges, P{"from": id, "to": "h:" + c.Authority, "live": st == "running"})
	}
	for _, a := range p.Authorities {
		st := "running"
		if a.Status != "up" {
			st = "failed"
		}
		sub := a.Host.OS
		if a.Name == p.Leader {
			sub = "leader · " + sub
		}
		nodes = append(nodes, P{"id": "h:" + a.Name, "label": a.Name, "sub": sub, "status": st, "col": 1, "anchor": "host:" + a.Name})
		for _, g := range a.Guests {
			if onNode[g.Name] {
				continue
			}
			gst := map[string]string{"running": "running", "stopped": "idle", "starting": "waiting"}[g.Phase]
			sub := g.Phase
			if t, ok := threads[g.Thread]; ok {
				sub = clipText(cmpOr(t.Title, t.ID), 40)
			}
			if n := len(g.Agents); n > 0 {
				sub += fmt.Sprintf(" +%d", n)
			}
			id := "g:" + a.Name + "/" + g.Name
			nodes = append(nodes, P{"id": id, "label": g.Name, "sub": sub, "status": gst, "col": 2})
			edges = append(edges, P{"from": "h:" + a.Name, "to": id, "live": g.Phase == "running", "dashed": g.Phase != "running"})
		}
	}
	// Proxmox nodes are hosts of their own, reached through the authorities in Via, with their
	// guests (and the threads using them) under them rather than under those authorities.
	for _, n := range pnodes {
		gn, ge := nodeGraph(n, threads)
		nodes, edges = append(nodes, gn...), append(edges, ge...)
	}
	connections := el("Card", P{"title": "Connections", "subtitle": "your devices, the hosts they reach, and each host's guests · tap a host for its card"}, el("Graph", P{"nodes": nodes, "edges": edges}))

	// A card per host, with the last six hours.
	var hostCards []any
	for _, a := range p.Authorities {
		hs := hosts[a.Name]
		labels, data := series(hs, func(x monSample) int64 { return x.T }, now, 6*time.Hour, 72,
			func(x monSample) float64 { return 100 * x.Load / float64(max(x.CPUs, 1)) },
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
		title := a.Name
		if a.Name == p.Leader {
			title += " ★"
		}
		upFor := ""
		if t, err := time.Parse(time.RFC3339, a.Started); err == nil {
			upFor = " · up " + monUptime(now.Sub(t))
		}
		kids := []any{
			el("Chart", P{"kind": "area", "labels": labels, "series": []any{P{"name": "CPU %", "data": data[0]}, P{"name": "memory %", "data": data[1]}, P{"name": "disk %", "data": data[2]}}, "max": 100, "height": 120, "yUnit": "%"}),
			diskMeter(a.Host),
			el("Meter", P{"label": "guest slots", "value": a.Host.GuestsUsed, "max": max(a.Host.GuestsMax, 1), "sub": fmt.Sprintf("%d of %d used", a.Host.GuestsUsed, a.Host.GuestsMax)}),
		}
		// What it can run: the guest types placement matches against a project's zone.
		canRun := []any{el("Text", P{"text": "can run", "tone": "muted"})}
		for _, c := range a.Host.Caps {
			tone := "muted"
			if c == "host" { // unsandboxed: worth a second look
				tone = "warn"
			}
			canRun = append(canRun, el("Badge", P{"text": c, "tone": tone}))
		}
		if len(a.Host.Caps) == 0 {
			canRun = append(canRun, el("Text", P{"text": map[bool]string{true: "checking…", false: a.Status}[a.Status == "up"], "tone": "faint"}))
		}
		kids = append(kids, el("Stack", P{"direction": "horizontal", "gap": 1, "wrap": true, "align": "center"}, canRun...))
		if row := updateRow(a.Host.Update, now); row != nil {
			kids = append(kids, row)
		}
		if len(hs) < 3 {
			kids = append(kids, el("Text", P{"text": "graphs fill in as samples arrive (every 30s)", "tone": "faint"}))
		}
		tone := ""
		if a.Status != "up" {
			tone = "error"
		}
		hostCards = append(hostCards, el("Card", P{"title": title, "subtitle": fmt.Sprintf("%s · %d CPUs · %s%s", cmpOr(a.Host.OS, "?"), a.Host.CPUs, gb(a.Host.Mem), upFor), "tone": tone, "anchor": "host:" + a.Name},
			el("Stack", P{"gap": 2}, kids...)))
	}

	for _, n := range pnodes {
		hostCards = append(hostCards, nodeCard(n, nodeHist[n.Key], threads, now))
	}
	// A Proxmox guest's figures come from its node; rox ls has none for it.
	type placed struct {
		node string
		g    authapi.NodeGuest
	}
	nodeGuest := map[string]placed{}
	for _, n := range pnodes {
		for _, g := range n.Guests {
			if g.Rox {
				nodeGuest[g.Name] = placed{n.Name, g}
			}
		}
	}
	// Guests: a table, and their CPU over the last two hours.
	var rows, exposures []any
	var gSeries []any
	var gLabels []any
	for _, a := range p.Authorities {
		for _, g := range a.Guests {
			host, histKey := a.Name, a.Name+"/"+g.Name
			if ng, ok := nodeGuest[g.Name]; ok {
				host, histKey = ng.node+" via "+a.Name, "node:"+nodeKeyOf(pnodes, ng.node)+"/"+g.Name
				g.CPU, g.MemBytes, g.MemLimit = ng.g.CPU, ng.g.Mem, ng.g.MaxMem
				g.Phase = cmpOr(ng.g.Status, g.Phase)
			}
			mem := "-"
			if g.MemBytes > 0 {
				mem = humanMem(g.MemBytes)
				if g.MemLimit > 0 {
					mem += " / " + humanMem(g.MemLimit)
				}
			}
			thread := "-"
			if t, ok := threads[g.Thread]; ok {
				thread = clipText(cmpOr(t.Title, t.ID), 50)
			}
			if n := len(g.Agents); n > 0 {
				// A task's agents share it (#53 phase 3): CPU, memory and disk are theirs together.
				thread += fmt.Sprintf(" · shared by %d agent", n) + map[bool]string{true: "s"}[n > 1]
			}
			var ports []string
			for _, e := range g.Exposed {
				ports = append(ports, e.Access+" "+e.Ports())
				exposures = append(exposures, P{"host": a.Name, "guest": g.Name, "ports": e.Ports(), "access": e.Access, "url": e.URL})
			}
			rows = append(rows, P{"host": host, "guest": g.Name, "phase": g.Phase, "backend": cmpOr(g.Backend, "-"), "cpu": fmt.Sprintf("%.0f%%", g.CPU), "mem": mem,
				"exposed": cmpOr(strings.Join(ports, ", "), "-"), "thread": thread})
			if g.Phase == "running" && len(gSeries) < 6 {
				l, d := series(guests[histKey], func(x monGuestSample) int64 { return x.T }, now, 2*time.Hour, 48, func(x monGuestSample) float64 { return x.CPU })
				gLabels = l
				gSeries = append(gSeries, P{"name": g.Name, "data": d[0]})
			}
		}
	}
	var guestKids []any
	if len(rows) == 0 {
		guestKids = append(guestKids, el("Text", P{"text": "no guests", "tone": "muted"}))
	} else {
		guestKids = append(guestKids, el("Table", P{"columns": []any{"host", "guest", "phase", "backend",
			P{"key": "cpu", "label": "CPU", "align": "right"}, P{"key": "mem", "label": "memory", "align": "right"}, "exposed", "thread"}, "rows": rows}))
	}
	if len(gSeries) > 0 {
		guestKids = append(guestKids, el("Chart", P{"kind": "line", "labels": gLabels, "series": gSeries, "height": 120, "yUnit": "%", "yLabel": "CPU of the running guests, last two hours"}))
	}
	guestCard := el("Card", P{"title": "Guests", "subtitle": fmt.Sprintf("%d running", guestsRunning)}, el("Stack", P{"gap": 3}, guestKids...))

	// Ports the hosts' Tailscale serves from guests: rox serve keeps them on the tailnet, rox funnel makes them public.
	var exposureKids []any
	if len(exposures) == 0 {
		exposureKids = append(exposureKids, el("Text", P{"text": "no guest ports are served or funneled. rox serve add NAME PORT puts one on the tailnet", "tone": "muted"}))
	} else {
		exposureKids = append(exposureKids, el("Table", P{"columns": []any{"host", "guest", P{"key": "ports", "label": "guest:https"}, "access", "url"}, "rows": exposures}))
	}
	exposureCard := el("Card", P{"title": "Tailscale", "subtitle": "guest ports the hosts serve to the tailnet (rox serve) or the internet (rox funnel)"}, el("Stack", P{"gap": 2}, exposureKids...))

	var all []authapi.ThreadSummary
	for _, t := range threads {
		all = append(all, t)
	}
	accountsCard := s.accountsCard(all, s.monAccounts(now)) // nil, so left out, until named accounts exist
	hostGrid := el("Grid", P{"columns": 2, "minWidth": 360}, hostCards...)
	overview := []any{
		el("Grid", P{"columns": len(tiles), "minWidth": 140}, tiles...),
		el("Grid", P{"columns": 2, "minWidth": 360}, subscription, activity),
		accountsCard,
	}
	var projectRank []any
	for _, project := range pcs {
		projectRank = append(projectRank, el("Meter", P{"label": fmt.Sprintf("%s · %d", project.name, project.v), "value": project.v, "max": pcs[0].v}))
	}
	if len(projectRank) == 0 {
		projectRank = append(projectRank, el("Text", P{"text": "No project turns yet", "tone": "muted"}))
	}
	trend := el("Card", P{"title": "Agent turns per day", "subtitle": "Last 14 days", "anchor": "monitor:daily"},
		el("Chart", P{"kind": "bar", "labels": dayLabels, "series": []any{P{"name": "turns", "data": dayData}}, "height": 212}))
	ranking := el("Card", P{"title": "Turns by project", "subtitle": "All time", "anchor": "monitor:ranking"}, el("Stack", P{"gap": 3}, projectRank...))
	var cards []any
	switch view {
	case "overview":
		cards = []any{
			el("Grid", P{"columns": len(primary), "minWidth": 140}, primary...),
			el("Grid", P{"columns": 2, "minWidth": 360}, trend, ranking),
			accountsCard,
			el("Grid", P{"columns": len(secondary), "minWidth": 140}, secondary...),
			subscription,
		}
	case "hosts":
		cards = []any{hostGrid, guestCard}
	case "network":
		cards = []any{connections, exposureCard}
	default:
		cards = append(overview, connections, hostGrid, guestCard, exposureCard)
	}
	raw, _ := json.Marshal(el("Stack", P{"gap": 4}, cards...))
	return uispec.Normalize(raw)
}

// diskMeter is a host's disk: how full, and how much is free.
func diskMeter(h authapi.HostInfo) any {
	if h.Disk == 0 {
		return nil
	}
	sub := gb(h.DiskFree) + " free of " + gb(h.Disk)
	switch {
	case authapi.DiskLevel(h.Disk, h.DiskFree) == authapi.DiskCritical:
		sub += " · nearly full: new guests and threads are refused"
	case diskTone(h.Disk, h.DiskFree) == "error":
		sub += " · nearly full: guests can't start"
	case diskTone(h.Disk, h.DiskFree) == "warn":
		sub += " · getting full"
	}
	return el("Meter", P{"label": "disk", "value": h.Disk - h.DiskFree, "max": h.Disk, "sub": sub})
}

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

func humanMem(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n>>10)
}

// monUptime is d as "3d 4h", "5h 12m" or "40m".
func monUptime(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dm", int(d.Minutes()))
}

// handleMonitor is GET /api/monitor: {"at", "spec"}, the dashboard as a rux ui spec.
func (s *server) handleMonitor(w http.ResponseWriter, r *http.Request) {
	spec, err := s.monitorSpec(r.Context(), time.Now(), r.URL.Query().Get("view"))
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	writeJSONResp(w, 200, map[string]any{"at": time.Now().UnixMilli(), "spec": spec})
}

// exposedTile counts the guest ports served or funneled, and warns when any is public.
func exposedTile(n, public int) map[string]any {
	p := P{"label": "ports exposed", "value": n, "sub": "rox serve, rox funnel"}
	switch {
	case public > 0:
		p["sub"], p["tone"] = fmt.Sprintf("%d public", public), "warn"
	case n > 0:
		p["sub"] = "all tailnet-only"
	}
	return el("Stat", p)
}
