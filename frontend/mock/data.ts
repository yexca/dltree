// Synthetic data for the dev-only mock of the Admin API. Codes such as
// RJ01000001, URLs on mega.example, names such as "Example circle 3". Nothing
// here is real, and none of it is imported by src/.

import type {
  ApiToken,
  ImportStats,
  ImportSummary,
  Job,
  JobPhase,
  MegaStatus,
  RowError,
  Settings,
  WorkDetail,
  WorkLink,
} from "../src/lib/api.ts";
import { createDownload, createQueue, finishItem, settleSeeded, type MockQueue } from "./downloads.ts";

/** A small deterministic PRNG so every dev server start shows the same data. */
function random(seed: number) {
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let value = state;
    value = Math.imul(value ^ (value >>> 15), value | 1);
    value ^= value + Math.imul(value ^ (value >>> 7), value | 61);
    return ((value ^ (value >>> 14)) >>> 0) / 4294967296;
  };
}

const rand = random(20260101);
const pick = <T>(items: readonly T[]) => items[Math.floor(rand() * items.length)];
const between = (min: number, max: number) => Math.floor(min + rand() * (max - min + 1));

const MB = 1024 * 1024;
const workTypes = ["Voice", "ASMR", "Music", "Game", "Comic"] as const;
const circles = Array.from({ length: 14 }, (_, index) => `Example circle ${index + 1}`);
const voiceActors = Array.from({ length: 24 }, (_, index) => `Example VA ${index + 1}`);
const tagWords = ["tag1", "tag2", "tag3", "binaural", "story", "short", "series", "remaster"];
const now = Date.now();
const iso = (ms: number) => new Date(ms).toISOString().replace(/\.\d{3}Z$/, "Z");
const daysAgo = (days: number) => iso(now - days * 86_400_000);

function sizeRaw(bytes: number) {
  if (bytes >= 1024 * MB) return `${(bytes / 1024 / MB).toFixed(2)} GB`;
  return `${(bytes / MB).toFixed(1)} MB`;
}

/** A link as stored; `activeDownload` is worked out from the queue when answering. */
export type MockLink = Omit<WorkLink, "activeDownload">;

/** A work as stored; `downloadedLinkCount` is counted from the links when answering. */
export type MockWork = Omit<WorkDetail, "links" | "downloadedLinkCount"> & { links: MockLink[] };

let linkId = 1;

function makeLinks(code: string, total: number): MockLink[] {
  const count = between(1, 4);
  const groups = ["C", "C", "S", "M"];
  const links: MockLink[] = Array.from({ length: count }, (_, index) => {
    const size = Math.round((total / count) * (0.85 + rand() * 0.3));
    const suffix = count === 1 ? "" : `.part${index + 1}`;
    return {
      id: linkId++,
      group: groups[index] ?? "C",
      order: index,
      fileName: rand() < 0.04 ? null : `${code}${suffix}.${index === 3 ? "mp3.zip" : "zip"}`,
      sizeBytes: rand() < 0.05 ? null : size,
      url: `https://mega.example/file/${code.toLowerCase()}${index}#key${between(1000, 9999)}`,
      par2: false,
      downloadedAt: null,
    };
  });
  // Some split archives come with a .par2 recovery file.
  if (count > 1 && rand() < 0.35) {
    links.push({
      id: linkId++,
      group: "C",
      order: count,
      fileName: `${code}.vol00+01.par2`,
      sizeBytes: Math.round(total * 0.05),
      url: `https://mega.example/file/${code.toLowerCase()}p#key${between(1000, 9999)}`,
      par2: true,
      downloadedAt: null,
    });
  }
  return links;
}

function makeWorks(count: number): MockWork[] {
  const works: MockWork[] = [];
  for (let index = 1; index <= count; index += 1) {
    const code = `RJ${String(1_000_000 + index).padStart(8, "0")}`;
    const bytes = between(30, 2400) * MB + between(0, MB);
    const vaCount = rand() < 0.1 ? 0 : between(1, 3);
    const names = [...new Set(Array.from({ length: vaCount }, () => pick(voiceActors)))];
    const links = makeLinks(code, bytes);
    const deleted = index % 25 === 0;
    const created = between(20, 400);
    const updated = between(0, created);
    const firstImport = between(1, 3);
    const badDate = rand() < 0.02;
    const saleDay = new Date(Date.UTC(2018, 0, 1) + between(0, 2900) * 86_400_000).toISOString().slice(0, 10);
    const hasArchive = rand() > 0.08;
    const mp3 = rand() < 0.25 ? Math.round(bytes * 0.4) : null;
    works.push({
      code,
      title:
        rand() < 0.02
          ? null
          : `${index % 4 === 0 ? "例のタイトル" : "Example title"} ${String(index).padStart(3, "0")}${rand() < 0.15 ? " with a longer subtitle that needs truncation in narrow columns" : ""}`,
      circle: rand() < 0.03 ? null : pick(circles),
      voiceActors: names,
      voiceActorsRaw: names.length ? names.join(" / ") : null,
      tags: Array.from({ length: between(0, 4) }, () => pick(tagWords)).join(" ") || null,
      workType: rand() < 0.04 ? null : pick(workTypes),
      saleDate: badDate ? "2021年春" : saleDay,
      note: rand() < 0.1 ? "Example note.\nSecond line." : null,
      archiveSize: hasArchive
        ? { raw: sizeRaw(bytes), bytes }
        : { raw: rand() < 0.5 ? "about 1GB" : null, bytes: null },
      mp3Size: mp3 ? { raw: sizeRaw(mp3), bytes: mp3 } : { raw: null, bytes: null },
      sizeBytes: hasArchive ? bytes : links.reduce((sum, link) => sum + (link.sizeBytes ?? 0), 0),
      linkCount: deleted ? 0 : links.length,
      linkBytes: deleted ? 0 : links.reduce((sum, link) => sum + (link.sizeBytes ?? 0), 0),
      par2LinkCount: deleted ? 0 : links.filter((link) => link.par2).length,
      deleted,
      deletedAt: deleted ? daysAgo(between(1, 30)) : null,
      firstImportId: firstImport,
      lastImportId: deleted ? firstImport : 4,
      changedRevision: between(firstImport, 4),
      createdAt: daysAgo(created),
      updatedAt: daysAgo(updated + rand()),
      links: deleted ? [] : links,
    });
  }
  return works;
}

const zeroStats: ImportStats = {
  totalRows: 0,
  inserted: 0,
  updated: 0,
  unchanged: 0,
  restored: 0,
  removed: 0,
  linkSetsChanged: 0,
  errors: 0,
  indexChanged: 0,
};

const errorTypes = [
  ["invalid_size", "Archive size could not be parsed.", () => pick(["about 1GB", "1,2 GB", "?", "big"])],
  ["invalid_sale_date_format", "Sale date is not a date.", () => pick(["2021年春", "soon", "2020/13/40"])],
  [
    "invalid_mega_json",
    "MEGA links are not valid JSON.",
    () => `{"C": ["https://mega.example/file/${between(100, 999)}"${"x".repeat(between(10, 400))}`,
  ],
  [
    "invalid_mega_link_item",
    "A MEGA link item is not an object with a URL.",
    () => `["not an object", ${between(1, 9)}]`,
  ],
  ["duplicate_work_code", "This code appears earlier in the file.", () => null],
  ["missing_work_code", "The row has no work code.", () => null],
] as const;

function makeRowErrors(count: number): RowError[] {
  return Array.from({ length: count }, (_, index) => {
    const [errorType, message, raw] = pick(errorTypes);
    return {
      id: index + 1,
      rowNumber: 2 + index * between(3, 40),
      workCode: errorType === "missing_work_code" ? null : `RJ${String(1_000_000 + between(1, 320)).padStart(8, "0")}`,
      errorType,
      message,
      rawValue: raw(),
    };
  }).sort((a, b) => (a.rowNumber ?? 0) - (b.rowNumber ?? 0));
}

export type MockImport = ImportSummary & { rowErrors: RowError[] };

function makeImports(): MockImport[] {
  return [
    {
      id: 1,
      sourceKind: "legacy_sqlite",
      sourceName: "dltree-legacy.sqlite3",
      sourceSize: 18_221_056,
      trigger: "cli",
      fullSync: true,
      allowLargeRemoval: false,
      status: "completed",
      errorCode: null,
      message: null,
      startedAt: daysAgo(40),
      finishedAt: iso(now - 40 * 86_400_000 + 12_400),
      stats: { ...zeroStats, totalRows: 280, inserted: 280, indexChanged: 280 },
      rowErrors: [],
    },
    {
      id: 2,
      sourceKind: "xlsx",
      sourceName: "Example workbook 1.xlsx",
      sourceSize: 2_412_544,
      trigger: "web",
      fullSync: true,
      allowLargeRemoval: false,
      status: "failed",
      errorCode: "large_removal",
      message: "would remove 120 of 280 works (43%)",
      startedAt: daysAgo(12),
      finishedAt: iso(now - 12 * 86_400_000 + 4_100),
      stats: zeroStats,
      rowErrors: [],
    },
    {
      id: 3,
      sourceKind: "xlsx",
      sourceName: "Example workbook 2.xlsx",
      sourceSize: 2_498_301,
      trigger: "web",
      fullSync: true,
      allowLargeRemoval: false,
      status: "completed",
      errorCode: null,
      message: null,
      startedAt: daysAgo(6),
      finishedAt: iso(now - 6 * 86_400_000 + 31_000),
      stats: {
        totalRows: 300,
        inserted: 20,
        updated: 14,
        unchanged: 266,
        restored: 1,
        removed: 0,
        linkSetsChanged: 9,
        errors: 0,
        indexChanged: 35,
      },
      rowErrors: [],
    },
    {
      id: 4,
      sourceKind: "xlsx",
      sourceName: "Example workbook 3 with a long file name for truncation.xlsx",
      sourceSize: 2_533_812,
      trigger: "web",
      fullSync: true,
      allowLargeRemoval: false,
      status: "completed",
      errorCode: null,
      message: null,
      startedAt: daysAgo(1.2),
      finishedAt: iso(now - 1.2 * 86_400_000 + 47_000),
      stats: {
        totalRows: 320,
        inserted: 20,
        updated: 31,
        unchanged: 257,
        restored: 0,
        removed: 12,
        linkSetsChanged: 18,
        errors: 137,
        indexChanged: 63,
      },
      rowErrors: makeRowErrors(137),
    },
  ];
}

export type MockJob = Job & {
  /** Milliseconds from start to finish. */
  durationMs: number;
  startMs: number;
  totalRows: number;
  outcome: "completed" | "large_removal";
};

export type MockState = {
  works: MockWork[];
  imports: MockImport[];
  jobs: MockJob[];
  mega: MegaStatus;
  megaAccount: { email: string; password: string };
  settings: Settings;
  queue: MockQueue;
  tokens: ApiToken[];
  envToken: boolean;
  revision: number;
  revisionAt: string;
  password: string;
  sessions: Set<string>;
  failures: number[];
};

const megaCommands = {
  whoami: "/usr/bin/mega-whoami",
  login: "/usr/bin/mega-login",
  logout: "/usr/bin/mega-logout",
  df: "/usr/bin/mega-df",
  version: "/usr/bin/mega-version",
  get: "/usr/bin/mega-get",
  transfers: "/usr/bin/mega-transfers",
};

export function signedOutMega(): MegaStatus {
  return {
    installed: true,
    version: "2.1.1",
    commands: { ...megaCommands },
    loggedIn: false,
    email: null,
    storage: null,
    checkedAt: iso(Date.now()),
    message: null,
  };
}

export function createState(): MockState {
  const state: MockState = {
    works: makeWorks(320),
    imports: makeImports(),
    jobs: [],
    mega: signedOutMega(),
    megaAccount: { email: "user@example.com", password: "example" },
    settings: {
      import: { largeRemovalThresholdPercent: 10 },
      download: { concurrency: 2, folderTemplate: "{circle}/{code}", minFreeMB: 10240 },
    },
    queue: createQueue(),
    tokens: [
      { id: 1, name: "Kikoto", hint: "x7Qa", createdAt: daysAgo(30), lastUsedAt: daysAgo(0.02) },
      { id: 2, name: "Old laptop", hint: "Lm2k", createdAt: daysAgo(90), lastUsedAt: null },
    ],
    envToken: false,
    revision: 4,
    revisionAt: daysAgo(1.2),
    password: process.env.MOCK_PASSWORD ?? "mock",
    sessions: new Set(),
    failures: [],
  };
  // One import is already running when the dev server starts, so the shell's
  // indicator and the Imports page have something to follow.
  startJob(state, "Example workbook 4.xlsx", 2_601_455, { fullSync: true, allowLargeRemoval: false }, 45_000);
  seedDownloads(state);
  return state;
}

/**
 * Downloads that exist when the dev server starts, so every download state
 * shows: finished history (completed, partly failed, canceled, stalled) that
 * marks works downloaded or partly downloaded, and a queue that starts
 * running at once.
 */
function seedDownloads(state: MockState) {
  const day = 86_400_000;
  type Plan = { work: MockWork; kind: "complete" | "partial" | "failed" | "canceled" | "stalled"; startMs: number };
  const plans: Plan[] = [];
  const activeCodes: MockWork[] = [];
  state.works.forEach((work, index) => {
    const n = index + 1;
    if (work.deleted || work.links.length === 0) return;
    const startMs = now - (((n * 7919) % 2900) / 100 + 0.1) * day;
    if (n % 7 === 1) plans.push({ work, kind: "complete", startMs });
    else if (n % 11 === 2) plans.push({ work, kind: "partial", startMs });
    else if (n % 19 === 4) plans.push({ work, kind: "failed", startMs });
    else if (n % 23 === 6) plans.push({ work, kind: "canceled", startMs });
    else if (n % 29 === 8) plans.push({ work, kind: "stalled", startMs });
    else if ([3, 5, 9, 10, 12, 14, 16, 17].includes(n)) activeCodes.push(work);
  });
  plans.sort((a, b) => a.startMs - b.startMs);
  for (const plan of plans) {
    const wanted = plan.work.links.filter((link) => !link.par2);
    const links = plan.kind === "partial" ? wanted.slice(0, 1) : wanted;
    const download = createDownload(state, plan.work, links, plan.startMs - 2_000);
    let at = plan.startMs;
    download.items.forEach((item, position) => {
      if (plan.kind === "canceled") at = finishItem(state, item, "canceled", at);
      else if (plan.kind === "failed" && position === 0) at = finishItem(state, item, "failed", at, "link_unavailable");
      else if (plan.kind === "stalled" && position === download.items.length - 1)
        at = finishItem(state, item, "failed", at, "stalled");
      else at = finishItem(state, item, "completed", at);
    });
    settleSeeded(download, plan.startMs, at);
  }
  activeCodes.forEach((work, index) =>
    createDownload(
      state,
      work,
      work.links.filter((link) => !link.par2),
      now - (activeCodes.length - index) * 4_000,
    ),
  );
}

/** `downloadedLinkCount` for a stored work: downloaded links that are not .par2 files. */
export function downloadedLinkCount(work: MockWork) {
  return work.links.filter((link) => link.downloadedAt && !link.par2).length;
}

let jobCounter = 0;

export function startJob(
  state: MockState,
  sourceName: string,
  sourceSize: number,
  options: { fullSync: boolean; allowLargeRemoval: boolean },
  durationMs = 18_000,
): MockJob {
  jobCounter += 1;
  const id = `${(0x6f1c0e2a + jobCounter).toString(16)}9b7d4c3e`.slice(0, 16);
  const importId = Math.max(0, ...state.imports.map((item) => item.id)) + 1;
  const startMs = Date.now();
  const outcome =
    options.fullSync && !options.allowLargeRemoval && /removal/i.test(sourceName) ? "large_removal" : "completed";
  const job: MockJob = {
    id,
    kind: "import",
    status: "queued",
    sourceName,
    importId: null,
    progress: null,
    error: null,
    createdAt: iso(startMs),
    startedAt: null,
    finishedAt: null,
    durationMs,
    startMs,
    totalRows: 320 + between(0, 40),
    outcome,
  };
  state.jobs.unshift(job);
  state.imports.unshift({
    id: importId,
    sourceKind: /\.(sqlite3|db)$/i.test(sourceName) ? "legacy_sqlite" : "xlsx",
    sourceName,
    sourceSize,
    trigger: "web",
    fullSync: options.fullSync,
    allowLargeRemoval: options.allowLargeRemoval,
    status: "running",
    errorCode: null,
    message: null,
    startedAt: iso(startMs),
    finishedAt: null,
    stats: zeroStats,
    rowErrors: [],
  });
  state.imports.sort((a, b) => b.id - a.id);
  // The import row exists from the start in this mock.
  job.importId = importId;
  return job;
}

const phases: [JobPhase, number][] = [
  ["reading", 0.15],
  ["applying", 0.8],
  ["removing", 0.92],
  ["finishing", 1],
];

/** Moves every job forward to the current time; called before each request. */
export function advanceJobs(state: MockState) {
  const nowMs = Date.now();
  for (const job of state.jobs) {
    if (job.status === "completed" || job.status === "failed") continue;
    const elapsed = nowMs - job.startMs;
    if (elapsed < 600) continue;
    job.status = "running";
    job.startedAt ??= iso(job.startMs + 600);
    const fraction = Math.min(1, elapsed / job.durationMs);
    const failAt = 0.85;
    const summary = state.imports.find((item) => item.id === job.importId);
    if (job.outcome === "large_removal" && fraction >= failAt) {
      const removed = Math.round(state.works.length * 0.4);
      const message = `would remove ${removed} of ${state.works.length} works (40%)`;
      job.status = "failed";
      job.finishedAt = iso(nowMs);
      job.error = { code: "large_removal", message };
      job.progress = { phase: "removing", done: job.totalRows, total: job.totalRows };
      if (summary)
        Object.assign(summary, { status: "failed", errorCode: "large_removal", message, finishedAt: job.finishedAt });
      continue;
    }
    const phase = phases.find(([, until]) => fraction < until)?.[0] ?? "finishing";
    const done = phase === "reading" ? 0 : Math.min(job.totalRows, Math.round((fraction / 0.8) * job.totalRows));
    job.progress = { phase, done, total: phase === "reading" ? null : job.totalRows };
    if (fraction >= 1) {
      job.status = "completed";
      job.finishedAt = iso(nowMs);
      job.progress = { phase: "finishing", done: job.totalRows, total: job.totalRows };
      if (summary) {
        const inserted = between(0, 12);
        const updated = between(0, 30);
        const errors = between(0, 6);
        summary.status = "completed";
        summary.finishedAt = job.finishedAt;
        summary.stats = {
          totalRows: job.totalRows,
          inserted,
          updated,
          unchanged: job.totalRows - inserted - updated,
          restored: 0,
          removed: between(0, 3),
          linkSetsChanged: between(0, 10),
          errors,
          indexChanged: inserted + updated,
        };
        summary.rowErrors = makeRowErrors(errors);
        state.revision = Math.max(state.revision, summary.id);
        state.revisionAt = job.finishedAt;
      }
    }
  }
  // Keep active jobs and the 20 most recently finished.
  const finished = state.jobs.filter((job) => job.status === "completed" || job.status === "failed");
  if (finished.length > 20) {
    const drop = new Set(finished.slice(20));
    state.jobs = state.jobs.filter((job) => !drop.has(job));
  }
}

/** The Job shape without the mock's own fields. */
export function publicJob(job: MockJob): Job {
  const { durationMs: _duration, startMs: _start, totalRows: _rows, outcome: _outcome, ...rest } = job;
  return rest;
}

/** The ImportSummary shape without row errors. */
export function publicImport(item: MockImport): ImportSummary {
  const { rowErrors: _errors, ...rest } = item;
  return rest;
}
