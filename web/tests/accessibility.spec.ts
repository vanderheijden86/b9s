import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { sizeClassOf } from "../src/util";
import { expect, open, row, test, type FixtureIssue } from "./harness";

const axeTags = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];

const fixture: FixtureIssue[] = [
  { id: "a-epic", title: "[a] Epic: Accessible responsive web", type: "epic", priority: 1, labels: ["ui"] },
  { id: "a-feature", title: "[a.1] Feature keyboard shell", type: "feature", parent: "a-epic", status: "in_progress", priority: 1, assignee: "alice" },
  { id: "a-blocker", title: "[a.2] Resolve blocker", parent: "a-epic", status: "blocked", priority: 1 },
  {
    id: "a-task",
    title: "[a.1.1] Add contrast and label checks",
    parent: "a-feature",
    blockedBy: ["a-blocker"],
    priority: 1,
    labels: ["accessibility"],
    description: "### Accessibility\n\nEvery size class keeps labelled controls, visible focus and AA contrast.",
    comments: ["Keyboard-only users can reach the same commands."],
  },
  { id: "a-done", title: "[a.1.2] Closed reference task", parent: "a-feature", status: "closed", priority: 3 },
];

test.use({ fixture: { issues: fixture } });

function formatViolations(label: string, violations: Awaited<ReturnType<AxeBuilder["analyze"]>>["violations"]): string {
  if (!violations.length) return "";
  return [label, ...violations.map(v => {
    const nodes = v.nodes.slice(0, 3).map(n => `  ${n.target.join(", ")}: ${n.failureSummary || n.html}`);
    return `${v.id} (${v.impact || "unknown"}): ${v.help}\n${nodes.join("\n")}`;
  })].join("\n\n");
}

async function expectNoAxeViolations(page: Page, label: string): Promise<void> {
  const results = await new AxeBuilder({ page }).include("#app").withTags(axeTags).analyze();
  expect(results.violations, formatViolations(label, results.violations)).toEqual([]);
}

async function closeDetail(page: Page): Promise<void> {
  const close = page.locator('.detail [data-act="dclose"]').first();
  if (await close.count()) await close.click();
  await expect(page.locator(".detail")).toHaveCount(0);
}

/**
 * scanSheet opens a sheet, checks that it is a dialog named after its title,
 * scans the page with it open and closes it with Escape. A phone shows a
 * sheet at the bottom and the wider classes in the middle, and both fade in,
 * so the scan waits for .on and for the sheet's content (ready).
 */
async function scanSheet(page: Page, label: string, name: string, opener: () => Promise<unknown>, ready: string): Promise<void> {
  await opener();
  const sheet = page.locator("#sheetHost .msheet.on");
  await expect(sheet).toHaveRole("dialog");
  await expect(sheet).toHaveAccessibleName(name);
  await expect(sheet.locator(ready).first()).toBeVisible();
  await expectNoAxeViolations(page, `${label}: ${name} sheet`);
  await page.keyboard.press("Escape");
  await expect(page.locator("#sheetHost .msheet")).toHaveCount(0);
}

test("tree, board, detail, search and more pass WCAG checks in this size class", async ({ page, project }) => {
  await open(page, project);
  const cls = sizeClassOf(page.viewportSize()!.width);
  await expect(page.locator("#app")).toHaveClass(new RegExp(`(^| )${cls}( |$)`));
  await expectNoAxeViolations(page, `${cls}: tree`);

  await row(page, "a-task").click();
  await expect(page.locator(".detail")).toHaveAttribute("data-id", "a-task");
  await expectNoAxeViolations(page, `${cls}: detail`);
  await closeDetail(page);

  await page.locator('#bar [data-view="board"]').click();
  await expect(page.locator(cls === "phone" ? "#bcol" : "#wboard")).toBeVisible();
  await expectNoAxeViolations(page, `${cls}: board`);

  await page.locator('#bar [data-view="search"]').click();
  await expect(page.locator("#sIn")).toBeVisible();
  await expectNoAxeViolations(page, `${cls}: search`);

  await page.locator('#bar [data-view="more"]').click();
  await expect(page.locator("#moreList")).toBeVisible();
  await expectNoAxeViolations(page, `${cls}: more`);
});

// The context menu is the swipe actions for a mouse, so only the desktop and wide classes have it.
test("the context menu passes WCAG checks and names its items", async ({ page, project }) => {
  const cls = sizeClassOf(page.viewportSize()!.width);
  test.skip(cls !== "desktop" && cls !== "wide", "desktop and wide only");
  await open(page, project);
  await row(page, "a-task").click({ button: "right" });
  const menu = page.locator("#menuHost .cmenu");
  await expect(menu).toBeFocused();
  await expect(menu).toHaveAccessibleName("Actions for task");
  // Every row shows its key hint, the text the contrast check measures.
  for (const [item, name, key] of [["open", "Open", "Enter"], ["status", "Set status…", "S"], ["close", "Close", "K"], ["edit", "Edit", "e"], ["comment", "Comment", "c"], ["copy", "Copy ID", "y"], ["mark", "Mark", "Space"], ["delete", "Delete…", "Del"]]) {
    const button = menu.locator(`[data-cm="${item}"]`);
    await expect(button).toHaveRole("menuitem");
    await expect(button).toHaveAccessibleName(new RegExp(`^${name}\\s*${key}$`));
    await expect(button.locator("kbd")).toHaveText(key);
  }
  await expectNoAxeViolations(page, `${cls}: context menu`);
});

/** A sheet to scan: its accessible name, how to open it, and a control that shows once it is open. */
type SheetCase = [name: string, opener: (page: Page) => Promise<unknown>, ready: string];
const tap = (sel: string) => (page: Page) => page.locator(sel).click();
const then = (first: string, next: string) => async (page: Page) => { await page.locator(first).click(); await page.locator(next).click(); };
const more = (act: string) => async (page: Page) => {
  await page.locator('#bar [data-view="more"]').click();
  await page.locator(`#moreList [data-act="${act}"]`).click();
};
const status = '.detail .dacts [data-act="status"]', actions = '.detail .dacts [data-act="actions"]';

// Each group of sheets is a test of its own, so that a phone's scans stay well inside the test timeout.
const issueSheets: [string, SheetCase[]][] = [
  ["status sheets", [
    ["Status", tap(status), '[data-sa="setstatus"][data-val="in_progress"]'],
    ["Close task", then(status, '.msheet [data-sa="setstatus"][data-val="closed"]'), "#fCloseComment"],
    ["Defer task", then(status, '.msheet [data-sa="defer"]'), "#fUntil"],
  ]],
  ["action and form sheets", [
    // The action sheet's title is the issue's short ID.
    ["task", tap(actions), '[data-sa="copylink"]'],
    ["Delete task?", then(actions, '.msheet [data-sa="delete"]'), '[data-sa="dodelete"]'],
    ["Edit a-task", tap('.detail .dacts [data-act="edit"]'), "#fTitle"],
    ["Comment on task", tap('.detail .dacts [data-act="comment"]'), "#fComment"],
    ["New issue", tap('#hd [data-act="create"]'), "#fTitle"],
  ]],
];

for (const [group, sheets] of issueSheets) {
  test(`the ${group} of an issue are named dialogs that pass WCAG checks in this size class`, async ({ page, project }) => {
    await open(page, project);
    const cls = sizeClassOf(page.viewportSize()!.width);
    await row(page, "a-task").click();
    await expect(page.locator(".detail")).toHaveAttribute("data-id", "a-task");
    for (const [name, opener, ready] of sheets) await scanSheet(page, cls, name, () => opener(page), ready);
  });
}

const appSheets: [string, SheetCase[]][] = [
  ["outside More", [
    ["Projects", tap('#hd [data-act="projects"]'), '[data-sa="proj"][data-val="*"]'],
    ["Data source health", tap("#hdot"), '[data-sa="reload"]'],
    ["Gestures", tap('#hd [data-act="help"]'), ".gtable"],
    ["Keys", page => page.keyboard.press("?"), ".gtable"],
    ["Sort", tap('#chips [data-act="sort"]'), '[data-sa="setsort"]'],
  ]],
  ["in More", [
    ["Acting as", more("identity"), ".gtable"],
    ["Tree options", more("treeopts"), '[data-sa="col"]'],
    ["Board options", more("boardopts"), '[data-sa="group"][data-val="type"]'],
    ["Pairing", more("pairing"), ".gtable"],
    ["Write log", more("log"), ".empty"],
    ["b9s version", more("about"), ".gtable"],
  ]],
];

for (const [group, sheets] of appSheets) {
  test(`the app's sheets ${group} are named dialogs that pass WCAG checks in this size class`, async ({ page, project }) => {
    await open(page, project);
    const cls = sizeClassOf(page.viewportSize()!.width);
    for (const [name, opener, ready] of sheets) await scanSheet(page, cls, name, () => opener(page), ready);
  });
}

const memoryGraph = {
  version: 1, available: true,
  nodes: [
    { id: "m-a", kind: "memory", title: "Keep every control named", status: "", type: "s/types/preview-memory-v2", record_version: "v1", body: "## Rationale\nA screen reader announces each control." },
    { id: "m-b", kind: "memory", title: "Contrast reaches AA", status: "", type: "s/types/preview-memory-v2", record_version: "v2", body: "Text reaches 4.5:1." },
    { id: "a-task", kind: "issue", title: "Add contrast and label checks", status: "open", type: "s/types/preview-issue-v2", record_version: "v3", body: "Scan every view." },
  ],
  edges: [
    { id: "f", source: "a-task", target: "m-a", kind: "follows", type: "s/types/example-follows", note: "Naming policy" },
    { id: "c", source: "a-task", target: "m-b", kind: "cites", type: "s/types/example-cites", note: "" },
  ],
};

test("Memory and the dependency graph name their controls and pass WCAG checks in this size class", async ({ page, project }) => {
  await page.route("**/api/memory-graph", route => route.fulfill({ json: memoryGraph }));
  await open(page, project);
  const cls = sizeClassOf(page.viewportSize()!.width);
  await page.locator('#bar [data-view="memory"]').click();
  const memory = page.locator("#vMemory");
  await expect(memory.locator("[data-node]")).toHaveCount(3);
  for (const [role, name] of [
    ["combobox", "Layout"], ["combobox", "Link Type"], ["combobox", "Find record"], ["slider", "Opacity of records outside the selection"],
    ["button", "Thinner Links"], ["button", "Thicker Links"], ["button", "Labels"], ["button", "Fit"], ["button", "Fit neighbours"],
    ["group", "Zoom"], ["button", "Zoom out (-)"], ["button", "Zoom in (+)"], ["group", "Memory relationship graph"],
    ["button", "Keep every control named, memory"], ["button", "Add contrast and label checks, issue"], ["button", "a-task cites m-b"],
  ] as const) await expect(memory.getByRole(role, { name, exact: true })).toHaveCount(1);
  await expectNoAxeViolations(page, `${cls}: Memory graph`);

  await memory.locator('[data-node="m-a"]').click();
  const record = page.locator("#memoryDetail");
  await expect(record).toHaveAttribute("data-id", "m-a");
  await expect(record).toHaveRole("dialog");
  await expect(record).toHaveAccessibleName("Memory detail");
  for (const name of ["Previous record", "Next record", "Close Memory details"]) await expect(record.getByRole("button", { name, exact: true })).toHaveCount(1);
  await expectNoAxeViolations(page, `${cls}: Memory record`);
  await record.getByRole("button", { name: "Close Memory details" }).click();
  await expect(record).toHaveCount(0);

  await page.locator('#bar [data-view="more"]').click();
  await page.locator('#moreList [data-act="graph"]').click();
  // With no cursor the graph opens on the first issue with a blocker: a-task.
  const graph = page.locator("#vGraph");
  await expect(graph.locator(".gnode")).toHaveAccessibleName(/^a-task\s*Add contrast and label checks/);
  await expect(graph.locator(".crumbs button")).toHaveAccessibleName("task");
  for (const [name, id] of [["Blocked by", "a-blocker"], ["Parent", "a-feature"]]) {
    const items = graph.getByRole("list", { name, exact: true }).getByRole("listitem");
    await expect(items).toHaveCount(1);
    await expect(items).toHaveAttribute("data-id", id);
  }
  await expectNoAxeViolations(page, `${cls}: dependency graph`);
});

test("keyboard-only commands keep named controls and visible focus", async ({ page, project }) => {
  await open(page, project);
  await expect(page.locator('#bar [data-view="tree"]')).toHaveAccessibleName("Tree");
  await expect(page.locator('#bar [data-view="board"]')).toHaveAccessibleName("Board");
  await expect(page.locator('#bar [data-view="search"]')).toHaveAccessibleName("Search");
  await expect(page.locator('#hd [data-act="create"]')).toHaveAccessibleName("Create issue");
  await expect(page.locator("#hdot")).toHaveAccessibleName("Data source health");

  await page.keyboard.press("j");
  await page.keyboard.press("j");
  await page.keyboard.press("j");
  await expect(page.locator("#treeRows .row.sel")).toHaveAttribute("data-id", "a-task");
  await expect(row(page, "a-task").locator(".rc")).toHaveCSS("box-shadow", /rgb/);
  await page.keyboard.press("Enter");
  await expect(page.locator(".detail")).toHaveAttribute("data-id", "a-task");
  await expect(page.locator('.detail [data-act="edit"]')).toHaveAccessibleName("Edit");
  await expect(page.locator('.detail [data-act="actions"]')).toHaveAccessibleName("More");
});
