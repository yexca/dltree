// Runs the check in a temporary repository.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const check = join(dirname(fileURLToPath(import.meta.url)), "check-doc-links.mjs");

function run(t, files) {
  const root = mkdtempSync(join(tmpdir(), "dltree-doc-links-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  spawnSync("git", ["init", "-q"], { cwd: root });
  for (const [path, content] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), content);
  }
  const { status, stdout, stderr } = spawnSync(process.execPath, [check, root], { encoding: "utf8" });
  return { status, stdout, findings: stderr.split("\n").filter((line) => /^\S+:\d+: /.test(line)) };
}

const page = [
  "# Example Page",
  "## `POST /api/mega/login`",
  "## Re-Runs & Retries",
  "## Same",
  "## Same",
  "```bash",
  "# Not A Heading",
  "```",
].join("\n");

test("accepts links to files, headings, and other sites", (t) => {
  const { status, stdout } = run(t, {
    "docs/design/page.md": page,
    "AGENTS.md": [
      "[page](docs/design/page.md) [login](docs/design/page.md#post-apimegalogin)",
      "[retries](docs/design/page.md#re-runs--retries) [`second`](docs/design/page.md#same-1)",
      "[folder](docs/design) [site](https://dltree.example/a.md#b) `[code](gone.md)`",
      "## Here",
      "[here](#here)",
      "```",
      "[fenced](gone.md)",
      "```",
    ].join("\n"),
    "backend/a.go": "// docs/design/page.md#same describes it; docs/history/$TAG.md is a pattern.\n",
  });
  assert.equal(status, 0);
  assert.match(stdout, /^Checked 7 links/);
});

test("refuses missing files and headings, in Markdown and in code", (t) => {
  const { status, findings } = run(t, {
    "docs/design/page.md": `${page}\n\n[up](../../AGENTS.md#gone) [self](#not-a-heading)\n`,
    "AGENTS.md": "[gone](docs/gone.md)\n",
    "backend/a.go": "package a\n\n// See docs/design/page.md#gone and docs/design/gone.md.\n",
  });
  assert.equal(status, 1);
  assert.deepEqual(findings, [
    "AGENTS.md:1: docs/gone.md: no such file",
    "backend/a.go:3: docs/design/page.md#gone: no such heading",
    "backend/a.go:3: docs/design/gone.md: no such file",
    "docs/design/page.md:10: ../../AGENTS.md#gone: no such heading",
    "docs/design/page.md:10: #not-a-heading: no such heading",
  ]);
});
