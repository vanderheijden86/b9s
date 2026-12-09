import type { Page, Route } from "@playwright/test";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import type { Snapshot } from "../src/api.gen";
import { expect, open, reloadAndSettle, row, SAMPLE, swipe, test, toJSONL, type FixtureIssue, type Project } from "./harness";

test("an outside write shows up without a reload", async ({ page, project }) => {
  await open(page, project);
  await page.evaluate(() => { (window as unknown as { marker: number }).marker = 1; });
  project.writeIssues([...SAMPLE, { id: "t-9", title: "[9] Written by someone else", priority: 1 }]);
  await expect(row(page, "t-9")).toBeVisible({ timeout: 10000 });
  expect(await page.evaluate(() => (window as unknown as { marker?: number }).marker)).toBe(1);
});

test("a failed live snapshot keeps the last snapshot visible until reconnect", async ({ page, project }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await open(page, project);
  await page.route("**/api/snapshot", route => route.abort("failed"));

  project.writeIssues([...SAMPLE, { id: "t-9", title: "[9] Written while disconnected", priority: 1 }]);

  await expect(page.locator("#stale")).toBeVisible();
  await expect(page.locator("#toast")).toContainText("Reload failed:");
  await expect(row(page, "t-1")).toBeVisible();
  await page.unroute("**/api/snapshot");
  await expect(row(page, "t-9")).toBeVisible({ timeout: 10000 });
  await expect(page.locator("body")).toHaveAttribute("data-live", "live");
  await expect(page.locator("#stale")).toBeHidden();
  expect(errors).toEqual([]);
});

test("the fixture server outlives the browser context", async ({ page, project, context }) => {
  await open(page, project);
  context.on("close", () => {
    expect.soft(project.proc.killed, "the browser context must close before its server stops").toBe(false);
  });
});

test("leaving the page cancels an in-flight live snapshot", async ({ page, project }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await open(page, project);
  await page.route("**/api/snapshot", () => {});
  const snapshot = page.waitForRequest("**/api/snapshot", { timeout: 5000 });
  project.writeIssues([...SAMPLE, { id: "t-9", title: "[9] Written during navigation", priority: 1 }]);
  await snapshot;

  const cancelled = page.waitForEvent("requestfailed", { predicate: request => request.url().endsWith("/api/snapshot"), timeout: 5000 });
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true })));
  await cancelled;

  await page.unroute("**/api/snapshot");
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })));
  await expect(row(page, "t-9")).toBeVisible({ timeout: 10000 });
  await expect(page.locator("body")).toHaveAttribute("data-live", "live");
  expect(errors).toEqual([]);
});

test("the projects sheet lists the current project", async ({ page, project }) => {
  await open(page, project);
  await page.locator('[data-act="projects"]').click();
  await expect(page.locator('.msheet [data-sa="proj"]').first()).toBeVisible();
});

test("a reload settles on the selected issue", async ({ page, project }) => {
  await open(page, project);
  await row(page, "t-1").click();
  await expect(page).toHaveURL(/#\/.+\/t-1$/);
  const url = page.url();
  await page.evaluate(() => { (window as unknown as { marker: number }).marker = 1; });

  await reloadAndSettle(page, () => page.reload({ waitUntil: "commit" }));

  expect(await page.evaluate(() => document.readyState)).toBe("complete");
  expect(await page.evaluate(() => (window as unknown as { marker?: number }).marker)).toBeUndefined();
  await expect(page).toHaveURL(url);
  await expect(page.locator("body")).toHaveAttribute("data-live", "live");
  await expect(page.locator("#boot")).toBeHidden();
});

test.describe("follow mode", () => {
  // Sixty rows fill more than a screen in every class. The P4 issue sorts below them all, and a change
  // keeps it there, since the priority sort lifts a changed issue only within its own priority.
  test.use({ fixture: { issues: [
    ...Array.from({ length: 60 }, (_, n) => ({ id: `m-${n + 1}`, title: `[m${n + 1}] Row ${n + 1}`, priority: 2 })),
    { id: "z-low", title: "[low] Claimed by another agent", priority: 4 },
  ] } });

  /** shownInList says whether a row shows whole inside the tree list's scrolled area. */
  const shownInList = (page: Page, id: string) => row(page, id).evaluate(el => {
    const r = el.getBoundingClientRect(), list = document.getElementById("treeList")!.getBoundingClientRect();
    return r.top >= list.top - 1 && r.bottom <= list.bottom + 1;
  });

  test("moves the cursor and the view to an issue that bd changes off screen", async ({ page, project }) => {
    await open(page, project);
    await expect(row(page, "z-low")).toHaveCount(1);
    expect(await shownInList(page, "z-low")).toBe(false);
    await expect(row(page, "z-low")).not.toHaveClass(/\bsel\b/);
    const follow = page.locator('#hd [data-act="follow"]');
    await follow.click();
    await expect(follow).toHaveAttribute("aria-pressed", "true");

    // Another agent claims the issue with bd, in the same project b9s web reads.
    execFileSync(path.join(project.dir, "bin", "bd"), ["update", "z-low", "--status=in_progress"], { cwd: project.dir, timeout: 10000 });

    await expect(page.locator("#treeRows .row.sel")).toHaveAttribute("data-id", "z-low", { timeout: 10000 });
    await expect.poll(() => shownInList(page, "z-low")).toBe(true);
    await expect(row(page, "z-low")).toContainText("in progress");
  });
});

test.describe("all projects", () => {
  // Two Beads projects, alpha and beta, each with the ID prefix of its own database.
  test.use({ fixture: { issues: [
    { id: "a-epic", title: "[alpha] Alpha epic", type: "epic", priority: 1 },
    { id: "a-1", title: "[alpha 1] Alpha task", parent: "a-epic", priority: 2 },
    { id: "b-1", title: "[beta 1] Beta task", priority: 2 },
    { id: "b-2", title: "[beta 2] Beta bug", type: "bug", priority: 1 },
  ] } });

  test("shows the issues of both projects under their names, and refuses an edit", async ({ page, project }) => {
    // The server combines only projects on a Dolt server (Store.OpenAll), which these tests may
    // not use, so the combined view is served as OpenAll builds it: the fixture's real snapshot,
    // each issue named after its project's database, under the read-only all-projects key.
    const real = await (await page.request.get(project.url + "api/snapshot")).json() as Snapshot;
    const all: Snapshot = {
      ...real, version: real.version + 1, project: { name: "all projects", key: "*", read_only: true, all: true },
      issues: real.issues.map(i => ({ ...i, project: i.id.startsWith("a-") ? "alpha" : "beta" })),
    };
    let combined = false;
    await page.route("**/api/projects/open", async route => {
      if (route.request().postDataJSON()?.key !== "*") return route.continue();
      combined = true;
      await route.fulfill({ json: all.project });
    });
    await page.route("**/api/snapshot", route => combined ? route.fulfill({ json: all }) : route.continue());
    const writes: string[] = [];
    page.on("request", r => { if (r.url().includes("/api/write")) writes.push(r.url()); });

    await open(page, project);
    await page.getByRole("button", { name: "Switch project" }).click();
    await page.locator('.msheet [data-sa="proj"][data-val="*"]').click();
    await expect(page.locator("#toast")).toContainText("All projects");
    await expect(page.locator("#hd .proj")).toContainText("all");

    // Each project has a header with its count, and its own issues below it.
    await expect.poll(() => page.locator("#treeRows").locator("[data-hdr], .row[data-id]").evaluateAll(els =>
      els.map(el => (el as HTMLElement).dataset.hdr || (el as HTMLElement).dataset.id))).toEqual(["proj:alpha", "a-epic", "a-1", "proj:beta", "b-2", "b-1"]);
    for (const [name, n] of [["alpha", "2"], ["beta", "2"]]) await expect(page.locator(`#treeRows .ph[data-hdr="proj:${name}"] .n`)).toHaveText(n);
    await expect(row(page, "b-1").locator(".mi.proj")).toHaveText("beta");

    // The combined view is read-only, as in the TUI: bd needs the project's checkout to write.
    // The detail names the issue's project and offers no status, edit or comment.
    await row(page, "b-1").click();
    const d = page.locator(".detail");
    await expect(d).toHaveAttribute("data-id", "b-1");
    await expect(d.locator('dl.meta dt:text-is("project") + dd')).toHaveText("beta");
    await expect(d.locator('.dacts [data-act="actions"]')).toBeVisible();
    await expect(d.locator('.dacts :is([data-act="status"], [data-act="edit"], [data-act="comment"])')).toHaveCount(0);
    await d.locator('[aria-label="Close"]').click();
    await expect(d).toHaveCount(0);
    // A swipe that would start the issue is refused, and nothing reaches bd.
    await swipe(page, "b-1", 0.35);
    await expect(page.locator("#toast")).toContainText("This project is read-only in b9s web");
    expect(writes).toEqual([]);
    expect(project.calls()).toEqual([]);
    expect(project.issues().find(i => i.id === "b-1")?.status).toBe("open");
  });
});

function addDestination(project: Project, issues: FixtureIssue[] = [{ id: "dest-1", title: "Destination issue" }]): void {
  const dir = path.join(project.dir, "destination");
  fs.mkdirSync(path.join(dir, ".beads"), { recursive: true });
  fs.writeFileSync(path.join(dir, ".beads", "issues.jsonl"), toJSONL(issues));
  fs.writeFileSync(path.join(project.dir, "config", "b9s", "config.yaml"), JSON.stringify({
    recent_projects: [{ name: "destination", path: dir }, { name: path.basename(project.dir), path: fs.realpathSync(project.dir) }],
  }));
}

async function pickDestination(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Switch project" }).click();
  await page.locator('.msheet [data-sa="proj"]').filter({ hasText: "destination" }).click();
}

test.describe("issue editor", () => {
  const issues = [
    { id: "p-1", title: "Source parent", type: "epic" },
    { id: "p-2", title: "Source child", parent: "p-1" },
  ];
  test.use({ fixture: { issues } });
  const edit = (page: Page) => page.locator('.detail [data-act="edit"]').click();

  async function delayChildEdit(page: Page): Promise<() => Promise<void>> {
    const url = "**/api/issue?id=p-2";
    // Keep the detail's cache empty so Edit has to read the issue itself.
    await page.route(url, route => route.fulfill({ status: 503 }), { times: 1 });
    await row(page, "p-2").click();
    await expect(page.locator(".detail [role=alert]")).toBeVisible();
    let release: (() => Promise<void>) | undefined;
    await page.route(url, async route => {
      const response = await route.fetch({ timeout: 5000 });
      release = () => route.fulfill({ response });
    }, { times: 1 });
    await edit(page);
    await expect.poll(() => !!release).toBe(true);
    return async () => {
      const received = page.waitForResponse(url);
      await release!();
      await (await received).finished();
      await page.evaluate(() => new Promise<void>(done => requestAnimationFrame(() => requestAnimationFrame(() => done()))));
    };
  }

  for (const action of ["navigate", "edit again", "cancel newer edit", "switch project", "live refresh"]) {
    test(`late read after ${action}`, async ({ page, context, project }) => {
      addDestination(project, [{ id: "p-2", title: "Destination child" }]);
      await open(page, project);
      const release = await delayChildEdit(page);
      if (action === "switch project") {
        const picker = await context.newPage();
        await open(picker, project);
        await pickDestination(picker);
        await expect(row(page, "p-2")).toContainText("Destination child");
      } else if (action === "live refresh") {
        project.writeIssues([{ ...issues[0], title: "Refreshed parent" }, issues[1]]);
        await expect(row(page, "p-1")).toContainText("Refreshed parent", { timeout: 10000 });
      } else if (action === "navigate") {
        await page.locator('.detail [data-nav="p-1"]').click();
      } else {
        await edit(page);
        await expect(page.locator("#fTitle")).toHaveValue("Source child");
        await page.locator("#fTitle").fill("Newer draft");
        if (action === "cancel newer edit") {
          await page.getByRole("button", { name: "Cancel", exact: true }).click();
          await expect(page.locator("#fTitle")).toHaveCount(0);
        }
      }
      await release();
      if (action === "edit again") await expect(page.locator("#fTitle")).toHaveValue("Newer draft");
      else if (action === "live refresh") await expect(page.locator("#fTitle")).toHaveValue("Source child");
      else await expect(page.locator("#fTitle")).toHaveCount(0);
    });
  }

  test("a tab awaiting the project event cannot edit the other project's issue", async ({ page, context, project }) => {
    addDestination(project, [{ id: "p-2", title: "Destination child" }]);
    await page.route("**/api/events", route => route.abort());
    await page.goto(project.url);
    await expect(row(page, "p-2")).toContainText("Source child");
    const picker = await context.newPage();
    await open(picker, project);
    await pickDestination(picker);
    await expect(row(picker, "p-2")).toContainText("Destination child");
    await row(page, "p-2").click();
    await edit(page);
    await expect(page.locator("#toast .m")).toContainText(/project/i);
    await expect(page.locator("#fTitle")).toHaveCount(0);
  });

  for (const delayedSave of [false, true]) {
    test(`project switch ${delayedSave ? "while Save is in flight" : "with an open draft"}`, async ({ page, context, project }) => {
      addDestination(project, [{ id: "p-2", title: "Destination child" }]);
      await open(page, project);
      const source = (await (await page.request.get(project.url + "api/snapshot")).json()).project.name;
      await row(page, "p-2").click();
      await edit(page);
      await page.locator("#fTitle").fill("Source draft");
      const picker = await context.newPage();
      await open(picker, project);
      const save = page.getByRole("button", { name: "Save", exact: true });
      let held: Route | undefined;
      if (delayedSave) {
        await page.route("**/api/write", route => { held = route; }, { times: 1 });
        await save.click();
        await expect.poll(() => !!held).toBe(true);
      }
      await pickDestination(picker);
      await expect(row(page, "p-2")).toContainText("Destination child");
      if (held) {
        const response = page.waitForResponse("**/api/write");
        await held.continue();
        expect((await response).ok()).toBe(false);
      } else {
        await page.locator("#fTitle").press("Control+s");
      }
      await expect(save).toBeDisabled();
      await expect(page.locator(".msheet")).toContainText(source);
      await expect(page.locator(".msheet")).toContainText("p-2");
      await expect(page.locator("#fTitle")).toHaveValue("Source draft");
      const destination = path.join(project.dir, "destination", ".beads");
      expect(JSON.parse(fs.readFileSync(path.join(destination, "issues.jsonl"), "utf8")).title).toBe("Destination child");
      expect(fs.existsSync(path.join(destination, "bd-calls.log"))).toBe(false);
      expect(project.calls()).toEqual([]);
      await picker.getByRole("button", { name: "Switch project" }).click();
      await picker.locator('.msheet [data-sa="proj"]').filter({ hasText: source }).click();
      await expect(save).toBeEnabled();
      await save.click();
      await expect.poll(() => project.issues()[1].title).toBe("Source draft");
      expect(project.calls()).toContainEqual(["update", "p-2", "--title=Source draft"]);
      expect(fs.existsSync(path.join(destination, "bd-calls.log"))).toBe(false);
    });
  }

  test("live refresh preserves a draft and saves to its original issue", async ({ page, project }) => {
    const errors: string[] = [];
    page.on("pageerror", e => errors.push(e.message));
    page.on("console", msg => { if (msg.type() === "error") errors.push(msg.text()); });
    await open(page, project);
    await row(page, "p-2").click();
    await edit(page);
    await page.locator("#fTitle").fill("Revised child");
    project.writeIssues([{ ...issues[0], title: "Refreshed parent" }, issues[1]]);
    await expect(row(page, "p-1")).toContainText("Refreshed parent", { timeout: 10000 });
    await expect(page.locator("#fTitle")).toHaveValue("Revised child");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect.poll(() => project.issues()[1].title).toBe("Revised child");
    expect(project.calls()).toContainEqual(["update", "p-2", "--title=Revised child"]);
    expect(errors).toEqual([]);
  });
});

async function holdReloadSnapshot(page: Page): Promise<() => Promise<void>> {
  let release: (() => Promise<void>) | undefined;
  await page.route("**/api/snapshot", async route => {
    const response = await route.fetch({ timeout: 5000 });
    expect((await response.json()).issues).toContainEqual(expect.objectContaining({ id: "t-1" }));
    release = () => route.fulfill({ response });
  }, { times: 1 });
  await page.keyboard.press("F5");
  await expect.poll(() => !!release).toBe(true);
  return release!;
}

for (const otherTab of [false, true]) {
  test(`a late snapshot cannot undo a project switch in ${otherTab ? "another tab" : "the picker"}`, async ({ page, context, project }) => {
    addDestination(project);
    if (otherTab) {
      await open(page, project);
    } else {
      // The picker must work even when its project event cannot arrive.
      await page.route("**/api/events", route => route.abort());
      await page.goto(project.url);
      await expect(row(page, "t-1")).toBeVisible();
    }
    const picker = otherTab ? await context.newPage() : page;
    if (otherTab) await open(picker, project);
    const release = await holdReloadSnapshot(page);
    try {
      await pickDestination(picker);
      await expect(row(page, "dest-1")).toBeVisible();
    } finally {
      await release();
    }
    // The original manual reload has consumed the delayed response.
    await expect(page.locator("#ptr")).not.toHaveClass(/ready/);
    await expect(page.getByRole("button", { name: "Switch project" })).toContainText("destination");
    await expect(row(page, "dest-1")).toBeVisible();
    await expect(row(page, "t-1")).toHaveCount(0);
  });
}

test("a failed detail read expires when a newer snapshot arrives", async ({ page, project }) => {
  await open(page, project);
  await page.route("**/api/issue?id=t-1", route => route.fulfill({ status: 503 }), { times: 1 });
  await row(page, "t-1").click();
  const panel = page.getByRole("dialog");
  await expect(panel.getByRole("alert")).toBeVisible();
  project.writeIssues(SAMPLE.map(i => i.id === "t-1" ? { ...i, description: "Revised description." } : i));
  await expect(panel.getByText("Revised description.")).toBeVisible({ timeout: 10000 });
  await expect(panel.getByRole("alert")).toHaveCount(0);
});

test("a failed detail read belongs to its project when issue IDs and versions match", async ({ page, project }) => {
  addDestination(project, [{ id: "t-1", title: "Destination issue", description: "Destination description." }]);
  // Keep the version equal so the project key alone distinguishes the two reads.
  await page.route("**/api/snapshot", async route => {
    const snapshot = await (await route.fetch({ timeout: 5000 })).json();
    await route.fulfill({ json: { ...snapshot, version: 1 } });
  });
  await open(page, project);
  await page.route("**/api/issue?id=t-1", route => route.fulfill({ status: 503 }), { times: 1 });
  await row(page, "t-1").click();
  const panel = page.getByRole("dialog");
  await expect(panel.getByRole("alert")).toBeVisible();
  await panel.getByRole("button", { name: "Close", exact: true }).click();
  await expect(panel).toHaveCount(0);
  await pickDestination(page);
  await expect(row(page, "t-1")).toContainText("Destination issue");
  await row(page, "t-1").click();
  await expect(panel.getByText("Destination description.")).toBeVisible();
  await expect(panel.getByRole("alert")).toHaveCount(0);
});

test("the picker reports a failed destination snapshot and can retry", async ({ page, project }) => {
  addDestination(project);
  await open(page, project);
  await page.route("**/api/snapshot", route => route.fulfill({ status: 503, json: { error: "Snapshot unavailable" } }));
  await pickDestination(page);
  await expect(page.locator("#toast .m")).toContainText("Snapshot unavailable");
  await page.unroute("**/api/snapshot");
  await pickDestination(page);
  await expect(page.locator("#toast .m")).toHaveText("Project destination");
  await expect(row(page, "dest-1")).toBeVisible();
});

test("ordinary overlapping reloads share one snapshot", async ({ page, project }) => {
  await open(page, project);
  let snapshots = 0;
  page.on("request", r => { if (r.url().endsWith("/api/snapshot")) snapshots++; });
  const release = await holdReloadSnapshot(page);
  const reloaded = page.waitForResponse("**/api/reload");
  await page.keyboard.press("F5");
  await (await reloaded).finished();
  await release();
  await expect(page.locator("#toast .m")).toContainText("Reloaded");
  expect(snapshots).toBe(1);
});
