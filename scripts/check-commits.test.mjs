// Runs the check and the hook in a temporary repository.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { copyFileSync, mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";

const scripts = dirname(fileURLToPath(import.meta.url));
const check = join(scripts, "check-commits.mjs");
const hooks = join(scripts, "..", ".githooks").replaceAll("\\", "/");

// Leaves the user's Git configuration and an outer hook's variables out.
const env = Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith("GIT_")));
Object.assign(env, {
  GIT_CONFIG_GLOBAL: "/dev/null",
  GIT_CONFIG_NOSYSTEM: "1",
  GIT_AUTHOR_NAME: "Example",
  GIT_AUTHOR_EMAIL: "user@example.com",
  GIT_COMMITTER_NAME: "Example",
  GIT_COMMITTER_EMAIL: "user@example.com",
});

let root;
const run = (command, args) => spawnSync(command, args, { cwd: root, env, encoding: "utf8" });
const git = (...args) => run("git", args);
const commit = (subject) => git("commit", "-q", "--allow-empty", "-m", subject);
const refused = () => {
  const { stderr } = run(process.execPath, [check]);
  return [...stderr.matchAll(/^refused: \w{12}: (.*)$/gm)].map((match) => match[1]);
};

before(() => {
  root = mkdtempSync(join(tmpdir(), "dltree-commits-"));
  git("init", "-q", "-b", "main");
  commit("Subject from before the check");
  git("branch", "old");
  mkdirSync(join(root, "scripts"));
  copyFileSync(check, join(root, "scripts", "check-commits.mjs"));
  git("add", ".");
  commit("ci(commits): check the format");
});
after(() => rmSync(root, { recursive: true, force: true }));

test("checks only commits that hold the script, and ties merge to merge commits", () => {
  git("checkout", "-q", "old");
  commit("Older branch, older format");
  git("checkout", "-q", "main");
  git("merge", "-q", "--no-ff", "-m", "merge(old): integrate the older branch", "old");
  commit("feat(work-index): serve the sale date");
  assert.deepEqual(refused(), []);

  git("checkout", "-q", "-b", "side");
  commit("fix(mega): stop a hung client");
  git("checkout", "-q", "main");
  git("merge", "-q", "--no-ff", "-m", "fix(mega): integrate a fix", "side");
  for (const subject of ["Add a thing", "feat: no scope", "feature(ui): unknown", "feat(UI): case", "merge(ui): not one"]) {
    commit(subject);
  }
  assert.deepEqual(refused(), [
    "merge(ui): not one",
    "feat(UI): case",
    "feature(ui): unknown",
    "feat: no scope",
    "Add a thing",
    "fix(mega): integrate a fix",
  ]);
});

test("the hook refuses a message before the commit", () => {
  const hook = (subject) =>
    git("-c", `core.hooksPath=${hooks}`, "commit", "-q", "--allow-empty", "-m", subject).status === 0;
  assert.equal(hook("Add a thing"), false);
  assert.equal(hook("feat(ui): add a thing"), true);
  assert.equal(hook("fixup! feat(ui): add a thing"), true);
});
