// Refuses a commit subject that is not "<action>(<scope>): <description>".
// The format is described in docs/design/deployment.md#commit-format.
//
//   node scripts/check-commits.mjs [<git rev-list arguments>]
//       checks the commits (default HEAD) whose own tree holds this script, so
//       older commits, and branches cut before it, keep the subjects they have
//   node scripts/check-commits.mjs --message <file>
//       checks one message before it is committed (.githooks/commit-msg)
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";

const ACTIONS = ["feat", "fix", "refactor", "perf", "docs", "test", "ci", "chore", "revert", "merge"];
const SUBJECT = new RegExp(`^(${ACTIONS.join("|")})\\([a-z0-9][a-z0-9-]*\\): \\S`);
// git commit --fixup and --squash write these; a rebase folds them away.
const TO_FOLD = /^(fixup|squash|amend)! /;

const git = (args, input) => execFileSync("git", args, { input, encoding: "utf8", maxBuffer: Infinity });

/** The findings for the commits, as "<commit>: <subject>". */
function checkHistory(revisions) {
  if (git(["rev-parse", "--is-shallow-repository"]).trim() !== "false") {
    throw new Error("the history needs a full clone, and this one is shallow");
  }
  const commits = git(["log", "--no-show-signature", "--format=%H %P%x09%s", ...revisions]).split("\n").filter(Boolean);
  const names = commits.map((line) => `${line.slice(0, line.search(/\s/))}:scripts/check-commits.mjs`);
  const held = git(["cat-file", "--batch-check"], `${names.join("\n")}\n`).split("\n");
  const checked = commits.filter((_, i) => !held[i].endsWith(" missing"));
  const findings = checked.flatMap((line) => {
    const [ids, subject] = [line.slice(0, line.indexOf("\t")), line.slice(line.indexOf("\t") + 1)];
    const [commit, ...parents] = ids.trim().split(" ");
    const action = SUBJECT.exec(subject)?.[1];
    // A merge commit is "merge", and nothing else is.
    return action && (action === "merge") === parents.length > 1 ? [] : [`${commit.slice(0, 12)}: ${subject}`];
  });
  return { checked: `${checked.length} of ${commits.length} commits`, findings };
}

function checkMessage(file) {
  const subject = readFileSync(file, "utf8")
    .split(/\r?\n/)
    .find((line) => line.trim() && !line.startsWith("#"));
  const ok = subject === undefined || SUBJECT.test(subject) || TO_FOLD.test(subject);
  return { checked: "1 message", findings: ok ? [] : [subject] };
}

try {
  const args = process.argv.slice(2);
  const { checked, findings } =
    args[0] === "--message" ? checkMessage(args[1]) : checkHistory(args.length > 0 ? args : ["HEAD"]);
  if (findings.length > 0) {
    console.error(findings.map((finding) => `refused: ${finding}`).join("\n"));
    console.error(`Write "<action>(<scope>): <description>", for example "fix(downloads): keep the queue order".`);
    console.error(`The action is ${ACTIONS.join(", ")}; merge is for merge commits, and only for them.`);
    console.error("See docs/design/deployment.md#commit-format");
    process.exitCode = 1;
  } else {
    console.log(`commit check: ok (${checked})`);
  }
} catch (error) {
  console.error(`commit check failed: ${error.message}`);
  process.exitCode = 2;
}
