// Pointer gestures. Every handler is bound once, on a host element that
// survives re-renders, and finds its target by delegation.

import { D, eff, get, laneOf } from "./data";
import {
  act, applySuggestion, chipTap, closeDetail, closeMenu, closeSheet, foldSubtree, menuAction, menuKey, menuOpen, moveCard,
  nextStatus, openDetail, openMenu, openSheet, reload, setStatus, sheetAction, swipeRightLabel, showTree, tabTap, toast, toggleMark,
  markRange, hideToast,
} from "./actions";
import { adoptCursor, onKey } from "./keys";
import { memoryBack } from "./memory";
import { canGoBack } from "./nav";
import { appW, colOf, ensureVisible, fullH, halfH, keepRowShown, markCellEdges, openCols, railShown, render, renderBoard, renderSearch, revealBoardCursor, siblings, treeList } from "./render";
import { S, chipRowVisible, setQueryPinned, stepLanes } from "./state";
import { $, desktop, haptic, observeSize, sizeClassOf, split, store } from "./util";

export const SHORT = 0.2, LONG = 0.55, LP_MS = 450, EDGE = 24;

interface RowGesture {
  row: HTMLElement; id: string; x0: number; y0: number; pid: number; w: number;
  mode: null | "swipe" | "scroll" | "press" | "none" | "pull"; chev: boolean; edge: boolean; type: string;
  container: HTMLElement; lp: number;
}

let G: RowGesture | null = null;
let DRAG = false;

/** busy is true while a finger is on a row, a card or a sheet, when a re-render would pull it away. */
export const busy = () => !!G || DRAG || !!B || !!detailDrag || !!bodySwipe;

const localX = (clientX: number) => clientX - $("#app").getBoundingClientRect().left;
const inDeadZone = (clientX: number) => { const x = localX(clientX); return x < EDGE || x > appW() - EDGE; };

let lastChev = { id: "", t: 0 };

function bindRows(container: HTMLElement): void {
  container.addEventListener("pointerdown", e => {
    const row = (e.target as HTMLElement).closest<HTMLElement>(".row");
    if (!row || e.button > 0 || !row.dataset.id) return;
    const g: RowGesture = {
      row, id: row.dataset.id, x0: e.clientX, y0: e.clientY, mode: null, pid: e.pointerId,
      chev: !!(e.target as HTMLElement).closest("[data-chev]"), w: row.getBoundingClientRect().width,
      edge: inDeadZone(e.clientX), type: e.pointerType, container, lp: 0,
    };
    g.lp = window.setTimeout(() => {
      if (G === g && !g.mode) {
        g.mode = "press";
        haptic(12);
        if (S.marking && S.marks.size) markRange(g.id); else toggleMark(g.id);
      }
    }, LP_MS);
    G = g;
  });
  container.addEventListener("pointermove", e => {
    if (!G || e.pointerId !== G.pid || G.container !== container) return;
    const dx = e.clientX - G.x0, dy = e.clientY - G.y0;
    if (!G.mode) {
      if (Math.abs(dx) > 10 && Math.abs(dx) > Math.abs(dy) * 1.3) {
        clearTimeout(G.lp);
        if (G.edge || S.marking || S.view === "graph") { G.mode = "none"; return; }
        G.mode = "swipe";
        try { G.row.setPointerCapture(G.pid); } catch { /* capture is best effort */ }
        G.row.classList.remove("snap");
      } else if (Math.abs(dy) > 8) {
        clearTimeout(G.lp);
        const tl = $("#treeList");
        G.mode = G.type === "mouse" && dy > 0 && tl.scrollTop <= 0 && container.id === "treeRows" ? "pull" : "scroll";
      }
    }
    if (G.mode === "swipe") swipeMove(G, dx);
    if (G.mode === "pull") pullMove(dy);
  });
  const end = (e: PointerEvent) => {
    if (!G || e.pointerId !== G.pid || G.container !== container) return;
    clearTimeout(G.lp);
    const g = G;
    G = null;
    if (e.type === "pointercancel") { if (g.mode === "swipe") snapBack(g.row); if (g.mode === "pull") pullEnd(false); return; }
    if (g.mode === "swipe") { swipeEnd(g, e.clientX - g.x0); return; }
    if (g.mode === "pull") { pullEnd(true); return; }
    if (g.mode) return;
    if (g.chev && !S.marking) {
      const now = performance.now(), dbl = lastChev.id === g.id && now - lastChev.t < 320;
      lastChev = { id: g.id, t: now };
      if (dbl) foldSubtree(g.id);
      else { if (S.folded.has(g.id)) S.folded.delete(g.id); else S.folded.add(g.id); render(); }
      return;
    }
    if (S.marking) { toggleMark(g.id); return; }
    if (S.view === "graph") { S.graph.push(g.id); S.cursor = g.id; render(); return; }
    openDetail(g.id);
  };
  container.addEventListener("pointerup", end);
  container.addEventListener("pointercancel", end);
}

function swipeMove(g: RowGesture, dx: number): void {
  const i = get(g.id);
  if (!i) return;
  const lim = g.w * 0.85, x = Math.abs(dx) > lim ? Math.sign(dx) * (lim + (Math.abs(dx) - lim) * 0.25) : dx;
  g.row.querySelector<HTMLElement>(".rc")!.style.transform = `translateX(${x}px)`;
  const ul = g.row.querySelector<HTMLElement>(".ul")!, ur = g.row.querySelector<HTMLElement>(".ur")!;
  ul.style.visibility = dx > 0 ? "visible" : "hidden";
  ur.style.visibility = dx < 0 ? "visible" : "hidden";
  const f = Math.abs(dx) / g.w;
  if (dx > 0) { ul.className = "ul" + (f >= LONG ? " long" : f < SHORT ? " weak" : ""); ul.textContent = f >= LONG ? "◉ status…" : swipeRightLabel(i); }
  else {
    const closed = eff(i) === "closed";
    ur.className = "ur" + (f >= LONG ? " long" : f < SHORT || closed ? " weak" : "");
    ur.textContent = f >= LONG ? "actions ⋯" : closed ? "already closed" : "close ✓";
  }
}

function snapBack(row: HTMLElement): void {
  row.classList.add("snap");
  const rc = row.querySelector<HTMLElement>(".rc");
  if (rc) rc.style.transform = "";
}

function swipeEnd(g: RowGesture, dx: number): void {
  const f = Math.abs(dx) / g.w, i = get(g.id);
  snapBack(g.row);
  if (f < SHORT || !i) return;
  if (dx > 0) { if (f >= LONG) openSheet("status", { id: g.id }); else void setStatus([g.id], nextStatus(i)); }
  else if (f >= LONG) openSheet("actions", { id: g.id });
  else if (eff(i) !== "closed") void setStatus([g.id], "closed");
}

/* ================= pull to reload ================= */

let pullD = 0;
function pullMove(dy: number): void {
  const ptr = $("#ptr");
  pullD = dy;
  const h = Math.min(dy * 0.5, 64);
  ptr.style.transition = "none";
  ptr.style.height = h + "px";
  ptr.classList.toggle("ready", h >= 48);
  ptr.textContent = h >= 48 ? "↻ release to reload" : "↓ pull to reload";
}
function pullEnd(commit: boolean): void {
  const ptr = $("#ptr");
  ptr.style.transition = "";
  if (commit && pullD * 0.5 >= 48) void reload(); else ptr.style.height = "0";
  pullD = 0;
}

function bindPull(): void {
  const tl = $("#treeList");
  let P: { y0: number; d: number } | null = null;
  tl.addEventListener("touchstart", e => { if (tl.scrollTop <= 0 && !S.marking) P = { y0: e.touches[0].clientY, d: 0 }; }, { passive: true });
  tl.addEventListener("touchmove", e => {
    if (!P || (G && G.mode === "swipe")) return;
    const d = e.touches[0].clientY - P.y0;
    if (d < 0) { P = null; pullMove(0); return; }
    P.d = d;
    pullMove(d);
  }, { passive: true });
  tl.addEventListener("touchend", () => { if (!P) return; P = null; pullEnd(true); });
}

/* ================= header ================= */

function bindHeader(): void {
  const hd = $("#hd");
  let h: { y0: number } | null = null;
  hd.addEventListener("pointerdown", e => { h = { y0: e.clientY }; });
  hd.addEventListener("pointermove", e => {
    if (h && e.clientY - h.y0 > 26) {
      h = null;
      void act("togglechips").then(() => toast(chipRowVisible() ? "Chips shown" : "Chips hidden · swipe down again"));
    }
  });
  hd.addEventListener("pointerup", () => { h = null; });
  hd.addEventListener("pointercancel", () => { h = null; });
}

/* ================= detail sheet ================= */

let detailDrag: { y0: number; h0: number; moved: boolean; sec: HTMLElement } | null = null;
/** setDetent moves the phone sheet to the half or the full detent. */
function setDetent(size: "half" | "full"): void {
  if (!S.detail || S.detail.size === size) return;
  S.detail.size = size;
  haptic(8);
  render();
}

/**
 * bindDetents moves the phone sheet between its detents from the text: a
 * scroll up in the half sheet raises it, and a pull down from the top of the
 * text lowers full to half and closes half. Touch events keep firing while
 * the browser scrolls natively, which cancels the pointer events, so the
 * drag is read from them.
 */
function bindDetents(host: HTMLElement): void {
  let t: { y0: number; top: number; body: HTMLElement; done: boolean } | null = null;
  host.addEventListener("touchstart", e => {
    const body = (e.target as HTMLElement).closest<HTMLElement>("#dbody");
    t = body && S.detail && !split() ? { y0: e.touches[0].clientY, top: body.scrollTop, body, done: false } : null;
  }, { passive: true });
  host.addEventListener("touchmove", e => {
    if (!t || t.done || !S.detail) return;
    const dy = e.touches[0].clientY - t.y0;
    if (S.detail.size === "half" && dy < -16) { t.done = true; setDetent("full"); return; }
    if (t.top <= 0 && t.body.scrollTop <= 0 && dy > 70) {
      t.done = true;
      if (S.detail.size === "full") setDetent("half"); else closeDetail();
    }
  }, { passive: true });
  host.addEventListener("touchend", () => { t = null; }, { passive: true });
  host.addEventListener("wheel", e => {
    const body = (e.target as HTMLElement).closest<HTMLElement>("#dbody");
    if (!body || !S.detail || split()) return;
    if (S.detail.size === "half" && e.deltaY > 6) setDetent("full");
    else if (S.detail.size === "full" && body.scrollTop <= 0 && e.deltaY < -30) setDetent("half");
  }, { passive: true });
}

let bodySwipe: { x0: number; y0: number; pid: number; mode: null | "h" | "v"; edge: boolean; body: HTMLElement } | null = null;

function bindDetail(): void {
  const host = $("#detailHost");
  bindDetents(host);
  host.addEventListener("pointerdown", e => {
    const t = e.target as HTMLElement;
    const head = t.closest<HTMLElement>("#dhead");
    if (head && !t.closest("button") && !split()) {
      const sec = head.closest<HTMLElement>(".detail")!;
      detailDrag = { y0: e.clientY, h0: sec.getBoundingClientRect().height, moved: false, sec };
      try { head.setPointerCapture(e.pointerId); } catch { /* best effort */ }
      sec.classList.add("drag");
      return;
    }
    const body = t.closest<HTMLElement>("#dbody");
    if (body && e.button === 0) bodySwipe = { x0: e.clientX, y0: e.clientY, pid: e.pointerId, mode: null, edge: inDeadZone(e.clientX), body };
  });
  host.addEventListener("pointermove", e => {
    if (detailDrag) {
      const dy = e.clientY - detailDrag.y0;
      if (Math.abs(dy) > 4) detailDrag.moved = true;
      detailDrag.sec.style.height = Math.max(80, detailDrag.h0 - dy) + "px";
      return;
    }
    const s = bodySwipe;
    if (!s || e.pointerId !== s.pid) return;
    const dx = e.clientX - s.x0, dy = e.clientY - s.y0;
    if (!s.mode) {
      if (Math.abs(dx) > 12 && Math.abs(dx) > Math.abs(dy) * 1.3 && !s.edge) {
        s.mode = "h";
        try { s.body.setPointerCapture(s.pid); } catch { /* best effort */ }
        s.body.classList.remove("snap");
      } else if (Math.abs(dy) > 10) s.mode = "v";
    }
    if (s.mode === "h") { s.body.style.transform = `translateX(${dx}px)`; s.body.style.opacity = String(1 - Math.min(Math.abs(dx) / 400, 0.5)); }
  });
  const up = (e: PointerEvent) => {
    if (detailDrag) {
      const d = detailDrag;
      detailDrag = null;
      d.sec.classList.remove("drag");
      if (!S.detail) return;
      const h = d.h0 - (e.clientY - d.y0);
      if (!d.moved) { d.sec.style.height = ""; if (e.type === "pointerup") setDetent(S.detail.size === "full" ? "half" : "full"); return; }
      if (h < halfH() * 0.62) { closeDetail(); return; }
      S.detail.size = h > (halfH() + fullH()) / 2 ? "full" : "half";
      d.sec.style.height = "";
      render();
      return;
    }
    const g = bodySwipe;
    bodySwipe = null;
    if (!g || g.mode !== "h" || !S.detail) return;
    const dx = e.clientX - g.x0, body = g.body;
    body.classList.add("snap");
    const id = S.detail.stack[S.detail.stack.length - 1], sib = siblings(id), pos = sib.indexOf(id);
    const next = dx < 0 ? sib[pos + 1] : sib[pos - 1];
    if (Math.abs(dx) < appW() * 0.22 || !next) {
      body.style.transform = ""; body.style.opacity = "";
      if (!next && Math.abs(dx) > 40) toast(dx < 0 ? "Last sibling" : "First sibling");
      return;
    }
    body.style.transform = `translateX(${dx < 0 ? -appW() : appW()}px)`;
    body.style.opacity = "0";
    setTimeout(() => {
      if (!S.detail || S.detail.stack[S.detail.stack.length - 1] !== id) return;
      S.detail.stack[S.detail.stack.length - 1] = next;
      S.cursor = next;
      render();
      ensureVisible(next);
      const nb = document.getElementById("dbody");
      if (!nb) return;
      nb.style.transform = `translateX(${dx < 0 ? appW() : -appW()}px)`;
      nb.style.opacity = "0";
      requestAnimationFrame(() => { nb.classList.add("snap"); nb.style.transform = ""; nb.style.opacity = ""; });
    }, 170);
  };
  host.addEventListener("pointerup", up);
  host.addEventListener("pointercancel", up);
}

/* ================= modal sheet ================= */

function bindSheet(): void {
  const host = $("#sheetHost");
  let d: { y0: number; sh: HTMLElement } | null = null;
  host.addEventListener("pointerdown", e => {
    const mh = (e.target as HTMLElement).closest<HTMLElement>("#mh");
    if (!mh) return;
    const sh = mh.closest<HTMLElement>(".msheet")!;
    d = { y0: e.clientY, sh };
    try { mh.setPointerCapture(e.pointerId); } catch { /* best effort */ }
    sh.style.transition = "none";
  });
  host.addEventListener("pointermove", e => { if (d) d.sh.style.transform = `translateY(${Math.max(0, e.clientY - d.y0)}px)`; });
  const up = (e: PointerEvent) => {
    if (!d) return;
    const dy = e.clientY - d.y0, sh = d.sh;
    d = null;
    sh.style.transition = ""; sh.style.transform = "";
    if (dy > 70) closeSheet();
  };
  host.addEventListener("pointerup", up);
  host.addEventListener("pointercancel", up);
}

/* ================= board ================= */

interface BoardGesture {
  tab?: string; col?: HTMLElement; card?: HTMLElement | null; id?: string; lane?: HTMLElement | null; epic?: HTMLElement | null;
  x0: number; y0: number; pid: number; mode: null | "scroll" | "drag"; lp?: number;
  /** wide is the side-by-side board, where a mouse drags at once; a phone's boxes wait for a long press */
  wide?: boolean; mouse?: boolean;
  /** lopen is a tap on the epic named in a lane header, which opens the epic instead of folding */
  lopen?: boolean;
  ghost?: HTMLElement; ox?: number; oy?: number; target?: string | null;
}
let B: BoardGesture | null = null;

function bindBoard(): void {
  const v = $("#vBoard"), app = $("#app");
  document.addEventListener("touchmove", e => { if (DRAG) e.preventDefault(); }, { passive: false });
  // A scroll event does not bubble, so the board's host takes a scrolling cell's on the way down.
  v.addEventListener("scroll", e => { const box = e.target as HTMLElement; if (box.classList?.contains("wbox")) markCellEdges(box); }, { capture: true, passive: true });
  v.addEventListener("pointerdown", e => {
    if (e.button > 0) return;
    const t = e.target as HTMLElement;
    const tab = t.closest<HTMLElement>("[data-tab]");
    if (tab) { B = { tab: tab.dataset.tab, pid: e.pointerId, x0: e.clientX, y0: e.clientY, mode: null }; return; }
    const col = t.closest<HTMLElement>("#bcol, #wboard");
    if (!col) return;
    const card = t.closest<HTMLElement>("[data-card]");
    const b: BoardGesture = {
      col, card, id: card?.dataset.card, x0: e.clientX, y0: e.clientY, pid: e.pointerId, mode: null,
      lane: t.closest<HTMLElement>("[data-lane]"), lopen: !!t.closest("[data-lopen]"), epic: t.closest<HTMLElement>("[data-epic]"), wide: col.id === "wboard", mouse: e.pointerType === "mouse",
    };
    if (card && !D.project.read_only && !(b.wide && b.mouse)) b.lp = window.setTimeout(() => { if (B === b && !b.mode) startDrag(b, app); }, LP_MS);
    B = b;
  });
  v.addEventListener("pointermove", e => {
    if (!B || e.pointerId !== B.pid) return;
    if (B.mode === "drag") { dragMove(B, e, app); return; }
    if (B.tab || B.mode) return;
    const dx = e.clientX - B.x0, dy = e.clientY - B.y0;
    // A mouse on the wide board drags at once; a finger, and a mouse on a phone, long-press first.
    if (B.wide && B.mouse && B.card && !D.project.read_only && Math.hypot(dx, dy) > 5) { startDrag(B, app); dragMove(B, e, app); return; }
    if (Math.abs(dx) > 8 || Math.abs(dy) > 8) { clearTimeout(B.lp); B.mode = "scroll"; }
  });
  const end = (e: PointerEvent) => {
    if (!B || e.pointerId !== B.pid) return;
    clearTimeout(B.lp);
    const b = B;
    B = null;
    if (b.mode === "drag") { finishDrag(b, e.type === "pointercancel"); return; }
    if (e.type === "pointercancel" || b.mode) return;
    // A column header folds its column, a phone box to its header and a wide column to a rail, or unfolds it.
    if (b.tab) { if (Math.abs(e.clientX - b.x0) < 10) tabTap(b.tab); return; }
    if (b.lane) {
      const l = b.lane.dataset.lane!;
      if (b.lopen) { openDetail(l); return; }
      // An epic cell's button steps its lane's height; a lane header folds the lane.
      if (b.epic) stepLanes([l]);
      else if (S.board.laneFold.has(l)) S.board.laneFold.delete(l); else S.board.laneFold.add(l);
      renderBoard();
      return;
    }
    if (b.epic) {
      const l = b.epic.dataset.epic!;
      if (l !== "none") openDetail(l);
      else { S.cursor = l; renderBoard(); }
      return;
    }
    if (b.card && b.id) openDetail(b.id);
  };
  v.addEventListener("pointerup", end);
  v.addEventListener("pointercancel", end);
}

function startDrag(b: BoardGesture, app: HTMLElement): void {
  b.mode = "drag";
  DRAG = true;
  haptic(15);
  const card = b.card!, r = card.getBoundingClientRect(), ar = app.getBoundingClientRect();
  const ghost = card.cloneNode(true) as HTMLElement;
  ghost.classList.add("ghost");
  ghost.style.width = r.width + "px";
  b.ox = b.x0 - r.left; b.oy = b.y0 - r.top;
  ghost.style.left = r.left - ar.left + "px";
  ghost.style.top = r.top - ar.top + "px";
  app.appendChild(ghost);
  b.ghost = ghost;
  card.classList.add("lifted");
  try { b.col!.setPointerCapture(b.pid); } catch { /* best effort */ }
  document.getElementById("bbody")?.classList.add("dragging");
  toast("Drop on a column");
}

/**
 * dragMove carries the ghost, targets the column under the pointer, a phone
 * box or a wide column's cell (data-dcol), and scrolls the board near its
 * edges, down the stack of boxes or across the wide columns.
 */
function dragMove(b: BoardGesture, e: PointerEvent, app: HTMLElement): void {
  const ar = app.getBoundingClientRect();
  b.ghost!.style.left = e.clientX - ar.left - b.ox! + "px";
  b.ghost!.style.top = e.clientY - ar.top - b.oy! + "px";
  const col = b.col!;
  col.querySelectorAll(".drop").forEach(x => x.classList.remove("drop"));
  const el = document.elementFromPoint(e.clientX, e.clientY) as HTMLElement | null;
  const c = el && el.closest<HTMLElement>("[data-dcol]");
  b.target = c && col.contains(c) ? c.dataset.dcol! : null;
  if (b.target != null) col.querySelectorAll(`[data-dcol="${CSS.escape(b.target)}"]`).forEach(x => x.classList.add("drop"));
  const r = col.getBoundingClientRect(), M = 40, STEP = 16;
  if (e.clientX > r.right - M) col.scrollLeft += STEP; else if (e.clientX < r.left + M) col.scrollLeft -= STEP;
  if (e.clientY > r.bottom - M) col.scrollTop += STEP; else if (e.clientY < r.top + M) col.scrollTop -= STEP;
}

function finishDrag(b: BoardGesture, cancel: boolean): void {
  DRAG = false;
  b.ghost?.remove();
  b.card?.classList.remove("lifted");
  document.getElementById("bbody")?.classList.remove("dragging");
  document.querySelectorAll(".drop").forEach(t => t.classList.remove("drop"));
  const target = b.target;
  const i = b.id ? get(b.id) : undefined;
  if (cancel || target == null || !i || target === colOf(i) || !b.id) { hideToast(); return; }
  void moveCard(b.id, target);
}

/* ================= taps and keys ================= */

function bindClicks(): void {
  const app = $("#app");
  const sIn = $<HTMLInputElement>("#sIn");
  app.addEventListener("click", e => {
    const t = e.target as HTMLElement;
    const cm = t.closest<HTMLElement>("[data-cm]");
    if (cm) { void menuAction(cm.dataset.cm!); return; }
    const sa = t.closest<HTMLElement>("[data-sa]");
    if (sa) { e.preventDefault(); void sheetAction(sa.dataset.sa!, sa.dataset.val); return; }
    const sg = t.closest<HTMLElement>("[data-seg] button");
    if (sg) { sg.parentElement!.querySelectorAll("button").forEach(b => b.classList.toggle("on", b === sg)); return; }
    const nav = t.closest<HTMLElement>("[data-nav]");
    if (nav) { openDetail(nav.dataset.nav!, true); return; }
    const a = t.closest<HTMLElement>("[data-act]");
    if (a) { void act(a.dataset.act!); return; }
    // Rows, cards and column tabs act on pointerup; toolbar buttons in #tabs are plain actions.
    if (t.closest(".row, .card, .bcol, .wboard") || (t.closest("#tabs") && !t.closest("[data-act]"))) return;
    const v = t.closest<HTMLElement>("[data-view]");
    if (v) {
      if (v.dataset.view === "tree") { showTree(); return; }
      S.view = v.dataset.view as typeof S.view;
      if (S.view === "search") $<HTMLInputElement>("#sIn").value = S.text;
      render();
      return;
    }
    const c = t.closest<HTMLElement>("[data-chip]");
    if (c) { chipTap(c.dataset.chip!); return; }
    const hdr = t.closest<HTMLElement>("[data-hdr]");
    if (hdr) { const k = hdr.dataset.hdr!; if (S.folded.has(k)) S.folded.delete(k); else S.folded.add(k); render(); return; }
    const cr = t.closest<HTMLElement>("[data-crumb]");
    if (cr) { S.graph = S.graph.slice(0, +cr.dataset.crumb! + 1); render(); return; }
    const op = t.closest<HTMLElement>("[data-open]");
    if (op) {
      // A link with a modifier opens its #/view/id in a new tab, as a browser does.
      if (op instanceof HTMLAnchorElement) {
        if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
      }
      openDetail(op.dataset.open!);
      return;
    }
    const unpin = t.closest<HTMLButtonElement>("[data-unpin]");
    if (unpin) {
      setQueryPinned(unpin.dataset.unpin!, false);
      renderSearch();
      if (e.detail === 0) sIn.focus();
      return;
    }
    const query = t.closest<HTMLButtonElement>("[data-query]");
    if (query) {
      sIn.value = query.dataset.query!;
      renderSearch();
      if (e.detail === 0) sIn.focus();
      return;
    }
    const sgg = t.closest<HTMLElement>("[data-sugg]");
    if (sgg) applySuggestion(sgg.dataset.sugg!);
  });
  $("#sPin").addEventListener("click", () => {
    setQueryPinned(sIn.value, true);
    renderSearch();
  });
  sIn.addEventListener("input", renderSearch);
  sIn.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); void act("applysearch"); } });
  document.addEventListener("keydown", e => {
    // An open context menu takes every key, as a native menu does.
    if (menuKey(e)) { e.preventDefault(); return; }
    const t = e.target as HTMLElement;
    if (e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "s" &&
        (S.sheet?.kind === "edit" || S.sheet?.kind === "create")) {
      e.preventDefault();
      if (!e.repeat) void sheetAction(S.sheet.kind === "edit" ? "save" : "docreate", undefined);
      return;
    }
    if (e.key === "Escape" && t.closest("input, textarea, select")) {
      if (S.sheet) { closeSheet(); e.preventDefault(); return; }
      if (S.detail) { closeDetail(); e.preventDefault(); return; }
      // Esc gives the keys back: a focused field would take every one.
      t.blur();
      if (S.view === "search") { S.view = "tree"; render(); }
      e.preventDefault();
      return;
    }
    if (t.closest("input, textarea, select")) return;
    // The tree and board bind Tab to folding. Leave the tab order available for Retry.
    if (e.key === "Tab" && !S.sheet && app.querySelector('#detailHost [data-act="dretry"]')) return;
    // Let the browser activate the focused control before board and row shortcuts handle the key.
    if ((e.key === "Enter" || e.key === " ") && !e.ctrlKey && !e.metaKey && !e.altKey && t.closest("button, a")) return;
    if (e.key === "Backspace" && !e.metaKey && !e.ctrlKey && !e.altKey) {
      // Back inside the app only: on the entry the app opened on it would leave the page.
      e.preventDefault();
      if (S.sheet) closeSheet();
      else if (memoryBack()) return;
      else if (canGoBack()) history.back();
      return;
    }
    adoptCursor(e);
    if (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) { if (menuAtCursor()) e.preventDefault(); return; }
    // Shift-Tab folds every lane, which keys.ts owns; e.key alone would read it as Tab.
    if (S.view === "board" && !S.sheet && split() && !e.metaKey && !e.ctrlKey && !e.altKey && !(e.key === "Tab" && e.shiftKey) && boardKey(e.key)) { e.preventDefault(); return; }
    if (onKey(e)) { e.preventDefault(); return; }
    if (e.key === "Enter" && !e.metaKey && !e.ctrlKey) {
      const row = t.closest<HTMLElement>("[data-id], [data-card]");
      const id = row && (row.dataset.id || row.dataset.card);
      if (id && get(id)) { e.preventDefault(); openDetail(id); }
    }
  });
}

/* ================= context menu ================= */

/**
 * A right click, or Ctrl-click on a Mac, opens the context menu on a desktop.
 * The browser's own menu stays out everywhere but in a field or the text,
 * where copy and spell-check belong to it. A touch long press raises
 * contextmenu as well, and that press already marks the row.
 */
function bindMenu(): void {
  const app = $("#app");
  app.addEventListener("contextmenu", e => {
    const t = e.target as HTMLElement;
    if (t.closest("input, textarea, .md")) return;
    e.preventDefault();
    if (t.closest(".cmenu")) return;
    closeMenu();
    if (!desktop() || (e as PointerEvent).pointerType === "touch") return;
    const el = t.closest<HTMLElement>(".row[data-id], [data-card], [data-epic]");
    const id = el && (el.dataset.id || el.dataset.card || el.dataset.epic);
    if (!id || id === "none" || !get(id)) return;
    // The row joins the selection first, as a right click does in a file manager, and an open detail follows it as it follows the keys.
    if (S.cursor !== id) { S.cursor = id; if (S.detail) S.detail.stack = [id]; render(); }
    openMenu(id, e.clientX, e.clientY);
  });
  // The menu closes as a native one does: a press anywhere else, the wheel, a resize or leaving the window.
  document.addEventListener("pointerdown", e => { if (menuOpen() && !(e.target as HTMLElement).closest(".cmenu")) closeMenu(); }, true);
  document.addEventListener("wheel", () => closeMenu(), { passive: true, capture: true });
  window.addEventListener("resize", closeMenu);
  window.addEventListener("blur", closeMenu);
}

/** menuAtCursor opens the context menu beside the cursor's row, card or epic, for the Menu key and Shift-F10. */
function menuAtCursor(): boolean {
  if (!desktop() || !S.cursor || S.cursor === "none" || !get(S.cursor)) return false;
  const id = CSS.escape(S.cursor);
  const el = [...document.querySelectorAll<HTMLElement>(`#main .row[data-id="${id}"], #main [data-card="${id}"], #main [data-epic="${id}"]`)].find(x => x.offsetParent !== null);
  if (!el) return false;
  const r = el.getBoundingClientRect();
  // adoptCursor may have moved the cursor without a draw; the menu's row shows as selected.
  if (!el.classList.contains("sel")) render();
  openMenu(S.cursor, r.left + Math.min(r.width / 2, 120), r.top + r.height / 2);
  return true;
}

const MOVES: Record<string, [number, number]> = {
  h: [-1, 0], ArrowLeft: [-1, 0], l: [1, 0], ArrowRight: [1, 0], j: [0, 1], ArrowDown: [0, 1], k: [0, -1], ArrowUp: [0, -1],
};

/**
 * boardKey gives the wide board the TUI's keys. h and l land on the card
 * nearest in height in the next column that has cards, of the cursor's lane
 * when that column has one, so a move keeps to the lane. In the epic rail,
 * h from the first column selects the lane's epic, l from an epic goes to
 * the lane's card in the first column that has one, and Tab steps the
 * lane's height. With the detail open, it follows the cursor.
 */
function boardKey(key: string): boolean {
  if (key === "Z") { void act("unfoldall"); return true; }
  if (key === "v") {
    S.board.lanes = S.board.lanes === "rail" ? "rows" : "rail";
    store.set("boardLanes", S.board.lanes);
    toast(S.board.lanes === "rail" ? "Epic rail" : "Epic rows");
    renderBoard();
    return true;
  }
  const cur = S.cursor ? document.querySelector<HTMLElement>(`#wboard [data-card="${CSS.escape(S.cursor)}"], #wboard [data-epic="${CSS.escape(S.cursor)}"]`) : null;
  const laneKey = (id: string) => (id === "none" ? "none" : laneOf(get(id)!) || "none");
  if (key === "Tab") {
    // The cursor's card may be inside the folded lane, so the lane comes from the id, not the DOM.
    if (!S.cursor || S.board.lanes === "off" || (S.cursor !== "none" && !get(S.cursor))) return false;
    const l = laneKey(S.cursor);
    if (!railShown()) {
      if (S.board.laneFold.has(l)) S.board.laneFold.delete(l); else S.board.laneFold.add(l);
      renderBoard();
      return true;
    }
    // A shorter lane can leave the cursor's card scrolled out of its cell.
    stepLanes([l]);
    renderBoard();
    revealBoardCursor();
    return true;
  }
  if (key === "z") {
    const i = cur?.dataset.card && get(S.cursor!);
    if (!i) return false;
    tabTap(colOf(i));
    return true;
  }
  if (key === "Enter") {
    if (!S.cursor || S.cursor === "none" || !get(S.cursor)) return false;
    openDetail(S.cursor);
    return true;
  }
  const d = MOVES[key];
  if (!d) return false;
  const grid = openCols()
    .map(([c]) => [...document.querySelectorAll<HTMLElement>(`#wboard .wcell[data-dcol="${CSS.escape(c)}"] [data-card]`)])
    .filter(a => a.length);
  const epics = [...document.querySelectorAll<HTMLElement>("#wboard .wepic")];
  const clamp = <T>(a: T[], n: number) => a[Math.max(0, Math.min(a.length - 1, n))];
  let next: HTMLElement | undefined;
  if (cur?.dataset.epic) {
    const l = cur.dataset.epic;
    if (d[1]) next = clamp(epics, epics.indexOf(cur) + d[1]);
    else if (d[0] > 0) next = grid.map(a => a.find(c => laneKey(c.dataset.card!) === l)).find(Boolean);
    next ??= cur;
  } else {
    if (!grid.length) return true;
    const ci = cur ? grid.findIndex(a => a.includes(cur)) : -1;
    if (!cur || ci < 0) next = grid[0][0];
    else if (d[0] < 0 && ci === 0) next = epics.find(e => e.dataset.epic === laneKey(S.cursor!)) ?? cur;
    else if (d[0]) {
      const to = clamp(grid, ci + d[0]), y = cur.getBoundingClientRect().top, l = laneKey(S.cursor!);
      // A scrolling cell holds cards past its lane's edges, level with other lanes, so the cursor's own lane comes first.
      const own = to.filter(c => laneKey(c.dataset.card!) === l);
      next = (own.length ? own : to).reduce((a, c) => (Math.abs(c.getBoundingClientRect().top - y) < Math.abs(a.getBoundingClientRect().top - y) ? c : a));
    } else next = clamp(grid[ci], grid[ci].indexOf(cur) + d[1]);
  }
  const id = (next.dataset.card || next.dataset.epic)!;
  S.cursor = id;
  if (S.detail && id !== "none") { S.detail.stack = [id]; render(); } else renderBoard();
  revealBoardCursor();
  return true;
}

/**
 * onSizeChange redraws for the new class and keeps the place: the same view,
 * cursor and detail stack, with the cursor's row or card brought back into
 * view where the other layout left it off screen.
 */
function onSizeChange(): void {
  render();
  if (!S.cursor) return;
  const show = () => {
    if (!S.cursor) return;
    if (S.view === "tree") ensureVisible(S.cursor);
    else if (S.view === "board") revealBoardCursor();
  };
  show();
  // Rows are content-visibility: auto, and the ones off screen in the old class keep that class's row
  // height as their placeholder until a frame has laid the new class out, so the first pass measures the
  // cursor's row a few px off where it ends up; the second pass, after that frame, puts it right.
  requestAnimationFrame(() => requestAnimationFrame(show));
}

/**
 * bindTreeResize keeps the cursor's row in the tree's view through a resize of the app that stays in
 * one size class. observeSize does not call back for one, so nothing redraws and the list keeps its
 * scroll to the px, as a rotation should (requirements.md, story 2). But a tablet turned on its side
 * has a list about 256 px shorter, and a row low in the upright list would end up below it with its
 * detail still open beside it: then the list scrolls just enough to show the row (keepRowShown).
 */
function bindTreeResize(): void {
  const app = $("#app"), tl = treeList();
  let was = { w: app.clientWidth, h: app.clientHeight, list: tl.clientHeight };
  new ResizeObserver(() => {
    const now = { w: app.clientWidth, h: app.clientHeight, list: tl.clientHeight }, before = was;
    was = now;
    // The list also changes size when a banner or the stale bar comes or goes, or its view hides,
    // with the app's size unchanged: none of that is a resize. A change of class redraws, and
    // onSizeChange brings the row back itself.
    if (now.w === before.w && now.h === before.h) return;
    if (sizeClassOf(now.w) !== sizeClassOf(before.w)) return;
    if (S.cursor && now.list < before.list) keepRowShown(S.cursor, before.list);
  }).observe(tl);
}

export function bindAll(): void {
  observeSize(onSizeChange);
  bindTreeResize();
  bindRows($("#treeRows"));
  bindRows($("#sList"));
  bindRows($("#vGraph"));
  bindPull();
  bindHeader();
  bindDetail();
  bindSheet();
  bindBoard();
  bindClicks();
  bindMenu();
}
