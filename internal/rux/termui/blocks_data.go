package termui

// The data views (web/src/render/catalogData.ts, web/src/blocks/data.tsx): Table, Kanban,
// DiffView, LogStream, HealthPanel, ProcessMonitor and SourcesPanel, drawn by the terminal kit
// (termui/kit, the TUIKit.dc.html twins: Table 09, Kanban 13, Diff 07, Log stream 11, Process
// monitor 15, Sources 26, the lead chat's health panel) with the same rules as the web's
// dataModel.ts: lead and manager threads are agents, not jobs; statuses are ThreadStatus; a board
// by status has lanes working, waiting, failed (only when any), idle, done.
//
// The kit imports this package (for Theme and the signals), so this package can't import it:
// the blocks build plain Kit* values and the kit draws them through the KitPainter it installs
// from its init (kit/termui.go). A binary that links the kit (tuinext, and so rux) always has
// it; without it (a bare termui test) the blocks draw a plain fallback.

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// ---- What the kit draws (kit/termui.go converts these to the kit's own types) ----

// KitColumn is a table column: its header, its width (0: what's left), right-aligned.
type KitColumn struct {
	Title string
	Width int
	Right bool
}

// KitCell is a table cell: text in a tone, or a status (its glyph and the text in its tone).
type KitCell struct{ Text, Tone, Status string }

// KitTable is kit.Table.
type KitTable struct {
	Columns         []KitColumn
	Rows            [][]KitCell
	Cursor          int // -1: none
	HeadSel         bool
	Footer, FooterR string
	Indent          int
}

// KitCard and KitLane are a Kanban's cards and lanes.
type KitCard struct{ Status, Title, Sub string }
type KitLane struct {
	Status, Title string
	Cards         []KitCard
}

// KitKanban is kit.Kanban, with the focused card ([lane, card]; Cursor[0] -1: none).
type KitKanban struct {
	Lanes  []KitLane
	Rows   int
	Hints  []string
	Cursor [2]int
}

// KitDiffLine is a line of one side of a diff.
type KitDiffLine struct {
	N, Text string
	Changed bool
}

// KitDiff is kit.Diff (side by side), or one column with +/− when Unified.
type KitDiff struct {
	Path, Summary, Left, Right string
	L, R                       []KitDiffLine
	Unified                    []KitUnifiedLine
	Hints                      []string
}

// KitUnifiedLine is a line of a unified diff: its number and sign ("+", "-", " ", "@" a hunk head).
type KitUnifiedLine struct{ N, Sign, Text string }

// KitLogLine is a log line; Step ("ok", "fail", "run") marks a run's step.
type KitLogLine struct {
	Time, Level, Source, Text, Meta, Step string
	Agent                                 bool
}

// KitLogs is kit.Logs, or a run's steps when Run.
type KitLogs struct {
	Filters   []string
	Following bool
	Lines     []KitLogLine
	Run       bool
}

// KitTop is kit.Top: the host's meters, a summary and the agents' table.
type KitTop struct {
	CPU, Mem float64
	Summary  string
	Table    KitTable
	Hints    []string
}

// KitSource is a folder or service with its state.
type KitSource struct {
	Name    string
	Service bool
	State   string
	Tone    string
}

// KitSources is kit.Sources.
type KitSources struct {
	Title string
	Items []KitSource
	NameW int
	Hints []string
}

// KitBar is a labelled bar, or a sparkline when Spark is set.
type KitBar struct {
	Label string
	Frac  float64
	Value string
	Tone  string
	Spark []float64
}

// KitBars is kit.Bars.
type KitBars struct {
	Title, Right string
	Bars         []KitBar
	LabelW, BarW int
	Gap          int
}

// KitStat is a number in the health line.
type KitStat struct{ Label, Value, Tone, Sub string }

// KitHealth is the lead chat's health panel: a line of numbers, meters, threads by project.
type KitHealth struct {
	Title    string
	Stats    []KitStat
	Meters   []KitBar
	Projects []KitBar
}

// KitHeatmap is kit.Heatmap.
type KitHeatmap struct {
	Title, Range string
	Rows         []string
	Values       [][]float64
	Summary      string
}

// KitStep is a row of a progress list.
type KitStep struct {
	Label string
	Frac  float64
	State string
	Tone  string
}

// KitProgress is kit.Progress: several bars finishing.
type KitProgress struct {
	Title  string
	Steps  []KitStep
	LabelW int
	BarW   int
	Footer string
}

// KitPainter draws the Kit* values in a theme, each exactly w wide.
type KitPainter interface {
	Table(t Theme, x KitTable, w int) []string
	Kanban(t Theme, x KitKanban, w int) []string
	Diff(t Theme, x KitDiff, w int) []string
	Logs(t Theme, x KitLogs, w int) []string
	Top(t Theme, x KitTop, w int) []string
	Sources(t Theme, x KitSources, w int) []string
	Bars(t Theme, x KitBars, w int) []string
	Health(t Theme, x KitHealth, w int) []string
	Heatmap(t Theme, x KitHeatmap, w int) []string
	Progress(t Theme, x KitProgress, w int) []string
	// The conversation blocks (blocks_conversation.go): kit.Chat (stacked, or the gutter layout),
	// kit.Composer, and the kit's titled box.
	Chat(t Theme, msgs []KitMessage, stacked bool, w int) []string
	Composer(t Theme, c KitComposer, w int) []string
	Box(t Theme, title string, body []string, w int, tone string) []string
}

var kitPainter KitPainter

// UseKit installs the kit's painter (kit/termui.go calls it from init).
func UseKit(p KitPainter) { kitPainter = p }

// LogEntry is a line of a thread's log, for a Data that can give one (ThreadLogs).
type LogEntry struct {
	At           time.Time
	Level, Text  string // info, warn, error
	Agent, Error bool
}

// ThreadLogs is implemented by a Data that has threads' logs (tool calls, words, notes).
type ThreadLogs interface {
	ThreadLog(threadID string) []LogEntry
}

func init() {
	register("Table", block{render: renderTable, fill: true, focus: true, key: keyTable})
	register("Kanban", block{render: renderKanban, fill: true, focus: true, key: keyKanban})
	register("DiffView", block{render: renderDiffView, fill: true, focus: true, key: keyDiffView})
	register("LogStream", block{render: renderLogStream, fill: true, focus: true, key: keyLogStream})
	register("HealthPanel", block{render: renderHealthPanel})
	register("ProcessMonitor", block{render: renderProcessMonitor, fill: true, focus: true, key: keyProcessMonitor})
	register("SourcesPanel", block{render: renderSourcesPanel})
}

// plainFallback is a block drawn without the kit: its lines, muted, cut to w.
func (c *Ctx) plainFallback(lines []string, w int) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = fit(ansi.Truncate(l, w, "…"), w)
	}
	return out
}

// titled puts a block's title (an eyebrow) over its lines.
func (c *Ctx) titled(n *node, lines []string, w int) []string {
	if t := str(n.p, "title"); t != "" {
		return append([]string{c.muted(strings.ToUpper(ansi.Truncate(t, w, "…"))), ""}, lines...)
	}
	return lines
}

// maps reads an array-of-objects prop.
func maps(v any) []map[string]any {
	xs, _ := v.([]any)
	out := make([]map[string]any, 0, len(xs))
	for _, x := range xs {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// ---- Shared rules (dataModel.ts) ----

var statusRank = map[Status]int{StatusWorking: 0, StatusWaiting: 1, StatusProvisioning: 2, StatusFailed: 3, StatusIdle: 4, StatusDone: 5}

// isJob reports whether a thread is a job (not the lead, not a manager, not destroyed).
func isJob(t authapi.ThreadSummary) bool {
	l := ThreadLevel(t)
	return l != LevelLead && l != LevelManager && t.Status != "destroyed"
}

// jobThreads are the job threads a filter keeps: active (not done; default), all, working,
// waiting; and only project's when given.
func jobThreads(ts []authapi.ThreadSummary, filter, project string) []authapi.ThreadSummary {
	var out []authapi.ThreadSummary
	for _, t := range ts {
		if !isJob(t) || project != "" && t.Project != project {
			continue
		}
		st := ThreadStatus(t)
		switch filter {
		case "all":
		case "working":
			if st != StatusWorking {
				continue
			}
		case "waiting":
			if st != StatusWaiting {
				continue
			}
		default:
			if st == StatusDone {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

func (c *Ctx) projectNames() map[string]string {
	m := map[string]string{}
	if c.Data != nil {
		for _, p := range c.Data.Projects() {
			if p.Name != "" {
				m[p.ID] = p.Name
			}
		}
	}
	return m
}

// projectLabel is a project's name, else its id without an owner prefix.
func projectLabel(id string, names map[string]string) string {
	if n := names[id]; n != "" {
		return n
	}
	if i := strings.LastIndex(id, "/"); i >= 0 {
		return id[i+1:]
	}
	return id
}

func (c *Ctx) now() time.Time {
	if c.Data != nil {
		return c.Data.Now()
	}
	return time.Now()
}

func updatedAt(t authapi.ThreadSummary) time.Time {
	u, _ := time.Parse(time.RFC3339, t.Updated)
	return u
}

// ---- Table ----

// dataCol is a table column with its row key and kind.
type dataCol struct {
	key, title, kind string
	width            int // 0: flexible
	right, optional  bool
}

// dataRow is a table row: its cells by key, what sorting compares, and its thread.
type dataRow struct {
	id, thread string
	status     Status
	cells      map[string]string
	sortv      map[string]float64 // numeric sort values; absent: the cell's text
}

var threadCols = []dataCol{
	{key: "id", title: "ID", kind: "mono", width: 8, optional: true},
	{key: "title", title: "THREAD"},
	{key: "project", title: "PROJECT", kind: "mono", width: 14, optional: true},
	{key: "status", title: "STATUS", kind: "status", width: 12},
	{key: "age", title: "AGE", kind: "age", width: 6, right: true},
	{key: "cost", title: "COST", kind: "money", width: 8, right: true, optional: true},
}

var guestCols = []dataCol{
	{key: "name", title: "GUEST", kind: "mono", width: 12},
	{key: "thread", title: "THREAD"},
	{key: "status", title: "STATE", kind: "status", width: 12},
	{key: "cpu", title: "CPU", kind: "number", width: 6, right: true},
	{key: "mem", title: "MEM", kind: "mono", width: 8, right: true, optional: true},
}

func shortID(id string) string {
	if len(id) <= 7 {
		return id
	}
	return id[:7]
}

// threadTableRows are the job threads as rows (THREAD_COLUMNS).
func threadTableRows(ts []authapi.ThreadSummary, now time.Time, filter, project string, names map[string]string) []dataRow {
	var out []dataRow
	for _, t := range jobThreads(ts, filter, project) {
		st := ThreadStatus(t)
		cost := "—"
		if t.Cost > 0 {
			cost = fmt.Sprintf("$%.2f", t.Cost)
		}
		age := ago(now, t.Updated)
		up := updatedAt(t)
		out = append(out, dataRow{id: t.ID, thread: t.ID, status: st,
			cells: map[string]string{"id": shortID(t.ID), "title": cmpOr(t.Title, t.ID), "project": cmpOr(projectLabel(t.Project, names), "—"), "status": st.Word(), "age": cmpOr(age, "—"), "cost": cost},
			sortv: map[string]float64{"status": float64(statusRank[st]), "age": -float64(up.Unix()), "cost": t.Cost}})
	}
	return out
}

func guestTableRows(ov *Overview, ts []authapi.ThreadSummary) []dataRow {
	if ov == nil {
		return nil
	}
	byTitle := map[string]authapi.ThreadSummary{}
	for _, t := range ts {
		byTitle[t.Title] = t
	}
	var out []dataRow
	for _, g := range ov.Guests {
		st := StatusIdle
		switch {
		case g.Phase == "starting":
			st = StatusProvisioning
		case g.Phase == "running":
			st = StatusWorking
			if t, ok := byTitle[g.ThreadTitle]; ok && g.ThreadTitle != "" {
				st = ThreadStatus(t)
			}
		}
		out = append(out, dataRow{id: g.Name, status: st,
			cells: map[string]string{"name": g.Name, "thread": cmpOr(g.ThreadTitle, "—"), "status": st.Word(), "cpu": fmt.Sprintf("%.0f%%", g.CPU), "mem": bytesStr(g.MemBytes)},
			sortv: map[string]float64{"status": float64(statusRank[st]), "cpu": g.CPU, "mem": float64(g.MemBytes)}})
	}
	return out
}

// staticTable reads a static table's columns and rows from props.
func staticTable(p map[string]any) ([]dataCol, []dataRow) {
	var cols []dataCol
	for _, m := range maps(p["columns"]) {
		col := dataCol{key: str(m, "key"), title: strings.ToUpper(str(m, "label")), kind: str(m, "kind"), optional: boolp(m, "optional")}
		col.right = str(m, "align") == "right" || str(m, "align") == "" && (col.kind == "number" || col.kind == "money")
		switch col.kind {
		case "status":
			col.width = 12
		case "number", "money", "age":
			col.width = 8
		}
		cols = append(cols, col)
	}
	var rows []dataRow
	for i, m := range maps(p["rows"]) {
		r := dataRow{id: cmpOr(str(m, "id"), strconv.Itoa(i)), thread: str(m, "thread"), cells: map[string]string{}, sortv: map[string]float64{}}
		for _, col := range cols {
			v := m[col.key]
			switch x := v.(type) {
			case float64:
				r.sortv[col.key] = x
				if col.kind == "money" {
					r.cells[col.key] = fmt.Sprintf("$%.2f", x)
				} else {
					r.cells[col.key] = strconv.FormatFloat(x, 'f', -1, 64)
				}
			case string:
				r.cells[col.key] = x
				if col.kind == "status" && StatusOf(x) == Status(x) {
					r.status = Status(x)
					r.sortv[col.key] = float64(statusRank[r.status])
				}
			default:
				r.cells[col.key] = "—"
			}
		}
		rows = append(rows, r)
	}
	return cols, rows
}

// sortData sorts rows by key (asc or desc): numbers numerically, text naturally, blanks last; stable.
func sortData(rows []dataRow, key string, desc bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, aok := rows[i].sortv[key]
		b, bok := rows[j].sortv[key]
		if aok && bok {
			if desc {
				return a > b
			}
			return a < b
		}
		x, y := rows[i].cells[key], rows[j].cells[key]
		xb, yb := x == "" || x == "—", y == "" || y == "—"
		if xb || yb {
			return !xb && yb
		}
		if desc {
			return strings.ToLower(x) > strings.ToLower(y)
		}
		return strings.ToLower(x) < strings.ToLower(y)
	})
}

// pickCols keeps the columns props name (by key, with their labels), or all.
func pickCols(base []dataCol, p map[string]any) []dataCol {
	keep := maps(p["columns"])
	if len(keep) == 0 {
		return base
	}
	var out []dataCol
	for _, k := range keep {
		for _, b := range base {
			if b.key == str(k, "key") {
				if l := str(k, "label"); l != "" {
					b.title = strings.ToUpper(l)
				}
				out = append(out, b)
			}
		}
	}
	return out
}

// layoutCols fits columns to w: optional ones go when narrow, and the flexible ones share what's
// left (at least 8 each).
func layoutCols(cols []dataCol, w, indent int) []dataCol {
	fixed := func(cs []dataCol) (sum, flex int) {
		for _, c := range cs {
			if c.width == 0 {
				flex++
			}
			sum += c.width
		}
		return
	}
	out := append([]dataCol(nil), cols...)
	if sum, flex := fixed(out); w-indent-sum < 8*max(flex, 1) || w < 70 {
		var keep []dataCol
		for _, c := range out {
			if !c.optional {
				keep = append(keep, c)
			}
		}
		if len(keep) > 0 {
			out = keep
		}
	}
	sum, flex := fixed(out)
	rest := max(w-indent-sum, 0)
	for i := range out {
		if out[i].width == 0 {
			out[i].width = max(rest/max(flex, 1), 4)
		}
	}
	if flex == 0 && len(out) > 0 { // give the slack to the last column
		out[len(out)-1].width += rest
	}
	return out
}

// tableData is what a Table element shows.
func (c *Ctx) tableData(n *node) (cols []dataCol, rows []dataRow, sortKey string, desc bool) {
	source := str(n.p, "source")
	if source == "" {
		source = "threads"
		if n.p["rows"] != nil {
			source = "static"
		}
	}
	var ts []authapi.ThreadSummary
	if c.Data != nil {
		ts = c.Data.Threads()
	}
	switch source {
	case "static":
		cols, rows = staticTable(n.p)
	case "guests":
		cols = pickCols(guestCols, n.p)
		var ov *Overview
		if in := c.insights(); in != nil {
			ov = in.Overview()
		}
		rows = guestTableRows(ov, ts)
	default:
		cols = pickCols(threadCols, n.p)
		rows = threadTableRows(ts, c.now(), str(n.p, "filter"), str(n.p, "project"), c.projectNames())
		sortKey = "status"
	}
	if s := str(n.p, "sort"); s != "" {
		k, d, _ := strings.Cut(s, ":")
		sortKey, desc = k, d == "desc"
	}
	// s in the terminal cycles the sort: Local holds the column index+1 and the direction.
	if v, ok := c.Local[n.id+":sort"]; ok && v > 0 && len(cols) > 0 {
		sortKey, desc = cols[(v-1)/2%len(cols)].key, (v-1)%2 == 1
	}
	if sortKey != "" {
		sortData(rows, sortKey, desc)
	}
	if lim := int(num(n.p, "limit", 0)); lim > 0 && len(rows) > lim {
		rows = rows[:lim]
	}
	return
}

func (c *Ctx) kitTable(cols []dataCol, rows []dataRow, cursor, w, start, h int) KitTable {
	cols = layoutCols(cols, w, 2)
	kt := KitTable{Indent: 2, Cursor: -1}
	for _, col := range cols {
		kt.Columns = append(kt.Columns, KitColumn{Title: col.title, Width: col.width, Right: col.right})
	}
	for i := start; i < len(rows) && i < start+h; i++ {
		r := rows[i]
		var cells []KitCell
		for ci, col := range cols {
			cell := KitCell{Text: gapCut(r.cells[col.key], col.width, ci == len(cols)-1)}
			switch col.kind {
			case "status":
				if r.status != "" {
					cell.Status = string(r.status)
				}
			case "mono", "age", "money", "number":
				cell.Tone = "muted"
			}
			cells = append(cells, cell)
		}
		kt.Rows = append(kt.Rows, cells)
		if i == cursor {
			kt.Cursor = i - start
		}
	}
	return kt
}

func renderTable(c *Ctx, n *node, w, h int) []string {
	cols, rows, sortKey, desc := c.tableData(n)
	if len(cols) == 0 {
		return []string{c.muted("A static table needs columns and rows.")}
	}
	head := 0
	if str(n.p, "title") != "" {
		head = 2
	}
	room := max(h-head-4, 1) // header, rule, a blank and the footer
	cur := -1
	if c.Focus == n.id && len(rows) > 0 {
		cur = min(c.Local[n.id], len(rows)-1)
		c.Local[n.id] = cur
	}
	start := scrollTo(max(cur, 0), len(rows), room)
	c.rows(n, head+2, 1, start)
	kt := c.kitTable(cols, rows, cur, w, start, room)
	sortTitle := sortKey
	for _, col := range cols {
		if col.key == sortKey {
			sortTitle = strings.ToLower(col.title)
		}
	}
	arrow := "▴"
	if desc {
		arrow = "▾"
	}
	if sortKey != "" {
		kt.Footer = fmt.Sprintf("sort: %s %s   s sort  ⏎ open", sortTitle, arrow)
	} else {
		kt.Footer = "s sort  ⏎ open"
	}
	kt.FooterR = fmt.Sprintf("%d of %d", min(len(rows)-start, room), len(rows))
	if len(rows) == 0 {
		kt.FooterR = "none yet"
	}
	if kitPainter == nil {
		var out []string
		for _, r := range rows {
			out = append(out, r.cells[cols[0].key])
		}
		return c.titled(n, c.plainFallback(out, w), w)
	}
	return c.titled(n, kitPainter.Table(c.Theme, kt, w), w)
}

func keyTable(c *Ctx, n *node, k string) (bool, []Action) {
	cols, rows, _, _ := c.tableData(n)
	if k == "s" && len(cols) > 0 {
		v := c.Local[n.id+":sort"]
		c.Local[n.id+":sort"] = v%(2*len(cols)) + 1
		return true, nil
	}
	if len(rows) == 0 {
		return false, nil
	}
	cur, done, enter := listKey(c.Local[n.id], len(rows), k)
	c.Local[n.id] = cur
	if enter && rows[cur].thread != "" {
		return true, []Action{{Name: "selectThread", Params: map[string]any{"threadId": rows[cur].thread}}}
	}
	return done, nil
}

// gapCut cuts a cell's text so a column keeps a space before the next one (a status cell's glyph
// takes two more); the last column (or a 0-wide one, the rest of the row) is cut by the kit.
func gapCut(text string, width int, last bool) string {
	if last || width <= 0 {
		return text
	}
	return ansi.Truncate(text, max(width-1, 1), "…")
}

// ---- Kanban ----

// dataLane is a board lane; its cards' thread ids ride along for ⏎.
type dataLane struct {
	KitLane
	threads []string
}

// lanesByStatus are the job threads in lanes working (and provisioning), waiting, failed (only
// when any), idle and done (the latest 5; none when showDone is off), newest first.
func lanesByStatus(ts []authapi.ThreadSummary, now time.Time, project string, showDone bool, names map[string]string) []dataLane {
	jobs := jobThreads(ts, "all", project)
	sort.SliceStable(jobs, func(i, j int) bool { return updatedAt(jobs[i]).After(updatedAt(jobs[j])) })
	by := map[string]*dataLane{}
	order := []string{"working", "waiting", "failed", "idle", "done"}
	for _, k := range order {
		by[k] = &dataLane{KitLane: KitLane{Status: k, Title: k}}
	}
	for _, t := range jobs {
		st := ThreadStatus(t)
		lane := string(st)
		if st == StatusProvisioning {
			lane = "working"
		}
		l := by[lane]
		if lane == "done" && len(l.Cards) >= 5 {
			continue
		}
		sub := strings.Join(nonEmptyStrs(projectLabel(t.Project, names), ago(now, t.Updated)), " · ")
		l.Cards = append(l.Cards, KitCard{Status: string(st), Title: cmpOr(t.Title, t.ID), Sub: sub})
		l.threads = append(l.threads, t.ID)
	}
	var out []dataLane
	for _, k := range order {
		if k == "failed" && len(by[k].Cards) == 0 || k == "done" && !showDone {
			continue
		}
		out = append(out, *by[k])
	}
	return out
}

// lanesByProject is a lane per project (the rollup's order) with its live job threads.
func lanesByProject(ts []authapi.ThreadSummary, rollups []ProjectRollup, now time.Time) []dataLane {
	jobs := jobThreads(ts, "active", "")
	var out []dataLane
	for _, r := range rollups {
		l := dataLane{KitLane: KitLane{Title: cmpOr(r.Name, r.ID)}}
		switch {
		case r.Waiting() > 0:
			l.Status = "waiting"
		case r.Working() > 0:
			l.Status = "working"
		case r.Failed() > 0:
			l.Status = "failed"
		default:
			l.Status = "idle"
		}
		for _, t := range jobs {
			if t.Project == r.ID {
				l.Cards = append(l.Cards, KitCard{Status: string(ThreadStatus(t)), Title: cmpOr(t.Title, t.ID), Sub: ago(now, t.Updated)})
				l.threads = append(l.threads, t.ID)
			}
		}
		if len(l.Cards) > 0 {
			out = append(out, l)
		}
	}
	return out
}

func staticLanes(p map[string]any) []dataLane {
	var out []dataLane
	for _, m := range maps(p["lanes"]) {
		ls := str(m, "status")
		l := dataLane{KitLane: KitLane{Status: cmpOr(ls, "idle"), Title: str(m, "title")}}
		for _, cm := range maps(m["cards"]) {
			l.Cards = append(l.Cards, KitCard{Status: cmpOr(str(cm, "status"), ls, "idle"), Title: str(cm, "title"), Sub: str(cm, "sub")})
			l.threads = append(l.threads, str(cm, "thread"))
		}
		out = append(out, l)
	}
	return out
}

func nonEmptyStrs(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func (c *Ctx) kanbanLanes(n *node) []dataLane {
	if str(n.p, "source") == "static" || str(n.p, "source") == "" && n.p["lanes"] != nil {
		return staticLanes(n.p)
	}
	var ts []authapi.ThreadSummary
	if c.Data != nil {
		ts = c.Data.Threads()
	}
	if str(n.p, "group") == "project" {
		return lanesByProject(ts, c.Rollup(), c.now())
	}
	showDone := true
	if v, ok := n.p["showDone"].(bool); ok {
		showDone = v
	}
	return lanesByStatus(ts, c.now(), str(n.p, "project"), showDone, c.projectNames())
}

// boardMove is where focus goes for an arrow key: lanes with no cards are skipped left and right;
// the card index clamps to the lane.
func boardMove(lanes []dataLane, l, cd int, k string) (int, int) {
	has := func(i int) bool { return i >= 0 && i < len(lanes) && len(lanes[i].Cards) > 0 }
	switch k {
	case "up", "k":
		return l, max(cd-1, 0)
	case "down", "j":
		if l < len(lanes) {
			return l, min(cd+1, max(len(lanes[l].Cards)-1, 0))
		}
	case "left", "h":
		for i := l - 1; i >= 0; i-- {
			if has(i) {
				return i, min(cd, len(lanes[i].Cards)-1)
			}
		}
	case "right", "l":
		for i := l + 1; i < len(lanes); i++ {
			if has(i) {
				return i, min(cd, len(lanes[i].Cards)-1)
			}
		}
	}
	return l, cd
}

func renderKanban(c *Ctx, n *node, w, h int) []string {
	lanes := c.kanbanLanes(n)
	if len(lanes) == 0 {
		return []string{c.muted("No threads yet.")}
	}
	kk := KitKanban{Hints: []string{"←→ column", "↑↓ card", "⏎ open"}, Cursor: [2]int{-1, -1}}
	rows := max((h-3)/3, 1) // a card is two lines and a blank; the box's edges and the hints
	if str(n.p, "title") != "" {
		rows = max((h-5)/3, 1)
	}
	for _, l := range lanes {
		kl := l.KitLane
		if len(kl.Cards) > rows {
			kl.Cards = kl.Cards[:rows]
		}
		kk.Lanes = append(kk.Lanes, kl)
	}
	if c.Focus == n.id {
		l, cd := c.Local[n.id+":lane"], c.Local[n.id]
		if l >= len(lanes) || len(lanes[l].Cards) == 0 {
			l, cd = boardMove(lanes, -1, 0, "right")
		}
		kk.Cursor = [2]int{l, min(cd, rows-1)}
	}
	for _, l := range kk.Lanes {
		kk.Rows = max(kk.Rows, len(l.Cards))
	}
	kk.Rows = max(kk.Rows, 1)
	if kitPainter == nil {
		var out []string
		for _, l := range kk.Lanes {
			out = append(out, fmt.Sprintf("%s %d", l.Title, len(l.Cards)))
		}
		return c.titled(n, c.plainFallback(out, w), w)
	}
	return c.titled(n, kitPainter.Kanban(c.Theme, kk, w), w)
}

func keyKanban(c *Ctx, n *node, k string) (bool, []Action) {
	lanes := c.kanbanLanes(n)
	if len(lanes) == 0 {
		return false, nil
	}
	l, cd := c.Local[n.id+":lane"], c.Local[n.id]
	if l >= len(lanes) || len(lanes[l].Cards) == 0 {
		l, cd = boardMove(lanes, -1, 0, "right")
	}
	switch k {
	case "enter":
		if l < len(lanes) && cd < len(lanes[l].threads) && lanes[l].threads[cd] != "" {
			return true, []Action{{Name: "selectThread", Params: map[string]any{"threadId": lanes[l].threads[cd]}}}
		}
		return true, nil
	case "up", "k", "down", "j", "left", "h", "right", "l":
		l, cd = boardMove(lanes, l, cd, k)
		c.Local[n.id+":lane"], c.Local[n.id] = l, cd
		return true, nil
	}
	return false, nil
}

// ---- DiffView ----

type diffLine struct {
	t    byte // '+', '-', ' '
	o, n int
	text string
}

type diffHunk struct {
	head  string
	lines []diffLine
}

type diffFile struct {
	from, to, status string
	hunks            []diffHunk
	add, del         int
}

func (f diffFile) name() string {
	if f.status == "deleted" {
		return f.from
	}
	return f.to
}

// parsePatch reads a unified diff (git diff output) as files of hunks (as threadui.tsx's parseDiff).
func parsePatch(text string) []diffFile {
	var files []diffFile
	var f *diffFile
	var h *diffHunk
	oldN, newN := 0, 0
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			files = append(files, diffFile{status: "modified"})
			f, h = &files[len(files)-1], nil
			if a, b, ok := strings.Cut(strings.TrimPrefix(line, "diff --git a/"), " b/"); ok {
				f.from, f.to = a, b
			}
			continue
		}
		if f == nil {
			if strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "@@") { // a patch without the git header
				files = append(files, diffFile{status: "modified"})
				f = &files[len(files)-1]
			} else {
				continue
			}
		}
		switch {
		case strings.HasPrefix(line, "new file mode"):
			f.status = "added"
			continue
		case strings.HasPrefix(line, "deleted file mode"):
			f.status = "deleted"
			continue
		case h == nil && (strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ")):
			p := strings.TrimPrefix(strings.TrimPrefix(line[4:], "a/"), "b/")
			if p != "/dev/null" {
				if line[0] == '+' {
					f.to = p
				} else {
					f.from = p
				}
			}
			continue
		}
		if strings.HasPrefix(line, "@@") {
			var a, b int
			fmt.Sscanf(line, "@@ -%d", &a)
			if i := strings.Index(line, " +"); i >= 0 {
				fmt.Sscanf(line[i:], " +%d", &b)
			}
			oldN, newN = a, b
			f.hunks = append(f.hunks, diffHunk{head: line})
			h = &f.hunks[len(f.hunks)-1]
			continue
		}
		if h == nil || line == "" {
			continue
		}
		switch line[0] {
		case '+':
			h.lines = append(h.lines, diffLine{t: '+', n: newN, text: line[1:]})
			newN++
			f.add++
		case '-':
			h.lines = append(h.lines, diffLine{t: '-', o: oldN, text: line[1:]})
			oldN++
			f.del++
		case ' ':
			h.lines = append(h.lines, diffLine{t: ' ', o: oldN, n: newN, text: line[1:]})
			oldN++
			newN++
		}
	}
	if len(files) > 0 && files[0].to == "" {
		files[0].to = files[0].from
	}
	return files
}

// diffSides lays a file out side by side from hunk `from` on: context on both sides, a run of
// removals beside the additions after it.
func diffSides(f diffFile, from int) (l, r []KitDiffLine) {
	num := func(n int) string { return strconv.Itoa(n) }
	for hi := from; hi < len(f.hunks); hi++ {
		ls := f.hunks[hi].lines
		if hi > from {
			l, r = append(l, KitDiffLine{N: "", Text: "⋯"}), append(r, KitDiffLine{N: "", Text: "⋯"})
		}
		for i := 0; i < len(ls); {
			if ls[i].t == ' ' {
				l = append(l, KitDiffLine{N: num(ls[i].o), Text: ls[i].text})
				r = append(r, KitDiffLine{N: num(ls[i].n), Text: ls[i].text})
				i++
				continue
			}
			var dels, adds []diffLine
			for i < len(ls) && ls[i].t == '-' {
				dels = append(dels, ls[i])
				i++
			}
			for i < len(ls) && ls[i].t == '+' {
				adds = append(adds, ls[i])
				i++
			}
			for j := 0; j < max(len(dels), len(adds)); j++ {
				if j < len(dels) {
					l = append(l, KitDiffLine{N: num(dels[j].o), Text: dels[j].text, Changed: true})
				} else {
					l = append(l, KitDiffLine{})
				}
				if j < len(adds) {
					r = append(r, KitDiffLine{N: num(adds[j].n), Text: adds[j].text, Changed: true})
				} else {
					r = append(r, KitDiffLine{})
				}
			}
		}
	}
	return
}

func diffUnified(f diffFile, from int) []KitUnifiedLine {
	var out []KitUnifiedLine
	for hi := from; hi < len(f.hunks); hi++ {
		out = append(out, KitUnifiedLine{Sign: "@", Text: f.hunks[hi].head})
		for _, d := range f.hunks[hi].lines {
			n := d.n
			if d.t == '-' {
				n = d.o
			}
			out = append(out, KitUnifiedLine{N: strconv.Itoa(n), Sign: string(d.t), Text: d.text})
		}
	}
	return out
}

func renderDiffView(c *Ctx, n *node, w, h int) []string {
	patch := str(n.p, "patch")
	if patch == "" {
		if src := str(n.p, "src"); src != "" {
			return c.titled(n, []string{c.muted(ansi.Truncate("The diff at "+src+" opens in /next on the web.", w, "…"))}, w)
		}
		return []string{c.muted("Give the DiffView a patch.")}
	}
	files := parsePatch(patch)
	if len(files) == 0 {
		return c.titled(n, []string{c.muted("No changes.")}, w)
	}
	fi := min(c.Local[n.id+":file"], len(files)-1)
	if c.Local[n.id+":file"] == 0 {
		if p := str(n.p, "path"); p != "" {
			for i, f := range files {
				if f.name() == p || strings.HasSuffix(f.name(), "/"+p) {
					fi = i
				}
			}
		}
	}
	f := files[fi]
	hunk := min(c.Local[n.id], max(len(f.hunks)-1, 0))
	changes := "changes"
	if len(f.hunks) == 1 {
		changes = "change"
	}
	summary := fmt.Sprintf("%d %s · +%d -%d", len(f.hunks), changes, f.add, f.del)
	if len(files) > 1 {
		summary += fmt.Sprintf(" · file %d of %d", fi+1, len(files))
	}
	kd := KitDiff{Path: f.name(), Summary: summary, Left: "before", Right: "after", Hints: []string{"]c next change", "[c previous"}}
	if len(files) > 1 {
		kd.Hints = append(kd.Hints, "f next file")
	}
	head := 0
	if str(n.p, "title") != "" {
		head = 2
	}
	room := max(h-head-5, 1) // path, a blank, the frame's edges, the hints
	unified := str(n.p, "mode") != "split" || w < 72
	if unified {
		kd.Unified = diffUnified(f, hunk)
		if len(kd.Unified) > room+2 {
			kd.Unified = kd.Unified[:room+2]
		}
	} else {
		kd.L, kd.R = diffSides(f, hunk)
		if len(kd.L) > room {
			kd.L, kd.R = kd.L[:room], kd.R[:room]
		}
	}
	if kitPainter == nil {
		return c.titled(n, c.plainFallback([]string{f.name() + "  " + summary}, w), w)
	}
	return c.titled(n, kitPainter.Diff(c.Theme, kd, w), w)
}

func keyDiffView(c *Ctx, n *node, k string) (bool, []Action) {
	files := parsePatch(str(n.p, "patch"))
	if len(files) == 0 {
		return false, nil
	}
	fi := min(c.Local[n.id+":file"], len(files)-1)
	pending := c.Local[n.id+":pending"]
	c.Local[n.id+":pending"] = 0
	switch {
	case k == "]" || k == "[":
		c.Local[n.id+":pending"] = map[string]int{"]": 1, "[": -1}[k]
		return true, nil
	case k == "c" && pending != 0:
		c.Local[n.id] = max(min(c.Local[n.id]+pending, len(files[fi].hunks)-1), 0)
		return true, nil
	case k == "f" || k == "tab":
		c.Local[n.id+":file"], c.Local[n.id] = (fi+1)%len(files), 0
		return true, nil
	}
	return false, nil
}

// ---- LogStream ----

var logLevels = []string{"info", "warn", "error"}

func (c *Ctx) logLines(n *node) ([]KitLogLine, string) {
	if str(n.p, "source") == "static" || str(n.p, "source") == "" && n.p["lines"] != nil {
		var out []KitLogLine
		for _, m := range maps(n.p["lines"]) {
			lv := str(m, "level")
			if lv == "" {
				lv = "info"
				if str(m, "step") == "fail" {
					lv = "error"
				}
			}
			out = append(out, KitLogLine{Time: str(m, "time"), Level: lv, Source: str(m, "source"), Text: str(m, "text"), Meta: str(m, "meta"), Step: str(m, "step"), Agent: str(m, "source") == "lead"})
		}
		return out, ""
	}
	id := str(n.p, "thread")
	if id == "" || id == "selected" {
		id = c.selected()
	}
	if id == "" {
		return nil, "Select a thread to follow its log."
	}
	var t authapi.ThreadSummary
	if c.Data != nil {
		for _, x := range c.Data.Threads() {
			if x.ID == id {
				t = x
			}
		}
	}
	src := strings.ToLower(strings.FieldsFunc(cmpOr(t.Title, id), func(r rune) bool { return r == ' ' || r == ':' })[0])
	src = ansi.Truncate(src, 11, "")
	if tl, ok := c.Data.(ThreadLogs); ok {
		var out []KitLogLine
		for _, e := range tl.ThreadLog(id) {
			out = append(out, KitLogLine{Time: e.At.Local().Format("15:04:05"), Level: cmpOr(e.Level, "info"), Source: src, Text: e.Text, Agent: e.Agent})
		}
		return out, ""
	}
	// No log from the host: the thread's latest step is its one line.
	if t.Step != "" {
		at := updatedAt(t)
		return []KitLogLine{{Time: at.Local().Format("15:04:05"), Level: "info", Source: src, Text: t.Step}}, ""
	}
	return nil, "Nothing logged yet."
}

func renderLogStream(c *Ctx, n *node, w, h int) []string {
	lines, msg := c.logLines(n)
	if msg != "" && len(lines) == 0 {
		return c.titled(n, []string{c.muted(msg)}, w)
	}
	levels := strs(n.p["levels"])
	if len(levels) == 0 {
		levels = logLevels
	}
	on := map[string]bool{}
	for _, l := range levels {
		on[l] = true
	}
	var shown []KitLogLine
	for _, l := range lines {
		if on[l.Level] {
			shown = append(shown, l)
		}
	}
	kl := KitLogs{Run: str(n.p, "style") == "run", Following: true}
	if v, ok := n.p["follow"].(bool); ok {
		kl.Following = v
	}
	filter := "level:" + strings.Join(levels, ",")
	if len(levels) == len(logLevels) {
		filter = "level:≥info"
	}
	kl.Filters = []string{filter}
	head := 2
	if kl.Run {
		head = 0
	}
	if str(n.p, "title") != "" {
		head += 2
	}
	room := max(h-head, 1)
	// Following keeps the newest lines in view; scrolled up (k/up), the view stays put.
	back := c.Local[n.id]
	if back > 0 {
		kl.Following = false
	}
	end := max(len(shown)-back, 0)
	start := max(end-room, 0)
	kl.Lines = shown[start:end]
	if kitPainter == nil {
		var out []string
		for _, l := range kl.Lines {
			out = append(out, l.Time+" "+l.Level+" "+l.Text)
		}
		return c.titled(n, c.plainFallback(out, w), w)
	}
	return c.titled(n, kitPainter.Logs(c.Theme, kl, w), w)
}

func keyLogStream(c *Ctx, n *node, k string) (bool, []Action) {
	lines, _ := c.logLines(n)
	switch k {
	case "up", "k":
		c.Local[n.id] = min(c.Local[n.id]+1, max(len(lines)-1, 0))
	case "down", "j":
		c.Local[n.id] = max(c.Local[n.id]-1, 0)
	case "pgup":
		c.Local[n.id] = min(c.Local[n.id]+10, max(len(lines)-1, 0))
	case "pgdown":
		c.Local[n.id] = max(c.Local[n.id]-10, 0)
	case "end", "G", "f":
		c.Local[n.id] = 0
	default:
		return false, nil
	}
	return true, nil
}

// ---- HealthPanel ----

func loadTone(frac float64, base string) string {
	switch {
	case frac > 0.9:
		return "danger"
	case frac > 0.7:
		return "needs"
	}
	return base
}

// healthOf is the health panel's numbers (healthModel in dataModel.ts).
func (c *Ctx) healthOf(n *node) KitHealth {
	var ts []authapi.ThreadSummary
	if c.Data != nil {
		ts = c.Data.Threads()
	}
	working, waiting, failed := 0, 0, 0
	for _, t := range ts {
		if t.Archived {
			continue
		}
		st := ThreadStatus(t)
		if st == StatusWaiting {
			waiting++
		}
		if !isJob(t) {
			continue
		}
		switch st {
		case StatusWorking:
			working++
		case StatusFailed:
			failed++
		}
	}
	var kh KitHealth
	for _, m := range maps(n.p["stats"]) {
		kh.Stats = append(kh.Stats, KitStat{Label: str(m, "label"), Value: str(m, "value"), Tone: toneFor(str(m, "tone")), Sub: str(m, "sub")})
	}
	countTone := func(v int, tone string) string {
		if v == 0 {
			return "muted"
		}
		return tone
	}
	kh.Stats = append(kh.Stats, KitStat{Label: "working", Value: strconv.Itoa(working), Tone: countTone(working, "agent")},
		KitStat{Label: "needs you", Value: strconv.Itoa(waiting), Tone: countTone(waiting, "needs")})
	if failed > 0 {
		kh.Stats = append(kh.Stats, KitStat{Label: "failed", Value: strconv.Itoa(failed), Tone: "danger"})
	}
	if v, ok := n.p["showHost"].(bool); !ok || v {
		if in := c.insights(); in != nil {
			if ov := in.Overview(); ov != nil {
				load := 0.0
				if len(ov.Host.Load) > 0 {
					load = ov.Host.Load[0]
				}
				cpu := math.Min(1, load/math.Max(1, float64(ov.Host.CPUs)))
				bar := KitBar{Label: "cpu", Frac: cpu, Value: fmt.Sprintf("%.0f%%", cpu*100), Tone: loadTone(cpu, "agent")}
				if live := in.Live(); len(live) >= 3 {
					for _, p := range live {
						bar.Spark = append(bar.Spark, p.Load)
					}
				}
				kh.Meters = append(kh.Meters, bar)
				var used int64
				for _, g := range ov.Guests {
					used += g.MemBytes
				}
				if ov.Host.MemBytes > 0 {
					m := math.Min(1, float64(used)/float64(ov.Host.MemBytes))
					tone := "accent"
					if m > 0.9 {
						tone = "danger"
					}
					kh.Meters = append(kh.Meters, KitBar{Label: "mem", Frac: m, Value: fmt.Sprintf("%.0f%%", m*100), Tone: tone})
				}
			}
			if m := in.Metrics(); m != nil && len(m.Usage.Windows) > 0 {
				win := m.Usage.Windows[0]
				for _, x := range m.Usage.Windows {
					if x.Name == "five_hour" {
						win = x
					}
				}
				f := math.Min(1, win.Pct/100)
				what := "window"
				if win.Name == "five_hour" {
					what = "5-hour"
				}
				kh.Meters = append(kh.Meters, KitBar{Label: "tok", Frac: f, Value: fmt.Sprintf("%.0f%% of %s", win.Pct, what), Tone: loadTone(f, "agent")})
			}
		}
	}
	if v, ok := n.p["showProjects"].(bool); !ok || v {
		rs := append([]ProjectRollup(nil), c.Rollup()...)
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].Total > rs[j].Total })
		top := 1
		for _, r := range rs {
			top = max(top, r.Total)
		}
		for _, r := range rs {
			if r.Total == 0 || len(kh.Projects) == 6 {
				continue
			}
			tone := "agent"
			switch {
			case r.Failed() > 0:
				tone = "danger"
			case r.Waiting() > 0:
				tone = "needs"
			}
			kh.Projects = append(kh.Projects, KitBar{Label: cmpOr(r.Name, r.ID), Frac: float64(r.Total) / float64(top), Value: strconv.Itoa(r.Total), Tone: tone})
		}
	}
	return kh
}

// toneFor maps the catalog's tones (agent, needs, danger, you, muted, text) to the kit's.
func toneFor(t string) string {
	switch t {
	case "you":
		return "accent"
	case "text", "":
		return "strong"
	}
	return t
}

func renderHealthPanel(c *Ctx, n *node, w, h int) []string {
	kh := c.healthOf(n)
	kh.Title = str(n.p, "title")
	if kitPainter == nil {
		var parts []string
		for _, s := range kh.Stats {
			parts = append(parts, s.Label+" "+s.Value)
		}
		return c.plainFallback([]string{strings.Join(parts, "   ")}, w)
	}
	return kitPainter.Health(c.Theme, kh, w)
}

// ---- ProcessMonitor ----

// processRows are the running guests as agents (processModel in dataModel.ts): the busiest first.
func processRows(ov *Overview, ts []authapi.ThreadSummary, names map[string]string, asleep bool) (rows [][]KitCell, cpu, mem float64, summary string, threads []string) {
	if ov == nil {
		return
	}
	byTitle := map[string]authapi.ThreadSummary{}
	for _, t := range ts {
		byTitle[t.Title] = t
	}
	type proc struct {
		g  Guest
		t  authapi.ThreadSummary
		st Status
	}
	var ps []proc
	waiting, sleeping := 0, 0
	for _, g := range ov.Guests {
		if g.Phase != "running" {
			sleeping++
			if !asleep {
				continue
			}
		}
		p := proc{g: g, st: StatusIdle}
		if t, ok := byTitle[g.ThreadTitle]; ok && g.ThreadTitle != "" {
			p.t, p.st = t, ThreadStatus(t)
		} else if g.Streaming {
			p.st = StatusWorking
		}
		if g.Phase != "running" {
			p.st = StatusIdle
		}
		if p.st == StatusWaiting {
			waiting++
		}
		ps = append(ps, p)
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].g.CPU > ps[j].g.CPU })
	for _, p := range ps {
		step := cmpOr(p.t.Step, "—")
		if p.g.Phase != "running" {
			step = p.g.Phase
		} else if step == "—" && p.g.Streaming {
			step = "streaming"
		}
		rows = append(rows, []KitCell{{Text: p.g.Name, Tone: "muted"}, {Text: cmpOr(p.t.Title, p.g.ThreadTitle, p.g.Name)}, {Text: cmpOr(projectLabel(p.t.Project, names), "—"), Tone: "muted"},
			{Text: p.st.Word(), Status: string(p.st)}, {Text: fmt.Sprintf("%.0f%%", p.g.CPU)}, {Text: bytesStr(p.g.MemBytes)}, {Text: step, Tone: "muted"}})
		threads = append(threads, p.t.ID)
	}
	load := 0.0
	if len(ov.Host.Load) > 0 {
		load = ov.Host.Load[0]
	}
	cpu = math.Min(1, load/math.Max(1, float64(ov.Host.CPUs)))
	var used int64
	for _, g := range ov.Guests {
		used += g.MemBytes
	}
	if ov.Host.MemBytes > 0 {
		mem = math.Min(1, float64(used)/float64(ov.Host.MemBytes))
	}
	running := len(ov.Guests) - sleeping
	summary = strings.Join(nonEmptyStrs(fmt.Sprintf("%d running", running), map[bool]string{true: fmt.Sprintf("%d waiting", waiting)}[waiting > 0], map[bool]string{true: fmt.Sprintf("%d asleep", sleeping)}[sleeping > 0]), " · ")
	return
}

func (c *Ctx) processes(n *node) ([][]KitCell, float64, float64, string, []string, bool) {
	in := c.insights()
	if in == nil || in.Overview() == nil {
		return nil, 0, 0, "", nil, false
	}
	var ts []authapi.ThreadSummary
	if c.Data != nil {
		ts = c.Data.Threads()
	}
	rows, cpu, mem, sum, threads := processRows(in.Overview(), ts, c.projectNames(), boolp(n.p, "showAsleep"))
	return rows, cpu, mem, sum, threads, true
}

func renderProcessMonitor(c *Ctx, n *node, w, h int) []string {
	rows, cpu, mem, summary, _, ok := c.processes(n)
	if !ok {
		return c.waiting("the host")
	}
	cols := []dataCol{{title: "GUEST", width: 10, optional: true}, {title: "AGENT"}, {title: "PROJECT", width: 11, optional: true}, {title: "STATE", width: 11}, {title: "CPU", width: 6}, {title: "MEM", width: 8}, {title: "STEP", optional: true}}
	// The step takes what's left; the agent a fair share.
	keep := map[int]bool{}
	narrow := w < 90
	for i, col := range cols {
		keep[i] = !(narrow && col.optional)
	}
	var kc []KitColumn
	var idx []int
	fixed := 2
	for i, col := range cols {
		if keep[i] {
			fixed += col.width
		}
	}
	flex := max(w-fixed, 8)
	for i, col := range cols {
		if !keep[i] {
			continue
		}
		cw := col.width
		switch col.title {
		case "AGENT":
			if narrow {
				cw = flex
			} else {
				cw = min(max(flex/2, 12), 24)
			}
		case "STEP":
			cw = 0
		}
		kc = append(kc, KitColumn{Title: col.title, Width: cw})
		idx = append(idx, i)
	}
	cur := -1
	if c.Focus == n.id && len(rows) > 0 {
		cur = min(c.Local[n.id], len(rows)-1)
		c.Local[n.id] = cur
	}
	room := max(h-5, 1)
	start := scrollTo(max(cur, 0), len(rows), room)
	var kr [][]KitCell
	for i := start; i < len(rows) && i < start+room; i++ {
		var r []KitCell
		for ci, j := range idx {
			cell := rows[i][j]
			cell.Text = gapCut(cell.Text, kc[ci].Width, ci == len(idx)-1)
			r = append(r, cell)
		}
		kr = append(kr, r)
	}
	kt := KitTable{Columns: kc, Rows: kr, Cursor: -1, Indent: 2}
	if cur >= 0 {
		kt.Cursor = cur - start
	}
	c.rows(n, 3, 1, start)
	top := KitTop{CPU: cpu, Mem: mem, Summary: summary, Table: kt, Hints: []string{"↑↓ move", "⏎ open thread"}}
	if len(rows) == 0 {
		top.Hints = []string{"no guests running"}
	}
	if kitPainter == nil {
		return c.titled(n, c.plainFallback([]string{summary}, w), w)
	}
	return c.titled(n, kitPainter.Top(c.Theme, top, w), w)
}

func keyProcessMonitor(c *Ctx, n *node, k string) (bool, []Action) {
	rows, _, _, _, threads, ok := c.processes(n)
	if !ok || len(rows) == 0 {
		return false, nil
	}
	cur, done, enter := listKey(c.Local[n.id], len(rows), k)
	c.Local[n.id] = cur
	if enter && threads[cur] != "" {
		return true, []Action{{Name: "selectThread", Params: map[string]any{"threadId": threads[cur]}}}
	}
	return done, nil
}

// ---- SourcesPanel ----

var sourceLook = map[string]struct{ word, tone string }{
	"watching":    {"watching", "good"},
	"connected":   {"connected", "good"},
	"sign-in":     {"sign in again", "warn"},
	"unreachable": {"unreachable", "muted"},
}

func renderSourcesPanel(c *Ctx, n *node, w, h int) []string {
	var folders, services []KitSource
	for _, m := range maps(n.p["items"]) {
		look := sourceLook[str(m, "state")]
		s := KitSource{Name: str(m, "name"), Service: str(m, "kind") == "service", State: cmpOr(look.word, str(m, "state")), Tone: cmpOr(look.tone, "muted")}
		if s.Service {
			services = append(services, s)
		} else {
			folders = append(folders, s)
		}
	}
	items := append(folders, services...)
	if len(items) == 0 {
		return c.titled(n, wrap(c.muted("No sources yet. The folders and services your agents read show here once rux reports them."), w), w)
	}
	nw := 4
	for _, it := range items {
		nw = max(nw, ansi.StringWidth(it.Name)+4)
	}
	ks := KitSources{Title: str(n.p, "title"), Items: items, NameW: min(nw, max(w-16, 8))}
	if ks.Title == "" {
		// The panel's frame names it; the count goes on top.
		ks.Title = " "
	}
	if kitPainter == nil {
		var out []string
		for _, it := range items {
			out = append(out, it.Name+" "+it.State)
		}
		return c.plainFallback(out, w)
	}
	return kitPainter.Sources(c.Theme, ks, w)
}
