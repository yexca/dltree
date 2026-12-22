// Dev-only mock of the Admin API (docs/design/admin-api.md), enabled with
// `VITE_MOCK=1 npm run dev`. vite.config.ts loads it only for the dev server,
// so it never reaches the build.
//
// Behavior worth knowing while trying the UI:
// - Sign-in password: "mock" (set MOCK_PASSWORD; an empty value turns auth off).
// - An import is already running when the server starts and finishes in ~45 s.
// - An uploaded file whose name contains "removal" fails with large_removal
//   unless large removal is allowed.
// - MEGA: signed out; user@example.com / example; the account needs a 2FA
//   code; any six digits except 000000 pass. The password "wrong" fails.
// - Downloads: a queue runs from the start; see mock/downloads.ts for which
//   items fail, the quota pause, the 507 limit, and MOCK_DOWNLOADS=unavailable.
//   Queue writes answer 409 import_running while the startup import runs.

import type { IncomingMessage, ServerResponse } from "node:http";
import type { Plugin } from "vite";

import type { DownloadSettings, WorkDetail, WorkListItem } from "../src/lib/api.ts";
import {
  advanceJobs,
  createState,
  downloadedLinkCount,
  publicImport,
  publicJob,
  signedOutMega,
  startJob,
  type MockState,
  type MockWork,
} from "./data.ts";
import {
  activeItemFor,
  advanceQueue,
  cancelDownload,
  exampleWork,
  findDownload,
  findWorkByCode,
  listDownloads,
  MockHttpError as HttpError,
  pauseForSignOut,
  publicDownload,
  queueStatus,
  renderFolder,
  requestDownloads,
  retryDownload,
  setPaused,
  summary,
  templateProblem,
  workDownloadActive,
} from "./downloads.ts";

type Request = IncomingMessage & { url: string; method: string };

const iso = (ms = Date.now()) => new Date(ms).toISOString().replace(/\.\d{3}Z$/, "Z");
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

function send(res: ServerResponse, status: number, body?: unknown, headers: Record<string, string> = {}) {
  res.statusCode = status;
  for (const [key, value] of Object.entries(headers)) res.setHeader(key, value);
  if (body === undefined) {
    res.end();
    return;
  }
  res.setHeader("Content-Type", "application/json; charset=utf-8");
  res.end(JSON.stringify(body));
}

async function readBody(req: Request): Promise<Buffer> {
  const chunks: Buffer[] = [];
  for await (const chunk of req) chunks.push(chunk as Buffer);
  return Buffer.concat(chunks);
}

async function readJson(req: Request): Promise<Record<string, unknown>> {
  const text = (await readBody(req)).toString("utf8");
  try {
    const value: unknown = JSON.parse(text || "{}");
    if (value && typeof value === "object" && !Array.isArray(value)) return value as Record<string, unknown>;
  } catch {
    // fall through
  }
  throw new HttpError(400, "invalid_request", "The body must be a JSON object.");
}

/** A minimal multipart/form-data reader: enough for the upload form. */
function parseMultipart(body: Buffer, contentType: string) {
  const boundary = /boundary=(?:"([^"]+)"|([^;]+))/i.exec(contentType);
  if (!boundary) throw new HttpError(400, "invalid_request", "Expected multipart/form-data.");
  const marker = `--${boundary[1] ?? boundary[2]}`;
  const text = body.toString("latin1");
  const fields: Record<string, string> = {};
  let file: { name: string; size: number } | null = null;
  for (const part of text.split(marker).slice(1, -1)) {
    const split = part.indexOf("\r\n\r\n");
    if (split < 0) continue;
    const head = part.slice(0, split);
    const content = part.slice(split + 4, part.length - 2);
    const name = /name="([^"]*)"/i.exec(head)?.[1];
    const filename = /filename="([^"]*)"/i.exec(head)?.[1];
    if (!name) continue;
    if (filename !== undefined) {
      const base = Buffer.from(filename, "latin1").toString("utf8").split(/[\\/]/).pop() ?? "upload";
      file = { name: base, size: Buffer.byteLength(content, "latin1") };
    } else {
      fields[name] = content;
    }
  }
  return { fields, file };
}

function paging(params: URLSearchParams) {
  const page = Number(params.get("page") ?? "1");
  const pageSize = Number(params.get("pageSize") ?? "50");
  if (!Number.isInteger(page) || page < 1) throw new HttpError(400, "invalid_request", "page must be 1 or more.");
  if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > 200)
    throw new HttpError(400, "invalid_request", "pageSize must be 1 to 200.");
  return { page, pageSize };
}

function pageOf<T>(items: T[], page: number, pageSize: number) {
  return { items: items.slice((page - 1) * pageSize, page * pageSize), total: items.length, page, pageSize };
}

function cookieSession(req: Request): string | null {
  const match = /(?:^|;\s*)dltree_session=([^;]+)/.exec(req.headers.cookie ?? "");
  return match ? match[1] : null;
}

function listItem(state: MockState, work: MockWork): WorkListItem {
  return {
    code: work.code,
    title: work.title,
    circle: work.circle,
    voiceActors: work.voiceActors,
    workType: work.workType,
    saleDate: work.saleDate,
    sizeBytes: work.sizeBytes,
    linkCount: work.linkCount,
    linkBytes: work.linkBytes,
    par2LinkCount: work.par2LinkCount,
    downloadedLinkCount: downloadedLinkCount(work),
    downloadActive: workDownloadActive(state.queue, work.code),
    deleted: work.deleted,
    updatedAt: work.updatedAt,
  };
}

function workDetail(state: MockState, work: MockWork): WorkDetail {
  return {
    ...work,
    downloadedLinkCount: downloadedLinkCount(work),
    links: work.links.map((link) => ({ ...link, activeDownload: activeItemFor(state.queue, link.id) })),
  };
}

const downloadFilters = ["none", "partial", "complete", "active"];

function downloadState(state: MockState, work: MockWork) {
  const done = downloadedLinkCount(work);
  const files = work.links.filter((link) => !link.par2).length;
  return {
    none: files > 0 && done === 0,
    partial: done > 0 && done < files,
    complete: files > 0 && done === files,
    active: workDownloadActive(state.queue, work.code),
  };
}

function downloadSettings(value: unknown): DownloadSettings {
  const section = value as Record<string, unknown> | null;
  if (!section || typeof section !== "object" || Array.isArray(section))
    throw new HttpError(400, "invalid_request", "download must be an object.");
  const keys = Object.keys(section).sort().join(",");
  if (keys !== "concurrency,folderTemplate,minFreeMB")
    throw new HttpError(400, "invalid_request", "download must carry concurrency, folderTemplate, and minFreeMB.");
  const { concurrency, folderTemplate, minFreeMB } = section;
  if (typeof concurrency !== "number" || !Number.isInteger(concurrency) || concurrency < 1 || concurrency > 8)
    throw new HttpError(400, "invalid_request", "concurrency must be 1 to 8.");
  if (typeof minFreeMB !== "number" || !Number.isInteger(minFreeMB) || minFreeMB < 0 || minFreeMB > 1_048_576)
    throw new HttpError(400, "invalid_request", "minFreeMB must be 0 to 1048576.");
  if (typeof folderTemplate !== "string") throw new HttpError(400, "invalid_request", "folderTemplate must be text.");
  const problem = templateProblem(folderTemplate);
  if (problem) throw new HttpError(400, "invalid_request", problem);
  return { concurrency, folderTemplate, minFreeMB };
}

function compareNullable<T>(a: T | null, b: T | null, compare: (x: T, y: T) => number, desc: boolean) {
  if (a === null && b === null) return 0;
  if (a === null) return 1; // NULL sorts last in both orders.
  if (b === null) return -1;
  return desc ? -compare(a, b) : compare(a, b);
}

const text = (a: string, b: string) => a.localeCompare(b);
const num = (a: number, b: number) => a - b;

function worksQuery(state: MockState, params: URLSearchParams) {
  const { page, pageSize } = paging(params);
  const status = params.get("status") ?? "active";
  if (!["active", "removed", "all"].includes(status)) throw new HttpError(400, "invalid_request", "Unknown status.");
  const sort = params.get("sort") ?? "code";
  if (!["code", "title", "circle", "saleDate", "size", "updated"].includes(sort))
    throw new HttpError(400, "invalid_request", "Unknown sort.");
  const order = params.get("order") ?? (sort === "updated" ? "desc" : "asc");
  const desc = order === "desc";
  const q = params.get("q")?.trim().toLowerCase();
  const type = params.get("type");
  const circle = params.get("circle");
  const voiceActor = params.get("voiceActor");
  const download = params.get("download");
  if (download && !downloadFilters.includes(download)) throw new HttpError(400, "invalid_request", "Unknown download.");
  let works = state.works.filter((work) =>
    status === "all" ? true : status === "removed" ? work.deleted : !work.deleted,
  );
  if (q)
    works = works.filter((work) =>
      [work.code, work.title, work.circle, work.voiceActorsRaw].some((value) => value?.toLowerCase().includes(q)),
    );
  if (type) works = works.filter((work) => work.workType === type);
  if (circle) works = works.filter((work) => work.circle === circle);
  if (voiceActor) works = works.filter((work) => work.voiceActors.includes(voiceActor));
  if (download)
    works = works.filter((work) => downloadState(state, work)[download as keyof ReturnType<typeof downloadState>]);
  works = [...works].sort((a, b) => {
    let result = 0;
    if (sort === "code") result = desc ? text(b.code, a.code) : text(a.code, b.code);
    if (sort === "title") result = compareNullable(a.title, b.title, text, desc);
    if (sort === "circle") result = compareNullable(a.circle, b.circle, text, desc);
    if (sort === "saleDate") result = compareNullable(a.saleDate, b.saleDate, text, desc);
    if (sort === "size") result = compareNullable(a.sizeBytes, b.sizeBytes, num, desc);
    if (sort === "updated") result = desc ? text(b.updatedAt, a.updatedAt) : text(a.updatedAt, b.updatedAt);
    return result || text(a.code, b.code);
  });
  return pageOf(
    works.map((work) => listItem(state, work)),
    page,
    pageSize,
  );
}

function csvCell(value: string | number | null) {
  const textValue = value === null ? "" : String(value);
  return /[",\r\n]/.test(textValue) ? `"${textValue.replace(/"/g, '""')}"` : textValue;
}

async function handle(state: MockState, req: Request, res: ServerResponse) {
  const url = new URL(req.url, "http://mock.local");
  const path = url.pathname;
  const method = req.method;
  const params = url.searchParams;
  advanceJobs(state);
  advanceQueue(state);

  if (!["GET", "HEAD", "OPTIONS"].includes(method) && req.headers["x-dltree-request"] !== "1") {
    throw new HttpError(403, "forbidden", "Missing X-DLTree-Request header.");
  }

  const authRequired = state.password !== "";
  const session = cookieSession(req);
  const authenticated = !authRequired || (session !== null && state.sessions.has(session));

  if (path === "/api/session") {
    if (method === "GET") return send(res, 200, { authRequired, authenticated, version: "0.1.0" });
    if (method === "POST") {
      const body = await readJson(req);
      if (!authRequired) return send(res, 204);
      const nowMs = Date.now();
      state.failures = state.failures.filter((at) => nowMs - at < 60_000);
      if (state.failures.length >= 5) {
        const retry = Math.ceil((60_000 - (nowMs - state.failures[0])) / 1000);
        throw new HttpError(429, "rate_limited", "Too many sign-in attempts.", { "Retry-After": String(retry) });
      }
      await sleep(400);
      if (body.password !== state.password) {
        state.failures.push(nowMs);
        throw new HttpError(401, "unauthorized", "Wrong password.");
      }
      const id = Math.random().toString(36).slice(2);
      state.sessions.add(id);
      return send(res, 204, undefined, { "Set-Cookie": `dltree_session=${id}; Path=/; HttpOnly; SameSite=Lax` });
    }
    if (method === "DELETE") {
      if (session) state.sessions.delete(session);
      return send(res, 204, undefined, { "Set-Cookie": "dltree_session=; Path=/; Max-Age=0" });
    }
  }

  if (!authenticated) throw new HttpError(401, "unauthorized", "Sign in first.");

  if (path === "/api/overview" && method === "GET") {
    await sleep(250);
    const active = state.works.filter((work) => !work.deleted);
    const latest = state.imports[0];
    return send(res, 200, {
      works: { active: active.length, removed: state.works.length - active.length },
      links: {
        active: active.reduce((sum, work) => sum + work.links.length, 0),
        activeBytes: active.reduce((sum, work) => sum + work.linkBytes, 0),
        par2: active.reduce((sum, work) => sum + work.par2LinkCount, 0),
        downloaded: active.reduce((sum, work) => sum + downloadedLinkCount(work), 0),
      },
      index: { revision: state.revision, entryCount: active.length, updatedAt: state.revisionAt },
      lastImport: latest ? publicImport(latest) : null,
      workIndex: {
        tokenRequired: state.tokens.length > 0 || state.envToken,
        tokenCount: state.tokens.length,
        envToken: state.envToken,
      },
      downloads: (({ running, queued, paused, pauseReason }) => ({ running, queued, paused, pauseReason }))(
        queueStatus(state),
      ),
    });
  }

  if (path === "/api/works" && method === "GET") {
    await sleep(200);
    return send(res, 200, worksQuery(state, params));
  }

  if (path === "/api/works/types" && method === "GET") {
    const status = params.get("status") ?? "active";
    const counts = new Map<string, number>();
    for (const work of state.works) {
      if (status === "active" && work.deleted) continue;
      if (status === "removed" && !work.deleted) continue;
      if (work.workType) counts.set(work.workType, (counts.get(work.workType) ?? 0) + 1);
    }
    const items = [...counts].map(([value, count]) => ({ value, count })).sort((a, b) => b.count - a.count);
    return send(res, 200, { items });
  }

  const workMatch = /^\/api\/works\/([^/]+)$/.exec(path);
  if (workMatch && method === "GET") {
    await sleep(250);
    const code = decodeURIComponent(workMatch[1]);
    const work =
      state.works.find((item) => item.code === code) ??
      state.works.find((item) => item.code.toLowerCase() === code.toLowerCase());
    if (!work) throw new HttpError(404, "not_found", "No work has this code.");
    return send(res, 200, workDetail(state, work));
  }

  if (path === "/api/imports" && method === "GET") {
    const { page, pageSize } = paging(params);
    return send(res, 200, pageOf(state.imports.map(publicImport), page, pageSize));
  }

  if (path === "/api/imports" && method === "POST") {
    const contentType = req.headers["content-type"] ?? "";
    const body = await readBody(req);
    const { fields, file } = parseMultipart(body, contentType);
    if (!file) throw new HttpError(400, "invalid_request", "The file field is required.");
    if (state.jobs.some((job) => job.status === "queued" || job.status === "running")) {
      throw new HttpError(409, "import_running", "Another import is running.");
    }
    if (!/\.(xlsx|sqlite3|db)$/i.test(file.name)) {
      throw new HttpError(415, "unsupported_file", "This is not a workbook or legacy database.");
    }
    const fullSync = fields.fullSync !== "false";
    const allowLargeRemoval = fields.allowLargeRemoval === "true";
    const job = startJob(state, file.name, file.size, { fullSync, allowLargeRemoval });
    return send(res, 202, { job: publicJob(job) });
  }

  const importMatch = /^\/api\/imports\/(\d+)(\/errors(\.csv)?)?$/.exec(path);
  if (importMatch && method === "GET") {
    const item = state.imports.find((entry) => entry.id === Number(importMatch[1]));
    if (!item) throw new HttpError(404, "not_found", "No import has this id.");
    if (!importMatch[2]) return send(res, 200, publicImport(item));
    if (importMatch[3]) {
      const rows = [
        "row_number,work_code,error_type,message,raw_value",
        ...item.rowErrors.map((error) =>
          [error.rowNumber, error.workCode, error.errorType, error.message, error.rawValue].map(csvCell).join(","),
        ),
      ];
      res.statusCode = 200;
      res.setHeader("Content-Type", "text/csv; charset=utf-8");
      res.setHeader("Content-Disposition", `attachment; filename="import-${item.id}-errors.csv"`);
      res.end(`﻿${rows.join("\r\n")}\r\n`);
      return;
    }
    const { page, pageSize } = paging(params);
    const type = params.get("type");
    const counts = new Map<string, number>();
    for (const error of item.rowErrors) counts.set(error.errorType, (counts.get(error.errorType) ?? 0) + 1);
    const filtered = type ? item.rowErrors.filter((error) => error.errorType === type) : item.rowErrors;
    return send(res, 200, {
      ...pageOf(filtered, page, pageSize),
      types: [...counts].map(([value, count]) => ({ value, count })).sort((a, b) => b.count - a.count),
    });
  }

  if (path === "/api/jobs" && method === "GET") {
    const activeOnly = params.get("active") === "true";
    const jobs = state.jobs.filter((job) => !activeOnly || job.status === "queued" || job.status === "running");
    return send(res, 200, { items: jobs.map(publicJob) });
  }

  const jobMatch = /^\/api\/jobs\/([^/]+)$/.exec(path);
  if (jobMatch && method === "GET") {
    const job = state.jobs.find((entry) => entry.id === jobMatch[1]);
    if (!job) throw new HttpError(404, "not_found", "No job has this id.");
    return send(res, 200, publicJob(job));
  }

  if (path === "/api/mega/status" && method === "GET") {
    await sleep(params.get("refresh") === "1" ? 900 : 300);
    state.mega.checkedAt = iso();
    return send(res, 200, state.mega);
  }

  if (path === "/api/mega/login" && method === "POST") {
    const body = await readJson(req);
    const email = typeof body.email === "string" ? body.email.trim() : "";
    const password = typeof body.password === "string" ? body.password : "";
    const authCode = typeof body.authCode === "string" ? body.authCode.trim() : null;
    if (!email || !password) throw new HttpError(400, "invalid_request", "Email and password are required.");
    if (state.mega.loggedIn) throw new HttpError(409, "mega_already_logged_in", "A MEGA session exists.");
    await sleep(2500);
    if (password === "wrong" || email !== state.megaAccount.email || password !== state.megaAccount.password) {
      throw new HttpError(400, "mega_login_failed", "Login failed: invalid email or password (EACCESS).");
    }
    if (!authCode) throw new HttpError(400, "mega_2fa_required", "This account needs a 2FA code.");
    if (!/^\d{6}$/.test(authCode) || authCode === "000000") {
      throw new HttpError(400, "mega_login_failed", "Login failed: invalid 2FA code.");
    }
    state.mega = {
      ...signedOutMega(),
      loggedIn: true,
      email,
      storage: { usedBytes: 7_301_444_403, totalBytes: 21_474_836_480 },
    };
    return send(res, 200, state.mega);
  }

  if (path === "/api/mega/logout" && method === "POST") {
    await sleep(1200);
    pauseForSignOut(state);
    state.mega = signedOutMega();
    return send(res, 200, state.mega);
  }

  if (path === "/api/settings") {
    if (method === "GET") return send(res, 200, state.settings);
    if (method === "PUT") {
      const body = await readJson(req);
      const unknown = Object.keys(body).filter((key) => key !== "import" && key !== "download");
      if (unknown.length || Object.keys(body).length === 0)
        throw new HttpError(400, "invalid_request", "Send import, download, or both.");
      const next = { ...state.settings };
      if (body.import !== undefined) {
        const percent = (body.import as { largeRemovalThresholdPercent?: unknown } | null)
          ?.largeRemovalThresholdPercent;
        if (typeof percent !== "number" || !Number.isInteger(percent) || percent < 1 || percent > 100) {
          throw new HttpError(400, "invalid_request", "largeRemovalThresholdPercent must be 1 to 100.");
        }
        next.import = { largeRemovalThresholdPercent: percent };
      }
      if (body.download !== undefined) next.download = downloadSettings(body.download);
      await sleep(300);
      state.settings = next;
      return send(res, 200, state.settings);
    }
  }

  if (path === "/api/tokens") {
    if (method === "GET") return send(res, 200, { items: state.tokens, envToken: state.envToken });
    if (method === "POST") {
      const body = await readJson(req);
      const name = typeof body.name === "string" ? body.name.trim() : "";
      if (name.length < 1 || name.length > 64)
        throw new HttpError(400, "invalid_request", "Name must be 1 to 64 characters.");
      const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789";
      const secret = Array.from({ length: 32 }, () => alphabet[Math.floor(Math.random() * alphabet.length)]).join("");
      const item = {
        id: Math.max(0, ...state.tokens.map((token) => token.id)) + 1,
        name,
        hint: secret.slice(-4),
        createdAt: iso(),
        lastUsedAt: null,
      };
      state.tokens.push(item);
      return send(res, 201, { token: `dlt_${secret}`, item });
    }
  }

  if (path === "/api/downloads/queue") {
    if (method === "GET") return send(res, 200, queueStatus(state));
    if (method === "PUT") {
      const body = await readJson(req);
      if (typeof body.paused !== "boolean")
        throw new HttpError(400, "invalid_request", "paused must be true or false.");
      setPaused(state, body.paused);
      return send(res, 200, queueStatus(state));
    }
  }

  if (path === "/api/downloads/folder-preview" && method === "GET") {
    await sleep(120);
    const template = params.get("template") ?? state.settings.download.folderTemplate;
    const problem = templateProblem(template);
    if (problem) throw new HttpError(400, "invalid_request", problem);
    const code = params.get("code");
    const work = (code ? findWorkByCode(state, code) : undefined) ?? exampleWork;
    return send(res, 200, { folder: renderFolder(template, work) });
  }

  if (path === "/api/downloads") {
    if (method === "GET") {
      const { page, pageSize } = paging(params);
      const view = params.get("view") ?? "active";
      if (!["active", "history", "unresolved"].includes(view))
        throw new HttpError(400, "invalid_request", "Unknown view.");
      const status = params.get("status");
      if (status && (view !== "history" || !["completed", "failed", "canceled"].includes(status)))
        throw new HttpError(400, "invalid_request", "Unknown status.");
      await sleep(150);
      return send(
        res,
        200,
        pageOf(listDownloads(state, view, params.get("work"), status).map(summary), page, pageSize),
      );
    }
    if (method === "POST") {
      const body = await readJson(req);
      await sleep(350);
      return send(res, 202, requestDownloads(state, body));
    }
  }

  const downloadMatch = /^\/api\/downloads\/([^/]+)(?:\/(cancel|retry))?$/.exec(path);
  if (downloadMatch) {
    const id = /^\d+$/.test(downloadMatch[1]) ? Number(downloadMatch[1]) : -1;
    const action = downloadMatch[2];
    if (!action && method === "GET") return send(res, 200, publicDownload(findDownload(state, id)));
    if (action === "cancel" && method === "POST") return send(res, 200, publicDownload(cancelDownload(state, id)));
    if (action === "retry" && method === "POST") return send(res, 200, publicDownload(retryDownload(state, id)));
  }

  const tokenMatch = /^\/api\/tokens\/(\d+)$/.exec(path);
  if (tokenMatch && method === "DELETE") {
    const index = state.tokens.findIndex((token) => token.id === Number(tokenMatch[1]));
    if (index < 0) throw new HttpError(404, "not_found", "No token has this id.");
    state.tokens.splice(index, 1);
    return send(res, 204);
  }

  throw new HttpError(404, "not_found", "No such route.");
}

export function mockAdminApi(): Plugin {
  const state = createState();
  return {
    name: "dltree:mock-admin-api",
    apply: "serve",
    configureServer(server) {
      server.config.logger.info(
        "  DLTree mock Admin API on /api (sign-in password: " + (state.password || "none") + ")",
      );
      server.middlewares.use((req, res, next) => {
        if (!req.url?.startsWith("/api/") && req.url !== "/api") return next();
        handle(state, req as Request, res).catch((error: unknown) => {
          if (error instanceof HttpError) {
            send(res, error.status, { error: { code: error.code, message: error.message } }, error.headers);
            return;
          }
          server.config.logger.error(String(error));
          send(res, 500, { error: { code: "internal", message: "The mock hit an error." } });
        });
      });
    },
  };
}
