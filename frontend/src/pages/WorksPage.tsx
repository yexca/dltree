import { ArrowDownWideNarrow, ArrowUpNarrowWide, Search, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useActiveJob } from "@/app/jobs";
import { navigate, useSearch } from "@/app/router";
import { EmptyState, ErrorCard } from "@/components/feedback";
import { PageColumn, PageHeader } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { IconButton } from "@/components/ui/icon-button";
import { hasOpenLayer } from "@/components/ui/layer";
import { NativeSelect } from "@/components/ui/input";
import { Segmented, filterChipClassName } from "@/components/ui/segmented";
import { Sheet } from "@/components/ui/sheet";
import { useToast } from "@/components/ui/toast";
import { useQueue } from "@/features/downloads/queue";
import { RequestDialog } from "@/features/downloads/RequestDialog";
import { queueActivityKey, queueHeld } from "@/features/downloads/state";
import { Pager } from "@/features/works/Pager";
import { FOCUS_SEARCH_EVENT, takeSearchFocusRequest } from "@/features/works/searchFocus";
import {
  addWorks,
  emptySelection,
  matchingPages,
  matchingPageSize,
  pageSelection,
  refreshRows,
  removeCodes,
  selectionLimit,
  togglePage,
  toggleWork,
  type Selection,
  type SelectionChange,
} from "@/features/works/selection";
import { SelectionBar } from "@/features/works/SelectionBar";
import {
  downloadFilters,
  pageSizes,
  parseWorksQuery,
  serializeWorksQuery,
  updateWorksState,
  workSorts,
  worksApiQuery,
  worksFilterKey,
  type PageSize,
  type WorksState,
} from "@/features/works/urlState";
import { WorkDrawer } from "@/features/works/WorkDrawer";
import { WorksTable } from "@/features/works/WorksTable";
import { api, type WorkDownloadFilter, type WorkSort, type WorkStatus } from "@/lib/api";
import { useErrorText } from "@/lib/errorText";
import { formatNumber } from "@/lib/format";
import { useDebounced, useMediaQuery, useOnChange, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

const wideQuery = "(min-width: 1280px)";

export function WorksPage() {
  const { t } = useTranslation();
  const search = useSearch();
  const state = parseWorksQuery(search);
  const wide = useMediaQuery(wideQuery);
  const lng = locale();

  const stateRef = useRef(state);
  stateRef.current = state;
  const update = useCallback((change: Partial<WorksState>, options: { replace?: boolean } = {}) => {
    const next = updateWorksState(stateRef.current, change);
    navigate(`/works${serializeWorksQuery(next)}`, options);
  }, []);

  // Search text: typed locally, written to the URL 250 ms after typing stops.
  const [text, setText] = useState(state.q);
  const pushed = useRef(state.q);
  const debounced = useDebounced(text, 250);
  useEffect(() => {
    if (debounced === stateRef.current.q) return;
    pushed.current = debounced;
    update({ q: debounced }, { replace: true });
  }, [debounced, update]);
  useEffect(() => {
    // Back, a link, or a cleared filter changed q: show it.
    if (state.q !== pushed.current) {
      pushed.current = state.q;
      setText(state.q);
    }
  }, [state.q]);

  const searchRef = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const focus = () => {
      if (takeSearchFocusRequest()) searchRef.current?.focus();
    };
    focus();
    window.addEventListener(FOCUS_SEARCH_EVENT, focus);
    return () => window.removeEventListener(FOCUS_SEARCH_EVENT, focus);
  }, []);

  const types = useQuery(`types:${state.status}`, (signal) => api.workTypes(state.status, signal));
  const apiQuery = worksApiQuery(state);
  const list = useQuery(`works:${JSON.stringify(apiQuery)}`, (signal) => api.works(apiQuery, signal));
  const total = list.data?.total;
  const pageItems = list.data?.items;

  // An import changes the works, and the queue their download state.
  const { active: job } = useActiveJob();
  const queue = useQueue();
  useOnChange(job?.id ?? "", () => {
    list.reload();
    types.reload();
  });
  useOnChange(queueActivityKey(queue.status), list.reload);

  // The selection lives here, in memory, across pages and filters.
  const toast = useToast();
  const errorText = useErrorText();
  const [selection, setSelection] = useState<Selection>(emptySelection);
  const selectionRef = useRef(selection);
  selectionRef.current = selection;
  const [requesting, setRequesting] = useState(false);
  useEffect(() => {
    if (pageItems) setSelection((current) => refreshRows(current, pageItems));
  }, [pageItems]);
  const applySelection = (change: SelectionChange) => {
    setSelection(change.selection);
    if (change.capped) toast.warning(t("works.select.cap", { count: selectionLimit }));
  };

  // Once the whole page is selected, the works on the other pages are on offer too.
  const [selectingAll, setSelectingAll] = useState(false);
  /** The works last read for this, so it is not offered while they are all selected. */
  const [matches, setMatches] = useState<{ key: string; codes: string[] } | null>(null);
  const matchKey = `${worksFilterKey(state)}:${total}`;
  const offerAll =
    pageItems !== undefined &&
    total !== undefined &&
    !list.stale &&
    total > pageItems.length &&
    pageSelection(selection, pageItems) === "all" &&
    selection.size < selectionLimit &&
    !(matches?.key === matchKey && matches.codes.every((code) => selection.has(code)));
  const selectAll = async () => {
    setSelectingAll(true);
    try {
      const pages = await Promise.all(
        matchingPages(total ?? 0).map((page) => api.works({ ...apiQuery, page, pageSize: matchingPageSize })),
      );
      const works = pages.flatMap((page) => page.items).slice(0, selectionLimit);
      applySelection(addWorks(selectionRef.current, works));
      setMatches({ key: matchKey, codes: works.map((work) => work.code) });
    } catch (caught) {
      toast.error(errorText(caught));
    } finally {
      setSelectingAll(false);
    }
  };
  const afterRequest = () => {
    list.reload();
    queue.refresh();
  };

  // A page past the end (after a filter shrank the list) moves to the last page.
  useEffect(() => {
    if (total === undefined || list.loading) return;
    const last = Math.max(1, Math.ceil(total / state.pageSize));
    if (state.page > last) update({ page: last }, { replace: true });
  }, [total, list.loading, state.page, state.pageSize, update]);

  const sortLabels: Record<WorkSort, string> = {
    code: t("works.sort.code"),
    title: t("works.sort.title"),
    circle: t("works.sort.circle"),
    saleDate: t("works.sort.saleDate"),
    size: t("works.sort.size"),
    updated: t("works.sort.updated"),
  };

  // Esc closes the side panel; the narrow sheet handles Esc itself.
  const drawerOpen = wide && state.work !== null;
  useEffect(() => {
    if (!drawerOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented || hasOpenLayer()) return;
      update({ work: null });
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [drawerOpen, update]);

  const selectWork = (code: string) => update({ work: code }, { replace: state.work !== null });
  const closeWork = () => update({ work: null });
  const onSort = (sort: WorkSort) =>
    sort === state.sort ? update({ order: state.order === "asc" ? "desc" : "asc" }) : update({ sort });

  const hasFilters = Boolean(state.q.trim() || state.type || state.circle || state.voiceActor || state.download);
  const downloadLabels: Record<WorkDownloadFilter, string> = {
    none: t("works.downloadFilter.none"),
    partial: t("works.downloadFilter.partial"),
    complete: t("works.downloadFilter.complete"),
    active: t("works.downloadFilter.active"),
  };
  const typeOptions = types.data?.items ?? [];
  const typeMissing = state.type !== null && !typeOptions.some((item) => item.value === state.type);

  const drawer = state.work ? (
    <WorkDrawer
      key={state.work}
      code={state.work}
      onClose={closeWork}
      onFilter={(change) =>
        update({ circle: change.circle ?? state.circle, voiceActor: change.voiceActor ?? state.voiceActor })
      }
      onRequested={afterRequest}
    />
  ) : null;

  return (
    <PageColumn className="flex min-w-0 gap-4">
      <div className="min-w-0 flex-1">
        <PageHeader title={t("works.title")} />
        <div className="flex flex-wrap items-center gap-2">
          <div className="search-field flex h-[var(--control-height)] w-full min-w-0 items-center gap-2 rounded-[var(--control-radius)] border border-input bg-card px-3 sm:w-72 sm:flex-none">
            <Search className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <input
              ref={searchRef}
              type="search"
              value={text}
              onChange={(event) => setText(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Escape" && text) {
                  event.preventDefault();
                  setText("");
                }
              }}
              placeholder={t("works.searchPlaceholder")}
              aria-label={t("works.search")}
              className="h-full min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground/80 [&::-webkit-search-cancel-button]:hidden"
            />
            {text ? (
              <button
                type="button"
                onClick={() => {
                  setText("");
                  searchRef.current?.focus();
                }}
                aria-label={t("works.clearSearch")}
                title={t("works.clearSearch")}
                className="rounded p-0.5 text-muted-foreground hover:text-foreground"
              >
                <X className="h-4 w-4" />
              </button>
            ) : (
              <kbd className="hidden rounded border bg-muted px-1.5 font-mono text-2xs text-muted-foreground sm:inline">
                /
              </kbd>
            )}
          </div>
          <Segmented<WorkStatus>
            label={t("works.status.label")}
            value={state.status}
            onChange={(status) => update({ status })}
            options={[
              { value: "active", label: t("works.status.active") },
              { value: "removed", label: t("works.status.removed") },
              { value: "all", label: t("works.status.all") },
            ]}
          />
          <div className="flex w-full items-center gap-2 sm:w-auto">
            <NativeSelect
              aria-label={t("works.typeFilter")}
              value={state.type ?? ""}
              onChange={(event) => update({ type: event.target.value || null })}
              className="min-w-0 flex-1 sm:w-36 sm:flex-none"
            >
              <option value="">{t("works.allTypes")}</option>
              {typeMissing ? <option value={state.type ?? ""}>{state.type}</option> : null}
              {typeOptions.map((item) => (
                <option key={item.value} value={item.value}>
                  {t("works.typeOption", { type: item.value, count: formatNumber(item.count, lng) })}
                </option>
              ))}
            </NativeSelect>
            <NativeSelect
              aria-label={t("works.downloadFilter.label")}
              value={state.download ?? ""}
              onChange={(event) => update({ download: (event.target.value || null) as WorkDownloadFilter | null })}
              className="min-w-0 flex-1 sm:w-44 sm:flex-none"
            >
              <option value="">{t("works.downloadFilter.any")}</option>
              {downloadFilters.map((filter) => (
                <option key={filter} value={filter}>
                  {downloadLabels[filter]}
                </option>
              ))}
            </NativeSelect>
          </div>
          <div className="flex w-full items-center gap-2 sm:w-auto">
            <div className="flex min-w-0 flex-1 items-center gap-1 sm:flex-none">
              <NativeSelect
                aria-label={t("works.sort.label")}
                value={state.sort}
                onChange={(event) => update({ sort: event.target.value as WorkSort })}
                className="min-w-0 flex-1 sm:w-36 sm:flex-none"
              >
                {workSorts.map((sort) => (
                  <option key={sort} value={sort}>
                    {sortLabels[sort]}
                  </option>
                ))}
              </NativeSelect>
              <IconButton
                title={state.order === "asc" ? t("works.sort.ascending") : t("works.sort.descending")}
                onClick={() => update({ order: state.order === "asc" ? "desc" : "asc" })}
                className="h-[var(--control-height)] w-[var(--control-height)]"
              >
                {state.order === "asc" ? (
                  <ArrowUpNarrowWide className="h-4 w-4" />
                ) : (
                  <ArrowDownWideNarrow className="h-4 w-4" />
                )}
              </IconButton>
            </div>
          </div>
          <div className="ml-auto shrink-0 text-sm text-muted-foreground tabular" aria-live="polite">
            {total !== undefined ? t("works.count", { count: total, formatted: formatNumber(total, lng) }) : null}
          </div>
        </div>

        {state.circle || state.voiceActor ? (
          <div className="mt-3 flex flex-wrap gap-2">
            {state.circle ? (
              <span className={filterChipClassName()}>
                <span className="truncate">{t("works.chips.circle", { value: state.circle })}</span>
                <button
                  type="button"
                  onClick={() => update({ circle: null })}
                  aria-label={t("works.chips.remove", { value: state.circle })}
                  className="rounded p-0.5 hover:bg-primary/15"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </span>
            ) : null}
            {state.voiceActor ? (
              <span className={filterChipClassName()}>
                <span className="truncate">{t("works.chips.voiceActor", { value: state.voiceActor })}</span>
                <button
                  type="button"
                  onClick={() => update({ voiceActor: null })}
                  aria-label={t("works.chips.remove", { value: state.voiceActor })}
                  className="rounded p-0.5 hover:bg-primary/15"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </span>
            ) : null}
          </div>
        ) : null}

        <div className="mt-4">
          {list.error && !list.loading && (!list.data || list.stale) ? (
            <ErrorCard error={list.error} onRetry={list.reload} />
          ) : (
            <>
              <Card className="overflow-clip">
                {list.data && list.data.items.length === 0 && !list.stale ? (
                  <EmptyState
                    action={
                      hasFilters ? (
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => {
                            setText("");
                            pushed.current = "";
                            update({ q: "", type: null, circle: null, voiceActor: null, download: null });
                          }}
                        >
                          {t("works.clearFilters")}
                        </Button>
                      ) : null
                    }
                  >
                    {hasFilters ? t("works.emptyFiltered") : t("works.empty")}
                  </EmptyState>
                ) : (
                  <WorksTable
                    items={list.data?.items}
                    stale={list.stale}
                    held={queueHeld(queue.status)}
                    pageSize={state.pageSize}
                    sort={state.sort}
                    order={state.order}
                    selected={state.work}
                    selection={selection}
                    onSort={onSort}
                    onSelect={selectWork}
                    onToggle={(item) => applySelection(toggleWork(selection, item))}
                    onTogglePage={() => applySelection(togglePage(selection, pageItems ?? []))}
                  />
                )}
              </Card>
              {total ? (
                <Pager
                  page={state.page}
                  pageSize={state.pageSize}
                  total={total}
                  pageSizes={pageSizes}
                  onPage={(page) => update({ page })}
                  onPageSize={(pageSize) => update({ pageSize: pageSize as PageSize })}
                />
              ) : null}
            </>
          )}
        </div>

        {selection.size > 0 ? (
          <SelectionBar
            count={selection.size}
            matching={offerAll || selectingAll ? (total ?? null) : null}
            selectingAll={selectingAll}
            onSelectAll={() => void selectAll()}
            onClear={() => applySelection({ selection: emptySelection, capped: false })}
            onDownload={() => setRequesting(true)}
          />
        ) : null}
      </div>
      {wide ? (
        drawer ? (
          <aside
            aria-label={t("works.drawer.label")}
            className="theme-card-surface sticky top-6 h-[calc(100dvh-3rem)] w-[30rem] shrink-0 overflow-hidden rounded-lg border bg-card"
          >
            {drawer}
          </aside>
        ) : null
      ) : (
        <Sheet
          open={drawer !== null}
          onClose={closeWork}
          side="right"
          ariaLabel={t("works.drawer.label")}
          className="w-full sm:w-[30rem]"
        >
          {drawer}
        </Sheet>
      )}
      {requesting ? (
        <RequestDialog
          works={[...selection.values()]}
          onClose={() => setRequesting(false)}
          onRequested={(result) => {
            setSelection((current) =>
              removeCodes(
                current,
                result.downloads.map((download) => download.workCode),
              ),
            );
            afterRequest();
          }}
        />
      ) : null}
    </PageColumn>
  );
}
