---
sidebar:
  order: 3
---

# The daily view

The list in the web app and the authority TUI has two views. **Daily**, the default, shows today: today's lead, the projects with threads today, and earlier days one row each. **All time** is the full list: the lead, every project and every thread.

The Work view switcher offers Daily (calendar), All time (list), and Tree. On desktop, it sits beside the sidebar collapse button. The expand button appears beside the toolbar title when the sidebar is collapsed. Drag the sidebar or thread details divider to resize it. You can also focus a divider and use the arrow keys. Widths are saved in the browser. New project, Monitor, and Settings sit in the sidebar footer. Expanding an Earlier day groups its threads by project.

Pick one with the filter button at the top right of the list (`y` in the list, in the web app and the TUI), in the web app's settings, or from a terminal:

```
rux authority view          # view: daily
rux authority view all
rux authority view daily
```

The choice is the authority's (`GET`/`PUT /api/prefs`, `{"view": "daily"|"all"}`, in `~/.rux/prefs.json`), so every screen shares it. A change made anywhere redraws the others, the way the tree setting does. The web app also keeps the last value locally, so its first paint is already right.

## Days

Days are the **authority's local days**: the time zone `rux serve` runs in, or `RUX_TZ` (an IANA name such as `Europe/London`) when it's set.

**A day's threads are the threads created that day, or active that day.** A thread is active when its log has an event in it: a message, a turn, a tool call or a status change. A thread that runs over several days appears on each of them. Managers and the lead don't count as threads; each day's lead session is its own. A thread's sub-agents appear under it, not on their own. Threads on other authorities of a pack count by the day they were created and the day they last changed.

The sidebar shows:

- **TODAY**: the lead, "today's lead", with its session state and how many threads are working.
- **TODAY'S PROJECTS**: each project with threads today (or whose manager worked today), with its manager's status, its thread count and today's threads under it. The project's row stands for its manager: a project has one manager, which is never listed as a thread, and a replaced manager's live workers move to the new one (they show as the project's threads).
- **EARLIER**: one row per earlier day with threads ("yesterday", "thursday", "last thursday", "nov 12"…), with its thread count and the projects it touched. A row unfolds into that day's threads with their project and status (a removed thread reads "done").

## The lead, every day

**Every day starts a fresh session with the lead.** The first message of a local day, from the today pane, `POST /api/lead` or `rux agent lead`, starts a new lead thread for the day. An earlier day's lead session is kept read-only: its thread reports kind `lead.past`, and messages to it are refused. Its workers keep reporting to it, and its transcript stays readable.

An earlier day's lead keeps its guest running until every worker it started is done, then goes to sleep the way idle guests do (`rox stop`, whatever `--sleep-after` says). A worker is done when it's idle with no turn in progress and no message waiting, asleep, archived, destroyed or failed. A past lead with no workers sleeps straight away. The authority checks when the day ends (every minute) and whenever the lead or one of its workers changes status. A worker reporting back to a sleeping past lead wakes it like any message does. Once that turn ends and the workers are done, it sleeps again.

The **today pane** (the lead selected) has the date, the chips (session, threads today, working now), a composer to the lead with harness, model and effort pickers, and suggestions. Its YESTERDAY card shows the latest earlier day; "pick up where yesterday left off" sends the lead that day's recap and what's still open. Its TODAY SO FAR cards show today's threads. Once the lead has a session, selecting the lead shows its conversation; select it again for the today pane.

## Recaps

A past day gets a **recap** from the lead: what shipped, what's still open, and what to pick up next. It's written once, in the background:

- for the latest earlier day with work in it, soon after the day ends (the authority checks every ten minutes, and when the days are listed);
- for any other day, when it's opened.

A model writes it from the day's threads (title, project, status, and what each last said) and the day's lead conversation, using the authority's model key. With no model, the recap lists the finished threads as shipped and the rest as open. Nothing waits for a recap: a day shows "writing the recap…" until a `day` event on the pack feed brings it. Recaps live in `~/.rux/days/DATE.json`.

The **past-day pane** has the day's tiles (threads, projects, lead session), the recap, the day's threads by project, and "bring this into today", which sends today's lead the recap and what's still open. Its composer asks the lead about that day, with the day's recap and threads as context.

## API

Wire types: `internal/rux/authapi/days.go`.

| Request | Answers |
| --- | --- |
| `GET /api/days[?limit=N]` | `Days`: `{tz, today, days}`, today first (always there), then each earlier day with threads or a lead session, newest first. A day's `recap` is there when it's ready. |
| `GET /api/days/{date}` | `Day` with its `recap` (`ready`, `pending`, `none` or `failed`). A past day without one starts writing it. |
| `POST /api/days/{date}/recap` | Writes a past day's recap again (202, `pending`). |
| `POST /api/lead {"text", "model"?, "effort"?}` | Talks to today's lead; the model and effort apply when the message starts the day's session. |

A `Day` is `{date, label, short, long, threads, projects, lead, recap}`. Each thread has its status now, its guest, when it was created, its last activity that day, and `new` when it was created that day.
