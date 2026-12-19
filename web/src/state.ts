// View state, the TUI palette as glyph tables, and the filter that decides
// which rows show. The text query itself is evaluated on the server.

import { D, ancestors, descendants, eff, get, isReady, kids, pool, projectOf, type Item } from "./data";
import { split, store } from "./util";
import type { Issue } from "./api.gen";

export type View = "tree" | "board" | "search" | "more" | "graph" | "memory" | "releases";
export type SortKey = "priority" | "updated" | "created" | "id" | "status";

export interface Sheet {
  kind: string;
  id?: string;
  ids?: string[];
  parent?: string | null;
  full?: Issue;
  projectName?: string;
  saving?: boolean;
  [k: string]: unknown;
}

const selectedDetail = () => S.detail?.stack[S.detail.stack.length - 1];

function editSelection(id: string) {
  return { id, project: D.project.key, view: S.view, cursor: S.cursor, detail: selectedDetail() };
}

let pendingEdit: ReturnType<typeof editSelection> | null = null;

export function beginEditRead(id: string) {
  pendingEdit = editSelection(id);
  return pendingEdit;
}
export function cancelEditRead(): void { pendingEdit = null; }

/** Once navigation leaves the request's selection, coming back cannot revive it. */
export function currentEditRead() {
  const r = pendingEdit;
  if (r && (r.project !== D.project.key || r.view !== S.view || r.cursor !== S.cursor ||
      r.detail !== selectedDetail() || !get(r.id))) cancelEditRead();
  return pendingEdit;
}

/** DEFAULT_CHIPS is the status filter of a first visit: open, in progress and blocked, so closed and deferred work stays out of the way. */
export const DEFAULT_CHIPS = ["open", "in_progress", "blocked"];

export const S = {
  view: "tree" as View,
  /** status chips: a row shows when its effective status is in the set, or the set is empty */
  st: new Set<string>(store.get<string[]>("chips", DEFAULT_CHIPS)),
  ready: false,
  /** the TUI query the tree applies, evaluated by GET api/query */
  text: "",
  qres: null as null | { text: string; version: number; ids: Set<string>; error: string },
  sort: store.get<SortKey>("sort", "priority"),
  commentsOldestFirst: store.get("commentsOldestFirst", false),
  cols: initialCols(),
  wrap: store.get("wrap", false),
  textSize: store.get("textSize", 100),
  folded: new Set<string>(),
  focus: null as null | { id: string; mode: "branch" | "subtree" },
  /** O: the tree shows only matching issues, without the parents that give them context */
  onlyMatches: false,
  /** t: the tree pane shows every match as one sorted list, without parents or nesting */
  list: false,
  cursor: null as string | null,
  marks: new Set<string>(),
  marking: false,
  lastMark: null as string | null,
  chips: store.get("chipRow", true),
  detail: null as null | { stack: string[]; size: "half" | "full" },
  sheet: null as Sheet | null,
  follow: store.get("follow", false),
  board: {
    group: store.get<"status" | "priority" | "type">("boardGroup", "status"),
    /** folded columns: a phone box folded to its header, a wide column folded to a rail; saveBoardFolded keeps it across a reload */
    folded: new Set<string>(store.get<string[]>("boardFolded", [])),
    // The side-by-side board opens on the TUI's epic rail; a phone's boxes read better with rows.
    lanes: store.get<"off" | "rows" | "rail">("boardLanes", split() ? "rail" : "rows"),
    /** lanes folded to their header: the lane rows and a phone's boxes */
    laneFold: new Set<string>(),
    /** the heights of the epic rail's lanes (laneHeight); a lane missing here is Compact */
    laneHeight: new Map<string, LaneHeight>(),
    closedLimit: 50,
    hideEmpty: false,
  },
  graph: [] as string[],
  flash: new Set<string>(),
  log: [] as { at: number; cmd: string; ok: boolean }[],
  live: "connecting" as "connecting" | "live" | "stale",
  retryIn: 0,
};

export function chipRowVisible(): boolean {
  return S.chips;
}

export function pinnedQueries(): string[] {
  const saved = store.get<unknown>("pinnedQueries", []);
  return Array.isArray(saved) ? saved.filter((text): text is string => typeof text === "string" && !!text.trim()) : [];
}

export function setQueryPinned(text: string, pinned: boolean): void {
  const queries = pinnedQueries();
  if (!text.trim() || queries.includes(text) === pinned) return;
  store.set("pinnedQueries", pinned ? [text, ...queries] : queries.filter(q => q !== text));
}

export function saveBoardFolded(): void { store.set("boardFolded", [...S.board.folded]); }

/**
 * LaneHeight is how tall a lane of the epic rail is: Compact is the epic
 * cell's height, Open is tall enough for every open and in progress card,
 * and Full for every card. A cell with more cards than its lane's height
 * scrolls (render.ts railCell).
 */
export type LaneHeight = "compact" | "open" | "full";

/** laneSteps are the heights a lane steps through. Only the status board has the open and in progress columns Open makes room for. */
const laneSteps = (): LaneHeight[] => (S.board.group === "status" ? ["compact", "open", "full"] : ["compact", "full"]);

export function laneHeight(lane: string): LaneHeight {
  const h = S.board.laneHeight.get(lane);
  return h && laneSteps().includes(h) ? h : "compact";
}

export function nextLaneHeight(h: LaneHeight): LaneHeight {
  const steps = laneSteps();
  return steps[(steps.indexOf(h) + 1) % steps.length];
}

/**
 * stepLanes moves lanes to the next height together, as the epic cell's
 * button, Tab and Shift-Tab do. Lanes at different heights all go back to
 * Compact, so one more step moves them as one.
 */
export function stepLanes(lanes: string[]): void {
  const now = new Set(lanes.map(laneHeight));
  const to = now.size === 1 ? nextLaneHeight([...now][0]) : "compact";
  lanes.forEach(l => S.board.laneHeight.set(l, to));
}

/** initialCols reads the second-line columns. A choice saved before the
 *  status column existed never had the chance to include it, so it gains
 *  status once; turning it off afterwards sticks. */
function initialCols(): Set<string> {
  const cols = new Set<string>(store.get<string[]>("cols", ["status", "type", "prio", "who", "age", "deps", "kids", "notes"]));
  if (!store.get("colsStatus", false)) {
    cols.add("status");
    store.set("colsStatus", true);
  }
  return cols;
}

export const ST: Record<string, { g: string; c: string; w: string }> = {
  open: { g: "○", c: "var(--green)", w: "open" },
  in_progress: { g: "◐", c: "var(--cyan)", w: "in progress" },
  blocked: { g: "⊘", c: "var(--red)", w: "blocked" },
  deferred: { g: "◌", c: "var(--orange)", w: "deferred" },
  review: { g: "◑", c: "var(--yellow)", w: "review" },
  pinned: { g: "⊙", c: "var(--accent)", w: "pinned" },
  hooked: { g: "↳", c: "var(--accent)", w: "hooked" },
  closed: { g: "✓", c: "var(--muted)", w: "closed" },
};
export const stOf = (s: string) => ST[s] || { g: "·", c: "var(--dim)", w: s };

export const TY: Record<string, [string, string]> = {
  epic: ["♦", "var(--accent)"], feature: ["▲", "var(--feat)"], task: ["✔", "var(--blue)"],
  bug: ["●", "var(--red)"], chore: ["○", "var(--cyan)"], decision: ["◆", "var(--orange)"],
};
export const tyOf = (t: string): [string, string] => TY[t] || ["·", "var(--muted)"];
export const PC = ["var(--red)", "var(--orange)", "var(--dim)", "var(--muted)", "var(--muted)"];

const STATUS_ORDER = ["in_progress", "blocked", "open", "review", "hooked", "pinned", "deferred", "closed"];
const rank = (i: Item) => { const n = STATUS_ORDER.indexOf(eff(i)); return n < 0 ? 3 : n; };
export const SORTS: Record<SortKey, (a: Item, b: Item) => number> = {
  priority: (a, b) => a.priority - b.priority || b.upd - a.upd,
  updated: (a, b) => b.upd - a.upd,
  created: (a, b) => b.crt - a.crt,
  id: (a, b) => a.id.localeCompare(b.id, undefined, { numeric: true }),
  status: (a, b) => rank(a) - rank(b) || a.priority - b.priority,
};
export const SORT_HELP: Record<SortKey, string> = {
  priority: "P0 first, then most recently updated", updated: "most recent first", created: "newest first",
  id: "natural ID order", status: "in progress, blocked, open, deferred, closed",
};

/** textMatches is the server's verdict on S.text; a pending query hides nothing. */
export function textMatches(i: Item): boolean {
  if (!S.text.trim()) return true;
  if (!S.qres || S.qres.text !== S.text) return true;
  return S.qres.ids.has(i.id);
}

export function chipMatches(i: Item): boolean {
  if (S.st.size && !S.st.has(eff(i))) {
    // Statuses without a chip of their own (review, pinned, hooked) ride with open.
    if (!(S.st.has("open") && !(eff(i) in CHIP_STATUSES))) return false;
  }
  return !S.ready || isReady(i);
}
const CHIP_STATUSES: Record<string, true> = { open: true, in_progress: true, blocked: true, deferred: true, closed: true };

export const matches = (i: Item): boolean => chipMatches(i) && textMatches(i);

/** queryString shows the whole filter the way the TUI query bar would. */
export function queryString(): string {
  const parts: string[] = [];
  if (S.st.size) parts.push("status:" + [...S.st].join(","));
  if (S.ready) parts.push("ready");
  if (S.text.trim()) parts.push(S.text.trim());
  return parts.join(" ");
}

/** Type chips derive from the shared query so typed predicates and stored queries select the same chips. */
export function typeTerms(): string[] {
  return S.text.toLowerCase().split(/\s+/).filter(token => /^!?type:/.test(token));
}

/** listLayout keeps type lookups free of parent context without changing the project's saved choice (ADR 0027). */
export function listLayout(): boolean {
  return S.list || typeTerms().some(token => /^!?type:.+/.test(token));
}

export interface TreeRow { i?: Item; d: number; dim?: boolean; hasKids?: boolean; folded?: boolean; hdr?: string; n?: number; key?: string }

export function treeRows(): { rows: TreeRow[]; matchCount: number } {
  const P = pool();
  const match = new Set(P.filter(matches).map(i => i.id));
  let show = new Set(match);
  if (!S.onlyMatches) for (const id of match) for (const a of ancestors(id)) show.add(a);
  if (S.focus && get(S.focus.id)) {
    const keep = new Set([S.focus.id, ...descendants(S.focus.id)]);
    if (S.focus.mode === "branch") ancestors(S.focus.id).forEach(a => keep.add(a));
    show = new Set([...show].filter(x => keep.has(x)));
  }
  const cmp = SORTS[S.sort];
  if (listLayout()) {
    const flat = [...show].filter(x => match.has(x)).map(x => get(x)!).sort(cmp);
    return { rows: flat.map(i => ({ i, d: 0 })), matchCount: match.size };
  }
  const out: TreeRow[] = [];
  const seen = new Set<string>();
  const walk = (id: string, d: number) => {
    if (seen.has(id)) return;
    seen.add(id);
    const i = get(id)!;
    const ks = kids(id).filter(k => show.has(k)).map(k => get(k)!).sort(cmp);
    out.push({ i, d, dim: !match.has(id), hasKids: ks.length > 0, folded: S.folded.has(id) });
    if (!S.folded.has(id)) ks.forEach(k => walk(k.id, d + 1));
  };
  const roots = [...show].map(x => get(x)!).filter(i => !i.parent || !show.has(i.parent)).sort(cmp);
  if (D.project.all) {
    const names = [...new Set(roots.map(projectOf))].sort();
    for (const p of names) {
      const key = "proj:" + p;
      out.push({ hdr: p, d: 0, n: [...show].filter(x => projectOf(get(x)!) === p).length, folded: S.folded.has(key), key });
      if (!S.folded.has(key)) roots.filter(r => projectOf(r) === p).forEach(r => walk(r.id, 0));
    }
  } else roots.forEach(r => walk(r.id, 0));
  return { rows: out, matchCount: match.size };
}

export function saveChips(): void { store.set("chips", [...S.st]); }

/**
 * defaultDetailSize is the half detent on a phone, which keeps the list in
 * view, and the side panel in a split layout. Scrolling the text raises a
 * phone sheet to full height.
 */
export const defaultDetailSize = (): "half" | "full" => "half";
