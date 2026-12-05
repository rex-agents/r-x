// The data a workspace can draw: named, allowlisted endpoints of the rux API, so an agent can
// design its own UI for live data instead of choosing a fixed widget. A workspace declares
// "sources" (shell/setup.ts sourceSchema); each one reads an endpoint below, or reshapes another
// source, and lands in json-render state at /data/<name>, where specs read it with $state,
// repeat ("repeat": {"statePath": "/data/<name>"}) and $item. The "api" action calls the writes.
//
// This file is the one list: guide.json carries it (scripts/guide-entry.ts, as "data"), the Go
// side reads it from there to check sources and fetch them in the terminal (internal/rux/wsdata),
// and the composer's prompt is written from it (dataGuide). Adding an endpoint is one entry here.
//
// Fields are described as "type: meaning" so the agent knows what it can show, sort and filter.

/** A read: GET path (with {param} placeholders), optionally narrowed to a part of the response. */
export type ReadEndpoint = {
  path: string;
  /** A JSON pointer into the response: the part the source holds ("/guests" of the overview). */
  at?: string;
  /** What fills each {param} in the path. */
  params?: Record<string, string>;
  /** A list (rows to repeat, filter and sort) or one object. */
  shape: "list" | "object";
  /** The default poll in seconds, and the fastest a source may ask for. */
  poll: number;
  minPoll: number;
  description: string;
  /** The row's (or the object's) fields. */
  fields: Record<string, string>;
};

/** A write: what the "api" action may call. Destructive ones ask the person first. */
export type WriteEndpoint = {
  method: "POST" | "PUT" | "PATCH" | "DELETE";
  path: string;
  params?: Record<string, string>;
  /** The JSON body's fields (the action's "body"). */
  body?: Record<string, string>;
  description: string;
  confirm?: boolean;
  /** The reads it changes, refreshed when it succeeds. */
  refreshes: string[];
};

const THREAD_FIELDS = {
  id: "string: the thread id (selecting it: /selection/thread)",
  title: "string: what it's about",
  status: "string: provisioning|starting|waking|running|working|idle|asleep|failed|lost|done",
  connected: "boolean: its agent is connected (idle + connected = waiting for you)",
  project: "string: the project id",
  kind: "string: \"lead\" for the person's lead, \"manager\" for a project's manager, else a job",
  parent: "string: the thread that started it (sub-agents)",
  repo: "string: the repository", branch: "string: its branch", guest: "string: the guest it runs in",
  provider: "string: claude-code, codex, anthropic or openai",
  cost: "number: USD spent", tokens: "number: tokens used",
  created: "time: when it started", updated: "time: its last activity",
  last: "string: the last thing it said, one line",
  archived: "boolean: archived",
};

export const READS = {
  threads: {
    path: "/api/threads", shape: "list", poll: 4, minPoll: 2,
    description: "This authority's threads (jobs, the lead, managers), newest first.",
    fields: THREAD_FIELDS,
  },
  packThreads: {
    path: "/api/threads?authority=all", shape: "list", poll: 10, minPoll: 5,
    description: "Every authority's threads in the pack, with which authority runs each.",
    fields: { ...THREAD_FIELDS, authority: "string: the authority running it", cost_today: "number: USD spent today", cost_week: "number: USD this week" },
  },
  thread: {
    path: "/api/threads/{thread}", shape: "object", poll: 4, minPoll: 2,
    params: { thread: "a thread id, usually {\"$state\": \"/selection/thread\"}" },
    description: "One thread: everything threads has for it, plus usage.",
    fields: { ...THREAD_FIELDS, "usage/usd_today": "number: USD today", "usage/requests": "number: model requests" },
  },
  subAgents: {
    path: "/api/threads/{thread}/agents", at: "/agents", shape: "list", poll: 5, minPoll: 2,
    params: { thread: "the task's thread id" },
    description: "A task thread's sub-agents.",
    fields: { id: "string: the sub-agent's thread id", name: "string: its name", role: "string: its role", title: "string: what it's doing", status: "string: as a thread's", cost: "number: USD", tokens: "number", turns: "number: turns taken", replied: "time: its last reply" },
  },
  projects: {
    path: "/api/projects", shape: "list", poll: 30, minPoll: 10,
    description: "Projects, each with how many threads it has.",
    fields: { id: "string: the project id (threads' project)", name: "string: its name", threads: "number: threads", active: "number: threads running now", activity: "time: its last activity", created: "time", updated: "time" },
  },
  guests: {
    path: "/api/overview", at: "/guests", shape: "list", poll: 5, minPoll: 2,
    description: "The host's guests (VMs and containers the threads run in).",
    fields: { name: "string: the guest", phase: "string: running|stopped|asleep|…", project: "string: its project", cpu: "number: CPU % (100 = one core)", mem_bytes: "number: memory used (bytes)", mem_limit: "number: memory limit (bytes)", procs: "number: processes", connected: "boolean: its agent is connected", streaming: "boolean: an answer is streaming" },
  },
  host: {
    path: "/api/overview", at: "/host", shape: "object", poll: 5, minPoll: 2,
    description: "This machine.",
    fields: { name: "string: its name", cpus: "number: CPU cores", mem_bytes: "number: memory (bytes)", load: "number[]: load averages (1, 5, 15 min)" },
  },
  today: {
    path: "/api/overview", at: "/usage", shape: "object", poll: 10, minPoll: 5,
    description: "Today's totals.",
    fields: { today_turns: "number: agent turns today", today_cost: "number: USD today", today_tools: "number: tool calls today", today_threads: "number: threads active today", hourly: "number[]: turns per hour, the last 24" },
  },
  devices: {
    path: "/api/overview", at: "/devices", shape: "list", poll: 15, minPoll: 5,
    description: "The person's devices with rux open.",
    fields: { name: "string", os: "string", online: "boolean", self: "boolean: this one", viewing: "boolean: looking at rux now" },
  },
  authorities: {
    path: "/api/pack", at: "/authorities", shape: "list", poll: 15, minPoll: 5,
    description: "The pack's authorities (machines running rux together).",
    fields: { name: "string", status: "string: ok|down|…", url: "string", local: "boolean: this one", started: "time", "host/cpus": "number", "host/load": "number", "host/guests_used": "number", "host/guests_max": "number" },
  },
  activityDays: {
    path: "/api/next/metrics", at: "/days", shape: "list", poll: 60, minPoll: 30,
    description: "Agent turns per day, oldest first (a chart's series).",
    fields: { date: "string: YYYY-MM-DD", label: "string: a short day label", turns: "number" },
  },
  activityHours: {
    path: "/api/next/metrics", at: "/hours", shape: "list", poll: 60, minPoll: 30,
    description: "Agent turns per hour, the last day.",
    fields: { t: "number: the hour (unix ms)", label: "string", turns: "number" },
  },
  projectActivity: {
    path: "/api/next/metrics", at: "/projects", shape: "list", poll: 60, minPoll: 30,
    description: "Agent turns per project.",
    fields: { project: "string: the project id", turns: "number" },
  },
  hostHistory: {
    path: "/api/next/metrics", at: "/hosts", shape: "list", poll: 30, minPoll: 30,
    description: "Each host's last 6 hours, sampled every 30s: lists to chart (labels with load, mem or guests).",
    fields: { host: "string: the host", labels: "string[]: sample times", load: "number[]: CPU load %", mem: "number[]: memory used %", guests: "number[]: guests running", samples: "number: how many samples" },
  },
  usageWindows: {
    path: "/api/next/metrics", at: "/usage/windows", shape: "list", poll: 60, minPoll: 30,
    description: "Subscription usage windows (how much of each limit is used).",
    fields: { name: "string: the window (5h, weekly…)", pct: "number: % used", resets: "string: when it resets" },
  },
  skills: {
    path: "/api/skills", at: "/skills", shape: "list", poll: 60, minPoll: 30,
    description: "The agents' skills.",
    fields: { name: "string", title: "string", description: "string", on: "boolean: turned on", source: "string: where it comes from", files: "number" },
  },
  models: {
    path: "/api/models", at: "/models", shape: "list", poll: 300, minPoll: 60,
    description: "The models a thread can use.",
    fields: { value: "string: its id", name: "string", description: "string" },
  },
  repos: {
    path: "/api/repos", at: "/repos", shape: "list", poll: 300, minPoll: 60,
    description: "The person's GitHub repositories (empty without GitHub).",
    fields: { name: "string: owner/name", description: "string", private: "boolean", pushed: "time: last push", default_branch: "string" },
  },
} satisfies Record<string, ReadEndpoint>;

export const WRITES = {
  sendMessage: {
    method: "POST", path: "/api/threads/{thread}/messages", params: { thread: "the thread id" }, body: { text: "string: the message" },
    description: "Send a thread a message (as the person).", refreshes: ["threads", "thread"],
  },
  interrupt: {
    method: "POST", path: "/api/threads/{thread}/interrupt", params: { thread: "the thread id" },
    description: "Stop what a thread is doing now.", refreshes: ["threads", "thread"],
  },
  wake: { method: "POST", path: "/api/threads/{thread}/wake", params: { thread: "the thread id" }, description: "Wake an asleep thread.", refreshes: ["threads", "thread", "guests"] },
  sleep: { method: "POST", path: "/api/threads/{thread}/sleep", params: { thread: "the thread id" }, description: "Put a thread's guest to sleep.", refreshes: ["threads", "thread", "guests"] },
  archive: {
    method: "POST", path: "/api/threads/{thread}/archive", params: { thread: "the thread id" }, body: { archived: "boolean: true to archive (default), false to bring back" },
    description: "Archive a thread.", confirm: true, refreshes: ["threads", "packThreads", "projects"],
  },
  decide: {
    method: "POST", path: "/api/threads/{thread}/decision", params: { thread: "the thread asking" },
    body: { id: "string: the decision's id", option: "string: the chosen option's id", decline: "boolean: decline instead" },
    description: "Answer a decision a thread is waiting on.", refreshes: ["threads", "thread"],
  },
  newThread: {
    method: "POST", path: "/api/threads", body: { project: "string: the project id", prompt: "string: what to do" },
    description: "Start a thread on a project.", refreshes: ["threads", "projects"],
  },
  guestWake: { method: "POST", path: "/api/guests/{guest}/wake", params: { guest: "the guest's name" }, description: "Wake a guest.", refreshes: ["guests"] },
  guestSleep: { method: "POST", path: "/api/guests/{guest}/sleep", params: { guest: "the guest's name" }, description: "Put a guest to sleep.", refreshes: ["guests"] },
} satisfies Record<string, WriteEndpoint>;

export type ReadName = keyof typeof READS;
export type WriteName = keyof typeof WRITES;

/** The formatting functions ($computed) both renderers implement (data/eval.ts, wsdata). */
export const FUNCTIONS: Record<string, string> = {
  ago: "{value: time} → \"5m ago\", \"just now\"",
  money: "{value: number} → \"$1.24\"",
  number: "{value: number, digits?: number} → \"1,204\" (digits after the point, default 0)",
  bytes: "{value: number} → \"1.2 GB\"",
  percent: "{value: number, of?: number} → \"42%\" (value/of when of is given, else value is already %)",
  count: "{value: list} → its length",
  tone: "{value: status} → the status's tone (accent|success|warning|danger|info|muted), for a Badge's tone",
  statusLabel: "{value: status, connected?: boolean} → \"working\", \"waiting for you\"…",
  join: "{value: list, sep?: string} → the items joined (default \", \")",
  pluck: "{value: list, field: string} → that field of every row, as a list (a Chart's labels or a series' data)",
  sum: "{value: list, field?: string} → the total of the numbers (of that field of every row)",
  last: "{value: list, field?: string} → the last item (or that field of it): a history's current value",
  upper: "{value: string} → in capitals",
  monogram: '{value: string} → two letters for a GlyphTile ("r-x" → "rx", "rox-macos" → "rm")',
};

/** The transforms a source may apply, in this order (data/eval.ts applySource). */
export const TRANSFORMS = ["where", "sort", "limit", "groupBy", "first", "count", "history"] as const;

/** guide.json's "data": what the Go side needs to check sources and fetch them. */
export function dataManifest() {
  return { reads: READS, writes: WRITES, functions: Object.keys(FUNCTIONS), transforms: TRANSFORMS };
}
