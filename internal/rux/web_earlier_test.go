package rux

import (
	"testing"
	"time"
)

// The daily sidebar has no Archived toggle: today's archived threads are under Earlier today (by
// project, muted), not Today, and an earlier day's archived thread stays listed, muted, under its day.
func TestWebEarlierToday(t *testing.T) {
	s, _, _ := testServer(t)
	s.name = "jarvis"
	s.projects = map[string]*project{
		"acme/shop": {ID: "acme/shop", Name: "acme/shop"},
		"acme/docs": {ID: "acme/docs", Name: "acme/docs"},
	}
	now := time.Now()
	mk := func(m threadMeta) *thread {
		m.Token, m.PromptSent = m.ID+"-tok", true
		if m.Updated.IsZero() {
			m.Updated = m.Created
		}
		return taskThread(t, s, m)
	}
	today := now.Add(-30 * time.Minute)
	if today.Day() != now.Day() {
		today = now
	}
	old := now.Add(-72 * time.Hour)
	mk(threadMeta{ID: "live1", Project: "acme/shop", Title: "Live cart fix", Status: "idle", Created: today})
	mk(threadMeta{ID: "arch1", Project: "acme/shop", Title: "Archived spike today", Status: "archived", Archived: true, Created: today})
	mk(threadMeta{ID: "arch2", Project: "acme/docs", Title: "Archived docs pass today", Status: "archived", Archived: true, Created: today})
	mk(threadMeta{ID: "old1", Project: "acme/shop", Title: "Old live work", Status: "destroyed", Created: old})
	mk(threadMeta{ID: "old2", Project: "acme/shop", Title: "Old archived work", Status: "archived", Archived: true, Created: old})
	app, _ := s.routes()

	check := func(p *webPage, width int, phone bool) {
		p.wait("the daily sidebar", `!!document.querySelector(".pack.daily .work-projects") && !!document.querySelector(".daily-earlier")`)
		p.wait("no Archived toggle", `!document.querySelector(".work-archived") && !document.querySelector(".pack-main input[type=checkbox]")`)
		p.wait("Today lists only the live thread", `(() => {
			const today = [...document.querySelectorAll(".work-projects .lrow-w.l2 .ln")].map(e => e.textContent);
			return today.length === 1 && today[0] === "Live cart fix";
		})()`)
		p.wait("Earlier today first in Earlier, with both archived threads by project", `(() => {
			const box = document.querySelector(".daily-earlier"), head = box.firstElementChild;
			if (!head?.matches(".earlier-today") || !head.textContent.includes("Earlier today")) return false;
			const rows = [], projects = [];
			for (let e = head.nextElementSibling; e && !e.matches(".lgap"); e = e.nextElementSibling) {
				if (e.matches(".earlier-project")) projects.push(e.textContent);
				else rows.push(...[...e.querySelectorAll(".lrow-w.archived .ln")].map(x => x.textContent));
			}
			return projects.join() === "acme/docs,acme/shop" || projects.join() === "acme/shop,acme/docs" ?
				rows.sort().join() === "Archived docs pass today,Archived spike today" : false;
		})()`)
		// unfold the older day (it remembers, so only when it's shut)
		p.b.eval(`(() => { const d = [...document.querySelectorAll(".daily-earlier .lday:not(.earlier-today)")].find(x => !x.nextElementSibling?.matches(".earlier-project, a.dnone")); d?.querySelector(".dcaret")?.click(); return true; })()`, new(bool))
		p.wait("the older day's archived thread under its day, muted", `(() => {
			const day = document.querySelector(".daily-earlier .lday:not(.earlier-today)");
			const names = [];
			for (let e = day.nextElementSibling; e && !e.matches(".lgap"); e = e.nextElementSibling)
				names.push(...[...e.querySelectorAll(".lrow-w")].map(x => x.querySelector(".ln").textContent + (x.matches(".archived") ? ":archived" : "")));
			const arch = [...document.querySelectorAll(".lrow-w.archived")].find(x => x.textContent.includes("Old archived work"));
			return names.includes("Old archived work:archived") && names.includes("Old live work") &&
				arch && getComputedStyle(arch.querySelector(".ln")).fontStyle === "italic";
		})()`)
		p.notWiderThan(width)
		p.noErrors()
	}

	p := openWebPage(t, s.userOnly(app), "/#/home/today?view=daily", 1440, 900, false)
	check(p, 1440, false)
	p.b.eval(`document.querySelector(".pack-main").scrollIntoView(), true`, new(bool))
	p.shot("earlier-today-1440.png")
	// opening a thread from Earlier today still works: it opens in the panel, read-only as archived
	p.b.eval(`[...document.querySelectorAll(".earlier-today ~ * .lrow-w.archived .lrow")].find(x => x.textContent.includes("Archived spike today")).click(), true`, new(bool))
	p.wait("the archived thread opens", `location.hash.includes("/t/arch1") && document.querySelector(".daily-earlier .lrow[aria-pressed=true]")?.textContent.includes("Archived spike today")`)

	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 2, "mobile": true})
	p.b.navigate(p.url + "/#/home/today?view=daily")
	check(p, 390, true)
	p.shot("earlier-today-390.png")
	p.b.eval(`document.querySelector(".daily-earlier").scrollIntoView({ block: "start" }), true`, new(bool))
	p.shot("earlier-today-390-earlier.png")
	p.b.eval(`[...document.querySelectorAll(".earlier-today ~ * .lrow-w.archived .lrow")].find(x => x.textContent.includes("Archived spike today")).click(), true`, new(bool))
	p.wait("the archived thread opens on the phone", `location.hash === "#/t/arch1"`)

	// the tree has no toggle and no archived threads
	p.b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1440, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	p.b.navigate(p.url + "/#/home?view=all&layout=tree")
	p.wait("the tree without archived threads or a toggle", `document.querySelectorAll(".tw .pnode").length > 0 && !document.querySelector(".work-archived") &&
		[...document.querySelectorAll(".tw .pnode")].some(n => n.textContent.includes("Live cart fix")) &&
		![...document.querySelectorAll(".tw .pnode")].some(n => n.textContent.includes("Archived"))`)
}
