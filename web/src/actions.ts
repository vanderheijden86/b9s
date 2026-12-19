// Taps, sheets and writes. Every write goes to POST api/write, which runs
// one bd command on the server; the client only shows the change early and
// refetches the snapshot when the server answers.

import * as api from "./api";
import type { ProjectEntry, Snapshot, WriteRequest, WriteResult } from "./api.gen";
import { D, descendants, eff, get, kids, load, openBlockers, pool, shortId, type Item } from "./data";
import { boardCols, ensureVisible, openCols, readFullIssue, render, renderBoard, renderSearch, retryDetail, revealInTree, siblings, treeList, visibleTreeRow } from "./render";
import { PC, S, SORTS, SORT_HELP, ST, TY, beginEditRead, cancelEditRead, currentEditRead, defaultDetailSize, listLayout, queryString, saveBoardFolded, saveChips, stOf, typeTerms, type Sheet, type SortKey } from "./state";
import { issueLink, syncSoon } from "./nav";
import { $, $opt, copyText, esc, fmtDate, haptic, split, store } from "./util";

/* ================= toast ================= */

let toastTimer = 0;
let undoFn: (() => void) | null = null;

export function toast(msg: string, cmd?: string, undo?: (() => void) | null, ms?: number): void {
  const el = $("#toast");
  clearTimeout(toastTimer);
  undoFn = undo || null;
  const dur = ms || (undo ? 5000 : 2600);
  el.innerHTML = `<span class="m">${esc(msg)}</span>${cmd ? `<span class="c">$ ${esc(cmd)}</span>` : ""}${undo ? `<button data-act="undo">UNDO</button><i class="tm"></i>` : ""}`;
  el.classList.add("on");
  const tm = el.querySelector<HTMLElement>(".tm");
  if (tm && tm.animate) tm.animate([{ transform: "scaleX(1)" }, { transform: "scaleX(0)" }], { duration: dur, easing: "linear", fill: "forwards" });
  toastTimer = window.setTimeout(() => { el.classList.remove("on"); undoFn = null; }, dur);
}

export const hideToast = () => $("#toast").classList.remove("on");

/* ================= data refresh ================= */

let loading: Promise<Snapshot> | null = null;
let refreshed: Promise<Set<string>>;

/** refresh fetches the snapshot and re-renders; the IDs it changed flash. */
export function refresh(projectChanged = false, signal?: AbortSignal): Promise<Set<string>> {
  if (!loading || projectChanged) {
    loading = api.snapshot(signal);
    refreshed = applySnapshot(loading, signal);
  }
  return refreshed;
}

async function applySnapshot(request: Promise<Snapshot>, signal?: AbortSignal): Promise<Set<string>> {
  try {
    const snap = await request;
    if (request === loading) {
      if (signal?.aborted) throw new DOMException("The snapshot was cancelled", "AbortError");
      const first = !D.loaded;
      const projectChanged = first || D.project.key !== snap.project.key;
      const changed = load(snap);
      if (projectChanged) S.list = D.project.key ? store.get("list:" + D.project.key, false) : false;
      syncEditForm();
      if (!first) changed.forEach(flash);
      pruneState();
      render();
      return first ? new Set<string>() : changed;
    }
  } catch (e) {
    if (request === loading) throw e;
  } finally {
    if (request === loading) loading = null;
  }
  // The replacement owns the render. Callers waiting to announce a switch
  // still need its outcome, including a failure that already settled.
  await refreshed;
  return new Set<string>();
}

/** pruneState drops references to issues the snapshot no longer has. */
function pruneState(): void {
  for (const id of [...S.marks]) if (!get(id)) S.marks.delete(id);
  if (!S.marks.size) S.marking = false;
  if (S.cursor && !get(S.cursor)) S.cursor = null;
  if (S.focus && !get(S.focus.id)) S.focus = null;
  if (S.detail) {
    S.detail.stack = S.detail.stack.filter(x => get(x));
    if (!S.detail.stack.length) S.detail = null;
  }
}

export function flash(id: string): void {
  S.flash.add(id);
  setTimeout(() => { S.flash.delete(id); }, 2500);
}

/* ================= writes ================= */

/** closeLine is a close's bd commands: the comment on each issue first, when there is one. */
function closeLine(r: WriteRequest, ids: string, q: (s: string) => string): string {
  const close = `bd close ${ids}${r.reason ? ` --reason=${q(r.reason)}` : ""}`;
  return r.text ? `bd comments add ${q(r.text)}; ${close}` : close;
}

/** describe renders the bd command a request asks for, for the toast and the write log. */
export function describe(r: WriteRequest): string {
  const ids = (r.ids || []).join(" ");
  const q = (s: string) => JSON.stringify(s.length > 40 ? s.slice(0, 40) + "…" : s);
  const flags = (f: Record<string, string> = {}) => Object.entries(f).map(([k, v]) => `--${k}=${v.includes(" ") || !v ? q(v) : v}`).join(" ");
  switch (r.op) {
    case "status": return r.status === "closed" ? closeLine(r, ids, q) : `bd update ${ids} --status=${r.status}`;
    case "close": return closeLine(r, ids, q);
    case "delete": return `bd delete ${ids} --force`;
    case "update": return `bd update ${ids} ${flags(r.fields)}`;
    case "create": return `bd create ${flags(r.fields)}`;
    case "comment": return `bd comments add ${ids} ${q(r.text || "")}`;
    case "defer": return `bd defer ${ids}${r.until ? ` --until=${r.until}` : ""}`;
  }
  return "bd";
}

export function readOnly(): boolean {
  if (!D.project.read_only) return false;
  toast("This project is read-only in b9s web");
  return true;
}

function pendingWriteLabel(r: WriteRequest): string {
  switch (r.op) {
    case "create": return "Creating issue...";
    case "comment": return "Adding comment...";
    case "delete": return "Deleting...";
    case "defer": return "Deferring...";
    case "update": return "Saving...";
    case "status": return r.status === "closed" ? "Closing..." : "Changing status...";
    case "close": return "Closing...";
  }
  return "Writing...";
}

/**
 * send runs a write, logs it and refetches. optimistic changes the local
 * copy first so the row moves at once; any failure refetches, which puts
 * the row back where the server says it is.
 */
export async function send(r: WriteRequest, optimistic?: () => void): Promise<WriteResult> {
  const cmd = describe(r);
  if (optimistic) { optimistic(); render(); }
  else toast(pendingWriteLabel(r), cmd, null, 30000);
  const res = await api.write(r);
  S.log.unshift({ at: Date.now(), cmd, ok: res.ok });
  if (S.log.length > 100) S.log.length = 100;
  if (!res.ok) toast("Failed: " + (res.error || "bd returned an error"), cmd, null, 6000);
  await refresh().catch(e => toast("Reload failed: " + (e instanceof Error ? e.message : String(e))));
  return res;
}

type StatusSnap = { id: string; status: string }[];
const snapStatus = (ids: string[]): StatusSnap => ids.map(id => ({ id, status: get(id)?.status || "open" }));

function localStatus(ids: string[], status: string): void {
  ids.forEach(id => {
    const i = get(id);
    if (!i) return;
    i.status = status;
    i.closed_like = status === "closed";
    if (status !== "blocked") i.blocked = i.blocked && status !== "closed" && openBlockers(i).length > 0;
    i.upd = Date.now();
    flash(id);
  });
}

/** restoreStatus writes back each issue's previous raw status, one request per status. */
async function restoreStatus(snap: StatusSnap): Promise<void> {
  const groups = new Map<string, string[]>();
  snap.forEach(s => { const g = groups.get(s.status); if (g) g.push(s.id); else groups.set(s.status, [s.id]); });
  let ok = true;
  for (const [status, ids] of groups) {
    const res = await send({ op: "status", ids, status }, () => localStatus(ids, status));
    ok = ok && res.ok;
  }
  if (ok) toast("Undone", [...groups].map(([s, ids]) => describe({ op: "status", ids, status: s })).join("; "));
}

/** setStatus sets ids to status. A close's comment is added to each issue before bd closes them. */
export async function setStatus(ids: string[], status: string, comment?: string): Promise<void> {
  if (readOnly() || !ids.length) return;
  const snap = snapStatus(ids);
  const req: WriteRequest = { op: "status", ids, status, text: comment || undefined };
  const res = await send(req, () => localStatus(ids, status));
  if (!res.ok) return;
  const who = ids.length > 1 ? ids.length + " issues" : shortId(ids[0]);
  toast(`${who} → ${stOf(status).w}`, describe(req), () => { void restoreStatus(snap); });
}

export async function deleteIssues(ids: string[]): Promise<void> {
  if (readOnly()) return;
  const req: WriteRequest = { op: "delete", ids };
  const res = await send(req);
  if (res.ok) toast(`Deleted ${ids.length} issue${ids.length > 1 ? "s" : ""}`, describe(req));
}

export function nextStatus(i: Item): string {
  const e = eff(i);
  if (e === "in_progress" || e === "closed") return "open";
  return "in_progress";
}
export const swipeRightLabel = (i: Item) => { const n = nextStatus(i); return eff(i) === "closed" ? "○ reopen" : n === "open" ? "○ stop" : "◐ start"; };

/** moveCard is a board drop: a status column sets the status, the others update the field. */
export async function moveCard(id: string, target: string): Promise<void> {
  const i = get(id);
  if (!i || readOnly()) return;
  const g = S.board.group;
  if (g === "status") {
    if (target === "open" && openBlockers(i).length) toast(`${shortId(id)} stays in Blocked: ${openBlockers(i).length} open blocker(s)`);
    await setStatus([id], target);
    return;
  }
  const before = g === "priority" ? String(i.priority) : i.type;
  const req: WriteRequest = { op: "update", ids: [id], fields: { [g]: target } };
  const apply = (v: string) => () => { if (g === "priority") i.priority = +v; else i.type = v; flash(id); };
  const res = await send(req, apply(target));
  if (res.ok) toast(`${shortId(id)} → ${g === "priority" ? "P" + target : target}`, describe(req), () => {
    void send({ op: "update", ids: [id], fields: { [g]: before } }, apply(before)).then(r => { if (r.ok) toast("Undone"); });
  });
}

/* ================= detail ================= */

export function openDetail(id: string, push = false): void {
  S.cursor = id;
  if (S.detail && push) S.detail.stack.push(id);
  else if (S.detail) S.detail.stack = [id];
  else S.detail = { stack: [id], size: defaultDetailSize() };
  const folded = S.folded.size;
  revealInTree(id);
  // Opening a row changes only the tree's cursor unless revealing it unfolds an ancestor.
  render(S.view === "tree" && S.folded.size === folded ? visibleTreeRow(id) : null);
  ensureVisible(id);
}

export function closeDetail(): void {
  cancelEditRead();
  const sec = $opt(".detail");
  // The detail is closed at once, so a key pressed while the panel slides out
  // acts on a closed detail, and a detail it opens outlives the slide. Only
  // the render that takes the panel away waits for the slide to end.
  S.detail = null;
  if (!sec) { render(); return; }
  sec.style.transform = split() ? "translateX(100%)" : "translateY(100%)";
  setTimeout(() => { if (!S.detail) render(); }, 220);
}

const detailId = () => (S.detail ? S.detail.stack[S.detail.stack.length - 1] : S.cursor) || "";

/* ================= marking and focus ================= */

export function toggleMark(id: string): void {
  S.marking = true;
  if (S.marks.has(id)) S.marks.delete(id); else S.marks.add(id);
  S.lastMark = id;
  if (!S.marks.size) S.marking = false;
  render();
}

const visibleRowIds = () => [...document.querySelectorAll<HTMLElement>("#treeRows .row, #sRows .row")].filter(r => r.offsetParent !== null).map(r => r.dataset.id!);

export function markRange(id: string): void {
  const ids = visibleRowIds();
  const a = ids.indexOf(S.lastMark || ""), b = ids.indexOf(id);
  if (a < 0 || b < 0) { toggleMark(id); return; }
  ids.slice(Math.min(a, b), Math.max(a, b) + 1).forEach(x => S.marks.add(x));
  S.lastMark = id;
  render();
  toast(`Marked ${Math.abs(a - b) + 1} rows`);
}

function endMarking(): void { S.marks.clear(); S.marking = false; }

export function setFocus(id: string, mode: string): void {
  S.focus = { id, mode: mode === "branch" ? "branch" : "subtree" };
  S.folded.delete(id);
  revealInTree(id);
  S.view = S.view === "board" ? "board" : "tree";
  render();
  toast((mode === "branch" ? "Branch " : "Subtree ") + shortId(id) + " · ✕ in the bar clears it");
}

/* ================= query ================= */

/** Entering a status query replaces the chips. Shortcuts that edit other fields preserve them. */
export function setText(v: string, replaceStatusChips = true): void {
  S.text = v.trim();
  if (replaceStatusChips && /(^|\s)!?status:|(^|\s)![a-z_]+(\s|$)/i.test(S.text)) { S.st.clear(); S.ready = false; saveChips(); }
  store.set("text", S.text);
}

function remember(v: string): void {
  if (!v.trim()) return;
  const rec = store.get<string[]>("recent", []).filter(x => x !== v);
  rec.unshift(v);
  store.set("recent", rec.slice(0, 8));
}

export function chipTap(k: string): void {
  if (k.startsWith("type:")) {
    const types = typeTerms();
    const clear = types.length === 1 && types[0] === k;
    const terms = S.text.split(/\s+/).filter(token => token && !/^!?type:/i.test(token));
    if (!clear) terms.push(k);
    setText(terms.join(" "));
    if (S.view === "search") $<HTMLInputElement>("#sIn").value = S.text;
    render();
    return;
  }
  if (k === "all") { S.st.clear(); S.ready = false; }
  else if (k === "ready") S.ready = !S.ready;
  else if (S.st.has(k)) S.st.delete(k); else S.st.add(k);
  saveChips();
  render();
}

export function applySuggestion(s: string): void {
  const inp = $<HTMLInputElement>("#sIn");
  const parts = inp.value.split(/(\s+)/);
  let last = parts.pop() || "";
  const m = last.match(/^(!?\w+:)(.*)$/);
  last = m && !s.includes(":") ? m[1] + s : s;
  inp.value = parts.join("") + last + (s.endsWith(":") ? "" : " ");
  inp.focus();
  renderSearch();
}

/* ================= projects and reload ================= */

export async function switchProject(key: string): Promise<void> {
  cancelEditRead();
  try {
    await api.openProject(key);
  } catch (e) {
    toast("Could not open project: " + (e instanceof Error ? e.message : String(e)));
    return;
  }
  Object.assign(S, { focus: null, detail: null, cursor: null, marking: false, graph: [], qres: null });
  S.marks.clear(); S.folded.clear();
  try {
    await refresh(true);
  } catch (e) {
    toast("Reload failed: " + (e instanceof Error ? e.message : String(e)) + ". Select the project to retry.");
    return;
  }
  if (D.project.key !== key) return;
  treeList().scrollTop = 0;
  toast(D.project.all ? "All projects" : "Project " + D.project.name);
}

export async function reload(): Promise<void> {
  const ptr = $("#ptr");
  ptr.style.height = "36px"; ptr.textContent = "↻ reloading…"; ptr.classList.add("ready");
  try {
    const h = await api.reload();
    D.health = h;
    await refresh();
    toast(`Reloaded ${D.all.size} issues`, h.ok ? h.source : h.error);
  } catch (e) {
    toast("Reload failed: " + (e instanceof Error ? e.message : String(e)));
  } finally {
    ptr.style.height = "0"; ptr.classList.remove("ready"); ptr.textContent = "↓ pull to reload";
  }
}

/* ================= sheets ================= */

export function openSheet(kind: string, data: Partial<Sheet> = {}): void {
  cancelEditRead();
  S.sheet = { ...data, kind };
  renderSheet();
  syncSoon();
}

/**
 * showTree is the t key and the Tree tab: from another view it opens the tree
 * pane in its saved layout, and in the tree pane it switches between the tree
 * and the flat list (ADR 0027).
 */
export function showTree(): void {
  if (S.view !== "tree") { S.view = "tree"; render(); return; }
  S.list = !S.list;
  if (D.project.key) store.set("list:" + D.project.key, S.list);
  render();
  if (S.cursor) ensureVisible(S.cursor);
  toast(listLayout() ? "Flat list" : "Tree");
}

export function closeSheet(): void {
  cancelEditRead();
  $opt(".msheet")?.classList.remove("on");
  $opt(".backdrop")?.classList.remove("on");
  S.sheet = null;
  coverPage(false);
  setTimeout(() => { if (!S.sheet) $("#sheetHost").innerHTML = ""; }, 230);
  syncSoon();
}

/** The element that had the focus when the open sheet covered the page. */
let sheetReturn: HTMLElement | null = null;
let pageCovered = false;

/**
 * coverPage makes the page behind an open sheet inert, so the Tab key, a
 * pointer and a screen reader reach only the sheet, as a modal dialog's do.
 * Uncovering gives the focus back to where it was before the sheet opened.
 */
function coverPage(on: boolean): void {
  if (on === pageCovered) return;
  pageCovered = on;
  if (on) {
    const active = document.activeElement;
    sheetReturn = active instanceof HTMLElement && active !== document.body ? active : null;
  }
  for (const id of ["hd", "banner", "chips", "stale", "body"]) document.getElementById(id)?.toggleAttribute("inert", on);
  if (!on) {
    if (sheetReturn?.isConnected) sheetReturn.focus({ preventScroll: true });
    sheetReturn = null;
  }
}

const opt = (a: string, g: string, x: string, sub: string, extra: { val?: string | number; cls?: string; color?: string; key?: string } = {}) =>
  `<button class="opt ${extra.cls || ""}" data-sa="${a}"${extra.val != null ? ` data-val="${esc(extra.val)}"` : ""}${extra.color ? ` style="--sc:${extra.color}"` : ""}><span class="g ${extra.color ? "dotg" : ""}" aria-hidden="true">${g}</span><span class="x">${x}${sub ? `<small>${sub}</small>` : ""}</span>${extra.key ? `<span class="key">${esc(extra.key)}</span>` : ""}</button>`;

const SETTABLE = ["open", "in_progress", "blocked", "deferred", "review", "closed"];

export const GESTURES: [string, string, string][] = [
  ["Tap a row", "open detail sheet", "Enter"], ["Tap ▾ / ▸", "fold", "Tab"], ["Double-tap ▾", "fold whole subtree", "h / l"],
  ["Short swipe →", "start / stop", "S"], ["Long swipe →", "status picker", "S"], ["Short swipe ←", "close, 5 s undo", "K"], ["Long swipe ←", "action sheet", "e c y f x"],
  ["Long-press a row", "mark; tap more rows", "Space"], ["Long-press while marking", "mark the range", "Ctrl-Space"], ["Pull down on tree", "reload", "Ctrl-R"],
  ["Swipe ← → on detail", "next / previous sibling", "n p"], ["Scroll the detail up / tap its head", "full height / switch", "\\"], ["Pull the detail down", "half height / close", ""], ["Drag handle up / down", "full height / close", "Esc"], ["Tap a relation", "go there; ‹ goes back", ""],
  ["Tap a column header on the board", "fold the column, or open it again", "z"], ["Tap Z unfold, or ⚙ › Unfold all", "unfold all", "Z"],
  ["Tap a lane header's title", "fold its lane", "Tab"], ["Tap the arrow in an epic cell", "step its lane: compact, open, full", "Tab"],
  ["Long-press a card, drag", "drop it on a column", ""], ["Right-click a row, a card or an epic", "context menu with the swipe actions; Menu or Shift-F10 for the cursor row (desktop)", ""],
  ["Tap project name", "project sheet", "1-9 0"], ["Tap the ● dot", "source health", "D"],
  ["Swipe down on header", "hide or show chips", "Ctrl-E"], ["Tap F", "follow live changes", "F"],
];

export const KEYS: [string, string][] = [
  ["j k, ↑ ↓", "move the cursor"], ["h l", "collapse or expand, or go to the parent or child"],
  ["Tab, Shift-Tab", "fold the issue, or the whole tree"], ["X, Z, Ctrl-A", "expand all, collapse all, switch"],
  ["v", "wrap titles"], ["p { }", "parent, first sibling, last sibling"], ["Ctrl-F Ctrl-B PgDn PgUp, Ctrl-D Ctrl-U", "page, half page"],
  ["Home, End or G", "top, bottom"], ["PgDn PgUp", "scroll a sheet, a Memory record, or a detail that covers the list by a page"], ["Enter, d", "open the detail; d closes it again"], ["/, n N, & or O", "search, next or previous match, only matches"],
  ["o C r a", "open, closed, ready or all issues"], ["f, x", "only the branch or the subtree; again undoes it"], ["F", "follow live changes"],
  ["s, |", "sort, columns"], ["Space or m, V or Ctrl-Space, u, Ctrl-\\ or U", "mark, mark a range, unmark, clear the marks"],
  ["e, S, K, Delete", "edit, status, close, delete"], ["Ctrl-N, c", "create, copy ID and title"],
  ["b, t, g, Esc", "board and back, tree or flat list, dependency graph, back"], ["M", "Memory graph and back"], ["Memory: d, l, f, + -", "show or hide the detail, Link labels, fit, zoom"], ["1-9, 0", "open a recent project, all projects"],
  ["L, A, P", "put labels, assignees or projects on 1-9"], ["[ ]", "shift label or assignee slots"],
  ["F1 F2 F3 F4", "filter by epic, feature, task or bug"], ["Ctrl-E H, D", "hide the header, source health"],
  ["E", "return to tree"], ["`", "gesture guide"], ["Ctrl-S in a form", "save the issue"],
  ["Memory: J K, q", "scroll the record down or up, return to tree"], ["Board: Home, End or $", "first or last item in the column"],
  ["Ctrl-R, F5", "reload"], ["Detail: n p, c, \\", "next or previous sibling, copy as Markdown, full size or back"],
  ["Board: h j k l, z Z", "move, fold the column, unfold all"], ["Board: Ctrl-D Ctrl-F PgDn, Ctrl-U Ctrl-B PgUp", "a third of the board down or up the column"], ["Board: o i C, r, c", "toggle open, in progress, closed; ready; closed column"],
  ["Board: s, v, e", "group by, epic rows or rail, hide empty columns"], ["Board: y, f, { }", "copy ID, branch, previous or next epic"],
  ["Board: Tab, Shift-Tab", "step the cursor's lane, or every lane, through compact, open and full; on epic rows, fold it"],
];

const keyTable = () => `<table class="gtable">${KEYS.map(([k, a]) => `<tr><td><kbd>${esc(k)}</kbd></td><td>${esc(a)}</td></tr>`).join("")}</table>`;

const gestureTable = () => `<table class="gtable">${GESTURES.map(([g, a, k]) => `<tr><td>${g}</td><td>${a}${k ? ` · <kbd>${k}</kbd>` : ""}</td></tr>`).join("")}</table>`;

let projectList: ProjectEntry[] | null = null;
let projectError = "";

function formHTML(sh: Sheet): string {
  const edit = sh.kind === "edit";
  const f = sh.full;
  const e = f
    ? { title: f.title, status: f.status, priority: f.priority, type: f.type, assignee: f.assignee, labels: f.labels.join(", "), description: f.description, notes: f.notes }
    : { title: "", status: "open", priority: 2, type: String(sh.type || "task"), assignee: "", labels: "", description: "", notes: "" };
  const seg = (name: string, vals: [string | number, string][], cur: string | number, color?: (v: string) => string) =>
    `<div class="segs" data-seg="${name}">${vals.map(([v, l]) => `<button type="button" class="${String(v) === String(cur) ? "on" : ""}" data-v="${esc(v)}"${color ? ` style="--sc:${color(String(v))}"` : ""}>${color ? `<span class="segDot" aria-hidden="true"></span>` : ""}${esc(l)}</button>`).join("")}</div>`;
  const types = [...new Set([...Object.keys(TY), e.type])];
  const statuses = [...new Set([...SETTABLE, e.status])];
  const people = [...new Set([D.actor, ...D.people.map(p => p.name)].filter(Boolean))];
  const epics = pool().filter(x => x.type === "epic" && !x.closed_like);
  return `<form class="form" id="fEdit"><label>Title<input id="fTitle" value="${esc(e.title)}" placeholder="Short imperative title" required></label>
    ${edit ? `<label>Status${seg("status", statuses.map(s => [s, s === "in_progress" ? "in progress" : s]), e.status, s => stOf(s).c)}</label>` : ""}
    <label>Priority${seg("priority", [0, 1, 2, 3, 4].map(p => [p, "P" + p]), e.priority, p => PC[+p])}</label>
    <label>Type${seg("type", types.map(t => [t, t]), e.type)}</label>
    <label>Assignee<input id="fAssignee" value="${esc(e.assignee)}" placeholder="none" list="dlWho" autocapitalize="off"><datalist id="dlWho">${people.map(a => `<option value="${esc(a)}">`).join("")}</datalist></label>
    <label>Labels<input id="fLabels" value="${esc(e.labels)}" placeholder="comma separated" autocapitalize="off"></label>
    ${!edit ? `<label>Parent<select id="fParent"><option value="">none</option>${epics.map(x => `<option value="${esc(x.id)}" ${x.id === sh.parent ? "selected" : ""}>${esc(shortId(x.id) + " " + x.t)}</option>`).join("")}${sh.parent && !epics.some(x => x.id === sh.parent) ? `<option value="${esc(sh.parent)}" selected>${esc(shortId(String(sh.parent)))}</option>` : ""}</select></label>` : ""}
    <label>Description<textarea id="fDesc" placeholder="Why this exists and what done looks like">${esc(e.description)}</textarea></label>
    ${edit ? `<label>Notes<textarea id="fNotes">${esc(e.notes)}</textarea></label>` : ""}</form>
    <div class="fbtns"><button data-sa="cancel">Cancel</button><button class="pri" data-sa="${edit ? "save" : "docreate"}">${edit ? "Save" : "Create"}</button></div>`;
}

function sheetBody(sh: Sheet): [string, string, string] {
  const i = sh.id ? get(sh.id) : undefined;
  switch (sh.kind) {
    case "status": {
      const ids = sh.ids || [sh.id!];
      const cur = ids.length === 1 && get(ids[0]) ? get(ids[0])!.status : null;
      return [ids.length > 1 ? ids.length + " issues" : "Status", ids.length > 1 ? "bd update --status on every marked issue" : `${esc(shortId(ids[0]))} · ${esc(get(ids[0])?.t || "")}`,
        SETTABLE.map(s => opt("setstatus", ST[s].g, ST[s].w, s === "blocked" ? "stored as blocked; b9s also derives it from open blockers" : s === "closed" ? "asks for a comment" : "", { val: s, color: ST[s].c, cls: cur === s ? "cur" : "" })).join("")
        + opt("defer", "◌", "Defer until…", "bd defer, with an optional date", { color: "var(--orange)" })];
    }
    case "closereason": return ["Close " + (sh.ids!.length > 1 ? sh.ids!.length + " issues" : esc(shortId(sh.ids![0]))), (sh.ids!.length > 1 ? "bd comments add on each issue, then bd close" : "bd comments add, then bd close") + "; leave it empty to close without one",
      `<div class="form"><label>Comment<textarea id="fCloseComment" placeholder="Done: what shipped and where"></textarea></label></div><div class="fbtns"><button data-sa="cancel">Cancel</button><button class="pri" data-sa="doclose">Close</button></div>`];
    case "defer": return ["Defer " + esc(shortId(sh.id!)), "bd defer; leave the date empty to defer without one",
      `<div class="form"><label>Until<input id="fUntil" type="date"></label></div><div class="fbtns"><button data-sa="cancel">Cancel</button><button class="pri" data-sa="dodefer">Defer</button></div>`];
    case "actions": {
      if (!i) return ["", "", ""];
      const ro = D.project.read_only;
      return [esc(shortId(i.id)), esc(i.t), [
        ro ? "" : opt("edit", "✎", "Edit", "title, status, priority, type, assignee, labels, text", { key: "e" }),
        ro ? "" : opt("comment", "✉", "Comment", "", { key: "c" }),
        ro ? "" : opt("status", "◐", "Set status…", "", { key: "S" }),
        ro ? "" : opt("defer", "◌", "Defer…", "bd defer", {}),
        opt("copy", "⧉", "Copy ID", esc(i.id), { key: "y" }),
        opt("copylink", "⧉", "Copy issue link", "", {}),
        opt("copymd", "⧉", "Copy Markdown", "title, fields and description", {}),
        opt("branch", "⎇", "Focus branch", "ancestors and subtree only", { key: "f" }),
        opt("subtree", "⌖", "Focus subtree", "this issue and its descendants", { key: "x" }),
        opt("graph", "⋔", "Dependency graph", "", { key: "g" }),
        opt("mark", "▪", S.marks.has(i.id) ? "Unmark" : "Mark", "start bulk selection", { key: "Space" }),
        ro ? "" : opt("child", "+", "Create child", "parent " + esc(shortId(i.id)), { key: "N" }),
        ro ? "" : opt("delete", "⌫", "Delete", "asks first", { cls: "red", key: "Del" })].join("")];
    }
    case "confirmdelete": return [`Delete ${sh.ids!.length > 1 ? sh.ids!.length + " issues" : esc(shortId(sh.ids![0]))}?`, "This cannot be undone. Dependencies on it are removed too.",
      `<div class="cmd">bd delete ${esc(sh.ids!.join(" "))} --force</div><div class="fbtns"><button data-sa="cancel">Cancel</button><button class="danger" data-sa="dodelete">Delete</button></div>`];
    case "edit": return ["Edit " + esc(sh.id), esc(sh.projectName), formHTML(sh)];
    case "create": return ["New issue", "Created with bd create" + (sh.parent ? " --parent=" + esc(shortId(String(sh.parent))) : ""), formHTML(sh)];
    case "comment": return ["Comment on " + esc(shortId(sh.id!)), "as " + esc(D.actor || "the server's bd actor") + " · bd comments add",
      `<div class="form"><label>Comment<textarea id="fComment" placeholder="Markdown works"></textarea></label></div><div class="fbtns"><button data-sa="cancel">Cancel</button><button class="pri" data-sa="docomment">Send</button></div>`];
    case "projects": {
      if (projectError) return ["Projects", "", `<div class="empty err">${esc(projectError)}</div>`];
      if (!projectList) return ["Projects", "", `<div class="empty">Loading…</div>`];
      const rows = projectList.map(p => opt("proj", p.slot ? String(p.slot) : "·", esc(p.name),
        p.reach && p.reach !== "ok" ? esc(p.reach) : `${p.open} open · ${p.in_progress} in progress · ${p.ready} ready${p.blocked ? " · " + p.blocked + " blocked" : ""}`,
        { val: p.key, key: p.slot ? String(p.slot) : "", cls: p.active && !D.project.all ? "cur" : "" })).join("");
      return ["Projects", "What b9s can read from here", rows + opt("proj", "0", "All projects", "one tree, grouped by project", { val: "*", key: "0", cls: D.project.all ? "cur" : "" })];
    }
    case "health": {
      const h = D.health;
      if (!h) return ["Data source health", "", `<div class="empty">Loading…</div>`];
      const row = (k: string, v: string) => (v ? `<tr><td>${k}</td><td>${v}</td></tr>` : "");
      return ["Data source health", "What b9s web reads, and how it notices changes", `<table class="gtable">
        ${row("Status", h.ok ? `<span class="ok">● ok</span>` : `<span class="err">● problem</span>`)}
        ${row("Source", esc(h.kind + (h.source ? " · " + h.source : "")))}
        ${row("Watcher", esc(h.watching))}
        ${row("Loaded", h.loaded_at ? esc(fmtDate(Date.parse(h.loaded_at))) : "")}
        ${row("Issues", String(h.issues))}
        ${row("Fallback", esc(h.fallback))}
        ${row("Error", h.error ? `<span class="err">${esc(h.error)}</span>` : "")}
        ${row("bd CLI", h.bd_found ? "found on the server" : `<span class="err">not found: writes fail</span>`)}
        ${row("Live push", S.live === "live" ? "SSE connected" : S.live === "stale" ? `<span class="err">disconnected, retrying</span>` : "connecting")}
        ${row("Credentials", "The database password stays on the server. This browser holds a session cookie only.")}
        </table><div class="fbtns"><button data-sa="cancel">Close</button><button class="pri" data-sa="reload">Reload</button></div>`];
    }
    case "identity": return ["Acting as", "bd on the server writes as this actor. Change it where b9s web runs (BD_ACTOR or git config).",
      `<table class="gtable"><tr><td>Actor</td><td>${esc(D.actor || "unknown")}</td></tr>${D.people.length ? `<tr><td>People</td><td>${D.people.map(p => esc(p.name) + (p.kind ? ` <small>(${esc(p.kind)})</small>` : "")).join(", ")}</td></tr>` : ""}</table>`];
    case "sort": return ["Sort", "Same fields as the TUI sort menu",
      (Object.keys(SORTS) as SortKey[]).map(k => opt("setsort", "⇅", k, SORT_HELP[k], { val: k, cls: S.sort === k ? "cur" : "" })).join("")];
    case "treeopts": return ["Tree options", "", opt("sortsheet", "⇅", "Sort", S.sort)
      + opt("wrap", "↩", S.wrap ? "Truncate titles" : "Wrap titles", "TUI v or :wrap", { key: "v" })
      + opt("textsize", "A", "Text size", [100, 115, 130].map(n => (n === S.textSize ? `<b>${n}%</b>` : n + "%")).join(" · "))
      + opt("expandall", "▾", "Expand all", "", { key: "L" }) + opt("collapseall", "▸", "Collapse all", "", { key: "H" })
      + `<div class="sec">Second line shows</div>` + [["status", "Status"], ["prio", "Priority"], ["type", "Type"], ["who", "Assignee"], ["age", "Updated age"], ["kids", "Children progress"], ["deps", "Blocked by and blocks"], ["notes", "Comment count"], ["labels", "Labels"]].map(([k, l]) => opt("col", S.cols.has(k) ? "☑" : "☐", l, "", { val: k })).join("")];
    case "boardopts": return ["Board options", "", `<div class="sec">Group by</div>` + ["status", "priority", "type"].map(g => opt("group", g === S.board.group ? "◉" : "○", g, "", { val: g })).join("")
      + `<div class="sec">Epic lanes</div>` + [["off", "No lanes", "epics show as cards"], ["rows", "Rows", "cards grouped under each epic"], ["rail", "Rail", "epics in a first column; a phone's boxes show rows"]].map(([v, l, s]) => opt("lanes", v === S.board.lanes ? "◉" : "○", l, s, { val: v })).join("")
      + `<div class="sec">Columns</div>` + opt("closedcol", S.st.has("closed") ? "☑" : "☐", "Show closed", "same as the C chip") + opt("unfoldall", "▭", "Unfold all columns", S.board.folded.size + " folded", { key: "Z" })];
    case "pairing": return ["Pairing", "b9s web listens on loopback. Tailscale serve publishes it to your tailnet.",
      `<table class="gtable"><tr><td>This browser</td><td>paired: it holds a session cookie</td></tr><tr><td>Pair another</td><td>open the link <b>b9s web</b> printed at start on the other device</td></tr><tr><td>Revoke</td><td>restart with <b>b9s web --new-token</b> to unpair every device</td></tr></table>`];
    case "log": return ["Write log", "Commands this browser asked the server to run through bd",
      S.log.length ? S.log.map(l => `<div class="cmd ${l.ok ? "" : "err"}">${esc(fmtDate(l.at).slice(11))} ${l.ok ? "" : "failed "}\n$ ${esc(l.cmd)}</div>`).join("") : `<div class="empty">Nothing written yet. Swipe a row.</div>`];
    case "keys": return ["Keys", "The TUI's keys. ? shows this, Esc closes it.", keyTable()];
    case "about": {
      const b = D.build;
      const commit = b.commit_url
        ? `<a href="${esc(b.commit_url)}" target="_blank" rel="noopener">${esc(b.commit.slice(0, 8))} ↗</a>`
        : "unknown";
      return ["b9s version", "The build serving this page. Quote both lines in a bug report.", `<table class="gtable">
        <tr><td>Version</td><td>${esc(b.version || "unknown")}</td></tr>
        <tr><td>Commit</td><td>${commit}</td></tr>
        ${b.modified ? `<tr><td>Modified</td><td>built with uncommitted changes, so the commit alone does not reproduce it</td></tr>` : ""}
        </table>`];
    }
    case "help": return ["Gestures", "No gesture starts in the outer 24 px: both OSes use the edges for back and home.", gestureTable()];
  }
  return ["", "", ""];
}

export function renderSheet(): void {
  const sh = S.sheet, host = $("#sheetHost");
  if (!sh) { host.innerHTML = ""; coverPage(false); return; }
  const [title, sub, body] = sheetBody(sh);
  const fresh = !host.querySelector(".msheet");
  host.innerHTML = `<div class="backdrop ${fresh ? "" : "on"}" data-sa="cancel"></div><section class="msheet ${fresh ? "" : "on"}" role="dialog" aria-label="${esc(title.replace(/<[^>]+>/g, ""))}"><div class="mh" id="mh"><div class="grab"></div><h3>${title}</h3>${sub ? `<p>${sub}</p>` : ""}</div><div class="mb">${body}</div></section>`;
  // A body of text alone, such as the keys and the gestures, has nothing to focus, so it takes the focus itself and the keyboard can scroll it.
  const mb = host.querySelector<HTMLElement>(".mb")!;
  if (!mb.querySelector("a[href], button, input, select, textarea")) mb.tabIndex = 0;
  coverPage(true);
  if (fresh) requestAnimationFrame(() => requestAnimationFrame(() => { host.querySelector(".backdrop")?.classList.add("on"); host.querySelector(".msheet")?.classList.add("on"); }));
}

function readForm() {
  const seg = (n: string) => { const b = document.querySelector<HTMLElement>(`[data-seg="${n}"] .on`); return b ? b.dataset.v! : null; };
  const val = (s: string) => $opt<HTMLInputElement>(s)?.value ?? "";
  return {
    title: val("#fTitle").trim(), status: seg("status"), priority: seg("priority") || "2", type: seg("type") || "task",
    assignee: val("#fAssignee").trim(), labels: val("#fLabels").split(",").map(s => s.trim()).filter(Boolean),
    description: val("#fDesc"), notes: val("#fNotes"), parent: val("#fParent"),
  };
}

/** Update availability without replacing the controls that hold the draft. */
function syncEditForm(): void {
  const sh = S.sheet;
  if (sh?.kind !== "edit") return;
  const away = sh.full?.project_key !== D.project.key;
  const origin = away && sh.projectName === D.project.name ? sh.full?.project_key : sh.projectName;
  $("#mh p").textContent = away ? `Draft from ${origin}. Switch back to that project to save.` : sh.projectName!;
  $<HTMLButtonElement>('[data-sa="save"]').disabled = away || !!sh.saving;
  $("#fEdit").toggleAttribute("inert", !!sh.saving);
}

async function save(sh: Sheet): Promise<void> {
  const f = sh.full;
  if (!f || f.project_key !== D.project.key || sh.saving) return;
  const v = readForm();
  if (!v.title) { $("#fTitle").focus(); return; }
  const fields: Record<string, string> = {};
  if (v.title !== f.title) fields.title = v.title;
  if (v.status && v.status !== f.status) fields.status = v.status;
  if (v.priority !== String(f.priority)) fields.priority = v.priority;
  if (v.type !== f.type) fields.type = v.type;
  if (v.assignee !== (f.assignee || "")) fields.assignee = v.assignee;
  if (v.description !== (f.description || "")) fields.description = v.description;
  if (v.notes !== (f.notes || "")) fields.notes = v.notes;
  const add = v.labels.filter(l => !f.labels.includes(l)), rm = f.labels.filter(l => !v.labels.includes(l));
  if (add.length) fields["add-label"] = add.join(",");
  if (rm.length) fields["remove-label"] = rm.join(",");
  if (!Object.keys(fields).length) { closeSheet(); toast("No changes"); return; }
  const req: WriteRequest = { op: "update", project_key: f.project_key, ids: [f.id], fields };
  sh.saving = true;
  syncEditForm();
  const res = await send(req);
  sh.saving = false;
  if (S.sheet !== sh) return;
  if (res.ok) {
    closeSheet();
    toast("Saved " + shortId(f.id), describe(req));
  } else syncEditForm();
}

async function create(sh: Sheet): Promise<void> {
  const v = readForm();
  if (!v.title) { $("#fTitle").focus(); return; }
  const fields: Record<string, string> = { title: v.title, priority: v.priority, type: v.type };
  if (v.assignee) fields.assignee = v.assignee;
  if (v.labels.length) fields.labels = v.labels.join(",");
  if (v.description) fields.description = v.description;
  if (v.parent) fields.parent = v.parent;
  closeSheet();
  const req: WriteRequest = { op: "create", fields };
  const res = await send(req);
  if (!res.ok) return;
  const id = res.created;
  if (id && get(id)) {
    S.cursor = id;
    revealInTree(id);
    flash(id);
    if (S.st.size && !S.st.has("open")) { S.st.add("open"); saveChips(); }
    render();
    ensureVisible(id);
  }
  toast("Created " + (id ? shortId(id) : "issue"), describe(req));
  void sh;
}

export async function sheetAction(a: string, val: string | undefined): Promise<void> {
  const sh = S.sheet || ({ kind: "" } as Sheet);
  switch (a) {
    case "cancel": closeSheet(); break;
    case "setstatus": {
      const ids = sh.ids || [sh.id!];
      if (val === "closed") { openSheet("closereason", { ids }); break; }
      closeSheet();
      if (sh.ids) endMarking();
      await setStatus(ids, val!);
      break;
    }
    case "doclose": {
      const text = $<HTMLTextAreaElement>("#fCloseComment").value.trim(), ids = sh.ids!;
      closeSheet();
      if (ids.length > 1 || S.marking) endMarking();
      await setStatus(ids, "closed", text);
      break;
    }
    case "defer": openSheet("defer", { id: sh.id || (sh.ids && sh.ids[0]) }); break;
    case "dodefer": {
      const until = $<HTMLInputElement>("#fUntil").value, id = sh.id!;
      closeSheet();
      if (readOnly()) break;
      const req: WriteRequest = { op: "defer", ids: [id], until: until || undefined };
      const res = await send(req);
      if (res.ok) toast(`Deferred ${shortId(id)}${until ? " until " + until : ""}`, describe(req));
      break;
    }
    case "edit": await openEdit(sh.id!); break;
    case "comment": openSheet("comment", { id: sh.id }); break;
    case "status": openSheet("status", { id: sh.id }); break;
    case "copy": { const id = sh.id!; closeSheet(); toast(await copyText(id) ? "Copied " + id : "Clipboard refused. ID: " + id); break; }
    case "copylink": closeSheet(); await copyIssueLink(sh.id!); break;
    case "copymd": closeSheet(); await copyIssueMarkdown(sh.id!); break;
    case "branch": case "subtree": closeSheet(); setFocus(sh.id!, a); break;
    case "graph": closeSheet(); S.graph = [sh.id!]; S.detail = null; S.view = "graph"; render(); break;
    case "mark": closeSheet(); toggleMark(sh.id!); break;
    case "child": openSheet("create", { parent: sh.id }); break;
    case "delete": openSheet("confirmdelete", { ids: [sh.id!] }); break;
    case "dodelete": { const ids = sh.ids!; closeSheet(); if (ids.length > 1 || S.marking) endMarking(); await deleteIssues(ids); break; }
    case "save": await save(sh); break;
    case "docreate": await create(sh); break;
    case "docomment": {
      const t = $<HTMLTextAreaElement>("#fComment").value.trim();
      if (!t) { $("#fComment").focus(); break; }
      const id = sh.id!;
      closeSheet();
      if (readOnly()) break;
      const req: WriteRequest = { op: "comment", ids: [id], text: t };
      const res = await send(req);
      if (res.ok) {
        toast("Comment added", describe(req));
        requestAnimationFrame(() => { const b = $opt("#dbody"); if (b) b.scrollTop = b.scrollHeight; });
      }
      break;
    }
    case "proj": closeSheet(); await switchProject(val!); break;
    case "reload": closeSheet(); await reload(); break;
    case "setsort": S.sort = val as SortKey; store.set("sort", S.sort); closeSheet(); render(); break;
    case "sortsheet": openSheet("sort"); break;
    case "wrap": S.wrap = !S.wrap; store.set("wrap", S.wrap); closeSheet(); render(); toast(S.wrap ? "Titles wrap" : "Titles truncate"); break;
    case "textsize": S.textSize = S.textSize === 100 ? 115 : S.textSize === 115 ? 130 : 100; store.set("textSize", S.textSize); applyTextSize(); renderSheet(); render(); break;
    case "expandall": S.folded.clear(); closeSheet(); render(); break;
    case "collapseall": pool().forEach(i => { if (kids(i.id).length) S.folded.add(i.id); }); closeSheet(); render(); break;
    case "col": if (S.cols.has(val!)) S.cols.delete(val!); else S.cols.add(val!); store.set("cols", [...S.cols]); renderSheet(); render(); break;
    case "group": S.board.group = val as typeof S.board.group; store.set("boardGroup", val); S.board.folded.clear(); saveBoardFolded(); renderSheet(); render(); break;
    case "lanes": S.board.lanes = val as typeof S.board.lanes; store.set("boardLanes", val); renderSheet(); render(); break;
    case "closedcol": if (S.st.has("closed")) S.st.delete("closed"); else S.st.add("closed"); saveChips(); renderSheet(); render(); break;
    case "unfoldall": S.board.folded.clear(); saveBoardFolded(); renderSheet(); render(); break;
  }
}

export function applyTextSize(): void {
  document.documentElement.style.fontSize = (13 * S.textSize) / 100 + "px";
}

export async function openEdit(id: string): Promise<void> {
  if (readOnly()) return;
  const read = beginEditRead(id);
  const projectName = D.project.name || read.project;
  try {
    const full = await readFullIssue(id);
    if (currentEditRead() === read) openSheet("edit", { id, full, projectName });
  } catch (e) {
    if (currentEditRead() === read) {
      cancelEditRead();
      toast("Could not load " + shortId(id) + ": " + (e instanceof Error ? e.message : String(e)));
    }
  }
}

async function copyIssueLink(id: string): Promise<void> {
  const link = issueLink(id);
  toast(await copyText(link) ? "Copied issue link" : "Clipboard refused. Link: " + link);
}

export async function copyIssueMarkdown(id: string): Promise<void> {
  toast(await copyText(await markdownOf(id)) ? "Copied " + shortId(id) + " as Markdown" : "Clipboard refused");
}

async function markdownOf(id: string): Promise<string> {
  const f = await readFullIssue(id).catch(() => null);
  const i = get(id)!;
  const lines = [`# ${id}: ${i.t}`, "", `- status: ${i.status}`, `- priority: P${i.priority}`, `- type: ${i.type}`];
  if (i.assignee) lines.push(`- assignee: ${i.assignee}`);
  if (i.labels.length) lines.push(`- labels: ${i.labels.join(", ")}`);
  if (i.parent) lines.push(`- parent: ${i.parent}`);
  if (i.blocked_by.length) lines.push(`- blocked by: ${i.blocked_by.join(", ")}`);
  if (f?.description) lines.push("", f.description);
  if (f?.close_reason) lines.push("", "### Close Reason", f.close_reason);
  if (f?.metadata) lines.push("", "### Metadata", "", "    " + f.metadata.replace(/\n/g, "\n    "));
  return lines.join("\n");
}

async function loadProjects(): Promise<void> {
  projectList = null; projectError = "";
  try { projectList = (await api.projects()).projects; } catch (e) { projectError = e instanceof Error ? e.message : String(e); }
  if (S.sheet && S.sheet.kind === "projects") renderSheet();
}

/* ================= context menu ================= */

/**
 * The issue the context menu is open for. It travels with the menu rather
 * than the cursor, so a live update that redraws the rows under the menu
 * changes nothing, and an action lands on the issue the menu was opened on.
 */
let menuFor: string | null = null;

export const menuOpen = (): boolean => !!menuFor;

export function closeMenu(): void {
  if (!menuFor) return;
  menuFor = null;
  $("#menuHost").innerHTML = "";
}

const mitem = (a: string, g: string, x: string, key = "", cls = "") =>
  `<button role="menuitem" class="${cls}" data-cm="${a}"><span class="g" aria-hidden="true">${g}</span><span class="x">${x}</span>${key ? `<kbd>${esc(key)}</kbd>` : ""}</button>`;

/**
 * openMenu shows the context menu for an issue at a point in the viewport:
 * the four swipe actions (start or stop, the status picker, close, the
 * action sheet) and the ones a mouse user expects beside them. The menu
 * stays inside #app: near an edge it moves up or left rather than off it.
 */
export function openMenu(id: string, x: number, y: number): void {
  const i = get(id);
  if (!i) return;
  cancelEditRead();
  const ro = D.project.read_only, closed = eff(i) === "closed", stop = nextStatus(i) === "open";
  const items = [
    mitem("open", "›", "Open", "Enter"),
    ro ? "" : mitem("toggle", closed || stop ? "○" : "◐", closed ? "Reopen" : stop ? "Stop" : "Start"),
    ro ? "" : mitem("status", "◐", "Set status…", "S"),
    ro || closed ? "" : mitem("close", "✓", "Close", "K"),
    `<div class="csep"></div>`,
    ro ? "" : mitem("edit", "✎", "Edit", "e"),
    ro ? "" : mitem("comment", "✉", "Comment", "c"),
    mitem("copy", "⧉", "Copy ID", "y"),
    mitem("copylink", "⧉", "Copy issue link"),
    mitem("mark", "▪", S.marks.has(id) ? "Unmark" : "Mark", "Space"),
    `<div class="csep"></div>`,
    mitem("more", "⋯", "More…"),
    ro ? "" : mitem("delete", "⌫", "Delete…", "Del", "red"),
  ];
  menuFor = id;
  const host = $("#menuHost");
  host.innerHTML = `<div class="cmenu" role="menu" tabindex="-1" aria-label="Actions for ${esc(shortId(id))}" data-id="${esc(id)}"><div class="cmh"><span class="id">${esc(shortId(id))}</span><span class="t">${esc(i.t)}</span></div>${items.join("")}</div>`;
  const m = host.firstElementChild as HTMLElement;
  const app = $("#app"), ar = app.getBoundingClientRect();
  m.style.left = Math.max(4, Math.min(x - ar.left, app.clientWidth - m.offsetWidth - 4)) + "px";
  m.style.top = Math.max(4, Math.min(y - ar.top, app.clientHeight - m.offsetHeight - 4)) + "px";
  m.focus({ preventScroll: true });
}

/**
 * menuKey gives the open menu the keyboard: the arrows, j and k and Tab walk
 * the items, Enter and Space pick one, and any other key closes it, as a
 * native menu does. It reports whether it took the key.
 */
export function menuKey(e: KeyboardEvent): boolean {
  if (!menuFor) return false;
  const k = e.key;
  if (k === "Shift" || k === "Control" || k === "Alt" || k === "Meta") return true;
  const items = [...document.querySelectorAll<HTMLButtonElement>("#menuHost .cmenu button")];
  const at = items.indexOf(document.activeElement as HTMLButtonElement);
  const go = (n: number) => items[(n + items.length) % items.length]?.focus();
  if (k === "ArrowDown" || k === "j" || (k === "Tab" && !e.shiftKey)) go(at + 1);
  else if (k === "ArrowUp" || k === "k" || (k === "Tab" && e.shiftKey)) go(at < 0 ? items.length - 1 : at - 1);
  else if (k === "Home") go(0);
  else if (k === "End") go(items.length - 1);
  else if ((k === "Enter" || k === " ") && at >= 0) items[at].click();
  else closeMenu();
  return true;
}

/** menuAction runs the item picked from the menu, on the issue the menu was opened for. */
export async function menuAction(a: string): Promise<void> {
  const id = menuFor;
  closeMenu();
  const i = id ? get(id) : undefined;
  if (!id || !i) return;
  switch (a) {
    case "open": openDetail(id); break;
    case "toggle": await setStatus([id], nextStatus(i)); break;
    case "status": if (!readOnly()) openSheet("status", { id }); break;
    case "close": if (eff(i) !== "closed") await setStatus([id], "closed"); break;
    case "edit": await openEdit(id); break;
    case "comment": if (!readOnly()) openSheet("comment", { id }); break;
    case "copy": toast(await copyText(id) ? "Copied " + id : "Clipboard refused. ID: " + id); break;
    case "copylink": await copyIssueLink(id); break;
    case "mark": toggleMark(id); break;
    case "more": openSheet("actions", { id }); break;
    case "delete": if (!readOnly()) openSheet("confirmdelete", { ids: [id] }); break;
  }
}

/* ================= taps ================= */

export async function act(a: string): Promise<void> {
  const cur = detailId();
  switch (a) {
    case "projects": if (D.public) { toast("This demo shows one project"); break; } openSheet("projects"); void loadProjects(); break;
    case "health": openSheet("health"); api.health().then(h => { D.health = h; if (S.sheet?.kind === "health") renderSheet(); render(); }, () => { /* the snapshot's health still shows */ }); break;
    case "identity": openSheet("identity"); break;
    case "about": openSheet("about"); break;
    case "help": openSheet("help"); break;
    case "create": {
      if (readOnly()) break;
      const d = S.detail ? get(cur) : undefined;
      openSheet("create", { parent: d ? (d.type === "epic" ? d.id : d.parent || null) : null });
      break;
    }
    case "follow": S.follow = !S.follow; store.set("follow", S.follow); render(); toast(S.follow ? "Follow on: live changes move the cursor" : "Follow off"); break;
    case "search": S.view = "search"; $<HTMLInputElement>("#sIn").value = S.text; render(); setTimeout(() => $("#sIn").focus(), 50); break;
    case "clearq": setText(""); render(); break;
    case "allq": S.st.clear(); S.ready = false; saveChips(); setText(""); S.focus = null; render(); break;
    case "sort": openSheet("sort"); break;
    case "unfocus": S.focus = null; render(); break;
    case "markall": {
      const ids = visibleRowIds();
      const all = ids.every(x => S.marks.has(x));
      ids.forEach(x => (all ? S.marks.delete(x) : S.marks.add(x)));
      if (!S.marks.size) S.marking = false;
      render();
      break;
    }
    case "bulkstatus": if (!readOnly()) openSheet("status", { ids: [...S.marks] }); break;
    case "bulkclose": if (!readOnly()) openSheet("closereason", { ids: [...S.marks] }); break;
    case "bulkdelete": if (!readOnly()) openSheet("confirmdelete", { ids: [...S.marks] }); break;
    case "unmark": endMarking(); render(); break;
    case "undo": if (undoFn) { const f = undoFn; undoFn = null; hideToast(); f(); } break;
    case "dback": if (S.detail) { S.detail.stack.pop(); S.cursor = S.detail.stack[S.detail.stack.length - 1]; render(); } break;
    case "dprev": case "dnext": {
      const sib = siblings(cur), next = sib[sib.indexOf(cur) + (a === "dnext" ? 1 : -1)];
      if (!next) break;
      S.cursor = next;
      if (S.detail) S.detail.stack = [next];
      render();
      ensureVisible(next);
      break;
    }
    case "dclose": closeDetail(); break;
    case "commentsort": S.commentsOldestFirst = !S.commentsOldestFirst; store.set("commentsOldestFirst", S.commentsOldestFirst); render(); break;
    case "dretry": retryDetail(); break;
    case "dsize": if (S.detail) { S.detail.size = S.detail.size === "full" ? "half" : "full"; render(); } break;
    case "dfocus": setFocus(cur, "subtree"); break;
    case "dbranch": setFocus(cur, "branch"); break;
    case "dgraph": S.graph = [cur]; S.detail = null; S.view = "graph"; render(); break;
    case "status": if (!readOnly()) openSheet("status", { id: cur }); break;
    case "edit": await openEdit(cur); break;
    case "comment": if (!readOnly()) openSheet("comment", { id: cur }); break;
    case "actions": openSheet("actions", { id: cur }); break;
    case "unfoldall": S.board.folded.clear(); saveBoardFolded(); render(); toast("Unfolded all columns"); break;
    case "boardopts": openSheet("boardopts"); break;
    case "closedmore": S.board.closedLimit += 50; renderBoard(); break;
    case "treeopts": openSheet("treeopts"); break;
    case "graph": S.graph = []; S.view = "graph"; render(); break;
    case "releases": S.view = "releases"; render(); break;
    case "togglechips": S.chips = !S.chips; store.set("chipRow", S.chips); render(); break;
    case "pairing": openSheet("pairing"); break;
    case "log": openSheet("log"); break;
    case "reload": await reload(); break;
    case "retrylive": retryLive(); break;
    case "applysearch": {
      const inp = $<HTMLInputElement>("#sIn"), v = inp.value;
      // A focused input inside a hidden view would still take every key.
      inp.blur();
      setText(v); remember(v.trim());
      S.view = "tree";
      render();
      break;
    }
  }
}

let retryLive = () => { /* set by main once the live stream exists */ };
export function setRetryLive(f: () => void): void { retryLive = f; }

/* ================= board ================= */

/**
 * tabTap folds the column whose header was tapped, or unfolds it. A phone box
 * folds to its header in place, so every box may fold; a wide column folds to
 * a rail, and the last open one stays. The fold is kept across a reload.
 */
export function tabTap(k: string): void {
  const name = (boardCols().find(([c]) => c === k) || [k, k])[1];
  const wide = split();
  if (S.board.folded.has(k)) {
    S.board.folded.delete(k);
    saveBoardFolded();
    renderBoard();
    if (wide) toast("Unfolded " + name);
    return;
  }
  if (wide && openCols().length < 2) { toast("The last open column cannot fold"); return; }
  S.board.folded.add(k);
  if (k === "closed") S.board.closedLimit = 50;
  saveBoardFolded();
  renderBoard();
  if (wide) toast("Folded " + name + " · Z unfolds");
}

export function foldSubtree(id: string): void {
  const target = !S.folded.has(id);
  [id, ...descendants(id)].forEach(x => { if (kids(x).length) { if (target) S.folded.add(x); else S.folded.delete(x); } });
  toast(target ? "Folded subtree" : "Expanded subtree");
  render();
}

export { haptic, queryString };
