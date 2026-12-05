---
sidebar:
  order: 3
---

# The daily view

rux groups the work by **day**: each day has its own lead session, its threads, and, once it's
over, a recap from the lead. The web app's **ThreadRecap** block draws it ("Needs you", "Today",
then one section per earlier day; `web/src/blocks/recap.tsx`), and any client can read it from the
[API](#api).

(The classic TUI and the old web app had a Daily / All time list built on this; both are gone.
Their shared setting is still the authority's: `rux authority view [daily|all]`, `GET`/`PUT
/api/prefs`, in `~/.rux/prefs.json`.)

## Days

Days are the **authority's local days**: the time zone `rux serve` runs in, or `RUX_TZ` (an IANA name such as `Europe/London`) when it's set.

**A day's threads are the threads created that day, or active that day.** A thread is active when its log has an event in it: a message, a turn, a tool call or a status change. A thread that runs over several days appears on each of them. Managers and the lead don't count as threads; each day's lead session is its own. A thread's sub-agents appear under it, not on their own. Threads on other authorities of a pack count by the day they were created and the day they last changed.

## The lead, every day

**Every day starts a fresh session with the lead.** The first message of a local day, from the lead chat, `POST /api/lead` or `rux agent lead`, starts a new lead thread for the day. An earlier day's lead session is kept read-only: its thread reports kind `lead.past`, and messages to it are refused. Its workers keep reporting to it, and its transcript stays readable.

An earlier day's lead keeps its guest running until every worker it started is done, then goes to sleep the way idle guests do (`rox stop`, whatever `--sleep-after` says). A worker is done when it's idle with no turn in progress and no message waiting, asleep, archived, destroyed or failed. A past lead with no workers sleeps straight away. The authority checks when the day ends (every minute) and whenever the lead or one of its workers changes status. A worker reporting back to a sleeping past lead wakes it like any message does. Once that turn ends and the workers are done, it sleeps again.

## Recaps

A past day gets a **recap** from the lead: what shipped, what's still open, and what to pick up next. It's written once, in the background:

- for the latest earlier day with work in it, soon after the day ends (the authority checks every ten minutes, and when the days are listed);
- for any other day, when it's opened.

A model writes it from the day's threads (title, project, status, and what each last said) and the day's lead conversation, using the authority's model key. With no model, the recap lists the finished threads as shipped and the rest as open. Nothing waits for a recap: a day shows "writing the recap…" until a `day` event on the pack feed brings it. Recaps live in `~/.rux/days/DATE.json`.

## API

Wire types: `internal/rux/authapi/days.go`.

| Request | Answers |
| --- | --- |
| `GET /api/days[?limit=N]` | `Days`: `{tz, today, days}`, today first (always there), then each earlier day with threads or a lead session, newest first. A day's `recap` is there when it's ready. |
| `GET /api/days/{date}` | `Day` with its `recap` (`ready`, `pending`, `none` or `failed`). A past day without one starts writing it. |
| `POST /api/days/{date}/recap` | Writes a past day's recap again (202, `pending`). |
| `POST /api/lead {"text", "model"?, "effort"?}` | Talks to today's lead; the model and effort apply when the message starts the day's session. |

A `Day` is `{date, label, short, long, threads, projects, lead, recap}`. Each thread has its status now, its guest, when it was created, its last activity that day, and `new` when it was created that day.
