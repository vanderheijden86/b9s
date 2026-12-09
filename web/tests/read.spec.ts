import http from "node:http";
import net from "node:net";
import type { Route } from "@playwright/test";
import { expect, freePort, open, row, SAMPLE, settled, startProject, stopProject, test } from "./harness";

test.describe("reading", () => {
  test("detail shows close reason", async ({ page, project }) => {
    project.writeIssues([{ ...SAMPLE[1], close_reason: "Finished after review" }]);
    await open(page, project);
    await row(page, "t-1").click();
    const d = page.locator(".detail");
    await expect(d.locator(".dsec", { hasText: /^Close Reason$/ })).toBeVisible();
    await expect(d).toContainText("Finished after review");
  });

  test("detail shows literal metadata", async ({ page, project }, testInfo) => {
    project.writeIssues([{ ...SAMPLE[1], metadata: {
      branch: "feature/planning", worktree: "/tmp/planning",
      nested: { enabled: true, items: [1, "two"] }, html: "<img src=x onerror=alert(1)>",
    } }]);
    await open(page, project);
    await row(page, "t-1").click();
    const d = page.locator(".detail");
    await expect(d.locator(".dsec", { hasText: /^Metadata$/ })).toBeVisible();
    const metadata = d.locator("pre").filter({ hasText: "feature/planning" });
    await expect(metadata).toContainText('"/tmp/planning"');
    await expect(metadata).toContainText('"enabled": true');
    await expect(metadata).toContainText("<img src=x onerror=alert(1)>");
    await expect(metadata.locator("img")).toHaveCount(0);
    await metadata.scrollIntoViewIfNeeded();
    await page.screenshot({ path: testInfo.outputPath("issue-metadata.png") });
  });

  test("detail omits absent extra sections", async ({ page, project }) => {
    await open(page, project);
    await row(page, "t-1").click();
    await expect(page.locator(".detail .dsec", { hasText: /^(Close Reason|Metadata)$/ })).toHaveCount(0);
  });

  test("Markdown copy keeps extra detail sections", async ({ page, project }) => {
    project.writeIssues([{ ...SAMPLE[1], close_reason: "Finished after review", metadata: { branch: "feature/planning" } }]);
    await page.addInitScript(() => {
      Object.defineProperty(navigator, "clipboard", { value: {
        writeText: async (text: string) => { document.body.dataset.copied = text; },
      } });
    });
    await open(page, project);
    await row(page, "t-1").click();
    await expect(page.locator(".detail")).toContainText("Finished after review");
    await page.keyboard.press("c");
    await expect(page.locator("body")).toHaveAttribute("data-copied", /### Close Reason\nFinished after review/);
    await expect(page.locator("body")).toHaveAttribute("data-copied", /### Metadata\n\n {4}\{/);
    await expect(page.locator("body")).toHaveAttribute("data-copied", /feature\/planning/);
  });

  test("flat list: type queries exclude parent context and sort across the hierarchy", async ({ page, project }, testInfo) => {
    project.writeIssues([
      ...SAMPLE,
      { id: "t-second", title: "Another epic", type: "epic", updatedMinutesAgo: 30 },
      { id: "t-new", title: "Latest task in another epic", parent: "t-second", updatedMinutesAgo: -1 },
    ]);
    await page.addInitScript(() => localStorage.setItem("b9s.sort", JSON.stringify("updated")));
    await open(page, project);
    await page.locator('[data-chip="type:task"]').click();
    await expect(page.locator("#treeRows .row")).toHaveCount(4);
    await expect(row(page, "t-epic")).toHaveCount(0);
    await expect(page.locator("#treeRows [data-chev]")).toHaveCount(0);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:0");
    await expect(page.locator('#bar [data-view="tree"]')).toHaveText(/List/);
    await expect.poll(() => page.locator("#treeRows .row").evaluateAll(els => els.map(e => (e as HTMLElement).dataset.id))).toEqual(["t-new", "t-1", "t-2", "t-3"]);
    for (const [width, size] of [[390, "phone"], [820, "tablet"], [1440, "desktop"], [2560, "wide"]] as const) {
      await page.setViewportSize({ width, height: 900 });
      await expect(page.locator("#app")).toHaveClass(new RegExp(`\\b${size}\\b`));
      await expect(row(page, "t-new")).toBeVisible();
      await page.screenshot({ path: testInfo.outputPath(`flat-list-${size}.png`) });
    }
    await page.locator('[data-chip="type:task"]').click();
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:1");
  });

  test("flat list: negated type queries force the list", async ({ page, project }) => {
    await open(page, project);
    await page.locator('#bar [data-view="search"]').click();
    await page.locator("#sIn").fill("!type:epic");
    await page.locator("#sApply").click();
    await expect(row(page, "t-epic")).toHaveCount(0);
    await expect(page.locator("#treeRows .row")).toHaveCount(4);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:0");
  });

  test("flat list: a type lookup preserves the saved list choice", async ({ page, project }) => {
    await open(page, project);
    await page.locator('#bar [data-view="tree"]').click();
    await page.locator('[data-chip="type:task"]').click();
    await expect(page.locator("#treeRows .row")).toHaveCount(3);
    await page.locator('[data-chip="type:task"]').click();
    await expect(row(page, "t-epic")).toBeVisible();
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:0");
  });

  test("flat list: layout choices are saved per project", async ({ page, project }) => {
    let key = "project-a";
    await page.route("**/api/snapshot**", async route => {
      const response = await route.fetch();
      const snapshot = await response.json();
      snapshot.project.key = key;
      await route.fulfill({ response, json: snapshot });
    });
    await open(page, project);
    await page.locator('#bar [data-view="tree"]').click();
    await page.reload();
    await settled(page);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:0");
    key = "project-b";
    await page.reload();
    await settled(page);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:1");
    key = "project-a";
    await page.reload();
    await settled(page);
    await expect(row(page, "t-1").locator(".rc")).toHaveAttribute("style", "--d:0");
  });

  test("detail shows scheduling dates in local time and omits unset dates", async ({ page, project }, testInfo) => {
    const errors: string[] = [];
    page.on("pageerror", error => errors.push(error.message));
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.route("**/api/snapshot**", async route => {
      const response = await route.fetch();
      const snapshot = await response.json();
      const issue = snapshot.issues.find((i: { id: string }) => i.id === "t-1");
      issue.due = "2026-10-20T23:45:00-07:00";
      issue.defer_until = "2026-10-19T22:30:00-07:00";
      await route.fulfill({ response, json: snapshot });
    });
    await open(page, project);
    await row(page, "t-1").click();
    const meta = page.locator(".detail .meta");
    const local = await page.evaluate(() => {
      const fmt = (s: string) => {
        const d = new Date(s), p = (n: number) => String(n).padStart(2, "0");
        return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
      };
      return [fmt("2026-10-20T23:45:00-07:00"), fmt("2026-10-19T22:30:00-07:00")];
    });
    await expect(meta.locator("dt", { hasText: /^due$/ }).locator("+ dd")).toHaveText(local[0]);
    await expect(meta.locator("dt", { hasText: /^deferred$/ }).locator("+ dd")).toHaveText("until " + local[1]);
    await page.screenshot({ path: testInfo.outputPath("scheduling-dates.png") });
    await page.keyboard.press("Escape");
    await row(page, "t-2").click();
    await expect(meta.locator("dt", { hasText: /^(due|deferred)$/ })).toHaveCount(0);
    expect(errors).toEqual([]);
  });

  test("comments default to newest first and the order choice survives reload", async ({ page, project }, testInfo) => {
    const errors: string[] = [];
    page.on("pageerror", error => errors.push(error.message));
    await page.route("**/api/issue?id=t-1", async route => {
      const response = await route.fetch();
      const issue = await response.json();
      issue.comments = [
        { id: "1", author: "alice", text: "Old comment", created_at: "2026-01-01T00:00:00Z" },
        { id: "3", author: "alice", text: "New comment", created_at: "2026-01-03T00:00:00Z" },
        { id: "2", author: "alice", text: "Middle comment", created_at: "2026-01-02T00:00:00Z" },
      ];
      await route.fulfill({ response, json: issue });
    });
    await open(page, project);
    await row(page, "t-1").click();
    const comments = page.locator(".detail .cm .md");
    await expect(comments).toHaveText(["New comment", "Middle comment", "Old comment"]);
    await page.getByRole("button", { name: "Newest first", exact: true }).click();
    await expect(comments).toHaveText(["Old comment", "Middle comment", "New comment"]);
    await page.reload();
    await settled(page);
    await row(page, "t-1").click();
    await expect(comments).toHaveText(["Old comment", "Middle comment", "New comment"]);
    await page.getByRole("button", { name: "Oldest first", exact: true }).click();
    await expect(comments).toHaveText(["New comment", "Middle comment", "Old comment"]);
    expect(errors).toEqual([]);
    for (const [width, size] of [[390, "phone"], [820, "tablet"], [1440, "desktop"], [2560, "wide"]] as const) {
      await page.setViewportSize({ width, height: 900 });
      await expect(page.locator("#app")).toHaveClass(new RegExp(`\\b${size}\\b`));
      const order = page.getByRole("button", { name: "Newest first", exact: true });
      await order.scrollIntoViewIfNeeded();
      await expect(order).toBeVisible();
      await page.screenshot({ path: testInfo.outputPath(`comment-order-${width}.png`) });
    }
  });

  // The live stream re-renders the tree when it connects. A test that acts
  // before then can hold a row that the render replaces.
  test("open returns once the live stream has connected", async ({ page, project }) => {
    await open(page, project);
    await expect(page.locator("body")).toHaveAttribute("data-live", "live");
  });

  test("tree nests children under their epic and hides closed issues", async ({ page, project }) => {
    await open(page, project);
    await expect(row(page, "t-epic")).toBeVisible();
    await expect(row(page, "t-1")).toBeVisible();
    await expect(row(page, "t-4")).toHaveCount(0);
    const ids = await page.locator("#treeRows .row").evaluateAll(els => els.map(e => (e as HTMLElement).dataset.id));
    expect(ids.indexOf("t-epic")).toBeLessThan(ids.indexOf("t-1"));
  });

  test("each row names its status first on the second line", async ({ page, project }) => {
    await open(page, project);
    await expect(row(page, "t-1").locator(".l2 .stw")).toHaveText("in progress");
    await expect(row(page, "t-3").locator(".l2 .stw")).toHaveText("blocked");
    await expect(row(page, "t-2").locator(".l2 > span").first()).toHaveText("open");
  });

  test("a saved column choice from before the status column still shows status", async ({ page, project }) => {
    await page.addInitScript(() => localStorage.setItem("b9s.cols", JSON.stringify(["prio"])));
    await open(page, project);
    await expect(row(page, "t-2").locator(".l2 .stw")).toHaveText("open");
  });

  test("tapping the chevron folds the epic", async ({ page, project }) => {
    await open(page, project);
    await row(page, "t-epic").locator("[data-chev]").click();
    await expect(row(page, "t-1")).toHaveCount(0);
    await row(page, "t-epic").locator("[data-chev]").click();
    await expect(row(page, "t-1")).toBeVisible();
  });

  test("the Closed chip shows closed issues", async ({ page, project }) => {
    await open(page, project);
    await page.locator('[data-chip="closed"]').click();
    await expect(row(page, "t-4")).toBeVisible();
  });

  test("a query narrows the tree through the server", async ({ page, project }) => {
    await open(page, project);
    await page.locator('#bar [data-view="search"]').click();
    await page.locator("#sIn").fill("type:chore");
    await expect(page.locator('#sList .row[data-id="t-5"]')).toBeVisible();
    await expect(page.locator('#sList .row[data-id="t-1"]')).toHaveCount(0);
    await page.locator("#sApply").click();
    await expect(page.locator("#vTree")).toBeVisible();
    await expect(row(page, "t-5")).toBeVisible();
    await expect(row(page, "t-2")).toHaveCount(0);
  });

  test("a pinned query restores its exact search after recent history rotates", async ({ page, project }) => {
    await open(page, project);
    const search = page.locator('#bar [data-view="search"]');
    const input = page.getByRole("searchbox", { name: "Query" });
    const query = "  type:chore   status:open  ";
    const results = page.locator("#sRows .row");
    await search.click();
    await input.fill(query);
    await expect(results).toHaveCount(1);
    await expect(results).toHaveAttribute("data-id", "t-5");
    await page.getByRole("button", { name: "Pin query", exact: true }).click();
    await expect(page.getByRole("button", { name: "Pinned", exact: true })).toBeDisabled();
    await input.press("Enter");

    for (let i = 0; i < 9; i++) {
      await search.click();
      await input.fill("id:other-" + i);
      await input.press("Enter");
    }
    await page.reload();
    await expect(page.locator("body")).toHaveAttribute("data-live", "live");
    await search.click();
    await input.fill("");
    const recent = page.getByRole("region", { name: "Recent queries" });
    await expect(recent.locator("button .x")).toHaveText(Array.from({ length: 8 }, (_, i) => "id:other-" + (8 - i)));
    const pins = page.getByRole("region", { name: "Pinned queries" });
    await pins.getByRole("button", { name: "type:chore status:open", exact: true }).click();
    await expect(input).toHaveValue(query);
    await expect(results).toHaveCount(1);
    await expect(results).toHaveAttribute("data-id", "t-5");
    await page.getByRole("button", { name: /Apply to tree/ }).click();
    await expect(page.locator("#vTree")).toBeVisible();
    await expect(page.locator("#treeRows .row")).toHaveCount(1);
    await expect(row(page, "t-5")).toBeVisible();
  });

  test("unpinning changes only the pinned list", async ({ page, project, hasTouch }) => {
    await open(page, project);
    const search = page.locator('#bar [data-view="search"]');
    const input = page.getByRole("searchbox", { name: "Query" });
    const pin = page.getByRole("button", { name: "Pin query", exact: true });
    await search.click();
    await input.fill("   ");
    await expect(pin).toBeDisabled();
    await input.fill("type:chore");
    await input.press("Enter");
    await search.click();
    await input.fill("id:t-2");
    await input.press("Enter");
    await search.click();
    await input.fill("type:chore");
    if (hasTouch) {
      await pin.tap();
    } else {
      await input.focus();
      await page.keyboard.press("Tab");
      await expect(pin).toBeFocused();
      await page.keyboard.press("Enter");
    }
    await expect(page.getByRole("button", { name: "Pinned", exact: true })).toBeDisabled();
    await input.fill("");
    const pins = page.getByRole("region", { name: "Pinned queries" });
    const unpin = pins.getByRole("button", { name: "Unpin type:chore" });
    if (hasTouch) {
      await unpin.tap();
    } else {
      for (let n = 0; n < 20 && !await unpin.evaluate(el => el === document.activeElement); n++) {
        await page.keyboard.press("Tab");
      }
      await expect(unpin).toBeFocused();
      await page.keyboard.press("Space");
    }
    await expect(pins).toHaveCount(0);
    await expect(input).toHaveValue("");
    await page.locator('#bar [data-view="tree"]').click();
    await page.reload();
    await expect(row(page, "t-2")).toBeVisible();
    await expect(row(page, "t-5")).toHaveCount(0);
    await search.click();
    await expect(input).toHaveValue("id:t-2");
    await input.fill("");
    await expect(pins).toHaveCount(0);
    const recent = page.getByRole("region", { name: "Recent queries" });
    await expect(recent.locator("button .x")).toHaveText(["id:t-2", "type:chore"]);
    await recent.getByRole("button", { name: "type:chore" }).click();
    await expect(input).toHaveValue("type:chore");
    await expect(pin).toBeEnabled();
  });

  test("detail shows markdown, comments and relations, and a relation navigates", async ({ page, project }) => {
    await open(page, project);
    await row(page, "t-3").click();
    const d = page.locator(".detail");
    await expect(d).toHaveAttribute("data-id", "t-3");
    await expect(d.locator(".dsec", { hasText: "Blocked by 1" })).toBeVisible();
    await d.locator('.rel[data-nav="t-1"]').click();
    await expect(d).toHaveAttribute("data-id", "t-1");
    await expect(d.locator(".md b", { hasText: "JSON" })).toBeVisible();
    await expect(d.locator(".cm", { hasText: "Started on the handlers." })).toBeVisible();
    await d.locator('[data-act="dback"]').click();
    await expect(d).toHaveAttribute("data-id", "t-3");
    await d.locator('[aria-label="Close"]').click();
    await expect(page.locator(".detail")).toHaveCount(0);
  });

  test("an epic's detail counts its closed children and fills its bar in proportion", async ({ page, project }) => {
    project.writeIssues([
      { id: "e-epic", title: "[epic] Release two", type: "epic", priority: 1 },
      { id: "e-done", title: "[done] Ship the API", parent: "e-epic", status: "closed", priority: 1 },
      { id: "e-wip", title: "[wip] Draw the board", parent: "e-epic", status: "in_progress", priority: 2 },
      { id: "e-open", title: "[open] Write the guide", parent: "e-epic", priority: 2 },
    ]);
    await open(page, project);
    await row(page, "e-epic").click();
    const d = page.locator(".detail");
    await expect(d).toHaveAttribute("data-id", "e-epic");
    await expect(d.locator(".dsec > span", { hasText: /^Children 1\/3$/ })).toBeVisible();
    // The closed child counts and is listed, though the tree hides it.
    await expect(d.locator(".rel")).toHaveCount(3);
    for (const id of ["e-done", "e-wip", "e-open"]) await expect(d.locator(`.rel[data-nav="${id}"]`)).toBeVisible();
    const bar = d.locator(".bar2");
    await expect(bar).toBeVisible();
    const filled = await bar.evaluate(el => el.querySelector("i")!.getBoundingClientRect().width / el.getBoundingClientRect().width);
    expect(filled).toBeCloseTo(1 / 3, 1);
  });

  test("a failed detail read waits for Retry and recovers in the open panel", async ({ page, project }) => {
    const errors: string[] = [];
    page.on("pageerror", e => errors.push(e.message));
    await open(page, project);
    let reads = 0;
    page.on("request", r => { if (r.url().endsWith("/api/issue?id=t-1")) reads++; });
    // The real fixture answers the third read, bounding even a client that loops on failure.
    await page.route("**/api/issue?id=t-1", route => route.fulfill({
      status: 503, json: { error: "Fixture unavailable" },
    }), { times: 2 });
    await row(page, "t-1").click();
    const panel = page.getByRole("dialog");
    const error = panel.getByRole("alert");
    const comment = panel.getByText("Started on the handlers.");
    await expect(error.or(comment)).toBeVisible();
    expect(reads, "only the user's retry should start another read").toBe(1);
    await expect(error).toContainText(/could not load/i);
    await expect(panel).not.toContainText("Loading…");
    await expect(panel.locator(".dtitle")).toHaveText("Write the API");
    await expect(panel.locator(".pill.status")).toHaveText("in progress");

    await panel.locator('[data-act="dsize"]').click();
    await expect(error).toBeVisible();
    expect(reads).toBe(1);
    const retry = panel.getByRole("button", { name: /retry/i });
    // The tree normally uses Tab to fold a row. A keyboard user must be able to reach Retry.
    for (let tabs = 0; tabs < 60 && !await retry.evaluate(el => el === document.activeElement); tabs++) {
      await page.keyboard.press("Tab");
    }
    await expect(retry).toBeFocused();
    await page.keyboard.press("Enter");
    await expect.poll(() => reads).toBe(2);
    await expect(error).toBeVisible();
    await retry.click();
    await expect(panel.getByText("Serve JSON to the phone.")).toBeVisible();
    await expect(comment).toBeVisible();
    await expect(error).toHaveCount(0);
    expect(reads).toBe(3);
    expect(errors).toEqual([]);
  });

  for (const action of ["close", "switch"] as const) {
    test(`a late detail response after ${action} leaves the current panel alone`, async ({ page, project }) => {
      await open(page, project);
      const url = "**/api/issue?id=t-1";
      let held: Route | undefined;
      await page.route(url, route => { held = route; }, { times: 1 });
      if (action === "switch") {
        // Routes run newest first. Fail the initial read, then hold the retry.
        await page.route(url, route => route.fulfill({ status: 503 }), { times: 1 });
      }
      await row(page, "t-1").click();
      const panel = page.getByRole("dialog");
      if (action === "switch") {
        await expect(panel.getByRole("alert")).toBeVisible();
        await panel.getByRole("button", { name: /retry/i }).click();
      }
      await expect.poll(() => !!held).toBe(true);
      if (action === "switch") {
        await panel.locator('[data-nav="t-epic"]').click();
        await expect(panel).toHaveAttribute("data-id", "t-epic");
        await expect(panel.getByText("No description.")).toBeVisible();
      } else {
        await panel.getByRole("button", { name: "Close", exact: true }).click();
        await expect(panel).toHaveCount(0);
      }
      const response = page.waitForResponse(url);
      await held!.fulfill({ status: 503 });
      await (await response).finished();
      if (action === "switch") {
        await expect(panel).toHaveAttribute("data-id", "t-epic");
        await expect(panel.getByRole("alert")).toHaveCount(0);
        await expect(panel.getByText("No description.")).toBeVisible();
      } else {
        await expect(panel).toHaveCount(0);
      }
    });
  }

  test("graph view shows the blocker chain", async ({ page, project }) => {
    await open(page, project);
    await row(page, "t-3").click();
    await page.locator('.detail [data-act="dgraph"]').first().click();
    await expect(page.locator("#vGraph")).toBeVisible();
    await expect(page.locator("#vGraph")).toContainText("Blocked by");
    await expect(page.locator('#vGraph .row[data-id="t-1"]')).toBeVisible();
  });

  test("health sheet reports the JSONL source and bd", async ({ page, project }) => {
    await open(page, project);
    await page.locator("#hdot").click();
    const sheet = page.locator(".msheet");
    await expect(sheet).toContainText("Data source health");
    await expect(sheet).toContainText("found on the server");
    await expect(sheet).toContainText(/jsonl/i);
  });

  // The harness builds b9s with go build in this checkout, so the binary
  // carries the commit it was built from.
  test("about sheet names the build and links its commit on GitHub", async ({ page, project }) => {
    await open(page, project);
    await page.locator('[data-view="more"]').click();
    const item = page.locator('#moreList [data-act="about"]');
    await expect(item.locator(".v")).toHaveText(/ · [0-9a-f]{8}/);
    await item.click();
    const sheet = page.locator(".msheet");
    await expect(sheet).toContainText("b9s version");
    const link = sheet.locator("a");
    await expect(link).toHaveAttribute("href", /^https:\/\/github\.com\/vanderheijden86\/b9s\/commit\/[0-9a-f]{40}$/);
    await expect(link).toHaveAttribute("target", "_blank");
  });

  test("gesture help lists every gesture", async ({ page, project }) => {
    await open(page, project);
    await page.locator('[data-act="help"]').click();
    await expect(page.locator(".msheet .gtable tr")).toHaveCount(25);
  });
});

test.describe("type chips", () => {
  test.use({ fixture: { issues: [
    ...SAMPLE,
    { id: "t-feature", title: "New feature", type: "feature" },
    { id: "t-bug", title: "Open bug", type: "bug" },
  ] } });

  for (const [type, ids] of [
    ["epic", ["t-epic"]],
    ["feature", ["t-feature"]],
    ["task", ["t-1", "t-2", "t-3"]],
    ["bug", ["t-bug"]],
    ["chore", ["t-5"]],
  ] as const) {
    test(`${type} toggles its query term and matching rows`, async ({ page, project }, testInfo) => {
      const errors: string[] = [];
      page.on("pageerror", error => errors.push(error.message));
      page.on("console", message => { if (message.type() === "error") errors.push(message.text()); });
      await open(page, project);
      const chip = page.locator(`[data-chip="type:${type}"]`);
      await chip.click();
      await expect(chip).toHaveAttribute("aria-pressed", "true");
      await expect(page.locator("#chips .q")).toHaveText(`⌕ type:${type}`);
      await expect.poll(() => page.locator("#treeRows .row:not(.dim)").evaluateAll(
        rows => rows.map(row => (row as HTMLElement).dataset.id).sort(),
      )).toEqual([...ids]);
      for (const id of ids) await expect(row(page, id).locator(".t")).toBeVisible();
      await expect(row(page, "t-4")).toHaveCount(0);
      if (type === "bug") await page.screenshot({ path: testInfo.outputPath("type-chip.png") });
      await chip.click();
      await expect(chip).toHaveAttribute("aria-pressed", "false");
      await expect(page.locator("#chips .q")).toHaveCount(0);
      await expect(row(page, "t-bug")).toBeVisible();
      await expect(row(page, "t-feature")).toBeVisible();
      expect(errors).toEqual([]);
    });
  }

  test("selecting another type replaces the previous type", async ({ page, project }) => {
    await open(page, project);
    await page.locator('[data-chip="type:epic"]').click();
    await page.locator('[data-chip="type:feature"]').click();
    await expect(page.locator('[data-chip="type:epic"]')).toHaveAttribute("aria-pressed", "false");
    await expect(page.locator("#chips .q")).toHaveText("⌕ type:feature");
    await expect(row(page, "t-feature")).toBeVisible();
    await expect(row(page, "t-epic")).toHaveCount(0);
  });

  test("a type chip synchronizes an open search query", async ({ page, project }) => {
    await open(page, project);
    await page.locator('[data-chip="type:epic"]').click();
    await page.locator('#bar [data-view="search"]').click();
    await page.locator('[data-chip="type:feature"]').click();
    await expect(page.locator("#sIn")).toHaveValue("type:feature");
    await expect(page.locator('#sList .row[data-id="t-feature"]')).toBeVisible();
    await expect(page.locator('#sList .row[data-id="t-epic"]')).toHaveCount(0);
    await page.locator("#sApply").click();
    await expect(row(page, "t-feature")).toBeVisible();
    await expect(row(page, "t-epic")).toHaveCount(0);
  });

  for (const query of [
    "status:open type:bug",
    "status:open TYPE:FEATURE",
    "status:open type:feature type:bug",
    "status:open !type:feature",
    "status:open type:feature !type:bug",
  ]) {
    test(`a chip replaces type predicates in ${query}`, async ({ page, project }) => {
      await open(page, project);
      await page.locator('#bar [data-view="search"]').click();
      await page.locator("#sIn").fill(query);
      await page.locator("#sApply").click();
      const chip = page.locator('[data-chip="type:feature"]');
      await expect(chip).toHaveAttribute("aria-pressed", String(/(^|\s)type:feature(\s|$)/i.test(query)));
      await chip.click();
      const expected = query === "status:open TYPE:FEATURE" ? "status:open" : "status:open type:feature";
      await expect(page.locator("#chips .q")).toHaveText(`⌕ ${expected}`);
      await expect(row(page, "t-feature")).toBeVisible();
      await expect(row(page, "t-1")).toHaveCount(0);
      await page.locator('#chips [data-act="search"]').click();
      await expect(page.locator("#sIn")).toHaveValue(expected);
    });
  }

  test("the query and selected type survive reload and clear together", async ({ page, project }) => {
    await open(page, project);
    await page.locator('[data-chip="closed"]').click();
    await page.locator('[data-chip="type:bug"]').click();
    await page.reload();
    await expect(page.locator("body")).toHaveAttribute("data-live", "live");
    await expect(page.locator('[data-chip="type:bug"]')).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator('[data-chip="closed"]')).toHaveAttribute("aria-pressed", "true");
    await expect(row(page, "t-4")).toBeVisible();
    await expect(row(page, "t-feature")).toHaveCount(0);
    await page.locator('[data-act="clearq"]').click();
    await expect(page.locator('[data-chip="type:bug"]')).toHaveAttribute("aria-pressed", "false");
    await expect(row(page, "t-feature")).toBeVisible();
    await page.reload();
    await expect(page.locator('[data-chip="type:bug"]')).toHaveAttribute("aria-pressed", "false");
    await expect(row(page, "t-feature")).toBeVisible();
  });

  test("the server startup query selects its type chip", async ({ page, project }) => {
    await page.route("**/api/session", async route => {
      const response = await route.fetch();
      await route.fulfill({ response, json: { ...await response.json(), query: "type:chore" } });
    });
    await open(page, project);
    await expect(page.locator('[data-chip="type:chore"]')).toHaveAttribute("aria-pressed", "true");
    await expect(row(page, "t-5")).toBeVisible();
    await expect(row(page, "t-bug")).toHaveCount(0);
  });
});

test.describe("harness", () => {
  // A parallel test can take the port between the probe and the bind. The
  // server already on it answers health checks, so readiness must come from
  // the started process, or a test reads another test's issues.
  test("a project never reaches a server it did not start", async () => {
    const squatter = http.createServer((_, res) => { res.writeHead(200); res.end("{}"); });
    await new Promise<void>(r => squatter.listen(0, "127.0.0.1", () => r()));
    const taken = (squatter.address() as net.AddressInfo).port;
    const ports = [taken];
    const p = await startProject(SAMPLE, {}, false, async () => ports.shift() ?? freePort());
    try {
      expect(p.url).not.toContain(`:${taken}/`);
      expect(p.log()).toContain("b9s web is serving");
    } finally {
      stopProject(p);
      squatter.close();
    }
  });
});
