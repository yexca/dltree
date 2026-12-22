// The download queue of the dev-only mock (docs/design/downloads.md): requests,
// the folder template, a scheduler that advances items with the clock, and the
// QueueStatus, DownloadSummary, and Download shapes. Synthetic data only.
//
// Behavior worth knowing while trying the UI:
// - Items fetch at about 30 MB/s each, up to the concurrency setting at once.
// - Links whose id is 5 mod 13 fail with link_unavailable after a moment;
//   links whose id is 3 mod 17 fail with mega_failed at 55%.
// - The fourth item started after the dev server starts hits the MEGA
//   transfer quota at 30%: it goes back to queued and the queue pauses.
// - The disk has about 160 GB free and keeps 10 GiB, so a batch of a few
//   hundred works is refused with 507.
// - MOCK_DOWNLOADS=unavailable starts with downloads unavailable (503).

import type {
  Download,
  DownloadItem,
  DownloadRequestResult,
  DownloadStatus,
  DownloadSummary,
  PauseReason,
  QueueStatus,
} from "../src/lib/api.ts";
import type { MockLink, MockState, MockWork } from "./data.ts";

export class MockHttpError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly headers: Record<string, string> = {},
  ) {
    super(message);
  }
}

const iso = (ms: number) => new Date(ms).toISOString().replace(/\.\d{3}Z$/, "Z");
const MB = 1024 * 1024;
const GB = 1024 * MB;
const bytesPerSecond = 30 * MB;
const stepMs = 250;

type Outcome = "ok" | "link_unavailable" | "mega_failed";

export type MockItem = DownloadItem & {
  url: string;
  outcome: Outcome;
  /** The size the simulation fetches; the link's size, or a stand-in when it is unknown. */
  simBytes: number;
  quota: boolean;
  startedMs: number;
};

export type MockDownload = {
  id: number;
  workCode: string;
  workTitle: string | null;
  folder: string;
  status: DownloadStatus;
  createdAt: string;
  startedAt: string | null;
  finishedAt: string | null;
  items: MockItem[];
};

export type MockQueue = {
  downloads: MockDownload[];
  paused: boolean;
  pauseReason: PauseReason | null;
  available: boolean;
  message: string | null;
  totalBytes: number;
  /** Free bytes, not counting what running items have staged. */
  freeBytes: number;
  lastAdvanceMs: number;
  startedCount: number;
  quotaArmed: boolean;
  nextDownloadId: number;
  nextItemId: number;
};

export function createQueue(): MockQueue {
  const unavailable = process.env.MOCK_DOWNLOADS === "unavailable";
  return {
    downloads: [],
    paused: false,
    pauseReason: null,
    available: !unavailable,
    message: unavailable ? "The downloads directory cannot be written." : null,
    totalBytes: 1_000_000_000_000,
    freeBytes: 160 * GB,
    lastAdvanceMs: Date.now(),
    startedCount: 0,
    quotaArmed: true,
    nextDownloadId: 1,
    nextItemId: 1,
  };
}

// ---------- Folder template ----------

export const templateVariables = [
  "code",
  "title",
  "circle",
  "voice_actor",
  "work_type",
  "sale_date",
  "sale_year",
] as const;

/** The problem with a template, as the server names it, or null when it is valid. */
export function templateProblem(template: string): string | null {
  if (template.length < 1 || template.length > 200) return "The template must be 1 to 200 characters.";
  const path = template.replace(/\\/g, "/");
  if (path.startsWith("/") || /^[A-Za-z]:/.test(path)) return "The template must be a relative path.";
  for (const segment of path.split("/")) {
    if (segment === "") return "The template has an empty segment.";
    if (segment === "." || segment === "..") return "A segment cannot be . or ..";
  }
  for (const match of path.matchAll(/\{([^{}]*)\}/g)) {
    if (!(templateVariables as readonly string[]).includes(match[1])) return `Unknown variable {${match[1]}}.`;
  }
  if (/[{}]/.test(path.replace(/\{[^{}]*\}/g, ""))) return "A { or } is not part of a variable.";
  return null;
}

type TemplateWork = Pick<MockWork, "code" | "title" | "circle" | "voiceActors" | "workType" | "saleDate">;

export const exampleWork: TemplateWork = {
  code: "RJ01000001",
  title: "Example title",
  circle: "Example circle",
  voiceActors: ["Example VA"],
  workType: "Voice",
  saleDate: "2026-01-01",
};

const reserved = /^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])$/i;

function cutBytes(value: string, max: number): string {
  let out = "";
  let size = 0;
  for (const char of value) {
    const bytes = Buffer.byteLength(char, "utf8");
    if (size + bytes > max) break;
    out += char;
    size += bytes;
  }
  return out;
}

const trimEnds = (value: string) => value.replace(/^[\s.]+|[\s.]+$/g, "");

/** Renders a valid template for a work, per the rules in downloads.md. */
export function renderFolder(template: string, work: TemplateWork): string {
  const values: Record<string, string> = {
    code: work.code,
    title: work.title || work.code,
    circle: work.circle ?? "",
    voice_actor: work.voiceActors[0] ?? "",
    work_type: work.workType ?? "",
    sale_date: work.saleDate ?? "",
    sale_year: /^\d{4}/.test(work.saleDate ?? "") ? (work.saleDate ?? "").slice(0, 4) : "",
  };
  return template
    .replace(/\\/g, "/")
    .split("/")
    .map((segment) => {
      let out = segment.replace(/\{([a-z_]+)\}/g, (_, name: string) => {
        const value = values[name].replace(/[/\\]/g, " ");
        return value.trim() ? value : "unknown";
      });
      // oxlint-disable-next-line no-control-regex
      out = out.replace(/[\u0000-\u001f\u007f<>:"|?*]/g, "_");
      out = trimEnds(out.replace(/\s+/g, " "));
      if (!out) out = "unknown";
      const dot = out.indexOf(".");
      const stem = (dot >= 0 ? out.slice(0, dot) : out).replace(/ +$/, "");
      if (reserved.test(stem)) {
        out = dot >= 0 ? `${stem}_${out.slice(dot)}` : `${out}_`;
      }
      out = trimEnds(cutBytes(out, 200));
      return out || "unknown";
    })
    .join("/");
}

// ---------- Shapes ----------

const terminal = (status: DownloadStatus) => status === "completed" || status === "failed" || status === "canceled";

function statusOf(items: MockItem[]): DownloadStatus {
  const has = (status: DownloadStatus) => items.some((item) => item.status === status);
  if (items.every((item) => item.status === "queued")) return "queued";
  if (has("running") || has("queued")) return "running";
  if (items.every((item) => item.status === "completed")) return "completed";
  if (has("failed")) return "failed";
  return "canceled";
}

function recompute(download: MockDownload, nowMs: number) {
  const before = download.status;
  download.status = statusOf(download.items);
  if (terminal(download.status)) {
    if (!terminal(before) || !download.finishedAt) download.finishedAt = iso(nowMs);
  } else {
    download.finishedAt = null;
  }
}

export function summary(download: MockDownload): DownloadSummary {
  const counts = { total: download.items.length, queued: 0, running: 0, completed: 0, failed: 0, canceled: 0 };
  for (const item of download.items) counts[item.status] += 1;
  return {
    id: download.id,
    workCode: download.workCode,
    workTitle: download.workTitle,
    folder: download.folder,
    status: download.status,
    counts,
    errorCodes: [
      ...new Set(
        download.items.flatMap((item) => (item.status === "failed" && item.errorCode ? [item.errorCode] : [])),
      ),
    ],
    totalBytes: download.items.reduce((sum, item) => sum + (item.sizeBytes ?? 0), 0),
    doneBytes: download.items.reduce(
      (sum, item) => sum + (item.status === "completed" || item.status === "running" ? item.doneBytes : 0),
      0,
    ),
    createdAt: download.createdAt,
    startedAt: download.startedAt,
    finishedAt: download.finishedAt,
  };
}

export function publicDownload(download: MockDownload): Download {
  return {
    ...summary(download),
    items: download.items.map(
      ({ url: _url, outcome: _outcome, simBytes: _sim, quota: _quota, startedMs: _started, ...item }) => item,
    ),
  };
}

function allItems(queue: MockQueue) {
  return queue.downloads.flatMap((download) => download.items);
}

function pendingBytes(queue: MockQueue) {
  return allItems(queue).reduce((sum, item) => {
    if (item.status === "queued") return sum + item.simBytes;
    if (item.status === "running") return sum + Math.max(0, item.simBytes - item.doneBytes);
    return sum;
  }, 0);
}

function stagedBytes(queue: MockQueue) {
  return allItems(queue).reduce((sum, item) => sum + (item.status === "running" ? item.doneBytes : 0), 0);
}

export function queueStatus(state: MockState): QueueStatus {
  const queue = state.queue;
  const items = allItems(queue);
  return {
    available: queue.available,
    message: queue.message,
    paused: queue.paused,
    pauseReason: queue.paused ? queue.pauseReason : null,
    concurrency: state.settings.download.concurrency,
    running: items.filter((item) => item.status === "running").length,
    queued: items.filter((item) => item.status === "queued").length,
    pendingBytes: pendingBytes(queue),
    disk: queue.available
      ? {
          freeBytes: queue.freeBytes - stagedBytes(queue),
          totalBytes: queue.totalBytes,
          minFreeBytes: state.settings.download.minFreeMB * MB,
        }
      : null,
  };
}

/** The work's active download of a link, for `activeDownload` on work detail. */
export function activeItemFor(queue: MockQueue, linkId: number) {
  for (const download of queue.downloads) {
    for (const item of download.items) {
      if (item.linkId === linkId && (item.status === "queued" || item.status === "running")) {
        return { downloadId: download.id, itemId: item.id, status: item.status, doneBytes: item.doneBytes };
      }
    }
  }
  return null;
}

export function workDownloadActive(queue: MockQueue, code: string) {
  return queue.downloads.some((download) => download.workCode === code && !terminal(download.status));
}

// ---------- Creating downloads ----------

function outcomeFor(linkId: number): Outcome {
  if (linkId % 13 === 5) return "link_unavailable";
  if (linkId % 17 === 3) return "mega_failed";
  return "ok";
}

export function createDownload(state: MockState, work: MockWork, links: MockLink[], createdMs: number): MockDownload {
  const queue = state.queue;
  const download: MockDownload = {
    id: queue.nextDownloadId++,
    workCode: work.code,
    workTitle: work.title,
    folder: renderFolder(state.settings.download.folderTemplate, work),
    status: "queued",
    createdAt: iso(createdMs),
    startedAt: null,
    finishedAt: null,
    items: links.map((link, index) => ({
      id: queue.nextItemId++,
      linkId: link.id,
      position: index,
      fileName: link.fileName,
      sizeBytes: link.sizeBytes,
      status: "queued",
      doneBytes: 0,
      attempts: 0,
      exitCode: null,
      errorCode: null,
      message: null,
      startedAt: null,
      finishedAt: null,
      url: link.url,
      outcome: outcomeFor(link.id),
      simBytes: link.sizeBytes ?? 80 * MB,
      quota: false,
      startedMs: 0,
    })),
  };
  queue.downloads.push(download);
  return download;
}

function markDownloaded(state: MockState, url: string, at: string) {
  for (const work of state.works) {
    for (const link of work.links) if (link.url === url) link.downloadedAt = at;
  }
}

/** Fills a finished item and the links it marks, for seeding history. */
export function finishItem(
  state: MockState,
  item: MockItem,
  status: "completed" | "failed" | "canceled",
  startMs: number,
  errorCode: string | null = null,
) {
  const end = startMs + Math.round((item.simBytes / bytesPerSecond) * 1000);
  item.status = status;
  item.attempts = status === "canceled" ? 0 : 1;
  item.startedAt = status === "canceled" ? null : iso(startMs);
  item.finishedAt = iso(end);
  item.doneBytes = status === "completed" ? item.simBytes : 0;
  if (status === "failed") {
    item.exitCode = 1;
    item.errorCode = errorCode;
    item.message = failureMessage(errorCode);
  }
  if (status === "completed") markDownloaded(state, item.url, item.finishedAt);
  return end;
}

/** Sets a seeded download's times and status from its items. */
export function settleSeeded(download: MockDownload, startMs: number, endMs: number) {
  download.startedAt = download.items.some((item) => item.startedAt) ? iso(startMs) : null;
  download.status = statusOf(download.items);
  download.finishedAt = terminal(download.status) ? iso(endMs) : null;
}

function failureMessage(code: string | null) {
  if (code === "link_unavailable") return "[API:err: 09:14:31] Failed to get link information: Not found (ENOENT)";
  if (code === "mega_failed") return "Transfer failed: Temporary error. Retrying is not possible (EAGAIN)";
  if (code === "link_removed") return null;
  return null;
}

function spaceCheck(state: MockState, newBytes: number) {
  const queue = state.queue;
  const free = queue.freeBytes - stagedBytes(queue);
  const pending = pendingBytes(queue);
  const minFree = state.settings.download.minFreeMB * MB;
  if (free - pending - newBytes < minFree) {
    const gb = (value: number) => `${(value / GB).toFixed(1)} GB`;
    throw new MockHttpError(
      507,
      "insufficient_storage",
      `Not enough free space: ${gb(free)} free, ${gb(pending)} pending, ${gb(newBytes)} requested, ${gb(minFree)} kept free.`,
    );
  }
}

function findWork(state: MockState, code: string) {
  return (
    state.works.find((work) => work.code === code) ??
    state.works.find((work) => work.code.toLowerCase() === code.toLowerCase())
  );
}

export function findWorkByCode(state: MockState, code: string) {
  return findWork(state, code);
}

function importRunning(state: MockState) {
  return state.jobs.some((job) => job.status === "queued" || job.status === "running");
}

/** The checks every queue write makes: no import running, downloads available (unless excepted). */
export function guardWrite(state: MockState, needsAvailable: boolean) {
  if (importRunning(state))
    throw new MockHttpError(409, "import_running", "An import is running. Try again when it finishes.");
  if (needsAvailable && !state.queue.available) {
    throw new MockHttpError(503, "downloads_unavailable", state.queue.message ?? "Downloads are unavailable.");
  }
}

export function requestDownloads(state: MockState, body: Record<string, unknown>): DownloadRequestResult {
  guardWrite(state, true);
  const works = body.works;
  if (!Array.isArray(works) || works.length < 1 || works.length > 500) {
    throw new MockHttpError(400, "invalid_request", "works must list 1 to 500 works.");
  }
  const seen = new Set<string>();
  const plan: { work: MockWork; links: MockLink[]; skip: string | null }[] = [];
  for (const entry of works as { code?: unknown; linkIds?: unknown }[]) {
    if (!entry || typeof entry.code !== "string")
      throw new MockHttpError(400, "invalid_request", "Each work needs a code.");
    const work = findWork(state, entry.code);
    if (!work) throw new MockHttpError(400, "invalid_request", `Unknown work code ${entry.code}.`);
    if (seen.has(work.code)) throw new MockHttpError(400, "invalid_request", `${work.code} is listed twice.`);
    seen.add(work.code);
    let links: MockLink[];
    const byDefault = entry.linkIds === null || entry.linkIds === undefined;
    if (byDefault) {
      links = work.links.filter((link) => !link.downloadedAt && !link.par2);
    } else if (Array.isArray(entry.linkIds) && entry.linkIds.length > 0) {
      const wanted = new Set<number>();
      for (const id of entry.linkIds) {
        const link = work.links.find((candidate) => candidate.id === id);
        if (!link)
          throw new MockHttpError(400, "invalid_request", `Link ${String(id)} is not an active link of ${work.code}.`);
        wanted.add(link.id);
      }
      links = work.links.filter((link) => wanted.has(link.id));
    } else {
      throw new MockHttpError(400, "invalid_request", "linkIds must be null or a list of link ids.");
    }
    const notActive = links.filter((link) => !activeItemFor(state.queue, link.id));
    const skip =
      notActive.length > 0
        ? null
        : (byDefault ? work.links.filter((link) => !link.par2) : work.links).length === 0
          ? "no_links"
          : links.length > notActive.length
            ? "already_queued"
            : "already_downloaded";
    plan.push({ work, links: notActive, skip });
  }
  const newBytes = plan.reduce(
    (sum, entry) => sum + entry.links.reduce((total, link) => total + (link.sizeBytes ?? 80 * MB), 0),
    0,
  );
  spaceCheck(state, newBytes);
  const now = Date.now();
  const result: DownloadRequestResult = { downloads: [], skipped: [] };
  for (const entry of plan) {
    if (entry.skip) result.skipped.push({ code: entry.work.code, reason: entry.skip });
    else result.downloads.push(summary(createDownload(state, entry.work, entry.links, now)));
  }
  return result;
}

export function findDownload(state: MockState, id: number) {
  const download = state.queue.downloads.find((entry) => entry.id === id);
  if (!download) throw new MockHttpError(404, "not_found", "No download has this id.");
  return download;
}

export function cancelDownload(state: MockState, id: number) {
  guardWrite(state, false);
  const download = findDownload(state, id);
  const now = Date.now();
  for (const item of download.items) {
    if (item.status === "queued" || item.status === "running") {
      item.status = "canceled";
      item.doneBytes = 0;
      item.finishedAt = iso(now);
    }
  }
  recompute(download, now);
  return download;
}

export function retryDownload(state: MockState, id: number) {
  guardWrite(state, true);
  const download = findDownload(state, id);
  const retry = download.items.filter((item) => item.status === "failed" || item.status === "canceled");
  if (retry.length === 0) return download;
  spaceCheck(
    state,
    retry.reduce((sum, item) => sum + item.simBytes, 0),
  );
  for (const item of retry) {
    Object.assign(item, {
      status: "queued",
      doneBytes: 0,
      exitCode: null,
      errorCode: null,
      message: null,
      startedAt: null,
      finishedAt: null,
      // A retried link fetches fine the second time.
      outcome: "ok",
    });
  }
  // A finished download starts a new run; one that is still active goes on.
  if (download.finishedAt) download.startedAt = null;
  recompute(download, Date.now());
  return download;
}

export function setPaused(state: MockState, paused: boolean) {
  guardWrite(state, !paused);
  state.queue.paused = paused;
  state.queue.pauseReason = paused ? "manual" : null;
}

/** Signing out of MEGA: pause with mega_signed_out and put running items back in the queue. */
export function pauseForSignOut(state: MockState) {
  const queue = state.queue;
  queue.paused = true;
  queue.pauseReason = "mega_signed_out";
  const now = Date.now();
  for (const download of queue.downloads) {
    for (const item of download.items) {
      if (item.status === "running") {
        item.status = "queued";
        item.doneBytes = 0;
        item.startedAt = null;
      }
    }
    recompute(download, now);
  }
}

/** Whether a failed item's link is still listed, not downloaded, and not covered by a newer or active item. */
function unresolved(state: MockState, item: MockItem) {
  if (item.status !== "failed") return false;
  const link = state.works.flatMap((work) => work.links).find((entry) => entry.id === item.linkId);
  if (!link || link.downloadedAt) return false;
  return !allItems(state.queue).some(
    (other) =>
      other.linkId === item.linkId && (other.id > item.id || other.status === "queued" || other.status === "running"),
  );
}

export function listDownloads(state: MockState, view: string, work: string | null, status: string | null = null) {
  let downloads = state.queue.downloads;
  if (work) {
    const match = findWork(state, work);
    downloads = match ? downloads.filter((download) => download.workCode === match.code) : [];
  }
  if (view === "active") return downloads.filter((download) => !terminal(download.status));
  return downloads
    .filter((download) =>
      view === "unresolved"
        ? download.status === "failed" && download.items.some((item) => unresolved(state, item))
        : terminal(download.status) && (!status || download.status === status),
    )
    .sort((a, b) => (b.finishedAt ?? "").localeCompare(a.finishedAt ?? "") || b.id - a.id);
}

// ---------- Scheduler ----------

function failItem(item: MockItem, code: string, nowMs: number) {
  item.status = "failed";
  item.errorCode = code;
  item.exitCode = code === "link_removed" ? null : 1;
  item.message = failureMessage(code);
  item.doneBytes = 0;
  item.finishedAt = iso(nowMs);
}

function tick(state: MockState, nowMs: number, dtMs: number) {
  const queue = state.queue;
  const changed = new Set<MockDownload>();
  for (const download of queue.downloads) {
    for (const item of download.items) {
      if (item.status !== "running") continue;
      const elapsed = nowMs - item.startedMs;
      if (item.outcome === "link_unavailable" && elapsed >= 1500) {
        failItem(item, "link_unavailable", nowMs);
        changed.add(download);
        continue;
      }
      item.doneBytes = Math.min(item.simBytes, item.doneBytes + (bytesPerSecond * dtMs) / 1000);
      if (item.quota && item.doneBytes >= item.simBytes * 0.3) {
        item.quota = false;
        item.status = "queued";
        item.doneBytes = 0;
        item.startedAt = null;
        queue.paused = true;
        queue.pauseReason = "mega_quota";
        changed.add(download);
        continue;
      }
      if (item.outcome === "mega_failed" && item.doneBytes >= item.simBytes * 0.55) {
        failItem(item, "mega_failed", nowMs);
        changed.add(download);
        continue;
      }
      if (item.doneBytes >= item.simBytes) {
        item.status = "completed";
        item.doneBytes = item.simBytes;
        item.finishedAt = iso(nowMs);
        queue.freeBytes -= item.simBytes;
        markDownloaded(state, item.url, item.finishedAt);
        changed.add(download);
      }
    }
  }
  for (const download of changed) recompute(download, nowMs);

  if (queue.paused || !queue.available) return;
  const concurrency = state.settings.download.concurrency;
  const minFree = state.settings.download.minFreeMB * MB;
  let running = allItems(queue).filter((item) => item.status === "running").length;
  for (const download of queue.downloads) {
    if (running >= concurrency) break;
    for (const item of download.items) {
      if (running >= concurrency) break;
      if (item.status !== "queued") continue;
      const work = state.works.find((entry) => entry.code === download.workCode);
      if (!work?.links.some((link) => link.id === item.linkId)) {
        failItem(item, "link_removed", nowMs);
        recompute(download, nowMs);
        continue;
      }
      const runningPending = allItems(queue).reduce(
        (sum, other) => sum + (other.status === "running" ? other.simBytes - other.doneBytes : 0),
        0,
      );
      if (queue.freeBytes - stagedBytes(queue) - runningPending - item.simBytes < minFree) {
        queue.paused = true;
        queue.pauseReason = "disk_space";
        return;
      }
      item.status = "running";
      item.attempts += 1;
      item.startedAt = iso(nowMs);
      item.startedMs = nowMs;
      download.startedAt ??= iso(nowMs);
      queue.startedCount += 1;
      if (queue.quotaArmed && queue.startedCount === 4) {
        queue.quotaArmed = false;
        item.quota = true;
      }
      running += 1;
      recompute(download, nowMs);
    }
  }
}

/** Moves the queue forward to the current time; called before each request. */
export function advanceQueue(state: MockState) {
  const queue = state.queue;
  const now = Date.now();
  let at = Math.max(queue.lastAdvanceMs, now - 30 * 60_000);
  while (at < now) {
    const dt = Math.min(stepMs, now - at);
    at += dt;
    tick(state, at, dt);
  }
  queue.lastAdvanceMs = now;
}
