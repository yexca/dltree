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
import { MegaStatusBadge } from "@/features/mega";
import { api, type ImportSummary, type Overview } from "@/lib/api";
import { formatBytes, formatDateTime, formatNumber, formatRelative } from "@/lib/format";
import { useNow, useOnChange, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

export function OverviewPage() {
  const { t } = useTranslation();
  const overview = useQuery("overview", (signal) => api.overview(signal));
  const data = overview.data;
  // The shell already polls the import job and the queue: reload the counts
  // when either moves, instead of polling the overview too.
  const { active } = useActiveJob();
  const { status: queue } = useQueue();
  useOnChange(active?.id ?? "", overview.reload);
  useOnChange(queueActivityKey(queue), overview.reload);
  return (
    <PageColumn>
      <PageHeader title={t("overview.title")} />
      {overview.error && !data ? (
        <ErrorCard error={overview.error} onRetry={overview.reload} />
      ) : (
        <div className="space-y-5">
          <StatTiles data={data} />
          {data ? <LastImportCard summary={data.lastImport} /> : <Skeleton className="h-28 w-full rounded-lg" />}
          <div className="grid gap-5 md:grid-cols-2">
            <DownloadsCard data={data} />
            <MegaCard />
            <WorkIndexCard data={data} className="md:col-span-2" />
          </div>
        </div>
      )}
    </PageColumn>
  );
}

function Tile({ label, value, detail }: { label: string; value: ReactNode; detail?: ReactNode }) {
  return (
    <Card className="min-w-0 px-4 py-3">
      <div className="truncate text-xs font-medium text-muted-foreground">{label}</div>
      <div className="mt-1 truncate text-2xl font-semibold tabular">{value}</div>
      <div className="mt-0.5 h-4 truncate text-xs text-muted-foreground tabular">{detail}</div>
    </Card>
  );
}

function StatTiles({ data }: { data: Overview | undefined }) {
  const { t } = useTranslation();
  const now = useNow();
  const lng = locale();
  if (!data) {
    return (
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        {Array.from({ length: 4 }, (_, index) => (
          <Skeleton key={index} className="h-[5.5rem] rounded-lg" />
        ))}
      </div>
    );
  }
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <Tile label={t("overview.activeWorks")} value={formatNumber(data.works.active, lng)} />
      <Tile label={t("overview.removedWorks")} value={formatNumber(data.works.removed, lng)} />
      <Tile
        label={t("overview.files")}
        value={formatNumber(data.links.active, lng)}
        detail={formatBytes(data.links.activeBytes, lng)}
      />
      <Tile
        label={t("overview.revision")}
        value={formatNumber(data.index.revision, lng)}
        detail={
          data.index.updatedAt ? (
            <span title={formatDateTime(data.index.updatedAt, lng)}>
              {t("overview.updated", { time: formatRelative(data.index.updatedAt, now, lng) })}
            </span>
          ) : null
        }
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

function LastImportCard({ summary }: { summary: ImportSummary | null }) {
  const { t } = useTranslation();
  const labels = useImportLabels();
  const now = useNow();
  const lng = locale();
  if (!summary) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t("overview.lastImport")}</CardTitle>
        </CardHeader>
        <EmptyState
          action={
            <Link href="/imports" className={buttonVariants()}>
              {t("overview.importWorkbook")}
            </Link>
          }
        >
          {t("overview.noImports")}
        </EmptyState>
      </Card>
    );
  }
  const counts = resultCounts.filter((key) => summary.stats[key] > 0);
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("overview.lastImport")}</CardTitle>
        <CardLink href={`/imports/${summary.id}`}>{t("overview.details")}</CardLink>
      </CardHeader>
      <CardContent className="space-y-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <span className="min-w-0 truncate font-mono text-sm" title={summary.sourceName}>
            {summary.sourceName}
          </span>
          <ImportStatusBadge status={summary.status} />
          <span className="text-xs text-muted-foreground" title={formatDateTime(summary.startedAt, lng)}>
            {formatRelative(summary.startedAt, now, lng)}
          </span>
        </div>
        {summary.status === "completed" ? (
          counts.length ? (
            <div className="flex flex-wrap gap-1.5">
              {counts.map((key) => (
                <Badge key={key} variant={key === "errors" ? "warning" : "secondary"} className="tabular">
                  {labels.stat(key)} {formatNumber(summary.stats[key], lng)}
                </Badge>
              ))}
            </div>
          ) : (
            <div className="text-sm text-muted-foreground">{t("imports.upload.noChanges")}</div>
          )
        ) : summary.message ? (
          <div className="text-sm text-muted-foreground">{summary.message}</div>
        ) : null}
      </CardContent>
    </Card>
  );
}

function DownloadsCard({ data }: { data: Overview | undefined }) {
  const { t } = useTranslation();
  const lng = locale();
  const queue = useQueue();
  // The queue status is live; the overview's own copy covers its first answer.
  const status = queue.status ?? data?.downloads;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("overview.downloads")}</CardTitle>
        <CardLink href="/downloads">{t("overview.manage")}</CardLink>
      </CardHeader>
      <CardContent className="space-y-2">
        {data && status ? (
          <>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
              <QueueStateBadge status={status} />
              <span className="text-sm text-muted-foreground tabular">
                {t("overview.downloadsCounts", {
                  running: formatNumber(status.running, lng),
                  queued: formatNumber(status.queued, lng),
                })}
              </span>
            </div>
            <div className="text-sm tabular">
              {t("overview.downloadedFiles", {
                done: formatNumber(data.links.downloaded, lng),
                total: formatNumber(data.links.active - data.links.par2, lng),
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

function MegaCard() {
  const { t } = useTranslation();
  const status = useQuery("mega-status", (signal) => api.megaStatus(false, signal));
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("overview.mega")}</CardTitle>
        <CardLink href="/mega">{t("overview.manage")}</CardLink>
      </CardHeader>
      <CardContent>
        {status.data ? (
          <MegaStatusBadge status={status.data} />
        ) : status.error ? (
          <Badge variant="warning">{t("overview.megaUnknown")}</Badge>
        ) : (
          <Skeleton className="h-6 w-40" />
        )}
      </CardContent>
    </Card>
  );
}

function WorkIndexCard({ data, className }: { data: Overview | undefined; className?: string }) {
  const { t } = useTranslation();
  const access = data?.workIndex;
  return (
    <Card className={className}>
      <CardHeader>
        <CardTitle>{t("overview.workIndex")}</CardTitle>
        <CardLink href="/settings">{t("overview.manage")}</CardLink>
      </CardHeader>
      <CardContent className="space-y-3">
        <BaseUrlRow />
        {access ? (
          access.tokenRequired ? (
            <Badge variant="secondary">
              {t("overview.tokenRequired", { count: access.tokenCount + (access.envToken ? 1 : 0) })}
            </Badge>
          ) : (
            <Badge variant="warning">{t("overview.open")}</Badge>
          )
        ) : (
          <Skeleton className="h-6 w-40" />
        )}
      </CardContent>
    </Card>
  );
}
