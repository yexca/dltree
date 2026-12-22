import type { WorkLink, WorkListItem } from "@/lib/api";

// The Works selection: codes kept in memory across pages and filters (never
// in the URL), each with the row it was selected from so the request dialog
// can count files and sizes without another call.

export const selectionLimit = 500;

export type Selection = ReadonlyMap<string, WorkListItem>;

export const emptySelection: Selection = new Map();

/** The selection after a change, and whether the limit kept some works out. */
export type SelectionChange = { selection: Selection; capped: boolean };

export function toggleWork(selection: Selection, item: WorkListItem): SelectionChange {
  const next = new Map(selection);
  if (next.has(item.code)) {
    next.delete(item.code);
    return { selection: next, capped: false };
  }
  if (next.size >= selectionLimit) return { selection, capped: true };
  next.set(item.code, item);
  return { selection: next, capped: false };
}

/** Adds rows to the selection, in order, up to the limit. */
export function addWorks(selection: Selection, items: Iterable<WorkListItem>): SelectionChange {
  const next = new Map(selection);
  for (const item of items) {
    if (next.has(item.code)) continue;
    if (next.size >= selectionLimit) return { selection: next, capped: true };
    next.set(item.code, item);
  }
  return { selection: next, capped: false };
}

/** The server's largest page, to read every matching work in few requests. */
export const matchingPageSize = 200;

/** The pages to read to select the `total` works that match, up to the limit. */
export function matchingPages(total: number): number[] {
  const count = Math.ceil(Math.min(total, selectionLimit) / matchingPageSize);
  return Array.from({ length: count }, (_, index) => index + 1);
}

export type PageSelection = "none" | "some" | "all";

export function pageSelection(selection: Selection, items: readonly WorkListItem[]): PageSelection {
  const count = items.filter((item) => selection.has(item.code)).length;
  if (count === 0) return "none";
  return count === items.length ? "all" : "some";
}

/**
 * The header checkbox: when every row of the page is selected it clears the
 * page; otherwise it adds the page's other rows, in order, up to the limit.
 */
export function togglePage(selection: Selection, items: readonly WorkListItem[]): SelectionChange {
  if (items.length > 0 && pageSelection(selection, items) === "all")
    return {
      selection: removeCodes(
        selection,
        items.map((item) => item.code),
      ),
      capped: false,
    };
  return addWorks(selection, items);
}

/** Drops codes from the selection: the works a request queued leave it. */
export function removeCodes(selection: Selection, codes: Iterable<string>): Selection {
  const next = new Map(selection);
  for (const code of codes) next.delete(code);
  return next;
}

/** Replaces stored rows with fresher ones from the page on screen. */
export function refreshRows(selection: Selection, items: readonly WorkListItem[]): Selection {
  let next: Map<string, WorkListItem> | null = null;
  for (const item of items) {
    if (selection.has(item.code) && selection.get(item.code) !== item) {
      next ??= new Map(selection);
      next.set(item.code, item);
    }
  }
  return next ?? selection;
}

export type RequestSummary = {
  /** Selected works with files not yet downloaded. */
  works: number;
  files: number;
  bytes: number;
  /** True when a partly downloaded work's size was estimated from its file count. */
  estimated: boolean;
};

/**
 * The files that count toward a work's download state: its links that are
 * not .par2 files. `downloadedLinkCount` counts the downloaded ones.
 */
export function countedFiles(work: Pick<WorkListItem, "linkCount" | "par2LinkCount">): number {
  return work.linkCount - work.par2LinkCount;
}

/**
 * What a request for the selection still has to download, from the rows'
 * counts and `linkBytes`. The list does not say which files of a partly
 * downloaded work remain, nor the size of its .par2 files, so their size is
 * the work's share by file count.
 */
export function requestSummary(items: Iterable<WorkListItem>): RequestSummary {
  const summary: RequestSummary = { works: 0, files: 0, bytes: 0, estimated: false };
  for (const item of items) {
    const remaining = Math.max(0, countedFiles(item) - item.downloadedLinkCount);
    if (remaining === 0) continue;
    summary.works += 1;
    summary.files += remaining;
    if (remaining === item.linkCount) {
      summary.bytes += item.linkBytes;
    } else {
      summary.bytes += Math.round((item.linkBytes * remaining) / item.linkCount);
      summary.estimated = true;
    }
  }
  return summary;
}

// ---------- Drawer files ----------

/** A file can be checked unless it is already queued or running. */
export function fileSelectable(link: WorkLink): boolean {
  return link.activeDownload === null;
}

/** The drawer's first selection: files not yet downloaded, not in the queue, and not .par2 files. */
export function defaultFileSelection(links: readonly WorkLink[]): Set<number> {
  return new Set(
    links.filter((link) => link.downloadedAt === null && !link.par2 && fileSelectable(link)).map((link) => link.id),
  );
}

/** Keeps the checked files that still exist and can still be checked after a refresh. */
export function keepSelectableFiles(selected: ReadonlySet<number>, links: readonly WorkLink[]): Set<number> {
  const allowed = new Set(links.filter(fileSelectable).map((link) => link.id));
  return new Set([...selected].filter((id) => allowed.has(id)));
}

export function selectedFileBytes(links: readonly WorkLink[], selected: ReadonlySet<number>): number {
  return links.reduce((sum, link) => sum + (selected.has(link.id) ? (link.sizeBytes ?? 0) : 0), 0);
}
