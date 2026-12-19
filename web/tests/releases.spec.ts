import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, open, SAMPLE, settled, test, type FixtureIssue } from "./harness";

const day = 86400000;
const RELEASES: FixtureIssue[] = [
  ...SAMPLE,
  { id: "t-login", title: "[login] Epic: Login", type: "epic", status: "closed" },
  { id: "t-6", title: "[6] Password reset", parent: "t-login", status: "closed" },
  { id: "t-search", title: "[search] Epic: Search", type: "epic", status: "closed" },
  { id: "t-r2", title: "[r2] v2.0", type: "milestone", blockedBy: ["t-epic", "t-login"], due: new Date(Date.now() + 10 * day).toISOString() },
  { id: "t-r1", title: "[r1] v1.0", type: "milestone", status: "closed", blockedBy: ["t-search"] },
  { id: "t-r3", title: "[r3] v1.5", type: "milestone", blockedBy: ["t-epic"], due: new Date(Date.now() - 3 * day).toISOString() },
];

async function openReleases(page: Page): Promise<void> {
  await page.locator('nav.bar [data-view="more"]').click();
  await page.locator('#moreList [data-act="releases"]').click();
  await expect(page.locator("#vReleases")).toBeVisible();
}

const card = (page: Page, id: string) => page.locator(`#vReleases .rls[data-id="${id}"]`);

test.describe("releases page", () => {
  test.use({ fixture: { issues: RELEASES } });

  test("lists open releases by due date, then released ones, with state and progress", async ({ page, project }, testInfo) => {
    await open(page, project);
    await openReleases(page);
    const cards = page.locator("#vReleases .rls");
    await expect(cards).toHaveCount(3);
    await expect.poll(() => cards.evaluateAll(els => els.map(e => (e as HTMLElement).dataset.id))).toEqual(["t-r3", "t-r2", "t-r1"]);

    const r2 = card(page, "t-r2");
    await expect(r2.locator(".rst")).toHaveText("Planned");
    await expect(r2).toContainText("v2.0");
    await expect(r2).toContainText("1/2 epics");
    await expect(r2).toContainText("1/4 issues");
    await expect(r2).toContainText(/due \d+ [A-Z][a-z]{2} \d{4}/);
    await expect(r2.locator('[role="progressbar"]')).toHaveAttribute("aria-valuenow", "25");

    await expect(card(page, "t-r3").locator(".rst")).toHaveText("Overdue");
    await expect(card(page, "t-r3")).toContainText("also in r2");
    await expect(card(page, "t-r1").locator(".rst")).toHaveText("Released");
    await expect(page.locator('nav.bar [data-view="more"]')).toHaveAttribute("aria-current", "page");
    await page.screenshot({ path: testInfo.outputPath("releases-phone.png") });
  });

  test("an epic link opens the epic, and Back returns to the list", async ({ page, project }, testInfo) => {
    await open(page, project);
    await openReleases(page);
    const link = card(page, "t-r2").locator('a[data-open="t-epic"]');
    await expect(link).toHaveAttribute("href", "#/releases/t-epic");
    await expect(link).toContainText("Mobile web");
    await expect(link).toContainText("0/3");
    await link.click();
    await expect(page.locator(".detail")).toBeVisible();
    await expect(page.locator(".detail")).toContainText("Epic: Mobile web");
    await expect(page).toHaveURL(/#\/releases\/t-epic$/);
    await page.screenshot({ path: testInfo.outputPath("releases-epic-detail.png") });
    await page.goBack();
    await expect(page.locator(".detail")).toBeHidden();
    await expect(page.locator("#vReleases")).toBeVisible();
    await expect(page).toHaveURL(/#\/releases$/);
  });

  test("the release title opens the milestone itself", async ({ page, project }) => {
    await open(page, project);
    await openReleases(page);
    await card(page, "t-r1").locator('a[data-open="t-r1"]').click();
    await expect(page.locator(".detail")).toContainText("v1.0");
  });

  test("a shared link opens the page and the epic it names", async ({ page, project }) => {
    await page.goto(project.url + "#/releases/t-login");
    await settled(page);
    await expect(page.locator("#vReleases")).toBeVisible();
    await expect(page.locator(".detail")).toContainText("Epic: Login");
  });

  test("passes WCAG checks", async ({ page, project }) => {
    await open(page, project);
    await openReleases(page);
    const results = await new AxeBuilder({ page }).include("#vReleases").withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"]).analyze();
    expect(results.violations.map(v => `${v.id}: ${v.nodes.slice(0, 3).map(n => n.target.join(" ")).join(", ")}`)).toEqual([]);
  });

  test("fits a phone: no sideways scroll and 44 px targets", async ({ page, project }) => {
    await open(page, project);
    await openReleases(page);
    const list = page.locator("#relList");
    const [sw, cw] = await list.evaluate(el => [el.scrollWidth, el.clientWidth]);
    expect(sw).toBeLessThanOrEqual(cw);
    const heights = await page.locator("#vReleases a[data-open]").evaluateAll(els => els.map(e => e.getBoundingClientRect().height));
    expect(heights.length).toBe(7);
    for (const h of heights) expect(h).toBeGreaterThanOrEqual(44);
    // The badge and the ID stay inside the card and leave the title room to read.
    const heads = await page.locator("#vReleases .rlh").evaluateAll(els => els.map(h => {
      const card = h.closest(".rls")!.getBoundingClientRect();
      const box = (s: string) => h.querySelector(s)!.getBoundingClientRect();
      const [id, t, st] = [box(".ei"), box(".t"), box(".rst")];
      return { inside: id.left >= card.left && st.right <= card.right, ordered: id.right <= t.left && t.right <= st.left, title: t.width };
    }));
    for (const h of heads) expect(h).toEqual({ inside: true, ordered: true, title: expect.any(Number) });
    for (const h of heads) expect(h.title).toBeGreaterThan(40);
  });
});

test("a project without milestones explains how to make a release", async ({ page, project }) => {
  await open(page, project);
  await openReleases(page);
  await expect(page.locator("#vReleases .rls")).toHaveCount(0);
  await expect(page.locator("#vReleases .empty")).toContainText("No releases");
});
