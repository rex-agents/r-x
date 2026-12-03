package rux

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// atZone pins the day clock to now in loc for the test.
func atZone(t *testing.T, loc *time.Location, now time.Time) {
	t.Helper()
	old := testDay.Swap(&dayPin{now: now, loc: loc})
	t.Cleanup(func() { testDay.Store(old) })
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("no zoneinfo for %s: %v", name, err)
	}
	return loc
}

func TestDayLabels(t *testing.T) {
	today := "2026-11-28" // a saturday
	for date, want := range map[string]string{
		"2026-11-28": "today",
		"2026-11-27": "yesterday",
		"2026-11-26": "thursday",
		"2026-11-22": "sunday",
		"2026-11-21": "last saturday",
		"2026-11-19": "last thursday",
		"2026-11-14": "nov 14",
		"2025-12-30": "dec 30, 2025",
	} {
		if got, _, _ := dayLabels(date, today); got != want {
			t.Errorf("%s: %q, want %q", date, got, want)
		}
	}
	_, short, long := dayLabels("2026-11-27", today)
	if short != "fri, nov 27" || long != "friday, november 27" {
		t.Fatalf("short %q long %q", short, long)
	}
	// Across a daylight-saving change the count of days is still whole.
	if got, _, _ := dayLabels("2026-03-28", "2026-03-30"); got != "saturday" {
		t.Fatalf("across DST: %q", got)
	}
}

// A thread belongs to each local day it was created or active on, in the authority's zone.
func TestActiveDaysTimezones(t *testing.T) {
	// 23:30 UTC on the 27th, then 00:30 UTC on the 28th.
	created := time.Date(2026, 11, 27, 23, 30, 0, 0, time.UTC)
	later := time.Date(2026, 11, 28, 0, 30, 0, 0, time.UTC)
	th := &thread{}
	th.noteActive(created.UnixMilli())
	th.noteActive(later.UnixMilli())
	th.noteActive(later.UnixMilli() + 1000) // same quarter: recorded once
	th.noteActive(created.UnixMilli() + 1000)
	if len(th.acts) != 2 {
		t.Fatalf("acts %v", th.acts)
	}
	keys := func(m map[string]time.Time) string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sortStrings(ks)
		return strings.Join(ks, " ")
	}
	if got := keys(activeDays(created, later, th.acts, time.UTC)); got != "2026-11-27 2026-11-28" {
		t.Fatalf("UTC: %s", got)
	}
	// In Los Angeles both are the afternoon of the 27th.
	if got := keys(activeDays(created, later, th.acts, mustZone(t, "America/Los_Angeles"))); got != "2026-11-27" {
		t.Fatalf("LA: %s", got)
	}
	// In Kathmandu (+5:45) both are the morning of the 28th.
	if got := keys(activeDays(created, later, th.acts, mustZone(t, "Asia/Kathmandu"))); got != "2026-11-28" {
		t.Fatalf("Kathmandu: %s", got)
	}
	// Out-of-order events still land in order.
	th2 := &thread{}
	for _, ms := range []int64{later.UnixMilli(), created.UnixMilli(), later.Add(time.Hour).UnixMilli(), created.UnixMilli()} {
		th2.noteActive(ms)
	}
	if len(th2.acts) != 3 || th2.acts[0] > th2.acts[1] || th2.acts[1] > th2.acts[2] {
		t.Fatalf("out of order: %v", th2.acts)
	}
	// Without activity, created and updated stand in.
	if got := keys(activeDays(created, created.Add(72*time.Hour), nil, time.UTC)); got != "2026-11-27 2026-11-30" {
		t.Fatalf("no acts: %s", got)
	}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func TestBuildDays(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 28, 15, 0, 0, 0, loc)
	at := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, loc) }
	q := func(ts ...time.Time) []int64 {
		th := &thread{}
		for _, x := range ts {
			th.noteActive(x.UnixMilli())
		}
		return th.acts
	}
	in := []dayThreadInput{
		{sum: authapi.ThreadSummary{ID: "w1", Title: "today's", Project: "p1", Status: "running"}, created: at(28, 9), updated: at(28, 14), acts: q(at(28, 9), at(28, 14))},
		{sum: authapi.ThreadSummary{ID: "w2", Title: "carried over", Project: "p2", Status: "idle"}, created: at(27, 10), updated: at(28, 10), acts: q(at(27, 10), at(28, 10))},
		{sum: authapi.ThreadSummary{ID: "w3", Title: "last week", Project: "p1", Status: "destroyed"}, created: at(19, 10), updated: at(19, 11), acts: q(at(19, 10), at(19, 11))},
		{sum: authapi.ThreadSummary{ID: "sub", Title: "sub-agent", Project: "p1", Status: "idle", Parent: "w1"}, created: at(28, 9), updated: at(28, 9)},
		{sum: authapi.ThreadSummary{ID: "m", Title: "manager", Project: "p1", Kind: "manager", Status: "idle"}, created: at(20, 9), updated: at(28, 9)},
		{sum: authapi.ThreadSummary{ID: "byM", Title: "by the manager", Project: "p1", Status: "failed", Parent: "m"}, created: at(27, 9), updated: at(27, 9)},
		{sum: authapi.ThreadSummary{ID: "remote", Title: "remote", Project: "", Status: "idle", Authority: "other"}, created: at(26, 9), updated: at(27, 20)},
	}
	leads := map[string]*authapi.DayLead{"2026-11-27": {ID: "L27", Status: "idle"}, "2026-11-28": {ID: "L28", Status: "running"}}
	projects := map[string]authapi.DayProject{"p1": {ID: "p1", Name: "rex-agents/r-x", Manager: "idle"}, "p2": {ID: "p2", Name: "acme/site"}}
	ds := buildDays(in, leads, projects, loc, now)
	if ds.Today != "2026-11-28" || len(ds.Days) != 4 {
		t.Fatalf("days: %+v", ds)
	}
	ids := func(d authapi.Day) string {
		var s []string
		for _, x := range d.Threads {
			s = append(s, x.ID)
		}
		return strings.Join(s, ",")
	}
	today, yday, thu, last := ds.Days[0], ds.Days[1], ds.Days[2], ds.Days[3]
	if today.Label != "today" || ids(today) != "w1,w2" || today.Lead.ID != "L28" || today.Lead.ReadOnly {
		t.Fatalf("today: %s %+v", ids(today), today)
	}
	if !today.Threads[0].New || today.Threads[1].New {
		t.Fatal("new: w1 was created today, w2 carried over")
	}
	if len(today.Projects) != 2 || today.Projects[0].Name != "acme/site" || today.Projects[1].Manager != "idle" || today.Projects[1].Threads != 1 {
		t.Fatalf("today's projects: %+v", today.Projects)
	}
	if yday.Label != "yesterday" || ids(yday) != "remote,w2,byM" || !yday.Lead.ReadOnly {
		t.Fatalf("yesterday: %s %+v", ids(yday), yday.Lead)
	}
	if thu.Label != "thursday" || ids(thu) != "remote" || thu.Projects[0].Name != "scratch" {
		t.Fatalf("thursday: %s %+v", ids(thu), thu.Projects)
	}
	if last.Label != "last thursday" || ids(last) != "w3" {
		t.Fatalf("last thursday: %+v", last)
	}

	// With nothing at all, today is still there.
	if ds := buildDays(nil, nil, nil, loc, now); len(ds.Days) != 1 || ds.Days[0].Label != "today" || ds.Days[0].Threads == nil {
		t.Fatalf("empty: %+v", ds)
	}
}

// Managers are never a day's threads: the project row stands for the manager. A project whose
// manager alone was active on a day is listed (ManagerActive), a gone manager doesn't count, and
// a replaced manager's live workers are the project's threads like any other. Archived threads
// stay in every day, flagged, so each day can count them.
func TestBuildDaysManagers(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 28, 15, 0, 0, 0, loc)
	at := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, loc) }
	q := func(ts ...time.Time) []int64 {
		th := &thread{}
		for _, x := range ts {
			th.noteActive(x.UnixMilli())
		}
		return th.acts
	}
	th := func(id, proj, kind, status, parent string, archived bool, created time.Time, acts ...time.Time) dayThreadInput {
		return dayThreadInput{sum: authapi.ThreadSummary{ID: id, Title: id, Project: proj, Kind: kind, Status: status, Parent: parent, Archived: archived},
			created: created, updated: acts[len(acts)-1], acts: q(acts...)}
	}
	in := []dayThreadInput{
		// p1: the old manager died but its worker lives on; the new one took over.
		th("m-old", "p1", "manager", "destroyed", "", false, at(25, 9), at(25, 9), at(26, 9)),
		th("w-live", "p1", "", "running", "m-old", false, at(26, 10), at(26, 10), at(27, 10)),
		th("m-new", "p1", "manager", "idle", "", false, at(27, 9), at(27, 9), at(28, 9)),
		// p2: managers on two authorities, and archived workers.
		th("m-gone", "p2", "manager", "destroyed", "", false, at(25, 9), at(26, 9)),
		th("w-arch", "p2", "", "archived", "m-gone", true, at(26, 11), at(26, 11)),
		th("m-cur2", "p2", "manager", "running", "", false, at(27, 12), at(27, 12)),
		th("w-arch2", "p2", "", "archived", "m-cur2", true, at(27, 13), at(27, 13)),
		th("w-arch3", "p1", "", "archived", "m-new", true, at(28, 10), at(28, 10)),
		// p3: only its manager worked today.
		th("m-3", "p3", "manager", "idle", "", false, at(28, 8), at(28, 8)),
	}
	ds := buildDays(in, nil, nil, loc, now)
	type proj struct {
		threads int
		managed bool
	}
	projs := map[string]map[string]proj{}
	ths := map[string][]string{}
	arch := map[string]int{}
	for _, d := range ds.Days {
		projs[d.Date] = map[string]proj{}
		for _, p := range d.Projects {
			projs[d.Date][p.ID] = proj{p.Threads, p.ManagerActive}
		}
		for _, x := range d.Threads {
			ths[d.Date] = append(ths[d.Date], x.ID)
			if x.Archived {
				arch[d.Date]++
			}
		}
	}
	for date, want := range map[string]map[string]proj{
		"2026-11-28": {"p1": {1, true}, "p3": {0, true}},
		"2026-11-27": {"p1": {1, true}, "p2": {1, true}},
		"2026-11-26": {"p1": {1, false}, "p2": {1, false}}, // m-old is gone: w-live is p1's thread
	} {
		if !reflect.DeepEqual(projs[date], want) {
			t.Errorf("%s projects %v, want %v", date, projs[date], want)
		}
	}
	for date, ids := range ths {
		for _, id := range ids {
			if strings.HasPrefix(id, "m-") {
				t.Errorf("%s lists manager %s as a thread", date, id)
			}
		}
	}
	if _, ok := projs["2026-11-25"]; ok {
		t.Error("a day with only managers active on it")
	}
	if arch["2026-11-28"] != 1 || arch["2026-11-27"] != 1 || arch["2026-11-26"] != 1 {
		t.Errorf("archived by day %v", arch)
	}
}

// daysServer has an authority with threads across days, a lead per day, and the day routes.
func daysServer(t *testing.T) (*server, *httptest.Server) {
	t.Helper()
	s, w1, _ := testServer(t)
	now := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	atZone(t, time.UTC, now)
	s.projects = map[string]*project{"p": {ID: "p", Name: "acme/site"}}
	add := func(id, kind, project, status string, created time.Time, events ...time.Time) *thread {
		th, err := openThread(filepath.Join(s.dataDir, "threads", id), &threadMeta{ID: id, Title: id, Token: id + "-tok", Status: status, Kind: kind, Project: project, Backend: "rox", Created: created, Updated: created})
		if err != nil {
			t.Fatal(err)
		}
		th.noteActive(created.UnixMilli())
		for _, e := range events {
			th.noteActive(e.UnixMilli())
		}
		s.threads[id] = th
		return th
	}
	w1.meta.Project, w1.meta.Created = "p", now.Add(-time.Hour)
	w1.noteActive(now.Add(-time.Hour).UnixMilli())
	y := now.Add(-24 * time.Hour)
	add("y1", "", "p", "destroyed", y)
	add("y2", "", "p", "idle", y)
	old := add("Lold", "lead", "", "idle", y)
	old.meta.Day = "2026-11-27"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/days", s.handleDays)
	mux.HandleFunc("GET /api/days/{date}", s.handleDay)
	mux.HandleFunc("POST /api/days/{date}/recap", s.handleDayRecap)
	mux.HandleFunc("POST /api/lead", s.handleLeadMessage)
	mux.HandleFunc("POST /api/threads/{id}/messages", s.handleMessage)
	mux.HandleFunc("GET /api/threads/{id}", s.handleGet)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return s, srv
}

// waitRecap polls the day until its recap is ready.
func waitRecap(t *testing.T, srv *httptest.Server, date string) authapi.Day {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var d authapi.Day
		call(t, "GET", srv.URL+"/api/days/"+date, nil, &d)
		if d.Recap != nil && d.Recap.Status == authapi.RecapReady {
			return d
		}
		if time.Now().After(deadline) {
			t.Fatalf("no recap: %+v", d.Recap)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDaysAPI(t *testing.T) {
	s, srv := daysServer(t)
	var asked atomic.Int32
	var input atomic.Value
	s.askModel = func(ctx context.Context, system, user string) (string, string, error) {
		asked.Add(1)
		input.Store(user)
		return "```json\n{\"shipped\":[\"y1 finished\"],\"open\":[\"y2 waits for review\"],\"next\":[\"review y2\"]}\n```", "claude-test", nil
	}
	var ds authapi.Days
	if code := call(t, "GET", srv.URL+"/api/days", nil, &ds); code != 200 {
		t.Fatalf("GET /api/days: %d", code)
	}
	if ds.Today != "2026-11-28" || ds.TZ != "UTC" || len(ds.Days) != 2 || ds.Days[1].Label != "yesterday" || len(ds.Days[1].Threads) != 2 || ds.Days[1].Lead == nil || !ds.Days[1].Lead.ReadOnly {
		t.Fatalf("days: %+v", ds)
	}
	if len(ds.Days[0].Threads) != 1 || ds.Days[0].Projects[0].Name != "acme/site" {
		t.Fatalf("today: %+v", ds.Days[0])
	}
	// Listing the days started yesterday's recap in the background.
	d := waitRecap(t, srv, "2026-11-27")
	if d.Recap.Source != "model" || d.Recap.Model != "claude-test" || len(d.Recap.Shipped) != 1 || !strings.Contains(d.Recap.Text, "**Still open**\n- y2 waits for review") {
		t.Fatalf("recap: %+v", d.Recap)
	}
	if in, _ := input.Load().(string); !strings.Contains(in, `"y1"`) || !strings.Contains(in, "status destroyed") || !strings.Contains(in, "lead's conversation") {
		t.Fatalf("model input: %s", in)
	}
	if b, err := os.ReadFile(filepath.Join(s.dataDir, "days", "2026-11-27.json")); err != nil || !strings.Contains(string(b), "y1 finished") {
		t.Fatalf("saved: %s %v", b, err)
	}
	// It's written once: reading again doesn't ask again.
	n := asked.Load()
	waitRecap(t, srv, "2026-11-27")
	call(t, "GET", srv.URL+"/api/days", nil, &ds)
	if asked.Load() != n || ds.Days[1].Recap == nil || ds.Days[1].Recap.Status != authapi.RecapReady {
		t.Fatalf("asked again, or the list has no recap: %d %+v", asked.Load(), ds.Days[1].Recap)
	}
	// Today has no recap yet; a day to come isn't there; a bad date is refused.
	call(t, "GET", srv.URL+"/api/days/2026-11-28", nil, &d)
	if d.Recap == nil || d.Recap.Status != authapi.RecapNone || len(d.Threads) != 1 {
		t.Fatalf("today: %+v", d)
	}
	if code := call(t, "GET", srv.URL+"/api/days/2026-11-29", nil, nil); code != 404 {
		t.Fatalf("tomorrow: %d", code)
	}
	if code := call(t, "GET", srv.URL+"/api/days/yesterday", nil, nil); code != 400 {
		t.Fatalf("bad date: %d", code)
	}
	// An empty past day is empty, with nothing to recap.
	call(t, "GET", srv.URL+"/api/days/2026-11-01", nil, &d)
	if len(d.Threads) != 0 || d.Recap.Status != authapi.RecapNone || d.Label != "nov 1" {
		t.Fatalf("empty day: %+v", d)
	}
	// POST .../recap writes it again; today can't be recapped.
	if code := call(t, "POST", srv.URL+"/api/days/2026-11-27/recap", nil, nil); code != 202 {
		t.Fatalf("regenerate: %d", code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for asked.Load() == n && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if asked.Load() == n {
		t.Fatal("regenerate didn't ask the model")
	}
	if code := call(t, "POST", srv.URL+"/api/days/2026-11-28/recap", nil, nil); code != 409 {
		t.Fatalf("recap today: %d", code)
	}
}

// Without a model, the recap is put together from the threads' statuses.
func TestDayRecapWithoutModel(t *testing.T) {
	s, srv := daysServer(t)
	s.askModel = func(ctx context.Context, system, user string) (string, string, error) {
		return "", "", errors.New("no key")
	}
	d := waitRecap(t, srv, "2026-11-27")
	if d.Recap.Source != "summary" || len(d.Recap.Shipped) != 1 || !strings.HasPrefix(d.Recap.Shipped[0], "y1") || len(d.Recap.Open) != 1 || !strings.Contains(d.Recap.Next[0], `"y2"`) {
		t.Fatalf("summary recap: %+v", d.Recap)
	}
	if !strings.Contains(d.Recap.Text, "**Shipped**\n- y1 (acme/site)") {
		t.Fatalf("text: %q", d.Recap.Text)
	}
}

func TestParseRecap(t *testing.T) {
	if _, ok := parseRecap("I can't"); ok {
		t.Fatal("prose parsed")
	}
	if _, ok := parseRecap(`{"shipped":[],"open":[" "],"next":[]}`); ok {
		t.Fatal("empty recap parsed")
	}
	r, ok := parseRecap(`Here: {"shipped":["a"],"open":[],"next":["b"]} done`)
	if !ok || r.Shipped[0] != "a" || r.Next[0] != "b" {
		t.Fatalf("%+v %v", r, ok)
	}
}

// Every local day starts a fresh lead session; an earlier day's is read-only.
func TestDailyLead(t *testing.T) {
	s, srv := daysServer(t)
	old := s.get("Lold")
	if s.leadThread() != nil {
		t.Fatal("yesterday's lead is today's lead")
	}
	var v threadMeta
	call(t, "GET", srv.URL+"/api/threads/Lold", nil, &v)
	if v.Kind != authapi.LeadPastKind {
		t.Fatalf("yesterday's lead shows kind %q", v.Kind)
	}
	if sum := s.summaryOf(old); sum.Kind != authapi.LeadPastKind || sum.Created == "" {
		t.Fatalf("summary: %+v", sum)
	}
	var e struct{ Error string }
	if code := call(t, "POST", srv.URL+"/api/threads/Lold/messages", map[string]string{"text": "hi"}, &e); code != 409 || !strings.Contains(e.Error, "read-only") {
		t.Fatalf("message to yesterday's lead: %d %q", code, e.Error)
	}
	// Today's lead, started today, is the lead.
	today, err := openThread(filepath.Join(s.dataDir, "threads", "Lnew"), &threadMeta{ID: "Lnew", Kind: "lead", Status: "idle", Created: dayNow(), Day: dayKey(dayNow())})
	if err != nil {
		t.Fatal(err)
	}
	s.threads["Lnew"] = today
	if s.leadThread() != today || s.summaryOf(today).Kind != "lead" {
		t.Fatal("today's lead isn't the lead")
	}
	// At midnight it becomes yesterday's.
	atZone(t, time.UTC, dayNow().Add(12*time.Hour))
	if s.leadThread() != nil || s.summaryOf(today).Kind != authapi.LeadPastKind {
		t.Fatal("after midnight the lead is still today's")
	}
	// In a zone where it's still the 28th, it's today's.
	atZone(t, mustZone(t, "America/Los_Angeles"), dayNow())
	today.meta.Day = ""
	if s.leadThread() != today {
		t.Fatal("LA: the lead started on the 28th isn't today's")
	}
}
