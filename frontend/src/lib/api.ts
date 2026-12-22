// Typed client for the Admin API (docs/design/admin-api.md). Pages call these
// functions; nothing else in src/ talks to the network.

// ---------- Shapes ----------

export type Session = { authRequired: boolean; authenticated: boolean; version: string };

export type Overview = {
  works: { active: number; removed: number };
  /** `downloaded` counts links that are not .par2 files; `par2` counts .par2 files. */
  links: { active: number; activeBytes: number; par2: number; downloaded: number };
  index: { revision: number; entryCount: number; updatedAt: string | null };
  lastImport: ImportSummary | null;
  workIndex: { tokenRequired: boolean; tokenCount: number; envToken: boolean };
  downloads: { running: number; queued: number; paused: boolean; pauseReason: PauseReason | null };
};

export type Paged<T> = { items: T[]; total: number; page: number; pageSize: number };

export type WorkStatus = "active" | "removed" | "all";
export type WorkSort = "code" | "title" | "circle" | "saleDate" | "size" | "updated";
export type SortOrder = "asc" | "desc";
export type WorkDownloadFilter = "none" | "partial" | "complete" | "active";

export type WorkListItem = {
  code: string;
  title: string | null;
  circle: string | null;
  voiceActors: string[];
  workType: string | null;
  saleDate: string | null;
  sizeBytes: number | null;
  linkCount: number;
  linkBytes: number;
  /** Links that are .par2 files. */
  par2LinkCount: number;
  /** Downloaded links that are not .par2 files. */
  downloadedLinkCount: number;
  downloadActive: boolean;
  deleted: boolean;
  updatedAt: string;
};

export type WorkListQuery = {
  q?: string;
  status?: WorkStatus;
  type?: string;
  circle?: string;
  voiceActor?: string;
  download?: WorkDownloadFilter;
  sort?: WorkSort;
  order?: SortOrder;
  page?: number;
  pageSize?: number;
};

export type ValueCount = { value: string; count: number };

export type SizeField = { raw: string | null; bytes: number | null };

export type WorkLink = {
  id: number;
  group: string;
  order: number;
  fileName: string | null;
  sizeBytes: number | null;
  url: string;
  /** A .par2 file: left out of a request unless named. */
  par2: boolean;
  downloadedAt: string | null;
  activeDownload: { downloadId: number; itemId: number; status: "queued" | "running"; doneBytes: number } | null;
};

export type WorkDetail = {
  code: string;
  title: string | null;
  circle: string | null;
  voiceActors: string[];
  voiceActorsRaw: string | null;
  tags: string | null;
  workType: string | null;
  saleDate: string | null;
  note: string | null;
  archiveSize: SizeField;
  mp3Size: SizeField;
  sizeBytes: number | null;
  linkCount: number;
  linkBytes: number;
  par2LinkCount: number;
  downloadedLinkCount: number;
  deleted: boolean;
  deletedAt: string | null;
  firstImportId: number | null;
  lastImportId: number | null;
  changedRevision: number | null;
  createdAt: string;
  updatedAt: string;
  links: WorkLink[];
};

export type ImportStatus = "running" | "completed" | "failed";
export type ImportErrorCode =
  "unreadable_file" | "missing_columns" | "empty_source" | "large_removal" | "canceled" | "interrupted" | "internal";

export type ImportStats = {
  totalRows: number;
  inserted: number;
  updated: number;
  unchanged: number;
  restored: number;
  removed: number;
  linkSetsChanged: number;
  errors: number;
  indexChanged: number;
};

export type ImportSummary = {
  id: number;
  sourceKind: "xlsx" | "legacy_sqlite";
  sourceName: string;
  sourceSize: number | null;
  trigger: "web" | "cli" | string;
  fullSync: boolean;
  allowLargeRemoval: boolean;
  status: ImportStatus;
  errorCode: ImportErrorCode | string | null;
  message: string | null;
  startedAt: string;
  finishedAt: string | null;
  stats: ImportStats;
};

export type RowError = {
  id: number;
  rowNumber: number | null;
  workCode: string | null;
  errorType: string;
  message: string;
  rawValue: string | null;
};

export type RowErrorPage = Paged<RowError> & { types: ValueCount[] };

export type JobStatus = "queued" | "running" | "completed" | "failed";
export type JobPhase = "reading" | "applying" | "removing" | "finishing";

export type Job = {
  id: string;
  kind: "import";
  status: JobStatus;
  sourceName: string;
  importId: number | null;
  progress: { phase: JobPhase; done: number; total: number | null } | null;
  error: { code: string; message: string } | null;
  createdAt: string;
  startedAt: string | null;
  finishedAt: string | null;
};

export type MegaCommand = "whoami" | "login" | "logout" | "df" | "version" | "get" | "transfers";

export type MegaStatus = {
  installed: boolean;
  version: string | null;
  commands: Record<MegaCommand, string | null>;
  loggedIn: boolean;
  email: string | null;
  storage: { usedBytes: number; totalBytes: number } | null;
  checkedAt: string;
  message: string | null;
};

export type DownloadSettings = { concurrency: number; folderTemplate: string; minFreeMB: number };

export type Settings = { import: { largeRemovalThresholdPercent: number }; download: DownloadSettings };

/** `PUT /api/settings`: a section left out keeps its stored values. */
export type SettingsUpdate = Partial<Settings>;

export type PauseReason = "manual" | "disk_space" | "mega_quota" | "mega_unavailable" | "mega_signed_out";

export type QueueStatus = {
  available: boolean;
  message: string | null;
  paused: boolean;
  pauseReason: PauseReason | null;
  concurrency: number;
  running: number;
  queued: number;
  pendingBytes: number;
  disk: { freeBytes: number; totalBytes: number; minFreeBytes: number } | null;
};

export type DownloadStatus = "queued" | "running" | "completed" | "failed" | "canceled";
export type DownloadErrorCode = "link_removed" | "link_unavailable" | "mega_failed" | "stalled";

export type DownloadCounts = Record<"total" | DownloadStatus, number>;

export type DownloadSummary = {
  id: number;
  workCode: string;
  workTitle: string | null;
  folder: string;
  status: DownloadStatus;
  counts: DownloadCounts;
  /** The failed items' error codes, each once, in item order. */
  errorCodes: (DownloadErrorCode | string)[];
  totalBytes: number;
  doneBytes: number;
  createdAt: string;
  startedAt: string | null;
  finishedAt: string | null;
};

export type DownloadItem = {
  id: number;
  linkId: number;
  position: number;
  fileName: string | null;
  sizeBytes: number | null;
  status: DownloadStatus;
  doneBytes: number;
  attempts: number;
  exitCode: number | null;
  errorCode: DownloadErrorCode | string | null;
  message: string | null;
  startedAt: string | null;
  finishedAt: string | null;
};

export type Download = DownloadSummary & { items: DownloadItem[] };

/** `unresolved`: failed downloads that a retry can still help. */
export type DownloadView = "active" | "history" | "unresolved";
/** The results `view=history` can be narrowed to. */
export type DownloadResult = Extract<DownloadStatus, "completed" | "failed" | "canceled">;

export type DownloadListQuery = {
  view?: DownloadView;
  status?: DownloadResult;
  work?: string;
  page?: number;
  pageSize?: number;
};

export type DownloadRequest = { works: { code: string; linkIds: number[] | null }[] };

export type SkipReason = "already_downloaded" | "already_queued" | "no_links";

export type DownloadRequestResult = {
  downloads: DownloadSummary[];
  skipped: { code: string; reason: SkipReason | string }[];
};

export type ApiToken = { id: number; name: string; hint: string; createdAt: string; lastUsedAt: string | null };

// ---------- Errors ----------

/** Codes the client itself assigns when no API error body is available. */
export type ClientErrorCode = "network" | "aborted" | "bad_response";

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  /** Seconds from a `Retry-After` header, when the server sent one. */
  readonly retryAfter: number | null;

  constructor(status: number, code: string, message: string, retryAfter: number | null = null) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

const statusCodes: Record<number, string> = {
  400: "invalid_request",
  401: "unauthorized",
  403: "forbidden",
  404: "not_found",
  409: "conflict",
  413: "payload_too_large",
  415: "unsupported_file",
  429: "rate_limited",
  503: "unavailable",
  504: "timeout",
  507: "insufficient_storage",
};

function parseRetryAfter(value: string | null): number | null {
  if (!value) return null;
  const seconds = Number(value.trim());
  if (Number.isFinite(seconds) && seconds >= 0) return Math.ceil(seconds);
  const date = Date.parse(value);
  if (Number.isNaN(date)) return null;
  return Math.max(0, Math.ceil((date - Date.now()) / 1000));
}

/**
 * Builds the ApiError for a non-2xx response from its status, body text, and
 * `Retry-After` header. A body in the shared error shape gives the code and
 * message; anything else (a proxy page, an empty body) falls back to a code
 * derived from the status so the UI can still say something sensible.
 */
export function apiErrorFromResponse(status: number, bodyText: string, retryAfter: string | null = null): ApiError {
  let code = statusCodes[status] ?? (status >= 500 ? "internal" : "bad_response");
  let message = "";
  if (bodyText) {
    try {
      const body: unknown = JSON.parse(bodyText);
      const error = (body as { error?: unknown } | null)?.error;
      if (error && typeof error === "object") {
        const { code: bodyCode, message: bodyMessage } = error as { code?: unknown; message?: unknown };
        if (typeof bodyCode === "string" && bodyCode) code = bodyCode;
        if (typeof bodyMessage === "string") message = bodyMessage;
      }
    } catch {
      // Not JSON: keep the status-derived code.
    }
  }
  return new ApiError(status, code, message, parseRetryAfter(retryAfter));
}

/** Wraps a failure that never produced a response (offline, DNS, abort). */
export function apiErrorFromFailure(error: unknown): ApiError {
  if (error instanceof ApiError) return error;
  if (error instanceof DOMException && error.name === "AbortError") return new ApiError(0, "aborted", "");
  return new ApiError(0, "network", "");
}

/**
 * Codes whose server message carries the specific detail the user needs, such
 * as MEGAcmd's refusal or "would remove N of M works". Others show the
 * translated text for the code.
 */
const detailCodes = new Set([
  "invalid_request",
  "mega_login_failed",
  "large_removal",
  "missing_columns",
  "insufficient_storage",
  "downloads_unavailable",
]);

/** Codes with their own translated message under `errors.<code>`. */
export const knownErrorCodes = [
  "network",
  "unauthorized",
  "forbidden",
  "not_found",
  "conflict",
  "import_running",
  "payload_too_large",
  "unsupported_file",
  "rate_limited",
  "internal",
  "unavailable",
  "timeout",
  "invalid_request",
  "bad_response",
  "mega_2fa_required",
  "mega_login_failed",
  "mega_already_logged_in",
  "mega_unavailable",
  "mega_timeout",
  "unreadable_file",
  "missing_columns",
  "empty_source",
  "large_removal",
  "canceled",
  "interrupted",
  "downloads_unavailable",
  "insufficient_storage",
] as const;

export type KnownErrorCode = (typeof knownErrorCodes)[number];

export type ErrorDescription =
  | { kind: "message"; text: string }
  | { kind: "key"; key: `errors.${KnownErrorCode}` | "errors.unknown"; seconds?: number };

/**
 * Decides what the UI says for an error: the server's own sanitized message
 * for codes whose message is the point, otherwise a translation key for the
 * code, and a generic key as the last resort.
 */
export function describeError(error: unknown): ErrorDescription {
  const apiError = error instanceof ApiError ? error : apiErrorFromFailure(error);
  if (detailCodes.has(apiError.code) && apiError.message.trim()) {
    return { kind: "message", text: apiError.message.trim() };
  }
  if ((knownErrorCodes as readonly string[]).includes(apiError.code)) {
    const key = `errors.${apiError.code as KnownErrorCode}` as const;
    if (apiError.code === "rate_limited" && apiError.retryAfter !== null) {
      return { kind: "key", key, seconds: apiError.retryAfter };
    }
    return { kind: "key", key };
  }
  if (apiError.message.trim()) return { kind: "message", text: apiError.message.trim() };
  return { kind: "key", key: "errors.unknown" };
}

// ---------- Transport ----------

/** Fired on any 401 outside the sign-in call, so the session gate can react. */
export const UNAUTHORIZED_EVENT = "dltree:unauthorized";

type Query = Record<string, string | number | boolean | null | undefined>;

export function queryString(query: Query | undefined): string {
  if (!query) return "";
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === "") continue;
    params.set(key, String(value));
  }
  const text = params.toString();
  return text ? `?${text}` : "";
}

type RequestOptions = {
  method?: "GET" | "POST" | "PUT" | "DELETE";
  query?: Query;
  body?: unknown;
  signal?: AbortSignal;
  /** Leave a 401 to the caller instead of sending the user to sign in. */
  skipAuthRedirect?: boolean;
};

function signalUnauthorized(error: ApiError, options: { skipAuthRedirect?: boolean }) {
  if (error.status === 401 && !options.skipAuthRedirect) {
    window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
  }
}

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const method = options.method ?? "GET";
  const headers: Record<string, string> = { Accept: "application/json" };
  if (method !== "GET") headers["X-DLTree-Request"] = "1";
  let body: string | undefined;
  if (options.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(options.body);
  }
  let response: Response;
  try {
    response = await fetch(`${path}${queryString(options.query)}`, {
      method,
      headers,
      body,
      signal: options.signal,
      credentials: "same-origin",
    });
  } catch (error) {
    throw apiErrorFromFailure(error);
  }
  if (!response.ok) {
    const text = await response.text().catch(() => "");
    const error = apiErrorFromResponse(response.status, text, response.headers.get("Retry-After"));
    signalUnauthorized(error, options);
    throw error;
  }
  if (response.status === 204) return undefined as T;
  try {
    return (await response.json()) as T;
  } catch {
    throw new ApiError(response.status, "bad_response", "");
  }
}

// ---------- Routes ----------

export const api = {
  session: () => request<Session>("/api/session", { skipAuthRedirect: true }),
  signIn: (password: string) =>
    request<void>("/api/session", { method: "POST", body: { password }, skipAuthRedirect: true }),
  signOut: () => request<void>("/api/session", { method: "DELETE", skipAuthRedirect: true }),

  overview: (signal?: AbortSignal) => request<Overview>("/api/overview", { signal }),

  works: (query: WorkListQuery, signal?: AbortSignal) => request<Paged<WorkListItem>>("/api/works", { query, signal }),
  workTypes: (status: WorkStatus, signal?: AbortSignal) =>
    request<{ items: ValueCount[] }>("/api/works/types", { query: { status }, signal }),
  work: (code: string, signal?: AbortSignal) =>
    request<WorkDetail>(`/api/works/${encodeURIComponent(code)}`, { signal }),

  imports: (page: number, pageSize: number, signal?: AbortSignal) =>
    request<Paged<ImportSummary>>("/api/imports", { query: { page, pageSize }, signal }),
  import: (id: number, signal?: AbortSignal) => request<ImportSummary>(`/api/imports/${id}`, { signal }),
  importErrors: (id: number, query: { page: number; pageSize: number; type?: string }, signal?: AbortSignal) =>
    request<RowErrorPage>(`/api/imports/${id}/errors`, { query, signal }),
  importErrorsCsvUrl: (id: number) => `/api/imports/${id}/errors.csv`,

  jobs: (activeOnly: boolean, signal?: AbortSignal) =>
    request<{ items: Job[] }>("/api/jobs", { query: { active: activeOnly ? "true" : undefined }, signal }),
  job: (id: string, signal?: AbortSignal) => request<Job>(`/api/jobs/${encodeURIComponent(id)}`, { signal }),

  megaStatus: (refresh = false, signal?: AbortSignal) =>
    request<MegaStatus>("/api/mega/status", { query: { refresh: refresh ? 1 : undefined }, signal }),
  megaLogin: (body: { email: string; password: string; authCode: string | null }) =>
    request<MegaStatus>("/api/mega/login", { method: "POST", body }),
  megaLogout: () => request<MegaStatus>("/api/mega/logout", { method: "POST" }),

  settings: (signal?: AbortSignal) => request<Settings>("/api/settings", { signal }),
  saveSettings: (settings: SettingsUpdate) => request<Settings>("/api/settings", { method: "PUT", body: settings }),

  downloadQueue: (signal?: AbortSignal) => request<QueueStatus>("/api/downloads/queue", { signal }),
  setQueuePaused: (paused: boolean) =>
    request<QueueStatus>("/api/downloads/queue", { method: "PUT", body: { paused } }),
  downloads: (query: DownloadListQuery, signal?: AbortSignal) =>
    request<Paged<DownloadSummary>>("/api/downloads", { query, signal }),
  download: (id: number, signal?: AbortSignal) => request<Download>(`/api/downloads/${id}`, { signal }),
  requestDownloads: (body: DownloadRequest) =>
    request<DownloadRequestResult>("/api/downloads", { method: "POST", body }),
  cancelDownload: (id: number) => request<Download>(`/api/downloads/${id}/cancel`, { method: "POST" }),
  retryDownload: (id: number) => request<Download>(`/api/downloads/${id}/retry`, { method: "POST" }),
  folderPreview: (query: { template?: string; code?: string }, signal?: AbortSignal) =>
    request<{ folder: string }>("/api/downloads/folder-preview", { query, signal }),

  tokens: (signal?: AbortSignal) => request<{ items: ApiToken[]; envToken: boolean }>("/api/tokens", { signal }),
  createToken: (name: string) =>
    request<{ token: string; item: ApiToken }>("/api/tokens", { method: "POST", body: { name } }),
  revokeToken: (id: number) => request<void>(`/api/tokens/${id}`, { method: "DELETE" }),
};

export type UploadOptions = { fullSync: boolean; allowLargeRemoval: boolean };

export type Upload = {
  /** Resolves with the started job once the server accepts the file (202). */
  done: Promise<Job>;
  abort: () => void;
};

/**
 * `POST /api/imports` through XMLHttpRequest, because fetch reports no upload
 * progress. `onProgress` receives a fraction from 0 to 1.
 */
export function uploadImport(file: File, options: UploadOptions, onProgress: (fraction: number) => void): Upload {
  const xhr = new XMLHttpRequest();
  const done = new Promise<Job>((resolve, reject) => {
    const form = new FormData();
    form.append("file", file, file.name);
    form.append("fullSync", String(options.fullSync));
    form.append("allowLargeRemoval", String(options.allowLargeRemoval));
    xhr.open("POST", "/api/imports");
    xhr.setRequestHeader("X-DLTree-Request", "1");
    xhr.setRequestHeader("Accept", "application/json");
    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable && event.total > 0) onProgress(event.loaded / event.total);
    };
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          const body = JSON.parse(xhr.responseText) as { job: Job };
          onProgress(1);
          resolve(body.job);
        } catch {
          reject(new ApiError(xhr.status, "bad_response", ""));
        }
        return;
      }
      const error = apiErrorFromResponse(xhr.status, xhr.responseText, xhr.getResponseHeader("Retry-After"));
      signalUnauthorized(error, {});
      reject(error);
    };
    xhr.onerror = () => reject(new ApiError(0, "network", ""));
    xhr.onabort = () => reject(new ApiError(0, "aborted", ""));
    xhr.send(form);
  });
  return { done, abort: () => xhr.abort() };
}
