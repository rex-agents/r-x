---
sidebar:
  order: 11
---

# Schedules

A schedule is a cron on an authority. Each time it fires, it does one of two things:

- **An action**: it runs one of a project's [actions](actions.md) on the authority's host.
- **A thread**: it starts a thread in a project with a fixed prompt, like `rux thread start`.

You set schedules up with `rux schedule`, or by asking the lead, which has a `schedules` tool.

```sh
rux schedule add --name triage --cron "0 9 * * mon-fri" --project acme/app \
  --prompt "Triage the issues opened since yesterday: label them, and report the urgent ones."
rux schedule add --name publish --cron @daily --project acme/app --action itch-publish --arg channel=beta
rux schedule ls
rux schedule run triage          # fire it now; it keeps its schedule
rux schedule pause triage        # and resume triage
rux schedule edit triage --cron "30 8 * * mon-fri"
rux schedule rm publish
```

## Changing and removing them

`rux schedule edit ID|NAME` changes only the flags you give it (aliases `set` and `change`):

```sh
rux schedule edit triage --cron "30 8 * * mon-fri" --prompt "…"   # new time and prompt
rux schedule edit publish --arg channel=stable                    # sets one argument, keeps the rest
rux schedule edit publish --drop-arg channel                      # removes one argument
rux schedule edit triage --clear title,model                      # back to the name and the project's model
rux schedule edit triage --action itch-publish --arg channel=beta # now an action instead of a thread
rux schedule rm triage                                            # remove it (aliases remove, delete)
```

`--clear` empties `name`, `title`, `model`, `effort` or `args`. The cron, project, prompt and action can be changed but not cleared. Giving `--action` turns a thread schedule into an action schedule, and its prompt, title, model and effort go. Giving `--prompt` does the reverse, and the action and its arguments go. An edit that would leave the schedule invalid (a bad cron, an action the project hasn't turned on) is refused and changes nothing. Its next time is worked out again from the new cron. `pause` and `resume` stop and restart it without changing anything else.

The lead does the same with its tool: `update` with the fields to change, `drop_args` and `clear`, and `remove`.

## When they fire

`--cron` takes five cron fields (minute, hour, day of month, month, day of week) in the host's local time. Fields take `*`, numbers, ranges, steps and lists, and month and day names: `*/15 * * * *` is every 15 minutes, `0 9 * * mon-fri` is 9:00 on weekdays, `0 0 1,15 * *` is midnight on the 1st and 15th. When both the day of month and the day of week are restricted, either one matching fires it, as in cron. The macros `@hourly`, `@daily`, `@weekly`, `@monthly` and `@yearly` work too, and so does `@every DURATION` (at least `1m`), which counts from the last run.

The authority checks every 15 seconds. A time that passes while the authority is down is skipped, not caught up.

A schedule doesn't pile up runs. If the thread it last started is still working (provisioning, starting, running or [native](rex.md#the-native-harness)), or its last action run hasn't ended, it skips that turn. `rux schedule ls` shows the skip as its last run.

## Which authority keeps them

The pack's leader keeps and fires schedules, unless `--authority NAME` (or the tool's `authority`) names another member. An authority that isn't the leader forwards the request to the right one over the pack's authenticated channel (`POST /quorum/schedules`). Outside a pack, the local authority keeps them. If the pack has no leader at the moment, a request that names no authority is refused with 503.

Each authority stores its schedules in `schedules.json` in its data directory. The project has to exist on the authority that keeps the schedule.

## Actions

The action has to be installed on that authority's host and turned on for the project. Its arguments come from repeated `--arg NAME=VALUE` flags. File arguments can't be scheduled, because no guest is there to send the files.

The run happens in a thread, as an action run always does: the project manager's thread, or the lead's if the project has no manager. Its run card and output show in that thread. That agent gets a message when the run ends, with its result. If there's neither thread, the run fails and says so.

The action's [approval](actions.md) still applies. An `ask` action runs at once only if the project always allows it. Otherwise the approval card waits in that thread, just as it does when an agent asks. An `every-run` action asks every time.

## Threads

A thread schedule starts a thread in its project with `--prompt`, and optionally `--title` (default: the schedule's name), `--model` and `--effort` (default: the project's). Like any thread you start, the pack places it, and it shows in the project's thread list.

## The lead's tool

The lead's `schedules` tool takes `op` (`list`, `add`, `update`, `pause`, `resume`, `remove`, `run`), plus `id` (an id or name), the schedule's fields, and for `update` `clear` and `drop_args`. Only the lead has it; other agents are refused. Schedules the lead adds show `created_by: lead`. The lead's prompt tells it to add a schedule only when you ask for one, and to confirm it back in plain words.

## API

| Call | Answer |
| --- | --- |
| `GET /api/schedules[?authority=NAME]` | The schedules, as `authapi.Schedule`: `id`, `name`, `cron`, `kind` (`action` or `thread`), `project`, `authority`, `paused`, `action` and `args`, or `prompt`, `title`, `model` and `effort`, plus `created_by`, `next` and `last` (`at`, `state` (`started`, `skipped` or `failed`), `detail`, `thread`, `run`, `manual`). |
| `POST /api/schedules` with `authapi.ScheduleOp` `{"op", "id", "schedule", "authority", "clear", "drop_args"}` | `add`, `update`, `pause`, `resume` and `remove` answer with the schedule; `run` with the `ScheduleRun`; `list` with the list. On `update`, `clear` and `drop_args` apply first, then `schedule`'s fields that are set; its `args` merge by name, and a different `kind` drops the old kind's fields. |

Action runs started by a schedule also add a `rux_schedule` event (`schedule`, `name`, `action`, `run`) to the thread they run in.
