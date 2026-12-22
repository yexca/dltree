import { ChevronDown, Pause, Play } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Link, navigate } from "@/app/router";
import { EmptyState, ErrorCard, Notice } from "@/components/feedback";
import { PageColumn, PageHeader } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { CancelDialog } from "@/features/downloads/CancelDialog";
import { byteFraction, DownloadStatusBadge, QueueStateBadge } from "@/features/downloads/labels";
import { useQueue } from "@/features/downloads/queue";
import { shownDownloadStatus } from "@/features/downloads/state";
import { ProgressBar } from "@/features/imports/ProgressBar";
import { Pager } from "@/features/works/Pager";
import { api, type DownloadSummary, type QueueStatus } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";
import { formatBytes, formatDateTime, formatDuration, formatNumber, formatPercent, formatRelative } from "@/lib/format";
import { useInterval, useNow, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

export function DownloadsPage() {
  const { t } = useTranslation();
  const [historyKey, setHistoryKey] = useState(0);
  return (
    <PageColumn>
      <PageHeader title={t("downloads.title")} actions={<PauseResumeButton />} />
      <div className="space-y-5">
        <QueueCard />
        <ActiveCard onFinished={() => setHistoryKey((value) => value + 1)} />
        <HistoryCard refreshKey={historyKey} />
      </div>
    </PageColumn>
  );
}

function PauseResumeButton() {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const queue = useQueue();
  const [pending, setPending] = useState(false);
  const paused = queue.status?.paused ?? false;

  const toggle = async () => {
    setPending(true);
    try {
      const next = await api.setQueuePaused(!paused);
      queue.set(next);
      toast.success(next.paused ? t("downloads.pausedToast") : t("downloads.resumedToast"));
    } catch (caught) {
      toast.error(errorText(caught));
    } finally {
      setPending(false);
    }
  };

  return (
    <Button variant={paused ? "default" : "outline"} disabled={!queue.status || pending} onClick={toggle}>
      {pending ? <Spinner /> : paused ? <Play /> : <Pause />}
      {paused ? t("downloads.resume") : t("downloads.pause")}
    </Button>
  );
}

function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 truncate text-lg font-semibold tabular">{children}</dd>
    </div>
  );
}

function QueueCard() {
  const { t } = useTranslation();
  const { status, error, refresh } = useQueue();
  const lng = locale();
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("downloads.queue.title")}</CardTitle>
        {status ? <QueueStateBadge status={status} /> : null}
      </CardHeader>
      <CardContent className="space-y-4">
        {!status ? (
          error ? (
            <ErrorCard error={error} onRetry={refresh} className="border-0 py-4 shadow-none" />
          ) : (
            <Skeleton className="h-20 w-full" />
          )
        ) : !status.available ? (
          <Notice tone="error">{status.message ?? t("errors.downloads_unavailable")}</Notice>
        ) : (
          <>
            <dl className="grid grid-cols-3 gap-4">
              <Stat label={t("downloads.queue.running")}>
                {formatNumber(status.running, lng)}
                <span className="text-sm font-normal text-muted-foreground">
                  {" "}
                  {t("downloads.queue.ofConcurrency", { count: status.concurrency })}
                </span>
              </Stat>
              <Stat label={t("downloads.queue.queued")}>{formatNumber(status.queued, lng)}</Stat>
              <Stat label={t("downloads.queue.pending")}>{formatBytes(status.pendingBytes, lng)}</Stat>
            </dl>
            <DiskBar disk={status.disk} />
          </>
        )}
      </CardContent>
    </Card>
  );
}

/** The disk as used / total, with the minimum free space marked where it begins. */
function DiskBar({ disk }: { disk: QueueStatus["disk"] }) {
  const { t } = useTranslation();
  const lng = locale();
  if (!disk) return <p className="text-sm text-muted-foreground">{t("downloads.queue.diskUnknown")}</p>;
  const total = Math.max(1, disk.totalBytes);
  const used = Math.min(1, Math.max(0, (disk.totalBytes - disk.freeBytes) / total));
  const limit = Math.min(1, Math.max(0, 1 - disk.minFreeBytes / total));
  const low = disk.freeBytes < disk.minFreeBytes;
  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-sm">
        <span className="font-medium">{t("downloads.queue.disk")}</span>
        <span className="text-xs text-muted-foreground tabular">
          {t("downloads.queue.diskUsed", {
            used: formatBytes(disk.totalBytes - disk.freeBytes, lng),
            total: formatBytes(disk.totalBytes, lng),
            free: formatBytes(disk.freeBytes, lng),
          })}
        </span>
      </div>
      <div
        role="meter"
        aria-label={t("downloads.queue.disk")}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(used * 100)}
        className="relative h-2 rounded-full bg-muted"
      >
        <div
          className={cn("h-full rounded-full", low ? "bg-warning" : "bg-primary")}
          style={{ width: `${Math.round(used * 1000) / 10}%` }}
        />
        <div
          className="absolute -inset-y-1 w-0.5 rounded-full bg-foreground/70"
          style={{ left: `calc(${Math.round(limit * 1000) / 10}% - 1px)` }}
          title={t("downloads.queue.minFree", { size: formatBytes(disk.minFreeBytes, lng) })}
          aria-hidden="true"
        />
      </div>
      <div className="text-xs text-muted-foreground tabular">
        {t("downloads.queue.minFree", { size: formatBytes(disk.minFreeBytes, lng) })}
      </div>
    </div>
  );
}

const activePageSize = 50;

function ActiveCard({ onFinished }: { onFinished: () => void }) {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const queue = useQueue();
  const active = useQuery(`downloads:active:${page}`, (signal) =>
    api.downloads({ view: "active", page, pageSize: activePageSize }, signal),
  );
  const items = active.data?.items;
  useInterval(active.reload, items && items.length > 0 ? 2_000 : 15_000);
  const [canceling, setCanceling] = useState<DownloadSummary | null>(null);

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

  return (
    <section>
      <Card className="overflow-hidden">
        <CardHeader className="border-b pb-[var(--card-padding)]">
          <CardTitle>
            {t("downloads.active.title")}{" "}
            {active.data ? (
              <span className="font-normal text-muted-foreground tabular">
                {formatNumber(active.data.total, locale())}
              </span>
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
        ) : items.length === 0 ? (
          <EmptyState>{t("downloads.active.empty")}</EmptyState>
        ) : (
          <ul className="divide-y">
            {items.map((item) => (
              <ActiveRow key={item.id} download={item} onCancel={() => setCanceling(item)} />
            ))}
          </ul>
        )}
      </Card>
      {active.data && active.data.total > activePageSize ? (
        <Pager page={page} pageSize={activePageSize} total={active.data.total} onPage={setPage} />
      ) : null}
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

function ActiveRow({ download, onCancel }: { download: DownloadSummary; onCancel: () => void }) {
  const { t } = useTranslation();
  const lng = locale();
  const [open, setOpen] = useState(false);
  const queue = useQueue();
  const status = shownDownloadStatus(download, queue.status);
  const fraction = byteFraction(download.doneBytes, download.totalBytes);
  const title = download.workTitle ?? t("common.untitled");
  return (
    <li className="px-4 py-3">
      <div className="flex items-start gap-2">
        <button
          type="button"
          onClick={() => setOpen((value) => !value)}
          aria-expanded={open}
          aria-label={open ? t("downloads.active.collapse") : t("downloads.active.expand")}
          title={open ? t("downloads.active.collapse") : t("downloads.active.expand")}
          className="-ml-1.5 mt-0.5 inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <ChevronDown className={cn("h-4 w-4 transition-transform", open && "rotate-180")} />
        </button>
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
          fraction={status === "running" ? fraction : (fraction ?? 0)}
          label={t("downloads.active.progress", { code: download.workCode })}
          className="min-w-32 flex-1"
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
        <DownloadStatusBadge status={status} />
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
    <ul className="mt-2 ml-7 divide-y rounded-md border text-sm">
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

const historyPageSize = 20;

const historyCol = {
  finished: "hidden @md:table-cell",
  code: "hidden @lg:table-cell",
  files: "hidden @2xl:table-cell",
  size: "hidden @xl:table-cell",
  duration: "hidden @3xl:table-cell",
};

function HistoryCard({ refreshKey }: { refreshKey: number }) {
  const { t } = useTranslation();
  const now = useNow();
  const lng = locale();
  const [page, setPage] = useState(1);
  const history = useQuery(`downloads:history:${page}:${refreshKey}`, (signal) =>
    api.downloads({ view: "history", page, pageSize: historyPageSize }, signal),
  );
  const items = history.data?.items;
  return (
    <section>
      <Card className="overflow-hidden">
        <CardHeader className="border-b pb-[var(--card-padding)]">
          <CardTitle>{t("downloads.history.title")}</CardTitle>
        </CardHeader>
        {history.error && !items ? (
          <ErrorCard error={history.error} onRetry={history.reload} className="border-0 shadow-none" />
        ) : items && items.length === 0 ? (
          <EmptyState>{t("downloads.history.empty")}</EmptyState>
        ) : (
          <div className="@container">
            <table className="w-full table-fixed border-collapse text-sm">
              <thead className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
                <tr>
                  <th scope="col" className={cn("w-32 px-3 py-2 font-medium", historyCol.finished)}>
                    {t("downloads.history.finished")}
                  </th>
                  <th scope="col" className={cn("w-28 px-3 py-2 font-medium", historyCol.code)}>
                    {t("downloads.history.code")}
                  </th>
                  <th scope="col" className="px-3 py-2 font-medium">
                    {t("downloads.history.work")}
                  </th>
                  <th scope="col" className="w-28 px-3 py-2 font-medium">
                    {t("downloads.history.status")}
                  </th>
                  <th scope="col" className={cn("w-20 px-3 py-2 text-right font-medium", historyCol.files)}>
                    {t("downloads.history.files")}
                  </th>
                  <th scope="col" className={cn("w-24 px-3 py-2 text-right font-medium", historyCol.size)}>
                    {t("downloads.history.size")}
                  </th>
                  <th scope="col" className={cn("w-24 px-3 py-2 text-right font-medium", historyCol.duration)}>
                    {t("downloads.history.duration")}
                  </th>
                </tr>
              </thead>
              <tbody className={cn(history.loading && items && "opacity-60")}>
                {items
                  ? items.map((item) => (
                      <tr
                        key={item.id}
                        onClick={(event) => {
                          if ((event.target as HTMLElement).closest("a")) return;
                          navigate(`/downloads/${item.id}`);
                        }}
                        className="cursor-pointer border-b transition-colors last:border-b-0 hover:bg-muted/60"
                      >
                        <td
                          className={cn("truncate px-3 py-2.5 text-muted-foreground", historyCol.finished)}
                          title={formatDateTime(item.finishedAt, lng)}
                        >
                          {formatRelative(item.finishedAt, now, lng)}
                        </td>
                        <td
                          className={cn("truncate px-3 py-2.5 font-mono text-[0.8125rem]", historyCol.code)}
                          title={item.workCode}
                        >
                          {item.workCode}
                        </td>
                        <td className="px-3 py-2">
                          <div className="truncate font-mono text-xs text-muted-foreground @lg:hidden">
                            {item.workCode}
                          </div>
                          <Link
                            href={`/downloads/${item.id}`}
                            className="block truncate hover:text-primary hover:underline"
                            title={item.workTitle ?? undefined}
                          >
                            {item.workTitle ?? t("common.untitled")}
                          </Link>
                          <div className="truncate text-xs text-muted-foreground @md:hidden">
                            {formatRelative(item.finishedAt, now, lng)}
                          </div>
                        </td>
                        <td className="px-3 py-2.5">
                          <DownloadStatusBadge status={item.status} />
                        </td>
                        <td className={cn("px-3 py-2.5 text-right tabular", historyCol.files)}>
                          {t("works.filesOf", {
                            done: formatNumber(item.counts.completed, lng),
                            total: formatNumber(item.counts.total, lng),
                          })}
                        </td>
                        <td className={cn("truncate px-3 py-2.5 text-right tabular", historyCol.size)}>
                          {formatBytes(item.totalBytes, lng)}
                        </td>
                        <td className={cn("px-3 py-2.5 text-right tabular", historyCol.duration)}>
                          {formatDuration(item.startedAt ?? item.createdAt, item.finishedAt)}
                        </td>
                      </tr>
                    ))
                  : Array.from({ length: 4 }, (_, index) => (
                      <tr key={index} className="border-b last:border-b-0">
                        <td className="px-3 py-3" colSpan={7}>
                          <Skeleton className="h-4 w-full" />
                        </td>
                      </tr>
                    ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
      {history.data && history.data.total > historyPageSize ? (
        <Pager page={page} pageSize={historyPageSize} total={history.data.total} onPage={setPage} />
      ) : null}
    </section>
  );
}
