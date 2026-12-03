package rux

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

// headerJS measures the chat header: whether the back link, the title and the actions (⋯, ⓘ)
// share one row, whether the title stays clear of them, the actions' touch targets and the title's
// size.
const headerJS = `(() => {
  const hd = document.querySelector("#hdr > .thdr");
  if (!hd) return { err: "no header" };
  const vis = e => !!e && e.getClientRects().length > 0 && e.offsetWidth > 0;
  const r = e => e.getBoundingClientRect();
  const back = hd.querySelector(":scope > .back"), title = hd.querySelector(".title");
  const acts = [...hd.querySelectorAll(".menu > .icon-btn, .thread-info, .agent-details-toggle")].filter(vis);
  if (!vis(back) || !vis(title)) return { err: "no back or title" };
  const t = r(title), ctl = [back, ...acts].map(r);
  return {
    oneRow: ctl.every(b => b.top < t.bottom && b.bottom > t.top) && acts.every(a => Math.abs(r(a).top - r(acts[0]).top) < 1),
    clear: ctl.every(b => b.right <= t.left + 0.5 || b.left >= t.right - 0.5),
    targets: acts.every(a => r(a).width >= 44 && r(a).height >= 44),
    inView: [back, title, ...acts].every(e => r(e).left >= 0 && r(e).right <= innerWidth + 0.5),
    actions: acts.map(a => a.closest(".menu") ? "more" : "info"),
    height: Math.round(r(hd).height),
    titleSize: getComputedStyle(title).fontSize,
    truncated: title.scrollWidth > title.clientWidth,
    back: back.textContent.trim(),
  };
})()`

type headerShape struct {
	Err       string
	OneRow    bool
	Clear     bool
	Targets   bool
	InView    bool
	Actions   []string
	Height    int
	TitleSize string
	Truncated bool
	Back      string
}

// The chat header on a phone is one row, like a native navigation bar: the back chevron and its
// label, the title centred and cut short before it reaches them, and ⋯ and ⓘ side by side with 44px
// targets. For a thread with a long and a short title, one without a branch, a manager (its
// + thread moves into ⋯), the lead, a task's agent and a guest watching; and at a tablet's width.
func TestWebPhoneChatHeader(t *testing.T) {
	s, _ := taskDemo(t)
	now := time.Now()
	mk := func(m threadMeta) {
		m.Token, m.PromptSent, m.Backend, m.Connected, m.Model, m.Created = m.ID+"-tok", true, "rox", true, "opus", now.Add(-time.Hour)
		if m.Project == "" {
			m.Project = "acme/shop"
		}
		th := taskThread(t, s, m)
		appendAt(th, now.Add(-time.Minute), `{"type":"rux_user","text":"Hello"}`)
	}
	const longTitle = `Web: replace Archived toggle with "Earlier today" and a search over every past thread`
	mk(threadMeta{ID: "L1", Title: longTitle, Branch: "main", Status: "running"})
	mk(threadMeta{ID: "S1", Title: "Fix login", Branch: "fix/login", Status: "idle"})
	mk(threadMeta{ID: "N1", Title: "No branch", Status: "idle"})
	mk(threadMeta{ID: "M", Kind: "manager", Title: "acme/shop", Branch: "main", Status: "idle"})
	mk(threadMeta{ID: "LEAD", Kind: "lead", Day: now.Format("2006-01-02"), Title: "lead", Project: "-", Status: "idle"})
	app, _ := s.routes()
	p := openWebPage(t, s.userOnly(app), "/#/t/S1", 390, 844, true)

	// open goes to hash in the same page (a fresh load each time runs out of Chrome's connections
	// to the server, each page's event streams lingering) and waits for its header.
	open := func(hash, title, ready string) {
		t.Helper()
		p.b.eval(`location.hash = `+strconv.Quote(hash), nil)
		p.wait(hash, `(document.querySelector(".apanel-f")?.contentDocument || document).querySelector("#hdr .title")?.textContent === `+strconv.Quote(title)+` && `+ready)
		time.Sleep(200 * time.Millisecond)
	}
	measure := func(what string, actions int) headerShape {
		t.Helper()
		var str string
		p.b.eval(`JSON.stringify(`+headerJS+`)`, &str)
		var h headerShape
		json.Unmarshal([]byte(str), &h)
		if h.Err != "" || !h.OneRow || !h.Clear || !h.Targets || !h.InView || len(h.Actions) != actions || h.Height > 60 {
			t.Errorf("%s: the header isn't one clean row: %s", what, str)
		}
		return h
	}
	header := `document.querySelector("#hdr .thread-phone-status")?.textContent.length > 0`

	open("#/t/L1", longTitle, header)
	h := measure("a long title", 2)
	if !h.Truncated || h.TitleSize != "17px" || h.Back != "Today" || h.Actions[0] != "more" || h.Actions[1] != "info" {
		t.Errorf("a long title: want it cut short at 17px, with ‹ Today and ⋯ then ⓘ: %+v", h)
	}
	p.notWiderThan(390)
	p.shot("phone-header-long.png")
	// ⋯ opens the menu, inside the screen; ⓘ opens the details sheet.
	p.b.eval(`document.querySelector("#hdr .menu > .icon-btn").click()`, nil)
	p.wait("the ⋯ menu", `(() => { const m = document.querySelector("#hdr .menu-pop"); if (!m) return false; const r = m.getBoundingClientRect(); return r.left >= 0 && r.right <= innerWidth && m.innerText.includes("archive"); })()`)
	p.b.eval(`document.body.click()`, nil)
	p.wait("the ⋯ menu closes", `!document.querySelector("#hdr .menu-pop")`)
	p.b.eval(`document.querySelector("#hdr .thread-info").click()`, nil)
	p.wait("the ⓘ sheet", `document.querySelector(".thread-sheet[open] h2")?.textContent === "Thread details"`)
	p.b.eval(`document.querySelector(".thread-sheet[open] header button").click()`, nil)

	open("#/t/S1", "Fix login", header)
	if h := measure("a short title", 2); h.Truncated {
		t.Errorf("a short title is cut short: %+v", h)
	}
	p.shot("phone-header-short.png")
	open("#/t/N1", "No branch", header)
	measure("no branch", 2)
	if got := p.text("#hdr .thread-phone-status"); strings.Count(got, " · ") != 1 || !strings.HasSuffix(got, " · opus") {
		t.Errorf("no branch: the status line is %q", got)
	}

	open("#/p/acme%2Fshop", "acme/shop", header)
	measure("a manager", 2)
	p.shot("phone-header-manager.png")
	p.b.eval(`document.querySelector("#hdr .menu > .icon-btn").click()`, nil)
	p.wait("the manager's new thread in ⋯", `[...document.querySelectorAll("#hdr .menu-pop button")].some(b => b.textContent === "new thread")`)
	p.b.eval(`[...document.querySelectorAll("#hdr .menu-pop button")].find(b => b.textContent === "new thread").click()`, nil)
	p.wait("a new thread in the project", `location.hash === "#/new/p/acme%2Fshop"`)

	open("#/t/LEAD", "lead", header)
	measure("the lead", 2)

	open("#/t/T/a/impl-claude", "impl-claude", `document.querySelector("#hdr .agent-chat-header .thread-phone-status")?.textContent.length > 0`)
	if h := measure("a task's agent", 2); h.Back != "Task" {
		t.Errorf("a task's agent: the back link says %q", h.Back)
	}
	p.shot("phone-header-agent.png")
	p.b.eval(`document.querySelector("#hdr .agent-details-toggle").click()`, nil)
	p.wait("the agent's ⓘ sheet", `!!document.querySelector(".agent-sheet[open]")`)

	// a tablet: the same row, the title with room to spare
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 834, "height": 1194, "deviceScaleFactor": 2, "mobile": true})
	time.Sleep(300 * time.Millisecond)
	open("#/t/L1", longTitle, header)
	measure("834 wide", 2)
	p.shot("tablet-header.png")

	// a computer: the header as it was, with no ⓘ and no label on the back link
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	time.Sleep(300 * time.Millisecond)
	open("#/t/S1", "Fix login", "true")
	var desk string
	p.b.eval(`(() => { const d = document.querySelector(".apanel-f")?.contentDocument || document; return [!!d.querySelector("#hdr .thread-info")?.offsetWidth, !!d.querySelector("#hdr .back-label"), getComputedStyle(d.querySelector("#hdr > .thdr")).display].join() })()`, &desk)
	if desk != "false,false,flex" {
		t.Errorf("on a computer the header changed: %s", desk)
	}

	// a guest watching: no ⋯ (only the owner's actions are in it), "watching" in the status line
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	time.Sleep(300 * time.Millisecond)
	p.b.eval(`ME = { role: "guest", login: "friend" }`, nil) // as /api/me says to a friend the thread is shared with
	open("#/t/L1", longTitle, `document.querySelector("#hdr .thread-phone-status")?.textContent.startsWith("watching")`)
	measure("a guest", 1)
	p.shot("phone-header-guest.png")
	p.noErrors()
}
