# Docs Agent Guide

The root [`AGENTS.md`](../AGENTS.md) invariants apply here.

## Rules

- Present tense; describe the current system, not the change history.
- The pages in `design/` are the contract between the backend and the
  frontend. Change a spec page in the same commit as the code that changes
  the shape it describes.
- If a spec is wrong or silent, choose the simplest reading, fix the spec page
  in the same branch, and say so in your report.
- A new design page gets a row in the [design index](design/README.md).
- Examples use synthetic data only: codes such as `RJ01000001`, URLs on
  `mega.example`, names such as "Example circle".
- Keep heading text stable; agent guides link to sections by anchor.

## Task Pages

[Tasks](design/tasks.md) and [Tasks v2](design/tasks-v2.md) split v1 and v2
into parallel tasks and say which paths each one owns. Read them only when you
hold one of those tasks.
