import { describe, expect, it } from "vitest";

import type { ImportStats } from "@/lib/api";

import { attentionItems, type AttentionSources } from "./attention";

const stats: ImportStats = {
  totalRows: 10,
  inserted: 0,
  updated: 0,
  unchanged: 10,
  restored: 0,
  removed: 0,
  linkSetsChanged: 0,
  errors: 0,
  indexChanged: 0,
};
const queue = { available: true, message: null, paused: false, pauseReason: null };
const completed = { id: 5, status: "completed", errorCode: null, message: null, stats } as const;
const calm: AttentionSources = { queue, mega: { message: null }, lastImport: completed, failedDownloads: 0 };
const kinds = (change: Partial<AttentionSources>) => attentionItems({ ...calm, ...change }).map((item) => item.kind);

describe("attentionItems", () => {
  it("lists nothing when all is well, or nothing has answered yet", () => {
    expect(attentionItems(calm)).toEqual([]);
    expect(attentionItems({ queue: null, mega: null, lastImport: null, failedDownloads: null })).toEqual([]);
    expect(
      attentionItems({ queue: undefined, mega: undefined, lastImport: undefined, failedDownloads: undefined }),
    ).toEqual([]);
  });

  it("lists automatic pauses, not a pause by hand", () => {
    expect(attentionItems({ ...calm, queue: { ...queue, paused: true, pauseReason: "mega_quota" } })).toEqual([
      { kind: "queue_paused", reason: "mega_quota" },
    ]);
    expect(kinds({ queue: { ...queue, paused: true, pauseReason: "manual" } })).toEqual([]);
  });

  it("lists unavailable downloads instead of their pause", () => {
    const down = { available: false, message: "Example reason.", paused: true, pauseReason: "disk_space" } as const;
    expect(attentionItems({ ...calm, queue: down })).toEqual([
      { kind: "downloads_unavailable", message: "Example reason." },
    ]);
  });

  it("lists a MEGAcmd problem once", () => {
    const mega = { message: "MEGAcmd is not installed." };
    expect(kinds({ mega })).toEqual(["mega_problem"]);
    expect(kinds({ mega, queue: { ...queue, paused: true, pauseReason: "mega_unavailable" } })).toEqual([
      "queue_paused",
    ]);
  });

  it("lists a failed import, and the row errors only of a finished one", () => {
    const errors = { ...stats, errors: 3 };
    expect(
      attentionItems({
        ...calm,
        lastImport: { ...completed, status: "failed", errorCode: "large_removal", stats: errors },
      }),
    ).toEqual([{ kind: "import_failed", importId: 5, errorCode: "large_removal", message: null }]);
    expect(attentionItems({ ...calm, lastImport: { ...completed, stats: errors } })).toEqual([
      { kind: "import_errors", importId: 5, count: 3 },
    ]);
    expect(kinds({ lastImport: { ...completed, status: "running", stats: errors } })).toEqual([]);
  });

  it("puts what stops downloads before what failed, and row errors last", () => {
    expect(
      kinds({
        queue: { ...queue, paused: true, pauseReason: "disk_space" },
        mega: { message: "Example problem." },
        lastImport: { ...completed, stats: { ...stats, errors: 1 } },
        failedDownloads: 2,
      }),
    ).toEqual(["queue_paused", "mega_problem", "downloads_failed", "import_errors"]);
  });
});
