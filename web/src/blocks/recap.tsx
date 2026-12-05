// ThreadRecap: the daily brief as a live block. Insets grouped ListSections of ListRows (the HIG
// components) built from real threads on every authority of the pack: "Needs you", "Today" and
// one section per earlier day. The grouping rules are in recapModel.ts.
//
// Data: this browser's GET /api/threads (the 4-second poller every thread block shares) merged
// over GET /api/threads?authority=all (the whole pack, every 10 seconds), the projects' names, and
// the authority's time zone from GET /api/days. A minute clock re-checks "stuck" threads. Tapping
// a row sets /selection/thread, which Chat and ThreadInfo follow (and a stacked SplitView pushes).

import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useDaysInfo, usePackThreads, useProjects, useThreads, type PackThread } from "../app/api";
import { ListRow, ListSection } from "../ds/hig";
import { useStateBinding } from "@json-render/react";
import { templateOf, useSlot, useTemplate, type Template } from "../render/slots";
import { itemProps, useItemEvents, type BlockEvents, type FireItem } from "../render/itemEvents";
import { buildRecap, DEFAULT_DAYS, type RecapRow, type RecapSection, type RecapThread } from "./recapModel";
import { recapStatus } from "../ds/signalsModel";
import "./recap.css";

/** Local threads over the pack's: this authority's list is polled more often, so it's fresher. */
export function mergeThreads(pack: RecapThread[] | undefined, local: RecapThread[] | undefined): RecapThread[] {
  const by = new Map<string, RecapThread>();
  for (const t of pack ?? []) if (t?.id) by.set(t.id, t);
  for (const t of local ?? []) if (t?.id) by.set(t.id, { ...by.get(t.id), ...t });
  return [...by.values()];
}

function useMinuteClock(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(id);
  }, []);
  return now;
}

export function ThreadRecap({ days = DEFAULT_DAYS, project, showFinished = true, events }: { days?: number; project?: string; showFinished?: boolean; events?: BlockEvents }) {
  const local = useThreads();
  const pack = usePackThreads();
  const info = useDaysInfo();
  const projects = useProjects();
  const [selected, setSelected] = useStateBinding<string | null>("/selection/thread"); // as ThreadList (useSelectedThread)
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => new Set());
  const clock = useMinuteClock();
  // The workspace's slots (render/slots.tsx), resolved here so RecapList stays hook-free.
  const group = useTemplate("group"), item = useTemplate("item"), emptySlot = useSlot("empty"), footer = useSlot("footer");
  const fire = useItemEvents(events);

  const localData = local.data as PackThread[] | undefined;
  const sections = useMemo(() => {
    const names = Object.fromEntries((projects.data ?? []).map((p) => [p.id, p.name]));
    return buildRecap(mergeThreads(pack.data, localData), {
      now: Math.max(clock, Date.now()), tz: info.data?.tz, days, project, showFinished, expanded,
      projectNames: names, localAuthority: localData?.find((t) => t.authority)?.authority,
    });
  }, [pack.data, localData, info.data, projects.data, days, project, showFinished, expanded, clock]);

  if (!local.data && !pack.data) {
    if (local.loading || pack.loading) return <div className="recap"><div className="skeleton" role="status" aria-label="Loading the daily brief"><span /><span /><span /><span /></div></div>;
    return <div className="recap"><p className="recap-error" role="alert">Couldn't load threads: {local.error ?? pack.error}</p></div>;
  }
  return (
    <RecapList sections={sections} selected={selected} onSelect={setSelected}
      onMore={(id) => setExpanded((s) => new Set(s).add(id))}
      emptyToday={project ? "Nothing in this project today" : "Nothing yet today"}
      slots={{ group, item, empty: emptySlot, footer: footer === undefined ? undefined : templateOf(footer) }} fire={fire} />
  );
}

/** A section as a group template's $item (the terminal's is the same, blocks_recap.go). */
export const recapGroupItem = (s: RecapSection) => ({ id: s.id, header: s.header, total: s.total, more: s.more });

/** What a workspace gave ThreadRecap: group (a section's header) and item (a row) per row,
 *  empty (Today with nothing in it), footer (a section's "N more", $item its section). */
export type RecapSlots = { group?: Template; item?: Template; empty?: ReactNode; footer?: Template };

/** The brief's sections as HIG lists. No hooks of its own, so tests can press its rows. */
export function RecapList({ sections, selected, onSelect, onMore, emptyToday = "Nothing yet today", slots = {}, fire }: {
  sections: RecapSection[]; selected?: string | null; onSelect: (id: string) => void; onMore: (sectionId: string) => void; emptyToday?: string;
  slots?: RecapSlots; fire?: FireItem;
}) {
  const press = (r: RecapRow) => { onSelect(r.id); fire?.("select", r); fire?.("itemPress", r); };
  return (
    <div className="recap" role="region" aria-label="Daily brief">
      {sections.map((s, si) => {
        // A group template draws the section's header above a header-less section.
        const list = (
          <ListSection key={s.id} header={slots.group ? undefined : s.header} style="insetGrouped">
            {[
              ...s.rows.map((r, ri) => (
                <div key={r.id} className="recap-row" data-state={r.state} data-signal={recapStatus(r.state)} data-running={r.running || undefined} data-selected={r.id === selected || undefined}
                  {...(fire ? itemProps(fire, r) : {})}>
                  {slots.item
                    ? <button type="button" className="hig-row recap-slot" aria-current={r.id === selected ? "true" : undefined} onClick={() => press(r)}>{slots.item(r, ri, r.id)}</button>
                    : <ListRow title={r.title} subtitle={r.subtitle} icon={r.icon} iconTone={r.tone} value={r.value} accessory="disclosure"
                      selected={r.id === selected} onPress={() => press(r)} />}
                </div>
              )),
              ...(s.rows.length ? [] : [
                <div key="empty" className="recap-row" data-empty>{slots.empty !== undefined ? slots.empty : <ListRow title={emptyToday} subtitle="Threads you start show up here" icon="sparkle" iconTone="default" />}</div>,
              ]),
              ...(s.more > 0 ? [
                <div key="more" className="recap-row" data-more>{slots.footer
                  ? <button type="button" className="hig-row recap-slot" onClick={() => onMore(s.id)}>{slots.footer(recapGroupItem(s), si, "more")}</button>
                  : <ListRow title={`${s.more} more`} onPress={() => onMore(s.id)} />}</div>,
              ] : []),
            ]}
          </ListSection>
        );
        return slots.group ? <div key={s.id} className="recap-group">{slots.group(recapGroupItem(s), si, "h")}{list}</div> : list;
      })}
    </div>
  );
}
