// Refuses a broken link in the docs. The agent guides send a reader to one
// section by its anchor, so a renamed heading breaks them without a sign.
//
//   node scripts/check-doc-links.mjs [<repository root>]
//
// Checks, in every file Git tracks or would track:
//   - relative links in Markdown: the file exists, and so does the heading
//   - paths such as docs/design/downloads.md#restart in any other text file,
//     but not in the tests of these scripts, whose paths are made up
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, posix, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(process.argv[2] ?? join(dirname(fileURLToPath(import.meta.url)), ".."));

const files = execFileSync("git", ["ls-files", "-z", "--cached", "--others", "--exclude-standard"], {
  cwd: root,
  encoding: "utf8",
})
  .split("\0")
  .filter((file) => file && !file.endsWith(".test.mjs") && existsSync(join(root, file)));

const LINK = /\]\(\s*<?([^)\s>]+)/g;
// From the repository root, as code comments write them. A path with a
// variable in it, such as docs/history/$TAG.md, does not match.
const CODE_PATH = /(?<![\w./-])((?:docs\/[\w./-]+|(?:backend\/|frontend\/|docs\/)?AGENTS|README)\.md)(?:#([\w-]+))?/g;

/** The lines of a Markdown file, with those inside code fences blanked. */
function proseLines(text) {
  let fence = "";
  return text.split(/\r?\n/).map((line) => {
    const marker = /^\s*(`{3,}|~{3,})/.exec(line)?.[1];
    if (fence) {
      if (marker?.startsWith(fence)) fence = "";
      return "";
    }
    if (marker) fence = marker;
    return marker ? "" : line;
  });
}

/** The anchors GitHub gives the headings of a Markdown file. */
function anchorsOf(text) {
  const seen = new Map();
  const anchors = new Set();
  for (const line of proseLines(text)) {
    const heading = /^#{1,6}\s+(.*?)\s*#*$/.exec(line)?.[1];
    if (heading === undefined) continue;
    const slug = heading
      .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
      .toLowerCase()
      .replace(/[^\p{L}\p{N}\p{M}\s_-]/gu, "")
      .replace(/\s/g, "-");
    const count = seen.get(slug) ?? 0;
    seen.set(slug, count + 1);
    anchors.add(count ? `${slug}-${count}` : slug);
  }
  return anchors;
}

const anchorCache = new Map();

/** What is wrong with a link to `path` (from the root) and `anchor`, or null. */
function problem(path, anchor) {
  if (!existsSync(join(root, path))) return "no such file";
  if (!anchor || !path.endsWith(".md")) return null;
  if (!anchorCache.has(path)) anchorCache.set(path, anchorsOf(readFileSync(join(root, path), "utf8")));
  return anchorCache.get(path).has(anchor) ? null : "no such heading";
}

const findings = [];
let checked = 0;
for (const file of files) {
  const bytes = readFileSync(join(root, file));
  if (bytes.includes(0)) continue;
  const text = bytes.toString("utf8");
  const markdown = file.endsWith(".md");
  const lines = markdown ? proseLines(text) : text.split(/\r?\n/);
  lines.forEach((line, i) => {
    const targets = markdown
      ? [...line.replace(/`[^`]*`(?!\])/g, "").matchAll(LINK)]
          .map((match) => match[1])
          .filter((target) => !/^(?:[a-z][a-z0-9+.-]*:|\/\/)/i.test(target))
          .map((target) => {
            const [path, anchor] = target.split("#");
            return [target, path ? posix.join(posix.dirname(file), decodeURI(path)) : file, anchor];
          })
      : [...line.matchAll(CODE_PATH)].map((match) => [match[0], match[1], match[2]]);
    for (const [target, path, anchor] of targets) {
      checked++;
      const reason = problem(path, anchor);
      if (reason) findings.push(`${file}:${i + 1}: ${target}: ${reason}`);
    }
  });
}

if (findings.length > 0) {
  console.error(findings.join("\n"));
  console.error(`${findings.length} broken. Point the link at the new place, or restore the heading's text.`);
  process.exit(1);
}
console.log(`Checked ${checked} links to files and headings.`);
