import { ChevronDown } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { Link } from "@/app/router";
import { EmptyState, ErrorCard } from "@/components/feedback";
import { Button } from "@/components/ui/button";
import { Card, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { CancelDialog } from "@/features/downloads/CancelDialog";
import { byteFraction, DownloadStatusBadge } from "@/features/downloads/labels";
import { MoreButton } from "@/features/downloads/MoreButton";
import { useQueue } from "@/features/downloads/queue";
import { splitActive } from "@/features/downloads/state";
import { ProgressBar } from "@/features/imports/ProgressBar";
import { Pager } from "@/features/works/Pager";
import { api, type DownloadSummary } from "@/lib/api";
import { cn } from "@/lib/cn";
import { formatBytes, formatNumber, formatPercent } from "@/lib/format";
import { useInterval, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

const pageSize = 50;
/** Waiting downloads shown until the list is opened, so the rest of the page stays near. */
const waitingPreview = 5;

/** Queued and running downloads: running ones in full, waiting ones as single lines. */
export function ActiveDownloads({ onFinished }: { onFinished: () => void }) {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const [expanded, setExpanded] = useState(false);
  const queue = useQueue();
  const active = useQuery(`downloads:active:${page}`, (signal) =>
    api.downloads({ view: "active", page, pageSize }, signal),
  );
  const items = active.data?.items;
  const total = active.data?.total ?? 0;
  useInterval(active.reload, items && items.length > 0 ? 2_000 : 15_000);
  const [canceling, setCanceling] = useState<DownloadSummary | null>(null);

  // The queue shrinks while it is watched: leave a page that is past the end.
  const lastPage = Math.max(1, Math.ceil(total / pageSize));
  useEffect(() => {
    if (active.data && page > lastPage) setPage(lastPage);
  }, [active.data, page, lastPage]);

  // A download that leaves the active list has finished: the history shows it.
  const seen = useRef<Set<number>>(new Set());
  const onFinishedRef = useRef(onFinished);
  onFinishedRef.current = onFinished;
  useEffect(() => {
    if (!items) return;
    const ids = new Set(items.map((item) => item.id));
    const left = [...seen.current].some((id) => !ids.has(id));
    seen.current = ids;
    if (left) onFinishedRef.current();
  }, [items]);

  // New items in the queue (a request from the Works page) show at once.
  const queued = (queue.status?.queued ?? 0) + (queue.status?.running ?? 0);
  const { reload } = active;
  const lastQueued = useRef(queued);
  useEffect(() => {
    if (queued !== lastQueued.current) {
      lastQueued.current = queued;
      reload();
    }
  }, [queued, reload]);

  const { running, waiting } = splitActive(items ?? [], expanded ? undefined : waitingPreview);
  const hidden = expanded ? 0 : total - running.length - waiting.length;
  return (
    <section>
      <Card className="overflow-hidden">
        <CardHeader className="border-b pb-[var(--card-padding)]">
          <CardTitle>
            {t("downloads.active.title")}{" "}
            {active.data ? (
              <span className="font-normal text-muted-foreground tabular">{formatNumber(total, locale())}</span>
            ) : null}
          </CardTitle>
        </CardHeader>
        {active.error && !items ? (
          <ErrorCard error={active.error} onRetry={active.reload} className="border-0 shadow-none" />
        ) : !items ? (
          <div className="space-y-3 p-4">
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
          </div>
        ) : total === 0 ? (
          <EmptyState>{t("downloads.active.empty")}</EmptyState>
        ) : (
          <>
            {running.length > 0 ? (
              <ul className="divide-y">
                {running.map((item) => (
                  <RunningRow key={item.id} download={item} onCancel={() => setCanceling(item)} />
                ))}
              </ul>
            ) : null}
            {waiting.length > 0 ? (
              <>
                <h3
                  id="downloads-waiting"
                  className={cn(
                    "border-b bg-muted/40 px-4 py-1.5 text-xs font-medium text-muted-foreground",
                    running.length > 0 && "border-t",
                  )}
                >
                  {t("downloads.active.queued")}
                </h3>
                <ul className="divide-y" aria-labelledby="downloads-waiting">
                  {waiting.map((item) => (
                    <WaitingRow key={item.id} download={item} onCancel={() => setCanceling(item)} />
                  ))}
                </ul>
              </>
            ) : null}
            <MoreButton
              hidden={hidden}
              expanded={expanded && total - running.length > waitingPreview}
              onToggle={() => {
                setExpanded((value) => !value);
                setPage(1);
              }}
            />
          </>
        )}
      </Card>
      {expanded && total > pageSize ? <Pager page={page} pageSize={pageSize} total={total} onPage={setPage} /> : null}
      {canceling ? (
        <CancelDialog
          download={canceling}
          onClose={() => setCanceling(null)}
          onCanceled={() => {
            setCanceling(null);
            active.reload();
          }}
        />
      ) : null}
    </section>
  );
}

function ExpandButton({ open, onToggle }: { open: boolean; onToggle: () => void }) {
  const { t } = useTranslation();
  const label = open ? t("downloads.active.collapse") : t("downloads.active.expand");
  return (
    <button
      type="button"
      onClick={onToggle}
      aria-expanded={open}
      aria-label={label}
      title={label}
      className="touch-target -ml-1.5 inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
    >
      <ChevronDown className={cn("h-4 w-4 transition-transform", open && "rotate-180")} />
    </button>
  );
}

/** A download with a running file: its folder and progress. */
function RunningRow({ download, onCancel }: { download: DownloadSummary; onCancel: () => void }) {
  const { t } = useTranslation();
  const lng = locale();
  const [open, setOpen] = useState(false);
  const fraction = byteFraction(download.doneBytes, download.totalBytes);
  const title = download.workTitle ?? t("common.untitled");
  return (
    <li className="px-4 py-3">
      <div className="flex items-start gap-2">
        <ExpandButton open={open} onToggle={() => setOpen((value) => !value)} />
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-2">
            <span className="shrink-0 font-mono text-[0.8125rem] text-muted-foreground">{download.workCode}</span>
            <Link
              href={`/downloads/${download.id}`}
              className="min-w-0 truncate font-medium hover:text-primary hover:underline"
              title={title}
            >
              {title}
            </Link>
          </div>
          <div className="truncate font-mono text-xs text-muted-foreground" title={download.folder}>
            {download.folder}
          </div>
        </div>
        <Button variant="ghost" size="sm" className="shrink-0" onClick={onCancel}>
          {t("downloads.cancel.action")}
        </Button>
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1.5 pl-7">
        <ProgressBar
          fraction={fraction}
          label={t("downloads.active.progress", { code: download.workCode })}
          className="min-w-32 flex-1 basis-full sm:basis-0"
        />
        <span className="text-xs text-muted-foreground tabular">
          {t("downloads.active.files", {
            done: formatNumber(download.counts.completed, lng),
            total: formatNumber(download.counts.total, lng),
          })}{" "}
          ·{" "}
          {t("downloads.active.bytes", {
            done: formatBytes(download.doneBytes, lng),
            total: formatBytes(download.totalBytes, lng),
          })}
        </span>
        <DownloadStatusBadge status="running" percent={fraction !== null ? formatPercent(fraction, lng) : null} />
      </div>
      {open ? <ActiveItems download={download} /> : null}
    </li>
  );
}

/** A download that waits for its turn, as one line; one that is partly finished says how far it got. */
function WaitingRow({ download, onCancel }: { download: DownloadSummary; onCancel: () => void }) {
  const { t } = useTranslation();
  const lng = locale();
  const [open, setOpen] = useState(false);
  const title = download.workTitle ?? t("common.untitled");
  return (
    <li className="px-4 py-1">
      <div className="flex items-center gap-2">
        <ExpandButton open={open} onToggle={() => setOpen((value) => !value)} />
        <span className="shrink-0 font-mono text-[0.8125rem] text-muted-foreground">{download.workCode}</span>
        <Link
          href={`/downloads/${download.id}`}
          className="min-w-0 flex-1 truncate text-sm hover:text-primary hover:underline"
          title={title}
        >
          {title}
        </Link>
        <span className="hidden shrink-0 text-xs text-muted-foreground tabular sm:inline">
          {download.counts.completed > 0
            ? t("downloads.active.files", {
                done: formatNumber(download.counts.completed, lng),
                total: formatNumber(download.counts.total, lng),
              })
            : t("downloads.active.fileCount", {
                count: download.counts.total,
                formatted: formatNumber(download.counts.total, lng),
              })}{" "}
          · {formatBytes(download.totalBytes, lng)}
        </span>
        <Button variant="ghost" size="sm" className="shrink-0" onClick={onCancel}>
          {t("downloads.cancel.action")}
        </Button>
      </div>
      {open ? <ActiveItems download={download} /> : null}
    </li>
  );
}

/** The files of an expanded active download, refreshed with the list. */
function ActiveItems({ download }: { download: DownloadSummary }) {
  const { t } = useTranslation();
  const lng = locale();
  const { counts } = download;
  const detail = useQuery(
    `download:${download.id}:${download.doneBytes}:${download.status}:${counts.queued}:${counts.running}:${counts.completed}:${counts.failed}:${counts.canceled}`,
    (signal) => api.download(download.id, signal),
  );
  const items = detail.data?.items;
  if (detail.error && !items)
    return <div className="mt-2 pl-7 text-sm text-error-foreground">{t("errors.unknown")}</div>;
  return (
    <ul className="my-2 ml-7 divide-y rounded-md border text-sm">
      {items
        ? items.map((item) => {
            const fraction = byteFraction(item.doneBytes, item.sizeBytes);
            return (
              <li key={item.id} className="flex items-center gap-3 px-3 py-1.5">
                <span
                  className={cn(
                    "min-w-0 flex-1 truncate font-mono text-[0.8125rem]",
                    !item.fileName && "text-muted-foreground",
                  )}
                  title={item.fileName ?? undefined}
                >
                  {item.fileName ?? t("works.drawer.unnamedFile")}
                </span>
                <span className="shrink-0 text-xs text-muted-foreground tabular">
                  {formatBytes(item.sizeBytes, lng)}
                </span>
                <DownloadStatusBadge
                  status={item.status}
                  percent={item.status === "running" && fraction !== null ? formatPercent(fraction, lng) : null}
                />
              </li>
            );
          })
        : Array.from({ length: Math.min(3, download.counts.total) }, (_, index) => (
            <li key={index} className="px-3 py-2">
              <Skeleton className="h-4 w-full" />
            </li>
          ))}
    </ul>
  );
}
