import assert from "node:assert/strict";
import { build } from "esbuild";
import { beforeEach, test } from "node:test";

// data.ts and state.ts go into one bundle so stepLanes reads the same D and S
// the data helpers fill, as they do in the page.
const src = new URL("../src/", import.meta.url).pathname;
const bundle = await build({
  stdin: { contents: 'export * from "./data"; export * from "./state";', resolveDir: src, loader: "ts" },
  bundle: true, write: false, format: "esm", platform: "browser",
});

// state.ts sizes the board at import (util.ts split), which reads #app and
// the document width. A desktop width gives the side-by-side board.
globalThis.document = { querySelector: () => null, documentElement: { clientWidth: 1400 } };
const m = await import("data:text/javascript;base64," + Buffer.from(bundle.outputFiles[0].text).toString("base64"));

function issue(id, fields = {}) {
  return {
    id, title: `[${m.shortId(id)}] Issue ${id}`, status: "open", type: "task", priority: 2,
    parent: "", blocked_by: [], comment_count: 0, blocked: false, ready: true, closed_like: false,
    created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-02T00:00:00Z", closed_at: "",
    ...fields,
  };
}

// load keeps the objects it is given, so every snapshot is built fresh.
function snap(issues, version = 1) {
  return {
    version, issues,
    project: { name: "b9s", key: "b9s", read_only: false, all: false },
    actor: "tester", people: [], health: null,
  };
}

const loadIssues = (...issues) => m.load(snap(issues));

beforeEach(() => {
  loadIssues();
  m.S.board.group = "status";
  m.S.board.laneHeight.clear();
});

test("load reports every issue of a first snapshot as changed", () => {
  const changed = loadIssues(issue("bd-a"), issue("bd-b"));
  assert.deepEqual([...changed].sort(), ["bd-a", "bd-b"]);
  assert.equal(m.D.loaded, true);
  assert.equal(m.D.version, 1);
  assert.equal(m.D.actor, "tester");
});

test("load reports an unchanged issue as unchanged and a new one as changed", () => {
  loadIssues(issue("bd-a"));
  assert.deepEqual([...loadIssues(issue("bd-a"), issue("bd-new"))], ["bd-new"]);
});

for (const [what, fields] of [
  ["status", { status: "in_progress" }],
  ["comment count", { comment_count: 1 }],
  ["updated timestamp", { updated_at: "2026-01-03T00:00:00Z" }],
  ["blocked flag", { blocked: true }],
]) {
  test(`load reports a change of the ${what} alone`, () => {
    loadIssues(issue("bd-a"), issue("bd-b"));
    assert.deepEqual([...loadIssues(issue("bd-a", fields), issue("bd-b"))], ["bd-a"]);
  });
}

test("load strips the [short-id] prefix into t and keeps the title", () => {
  loadIssues(
    issue("bd-a", { title: "[a] Plain" }),
    issue("bd-b", { title: "[9va5.9]   Spaced out" }),
    issue("bd-c", { title: "No prefix [x] here" }),
    issue("bd-d", { title: "" }),
  );
  assert.equal(m.get("bd-a").t, "Plain");
  assert.equal(m.get("bd-a").title, "[a] Plain");
  assert.equal(m.get("bd-b").t, "Spaced out");
  assert.equal(m.get("bd-c").t, "No prefix [x] here");
  assert.equal(m.get("bd-d").t, "");
});

test("load parses the timestamps and reads a missing one as zero", () => {
  loadIssues(issue("bd-a", { closed_at: "2026-01-04T00:00:00Z" }), issue("bd-b"));
  const a = m.get("bd-a");
  assert.equal(a.crt, Date.parse("2026-01-01T00:00:00Z"));
  assert.equal(a.upd, Date.parse("2026-01-02T00:00:00Z"));
  assert.equal(a.cls, Date.parse("2026-01-04T00:00:00Z"));
  assert.equal(m.get("bd-b").cls, 0);
});

test("descendants and ancestors follow the parent chain", () => {
  loadIssues(issue("bd-e"), issue("bd-e.1", { parent: "bd-e" }), issue("bd-e.1.1", { parent: "bd-e.1" }),
    issue("bd-e.2", { parent: "bd-e" }), issue("bd-orphan", { parent: "bd-missing" }));
  assert.deepEqual(m.descendants("bd-e"), ["bd-e.1", "bd-e.1.1", "bd-e.2"]);
  assert.deepEqual(m.ancestors("bd-e.1.1"), ["bd-e.1", "bd-e"]);
  assert.deepEqual(m.ancestors("bd-e"), []);
  assert.deepEqual(m.ancestors("bd-orphan"), [], "a parent missing from the snapshot ends the chain");
});

test("descendants and ancestors terminate without duplicates on a parent cycle", { timeout: 2000 }, () => {
  loadIssues(issue("bd-x", { parent: "bd-z" }), issue("bd-y", { parent: "bd-x" }), issue("bd-z", { parent: "bd-y" }));
  const down = m.descendants("bd-x");
  assert.deepEqual([...down].sort(), ["bd-x", "bd-y", "bd-z"]);
  assert.equal(new Set(down).size, down.length);
  const up = m.ancestors("bd-x");
  assert.deepEqual(up, ["bd-z", "bd-y", "bd-x"]);
  assert.equal(new Set(up).size, up.length);
});

test("descendants and ancestors terminate on an issue that is its own parent", { timeout: 2000 }, () => {
  loadIssues(issue("bd-self", { parent: "bd-self" }));
  assert.deepEqual(m.descendants("bd-self"), ["bd-self"]);
  assert.deepEqual(m.ancestors("bd-self"), ["bd-self"]);
});

test("laneOf names the topmost epic above an issue", () => {
  loadIssues(
    issue("bd-top", { type: "epic" }),
    issue("bd-top.1", { type: "epic", parent: "bd-top" }),
    issue("bd-top.1.1", { type: "feature", parent: "bd-top.1" }),
    issue("bd-top.1.1.1", { parent: "bd-top.1.1" }),
  );
  assert.equal(m.laneOf(m.get("bd-top.1.1.1")), "bd-top");
  assert.equal(m.laneOf(m.get("bd-top.1")), "bd-top");
  assert.equal(m.laneOf(m.get("bd-top")), "bd-top", "an epic is its own lane");
});

test("laneOf returns null when no epic is above an issue", () => {
  loadIssues(issue("bd-f", { type: "feature" }), issue("bd-f.1", { parent: "bd-f" }), issue("bd-lone"));
  assert.equal(m.laneOf(m.get("bd-f.1")), null);
  assert.equal(m.laneOf(m.get("bd-lone")), null);
});

test("shortId drops the repository prefix up to the last hyphen of the base", () => {
  assert.equal(m.shortId("bd-foit.3"), "foit.3");
  assert.equal(m.shortId("b9s-abc"), "abc");
  assert.equal(m.shortId("agents-config-7ou.2"), "7ou.2");
  assert.equal(m.shortId("nohyphen"), "nohyphen");
  assert.equal(m.shortId("nohyphen.1"), "nohyphen.1");
  assert.equal(m.shortId("bd-x.sub-part"), "x.sub-part", "a hyphen after the first dot is part of the path");
});

test("progress counts closed-like children against all children", () => {
  loadIssues(
    issue("bd-p", { type: "epic" }),
    issue("bd-p.1", { parent: "bd-p", status: "closed", closed_like: true }),
    issue("bd-p.2", { parent: "bd-p", status: "done", closed_like: true }),
    issue("bd-p.3", { parent: "bd-p" }),
    issue("bd-leaf"),
  );
  assert.deepEqual(m.progress("bd-p"), { done: 2, all: 3 });
  assert.equal(m.progress("bd-leaf"), null);
});

test("eff shows closed-like, then deferred, then blocked, then the stored status", () => {
  const cases = [
    [{ status: "done", closed_like: true, blocked: true }, "closed"],
    [{ status: "deferred", blocked: true }, "deferred"],
    [{ status: "open", blocked: true }, "blocked"],
    [{ status: "in_progress" }, "in_progress"],
    [{ status: "review" }, "review"],
  ];
  for (const [fields, want] of cases) assert.equal(m.eff(issue("bd-e", fields)), want, JSON.stringify(fields));
});

test("stepLanes steps a status lane Compact, Open, Full and back to Compact", () => {
  const seen = [];
  for (let n = 0; n < 4; n++) { m.stepLanes(["bd-l"]); seen.push(m.laneHeight("bd-l")); }
  assert.deepEqual(seen, ["open", "full", "compact", "open"]);
});

for (const group of ["priority", "type"]) {
  test(`stepLanes steps a lane grouped by ${group} between Compact and Full`, () => {
    m.S.board.group = group;
    const seen = [];
    for (let n = 0; n < 3; n++) { m.stepLanes(["bd-l"]); seen.push(m.laneHeight("bd-l")); }
    assert.deepEqual(seen, ["full", "compact", "full"]);
  });
}

test("laneHeight reads Open as Compact once the board leaves the status grouping", () => {
  m.stepLanes(["bd-l"]);
  assert.equal(m.laneHeight("bd-l"), "open");
  m.S.board.group = "priority";
  assert.equal(m.laneHeight("bd-l"), "compact");
});

test("stepLanes moves lanes at one height together", () => {
  m.stepLanes(["bd-a", "bd-b"]);
  assert.deepEqual([m.laneHeight("bd-a"), m.laneHeight("bd-b")], ["open", "open"]);
});

test("stepLanes sends lanes at mixed heights back to Compact, then steps them as one", () => {
  m.stepLanes(["bd-a"]);
  m.stepLanes(["bd-a"]);
  m.stepLanes(["bd-b"]);
  assert.deepEqual([m.laneHeight("bd-a"), m.laneHeight("bd-b"), m.laneHeight("bd-c")], ["full", "open", "compact"]);
  m.stepLanes(["bd-a", "bd-b", "bd-c"]);
  assert.deepEqual([m.laneHeight("bd-a"), m.laneHeight("bd-b"), m.laneHeight("bd-c")], ["compact", "compact", "compact"]);
  m.stepLanes(["bd-a", "bd-b", "bd-c"]);
  assert.deepEqual([m.laneHeight("bd-a"), m.laneHeight("bd-b"), m.laneHeight("bd-c")], ["open", "open", "open"]);
});
