import { describe, expect, it } from "vitest";

import type { WorkLink, WorkListItem } from "@/lib/api";

import {
  addWorks,
  countedFiles,
  defaultFileSelection,
  emptySelection,
  keepSelectableFiles,
  matchingPages,
  pageSelection,
  refreshRows,
  removeCodes,
  requestSummary,
  selectedFileBytes,
  selectionLimit,
  toggleWork,
  togglePage,
  type Selection,
} from "./selection";

function work(index: number, extra: Partial<WorkListItem> = {}): WorkListItem {
  return {
    code: `RJ${String(1_000_000 + index).padStart(8, "0")}`,
    title: `Example title ${index}`,
    circle: "Example circle",
    voiceActors: [],
    workType: "Voice",
    saleDate: "2026-01-01",
    sizeBytes: 300,
    linkCount: 3,
    linkBytes: 300,
    par2LinkCount: 0,
    downloadedLinkCount: 0,
    downloadActive: false,
    deleted: false,
    updatedAt: "2026-01-01T00:00:00Z",
    ...extra,
  };
}

const page = (from: number, count: number) => Array.from({ length: count }, (_, index) => work(from + index));

describe("addWorks", () => {
  it("adds rows to what is selected already, up to the limit", () => {
    const some = addWorks(emptySelection, page(1, 100));
    expect(some).toMatchObject({ capped: false });
    const all = addWorks(some.selection, page(51, 450));
    expect(all.selection.size).toBe(500);
    expect(all.capped).toBe(false);
    const more = addWorks(some.selection, page(51, 451));
    expect(more.selection.size).toBe(500);
    expect(more.capped).toBe(true);
  });
});

describe("matchingPages", () => {
  it("covers every match, but no more than the selection holds", () => {
    expect(matchingPages(0)).toEqual([]);
    expect(matchingPages(200)).toEqual([1]);
    expect(matchingPages(201)).toEqual([1, 2]);
    expect(matchingPages(500)).toEqual([1, 2, 3]);
    expect(matchingPages(20_000)).toEqual([1, 2, 3]);
  });
});

describe("toggleWork", () => {
  it("adds and removes one work", () => {
    const added = toggleWork(emptySelection, work(1));
    expect([...added.selection.keys()]).toEqual(["RJ01000001"]);
    expect(toggleWork(added.selection, work(1)).selection.size).toBe(0);
  });

  it("refuses a work past the limit and says so", () => {
    let selection: Selection = emptySelection;
    for (const item of page(1, selectionLimit)) selection = toggleWork(selection, item).selection;
    expect(selection.size).toBe(500);
    const result = toggleWork(selection, work(9000));
    expect(result.capped).toBe(true);
    expect(result.selection).toBe(selection);
    // Removing still works at the limit.
    expect(toggleWork(selection, work(1)).selection.size).toBe(499);
  });
});

describe("togglePage", () => {
  it("selects the whole page, then clears it", () => {
    const items = page(1, 25);
    const selected = togglePage(emptySelection, items);
    expect(selected.selection.size).toBe(25);
    expect(pageSelection(selected.selection, items)).toBe("all");
    const cleared = togglePage(selected.selection, items);
    expect(cleared.selection.size).toBe(0);
  });

  it("fills a partly selected page and keeps other pages' works", () => {
    const first = page(1, 25);
    const second = page(26, 25);
    let selection = togglePage(emptySelection, first).selection;
    selection = toggleWork(selection, second[3]).selection;
    expect(pageSelection(selection, second)).toBe("some");
    selection = togglePage(selection, second).selection;
    expect(selection.size).toBe(50);
    selection = togglePage(selection, second).selection;
    expect(selection.size).toBe(25);
    expect(pageSelection(selection, first)).toBe("all");
    expect(pageSelection(selection, second)).toBe("none");
  });

  it("stops at the limit", () => {
    const selection = togglePage(emptySelection, page(1, 450)).selection;
    const result = togglePage(selection, page(1000, 100));
    expect(result.capped).toBe(true);
    expect(result.selection.size).toBe(selectionLimit);
    expect(result.selection.has("RJ01001049")).toBe(true);
    expect(result.selection.has("RJ01001050")).toBe(false);
  });
});

describe("removeCodes", () => {
  it("drops the works a request queued and keeps the skipped ones", () => {
    const selection = togglePage(emptySelection, page(1, 4)).selection;
    const next = removeCodes(selection, ["RJ01000001", "RJ01000003", "RJ09999999"]);
    expect([...next.keys()]).toEqual(["RJ01000002", "RJ01000004"]);
    expect(selection.size).toBe(4);
  });
});

describe("refreshRows", () => {
  it("swaps in fresher rows and keeps the same map when nothing changed", () => {
    const items = page(1, 2);
    const selection = togglePage(emptySelection, items).selection;
    expect(refreshRows(selection, items)).toBe(selection);
    const fresher = work(1, { downloadedLinkCount: 3 });
    const next = refreshRows(selection, [fresher, work(99)]);
    expect(next.get("RJ01000001")?.downloadedLinkCount).toBe(3);
    expect(next.has("RJ01000099")).toBe(false);
  });
});

describe("requestSummary", () => {
  it("counts what is still to download", () => {
    const summary = requestSummary([
      work(1),
      work(2, { downloadedLinkCount: 3 }),
      work(3, { linkCount: 0, linkBytes: 0 }),
      work(4, { linkCount: 2, linkBytes: 1000 }),
    ]);
    expect(summary).toEqual({ works: 2, files: 5, bytes: 1300, estimated: false });
  });

  it("estimates a partly downloaded work by its file count", () => {
    expect(requestSummary([work(1, { downloadedLinkCount: 1 })])).toEqual({
      works: 1,
      files: 2,
      bytes: 200,
      estimated: true,
    });
  });

  it("leaves out .par2 files, estimating the size without them", () => {
    expect(requestSummary([work(1, { linkCount: 4, linkBytes: 400, par2LinkCount: 1 })])).toEqual({
      works: 1,
      files: 3,
      bytes: 300,
      estimated: true,
    });
    // Every other file downloaded, or nothing but .par2 files: nothing to do.
    expect(
      requestSummary([
        work(1, { linkCount: 4, par2LinkCount: 1, downloadedLinkCount: 3 }),
        work(2, { linkCount: 1, par2LinkCount: 1 }),
      ]),
    ).toEqual({ works: 0, files: 0, bytes: 0, estimated: false });
  });
});

describe("countedFiles", () => {
  it("counts the links that are not .par2 files", () => {
    expect(countedFiles(work(1, { linkCount: 4, par2LinkCount: 1 }))).toBe(3);
    expect(countedFiles(work(1, { linkCount: 0 }))).toBe(0);
  });
});

function link(id: number, extra: Partial<WorkLink> = {}): WorkLink {
  return {
    id,
    group: "C",
    order: id,
    fileName: `RJ01000001.part${id}.zip`,
    sizeBytes: 100 * id,
    url: `https://mega.example/file/${id}#k`,
    par2: false,
    downloadedAt: null,
    activeDownload: null,
    ...extra,
  };
}

describe("drawer file selection", () => {
  const links = [
    link(1),
    link(2, { downloadedAt: "2026-01-02T00:00:00Z" }),
    link(3, { activeDownload: { downloadId: 7, itemId: 21, status: "running", doneBytes: 10 } }),
    link(4, { activeDownload: { downloadId: 7, itemId: 22, status: "queued", doneBytes: 0 } }),
    link(5),
    link(6, { fileName: "RJ01000001.vol00+01.par2", par2: true }),
  ];

  it("checks files not yet downloaded, not in the queue, and not .par2 files", () => {
    expect([...defaultFileSelection(links)]).toEqual([1, 5]);
    expect(defaultFileSelection([]).size).toBe(0);
  });

  it("drops files that joined the queue or went away, and keeps a checked .par2 file", () => {
    const kept = keepSelectableFiles(new Set([1, 2, 3, 6, 9]), links);
    expect([...kept]).toEqual([1, 2, 6]);
  });

  it("sums the checked files' sizes", () => {
    expect(selectedFileBytes(links, new Set([1, 5]))).toBe(600);
    expect(selectedFileBytes([link(1, { sizeBytes: null })], new Set([1]))).toBe(0);
  });
});
