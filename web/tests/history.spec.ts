// The browser's Back and Forward step through the app: every view switch,
// opened issue and followed relation is a history entry with its own URL,
// so a reload or a shared link lands on the same view and issue.

import { expect, isolateClipboard, open, row, settled, swipe, test } from "./harness";

test("Back and Forward step through views, issues and relations", async ({ page, project }) => {
  await open(page, project);
  const d = page.locator(".detail");
  await row(page, "t-3").click();
  await expect(d).toHaveAttribute("data-id", "t-3");
  await expect(page).toHaveURL(/#\/tree\/t-3$/);
  await d.locator('.rel[data-nav="t-1"]').click();
  await expect(d).toHaveAttribute("data-id", "t-1");
  await expect(page).toHaveURL(/#\/tree\/t-1$/);

  await page.goBack();
  await expect(d).toHaveAttribute("data-id", "t-3");
  await page.goBack();
  await expect(d).toHaveCount(0);
  await expect(page.locator("#vTree")).toBeVisible();
  await expect(page).toHaveURL(/#\/tree$/);

  await page.goForward();
  await expect(d).toHaveAttribute("data-id", "t-3");
  await page.goBack();
  await expect(d).toHaveCount(0);

  await page.locator('#bar [data-view="board"]').click();
  await expect(page.locator("#vBoard")).toBeVisible();
  await expect(page).toHaveURL(/#\/board$/);
  await page.goBack();
  await expect(page.locator("#vTree")).toBeVisible();
  await page.goForward();
  await expect(page.locator("#vBoard")).toBeVisible();
});

test("the in-app back and close buttons use the same history as the browser", async ({ page, project }) => {
  await open(page, project);
  const d = page.locator(".detail");
  await row(page, "t-3").click();
  await d.locator('.rel[data-nav="t-1"]').click();
  await expect(d).toHaveAttribute("data-id", "t-1");
  await d.locator('[data-act="dback"]').click();
  await expect(d).toHaveAttribute("data-id", "t-3");
  // ‹ was a step back, so Back now leaves the issue rather than reopening t-1.
  await page.goBack();
  await expect(d).toHaveCount(0);
  await expect(page.locator("#vTree")).toBeVisible();

  await row(page, "t-2").click();
  await expect(d).toHaveAttribute("data-id", "t-2");
  await d.locator('[aria-label="Close"]').click();
  await expect(d).toHaveCount(0);
  await page.goForward();
  await expect(d).toHaveAttribute("data-id", "t-2");
});

test("a link with a view and an issue opens them", async ({ page, project }) => {
  await page.goto(project.url + "#/board/t-2");
  await settled(page);
  await expect(page.locator("#vBoard")).toBeVisible();
  await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-2");
  await page.goto(project.url + "#/tree/no-such-issue");
  await page.reload();
  await settled(page);
  await expect(page.locator("#vTree")).toBeVisible();
  await expect(page.locator(".detail")).toHaveCount(0);
});

test("Copy issue link from a row's action sheet keeps the other issue open", async ({ page, context, project }) => {
  await open(page, project);
  await isolateClipboard(page);
  await row(page, "t-3").click();
  const detail = page.locator(".detail");
  await expect(detail).toHaveAttribute("data-id", "t-3");
  const original = await page.evaluate(() => history.state);
  await swipe(page, "t-epic", -0.65);
  await page.getByRole("button", { name: /Copy issue link/ }).tap();
  await expect(page.locator("#toast.on")).toContainText("Copied");
  // Closing the sheet steps Back, so the entry returns after a popstate.
  await page.waitForFunction(expected => JSON.stringify(history.state) === JSON.stringify(expected), original, { timeout: 5000 });
  await expect(page).toHaveURL(/#\/tree\/t-3$/);
  await expect(detail).toHaveAttribute("data-id", "t-3");
  await expect(row(page, "t-3")).toHaveClass(/\bsel\b/);

  const copied = await page.evaluate(() => navigator.clipboard.readText());
  expect(copied).toBe(project.url + "#/tree/t-epic");
  const tab = await context.newPage();
  await tab.goto(copied);
  await expect(tab.locator(".detail")).toHaveAttribute("data-id", "t-epic");
  await page.goBack();
  await expect(detail).toHaveCount(0);
});

test("Copy issue link reports a refused clipboard", async ({ page, project }) => {
  await open(page, project);
  await page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", { value: undefined });
    document.execCommand = () => false;
  });
  await row(page, "t-2").click();
  await page.locator(".dacts").getByRole("button", { name: "More" }).tap();
  await page.getByRole("button", { name: /Copy issue link/ }).tap();
  await expect(page.locator("#toast.on")).toContainText("Clipboard refused");
  await expect(page.locator(".detail")).toHaveAttribute("data-id", "t-2");
});

// A sheet is a step of its own: Back closes it and nothing else, as Android
// users expect. A sheet's form state cannot come back, so Forward skips it.
test.describe("sheets and history", () => {
  const sheet = (page: import("@playwright/test").Page) => page.locator("#sheetHost .msheet");

  test("Back with a sheet open closes only the sheet", async ({ page, project }) => {
    await open(page, project);
    const d = page.locator(".detail");
    await row(page, "t-3").click();
    await expect(d).toHaveAttribute("data-id", "t-3");
    await d.locator(".dacts [data-act=\"status\"]").click();
    await expect(sheet(page)).toBeVisible();
    await page.goBack();
    await expect(sheet(page)).toHaveCount(0);
    await expect(d).toHaveAttribute("data-id", "t-3");
    await page.goBack();
    await expect(d).toHaveCount(0);
  });

  test("Forward does not reopen a sheet", async ({ page, project }) => {
    await open(page, project);
    const d = page.locator(".detail");
    await row(page, "t-3").click();
    await d.locator(".dacts [data-act=\"status\"]").click();
    await expect(sheet(page)).toBeVisible();
    await page.goBack();
    await expect(sheet(page)).toHaveCount(0);
    await page.goForward();
    await expect(d).toHaveAttribute("data-id", "t-3");
    await expect(sheet(page)).toHaveCount(0);
    await page.goBack();
    await expect(d).toHaveCount(0);
  });

  test("a sheet closed in the app leaves no step behind", async ({ page, project }) => {
    await open(page, project);
    const d = page.locator(".detail");
    await row(page, "t-3").click();
    await d.locator(".dacts [data-act=\"status\"]").click();
    await page.keyboard.press("Escape");
    await expect(sheet(page)).toHaveCount(0);
    await page.goBack();
    await expect(d).toHaveCount(0);
  });
});

test("a reload keeps the issue that was open", async ({ page, project }) => {
  await open(page, project);
  const d = page.locator(".detail");
  await row(page, "t-3").click();
  await expect(d).toHaveAttribute("data-id", "t-3");
  await page.reload();
  await settled(page);
  await expect(d).toHaveAttribute("data-id", "t-3");
  await expect(page).toHaveURL(/#\/tree\/t-3$/);
});
