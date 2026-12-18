// The releases page (ADR 0026, bd-xx9w.4.1): every milestone with its state,
// its progress and its epics, reached from More. A tap on an epic opens the
// epic's detail, and Back returns to the page.

import type { Page } from "@playwright/test";
import { expect, open, settled, test, type FixtureIssue } from "./harness";

const day = 24 * 60 * 60 * 1000;
const iso = (offsetDays: number) => new Date(Date.now() + offsetDays * day).toISOString();

const RELEASES: FixtureIssue[] = [
  { id: "r-late", title: "[late] v0.9 beta", type: "milestone", due: iso(-3), blockedBy: ["r-api", "r-docs"] },
  { id: "r-next", title: "[next] v1.0", type: "milestone", due: iso(30), blockedBy: ["r-ui"] },
  { id: "r-ready", title: "[ready] v0.8", type: "milestone", due: iso(10), blockedBy: ["r-docs"] },
  { id: "r-old", title: "[old] v0.7", type: "milestone", status: "closed", blockedBy: ["r-docs"] },
  { id: "r-api", title: "[api] Epic: Public API", type: "epic", status: "in_progress" },
  { id: "r-docs", title: "[docs] Epic: Docs site", type: "epic", status: "closed" },
  { id: "r-ui", title: "[ui] Epic: New UI", type: "epic" },
  { id: "r-api.1", title: "[api.1] Write handlers", parent: "r-api", status: "closed" },
  { id: "r-api.2", title: "[api.2] Write tests", parent: "r-api" },
  { id: "r-docs.1", title: "[docs.1] Publish docs", parent: "r-docs", status: "closed" },
];

test.use({ fixture: { issues: RELEASES } });

async function openReleases(page: Page): Promise<void> {
  await page.locator('#bar [data-view="more"]').click();
  await page.locator('#moreList [data-act="releases"]').click();
  await expect(page.locator("#vReleases")).toBeVisible();
}

const release = (page: Page, id: string) => page.locator(`#relList .rls[data-release="${id}"]`);

test("the releases page lists each release with its state and progress", async ({ page, project }) => {
  await open(page, project);
  await openReleases(page);
  await expect(page.locator('#bar [data-view="more"]')).toHaveAttribute("aria-current", "page");

  // Overdue first, then ready to ship, then planned, then released.
  await expect(page.locator("#relList .rls")).toHaveCount(4);
  await expect.poll(() => page.locator("#relList .rls").evaluateAll(els => els.map(e => (e as HTMLElement).dataset.release))).toEqual(["r-late", "r-ready", "r-next", "r-old"]);

  const late = release(page, "r-late");
  await expect(late.locator(".rstate")).toHaveText("overdue");
  await expect(late.locator(".rhead .t")).toHaveText("v0.9 beta");
  await expect(late.locator(".rmeta")).toContainText(`due ${iso(-3).slice(0, 10)}`);
  await expect(late.locator(".rmeta")).toContainText("1/2 epics");
  // r-api holds two issues and r-docs one; two of the three are closed.
  await expect(late.locator(".rmeta")).toContainText("2/3 issues");
  await expect(late.getByRole("progressbar")).toHaveAttribute("aria-valuetext", "2 of 3 issues closed");
  await expect(late.locator(".repic")).toHaveCount(2);
  // r-ready, also open, depends on r-docs too; released r-old does not count.
  await expect(late.locator('.repic[data-open="r-docs"] .rshared')).toHaveText("also in another release");
  await expect(late.locator('.repic[data-open="r-api"] .rshared')).toHaveCount(0);
  await expect(release(page, "r-old").locator(".rshared")).toHaveCount(0);

  await expect(release(page, "r-ready").locator(".rstate")).toHaveText("ready to ship");
  await expect(release(page, "r-next").locator(".rstate")).toHaveText("planned");
  // No issue below r-ui, so the bar counts epics.
  await expect(release(page, "r-next").getByRole("progressbar")).toHaveAttribute("aria-valuetext", "0 of 1 epics closed");
  await expect(release(page, "r-old").locator(".rstate")).toHaveText("released");

  // A phone page never scrolls sideways.
  await expect.poll(() => page.locator("#relList").evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
});

test("an epic of a release opens its detail and Back returns to the releases", async ({ page, project }) => {
  await open(page, project);
  await openReleases(page);
  await release(page, "r-late").locator('.repic[data-open="r-api"]').click();
  await expect(page.locator(".detail")).toHaveAttribute("data-id", "r-api");
  await expect(page).toHaveURL(/#\/releases\/r-api$/);

  await page.goBack();
  await expect(page.locator(".detail")).toHaveCount(0);
  await expect(page.locator("#vReleases")).toBeVisible();
  await expect(page).toHaveURL(/#\/releases$/);
});

test("a link to the releases page opens it after a reload", async ({ page, project }) => {
  await page.goto(project.url + "#/releases");
  await settled(page);
  await expect(page.locator("#vReleases")).toBeVisible();
  await expect(page.locator("#relList .rls")).toHaveCount(4);
});

test("closing an epic updates the release live", async ({ page, project }) => {
  await open(page, project);
  await openReleases(page);
  await expect(release(page, "r-next").locator(".rstate")).toHaveText("planned");
  project.writeIssues(RELEASES.map(i => (i.id === "r-ui" ? { ...i, status: "closed" } : i)));
  await expect(release(page, "r-next").locator(".rstate")).toHaveText("ready to ship");
  await expect(release(page, "r-next").locator(".rmeta")).toContainText("1/1 epics");
});

test.describe("without milestones", () => {
  test.use({ fixture: { issues: [{ id: "x-1", title: "[1] Plain task" }] } });

  test("the releases page says how to make a release", async ({ page, project }) => {
    await open(page, project);
    await openReleases(page);
    await expect(page.locator("#relList .empty")).toContainText("milestone");
  });
});
