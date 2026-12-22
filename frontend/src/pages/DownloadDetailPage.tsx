import { ArrowLeft, ChevronDown, RotateCcw } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Link } from "@/app/router";
import { DetailItem } from "@/components/details";
import { EmptyState, ErrorCard } from "@/components/feedback";
import { PageColumn, PageHeader } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { CancelDialog } from "@/features/downloads/CancelDialog";
import { byteFraction, DownloadStatusBadge, useDownloadErrorText } from "@/features/downloads/labels";
import { useQueue } from "@/features/downloads/queue";
import { shownDownloadStatus } from "@/features/downloads/state";
import { ProgressBar } from "@/features/imports/ProgressBar";
import { api, ApiError, type Download } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";
import { formatBytes, formatDateTime, formatDuration, formatNumber, formatPercent } from "@/lib/format";
import { useInterval, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

const isActive = (download: Download) => download.status === "queued" || download.status === "running";

export function DownloadDetailPage({ id }: { id: number }) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const queue = useQueue();
  const query = useQuery(`download:${id}`, (signal) => api.download(id, signal));
  const data = query.data;
  const active = data ? isActive(data) : false;
  useInterval(query.reload, active ? 2_000 : null);
  const [canceling, setCanceling] = useState(false);
  const [retrying, setRetrying] = useState(false);
  const canRetry = data ? data.items.some((item) => item.status === "failed" || item.status === "canceled") : false;

  const retry = async () => {
    setRetrying(true);
    try {
      await api.retryDownload(id);
      toast.success(t("downloadDetail.retried"));
      queue.refresh();
      query.reload();
    } catch (caught) {
      toast.error(errorText(caught));
    } finally {
      setRetrying(false);
    }
  };

  const back = (
    <Link
      href="/downloads"
      aria-label={t("downloadDetail.back")}
      title={t("downloadDetail.back")}
      className="-ml-1 inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
    >
      <ArrowLeft className="h-4 w-4" />
    </Link>
  );

  const actions =
    data && (canRetry || active) ? (
      <>
        {canRetry ? (
          <Button variant={active ? "outline" : "default"} disabled={retrying} onClick={retry}>
            {retrying ? <Spinner /> : <RotateCcw />}
            {t("downloadDetail.retry")}
          </Button>
        ) : null}
        {active ? (
          <Button variant="outline-destructive" onClick={() => setCanceling(true)}>
            {t("downloads.cancel.action")}
          </Button>
        ) : null}
      </>
    ) : null;

  return (
    <PageColumn>
      <PageHeader title={t("downloadDetail.title", { id })} leading={back} actions={actions} />
      {query.error && !data ? (
        query.error instanceof ApiError && query.error.code === "not_found" ? (
          <Card>
            <EmptyState>{t("downloadDetail.notFound")}</EmptyState>
          </Card>
        ) : (
          <ErrorCard error={query.error} onRetry={query.reload} />
        )
      ) : data ? (
        <div className="space-y-5">
          <SummaryCard download={data} />
          <ItemsCard download={data} />
        </div>
      ) : (
        <Card className="space-y-3 p-4">
          <Skeleton className="h-5 w-1/3" />
          <Skeleton className="h-4 w-2/3" />
          <Skeleton className="h-4 w-1/2" />
        </Card>
      )}
      {canceling && data ? (
        <CancelDialog
          download={data}
          onClose={() => setCanceling(false)}
          onCanceled={() => {
            setCanceling(false);
            query.reload();
          }}
        />
      ) : null}
    </PageColumn>
  );
}

function SummaryCard({ download }: { download: Download }) {
  const { t } = useTranslation();
  const lng = locale();
  const queue = useQueue();
  const status = shownDownloadStatus(download, queue.status);
  const counts = download.counts;
  const fraction = byteFraction(download.doneBytes, download.totalBytes);
  return (
    <Card>
      <CardHeader>
        <CardTitle className="min-w-0 truncate" title={download.workTitle ?? undefined}>
          {download.workTitle ?? t("common.untitled")}
        </CardTitle>
        <DownloadStatusBadge status={status} />
      </CardHeader>
      <CardContent className="space-y-4">
        {isActive(download) ? (
          <div className="space-y-1.5">
            <ProgressBar
              fraction={status === "running" ? fraction : (fraction ?? 0)}
              label={t("downloads.active.progress", { code: download.workCode })}
            />
            <div className="text-xs text-muted-foreground tabular">
              {t("downloads.active.bytes", {
                done: formatBytes(download.doneBytes, lng),
                total: formatBytes(download.totalBytes, lng),
              })}
            </div>
          </div>
        ) : null}
        <dl className="grid grid-cols-2 gap-x-4 gap-y-3 sm:grid-cols-3">
          <DetailItem label={t("downloadDetail.work")}>
            <Link
              href={`/works?work=${encodeURIComponent(download.workCode)}`}
              className="font-mono text-[0.8125rem] font-medium text-primary hover:underline"
            >
              {download.workCode}
            </Link>
          </DetailItem>
          <DetailItem label={t("downloadDetail.folder")} className="col-span-2">
            <span className="font-mono text-[0.8125rem]" title={download.folder}>
              {download.folder}
            </span>
          </DetailItem>
          <DetailItem label={t("downloadDetail.created")}>{formatDateTime(download.createdAt, lng)}</DetailItem>
          <DetailItem label={t("downloadDetail.started")}>{formatDateTime(download.startedAt, lng)}</DetailItem>
          <DetailItem label={t("downloadDetail.finished")}>{formatDateTime(download.finishedAt, lng)}</DetailItem>
          <DetailItem label={t("downloadDetail.duration")}>
            <span className="tabular">
              {download.finishedAt
                ? formatDuration(download.startedAt ?? download.createdAt, download.finishedAt)
                : "—"}
            </span>
          </DetailItem>
          <DetailItem label={t("downloadDetail.size")}>
            <span className="tabular">{formatBytes(download.totalBytes, lng)}</span>
          </DetailItem>
        </dl>
        <dl className="grid grid-cols-3 gap-px overflow-hidden rounded-md border bg-border sm:grid-cols-6">
          {(["total", "queued", "running", "completed", "failed", "canceled"] as const).map((key) => (
            <div key={key} className="flex flex-col justify-between bg-card px-3 py-2">
              <dt className="text-xs leading-tight text-muted-foreground">{t(`downloadDetail.counts.${key}`)}</dt>
              <dd
                className={cn(
                  "mt-0.5 text-right text-base font-semibold tabular",
                  counts[key] === 0 && "font-normal text-muted-foreground",
                  key === "failed" && counts.failed > 0 && "text-error-foreground",
                )}
              >
                {formatNumber(counts[key], lng)}
              </dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  );
}

function ItemsCard({ download }: { download: Download }) {
  const { t } = useTranslation();
  const lng = locale();
  const errorCodeText = useDownloadErrorText();
  const [expanded, setExpanded] = useState<Set<number>>(() => new Set());
  const toggle = (id: number) =>
    setExpanded((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  return (
    <Card className="overflow-hidden">
      <CardHeader className="border-b pb-[var(--card-padding)]">
        <CardTitle>
          {t("downloadDetail.items.title")}{" "}
          <span className="font-normal text-muted-foreground tabular">{formatNumber(download.items.length, lng)}</span>
        </CardTitle>
      </CardHeader>
      <div className="app-scrollbar overflow-x-auto">
        <table className="w-full min-w-[51rem] table-fixed border-collapse text-sm">
          <thead className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
            <tr>
              <th scope="col" className="w-10 px-3 py-2 text-right font-medium">
                {t("downloadDetail.items.position")}
              </th>
              <th scope="col" className="px-3 py-2 font-medium">
                {t("downloadDetail.items.file")}
              </th>
              <th scope="col" className="w-24 px-3 py-2 text-right font-medium">
                {t("downloadDetail.items.size")}
              </th>
              <th scope="col" className="w-28 px-3 py-2 font-medium">
                {t("downloadDetail.items.status")}
              </th>
              <th scope="col" className="w-20 px-3 py-2 text-right font-medium">
                {t("downloadDetail.items.attempts")}
              </th>
              <th scope="col" className="w-32 px-3 py-2 font-medium">
                {t("downloadDetail.items.error")}
              </th>
              <th scope="col" className="w-48 px-3 py-2 font-medium">
                {t("downloadDetail.items.message")}
              </th>
            </tr>
          </thead>
          <tbody>
            {download.items.map((item) => {
              const open = expanded.has(item.id);
              const fraction = byteFraction(item.doneBytes, item.sizeBytes);
              return (
                <tr key={item.id} className="border-b align-top last:border-b-0">
                  <td className="px-3 py-2 text-right tabular">{formatNumber(item.position + 1, lng)}</td>
                  <td
                    className={cn(
                      "truncate px-3 py-2 font-mono text-[0.8125rem]",
                      !item.fileName && "text-muted-foreground",
                    )}
                    title={item.fileName ?? undefined}
                  >
                    {item.fileName ?? t("works.drawer.unnamedFile")}
                  </td>
                  <td className="px-3 py-2 text-right tabular">{formatBytes(item.sizeBytes, lng)}</td>
                  <td className="px-3 py-2">
                    <DownloadStatusBadge
                      status={item.status}
                      percent={item.status === "running" && fraction !== null ? formatPercent(fraction, lng) : null}
                    />
                  </td>
                  <td className="px-3 py-2 text-right tabular">{formatNumber(item.attempts, lng)}</td>
                  <td className="truncate px-3 py-2" title={item.errorCode ?? undefined}>
                    {errorCodeText(item.errorCode) ?? <span className="text-muted-foreground">—</span>}
                  </td>
                  <td className="px-3 py-2">
                    {item.message ? (
                      <button
                        type="button"
                        onClick={() => toggle(item.id)}
                        aria-expanded={open}
                        title={open ? t("downloadDetail.items.collapse") : t("downloadDetail.items.expand")}
                        className="flex w-full min-w-0 items-start gap-1 rounded text-left font-mono text-xs hover:text-primary"
                      >
                        <span className={cn("min-w-0 flex-1", open ? "whitespace-pre-wrap break-all" : "truncate")}>
                          {item.message}
                        </span>
                        <ChevronDown
                          className={cn("mt-0.5 h-3.5 w-3.5 shrink-0 transition-transform", open && "rotate-180")}
                        />
                      </button>
                    ) : (
                      <span className="text-muted-foreground">—</span>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </Card>
  );
}
