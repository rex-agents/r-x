package termui

// The data views (web/src/render/catalogData.ts, web/src/blocks/data.tsx): Table, Kanban,
// DiffView, LogStream and SourcesPanel, drawn by the terminal kit (termui/kit, the TUIKit.dc.html
// twins: Table 09, Kanban 13, Diff 07, Log stream 11, Sources 26) with the same rules as the web's
// dataModel.ts: Table and Kanban show any rows (usually a data source); statuses are StatusOf.
//
// The kit imports this package (for Theme and the signals), so this package can't import it:
// the blocks build plain Kit* values and the kit draws them through the KitPainter it installs
// from its init (kit/termui.go). A binary that links the kit (tuinext, and so rux) always has
// it; without it (a bare termui test) the blocks draw a plain fallback.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/uispec"
	"github.com/rex-agents/r-x/internal/rux/wsdata"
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

// dataHead is a data view's title row and the blank under it: the header slot (else the title as
// an eyebrow) at the left, the actions slot at the right; nil with none of them (blocks/data.tsx
// Frame). The block's own meta is drawn by the kit, so only the slot goes at the right.
func (c *Ctx) dataHead(n *node, w int) []string {
	left, hasL := c.slotLine(n, "header", w)
	right, hasR := c.slotLine(n, "actions", w)
	if !hasL {
		if t := str(n.p, "title"); t != "" {
			left, hasL = c.muted(strings.ToUpper(ansi.Truncate(t, w, "…"))), true
		}
	}
	if !hasL && !hasR {
		return nil
	}
	return []string{spread(left, right, w), ""}
}

// titled puts a block's title row (dataHead) over its lines.
func (c *Ctx) titled(n *node, lines []string, w int) []string {
	return append(c.dataHead(n, w), lines...)
}

// emptyOr is a data view's "nothing here": the empty slot, else msg muted and wrapped.
func (c *Ctx) emptyOr(n *node, msg string, w, h int) []string {
	if l, ok := c.slot(n, "empty", w, max(h, 1)); ok {
		return l
	}
	return wrap(c.muted(msg), w)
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

// dataRow is a table row: its cells by key, what sorting compares, its thread, and its source row
// (what row events and the cell template see).
type dataRow struct {
	id, thread string
	status     Status
	cells      map[string]string
	sortv      map[string]float64 // numeric sort values; absent: the cell's text
	src        map[string]any
}

func shortID(id string) string {
	if len(id) <= 7 {
		return id
	}
	return id[:7]
}

// dataTable reads a Table's columns (given, else the first row's fields, up to 6) and rows of any
// data (web/src/blocks/dataModel.ts staticRows): cells read nested fields ("usage/usd"); a status
// column maps any status word to a signal status, an age column shows a time as 5m and sorts
// newest first, bytes as 1.2G. A row's thread is its select field (default thread, else id).
func dataTable(p map[string]any, now time.Time) ([]dataCol, []dataRow) {
	rowsIn := asList(p["rows"])
	var cols []dataCol
	colMaps := maps(p["columns"])
	if len(colMaps) == 0 {
		for _, r := range rowsIn {
			m, ok := r.(map[string]any)
			if !ok {
				continue
			}
			keys := make([]string, 0, len(m))
			for k, v := range m {
				switch v.(type) {
				case map[string]any, []any:
					continue
				}
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys[:min(len(keys), 6)] {
				colMaps = append(colMaps, map[string]any{"key": k, "label": k})
			}
			break
		}
	}
	for _, m := range colMaps {
		col := dataCol{key: str(m, "key"), title: strings.ToUpper(str(m, "label")), kind: str(m, "kind"), optional: boolp(m, "optional")}
		col.right = str(m, "align") == "right" || str(m, "align") == "" && (col.kind == "number" || col.kind == "money" || col.kind == "bytes")
		switch col.kind {
		case "status":
			col.width = 12
		case "number", "money", "age", "bytes":
			col.width = 8
		}
		cols = append(cols, col)
	}
	sel := str(p, "select")
	var rows []dataRow
	for i, raw := range rowsIn {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		r := dataRow{id: cmpOr(uispec.Str(m["id"]), strconv.Itoa(i)), cells: map[string]string{}, sortv: map[string]float64{}, src: m}
		if sel != "" {
			r.thread = uispec.Str(wsdata.Field(m, sel))
		} else {
			r.thread = cmpOr(uispec.Str(m["thread"]), uispec.Str(m["id"]))
		}
		for _, col := range cols {
			v := wsdata.Field(m, col.key)
			switch col.kind {
			case "status":
				if s := uispec.Str(v); s != "" {
					st := StatusOf(s)
					if r.status == "" {
						r.status = st
					}
					r.cells[col.key] = st.Word()
					r.sortv[col.key] = float64(statusRank[st])
				} else {
					r.cells[col.key] = "—"
				}
				continue
			case "age":
				if t := gstamp(v); t > 0 {
					r.cells[col.key] = ago(now, time.UnixMilli(int64(t)).UTC().Format(time.RFC3339))
					r.sortv[col.key] = -t
				} else {
					r.cells[col.key] = "—"
				}
				continue
			case "bytes":
				if f, ok := v.(float64); ok {
					r.cells[col.key] = bytesStr(int64(f))
					r.sortv[col.key] = f
				} else {
					r.cells[col.key] = "—"
				}
				continue
			}
			switch x := v.(type) {
			case float64:
				r.sortv[col.key] = x
				if col.kind == "money" {
					r.cells[col.key] = fmt.Sprintf("$%.2f", x)
				} else {
					r.cells[col.key] = strconv.FormatFloat(x, 'f', -1, 64)
				}
			case string:
				r.cells[col.key] = cmpOr(x, "—")
			case bool:
				r.cells[col.key] = strconv.FormatBool(x)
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
	cols, rows = dataTable(n.p, c.now())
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

// kitTable is the rows the kit draws; a cell template (the Table's cell slot) draws each cell with
// $item {row, column, value}, as blocks/data.tsx's.
func (c *Ctx) kitTable(n *node, cols []dataCol, rows []dataRow, cursor, w, start, h int) KitTable {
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
			if l, ok := c.template(n, "cell", map[string]any{"row": r.src, "column": col.key, "value": wsdata.Field(r.src, col.key)}, i*len(cols)+ci, max(col.width-1, 1), 1); ok {
				cells = append(cells, KitCell{Text: strings.Join(l, "")})
				continue
			}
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
	top := c.dataHead(n, w)
	if _, ok := n.p["rows"].([]any); !ok {
		return append(top, c.muted("Loading…"))
	}
	cols, rows, sortKey, desc := c.tableData(n)
	if len(cols) == 0 || len(rows) == 0 && n.hasSlot("empty") {
		return append(top, c.emptyOr(n, "No rows.", w, h-len(top))...)
	}
	head := len(top)
	room := max(h-head-4, 1) // header, rule, a blank and the footer
	cur := -1
	if c.Focus == n.id && len(rows) > 0 {
		cur = min(c.Local[n.id], len(rows)-1)
		c.Local[n.id] = cur
	}
	start := scrollTo(max(cur, 0), len(rows), room)
	c.rows(n, head+2, 1, start)
	kt := c.kitTable(n, cols, rows, cur, w, start, room)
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
		return append(top, c.plainFallback(out, w)...)
	}
	return append(top, kitPainter.Table(c.Theme, kt, w)...)
}

// keyTable moves the cursor (its hover), sorts with s, and on enter selects the row and fires
// its itemPress and itemDoubleClick; m / shift+f10 is the row's context menu.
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
	prev := min(c.Local[n.id], len(rows)-1)
	if k != "enter" {
		if ok, acts := c.itemKey(n, k, rows[prev].src); ok {
			return true, acts
		}
	}
	cur, done, enter := listKey(c.Local[n.id], len(rows), k)
	c.Local[n.id] = cur
	if enter {
		var acts []Action
		if rows[cur].thread != "" {
			acts = append(selectAction(n.p, rows[cur].thread), c.itemEvent(n, "select", rows[cur].src)...)
		}
		_, more := c.itemKey(n, k, rows[cur].src)
		return true, append(acts, more...)
	}
	if cur != prev {
		return done, c.itemMoved(n, rows[prev].src, rows[cur].src)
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

// dataLane is a board lane; its cards' thread ids ride along for ⏎, their source rows for the
// card template and the item events, and the lane's key and status for the lane template.
type dataLane struct {
	KitLane
	threads     []string
	srcs        []any
	key, status string
}

// item is what a lane template sees as $item (dataModel.ts laneItem, the same shape).
func (l dataLane) item() map[string]any {
	return map[string]any{"key": l.key, "title": l.Title, "count": float64(len(l.Cards)), "status": l.status}
}

func staticLanes(p map[string]any) []dataLane {
	var out []dataLane
	for _, m := range maps(p["lanes"]) {
		ls := str(m, "status")
		l := dataLane{KitLane: KitLane{Status: cmpOr(ls, "idle"), Title: str(m, "title")}, key: str(m, "title"), status: ls}
		for _, cm := range maps(m["cards"]) {
			l.Cards = append(l.Cards, KitCard{Status: cmpOr(str(cm, "status"), ls, "idle"), Title: str(cm, "title"), Sub: str(cm, "sub")})
			l.threads = append(l.threads, str(cm, "thread"))
			l.srcs = append(l.srcs, cm)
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
	if _, ok := n.p["groups"]; ok {
		return groupLanes(n.p)
	}
	return staticLanes(n.p)
}

// groupLanes are a Kanban's lanes from a groupBy source ({key, count, items}; dataModel.ts
// groupLanes): laneOrder first, a status-word key takes that status's look, cards read the card*
// fields.
func groupLanes(p map[string]any) []dataLane {
	order := strs(p["laneOrder"])
	rank := func(k string) int {
		for i, o := range order {
			if o == k {
				return i
			}
		}
		return len(order)
	}
	gs := maps(p["groups"])
	idx := make([]int, len(gs))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return rank(uispec.Str(gs[idx[a]]["key"])) < rank(uispec.Str(gs[idx[b]]["key"])) })
	fTitle, fSub, fStatus, fID := cmpOr(str(p, "cardTitle"), "title"), str(p, "cardSubtitle"), cmpOr(str(p, "cardStatus"), "status"), cmpOr(str(p, "cardId"), "id")
	var out []dataLane
	for _, i := range idx {
		g := gs[i]
		k := uispec.Str(g["key"])
		ls := ""
		if k != "" {
			ls = string(StatusOf(k))
		}
		l := dataLane{KitLane: KitLane{Status: cmpOr(ls, "idle"), Title: cmpOr(k, "(none)")}, key: k, status: ls}
		for _, it := range asList(g["items"]) {
			st := ls
			if sv := uispec.Str(wsdata.Field(it, fStatus)); sv != "" {
				st = string(StatusOf(sv))
			}
			id := uispec.Str(wsdata.Field(it, fID))
			sub := ""
			if fSub != "" {
				sub = uispec.Str(wsdata.Field(it, fSub))
			}
			l.Cards = append(l.Cards, KitCard{Status: cmpOr(st, "idle"), Title: cmpOr(uispec.Str(wsdata.Field(it, fTitle)), id), Sub: sub})
			l.threads = append(l.threads, id)
			l.srcs = append(l.srcs, it)
		}
		out = append(out, l)
	}
	return out
}

// selectAction writes a chosen row's id to the block's selectPath (default /selection/thread,
// which Chat follows: then it's selectThread).
func selectAction(p map[string]any, id string) []Action {
	path := cmpOr(str(p, "selectPath"), "/selection/thread")
	if path == "/selection/thread" {
		return []Action{{Name: "selectThread", Params: map[string]any{"threadId": id}}}
	}
	return []Action{{Name: "setState", Params: map[string]any{"path": path, "value": id}}}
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
		if n.hasSlot("empty") || n.hasSlot("header") {
			return c.titled(n, c.emptyOr(n, "Nothing here yet.", w, h), w)
		}
		return []string{c.muted("Nothing here yet.")}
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
	if n.hasSlot("lane") || n.hasSlot("card") {
		return c.titled(n, c.slotBoard(n, lanes, kk, w), w)
	}
	if kitPainter == nil {
		var out []string
		for _, l := range kk.Lanes {
			out = append(out, fmt.Sprintf("%s %d", l.Title, len(l.Cards)))
		}
		return c.titled(n, c.plainFallback(out, w), w)
	}
	return c.titled(n, kitPainter.Kanban(c.Theme, kk, w), w)
}

// slotBoard draws the board itself when the workspace designs its lanes or cards (the kit's
// boxes can't hold them): each lane's title (lane template, $item laneItem) over a rule, then its
// cards two lines each (card template, $item the card's row), the focused one marked ▸.
func (c *Ctx) slotBoard(n *node, lanes []dataLane, kk KitKanban, w int) []string {
	nl := max(len(lanes), 1)
	lw := max((w-2*(nl-1))/nl, 4)
	var blocks [][]string
	var widths []int
	for li, l := range lanes {
		head := lipgloss.NewStyle().Bold(true).Render(l.Title) + " " + c.muted(strconv.Itoa(len(l.Cards)))
		if t, ok := c.template(n, "lane", l.item(), li, lw, 1); ok {
			head = strings.Join(t, "")
		}
		b := []string{head, c.muted(strings.Repeat("─", lw))}
		for ci := range kk.Lanes[li].Cards {
			mark := "  "
			if kk.Cursor == [2]int{li, ci} {
				mark = c.accent("▸ ")
			}
			card, ok := c.template(n, "card", l.srcs[ci], ci, lw-2, 2)
			if !ok {
				kc := l.Cards[ci]
				card = []string{c.StatusGlyph(StatusOf(kc.Status)) + " " + kc.Title, "  " + c.muted(kc.Sub)}
			}
			for i, line := range card {
				if i > 0 {
					mark = "  "
				}
				b = append(b, mark+ansi.Truncate(line, lw-2, "…"))
			}
			b = append(b, "")
		}
		blocks, widths = append(blocks, b), append(widths, lw)
	}
	return append(side(blocks, widths, 2), c.muted(strings.Join(kk.Hints, "  ")))
}

// keyKanban moves between cards (the cursor is the pointer: itemHoverStart/End) and on enter
// selects the card and fires its itemPress and itemDoubleClick; m / shift+f10 its context menu.
func keyKanban(c *Ctx, n *node, k string) (bool, []Action) {
	lanes := c.kanbanLanes(n)
	if len(lanes) == 0 {
		return false, nil
	}
	l, cd := c.Local[n.id+":lane"], c.Local[n.id]
	if l >= len(lanes) || len(lanes[l].Cards) == 0 {
		l, cd = boardMove(lanes, -1, 0, "right")
	}
	at := func(l, cd int) any {
		if l >= 0 && l < len(lanes) && cd < len(lanes[l].srcs) {
			return lanes[l].srcs[cd]
		}
		return nil
	}
	switch k {
	case "enter":
		var acts []Action
		if l < len(lanes) && cd < len(lanes[l].threads) && lanes[l].threads[cd] != "" {
			acts = append(selectAction(n.p, lanes[l].threads[cd]), c.itemEvent(n, "select", at(l, cd))...)
		}
		if row := at(l, cd); row != nil {
			_, more := c.itemKey(n, k, row)
			acts = append(acts, more...)
		}
		return true, acts
	case "up", "k", "down", "j", "left", "h", "right", "l":
		pl, pc := l, cd
		l, cd = boardMove(lanes, l, cd, k)
		c.Local[n.id+":lane"], c.Local[n.id] = l, cd
		if (pl != l || pc != cd) && at(l, cd) != nil {
			return true, c.itemMoved(n, at(pl, pc), at(l, cd))
		}
		return true, nil
	}
	if row := at(l, cd); row != nil {
		return c.itemKey(n, k, row)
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

// item is what a file template, the fileHeader slot and the file's events see (data.tsx diffItem).
func (f diffFile) item() map[string]any {
	return map[string]any{"name": f.name(), "add": float64(f.add), "del": float64(f.del), "status": f.status}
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
		return c.titled(n, c.emptyOr(n, "No changes.", w, h), w)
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
	top := c.dataHead(n, w)
	// The workspace's slots: a file list drawn from the file template (with several files), the
	// bar over the diff (fileHeader, $item the file) and the footer in place of the hints.
	var list []string
	if len(files) > 1 && n.hasSlot("file") {
		for i, ff := range files {
			mark := "  "
			if i == fi {
				mark = c.accent("▸ ")
			}
			l, _ := c.template(n, "file", ff.item(), i, w-2, 1)
			list = append(list, mark+strings.Join(l, ""))
		}
		list = append(list, "")
	}
	if l, ok := c.template(n, "fileHeader", f.item(), fi, w, 1); ok {
		kd.Path, kd.Summary = strings.Join(l, ""), ""
	}
	foot, hasFoot := c.slot(n, "footer", w, 2)
	if hasFoot {
		kd.Hints = nil
	}
	head := len(top) + len(list) + len(foot)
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
	top = append(top, list...)
	if kitPainter == nil {
		return append(append(top, c.plainFallback([]string{f.name() + "  " + summary}, w)...), foot...)
	}
	return append(append(top, kitPainter.Diff(c.Theme, kd, w)...), foot...)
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
		next := (fi + 1) % len(files)
		c.Local[n.id+":file"], c.Local[n.id] = next, 0
		// Choosing a file is its select (the web's click in the file list); the cursor its hover.
		return true, append(c.itemMoved(n, files[fi].item(), files[next].item()), c.itemEvent(n, "select", files[next].item())...)
	}
	return c.itemKey(n, k, files[fi].item())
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

// logItem is what a line template sees as $item (dataModel.ts logItem): the line's fields, the
// optional ones only when set.
func logItem(l KitLogLine) map[string]any {
	m := map[string]any{"time": l.Time, "level": l.Level, "source": l.Source, "text": l.Text}
	if l.Meta != "" {
		m["meta"] = l.Meta
	}
	if l.Step != "" {
		m["step"] = l.Step
	}
	if l.Agent {
		m["agent"] = true
	}
	return m
}

func renderLogStream(c *Ctx, n *node, w, h int) []string {
	lines, msg := c.logLines(n)
	if msg != "" && len(lines) == 0 {
		return c.titled(n, c.emptyOr(n, msg, w, h), w)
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
	top := c.dataHead(n, w)
	toolbar, hasBar := c.slotLine(n, "toolbar", w)
	head := 2
	if kl.Run {
		head = 0
		if hasBar {
			head = 1
		}
	}
	head += len(top)
	room := max(h-head, 1)
	// Following keeps the newest lines in view; scrolled up (k/up), the view stays put.
	back := c.Local[n.id]
	if back > 0 {
		kl.Following = false
	}
	end := max(len(shown)-back, 0)
	start := max(end-room, 0)
	kl.Lines = shown[start:end]
	// The workspace's line template draws each line ($item logItem); the kit then draws only the
	// filter bar, which the toolbar slot replaces.
	var tpl []string
	if n.hasSlot("line") {
		for i, l := range kl.Lines {
			t, _ := c.template(n, "line", logItem(l), start+i, w, 1)
			tpl = append(tpl, strings.Join(t, ""))
		}
		kl.Lines = nil
	}
	if len(shown) == 0 && n.hasSlot("empty") {
		tpl, kl.Lines = c.emptyOr(n, "", w, room), nil
	}
	var out []string
	kitBar := false // the kit drew the filter bar (out[0])
	switch {
	case kitPainter == nil:
		for _, l := range kl.Lines {
			out = append(out, l.Time+" "+l.Level+" "+l.Text)
		}
		out = c.plainFallback(out, w)
	case kl.Run && kl.Lines == nil:
	default:
		out, kitBar = kitPainter.Logs(c.Theme, kl, w), !kl.Run
	}
	if hasBar {
		if kitBar && len(out) > 0 {
			out[0] = toolbar
		} else {
			out = append([]string{toolbar}, out...)
		}
	}
	return append(top, append(out, tpl...)...)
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

// loadTone is a meter's tone: the agents' mint, amber over 70%, red over 90%.
func loadTone(frac float64, base string) string {
	switch {
	case frac > 0.9:
		return "danger"
	case frac > 0.7:
		return "needs"
	}
	return base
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
	var fsrc, ssrc []any // the source rows, for the item template
	for _, m := range maps(n.p["items"]) {
		look := sourceLook[str(m, "state")]
		s := KitSource{Name: str(m, "name"), Service: str(m, "kind") == "service", State: cmpOr(look.word, str(m, "state")), Tone: cmpOr(look.tone, "muted")}
		if s.Service {
			services, ssrc = append(services, s), append(ssrc, m)
		} else {
			folders, fsrc = append(folders, s), append(fsrc, m)
		}
	}
	items := append(folders, services...)
	if len(items) == 0 {
		return c.titled(n, c.emptyOr(n, "No sources yet. The folders and services your agents read show here once rux reports them.", w, h), w)
	}
	if n.hasSlot("item") {
		var out []string
		for i, src := range append(fsrc, ssrc...) {
			l, _ := c.template(n, "item", src, i, w, 1)
			out = append(out, l...)
		}
		return c.titled(n, out, w)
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
	// A header or actions slot is the title row; the kit's frame then goes untitled.
	var top []string
	if n.hasSlot("header") || n.hasSlot("actions") {
		top, ks.Title = c.dataHead(n, w), " "
	}
	if kitPainter == nil {
		var out []string
		for _, it := range items {
			out = append(out, it.Name+" "+it.State)
		}
		return append(top, c.plainFallback(out, w)...)
	}
	return append(top, kitPainter.Sources(c.Theme, ks, w)...)
}
