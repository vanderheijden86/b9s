// The app shell per size class (docs/adr/0052). util.ts puts the class of the
// app's width on #app: a phone reaches the views from a bottom bar and opens
// the detail as a sheet, every other class has a rail at the left and a side
// panel. A rotation or a resized window keeps the place: the view, the
// selection, the list's scroll and the open detail with its own scroll.

import type { Page } from "@playwright/test";
import { sizeClassOf } from "../src/util";
import { expect, open, row, SAMPLE, settled, test, type FixtureIssue, type Project } from "./harness";

const box = async (page: Page, sel: string) => (await page.locator(sel).boundingBox())!;

/**
 * finger presses the middle of the element at sel with one finger, holds it for holdMs, moves
 * it to the point to, if given, and lifts it. Playwright's touchscreen only taps, so this sends
 * the pointer events a finger sends (pointerType "touch") from inside the page. A finger's
 * events go to the element it pressed, and to the element under it once a render replaces
 * that one.
 */
async function finger(page: Page, sel: string, holdMs: number, to?: { x: number; y: number }): Promise<void> {
  await page.locator(sel).evaluate(async (pressed, [holdMs, to]) => {
    const r = pressed.getBoundingClientRect();
    let at = { x: r.left + r.width / 2, y: r.top + r.height / 2 };
    const send = (type: string) => {
      const target = pressed.isConnected ? pressed : document.elementFromPoint(at.x, at.y) ?? document.body;
      target.dispatchEvent(new PointerEvent(type, {
        pointerType: "touch", pointerId: 7, isPrimary: true, button: type === "pointermove" ? -1 : 0, buttons: type === "pointerup" ? 0 : 1,
        clientX: at.x, clientY: at.y, bubbles: true, cancelable: true, composed: true,
      }));
    };
    send("pointerdown");
    await new Promise(done => setTimeout(done, holdMs));
    if (to) {
      const from = at;
      for (let step = 1; step <= 8; step++) {
        at = { x: from.x + ((to.x - from.x) * step) / 8, y: from.y + ((to.y - from.y) * step) / 8 };
        send("pointermove");
        await new Promise(done => requestAnimationFrame(done));
      }
    }
    send("pointerup");
  }, [holdMs, to ?? null] as const);
}

type FakeVisualViewport = { offsetLeft: number; offsetTop: number; width: number; height: number; scale: number };

async function fakeVisualViewport(page: Page, vv: FakeVisualViewport): Promise<void> {
  await page.addInitScript((initial) => {
    const target = new EventTarget();
    const fake = target as VisualViewport;
    Object.defineProperties(fake, {
      offsetLeft: { get: () => initial.offsetLeft },
      offsetTop: { get: () => initial.offsetTop },
      pageLeft: { get: () => initial.offsetLeft },
      pageTop: { get: () => initial.offsetTop },
      width: { get: () => initial.width },
      height: { get: () => initial.height },
      scale: { get: () => initial.scale },
    });
    Object.defineProperty(window, "visualViewport", { configurable: true, value: fake });
  }, vv);
}

/** classOn waits for #app to carry the class of the viewport's width, and returns it. */
async function classOn(page: Page): Promise<string> {
  const want = sizeClassOf(page.viewportSize()!.width);
  await expect(page.locator("#app")).toHaveClass(new RegExp(`(^| )${want}( |$)`));
  return want;
}

test("#app carries the class of its width, with the bar at the bottom on a phone and a rail elsewhere", async ({ page, project }) => {
  await open(page, project);
  const cls = await classOn(page);
  const rootTouchAction = await page.locator("#app").evaluate(el => getComputedStyle(el).touchAction);
  expect(rootTouchAction.split(" ").sort().join(" ")).toBe("pan-x pan-y");
  const app = await box(page, "#app"), bar = await box(page, "#bar"), tree = await box(page, "#treeList");
  if (cls === "phone") {
    expect(bar.width).toBeGreaterThanOrEqual(app.width - 1);
    expect(bar.y + bar.height).toBeGreaterThanOrEqual(app.height - 1);
    expect(tree.y + tree.height).toBeLessThanOrEqual(bar.y + 1);
  } else {
    expect(bar.x).toBeLessThanOrEqual(app.x + 1);
    expect(bar.width).toBeLessThan(app.width / 4);
    expect(bar.height).toBeGreaterThan(app.height * 0.7);
    expect(tree.x).toBeGreaterThanOrEqual(bar.x + bar.width - 1);
  }
  // A touch class keeps every view button a 44 px target.
  if (cls === "phone" || cls === "tablet") {
    for (const b of await page.locator("#bar button").all()) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  }
  await page.locator('#bar [data-view="board"]').click();
  await expect(page.locator(cls === "phone" ? "#bcol" : "#wboard")).toBeVisible();
  await expect(page.locator(cls === "phone" ? "#wboard" : "#bcol")).toHaveCount(0);
});

const LONG = Array.from({ length: 60 }, (_, n) => `Paragraph ${n + 1} of a description long enough that the detail scrolls in every class.`).join("\n\n");
const MANY: FixtureIssue[] = [...SAMPLE, ...Array.from({ length: 60 }, (_, n) => ({ id: `m-${n + 1}`, title: `[m${n + 1}] Row ${n + 1}`, priority: 3, description: LONG }))];
/**
 * ROWS_BEFORE_REDESIGN is how many tree rows a phone showed in full before the
 * redesign, on the screens of the phone projects, with MANY. S5.4 asks a phone
 * to show at least as many issues per screen as those two-line rows did.
 * Measured on dd068982^ (041e363f): a 32 px header, 34 px chips and a 48 px
 * bar around rows 45 px high.
 */
const ROWS_BEFORE_REDESIGN: Record<string, number> = { "360x780": 14, "412x839": 16 };
const MANY_CLOSED: FixtureIssue[] = [
  { id: "c-open", title: "[open] Open work", priority: 2 },
  { id: "c-progress", title: "[progress] Current work", status: "in_progress", priority: 2 },
  { id: "c-blocked", title: "[blocked] Blocked work", blockedBy: ["c-progress"], priority: 2 },
  ...Array.from({ length: 55 }, (_, n) => ({ id: `closed-${n + 1}`, title: `[closed-${n + 1}] Closed work ${n + 1}`, status: "closed", priority: 2, updatedMinutesAgo: n })),
];

test.describe("a long tree and a long detail", () => {
  test.use({ fixture: { issues: MANY } });

  test("a rotation and a resize keep the selection, the scroll and the open detail", async ({ page, project }) => {
    await open(page, project);
    const start = page.viewportSize()!;
    const list = page.locator("#treeList"), r = row(page, "m-30"), d = page.locator(".detail");
    // The row goes 80 px below the top of the list, where a shorter list still shows it.
    const rowTop = await r.evaluate(el => (el as HTMLElement).offsetTop - document.getElementById("treeList")!.offsetTop);
    await list.evaluate((el, top) => { el.scrollTop = top; }, rowTop - 80);
    // A frame after the scroll, the rows it brought on screen trade their placeholder height for their own
    // (content-visibility: auto, app.css) and the row moves. Playwright retries a click on a moving row with the
    // row scrolled to the list's bottom edge, below what the shorter list after a rotation shows, so the click
    // waits until the row holds still.
    const still = () => r.evaluate(el => new Promise<boolean>(done => {
      const was = JSON.stringify(el.getBoundingClientRect());
      requestAnimationFrame(() => requestAnimationFrame(() => done(JSON.stringify(el.getBoundingClientRect()) === was)));
    }));
    await expect.poll(still).toBe(true);
    await r.click();
    await expect(d).toHaveAttribute("data-id", "m-30");
    // The full issue arrives after the sheet opens; its text makes the detail scroll.
    await expect.poll(() => page.locator("#dbody").evaluate(el => el.scrollHeight - el.clientHeight)).toBeGreaterThan(400);
    await expect.poll(() => page.locator("#dbody .md p").count()).toBeGreaterThan(10);
    // The paragraph at the top of the text is what a rotation keeps: the text reflows at the other
    // pane's width and the browser holds that paragraph in place, so its offset in px moves with it.
    const topPara = () => page.locator("#dbody").evaluate(el => {
      const top = el.getBoundingClientRect().top;
      return [...el.querySelectorAll(".md p")].findIndex(p => p.getBoundingClientRect().bottom > top);
    });
    const settleDetailScroll = () => page.locator("#dbody").evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    let para = 0;
    for (const top of [80, 120, 160, 200, 240, 300, 360, 420, 540, 660, 780, 900, 1020]) {
      await page.locator("#dbody").evaluate((el, y) => { el.scrollTop = Math.min(y, el.scrollHeight - el.clientHeight); }, top);
      await settleDetailScroll();
      para = await topPara();
      if (para > 1) break;
    }
    expect(para).toBeGreaterThan(1);

    const place = async (vp: { width: number; height: number }) => {
      await page.setViewportSize(vp);
      const cls = await classOn(page);
      await expect(d).toHaveAttribute("data-id", "m-30");
      await expect(d).toBeVisible();
      await expect(page.locator("#treeRows .row.sel")).toHaveAttribute("data-id", "m-30");
      await expect(r).toBeInViewport();
      await expect.poll(async () => Math.abs((await topPara()) - para) <= 1).toBe(true);
      para = await topPara();
      const db = await box(page, ".detail"), app = await box(page, "#app");
      // A phone's sheet spans the width; every other class shows a side panel beside the list.
      if (cls === "phone") expect(db.width).toBeGreaterThanOrEqual(app.width - 1);
      else { expect(db.width).toBeLessThan(app.width * 0.6); expect(db.height).toBeGreaterThan(app.height * 0.8); }
      return cls;
    };
    // On its side: a phone becomes a tablet, a tablet stays one, and a desktop upright is a tablet.
    await place({ width: start.height, height: start.width });
    expect(await place({ width: 390, height: 844 })).toBe("phone");
    expect(await place(start)).toBe(sizeClassOf(start.width));
  });

  // A rotation that stays in one size class redraws nothing, so the list keeps its scroll. On its side
  // the list is shorter, and a selected row low in the upright list would end up below it with its
  // detail still open beside it: then the list scrolls just enough to show the row (b9m-2o82).
  test.describe("a rotation inside one size class", () => {
    const sides = (vp: { width: number; height: number }) => {
      const upright = { width: Math.min(vp.width, vp.height), height: Math.max(vp.width, vp.height) };
      return { upright, side: { width: upright.height, height: upright.width } };
    };
    /** inList is where the row of id sits in the tree list's box: its top and bottom less the list's top and bottom. */
    const inList = (page: Page, id: string) => row(page, id).evaluate(el => {
      const r = el.getBoundingClientRect(), l = document.getElementById("treeList")!.getBoundingClientRect();
      return { top: r.top - l.top, bottom: r.bottom - l.bottom };
    });
    /**
     * openUpright opens the app upright with the detail of m-30 beside the list, scrolls the list to
     * put the row's top at top(list height, row height) px below the list's top, and waits until the
     * row holds still: rows the scroll brings on screen trade their placeholder height for their own
     * (content-visibility: auto, app.css), which moves the rows below them.
     */
    const openUpright = async (page: Page, project: Project, upright: { width: number; height: number }, top: (listH: number, rowH: number) => number) => {
      await page.setViewportSize(upright);
      await open(page, project);
      const r = row(page, "m-30");
      await r.click();
      await expect(page.locator(".detail")).toHaveAttribute("data-id", "m-30");
      const { listH, rowH } = await r.evaluate(el => ({ listH: document.getElementById("treeList")!.clientHeight, rowH: el.getBoundingClientRect().height }));
      await r.evaluate((el, want) => {
        const list = document.getElementById("treeList")!;
        list.scrollTop += el.getBoundingClientRect().top - list.getBoundingClientRect().top - want;
      }, top(listH, rowH));
      const still = () => r.evaluate(el => new Promise<boolean>(done => {
        const was = JSON.stringify(el.getBoundingClientRect());
        requestAnimationFrame(() => requestAnimationFrame(() => done(JSON.stringify(el.getBoundingClientRect()) === was)));
      }));
      await expect.poll(still).toBe(true);
    };
    /** rotate turns the page, waits for the list to take its new height, and lets two frames pass so a resize observer has run. */
    const rotate = async (page: Page, to: { width: number; height: number }) => {
      const list = page.locator("#treeList"), was = await list.evaluate(el => el.clientHeight);
      await page.setViewportSize(to);
      await expect.poll(() => list.evaluate(el => el.clientHeight)).not.toBe(was);
      await list.evaluate(() => new Promise<void>(done => requestAnimationFrame(() => requestAnimationFrame(() => done()))));
    };

    test("scrolls just enough to show a selected row the shorter list would hide", async ({ page, project }) => {
      const { upright, side } = sides(page.viewportSize()!);
      test.skip(sizeClassOf(upright.width) !== sizeClassOf(side.width), "this rotation changes the class, which redraws and brings the row back (the test above)");
      // The whole row shows near the bottom of the upright list, in the part the list on its side lacks.
      await openUpright(page, project, upright, (listH, rowH) => listH - rowH - 12);
      const before = await inList(page, "m-30");
      expect(before.top).toBeGreaterThanOrEqual(0);
      expect(before.bottom).toBeLessThanOrEqual(0);
      expect(before.bottom).toBeGreaterThan(-60);
      await rotate(page, side);
      expect(await classOn(page)).toBe(sizeClassOf(upright.width));
      await expect(page.locator(".detail")).toHaveAttribute("data-id", "m-30");
      await expect(page.locator("#treeRows .row.sel")).toHaveAttribute("data-id", "m-30");
      // Just enough: the whole row shows, its bottom on the list's bottom edge.
      await expect.poll(async () => Math.abs((await inList(page, "m-30")).bottom)).toBeLessThanOrEqual(1);
      expect((await inList(page, "m-30")).top).toBeGreaterThanOrEqual(0);
    });

    test("keeps the list's scroll to the px while the selected row stays in view", async ({ page, project }) => {
      const { upright, side } = sides(page.viewportSize()!);
      test.skip(sizeClassOf(upright.width) !== sizeClassOf(side.width), "this rotation changes the class, which redraws and brings the row back (the test above)");
      // The row sits 80 px below the top of the list, where the shorter list still shows it.
      await openUpright(page, project, upright, () => 80);
      const list = page.locator("#treeList"), scrolled = await list.evaluate(el => el.scrollTop);
      expect(scrolled).toBeGreaterThan(0);
      for (const to of [side, upright]) {
        await rotate(page, to);
        expect(await classOn(page)).toBe(sizeClassOf(upright.width));
        await expect(page.locator(".detail")).toHaveAttribute("data-id", "m-30");
        expect(await list.evaluate(el => el.scrollTop)).toBe(scrolled);
        const at = await inList(page, "m-30");
        expect(at.top).toBeGreaterThanOrEqual(0);
        expect(at.bottom).toBeLessThanOrEqual(0);
      }
    });
  });

  // S1.1: a phone works in landscape without horizontal scroll. The page, body and #app hide
  // their overflow (app.css), so no scroll bar would show content cut off at the side: a box
  // whose content is wider than the box does. The chip row, the board's tab row and the wide
  // board's grid of 240 px columns (render.ts) scroll sideways inside their pane by design, so
  // the check stops at the pane that holds each of them.
  test("a phone on its side fits its width: the page and every pane of each view", async ({ page, project }) => {
    const start = page.viewportSize()!;
    test.skip(sizeClassOf(start.width) !== "phone", "phone only");
    const wider = () => page.evaluate(() => ["html", "body", "#app", "#hd", "#body", "#main", "#bar", ".view", "#treeList", "#bbody", ".detail", "#dbody", "#sList", "#moreList"]
      .flatMap(sel => [...document.querySelectorAll<HTMLElement>(sel)])
      .filter(el => el.getClientRects().length > 0 && el.scrollWidth > el.clientWidth + 1)
      .map(el => `${el.id ? `#${el.id}` : `${el.localName}.${el.className}`}: ${el.scrollWidth} px of content in ${el.clientWidth} px`));
    await open(page, project);
    await page.setViewportSize({ width: start.height, height: start.width });
    await classOn(page);
    await expect.poll(wider).toEqual([]);
    // The detail opens beside the list, and its long text wraps inside the pane.
    await row(page, "m-1").click();
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "m-1");
    await expect.poll(() => page.locator("#dbody .md p").count()).toBeGreaterThan(10);
    await expect.poll(wider).toEqual([]);
    for (const view of ["board", "memory", "search", "more"]) {
      await page.locator(`#bar [data-view="${view}"]`).click();
      await expect(page.locator(`#bar [data-view="${view}"]`)).toHaveAttribute("aria-current", "page");
      await expect.poll(wider, { message: `the ${view} view` }).toEqual([]);
    }
  });
});

test.describe("phone native layout", () => {
  test.use({ fixture: { issues: MANY } });

  // Mockup A's phone board (docs/mockups/responsive-web/shots/a-phone-board.png): the
  // status columns are boxes, one below the other under the chip row, each with a
  // header and its cards inside.
  test("stacks the status columns as foldable boxes under the chip row, and a fold survives a reload", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "phone", "phone only");
    await open(page, project);
    await classOn(page);
    await page.locator('#bar [data-view="board"]').click();
    // One status row: the chips, with the ⚙ chip for the board options, and no column tab row.
    await expect(page.locator("#chips")).toBeVisible();
    await expect(page.locator('#chips [data-act="boardopts"]')).toBeVisible();
    await expect(page.locator("#tabs")).toHaveCount(0);
    const boxes = page.locator("#bcol .bbox");
    await expect(boxes).toHaveCount(4);
    await expect.poll(() => boxes.evaluateAll(els => els.map(el => (el as HTMLElement).dataset.dcol))).toEqual(["open", "in_progress", "blocked", "closed"]);
    // Each box starts below the one before it and takes the whole width.
    const col = await box(page, "#bcol");
    const rects = await boxes.evaluateAll(els => els.map(el => { const r = el.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; }));
    for (let n = 1; n < rects.length; n++) expect(rects[n].y).toBeGreaterThanOrEqual(rects[n - 1].y + rects[n - 1].h);
    for (const r of rects) { expect(r.x).toBeGreaterThanOrEqual(col.x); expect(r.w).toBeGreaterThanOrEqual(col.width - 30); }
    // A chip and its box header count the same cards: the epic is a lane header, not a card.
    const openHead = page.locator('#bcol .bbox[data-dcol="open"] .bhead');
    await expect(openHead.locator("b")).toHaveText((await page.locator('#chips [data-chip="open"] .n').textContent())!);
    expect((await openHead.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    // A tap folds the box to its header, in place; a second tap opens it.
    await expect(openHead).toHaveAttribute("aria-expanded", "true");
    await openHead.click();
    await expect(openHead).toHaveAttribute("aria-expanded", "false");
    await expect(page.locator('#bcol .bbox[data-dcol="open"] [data-card]')).toHaveCount(0);
    await expect(boxes.first()).toHaveAttribute("data-dcol", "open");
    await expect(page.locator('#bcol .bbox[data-dcol="in_progress"] [data-card="t-1"]')).toBeVisible();
    await page.reload();
    await settled(page);
    await expect(openHead).toHaveAttribute("aria-expanded", "false");
    await openHead.click();
    await expect(openHead).toHaveAttribute("aria-expanded", "true");
    await expect(page.locator('#bcol .bbox[data-dcol="open"] [data-card]').first()).toBeVisible();
    await page.locator('#bar [data-view="tree"]').click();
    await expect(page.locator("#chips")).toBeVisible();
  });

  test("stacks priority boxes under the chips when the phone board groups by priority", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "phone", "phone only");
    await page.addInitScript(() => localStorage.setItem("b9s.boardGroup", JSON.stringify("priority")));
    await open(page, project);
    await classOn(page);
    await page.locator('#bar [data-view="board"]').click();
    await expect(page.locator("#chips")).toBeVisible();
    await expect(page.locator("#tabs")).toHaveCount(0);
    await expect.poll(() => page.locator("#bcol .bbox").evaluateAll(els => els.map(el => (el as HTMLElement).dataset.dcol))).toEqual(["0", "1", "2", "3", "4"]);
    await expect(page.locator('#bcol .bbox[data-dcol="1"] [data-card="t-1"]')).toBeVisible();
  });

  test.describe("closed box", () => {
    test.use({ fixture: { issues: MANY_CLOSED } });

    test("is last, folded by default at 412 px, and renders closed cards in batches of 50", async ({ page, project }) => {
      const vp = page.viewportSize()!;
      test.skip(vp.width !== 412 || sizeClassOf(vp.width) !== "phone", "phone 412 only");
      await page.addInitScript(() => localStorage.setItem("b9s.chips", JSON.stringify([])));
      await open(page, project);
      await classOn(page);
      await page.locator('#bar [data-view="board"]').click();

      const boxes = page.locator("#bcol .bbox");
      await expect.poll(() => boxes.evaluateAll(els => els.map(el => (el as HTMLElement).dataset.dcol))).toEqual(["open", "in_progress", "blocked", "closed"]);
      const closed = page.locator('#bcol .bbox[data-dcol="closed"]');
      await expect(closed.locator(".bhead")).toHaveAttribute("aria-expanded", "false");
      await expect(closed.locator(".bhead b")).toHaveText("55");
      await expect(closed.locator("[data-card]")).toHaveCount(0);

      await closed.locator(".bhead").click();
      await expect(closed.locator(".bhead")).toHaveAttribute("aria-expanded", "true");
      await expect(closed.locator("[data-card]")).toHaveCount(50);
      await expect(closed.locator("[data-card]").first()).toHaveAttribute("data-card", "closed-1");
      await expect(closed.locator('[data-act="closedmore"]')).toHaveText("show 5 more");
      await closed.locator('[data-act="closedmore"]').click();
      await expect(closed.locator("[data-card]")).toHaveCount(55);
      await expect(closed.locator('[data-act="closedmore"]')).toHaveCount(0);
    });

    test("shows under the default chips, last and folded with its count, and goes with a narrower filter until its chip is on", async ({ page, project }) => {
      const vp = page.viewportSize()!;
      test.skip(vp.width !== 412 || sizeClassOf(vp.width) !== "phone", "phone 412 only");
      await open(page, project);
      await classOn(page);
      await page.locator('#bar [data-view="board"]').click();

      const order = () => page.locator("#bcol .bbox").evaluateAll(els => els.map(el => (el as HTMLElement).dataset.dcol));
      const closed = page.locator('#bcol .bbox[data-dcol="closed"]');
      const closedChip = page.locator('#chips [data-chip="closed"]');
      await expect.poll(() => order()).toEqual(["open", "in_progress", "blocked", "closed"]);
      await expect(closed.locator(".bhead")).toHaveAttribute("aria-expanded", "false");
      await expect(closed.locator(".bhead b")).toHaveText("55");
      await expect(closed.locator("[data-card]")).toHaveCount(0);
      // The chip stays off, and its count is the box header's.
      await expect(closedChip).toHaveAttribute("aria-pressed", "false");
      await expect(closedChip.locator(".n")).toHaveText("55");

      await page.locator('#chips [data-chip="open"]').click();
      await expect(closed).toHaveCount(0);
      await expect.poll(() => order()).toEqual(["in_progress", "blocked"]);
      await closedChip.click();
      await expect(closed.locator(".bhead b")).toHaveText("55");
      await expect.poll(() => order()).toEqual(["in_progress", "blocked", "closed"]);
      await expect(closed.locator(".bhead")).toHaveAttribute("aria-expanded", "false");
    });
  });

  test("draws active status chips differently from inactive ones", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "phone", "phone only");
    await open(page, project);
    await classOn(page);
    const styles = await page.locator('#chips [data-chip="open"], #chips [data-chip="closed"]').evaluateAll(buttons => buttons.map(button => {
      const s = getComputedStyle(button);
      return { background: s.backgroundColor };
    }));
    expect(styles).toHaveLength(2);
    expect(styles[0].background !== styles[1].background).toBe(true);
  });

  test("keeps dense 44 px rows, bottom navigation targets and sheet actions", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "phone", "phone only");
    await open(page, project);
    await classOn(page);

    const appFits = await page.locator("#app").evaluate(el => el.scrollWidth <= el.clientWidth + 1);
    expect(appFits).toBe(true);
    for (const b of await page.locator("#bar button").all()) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44);

    const rowHeight = await row(page, "t-epic").evaluate(el => el.getBoundingClientRect().height);
    expect(rowHeight).toBeGreaterThanOrEqual(44);
    expect(rowHeight).toBeLessThanOrEqual(46);

    await row(page, "m-1").click();
    const d = page.locator(".detail");
    await expect(d).toHaveAttribute("data-id", "m-1");
    await expect(d.locator('.back[data-act="dclose"]')).toHaveText(/Tree/);
    await expect.poll(() => d.locator(".dacts button, .dtop button").evaluateAll(buttons =>
      buttons.length > 0 && buttons.every(button => button.getBoundingClientRect().height >= 44)
    )).toBe(true);
    await d.locator('.back[data-act="dclose"]').click();
    await expect(d).toHaveCount(0);
  });

  test("shows at least as many full rows as the two-line rows before the redesign", async ({ page, project }) => {
    const vp = page.viewportSize()!;
    const before = ROWS_BEFORE_REDESIGN[`${vp.width}x${vp.height}`];
    test.skip(sizeClassOf(vp.width) !== "phone" || !before, "measured at 360x780 and 412x839");
    await open(page, project);
    await classOn(page);
    // A row is content-visibility: auto, and its placeholder is taller than the row for a frame, so the count is polled.
    const fullRows = () => page.locator("#treeRows .row").evaluateAll(rows => {
      const list = document.getElementById("treeList")!.getBoundingClientRect(), bar = document.getElementById("bar")!.getBoundingClientRect();
      const bottom = Math.min(list.bottom, bar.top);
      return rows.filter(row => { const r = row.getBoundingClientRect(); return r.top >= list.top - 1 && r.bottom <= bottom + 1; }).length;
    });
    await expect.poll(fullRows).toBeGreaterThanOrEqual(before);
  });

  test("leaves the outer 24 px edge to the operating system", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "phone", "phone only");
    await open(page, project);
    const r = row(page, "m-1");
    const b = (await r.boundingBox())!;
    const y = b.y + b.height / 2;
    await page.mouse.move(12, y);
    await page.mouse.down();
    for (let s = 1; s <= 8; s++) await page.mouse.move(12 + s * 24, y);
    await page.mouse.up();

    await expect(page.locator(".detail")).toHaveCount(0);
    expect(project.issues().find(i => i.id === "m-1")?.status).toBe("open");
  });

  test("keeps the shell controls inside a zoomed visual viewport", async ({ page, project }) => {
    const viewport = page.viewportSize()!;
    test.skip(sizeClassOf(viewport.width) !== "phone", "phone only");
    const vv = {
      offsetLeft: 16,
      offsetTop: Math.round(viewport.height * 0.16),
      width: viewport.width - 40,
      height: Math.round(viewport.height * 0.68),
      scale: 1.18,
    };
    await fakeVisualViewport(page, vv);
    await open(page, project);
    await classOn(page);
    await expect(page.locator("#app")).toHaveClass(/vzoom/);

    for (const view of ["tree", "board", "search"] as const) {
      if (view !== "tree") await page.locator(`#bar [data-view="${view}"]`).click();
      const header = await box(page, "#hd"), bar = await box(page, "#bar");
      const right = vv.offsetLeft + vv.width, bottom = vv.offsetTop + vv.height;
      for (const control of [header, bar]) {
        expect(control.x).toBeGreaterThanOrEqual(vv.offsetLeft - 1);
        expect(control.x + control.width).toBeLessThanOrEqual(right + 1);
        expect(control.y).toBeGreaterThanOrEqual(vv.offsetTop - 1);
        expect(control.y + control.height).toBeLessThanOrEqual(bottom + 1);
      }
    }
  });
});

test.describe("tablet split view", () => {
  test.use({ fixture: { issues: MANY } });

  test("keeps a list pane at the left and gives the detail the rest below the chips, upright and on its side", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "tablet", "tablet only");
    await open(page, project);
    await row(page, "t-1").click();
    const d = page.locator(".detail");
    await expect(d).toHaveAttribute("data-id", "t-1");
    const split = async () => {
      expect(await classOn(page)).toBe("tablet");
      const app = await box(page, "#app"), bar = await box(page, "#bar"), chips = await box(page, "#chips"), list = await box(page, "#treeList"), db = await box(page, ".detail");
      // The list keeps 300 to 420 px from the rail's edge; the detail starts where the list ends and reaches the right edge.
      expect(list.x).toBeGreaterThanOrEqual(bar.x + bar.width - 1);
      expect(list.width).toBeGreaterThanOrEqual(299);
      expect(list.width).toBeLessThanOrEqual(421);
      expect(Math.abs(db.x - (list.x + list.width))).toBeLessThanOrEqual(1);
      expect(db.x + db.width).toBeGreaterThanOrEqual(app.x + app.width - 1);
      // Both panes start below the chips, which keep the whole width, and the detail runs to the bottom edge.
      expect(chips.x + chips.width).toBeGreaterThanOrEqual(app.x + app.width - 1);
      expect(db.y).toBeGreaterThanOrEqual(chips.y + chips.height - 1);
      expect(Math.abs(db.y - list.y)).toBeLessThanOrEqual(1);
      expect(db.y + db.height).toBeGreaterThanOrEqual(app.y + app.height - 1);
      expect(await page.locator("#app").evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
    };
    await split();
    // The pane's head buttons and relations are finger targets.
    await expect.poll(() => d.locator(".dtop button, .rel").evaluateAll(els => els.length > 1 && els.every(el => el.getBoundingClientRect().height >= 44))).toBe(true);
    // The other orientation is the same class, so nothing redraws: the detail stays and the panes refit.
    const vp = page.viewportSize()!;
    await page.setViewportSize({ width: vp.height, height: vp.width });
    await expect(d).toHaveAttribute("data-id", "t-1");
    await split();
    // Closing the detail gives the list the whole width back.
    await d.locator('[data-act="dclose"]').click();
    await expect(d).toHaveCount(0);
    const app = await box(page, "#app"), list = await box(page, "#treeList");
    expect(list.x + list.width).toBeGreaterThanOrEqual(app.x + app.width - 1);
  });

  test("a hardware keyboard works the split: j and Enter open the panel beside the list, \\ widens it, Esc closes it", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "tablet", "tablet only");
    await open(page, project);
    await page.keyboard.press("j");
    await page.keyboard.press("j");
    await expect(page.locator("#treeRows .row.sel")).toHaveAttribute("data-id", "t-1");
    await page.keyboard.press("Enter");
    const d = page.locator(".detail");
    await expect(d).toHaveAttribute("data-id", "t-1");
    const app = await box(page, "#app"), bar = await box(page, "#bar");
    const railEdge = bar.x + bar.width;
    // The panel settles beside the list once it has slid in.
    const beside = async () => {
      const list = await box(page, "#treeList"), p = await box(page, ".detail");
      return Math.abs(p.x - (list.x + list.width)) <= 1 && p.x + p.width >= app.x + app.width - 1;
    };
    await expect.poll(beside).toBe(true);
    await page.keyboard.press("\\");
    await expect.poll(async () => Math.abs((await box(page, ".detail")).x - railEdge) <= 1).toBe(true);
    await page.keyboard.press("\\");
    await expect.poll(beside).toBe(true);
    // The cursor keys move the panel with the selection, as the TUI's detail pane follows the cursor.
    await page.keyboard.press("j");
    await expect(d).toHaveAttribute("data-id", "t-2");
    await expect(page.locator("#treeRows .row.sel")).toHaveAttribute("data-id", "t-2");
    await page.keyboard.press("Escape");
    await expect(d).toHaveCount(0);
    expect((await box(page, "#treeList")).width).toBeGreaterThanOrEqual(app.width - railEdge - 1);
  });

  // S2.2: touch works everywhere on a tablet, where the list and the board's columns sit side by side.
  test("a finger's tap on a row opens its issue beside the list", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "tablet", "tablet only");
    await open(page, project);
    const r = await box(page, '#treeRows .row[data-id="t-2"] .rc');
    await page.touchscreen.tap(r.x + r.width / 2, r.y + r.height / 2);
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-2");
    await expect.poll(async () => {
      const list = await box(page, "#treeList"), p = await box(page, ".detail");
      return Math.abs(p.x - (list.x + list.width)) <= 1;
    }).toBe(true);
    await expect(row(page, "t-2")).toBeInViewport();
  });

  test("a finger's long press marks a row and opens nothing", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "tablet", "tablet only");
    await open(page, project);
    await finger(page, '#treeRows .row[data-id="t-2"]', 600);
    await expect(row(page, "t-2")).toHaveClass(/(^| )marked( |$)/);
    await expect(page.locator('#bar [data-act="markall"]')).toContainText("1 marked");
    await expect(page.locator(".detail")).toHaveCount(0);
  });

  test("a finger's long press lifts a card on the board, and the finger drags it into the next column", async ({ page, project }) => {
    test.skip(sizeClassOf(page.viewportSize()!.width) !== "tablet", "tablet only");
    await open(page, project);
    await page.locator('#bar [data-view="board"]').click();
    await expect(page.locator('#wboard [data-card="t-2"]')).toBeVisible();
    // The drop point is the middle of what shows of the In progress cell in the card's lane. It
    // keeps 40 px from the board's edges, where a drag scrolls the board (gestures.ts dragMove).
    const to = await page.locator('#wboard [data-card="t-1"]').evaluate(card => {
      const b = document.getElementById("wboard")!.getBoundingClientRect(), c = card.closest(".wcell")!.getBoundingClientRect();
      const left = Math.max(c.left, b.left + 41), right = Math.min(c.right, b.right - 41);
      const top = Math.max(c.top, b.top + 41), bottom = Math.min(c.bottom, b.bottom - 41);
      return left < right && top < bottom ? { x: (left + right) / 2, y: (top + bottom) / 2 } : null;
    });
    expect(to, "part of the In progress cell shows clear of the board's edges").not.toBeNull();
    await finger(page, '#wboard [data-card="t-2"]', 600, to!);
    await expect.poll(() => project.issues().find(i => i.id === "t-2")?.status).toBe("in_progress");
    await expect(page.locator('#wboard .wcell[data-dcol="in_progress"] [data-card="t-2"]')).toBeVisible();
    await expect(page.locator('#wboard .wcell[data-dcol="open"] [data-card="t-2"]')).toHaveCount(0);
  });
});
