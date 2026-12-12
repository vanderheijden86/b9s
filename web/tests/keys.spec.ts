// The TUI's regular keys in a browser with a keyboard: the tree, the board,
// the detail panel and the keys that work everywhere. Each key does what the
// user guide key tables say it does in the terminal.

import { expect, open, row, SAMPLE, test } from "./harness";
import type { Page } from "@playwright/test";
import { readFileSync } from "node:fs";

const sel = (page: Page) => page.locator("#treeRows .row.sel");
const sheet = (page: Page) => page.locator("#sheetHost .msheet");
const toast = (page: Page) => page.locator("#toast");
const chip = (page: Page, k: string) => page.locator(`#chips [data-chip="${k}"]`);
const statusOf = (p: { issues(): Record<string, unknown>[] }, id: string) => p.issues().find(i => i.id === id)?.status;

// These actions belong to the terminal or its host. Keep each exception tied
// to its key so a new key in either Go inventory gets exercised by default.
const exceptions = new Map<string, string>([
  ["ctrl+c", "Quit the terminal process. The browser uses Copy."],
  ["ctrl+w", "Resize terminal columns. The browser closes the tab."],
  ["<", "Narrow the terminal split by one step."], [">", "Widen the terminal split by one step."],
  [":", "Open the terminal command interpreter for configured commands and plugins."],
  ["B", "Cycle the bookmarks stored in the terminal's per-project tree state."],
  ["alt+b", "Bookmark the row in the terminal's per-project tree state."],
  ["alt+up", "Recall the previous query in the terminal query bar. The web leaves Alt chords to the browser and lists recent queries in Search."],
  ["alt+down", "Recall the next query in the terminal query bar. The web leaves Alt chords to the browser and lists recent queries in Search."],
  ["I", "Pick attachment paths from the terminal host's filesystem."],
  ["R", "Open a downloaded attachment in a program on the terminal host."],
  ["w", "Filter repositories in terminal workspace mode."],
  ["W", "Reserved by the terminal collision inventory for workspace search."],
  ["Y", "Answer a terminal y/N prompt. Web confirmations use focused dialog buttons."],
  ["ctrl+p", "Preview another issue in the terminal's quick view. The web detail shows the issue, and the browser uses Print."],
]);

const hotkeys = readFileSync(new URL("../../pkg/ui/hotkeys.go", import.meta.url), "utf8");
function inventory(name: string): string[] {
  const body = hotkeys.match(new RegExp(`^var ${name} = \\[\\]string\\{([\\s\\S]*?)^\\}`, "m"))?.[1];
  if (!body?.trim()) throw new Error(`Cannot read ${name} in pkg/ui/hotkeys.go`);
  // Fail on unfamiliar syntax instead of silently omitting a binding.
  const literals = body.replace(/"(?:\\.|[^"\\])*"|\/\/[^\n]*|\/\*[\s\S]*?\*\//g, token => token.startsWith("/") ? " " : token);
  return JSON.parse("[" + literals.trim().replace(/,$/, "") + "]");
}

const domKeys: Record<string, string> = {
  esc: "Escape", enter: "Enter", tab: "Tab", "shift+tab": "Tab", backspace: "Backspace", space: " ",
  up: "ArrowUp", down: "ArrowDown", left: "ArrowLeft", right: "ArrowRight",
  pgup: "PageUp", pgdown: "PageDown", home: "Home", end: "End", delete: "Delete", "ctrl+@": " ",
};

for (const name of ["reservedKeys", "builtinKeys"]) {
  test(`browser handles the TUI ${name}`, async ({ page, project }) => {
    await page.addInitScript(() => localStorage.clear());
    // Each key gets a fresh page, and leaving a page cuts short what the key or its setup
    // started there: a write and the snapshot refresh after it, whose cancelled fetch WebKit
    // reports as a page error, and the history.back() that closing a detail sends, which can
    // abort the next page.goto or land after it. The page counts both, and the loop leaves it
    // only once neither is pending. A fetch counts for 50 ms after it settles, which covers
    // the refresh it starts.
    await page.addInitScript(() => {
      const w = window as unknown as { b9sFetches: number; b9sBack: boolean };
      w.b9sFetches = 0;
      w.b9sBack = false;
      const send = window.fetch.bind(window);
      window.fetch = (...args: Parameters<typeof fetch>) => {
        w.b9sFetches++;
        const settle = () => { setTimeout(() => { w.b9sFetches--; }, 50); };
        const reply = send(...args);
        reply.then(settle, settle);
        return reply;
      };
      const back = history.back.bind(history);
      history.back = () => { w.b9sBack = true; back(); };
      addEventListener("popstate", () => { w.b9sBack = false; });
    });
    await page.route("**/api/memory-graph", async route => {
      const { version } = await (await page.request.get(project.url + "api/snapshot")).json();
      await route.fulfill({ json: { version, available: true, edges: [],
        nodes: [{ id: "m-1", kind: "memory", title: "Record", type: "memory", body: "Line\n".repeat(200) }],
      } });
    });
    for (const key of inventory(name)) {
      // Changing only the hash can reuse the previous view and its open sheet.
      await open(page, { ...project, url: project.url + "?key=" + encodeURIComponent(key) });
      if (["left", "right", "i", "z", "y", "$", "E"].includes(key)) await page.keyboard.press("b");
      if (key === "z" || key === "$") {
        await page.locator('#wboard [data-card="t-3"]').click();
        await page.keyboard.press("Escape");
      }
      if (["esc", "\\"].includes(key)) await page.keyboard.press("d");
      if (key === "[" || key === "]") await page.keyboard.press("L");
      if (key === "q" || key === "J") {
        await page.keyboard.press("M");
        await page.locator('[data-node="m-1"] .memoryBead').click();
      }
      if (key === "ctrl+s") {
        await page.keyboard.press("e");
        await page.locator("#fTitle").focus();
      }
      const event = {
        key: domKeys[key] ?? (/^f\d+$/.test(key) ? key.toUpperCase() : key.replace(/^ctrl\+/, "")),
        ctrlKey: key.startsWith("ctrl+"), shiftKey: key === "shift+tab" || /^[A-Z~!@#$%^&*()_+{}|:"<>?]$/.test(key),
      };
      const handled = await page.evaluate(init =>
        !document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { ...init, bubbles: true, cancelable: true })), event);
      const exception = exceptions.get(key);
      const why = exception ? "review the listed exception: " + exception : "implement its browser binding or document a terminal exception";
      expect.soft(handled, `pkg/ui/hotkeys.go ${name}: ${key}: ${why}`).toBe(!exception);
      await page.waitForFunction(() => {
        const w = window as unknown as { b9sFetches: number; b9sBack: boolean };
        return w.b9sFetches === 0 && !w.b9sBack;
      }, undefined, { timeout: 10000 });
    }
  });
}

async function cursorTo(page: Page, id: string): Promise<void> {
  await page.keyboard.press("Home");
  for (let n = 0; n < 12; n++) {
    if ((await sel(page).getAttribute("data-id")) === id) return;
    await page.keyboard.press("j");
  }
  throw new Error("the cursor never reached " + id);
}

test.describe("type shortcuts", () => {
  test.use({ fixture: { issues: [
    { id: "t-epic", title: "Epic", type: "epic" },
    { id: "t-feature", title: "Feature", type: "feature", parent: "t-epic" },
    { id: "t-task", title: "Task", type: "task", parent: "t-epic" },
    { id: "t-bug", title: "Bug", type: "bug" },
    { id: "t-progress", title: "Bug in progress", type: "bug", status: "in_progress" },
    { id: "t-chore", title: "Chore", type: "chore" },
  ] } });

  test("F1-F4 replace type terms, keep other terms, and toggle the active type", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("/");
    await page.locator("#sIn").fill("status:open !type:bug TYPE:chore");
    await page.locator("#sIn").press("Enter");
    const query = page.locator("#chips .chip.q");
    const activeTypes = page.locator('#chips [data-chip^="type:"][aria-pressed="true"]');
    const rows = page.locator("#treeRows .row[data-id]");
    for (const [key, type] of [["F1", "epic"], ["F2", "feature"], ["F3", "task"], ["F4", "bug"]]) {
      await page.keyboard.press(key);
      await expect(query).toHaveText("⌕ status:open type:" + type);
      await expect(activeTypes).toHaveAttribute("data-chip", "type:" + type);
      await expect(row(page, "t-" + type)).toBeVisible();
      await expect(rows).toHaveCount(1);
    }
    await page.keyboard.press("F4");
    await expect(query).toHaveText("⌕ status:open");
    await expect(activeTypes).toHaveCount(0);
    await expect(row(page, "t-chore")).toBeVisible();
    await expect(row(page, "t-progress")).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(query).toHaveCount(0);
    await expect(row(page, "t-progress")).toBeVisible();
  });
});

test.describe("tree filters", () => {
  test("& toggles the ancestors of search matches", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("/");
    await page.locator("#sIn").fill("title:tree");
    await page.locator("#sIn").press("Enter");
    await expect(row(page, "t-3")).toHaveCount(0);
    await page.keyboard.press("&");
    await expect(row(page, "t-epic")).toHaveCount(0);
    await expect(row(page, "t-2")).toBeVisible();
    await page.keyboard.press("&");
    await expect(row(page, "t-epic")).toBeVisible();
  });

  test.describe("with ten labels", () => {
    const labels = Array.from({ length: 10 }, (_, n) => "label" + n);
    test.use({ fixture: { issues: [{ ...SAMPLE[0], labels }] } });

    test("brackets shift the nine numbered labels", async ({ page, project }) => {
      await open(page, project);
      await page.keyboard.press("L");
      await expect(toast(page)).toContainText("9 label8");
      await page.keyboard.press("]");
      await expect(toast(page)).toContainText("9 label9");
      await page.keyboard.press("9");
      await expect(page.locator("#chips .chip.q")).toHaveText("⌕ label:label9");
      await page.keyboard.press("[");
      await expect(toast(page)).toContainText("1 label0");
    });
  });

  test("o, C, r and a show open, closed, ready or all issues", async ({ page, project }) => {
    await open(page, project);
    await expect(row(page, "t-4")).toHaveCount(0);
    await page.keyboard.press("Shift+C");
    await expect(row(page, "t-4")).toBeVisible();
    await expect(row(page, "t-2")).toHaveCount(0);
    await page.keyboard.press("o");
    await expect(row(page, "t-2")).toBeVisible();
    await expect(row(page, "t-4")).toHaveCount(0);
    await page.keyboard.press("r");
    await expect(chip(page, "ready")).toHaveAttribute("aria-pressed", "true");
    await expect(row(page, "t-3")).not.toBeVisible();
    await page.keyboard.press("a");
    await expect(chip(page, "all")).toHaveAttribute("aria-pressed", "true");
    await expect(row(page, "t-4")).toBeVisible();
    await expect(row(page, "t-3")).toBeVisible();
  });

  test("keys stay off while an input has focus", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("/");
    await expect(page.locator("#sIn")).toBeFocused();
    await page.keyboard.type("Ca");
    await expect(page.locator("#sIn")).toHaveValue("Ca");
    await expect(page.locator("#vSearch")).toBeVisible();
  });

  test("search arrows edit at the caret without navigating", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("/");
    const input = page.locator("#sIn");
    await expect(input).toBeFocused();
    for (const pasted of [false, true]) {
      await input.fill("");
      if (pasted) await page.keyboard.insertText("alXha");
      else await page.keyboard.type("alXha");
      await page.keyboard.press("ArrowLeft");
      await page.keyboard.press("ArrowLeft");
      await page.keyboard.press("ArrowLeft");
      await expect(input).toHaveJSProperty("selectionStart", 2);
      await page.keyboard.press("ArrowRight");
      await expect(input).toHaveJSProperty("selectionStart", 3);
      await page.keyboard.press("Backspace");
      await page.keyboard.type("p");
      await expect(input).toHaveValue("alpha");
      await expect(input).toHaveJSProperty("selectionStart", 3);
      await expect(input).toBeFocused();
      await expect(page.locator("#vSearch")).toBeVisible();
    }
  });

  test("Esc leaves the search view and gives the keys back", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("/");
    await expect(page.locator("#sIn")).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(page.locator("#vTree")).toBeVisible();
    await expect(page.locator("#sIn")).not.toBeFocused();
    await page.keyboard.press("b");
    await expect(page.locator("#vBoard")).toBeVisible();
  });
});

test.describe("no cursor yet", () => {
  test("d opens the first row on a fresh page", async ({ page, project }) => {
    await open(page, project);
    const first = await page.locator("#treeRows .row").first().getAttribute("data-id");
    await page.keyboard.press("d");
    await expect(sel(page)).toHaveAttribute("data-id", first!);
    await expect(page.locator(".detail")).toHaveAttribute("data-id", first!);
  });

  // The board opens on the epic rail, so its first cell is the first epic.
  test("j on the board selects a cell on a fresh page", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("b");
    await page.keyboard.press("j");
    await expect(page.locator("#wboard .sel")).toHaveCount(1);
  });

  test("Enter on the board opens the first cell on a fresh page", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("b");
    await page.keyboard.press("Enter");
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-epic");
  });

  test("y on the board copies the first cell on a fresh page", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("b");
    await page.keyboard.press("y");
    await expect(toast(page)).toContainText("t-epic");
  });
});

test.describe("tree cursor", () => {
  test("j, k, Home and End move the cursor", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("j");
    const first = await sel(page).getAttribute("data-id");
    await page.keyboard.press("j");
    const second = await sel(page).getAttribute("data-id");
    expect(second).not.toBe(first);
    await page.keyboard.press("k");
    await expect(sel(page)).toHaveAttribute("data-id", first!);
    await page.keyboard.press("ArrowDown");
    await expect(sel(page)).toHaveAttribute("data-id", second!);
    await page.keyboard.press("End");
    const last = await page.locator("#treeRows .row").last().getAttribute("data-id");
    await expect(sel(page)).toHaveAttribute("data-id", last!);
    await page.keyboard.press("Home");
    await expect(sel(page)).toHaveAttribute("data-id", first!);
    await page.keyboard.press("G");
    await expect(sel(page)).toHaveAttribute("data-id", last!);
  });

  test("h and l collapse and expand, then go to the parent or the child", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-epic");
    await page.keyboard.press("h");
    await expect(row(page, "t-2")).toHaveCount(0);
    await page.keyboard.press("l");
    await expect(row(page, "t-2")).toBeVisible();
    await page.keyboard.press("l");
    await expect(sel(page)).not.toHaveAttribute("data-id", "t-epic");
    await page.keyboard.press("h");
    await expect(sel(page)).toHaveAttribute("data-id", "t-epic");
  });

  test("Tab folds the issue, Z collapses all, X expands all, Ctrl-A switches", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-epic");
    await page.keyboard.press("Tab");
    await expect(row(page, "t-2")).toHaveCount(0);
    await page.keyboard.press("Tab");
    await expect(row(page, "t-2")).toBeVisible();
    await page.keyboard.press("Shift+Z");
    await expect(row(page, "t-2")).toHaveCount(0);
    await page.keyboard.press("Shift+X");
    await expect(row(page, "t-2")).toBeVisible();
    await page.keyboard.press("Control+a");
    await expect(row(page, "t-2")).toHaveCount(0);
    await page.keyboard.press("Control+a");
    await expect(row(page, "t-2")).toBeVisible();
  });

  test("p goes to the parent, { and } to the first and last sibling", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-2");
    await page.keyboard.press("p");
    await expect(sel(page)).toHaveAttribute("data-id", "t-epic");
    await cursorTo(page, "t-2");
    await page.keyboard.press("}");
    const last = await sel(page).getAttribute("data-id");
    await page.keyboard.press("{");
    const first = await sel(page).getAttribute("data-id");
    expect(first).not.toBe(last);
    for (const id of [first, last]) expect(["t-1", "t-2", "t-3"]).toContain(id);
  });

  test("Enter and d open the detail, Esc closes it", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-2");
    await page.keyboard.press("Enter");
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-2");
    await page.keyboard.press("Escape");
    await expect(page.locator(".detail")).toHaveCount(0);
    await page.keyboard.press("d");
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-2");
    await page.keyboard.press("d");
    await expect(page.locator(".detail")).toHaveCount(0);
  });

  test("f and x show the branch or the subtree, and again undo it", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-2");
    await page.keyboard.press("x");
    await expect(page.locator("#fbar")).toContainText("subtree");
    await expect(row(page, "t-5")).toHaveCount(0);
    await page.keyboard.press("x");
    await expect(page.locator("#fbar")).toBeEmpty();
    await page.keyboard.press("f");
    await expect(page.locator("#fbar")).toContainText("branch");
    await page.keyboard.press("f");
    await expect(row(page, "t-5")).toBeVisible();
  });

  test("/ searches, n and N go to the next and previous match", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("/");
    await expect(page.locator("#sIn")).toBeFocused();
    await page.keyboard.type("title:tree title:board");
    await page.keyboard.press("Enter");
    await expect(page.locator("#vTree")).toBeVisible();
    await expect(row(page, "t-5")).toHaveCount(0);
    await page.keyboard.press("n");
    const a = await sel(page).getAttribute("data-id");
    await page.keyboard.press("n");
    const b = await sel(page).getAttribute("data-id");
    expect([a, b].sort()).toEqual(["t-2", "t-3"]);
    await page.keyboard.press("Shift+N");
    await expect(sel(page)).toHaveAttribute("data-id", a!);
  });
});

test.describe("tree sheets and toggles", () => {
  test("s sorts, | picks columns, v wraps, F follows", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("s");
    await expect(sheet(page)).toHaveAttribute("aria-label", "Sort");
    await page.keyboard.press("Escape");
    await expect(sheet(page)).toHaveCount(0);
    await page.keyboard.press("|");
    await expect(sheet(page)).toHaveAttribute("aria-label", "Tree options");
    await page.keyboard.press("Escape");
    await page.keyboard.press("v");
    await expect(page.locator("#treeRows")).toHaveClass(/wrap/);
    await page.keyboard.press("Shift+F");
    await expect(page.locator('#hd [data-act="follow"]')).toHaveAttribute("aria-pressed", "true");
  });

  test("Space marks, V marks a range, u unmarks, Ctrl-\\ and U clear", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-epic");
    await page.keyboard.press(" ");
    await expect(page.locator("#treeRows .row.marked")).toHaveCount(1);
    await page.keyboard.press("j");
    await page.keyboard.press("j");
    await page.keyboard.press("Shift+V");
    await expect(page.locator("#treeRows .row.marked")).toHaveCount(3);
    await page.keyboard.press("u");
    await expect(page.locator("#treeRows .row.marked")).toHaveCount(2);
    await page.keyboard.press("Control+\\");
    await expect(page.locator("#treeRows .row.marked")).toHaveCount(0);
    await page.keyboard.press("m");
    await page.keyboard.press("k");
    await page.keyboard.press("Control+Space");
    await expect(page.locator("#treeRows .row.marked")).toHaveCount(2);
    await page.keyboard.press("Shift+U");
    await expect(page.locator("#treeRows .row.marked")).toHaveCount(0);
  });

  test("e edits, S sets the status, Delete asks, Ctrl-N creates", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-2");
    await page.keyboard.press("e");
    await expect(page.locator("#fTitle")).toHaveValue("[2] Draw the tree");
    await page.keyboard.press("Escape");
    await expect(sheet(page)).toHaveCount(0);
    await page.keyboard.press("Shift+S");
    await expect(sheet(page).locator('[data-sa="setstatus"]').first()).toBeVisible();
    await page.keyboard.press("Escape");
    await page.keyboard.press("Delete");
    await expect(sheet(page)).toHaveAttribute("aria-label", /Delete/);
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+n");
    await expect(sheet(page)).toHaveAttribute("aria-label", "New issue");
  });

  test("Ctrl-S saves edits from a text field", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-2");
    await page.keyboard.press("e");
    await page.locator("#fTitle").fill("Updated with the keyboard");
    await page.locator("#fTitle").press("Control+s");
    await expect(sheet(page)).toHaveCount(0);
    await expect(row(page, "t-2")).toContainText("Updated with the keyboard");
  });

  test("Cmd-Backspace asks to delete, as a Mac has no Delete key", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-2");
    await page.keyboard.press("Meta+Backspace");
    await expect(sheet(page)).toHaveAttribute("aria-label", /Delete/);
    await page.keyboard.press("Escape");
    await page.keyboard.press("Backspace");
    await expect(sheet(page)).toHaveCount(0);
  });

  test("K closes the issue under the cursor", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-5");
    await page.keyboard.press("Shift+K");
    await expect.poll(() => statusOf(project, "t-5")).toBe("closed");
  });

  test("c copies the ID and title", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-2");
    await page.keyboard.press("c");
    await expect(toast(page)).toContainText("t-2");
  });
});

test.describe("everywhere", () => {
  test("b opens the board, g the graph, Esc goes back to the tree", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("b");
    await expect(page.locator("#vBoard")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.locator("#vTree")).toBeVisible();
    await cursorTo(page, "t-3");
    await page.keyboard.press("g");
    await expect(page.locator("#vGraph")).toBeVisible();
    await expect(page.locator("#vGraph")).toContainText("Write the API");
    await page.keyboard.press("Escape");
    await expect(page.locator("#vTree")).toBeVisible();
  });

  test("? helps, D shows health, 0 shows all projects, Ctrl-E and H hide the header", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("?");
    await expect(sheet(page)).toHaveAttribute("aria-label", "Keys");
    await page.keyboard.press("Escape");
    await page.keyboard.press("Shift+D");
    await expect(sheet(page)).toHaveAttribute("aria-label", /health/i);
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+e");
    await expect(page.locator("#chips")).toBeHidden();
    await page.keyboard.press("Shift+H");
    await expect(page.locator("#chips")).toBeVisible();
    const opened = page.waitForRequest(r => r.url().endsWith("api/projects/open"));
    await page.keyboard.press("0");
    expect((await opened).postDataJSON()).toEqual({ key: "*" });
  });

  test("Ctrl-R reloads without leaving the page", async ({ page, project }) => {
    await open(page, project);
    await page.evaluate(() => { (window as unknown as { __stay: number }).__stay = 1; });
    await page.keyboard.press("Control+r");
    await expect(toast(page)).toContainText("Reloaded");
    expect(await page.evaluate(() => (window as unknown as { __stay?: number }).__stay)).toBe(1);
  });
});

test.describe("detail keys", () => {
  test("with the detail open, j and k move it and n and p page through siblings", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-1");
    await page.keyboard.press("Enter");
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-1");
    await page.keyboard.press("n");
    const next = await page.locator(".detail").getAttribute("data-id");
    expect(["t-2", "t-3"]).toContain(next);
    await page.keyboard.press("p");
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-1");
    await page.keyboard.press("j");
    await expect(page.locator(".detail")).not.toHaveAttribute("data-id", "t-1");
    await expect(sel(page)).toHaveAttribute("data-id", (await page.locator(".detail").getAttribute("data-id"))!);
  });

  test("with the detail open, 1-9 open the numbered child and Backspace goes back", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-epic");
    await page.keyboard.press("Enter");
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-epic");
    await expect(page.locator(".detail .rel .kn")).toHaveText(["1", "2", "3"]);
    const second = await page.locator(".detail .rel").filter({ has: page.locator(".kn", { hasText: "2" }) }).getAttribute("data-nav");
    await page.keyboard.press("2");
    await expect(page.locator(".detail")).toHaveAttribute("data-id", second!);
    await expect(page.locator(".detail .rel .kn")).toHaveCount(0);
    await page.keyboard.press("Backspace");
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-epic");
  });

  test("c in the detail copies the issue as Markdown", async ({ page, project }) => {
    await open(page, project);
    await cursorTo(page, "t-1");
    await page.keyboard.press("Enter");
    await page.keyboard.press("c");
    await expect(toast(page)).toContainText(/Markdown|Clipboard/);
  });
});

test.describe("board keys", () => {
  async function board(page: Page, project: Parameters<typeof open>[1]): Promise<void> {
    await open(page, project);
    await page.keyboard.press("b");
    await expect(page.locator("#vBoard")).toBeVisible();
  }

  test("o, i and C toggle status filters, r shows ready, Esc clears them", async ({ page, project }) => {
    await board(page, project);
    await page.keyboard.press("i");
    await expect(chip(page, "in_progress")).toHaveAttribute("aria-pressed", "false");
    await page.keyboard.press("i");
    await expect(chip(page, "in_progress")).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.press("Shift+C");
    await expect(chip(page, "closed")).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.press("r");
    await expect(chip(page, "ready")).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.press("o");
    await expect(chip(page, "open")).toHaveAttribute("aria-pressed", "false");
  });

  test("c shows the closed column, s changes the grouping, v the lane design, e hides empty columns", async ({ page, project }) => {
    await board(page, project);
    const closed = page.locator('#wboard .whead[data-tab="closed"]');
    await expect(closed).toHaveCount(0);
    await page.keyboard.press("c");
    await expect(closed).toHaveCount(1);
    await page.keyboard.press("v");
    await expect(page.locator('#wboard .lane[data-lane="t-epic"]')).toBeVisible();
    await page.keyboard.press("v");
    await expect(page.locator('#wboard .wepic[data-epic="t-epic"]')).toBeVisible();
    await page.keyboard.press("s");
    await expect(page.locator('#wboard .whead[data-tab="1"]')).toHaveCount(1);
    await page.keyboard.press("e");
    await expect(toast(page)).toContainText(/empty/i);
  });

  test("y copies the card ID and f shows its branch", async ({ page, project }) => {
    await board(page, project);
    await page.locator('#wboard [data-card="t-2"]').click();
    await page.keyboard.press("Escape");
    await expect(page.locator(".detail")).toHaveCount(0);
    await page.keyboard.press("y");
    await expect(toast(page)).toContainText("t-2");
    await page.keyboard.press("f");
    await expect(toast(page)).toContainText("Branch");
    await page.keyboard.press("f");
    await expect(page.locator('#wboard [data-card="t-5"]')).toBeVisible();
  });

  test("Tab steps the height of the cursor's lane and Shift-Tab of every lane", async ({ page, project }) => {
    await board(page, project);
    await page.locator('#wboard [data-card="t-2"]').click();
    await page.keyboard.press("Escape");
    await expect(page.locator(".detail")).toHaveCount(0);
    const height = (l: string) => page.locator(`#wboard .wepic[data-epic="${l}"] [data-lane]`);
    await page.keyboard.press("Tab");
    await expect(height("t-epic")).toHaveAttribute("aria-label", "Open lane");
    await expect(height("none")).toHaveAttribute("aria-label", "Compact lane");
    // Lanes at different heights all go back to Compact, and from one height they step together.
    await page.keyboard.press("Shift+Tab");
    for (const l of ["t-epic", "none"]) await expect(height(l)).toHaveAttribute("aria-label", "Compact lane");
    await page.keyboard.press("Shift+Tab");
    for (const l of ["t-epic", "none"]) await expect(height(l)).toHaveAttribute("aria-label", "Open lane");
    await page.keyboard.press("Shift+Tab");
    for (const l of ["t-epic", "none"]) await expect(height(l)).toHaveAttribute("aria-label", "Full lane");
    await page.keyboard.press("Shift+Tab");
    for (const l of ["t-epic", "none"]) await expect(height(l)).toHaveAttribute("aria-label", "Compact lane");
    await expect(page.locator('#wboard [data-card="t-5"]')).toBeVisible();
  });
});

test.describe("view keys", () => {
  test("flat list: fold keys preserve the tree fold state", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("t");
    await page.keyboard.press("Shift+Z");
    await page.keyboard.press("t");
    await expect(row(page, "t-1")).toBeVisible();
    await cursorTo(page, "t-epic");
    await page.keyboard.press("Tab");
    await expect(row(page, "t-1")).toHaveCount(0);
    await page.keyboard.press("t");
    await page.keyboard.press("Shift+X");
    await page.keyboard.press("t");
    await expect(row(page, "t-1")).toHaveCount(0);
  });

  test("flat list: t changes the saved choice while type queries keep the list visible", async ({ page, project }) => {
    await open(page, project);
    await page.locator('[data-chip="type:task"]').click();
    await expect(page.locator("#treeRows .row")).toHaveCount(3);
    await page.keyboard.press("t");
    await page.keyboard.press("t");
    await expect(row(page, "t-epic")).toHaveCount(0);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:0");
    await page.locator('[data-chip="type:task"]').click();
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:1");
  });

  test("b toggles the board and the tree", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("b");
    await expect(page.locator("#vBoard")).toBeVisible();
    await page.keyboard.press("b");
    await expect(page.locator("#vTree")).toBeVisible();
    await expect(page.locator("#vBoard")).toBeHidden();
  });

  test("t goes back to the tree from the board", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("b");
    await expect(page.locator("#vBoard")).toBeVisible();
    await page.keyboard.press("t");
    await expect(page.locator("#vTree")).toBeVisible();
    await expect(page.locator("#treeRows [data-chev]").first()).toBeVisible();
  });

  test("t in the tree shows the flat list, and t again the tree", async ({ page, project }) => {
    await open(page, project);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:1");
    await page.keyboard.press("t");
    await expect(page.locator("#treeRows [data-chev]")).toHaveCount(0);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:0");
    await expect(row(page, "t-5")).toBeVisible();
    await page.keyboard.press("t");
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:1");
    await expect(row(page, "t-epic").locator("[data-chev]")).toBeVisible();
  });

  test("the active Tree tab switches to the flat list, and again to the tree", async ({ page, project }) => {
    await open(page, project);
    const tab = page.locator('#bar [data-view="tree"]');
    await expect(tab).toHaveText(/Tree/);
    await tab.click();
    await expect(page.locator("#treeRows [data-chev]")).toHaveCount(0);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:0");
    await expect(tab).toHaveText(/List/);
    await expect(tab).toHaveAttribute("aria-current", "page");
    await tab.click();
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:1");
    await expect(tab).toHaveText(/Tree/);
  });

  test("the Tree tab from another view opens the tree pane as it was", async ({ page, project }) => {
    await open(page, project);
    await page.keyboard.press("t");
    await page.locator('#bar [data-view="board"]').click();
    await expect(page.locator("#vBoard")).toBeVisible();
    await page.locator('#bar [data-view="tree"]').click();
    await expect(page.locator("#vTree")).toBeVisible();
    await expect(page.locator("#treeRows [data-chev]")).toHaveCount(0);
  });
});

// PageDown and PageUp are the TUI's pgdown and pgup: the tree's Ctrl-F and
// Ctrl-B, about a third of the board down or up a column, and a page of any
// pane that has no row cursor.
test.describe("page keys", () => {
  /** inPane says whether an element shows whole inside the scrolling pane around it. */
  const inPane = (page: Page, sel: string, pane: string) => page.locator(sel).evaluate((el, pane) => {
    const r = el.getBoundingClientRect(), b = el.closest(pane)!.getBoundingClientRect();
    return r.top >= b.top - 1 && r.bottom <= b.bottom + 1;
  }, pane);
  const scrollTop = (l: ReturnType<Page["locator"]>) => l.evaluate(el => el.scrollTop);

  test.describe("in a long tree", () => {
    test.use({ fixture: { issues: Array.from({ length: 60 }, (_, n) => ({ id: `m-${n + 1}`, title: `[m${n + 1}] Row ${n + 1}`, priority: 3 })) } });

    test("PageDown and PageUp page the cursor as Ctrl-F and Ctrl-B do, and keep its row in view", async ({ page, project }) => {
      await open(page, project);
      const index = () => page.locator("#treeRows .row").evaluateAll(all => all.findIndex(r => r.classList.contains("sel")));
      // A fresh page puts the cursor on the first row first, as j does.
      await page.keyboard.press("PageDown");
      await expect(sel(page)).toHaveAttribute("data-id", "m-1");
      await page.keyboard.press("PageDown");
      await expect(sel(page)).not.toHaveAttribute("data-id", "m-1");
      const paged = await index();
      expect(paged).toBeGreaterThan(3);
      expect(paged).toBeLessThan(59);
      expect(await inPane(page, "#treeRows .row.sel", "#treeList")).toBe(true);
      await page.keyboard.press("PageDown");
      const twice = await index();
      expect(twice).toBeGreaterThan(paged);
      expect(await inPane(page, "#treeRows .row.sel", "#treeList")).toBe(true);
      await page.keyboard.press("PageUp");
      const back = await index();
      expect(back).toBeGreaterThan(0);
      expect(back).toBeLessThan(twice);
      await page.keyboard.press("PageUp");
      await expect(sel(page)).toHaveAttribute("data-id", "m-1");
      // Ctrl-F and Ctrl-B page by the same rows.
      await page.keyboard.press("Control+f");
      await expect(sel(page)).not.toHaveAttribute("data-id", "m-1");
      const byCtrl = await sel(page).getAttribute("data-id");
      await page.keyboard.press("Control+b");
      await expect(sel(page)).toHaveAttribute("data-id", "m-1");
      await page.keyboard.press("PageDown");
      await expect(sel(page)).toHaveAttribute("data-id", byCtrl!);
      await page.keyboard.press("PageUp");
      await expect(sel(page)).toHaveAttribute("data-id", "m-1");
    });
  });

  test.describe("on a board whose blocked cell scrolls", () => {
    const opens = [1, 2, 3, 4, 5].map(n => ({ id: `t-o${n}`, title: `[o${n}] Open ${n}`, parent: "t-epic", priority: 3 }));
    const blocked = Array.from({ length: 12 }, (_, n) => ({ id: `t-b${n + 1}`, title: `[b${n + 1}] Blocked ${n + 1}`, parent: "t-epic", status: "blocked", priority: 3 }));
    test.use({ fixture: { issues: [...SAMPLE, ...opens, ...blocked] } });

    test("PageDown, Ctrl-D and Ctrl-F move the cursor a third of the board down its column, PageUp, Ctrl-U and Ctrl-B up, and the card stays in view", async ({ page, project }) => {
      await open(page, project);
      await page.keyboard.press("b");
      await expect(page.locator("#vBoard")).toBeVisible();
      const column = page.locator('#wboard .wcell[data-dcol="blocked"] [data-card]');
      const index = () => column.evaluateAll(all => all.findIndex(c => c.classList.contains("sel")));
      const first = page.locator('#wboard [data-card="t-3"]');
      // b brings the tree's cursor along as the first epic cell, and the epic rail pages as a column of its own.
      await page.keyboard.press("PageDown");
      await expect(page.locator('#wboard .wepic[data-epic="none"]')).toHaveClass(/sel/);
      await page.keyboard.press("PageUp");
      await expect(page.locator('#wboard .wepic[data-epic="t-epic"]')).toHaveClass(/sel/);
      for (const id of ["t-2", "t-1", "t-3"]) {
        await page.keyboard.press("l");
        await expect(page.locator(`#wboard [data-card="${id}"]`)).toHaveClass(/sel/);
      }
      // The blocked cell holds thirteen cards in a Compact lane, so it scrolls to keep the cursor's card in view.
      await page.keyboard.press("PageDown");
      const paged = await index();
      expect(paged).toBeGreaterThan(2);
      expect(paged).toBeLessThan(12);
      expect(await inPane(page, '#wboard .wcell[data-dcol="blocked"] [data-card].sel', ".wbox")).toBe(true);
      await page.keyboard.press("PageDown");
      expect(await index()).toBeGreaterThan(paged);
      expect(await inPane(page, '#wboard .wcell[data-dcol="blocked"] [data-card].sel', ".wbox")).toBe(true);
      await page.keyboard.press("PageUp");
      await page.keyboard.press("PageUp");
      await expect(first).toHaveClass(/sel/);
      expect(await inPane(page, '#wboard [data-card="t-3"]', ".wbox")).toBe(true);
      for (const [down, up] of [["Control+d", "Control+u"], ["Control+f", "Control+b"]]) {
        await page.keyboard.press(down);
        await expect(column.nth(paged)).toHaveClass(/sel/);
        await page.keyboard.press(up);
        await expect(first).toHaveClass(/sel/);
      }
      await page.keyboard.press("$");
      await expect(column.last()).toHaveClass(/sel/);
      await page.keyboard.press("Home");
      await expect(first).toHaveClass(/sel/);
    });
  });

  test.describe("with a long detail", () => {
    const LONG = Array.from({ length: 60 }, (_, n) => `Paragraph ${n + 1} of a description long enough that the detail scrolls.`).join("\n\n");
    test.use({ fixture: { issues: [{ id: "d-long", title: "[long] A long read", priority: 0, description: LONG }, ...SAMPLE] } });

    test("PageDown pages the tree beside a side panel, and scrolls a detail that covers the list, or a sheet, by a page", async ({ page, project }) => {
      await open(page, project);
      await cursorTo(page, "d-long");
      await page.keyboard.press("Enter");
      const d = page.locator(".detail"), body = page.locator("#dbody");
      await expect(d).toHaveAttribute("data-id", "d-long");
      await expect.poll(() => body.evaluate(el => el.scrollHeight - el.clientHeight)).toBeGreaterThan(400);
      // Beside the list the tree keeps its cursor, so the keys page it and the panel follows.
      await page.keyboard.press("PageDown");
      await expect(sel(page)).not.toHaveAttribute("data-id", "d-long");
      await expect(d).toHaveAttribute("data-id", (await sel(page).getAttribute("data-id"))!);
      await page.keyboard.press("PageUp");
      await expect(sel(page)).toHaveAttribute("data-id", "d-long");
      await expect(d).toHaveAttribute("data-id", "d-long");
      // At full width the detail covers the list, so the keys scroll its text by a page and the cursor stays.
      await page.keyboard.press("\\");
      await expect(d).toHaveClass(/full/);
      await expect.poll(() => body.evaluate(el => el.scrollHeight - el.clientHeight)).toBeGreaterThan(400);
      const h = await body.evaluate(el => el.clientHeight);
      await page.keyboard.press("PageDown");
      const top = await scrollTop(body);
      expect(top).toBeGreaterThan(h / 2);
      expect(top).toBeLessThanOrEqual(h);
      await expect(sel(page)).toHaveAttribute("data-id", "d-long");
      await expect(d).toHaveAttribute("data-id", "d-long");
      await page.keyboard.press("PageDown");
      expect(await scrollTop(body)).toBeGreaterThan(top);
      await page.keyboard.press("PageUp");
      await page.keyboard.press("PageUp");
      expect(await scrollTop(body)).toBe(0);
      // A sheet scrolls the same way, as far as it has rows past its edge.
      await page.keyboard.press("?");
      await expect(sheet(page)).toHaveAttribute("aria-label", "Keys");
      const mb = page.locator("#sheetHost .mb");
      const room = await mb.evaluate(el => [el.clientHeight, el.scrollHeight - el.clientHeight]);
      await page.keyboard.press("PageDown");
      const sheetTop = await scrollTop(mb);
      expect(sheetTop).toBeGreaterThanOrEqual(Math.min(room[1], room[0] / 2));
      expect(sheetTop).toBeLessThanOrEqual(room[0]);
      await page.keyboard.press("Escape");
      await expect(sheet(page)).toHaveCount(0);
    });
  });
});
