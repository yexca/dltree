import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { useActiveJob } from "@/app/jobs";
import { Link } from "@/app/router";
import { BaseUrlRow } from "@/components/base-url";
import { EmptyState, ErrorCard } from "@/components/feedback";
import { PageColumn, PageHeader } from "@/components/page";
import { Badge } from "@/components/ui/badge";
import { buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { QueueStateBadge } from "@/features/downloads/labels";
import { useQueue } from "@/features/downloads/queue";
import { queueActivityKey } from "@/features/downloads/state";
import { ImportStatusBadge, resultCounts, useImportLabels } from "@/features/imports/labels";
import { MegaStatusBadge } from "@/features/mega/labels";
import { attentionItems } from "@/features/overview/attention";
import { AttentionCard } from "@/features/overview/AttentionCard";
import { api, type ImportSummary, type MegaStatus, type Overview, type QueueStatus } from "@/lib/api";
import { cn } from "@/lib/cn";
import { formatBytes, formatDateTime, formatNumber, formatRelative } from "@/lib/format";
import { useNow, useOnChange, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

export function OverviewPage() {
  const { t } = useTranslation();
  const overview = useQuery("overview", (signal) => api.overview(signal));
  const mega = useQuery("mega-status", (signal) => api.megaStatus(false, signal));
  // Only the count: the Downloads page lists them.
  const failed = useQuery("overview:unresolved", (signal) =>
    api.downloads({ view: "unresolved", page: 1, pageSize: 1 }, signal),
  );
  const queue = useQueue();
  const { active } = useActiveJob();
  const data = overview.data;
  // The shell already polls the import job and the queue: reload the counts
  // when either moves, instead of polling them too.
  const reload = () => {
    overview.reload();
    failed.reload();
  };
  useOnChange(active?.id ?? "", reload);
  useOnChange(queueActivityKey(queue.status), reload);

  const items = attentionItems({
    queue: queue.status,
    mega: mega.data,
    lastImport: data?.lastImport,
    failedDownloads: failed.data?.total,
  });
  const unanswered = [
    { missing: !queue.status, error: queue.error, retry: queue.refresh },
    { missing: !mega.data, error: mega.error, retry: mega.reload },
    { missing: !failed.data, error: failed.error, retry: failed.reload },
  ].filter((source) => source.missing);
  const broken = unanswered.filter((source) => source.error);
  return (
    <PageColumn>
      <PageHeader title={t("overview.title")} />
      {overview.error && !data ? (
        <ErrorCard error={overview.error} onRetry={overview.reload} />
      ) : (
        <div className="space-y-5">
          <AttentionCard
            items={items}
            pending={!data || unanswered.length > 0}
            onRetry={broken.length ? () => broken.forEach((source) => source.retry()) : null}
          />
          <StatTiles data={data} />
          <div className="grid gap-5 md:grid-cols-2">
            <DownloadsCard status={queue.status ?? data?.downloads} />
            <LastImportCard data={data} />
            <MegaCard status={mega.data} failed={Boolean(mega.error)} />
            <WorkIndexCard data={data} />
          </div>
        </div>
      )}
    </PageColumn>
  );
}

function Tile({
  label,
  value,
  detail,
  className,
}: {
  label: string;
  value: ReactNode;
  detail?: ReactNode;
  className?: string;
}) {
  return (
    <Card className={cn("min-w-0 px-4 py-3", className)}>
      <div className="truncate text-xs font-medium text-muted-foreground">{label}</div>
      <div className="mt-1 truncate text-2xl font-semibold tabular">{value}</div>
      <div className="mt-0.5 h-4 truncate text-xs text-muted-foreground tabular">{detail}</div>
    </Card>
  );
}

function StatTiles({ data }: { data: Overview | undefined }) {
  const { t } = useTranslation();
  const lng = locale();
  const grid = "grid grid-cols-2 gap-3 sm:grid-cols-3";
  // Two tiles fit side by side on a phone; the third takes the next row.
  const last = "col-span-2 sm:col-span-1";
  if (!data) {
    return (
      <div className={grid}>
        <Skeleton className="h-[5.5rem] rounded-lg" />
        <Skeleton className="h-[5.5rem] rounded-lg" />
        <Skeleton className={cn("h-[5.5rem] rounded-lg", last)} />
      </div>
    );
  }
  const downloadable = data.links.active - data.links.par2;
  return (
    <div className={grid}>
      <Tile
        label={t("overview.works")}
        value={formatNumber(data.works.active, lng)}
        detail={
          data.works.removed > 0 ? t("overview.removed", { formatted: formatNumber(data.works.removed, lng) }) : null
        }
      />
      <Tile
        label={t("overview.files")}
        value={formatNumber(data.links.active, lng)}
        detail={formatBytes(data.links.activeBytes, lng)}
      />
      <Tile
        label={t("overview.downloaded")}
        value={formatNumber(data.links.downloaded, lng)}
        detail={t("overview.ofFiles", { count: downloadable, formatted: formatNumber(downloadable, lng) })}
        className={last}
      />
    </div>
  );
}

function CardLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link href={href} className="inline-flex items-center gap-0.5 text-sm font-medium text-primary hover:underline">
      {children}
      <ChevronRight className="h-4 w-4" aria-hidden="true" />
    </Link>
  );
}

function LastImportCard({ data }: { data: Overview | undefined }) {
  const { t } = useTranslation();
  const summary = data?.lastImport;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("overview.lastImport")}</CardTitle>
        {summary ? <CardLink href={`/imports/${summary.id}`}>{t("overview.details")}</CardLink> : null}
      </CardHeader>
      {summary ? (
        <LastImport summary={summary} />
      ) : data ? (
        <EmptyState
          action={
            <Link href="/imports" className={buttonVariants()}>
              {t("overview.importWorkbook")}
            </Link>
          }
        >
          {t("overview.noImports")}
        </EmptyState>
      ) : (
        <CardContent className="space-y-2">
          <Skeleton className="h-5 w-56 max-w-full" />
          <Skeleton className="h-6 w-40" />
        </CardContent>
      )}
    </Card>
  );
}

function LastImport({ summary }: { summary: ImportSummary }) {
  const { t } = useTranslation();
  const labels = useImportLabels();
  const now = useNow();
  const lng = locale();
  const counts = resultCounts.filter((key) => summary.stats[key] > 0);
  return (
    <CardContent className="space-y-2">
      <div className="truncate font-mono text-sm" title={summary.sourceName}>
        {summary.sourceName}
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <ImportStatusBadge status={summary.status} />
        <span className="text-xs text-muted-foreground" title={formatDateTime(summary.startedAt, lng)}>
          {formatRelative(summary.startedAt, now, lng)}
        </span>
      </div>
      {summary.status !== "completed" ? null : counts.length ? (
        <div className="flex flex-wrap gap-1.5">
          {counts.map((key) => (
            <Badge key={key} variant={key === "errors" ? "warning" : "secondary"} className="tabular">
              {labels.stat(key)} {formatNumber(summary.stats[key], lng)}
            </Badge>
          ))}
        </div>
      ) : (
        <div className="text-sm text-muted-foreground">{t("imports.upload.noChanges")}</div>
      )}
    </CardContent>
  );
}

/** The queue status is live; the overview's own copy covers its first answer. */
function DownloadsCard({ status }: { status: QueueStatus | Overview["downloads"] | undefined }) {
  const { t } = useTranslation();
  const lng = locale();
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("overview.downloads")}</CardTitle>
        <CardLink href="/downloads">{t("overview.manage")}</CardLink>
      </CardHeader>
      <CardContent className="space-y-2">
        {status ? (
          <>
            <QueueStateBadge status={status} />
            <div className="text-sm text-muted-foreground tabular">
              {t("overview.downloadsCounts", {
                running: formatNumber(status.running, lng),
                queued: formatNumber(status.queued, lng),
              })}
            </div>
          </>
        ) : (
          <>
            <Skeleton className="h-6 w-40" />
            <Skeleton className="h-4 w-48" />
          </>
        )}
      </CardContent>
    </Card>
  );
}

function MegaCard({ status, failed }: { status: MegaStatus | undefined; failed: boolean }) {
  const { t } = useTranslation();
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("overview.mega")}</CardTitle>
        <CardLink href="/settings">{t("overview.manage")}</CardLink>
      </CardHeader>
      <CardContent>
        {status ? (
          <MegaStatusBadge status={status} />
        ) : failed ? (
          <Badge variant="warning">{t("overview.megaUnknown")}</Badge>
        ) : (
          <Skeleton className="h-6 w-40" />
        )}
      </CardContent>
    </Card>
  );
}

function WorkIndexCard({ data }: { data: Overview | undefined }) {
  const { t } = useTranslation();
  const now = useNow();
  const lng = locale();
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("overview.workIndex")}</CardTitle>
        <CardLink href="/settings">{t("overview.manage")}</CardLink>
      </CardHeader>
      <CardContent className="space-y-3">
        <BaseUrlRow />
        {data ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
            {data.workIndex.tokenRequired ? (
              <Badge variant="secondary">
                {t("overview.tokenRequired", { count: data.workIndex.tokenCount + (data.workIndex.envToken ? 1 : 0) })}
              </Badge>
            ) : (
              <Badge variant="warning">{t("overview.open")}</Badge>
            )}
            <span
              className="text-xs text-muted-foreground tabular"
              title={data.index.updatedAt ? formatDateTime(data.index.updatedAt, lng) : undefined}
            >
              {data.index.updatedAt
                ? t("overview.revisionUpdated", {
                    revision: formatNumber(data.index.revision, lng),
                    time: formatRelative(data.index.updatedAt, now, lng),
                  })
                : t("overview.revision", { revision: formatNumber(data.index.revision, lng) })}
            </span>
          </div>
        ) : (
          <Skeleton className="h-6 w-40" />
        )}
      </CardContent>
    </Card>
  );
}
