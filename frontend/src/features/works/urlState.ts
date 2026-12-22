import type { SortOrder, WorkDownloadFilter, WorkListQuery, WorkSort, WorkStatus } from "@/lib/api";

// The Works list state lives in the URL query so Back, reload, and shared
// links restore the view. Defaults are left out of the URL.

export const workSorts: readonly WorkSort[] = ["code", "title", "circle", "saleDate", "size", "updated"];
export const workStatuses: readonly WorkStatus[] = ["active", "removed", "all"];
export const downloadFilters: readonly WorkDownloadFilter[] = ["none", "partial", "complete", "active"];
export const pageSizes = [25, 50, 100] as const;
export type PageSize = (typeof pageSizes)[number];

export type WorksState = {
  q: string;
  status: WorkStatus;
  type: string | null;
  circle: string | null;
  voiceActor: string | null;
  download: WorkDownloadFilter | null;
  sort: WorkSort;
  order: SortOrder;
  page: number;
  pageSize: PageSize;
  /** The code shown in the detail drawer. */
  work: string | null;
};

/** `updated` lists newest first by default; every other sort ascends. */
export function defaultOrder(sort: WorkSort): SortOrder {
  return sort === "updated" ? "desc" : "asc";
}

export const defaultWorksState: WorksState = {
  q: "",
  status: "active",
  type: null,
  circle: null,
  voiceActor: null,
  download: null,
  sort: "code",
  order: "asc",
  page: 1,
  pageSize: 50,
  work: null,
};

function oneOf<T extends string | number>(value: unknown, allowed: readonly T[]): T | undefined {
  return allowed.includes(value as T) ? (value as T) : undefined;
}

function text(params: URLSearchParams, key: string): string | null {
  const value = params.get(key);
  if (value === null) return null;
  const trimmed = value.trim();
  return trimmed ? trimmed : null;
}

/** Reads the state from a query string; unknown or invalid values fall back to the defaults. */
export function parseWorksQuery(search: string): WorksState {
  const params = new URLSearchParams(search);
  const sort = oneOf(params.get("sort"), workSorts) ?? defaultWorksState.sort;
  const order = oneOf(params.get("order"), ["asc", "desc"] as const) ?? defaultOrder(sort);
  const pageText = params.get("page");
  const page = pageText && /^\d+$/.test(pageText) ? Math.max(1, Number(pageText)) : 1;
  const pageSizeText = params.get("pageSize");
  const pageSize = (pageSizeText ? oneOf(Number(pageSizeText), pageSizes) : undefined) ?? defaultWorksState.pageSize;
  return {
    q: params.get("q") ?? "",
    status: oneOf(params.get("status"), workStatuses) ?? defaultWorksState.status,
    type: text(params, "type"),
    circle: text(params, "circle"),
    voiceActor: text(params, "voiceActor"),
    download: oneOf(params.get("download"), downloadFilters) ?? null,
    sort,
    order,
    page: Number.isSafeInteger(page) ? page : 1,
    pageSize,
    work: text(params, "work"),
  };
}

/** Writes the state as a query string ("" or "?..."), leaving out every default. */
export function serializeWorksQuery(state: WorksState): string {
  const params = new URLSearchParams();
  if (state.q.trim()) params.set("q", state.q);
  if (state.status !== defaultWorksState.status) params.set("status", state.status);
  if (state.type) params.set("type", state.type);
  if (state.circle) params.set("circle", state.circle);
  if (state.voiceActor) params.set("voiceActor", state.voiceActor);
  if (state.download) params.set("download", state.download);
  if (state.sort !== defaultWorksState.sort) params.set("sort", state.sort);
  if (state.order !== defaultOrder(state.sort)) params.set("order", state.order);
  if (state.page > 1) params.set("page", String(state.page));
  if (state.pageSize !== defaultWorksState.pageSize) params.set("pageSize", String(state.pageSize));
  if (state.work) params.set("work", state.work);
  const query = params.toString();
  return query ? `?${query}` : "";
}

/** Fields whose change shows a different list, so the pager returns to page 1. */
const listFields = ["q", "status", "type", "circle", "voiceActor", "download", "sort", "order", "pageSize"] as const;

/**
 * Applies a change. A change to any list field resets the page to 1 unless
 * the change sets the page itself; a new sort without an order takes that
 * sort's default order.
 */
export function updateWorksState(state: WorksState, change: Partial<WorksState>): WorksState {
  const next = { ...state, ...change };
  if (change.sort !== undefined && change.order === undefined && change.sort !== state.sort) {
    next.order = defaultOrder(change.sort);
  }
  const listChanged = listFields.some((field) => next[field] !== state[field]);
  if (listChanged && change.page === undefined) next.page = 1;
  return next;
}

/** The `GET /api/works` parameters for the state; defaults are left to the server. */
export function worksApiQuery(state: WorksState): WorkListQuery {
  const query: WorkListQuery = { page: state.page, pageSize: state.pageSize };
  if (state.q.trim()) query.q = state.q.trim();
  if (state.status !== "active") query.status = state.status;
  if (state.type) query.type = state.type;
  if (state.circle) query.circle = state.circle;
  if (state.voiceActor) query.voiceActor = state.voiceActor;
  if (state.download) query.download = state.download;
  if (state.sort !== "code") query.sort = state.sort;
  if (state.order !== defaultOrder(state.sort)) query.order = state.order;
  return query;
}

/** The state's filters alone: two states with the same key match the same works. */
export function worksFilterKey(state: WorksState): string {
  return JSON.stringify([state.q.trim(), state.status, state.type, state.circle, state.voiceActor, state.download]);
}

export type PagerItem = number | "gap";

/**
 * Page numbers to show: the first, the last, and the current page with one
 * neighbor each side; a single hidden page is shown instead of a gap.
 */
export function pagerItems(current: number, totalPages: number): PagerItem[] {
  if (totalPages <= 1) return [1];
  const pages = new Set([1, totalPages, current - 1, current, current + 1]);
  const sorted = [...pages].filter((page) => page >= 1 && page <= totalPages).sort((a, b) => a - b);
  const items: PagerItem[] = [];
  let previous = 0;
  for (const page of sorted) {
    if (page - previous === 2) items.push(previous + 1);
    else if (page - previous > 2) items.push("gap");
    items.push(page);
    previous = page;
  }
  return items;
}
