# Docs Agent Guide

These rules cover every Markdown file, the agent guides included. The root
[`AGENTS.md`](../AGENTS.md) invariants apply here.

## Rules

- Present tense; describe the current system, not how it got there. No
  "previously", "used to", or "was added", and no plans or TODOs. A fact about
  other software names the version it was seen in.
- When behavior changes, rewrite the section as if it had always been so, and
  remove every statement the change contradicts, in `README.md` too.
- State each rule or fact in one place and link to it. A guide names a rule
  and where it is enforced; the design page gives the reason.
- The only history is the release notes in `history/`, one `<tag>.md` per
  [release](design/deployment.md#releases).
- If a spec is wrong or silent, choose the simplest reading, fix the spec page
  in the same branch, and say so in your report.
- A new design page gets a row in the [design index](design/README.md).
- Guides and code comments link to sections by anchor. When a heading must
  change, `make docs-check` lists the links to change with it.
