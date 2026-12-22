// Refuses real data in Git: workbooks, databases, credentials, MEGAcmd
// sessions, and MEGA links. The rules are described in
// docs/design/deployment.md#sensitive-data-check.
//
//   node scripts/check-sensitive.mjs
//       checks the index: what the next commit holds
//   node scripts/check-sensitive.mjs --history [<git rev-list arguments>]
//       checks every file version and message of the commits (default HEAD)
//
// Exits 1 on a finding. A finding names the file, the line, and the rule,
// never the matched text, because CI logs may be public.
import { execFileSync } from "node:child_process";

const RULES = {
  workbook: "a workbook, or a ZIP or OLE file that can be one",
  database: "a SQLite database, WAL, shared-memory, or journal file",
  "env-secret": "a .env file, or a DLTree password or token with a value",
  "mega-session": "a MEGAcmd session or its data files",
  "mega-link": "a MEGA link that is not a documented synthetic one",
};

const NAME_RULES = [
  ["workbook", /\.(xl[st][xmb]?|ods)(\.|$)/i],
  ["database", /\.(db3?|sqlite3?)([.-]|$)/i],
  ["env-secret", /(^|\/)(?!\.env\.example$)[^/]*\.env(\.[^/]*)?$/i],
  ["mega-session", /^config\/mega\/|(^|\/)\.megacmd\//i],
  ["mega-session", /(^|\/)(session|megacmd\.cfg|megacmdserver\.log[^/]*|megaclient_[^/]*)$/i],
];

// First bytes, so a renamed file is refused too.
const MAGIC = [
  ["workbook", "PK\x03\x04"], // xlsx, xlsm, xlsb, ods
  ["workbook", "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"], // xls, encrypted xlsx
  ["database", "SQLite format 3\0"],
  ["database", "\x37\x7f\x06\x82"], // WAL
  ["database", "\x37\x7f\x06\x83"], // WAL
  ["database", "\x18\xe2\x2d\0"], // shared memory
  ["database", "\xd9\xd5\x05\xf9\x20\xa1\x63\xd7"], // rollback journal
];

// Empty values, variables, and words that start with "example" are fine, and
// so is an empty default as in ${DLTREE_INDEX_TOKEN:-}.
const SECRET_VALUE = /\bDLTREE_(ADMIN_PASSWORD|INDEX_TOKEN)\s*[=:](?!-?[$}])\s*["']?(?!example)[^\s"'`#$<%\\]/;

// A session is 60 bytes in base64url: a 1, the key, and the session id. An
// older one has no leading 1, so it is recognized only as a whole file.
const SESSION = /(?<![\w+/=-])A[Q-Za-f][\w-]{78}(?![\w+/=-])/;
const SESSION_FILE = /^[^\w-]*[\w-]{79,}\s*$/;

const LINK =
  /mega\.(?:nz|co\.nz|io|app)\/(?:(?:embed\/?)?#?[a-z]*!|(?:file|folder|embed|collection|album|chat|filerequest)\/)([\w-][\w!#/-]*)/gi;
// Handle and key without a MEGA host in front.
const BARE_LINK = /(?<![\w-])([\w-]{8}[#!](?=[\w-]*[A-Z])(?:[\w-]{43}|[\w-]{22}))(?![\w-])/g;

// Handles and keys made up for tests and docs: one repeated character, or one
// of these words.
const PLACEHOLDERS = new Set(["HANDLE01", "KEYKEYKEYKEY", "FOLDER01", "FOLDERKEY123", "FILE0001"]);

function isSynthetic(link) {
  return link
    .split(/[^\w-]+/)
    .filter((part) => part && part !== "file" && part !== "folder")
    .every((part) => /^(.)\1*$/.test(part) || PLACEHOLDERS.has(part));
}

function hasRealLink(line) {
  const plain = line.replaceAll("\\/", "/").replace(/%2f/gi, "/").replaceAll("%23", "#").replaceAll("%21", "!");
  return [LINK, BARE_LINK].some((pattern) => [...plain.matchAll(pattern)].some((match) => !isSynthetic(match[1])));
}

function checkText(text) {
  return text.split("\n").flatMap((line, i) => {
    const rules = [];
    if (SECRET_VALUE.test(line)) rules.push("env-secret");
    if (SESSION.test(line)) rules.push("mega-session");
    if (hasRealLink(line)) rules.push("mega-link");
    return rules.map((rule) => ({ rule, line: i + 1 }));
  });
}

function checkContent(bytes) {
  const raw = bytes.toString("latin1");
  const magic = MAGIC.find(([, prefix]) => raw.startsWith(prefix));
  if (magic) return [{ rule: magic[0] }];
  // Without its NULs, UTF-16 text (a Windows PowerShell redirect) reads as ASCII.
  const text = raw.replaceAll("\0", "");
  if (SESSION_FILE.test(text)) return [{ rule: "mega-session" }];
  return checkText(text);
}

function git(args, input) {
  return execFileSync("git", args, {
    input,
    maxBuffer: Infinity,
    stdio: ["pipe", "pipe", "inherit"],
  });
}

const fields = (output) => output.toString("utf8").split("\0").filter(Boolean);

function indexFiles() {
  return fields(git(["ls-files", "--stage", "--full-name", "-z", "--", ":/"])).map((entry) => {
    const tab = entry.indexOf("\t");
    const [mode, blob] = entry.slice(0, tab).split(" ");
    return { mode, blob, path: entry.slice(tab + 1) };
  });
}

// Every file version, with the first commit that has it at that path.
function historyFiles(commits) {
  const options = ["--root", "-r", "-m", "--no-renames", "--no-abbrev", "--diff-filter=d"];
  const output = fields(git(["diff-tree", "--stdin", "--raw", "-z", ...options], commits));
  const files = new Map();
  let commit;
  for (let i = 0; i < output.length; i++) {
    if (!output[i].startsWith(":")) {
      commit = output[i].trim().slice(0, 12);
      continue;
    }
    const [, mode, , blob] = output[i].split(" ");
    const path = output[++i];
    const key = `${blob} ${path}`;
    if (!files.has(key)) files.set(key, { mode, blob, path, commit });
  }
  return [...files.values()];
}

function readBlobs(blobs) {
  const contents = new Map();
  if (blobs.length === 0) return contents;
  const output = git(["cat-file", "--batch"], `${blobs.join("\n")}\n`);
  let at = 0;
  for (const blob of blobs) {
    const start = output.indexOf("\n", at) + 1;
    const [, type, size] = output.toString("latin1", at, start - 1).split(" ");
    if (type !== "blob") throw new Error(`cannot read object ${blob}`);
    at = start + Number(size) + 1;
    contents.set(blob, output.subarray(start, at - 1));
  }
  return contents;
}

function checkFiles(files) {
  const byName = (file) => NAME_RULES.find(([, pattern]) => pattern.test(file.path));
  const toRead = files.filter((file) => !byName(file) && file.mode !== "160000");
  const results = new Map();
  for (const [blob, bytes] of readBlobs([...new Set(toRead.map((file) => file.blob))])) {
    results.set(blob, checkContent(bytes));
  }
  return files.flatMap((file) => {
    const name = byName(file);
    const found = name ? [{ rule: name[0] }] : (results.get(file.blob) ?? []);
    return found.map((finding) => ({ ...file, ...finding }));
  });
}

function checkMessages(revisions) {
  return fields(git(["log", "-z", "--no-show-signature", "--format=%H%n%B", ...revisions])).flatMap((entry) => {
    const end = entry.indexOf("\n");
    return checkText(entry.slice(end + 1)).map((finding) => ({
      ...finding,
      path: "(commit message)",
      commit: entry.slice(0, 12),
    }));
  });
}

function run(args) {
  if (args.length === 0) {
    const files = indexFiles();
    return { checked: `${files.length} files`, findings: checkFiles(files) };
  }
  if (args[0] !== "--history") throw new Error(`unknown argument ${args[0]}`);
  if (git(["rev-parse", "--is-shallow-repository"]).toString().trim() !== "false") {
    throw new Error("--history needs a full clone, and this one is shallow");
  }
  const revisions = args.length > 1 ? args.slice(1) : ["HEAD"];
  const commits = git(["rev-list", "--reverse", "--topo-order", ...revisions]);
  const files = historyFiles(commits);
  const count = commits.toString().split("\n").length - 1;
  return {
    checked: `${count} commits, ${files.length} file versions`,
    findings: [...checkFiles(files), ...checkMessages(revisions)],
  };
}

try {
  const { checked, findings } = run(process.argv.slice(2));
  for (const { path, line, commit, rule } of findings) {
    const file = path.replace(/\p{Cc}/gu, "?");
    const where = `${file}${line ? `:${line}` : ""}${commit ? ` in commit ${commit}` : ""}`;
    console.log(`refused: ${where}: ${rule} (${RULES[rule]})`);
  }
  if (findings.length > 0) {
    console.log("See docs/design/deployment.md#sensitive-data-check");
    process.exitCode = 1;
  } else {
    console.log(`sensitive-data check: ok (${checked})`);
  }
} catch (error) {
  console.error(`sensitive-data check failed: ${error.message}`);
  process.exitCode = 2;
}
