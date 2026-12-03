package rux

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The daily view (wire types: authapi/days.go).
//
// Days are local days in the authority's time zone: RUX_TZ when it names a zone, else the zone
// `rux serve` runs in. A day's threads are the worker threads created that day or active that day,
// where active means the thread's log has an event in it (a message, a turn, a tool call, a status
// change). Each thread remembers the quarter hours its log has events in (thread.acts), so a day
// boundary in any zone (they're all on a quarter hour) can be found without reading the logs again.
// Threads on other authorities of the pack only bring their created and last-updated times.
//
// Every local day starts a fresh lead session: POST /api/lead goes to today's lead and starts one
// with the day's first message. An earlier day's lead reports kind "lead.past" and refuses messages.
//
// A past day gets a recap, what shipped, what's still open and what to pick up next, written once
// and kept in ~/.rux/days/DATE.json. It's written lazily and in the background: the latest past
// day when the authority sees the day change (and when the days are listed), any other day when
// it's opened. Nothing waits for it; a "day" event on the pack feed says it's ready.
//
//	GET  /api/days               authapi.Days
//	GET  /api/days/{date}        authapi.Day
//	POST /api/days/{date}/recap  authapi.Day: write the recap again

// dayPin is the clock and zone a test pins. It's atomic because background work (a thread
// going to sleep, say) can still read them as the test ends.
type dayPin struct {
	now time.Time
	loc *time.Location
}

var testDay atomic.Pointer[dayPin]

// dayNow is the clock: time.Now, unless a test pinned it.
func dayNow() time.Time {
	if p := testDay.Load(); p != nil {
		return p.now
	}
	return time.Now()
}

var envZone = sync.OnceValue(func() *time.Location {
	if tz := strings.TrimSpace(os.Getenv("RUX_TZ")); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
		log.Printf("RUX_TZ=%q isn't a time zone; using the local one", tz)
	}
	return time.Local
})

// dayZone is the authority's zone, which days are counted in.
func dayZone() *time.Location {
	if p := testDay.Load(); p != nil && p.loc != nil {
		return p.loc
	}
	return envZone()
}

// zoneName names loc the IANA way where Go knows it.
func zoneName(loc *time.Location) string {
	if n := loc.String(); n != "Local" {
		return n
	}
	if tz := os.Getenv("TZ"); tz != "" {
		return strings.TrimPrefix(tz, ":")
	}
	if p, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(p, "zoneinfo/"); i >= 0 {
			return p[i+len("zoneinfo/"):]
		}
	}
	n, _ := dayNow().In(loc).Zone()
	return n
}

const dayLayout = "2006-01-02"

// dayKey is t's local day, YYYY-MM-DD.
func dayKey(t time.Time) string { return t.In(dayZone()).Format(dayLayout) }

// leadDay is the day a lead's session is for.
func leadDay(m *threadMeta) string {
	if m.Day != "" {
		return m.Day
	}
	if m.Created.IsZero() { // no date known: it counts as today's
		return dayKey(dayNow())
	}
	return dayKey(m.Created)
}

// publicKind is the kind a thread shows the API: an earlier day's lead is "lead.past".
func publicKind(m *threadMeta) string {
	if m.Kind == "lead" && leadDay(m) != dayKey(dayNow()) {
		return authapi.LeadPastKind
	}
	return m.Kind
}

// noteActive records that the thread's log has an event at ms (unix milliseconds). Hold t.mu.
func (t *thread) noteActive(ms int64) {
	if ms <= 0 {
		return
	}
	q := ms / 1000 / 900
	n := len(t.acts)
	if n > 0 && t.acts[n-1] >= q {
		if t.acts[n-1] == q {
			return
		}
		i := sort.Search(n, func(i int) bool { return t.acts[i] >= q }) // out of order: rare
		if t.acts[i] == q {
			return
		}
		t.acts = append(t.acts[:i], append([]int64{q}, t.acts[i:]...)...)
		return
	}
	t.acts = append(t.acts, q)
}

// activeDays maps each local day a thread was created or active on to its last activity that day.
// acts are quarter hours (see noteActive); with none, created and updated stand in for them.
func activeDays(created, updated time.Time, acts []int64, loc *time.Location) map[string]time.Time {
	out := map[string]time.Time{}
	note := func(t time.Time) {
		if t.IsZero() {
			return
		}
		k := t.In(loc).Format(dayLayout)
		if t.After(out[k]) {
			out[k] = t
		}
	}
	note(created)
	if len(acts) == 0 {
		note(updated)
		return out
	}
	for _, q := range acts {
		note(time.Unix(q*900, 0))
	}
	// The last quarter's activity is known to the millisecond.
	if k := updated.In(loc).Format(dayLayout); !updated.IsZero() && !out[k].IsZero() {
		out[k] = updated
	}
	return out
}

// dayLabels names a day as the sidebar does, relative to today.
func dayLabels(date, today string) (label, short, long string) {
	d, err := time.Parse(dayLayout, date)
	if err != nil {
		return date, date, date
	}
	t, _ := time.Parse(dayLayout, today)
	short = strings.ToLower(d.Format("Mon, Jan 2"))
	long = strings.ToLower(d.Format("Monday, January 2"))
	wd := strings.ToLower(d.Weekday().String())
	switch n := int(t.Sub(d).Hours()/24 + 0.5); {
	case n == 0:
		label = "today"
	case n == 1:
		label = "yesterday"
	case n >= 2 && n <= 6:
		label = wd
	case n >= 7 && n <= 13:
		label = "last " + wd
	case d.Year() != t.Year():
		label = strings.ToLower(d.Format("Jan 2, 2006"))
	default:
		label = strings.ToLower(d.Format("Jan 2"))
	}
	return label, short, long
}

// dayThreadInput is what bucketing needs to know about a thread.
type dayThreadInput struct {
	sum              authapi.ThreadSummary
	created, updated time.Time
	acts             []int64
}

// buildDays buckets threads into local days: today first (always there), then every earlier day
// with threads or a lead session, newest first. leads are the lead sessions by day; projects
// names projects and says how their managers are.
func buildDays(in []dayThreadInput, leads map[string]*authapi.DayLead, projects map[string]authapi.DayProject, loc *time.Location, now time.Time) authapi.Days {
	today := now.In(loc).Format(dayLayout)
	byID := map[string]authapi.ThreadSummary{}
	for _, x := range in {
		byID[x.sum.ID] = x.sum
	}
	boss := func(kind string) bool {
		return kind == "manager" || kind == "lead" || kind == authapi.LeadPastKind
	}
	days := map[string]*authapi.Day{}
	get := func(date string) *authapi.Day {
		d := days[date]
		if d == nil {
			d = &authapi.Day{Date: date, Threads: []authapi.DayThread{}, Projects: []authapi.DayProject{}}
			d.Label, d.Short, d.Long = dayLabels(date, today)
			days[date] = d
		}
		return d
	}
	get(today)
	for _, x := range in {
		s := x.sum
		if boss(s.Kind) {
			continue
		}
		if p, ok := byID[s.Parent]; ok && !boss(p.Kind) {
			continue // a thread's sub-agent: it shows under that thread
		}
		for date, last := range activeDays(x.created, x.updated, x.acts, loc) {
			if date > today {
				date = today // a clock ahead of ours
			}
			get(date).Threads = append(get(date).Threads, authapi.DayThread{
				ID: s.ID, Title: cmpOr(s.Title, s.ID), Project: s.Project, Status: s.Status, Archived: s.Archived,
				Authority: s.Authority, Guest: s.Guest, Created: rfc3339(x.created), Last: rfc3339(last), Parent: s.Parent,
				New: !x.created.IsZero() && x.created.In(loc).Format(dayLayout) == date,
			})
		}
	}
	for date, l := range leads {
		if date <= today {
			ld := *l
			ld.ReadOnly = date != today
			get(date).Lead = &ld
		}
	}
	addDayManagers(in, days, today, loc)
	out := authapi.Days{TZ: zoneName(loc), Today: today}
	for _, d := range days {
		sort.SliceStable(d.Threads, func(i, j int) bool {
			if d.Threads[i].Last != d.Threads[j].Last {
				return d.Threads[i].Last > d.Threads[j].Last
			}
			return d.Threads[i].ID > d.Threads[j].ID
		})
		count := map[string]int{}
		for _, t := range d.Threads {
			count[t.Project]++
		}
		for _, mg := range d.Managers { // a project whose manager alone was active that day
			count[mg.Project] += 0
		}
		for id, n := range count {
			p, ok := projects[id]
			if !ok {
				p = authapi.DayProject{ID: id, Name: id}
			}
			if p.Name == "" {
				p.Name = cmpOr(id, "scratch")
			}
			p.Threads = n
			d.Projects = append(d.Projects, p)
		}
		sort.Slice(d.Projects, func(i, j int) bool {
			a, b := d.Projects[i], d.Projects[j]
			if (a.ID == "" || a.ID == "scratch") != (b.ID == "" || b.ID == "scratch") {
				return b.ID == "" || b.ID == "scratch"
			}
			return a.Name < b.Name
		})
		out.Days = append(out.Days, *d)
	}
	sort.Slice(out.Days, func(i, j int) bool { return out.Days[i].Date > out.Days[j].Date })
	return out
}

// goneThread says a thread can't be reached any more: archived, or its guest destroyed or going.
func goneThread(s authapi.ThreadSummary) bool {
	return s.Archived || s.Status == "archived" || s.Status == "destroyed" || s.Status == "destroying"
}

// addDayManagers puts the managers to show on the days there are (see authapi.Day.Managers). A
// project's current manager is its newest one that isn't gone; it shows on the days it was active.
// The others (dead, or replaced by a newer one) stay hidden, unless they still have live worker
// threads: then they show on the days they were active and today, so those threads stay reachable.
// A manager alone doesn't make a day.
func addDayManagers(in []dayThreadInput, days map[string]*authapi.Day, today string, loc *time.Location) {
	live := map[string]int{}    // a manager's live workers, by its id
	current := map[string]int{} // a project's current manager, by index into in
	for i, x := range in {
		s := x.sum
		if s.Kind == "manager" {
			if goneThread(s) || s.Project == "" {
				continue
			}
			j, ok := current[s.Project]
			if !ok || x.created.After(in[j].created) || (x.created.Equal(in[j].created) && s.ID > in[j].sum.ID) {
				current[s.Project] = i
			}
		} else if s.Parent != "" && !goneThread(s) {
			live[s.Parent]++
		}
	}
	for i, x := range in {
		s := x.sum
		if s.Kind != "manager" {
			continue
		}
		j, ok := current[s.Project]
		cur := ok && j == i
		if !cur && live[s.ID] == 0 {
			continue // dead or replaced, with nothing left to reach through it
		}
		mg := authapi.DayManager{ID: s.ID, Project: s.Project, Status: s.Status, Authority: s.Authority, Current: cur, Live: live[s.ID]}
		on := map[string]bool{}
		for date, last := range activeDays(x.created, x.updated, x.acts, loc) {
			date = min(date, today)
			if d := days[date]; d != nil && !on[date] {
				on[date] = true
				m := mg
				m.Last = rfc3339(last)
				d.Managers = append(d.Managers, m)
			}
		}
		if !cur && !on[today] {
			days[today].Managers = append(days[today].Managers, mg)
		}
	}
	for _, d := range days {
		sort.SliceStable(d.Managers, func(a, b int) bool {
			x, y := d.Managers[a], d.Managers[b]
			if x.Project != y.Project {
				return x.Project < y.Project
			}
			if x.Current != y.Current {
				return x.Current
			}
			return x.ID < y.ID
		})
	}
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// days buckets the pack's threads (every authority's) into days.
func (s *server) days(ctx context.Context) (authapi.Days, error) {
	pack, err := s.packSource().Pack(ctx)
	if err != nil {
		return authapi.Days{}, err
	}
	local := map[string]*thread{}
	leads := map[string]*authapi.DayLead{}
	leadAt := map[string]time.Time{}
	s.mu.Lock()
	for id, t := range s.threads {
		local[id] = t
	}
	s.mu.Unlock()
	acts := map[string][]int64{}
	created := map[string]time.Time{}
	updated := map[string]time.Time{}
	for id, t := range local {
		t.mu.Lock()
		acts[id] = append([]int64(nil), t.acts...)
		created[id], updated[id] = t.meta.Created, t.meta.Updated
		if t.meta.Kind == "lead" {
			d := leadDay(&t.meta)
			if t.meta.Created.After(leadAt[d]) {
				leadAt[d] = t.meta.Created
				leads[d] = &authapi.DayLead{ID: t.meta.ID, Status: t.meta.Status}
			}
		}
		t.mu.Unlock()
	}
	me := s.authName()
	var in []dayThreadInput
	managers := map[string]string{}
	for _, a := range pack.Authorities {
		for _, ts := range a.Threads {
			x := dayThreadInput{sum: ts}
			if _, ok := local[ts.ID]; ok && (ts.Authority == me || ts.Authority == "") {
				x.created, x.updated, x.acts = created[ts.ID], updated[ts.ID], acts[ts.ID]
			} else {
				x.created, _ = time.Parse(time.RFC3339, ts.Created)
				x.updated, _ = time.Parse(time.RFC3339, ts.Updated)
			}
			if ts.Kind == "manager" && ts.Status != "destroyed" {
				managers[ts.Project] = ts.Status
			}
			in = append(in, x)
		}
	}
	projects := map[string]authapi.DayProject{}
	for _, p := range s.projectViews() {
		projects[p.ID] = authapi.DayProject{ID: p.ID, Name: p.Name, Manager: cmpOr(p.ManagerStatus, managers[p.ID])}
	}
	for id, st := range managers {
		if _, ok := projects[id]; !ok {
			projects[id] = authapi.DayProject{ID: id, Name: id, Manager: st}
		}
	}
	return buildDays(in, leads, projects, dayZone(), dayNow()), nil
}

// ---- recaps ----

type dayFile struct {
	Date  string        `json:"date"`
	Recap authapi.Recap `json:"recap"`
}

func (s *server) daysDir() string { return filepath.Join(s.dataDir, "days") }

func validDate(date string) bool {
	_, err := time.Parse(dayLayout, date)
	return err == nil && len(date) == len(dayLayout)
}

// savedRecap is the day's recap from disk, if it has one.
func (s *server) savedRecap(date string) (authapi.Recap, bool) {
	if !validDate(date) {
		return authapi.Recap{}, false
	}
	b, err := os.ReadFile(filepath.Join(s.daysDir(), date+".json"))
	if err != nil {
		return authapi.Recap{}, false
	}
	var f dayFile
	if json.Unmarshal(b, &f) != nil || f.Recap.Status != authapi.RecapReady {
		return authapi.Recap{}, false
	}
	return f.Recap, true
}

func (s *server) saveRecap(date string, r authapi.Recap) error {
	if err := os.MkdirAll(s.daysDir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(dayFile{Date: date, Recap: r}, "", "  ")
	return writeFileAtomic(filepath.Join(s.daysDir(), date+".json"), append(b, '\n'))
}

// recaps tracks the recaps being written, so each day is written once at a time.
type recaps struct {
	mu      sync.Mutex
	writing map[string]bool
	failed  map[string]string // the last failure by day; cleared by a retry
	last    string            // the latest past day the background check looked at
}

// recapOf is a day's recap as the API shows it: ready from disk, pending while being written,
// none for today or an empty day. A past day without one starts it when start is set.
func (s *server) recapOf(d authapi.Day, today string, start bool) *authapi.Recap {
	if r, ok := s.savedRecap(d.Date); ok {
		return &r
	}
	if d.Date >= today || (len(d.Threads) == 0 && d.Lead == nil) {
		return &authapi.Recap{Status: authapi.RecapNone}
	}
	s.recap.mu.Lock()
	writing, failed := s.recap.writing[d.Date], s.recap.failed[d.Date]
	s.recap.mu.Unlock()
	if !writing && start {
		s.startRecap(d, false)
		writing = true
	}
	if writing {
		return &authapi.Recap{Status: authapi.RecapPending}
	}
	if failed != "" {
		return &authapi.Recap{Status: authapi.RecapFailed, Error: failed}
	}
	return &authapi.Recap{Status: authapi.RecapNone}
}

// startRecap writes the day's recap in the background, unless it's being written already.
func (s *server) startRecap(d authapi.Day, force bool) bool {
	s.recap.mu.Lock()
	if s.recap.writing == nil {
		s.recap.writing, s.recap.failed = map[string]bool{}, map[string]string{}
	}
	if s.recap.writing[d.Date] {
		s.recap.mu.Unlock()
		return false
	}
	s.recap.writing[d.Date] = true
	delete(s.recap.failed, d.Date)
	s.recap.mu.Unlock()
	go func() {
		defer func() {
			s.recap.mu.Lock()
			delete(s.recap.writing, d.Date)
			s.recap.mu.Unlock()
		}()
		if !force {
			if _, ok := s.savedRecap(d.Date); ok {
				return
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		r := s.writeRecap(ctx, d)
		if err := s.saveRecap(d.Date, r); err != nil {
			log.Printf("day %s: saving the recap: %v", d.Date, err)
			s.recap.mu.Lock()
			s.recap.failed[d.Date] = err.Error()
			s.recap.mu.Unlock()
			return
		}
		d.Recap = &r
		s.hub.publish(authapi.PackEvent{Type: authapi.EventDay, Data: d})
	}()
	return true
}

const recapSystem = `You write the end-of-day recap of a day of software work for its owner, who runs AI coding agents: a lead agent, a manager per project, and worker threads that each do one task in their own sandbox.

You get the day's threads (title, project, status now, and what the thread last said) and the day's conversation with the lead agent, if there was one. Write what shipped (work finished: pushed, merged, answered or done), what's still open (unfinished, failed, waiting on the owner), and what to pick up next (the most useful next steps, concrete).

Reply with JSON only, no prose around it: {"shipped": ["..."], "open": ["..."], "next": ["..."]}. Each item is one short plain sentence (under 120 characters) that names the thread or project. At most 6 items per list; an empty list is fine. Don't invent work that isn't in the input.`

// recapInput is the text a model gets to recap the day.
func (s *server) recapInput(d authapi.Day) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Day: %s (%s)\n\nThreads (%d):\n", d.Long, d.Date, len(d.Threads))
	names := map[string]string{}
	for _, p := range d.Projects {
		names[p.ID] = p.Name
	}
	for _, t := range d.Threads {
		fmt.Fprintf(&b, "- %q · project %s · status %s", t.Title, cmpOr(cmpOr(names[t.Project], t.Project), "none"), t.Status)
		if th := s.get(t.ID); th != nil {
			th.mu.Lock()
			last := th.lastAssistantTextLocked()
			branch := th.meta.Branch
			th.mu.Unlock()
			if branch != "" {
				fmt.Fprintf(&b, " · branch %s", branch)
			}
			if last != "" {
				fmt.Fprintf(&b, "\n  last said: %s", strings.ReplaceAll(clipText(last, 500), "\n", " "))
			}
		}
		b.WriteString("\n")
	}
	if d.Lead != nil {
		if th := s.get(d.Lead.ID); th != nil {
			fmt.Fprintf(&b, "\nThe lead's conversation that day:\n%s\n", clipText(th.condensed(8000), 8000))
		}
	}
	return b.String()
}

// writeRecap writes a day's recap with the model, or puts one together from the threads'
// statuses when the model can't be reached.
func (s *server) writeRecap(ctx context.Context, d authapi.Day) authapi.Recap {
	now := dayNow().UTC().Format(time.RFC3339)
	ask := s.askModel
	if ask == nil {
		ask = s.askAnthropic
	}
	reply, model, err := ask(ctx, recapSystem, s.recapInput(d))
	if err == nil {
		if r, ok := parseRecap(reply); ok {
			r.Status, r.Source, r.Model, r.Generated = authapi.RecapReady, "model", model, now
			r.Text = recapText(r)
			return r
		}
		err = fmt.Errorf("the model's reply wasn't a recap: %q", clipText(reply, 200))
	}
	log.Printf("day %s: recap from the threads' statuses (%v)", d.Date, err)
	r := summaryRecap(d)
	r.Generated = now
	return r
}

// parseRecap reads a model's JSON recap, tolerating a code fence or words around it.
func parseRecap(reply string) (authapi.Recap, bool) {
	i, j := strings.Index(reply, "{"), strings.LastIndex(reply, "}")
	if i < 0 || j < i {
		return authapi.Recap{}, false
	}
	var v struct{ Shipped, Open, Next []string }
	if json.Unmarshal([]byte(reply[i:j+1]), &v) != nil {
		return authapi.Recap{}, false
	}
	clean := func(xs []string) []string {
		var out []string
		for _, x := range xs {
			if x = strings.TrimSpace(x); x != "" && len(out) < 8 {
				out = append(out, clipText(x, 200))
			}
		}
		return out
	}
	r := authapi.Recap{Shipped: clean(v.Shipped), Open: clean(v.Open), Next: clean(v.Next)}
	return r, len(r.Shipped)+len(r.Open)+len(r.Next) > 0
}

// summaryRecap is the recap without a model: finished threads shipped, the rest are open.
func summaryRecap(d authapi.Day) authapi.Recap {
	r := authapi.Recap{Status: authapi.RecapReady, Source: "summary"}
	names := map[string]string{}
	for _, p := range d.Projects {
		names[p.ID] = p.Name
	}
	where := func(t authapi.DayThread) string {
		if n := names[t.Project]; n != "" {
			return " (" + n + ")"
		}
		return ""
	}
	for _, t := range d.Threads {
		switch t.Status {
		case "destroyed", "archived", "destroying":
			r.Shipped = append(r.Shipped, t.Title+where(t))
		case "failed":
			r.Open = append(r.Open, t.Title+where(t)+": failed")
			r.Next = append(r.Next, "look at why "+strconv.Quote(t.Title)+" failed")
		default:
			r.Open = append(r.Open, t.Title+where(t)+": "+t.Status)
			r.Next = append(r.Next, "pick up "+strconv.Quote(t.Title))
		}
	}
	if len(r.Next) > 6 {
		r.Next = r.Next[:6]
	}
	r.Text = recapText(r)
	return r
}

// recapText renders a recap's lists as markdown.
func recapText(r authapi.Recap) string {
	var b strings.Builder
	sec := func(title string, xs []string) {
		if len(xs) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "**%s**\n", title)
		for _, x := range xs {
			fmt.Fprintf(&b, "- %s\n", x)
		}
	}
	sec("Shipped", r.Shipped)
	sec("Still open", r.Open)
	sec("Next", r.Next)
	if b.Len() == 0 {
		return "Nothing to recap."
	}
	return strings.TrimRight(b.String(), "\n")
}

// recapLatest starts the recap of the latest past day with work in it, once per day change.
func (s *server) recapLatest(ds authapi.Days) {
	for _, d := range ds.Days {
		if d.Date >= ds.Today || (len(d.Threads) == 0 && d.Lead == nil) {
			continue
		}
		s.recap.mu.Lock()
		seen := s.recap.last == d.Date
		s.recap.last = d.Date
		s.recap.mu.Unlock()
		if !seen {
			if _, ok := s.savedRecap(d.Date); !ok {
				s.startRecap(d, false)
			}
		}
		return
	}
}

// recapLoop writes the latest past day's recap soon after the authority starts, and after each
// day ends.
func (s *server) recapLoop(ctx context.Context) {
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	wait := time.After(30 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait:
		case <-tick.C:
		}
		if ds, err := s.days(ctx); err == nil {
			s.recapLatest(ds)
		}
	}
}

// ---- handlers ----

func (s *server) handleDays(w http.ResponseWriter, r *http.Request) {
	ds, err := s.days(r.Context())
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && len(ds.Days) > n {
		ds.Days = ds.Days[:n]
	}
	for i := range ds.Days {
		if rc, ok := s.savedRecap(ds.Days[i].Date); ok {
			ds.Days[i].Recap = &rc
		}
	}
	s.recapLatest(ds)
	writeJSONResp(w, 200, ds)
}

// day finds a day by date; a date with nothing in it is an empty day.
func (s *server) day(ctx context.Context, date string) (authapi.Day, string, error) {
	ds, err := s.days(ctx)
	if err != nil {
		return authapi.Day{}, "", err
	}
	for _, d := range ds.Days {
		if d.Date == date {
			return d, ds.Today, nil
		}
	}
	d := authapi.Day{Date: date, Threads: []authapi.DayThread{}, Projects: []authapi.DayProject{}}
	d.Label, d.Short, d.Long = dayLabels(date, ds.Today)
	return d, ds.Today, nil
}

func (s *server) handleDay(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	if !validDate(date) {
		httpErr(w, 400, "the date is YYYY-MM-DD")
		return
	}
	d, today, err := s.day(r.Context(), date)
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	if date > today {
		httpErr(w, 404, "that day hasn't happened yet")
		return
	}
	d.Recap = s.recapOf(d, today, true)
	writeJSONResp(w, 200, d)
}

func (s *server) handleDayRecap(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	if !validDate(date) {
		httpErr(w, 400, "the date is YYYY-MM-DD")
		return
	}
	d, today, err := s.day(r.Context(), date)
	if err != nil {
		httpErr(w, 502, err.Error())
		return
	}
	if date >= today {
		httpErr(w, 409, "a day is recapped once it's over")
		return
	}
	if len(d.Threads) == 0 && d.Lead == nil {
		httpErr(w, 404, "nothing happened that day")
		return
	}
	s.startRecap(d, true)
	d.Recap = &authapi.Recap{Status: authapi.RecapPending}
	writeJSONResp(w, 202, d)
}
