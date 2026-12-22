// Runs the check and the hook in a temporary repository. Values that must be
// refused are generated here, so that this file passes the check itself.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";

const scripts = dirname(fileURLToPath(import.meta.url));
const check = join(scripts, "check-sensitive.mjs");
const hooks = join(scripts, "..", ".githooks").replaceAll("\\", "/");

const random = (seed, length) => createHash("sha512").update(seed).digest("base64url").slice(0, length);
const handle = random("handle", 8);
const key = random("key", 43);
const folderKey = random("folder", 22);
const session = `AS${random("session", 78)}`;
const oldSession = `x${random("old session", 78)}`;
const password = random("password", 12);
const secrets = [handle, key, folderKey, session, oldSession, password];

const mega = "https://mega.nz";
const bytes = (text) => Buffer.from(text, "latin1");
const utf16 = (text) => Buffer.from(`\ufeff${text}`, "utf16le");

// path: [content, the findings expected as "line rule", or "rule" for the file]
const refused = {
  // workbook
  "books/list.xlsx": ["", "workbook"],
  "books/list.XLSM.bak": ["", "workbook"],
  "books/list.xls": ["", "workbook"],
  "books/list.ods": ["", "workbook"],
  "books/renamed.txt": [bytes("PK\x03\x04rest"), "workbook"],
  "books/encrypted": [bytes("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1rest"), "workbook"],
  // database
  "data/dltree.db": ["", "database"],
  "data/dltree.db-wal": ["", "database"],
  "data/dltree.db-shm": ["", "database"],
  "data/old.sqlite3": ["", "database"],
  "data/old.sqlite3.bak": ["", "database"],
  "data/renamed-db.txt": [bytes("SQLite format 3\0rest"), "database"],
  "data/renamed-wal.txt": [bytes("\x37\x7f\x06\x82rest"), "database"],
  "data/renamed-shm.txt": [bytes("\x18\xe2\x2d\0rest"), "database"],
  "data/renamed-journal.txt": [bytes("\xd9\xd5\x05\xf9\x20\xa1\x63\xd7rest"), "database"],
  // env-secret
  ".env": ["", "env-secret"],
  "deploy/.env.local": ["", "env-secret"],
  "deploy/prod.env": ["", "env-secret"],
  "deploy/.env.example": [`# A comment\nDLTREE_ADMIN_PASSWORD=${password}\n`, "2 env-secret"],
  "deploy/compose.yml": [`DLTREE_INDEX_TOKEN: "${password}"\n`, "1 env-secret"],
  "deploy/default.yml": [`X: \${DLTREE_INDEX_TOKEN:-${password}}\n`, "1 env-secret"],
  // mega-session
  "home/.megaCmd/syncs": ["", "mega-session"],
  "config/mega/anything": ["", "mega-session"],
  "home/session": ["", "mega-session"],
  "home/megacmdserver.log.1": ["", "mega-session"],
  "home/renamed-session.txt": [`${session}\n`, "mega-session"],
  "home/renamed-old-session.txt": [oldSession, "mega-session"],
  "home/pasted.md": [`Notes\n\nYour session is: ${session}\n`, "3 mega-session"],
  // mega-link
  "links/file.md": [`one\n${mega}/file/${handle}#${key}\n`, "2 mega-link"],
  "links/folder.md": [`${mega}/folder/${handle}#${folderKey}/file/${handle}\n`, "1 mega-link"],
  "links/old.md": [`${mega}/#!${handle}!${key}\n`, "1 mega-link"],
  "links/old-folder.md": [`${mega}/#F!${handle}!${folderKey}\n`, "1 mega-link"],
  "links/old-host.md": [`mega.co.nz/#!${handle}\n`, "1 mega-link"],
  "links/real-key.md": [`${mega}/file/AAAAAAAA#${key}\n`, "1 mega-link"],
  "links/no-host.md": [`${handle}#${key} and ${handle}!${folderKey}\n`, "1 mega-link"],
  "links/other-host.md": [`https://mega.example/file/${handle}#${key}\n`, "1 mega-link"],
  "links/escaped.json": [`{"u":"https:\\/\\/mega.nz\\/file\\/${handle}"}\n`, "1 mega-link"],
  "links/encoded.txt": [`?u=https%3A%2F%2Fmega.nz%2Ffile%2F${handle}%23${key}\n`, "1 mega-link"],
  "links/utf16.txt": [utf16(`a\r\n${mega}/file/${handle}#${key}\r\n`), "2 mega-link"],
};

const accepted = {
  // workbook
  "src/xlsx.go": 'zipMagic = []byte("PK\\x03\\x04") // example-workbook.xlsx\n',
  // database
  "src/db.ts": 'const magic = "SQLite format 3\\x00"; // dltree.db\n',
  "src/schema.sql": "CREATE TABLE works (id INTEGER PRIMARY KEY);\n",
  // env-secret
  ".env.example": "DLTREE_ADMIN_PASSWORD=\nDLTREE_INDEX_TOKEN=\n",
  "docker-compose.yml": "DLTREE_ADMIN_PASSWORD: ${DLTREE_ADMIN_PASSWORD:-}\n",
  "docs/env.md": "Set `DLTREE_INDEX_TOKEN=` or DLTREE_ADMIN_PASSWORD=example-password.\n",
  // mega-session
  "src/session.ts": "export const session = null;\n",
  "docs/hashes.txt": `${createHash("sha512").update("").digest("hex")}\nh1:${random("sum", 43)}=\n`,
  // mega-link
  "docs/links.md": [
    `${mega}/file/AAAAAAAA#${"B".repeat(43)}`,
    `${mega}/folder/FOLDER01#FOLDERKEY123/file/FILE0001`,
    `${mega}/#!HANDLE01!KEYKEYKEYKEY`,
    `${mega}/#F!FOLDER01!FOLDERKEY123!FILE0001`,
    `${mega}/file/<8>#<43>`,
    `${mega}/linux/repo/Debian_12/Release.key`,
    "https://mega.example/file/size-3000000-quota#keykeykey",
    "settings#two-words-and-an-anchor",
  ].join("\n"),
};

const repo = mkdtempSync(join(tmpdir(), "check-sensitive-"));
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

function run(command, args) {
  const { status, stdout, stderr, error } = spawnSync(command, args, {
    cwd: repo,
    env,
    encoding: "utf8",
  });
  if (error) throw error;
  return { status, output: stdout + stderr };
}

function git(...args) {
  const result = run("git", args);
  assert.equal(result.status, 0, result.output);
  return result.output.trim();
}

function write(files) {
  for (const [path, content] of Object.entries(files)) {
    mkdirSync(dirname(join(repo, path)), { recursive: true });
    writeFileSync(join(repo, path), content);
  }
  git("add", "--force", "--", ...Object.keys(files));
}

function assertNoSecrets(output) {
  for (const secret of secrets) assert.ok(!output.includes(secret), "the output holds a secret");
}

const runCheck = (...args) => {
  const result = run(process.execPath, [check, ...args]);
  assertNoSecrets(result.output);
  return result;
};

// "refused: path:2 in commit abc: rule (...)" becomes "path:2 in commit abc: rule".
const findings = (output) =>
  output
    .split("\n")
    .filter((line) => line.startsWith("refused: "))
    .map((line) => line.replace(/^refused: (.*: [a-z-]+) \(.*$/, "$1"))
    .sort();

const expected = Object.entries(refused)
  .map(([path, [, finding]]) => {
    const [rule, line] = finding.split(" ").reverse();
    return `${path}${line ? `:${line}` : ""}: ${rule}`;
  })
  .sort();

const unstage = () => git("rm", "-r", "-q", "-f", "--ignore-unmatch", ".");

before(() => {
  git("init", "-q");
  git("commit", "-q", "--allow-empty", "-m", "Start");
});
after(() => rmSync(repo, { recursive: true, force: true }));

test("accepts synthetic data and code that names the refused types", () => {
  write(accepted);
  const { status, output } = runCheck();
  assert.deepEqual([status, findings(output)], [0, []], output);
  unstage();
});

test("refuses real data by name and by content, without printing it", () => {
  write(Object.fromEntries(Object.entries(refused).map(([path, [content]]) => [path, content])));
  const { status, output } = runCheck();
  assert.deepEqual(findings(output), expected);
  assert.equal(status, 1);
  unstage();
});

test("the hook refuses a commit with real data and lets others through", () => {
  const commit = () => run("git", ["-c", `core.hooksPath=${hooks}`, "commit", "-m", "test(example): add notes"]);
  write({ "notes.txt": bytes("PK\x03\x04rest") });
  const bad = commit();
  assert.notEqual(bad.status, 0);
  assert.deepEqual(findings(bad.output), ["notes.txt: workbook"]);
  write({ "notes.txt": "Example\n" });
  const good = commit();
  assert.equal(good.status, 0, good.output);
});

test("--history finds deleted files, merged branches, and messages", () => {
  const main = git("branch", "--show-current");
  git("switch", "-q", "-c", "side");
  write({ "side.txt": `${mega}/file/${handle}#${key}\n`, "docs/note.md": "Example\n" });
  git("commit", "-q", "-m", "Add");
  const added = git("rev-parse", "HEAD").slice(0, 12);
  git("rm", "-q", "side.txt");
  git("commit", "-q", "-m", `Remove ${mega}/#!${handle}!${key}`);
  const removed = git("rev-parse", "HEAD").slice(0, 12);
  git("switch", "-q", main);
  git("commit", "-q", "--allow-empty", "-m", "Other");
  git("merge", "-q", "--no-ff", "--no-commit", "side");
  write({ "merge.db": "" });
  git("commit", "-q", "-m", "Merge");
  const merge = git("rev-parse", "HEAD").slice(0, 12);

  assert.deepEqual(findings(runCheck().output), ["merge.db: database"]);
  const { status, output } = runCheck("--history");
  assert.deepEqual(findings(output), [
    `(commit message):1 in commit ${removed}: mega-link`,
    `merge.db in commit ${merge}: database`,
    `side.txt:1 in commit ${added}: mega-link`,
  ]);
  assert.equal(status, 1);
  assert.equal(runCheck("--history", `${main}~1`).status, 0);
});

test("fails instead of passing when it cannot check", () => {
  assert.equal(runCheck("--unknown").status, 2);
  assert.equal(runCheck("--history", "no-such-branch").status, 2);
  writeFileSync(join(repo, ".git", "shallow"), `${git("rev-parse", "HEAD")}\n`);
  assert.equal(runCheck("--history").status, 2);
});
