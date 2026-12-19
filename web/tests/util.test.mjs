import assert from "node:assert/strict";
import { build } from "esbuild";
import { afterEach, mock, test } from "node:test";

const bundle = await build({
  entryPoints: [new URL("../src/util.ts", import.meta.url).pathname],
  bundle: true, write: false, format: "esm", platform: "browser",
});
const { age, md, sizeClassOf } = await import("data:text/javascript;base64," + Buffer.from(bundle.outputFiles[0].text).toString("base64"));

afterEach(() => mock.restoreAll());

test("inline code keeps bold and link syntax literal", { timeout: 5000 }, () => {
  assert.equal(md("`**x**` and **y**"), "<p><code>**x**</code> and <b>y</b></p>");
  assert.equal(md("`[a](b)` and [c](d)"), "<p><code>[a](b)</code> and <u>c</u></p>");
});

test("inline code may sit inside bold and link text", { timeout: 5000 }, () => {
  assert.equal(md("**see `a` here**"), "<p><b>see <code>a</code> here</b></p>");
  assert.equal(md("[run `x`](y)"), "<p><u>run <code>x</code></u></p>");
});

test("text that looks like a placeholder survives inline code", { timeout: 5000 }, () => {
  const lookalike = "\uE000" + "0" + "\uE000";
  assert.equal(md(`${lookalike} \`c\``), `<p>${lookalike} <code>c</code></p>`);
});

test("issue text cannot inject markup", { timeout: 5000 }, () => {
  assert.equal(md("<script>alert(1)</script>"), "<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>");
  assert.equal(md("`<script>`"), "<p><code>&lt;script&gt;</code></p>");
  assert.equal(md("```\n<script>\n```"), "<pre><code>&lt;script&gt;</code></pre>");
});

test("a mermaid fence renders into the diagram host", { timeout: 5000 }, () => {
  assert.equal(md("```mermaid\ngraph TB\n  a-->b\n```"),
    '<div class="mermaid-diagram"><pre><code>graph TB\n  a--&gt;b</code></pre></div>');
});

test("a line after a list item continues that item", { timeout: 5000 }, () => {
  assert.equal(md("- one\n  more\n- two"), "<ul><li>one more</li><li>two</li></ul>");
  assert.equal(md("1. one\nmore\n\nafter"), "<ol><li>one more</li></ol><p>after</p>");
});

test("an unclosed fence keeps the rest as code", { timeout: 5000 }, () => {
  assert.equal(md("before\n```\n**x**\n- y"), "<p>before</p><pre><code>**x**\n- y</code></pre>");
});

test("age turns over from seconds to minutes at 60s", { timeout: 5000 }, () => {
  mock.method(Date, "now", () => 1_000_000);
  assert.equal(age(1_000_000 - 59_000), "59s");
  assert.equal(age(1_000_000 - 60_000), "1m");
});

test("sizeClassOf starts each class at its breakpoint", { timeout: 5000 }, () => {
  assert.deepEqual([767, 768, 1279, 1280, 2559, 2560].map(sizeClassOf),
    ["phone", "tablet", "tablet", "desktop", "desktop", "wide"]);
});
