import { ArrowLeft, ChevronDown, Download } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Link } from "@/app/router";
import { EmptyState, ErrorCard, Notice } from "@/components/feedback";
import { PageColumn, PageHeader } from "@/components/page";
import { buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { NativeSelect } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { ImportStatusBadge, useImportLabels } from "@/features/imports/labels";
import { Pager } from "@/features/works/Pager";
import { api, ApiError, type ImportStats, type ImportSummary } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";
import { formatBytes, formatDateTime, formatDuration, formatNumber } from "@/lib/format";
import { useInterval, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

const statOrder: (keyof ImportStats)[] = [
  "totalRows",
  "inserted",
  "updated",
  "unchanged",
  "restored",
  "removed",
  "linkSetsChanged",
  "indexChanged",
  "errors",
];

export function ImportDetailPage({ id }: { id: number }) {
  const { t } = useTranslation();
  const summary = useQuery(`import:${id}`, (signal) => api.import(id, signal));
  const data = summary.data;
  useInterval(summary.reload, data?.status === "running" ? 2_000 : null);

  const back = (
    <Link
      href="/imports"
      aria-label={t("importDetail.back")}
      title={t("importDetail.back")}
      className="-ml-1 inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
    >
      <ArrowLeft className="h-4 w-4" />
    </Link>
  );

  return (
    <PageColumn>
      <PageHeader title={t("importDetail.title", { id })} leading={back} />
      {summary.error && !data ? (
        summary.error instanceof ApiError && summary.error.code === "not_found" ? (
          <Card>
            <EmptyState>{t("importDetail.notFound")}</EmptyState>
          </Card>
        ) : (
          <ErrorCard error={summary.error} onRetry={summary.reload} />
        )
      ) : data ? (
        <div className="space-y-5">
          <SummaryCard summary={data} />
          <ErrorsCard id={id} errorCount={data.stats.errors} running={data.status === "running"} />
        </div>
      ) : (
        <Card className="space-y-3 p-4">
          <Skeleton className="h-5 w-1/3" />
          <Skeleton className="h-4 w-2/3" />
          <Skeleton className="h-4 w-1/2" />
        </Card>
      )}
    </PageColumn>
  );
}

function Item({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 truncate text-sm">{children}</dd>
    </div>
  );
}

function SummaryCard({ summary }: { summary: ImportSummary }) {
  const { t } = useTranslation();
  const labels = useImportLabels();
  const errorText = useErrorText();
  const lng = locale();
  const onOff = (value: boolean) => (value ? t("common.on") : t("common.off"));
  return (
    <Card>
      <CardHeader>
        <CardTitle className="min-w-0 truncate font-mono text-sm" title={summary.sourceName}>
          {summary.sourceName}
        </CardTitle>
        <ImportStatusBadge status={summary.status} />
      </CardHeader>
      <CardContent className="space-y-4">
        {summary.status === "failed" && summary.errorCode ? (
          <Notice tone="error">{errorText(new ApiError(0, summary.errorCode, summary.message ?? ""))}</Notice>
        ) : null}
        <dl className="grid grid-cols-2 gap-x-4 gap-y-3 sm:grid-cols-3">
          <Item label={t("importDetail.kind")}>{labels.kind(summary.sourceKind)}</Item>
          <Item label={t("importDetail.size")}>
            <span className="tabular">{formatBytes(summary.sourceSize, lng)}</span>
          </Item>
          <Item label={t("importDetail.trigger")}>{labels.trigger(summary.trigger)}</Item>
          <Item label={t("importDetail.fullSync")}>{onOff(summary.fullSync)}</Item>
          <Item label={t("importDetail.allowLargeRemoval")}>{onOff(summary.allowLargeRemoval)}</Item>
          <Item label={t("importDetail.duration")}>
            <span className="tabular">{formatDuration(summary.startedAt, summary.finishedAt)}</span>
          </Item>
          <Item label={t("importDetail.started")}>{formatDateTime(summary.startedAt, lng)}</Item>
          <Item label={t("importDetail.finished")}>{formatDateTime(summary.finishedAt, lng)}</Item>
        </dl>
        <dl className="grid grid-cols-3 gap-px overflow-hidden rounded-md border bg-border lg:grid-cols-9">
          {statOrder.map((key) => (
            <div key={key} className="flex flex-col justify-between bg-card px-3 py-2">
              <dt className="text-xs leading-tight text-muted-foreground">{labels.stat(key)}</dt>
              <dd
                className={cn(
                  "mt-0.5 text-right text-base font-semibold tabular",
                  summary.stats[key] === 0 && "font-normal text-muted-foreground",
                  key === "errors" && summary.stats.errors > 0 && "text-warning-foreground",
                )}
              >
                {formatNumber(summary.stats[key], lng)}
              </dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  );
}

const errorsPageSize = 50;

function ErrorsCard({ id, errorCount, running }: { id: number; errorCount: number; running: boolean }) {
  const { t } = useTranslation();
  const lng = locale();
  const [type, setType] = useState("");
  const [page, setPage] = useState(1);
  const [expanded, setExpanded] = useState<Set<number>>(() => new Set());
  const errors = useQuery(running ? null : `errors:${id}:${type}:${page}`, (signal) =>
    api.importErrors(id, { page, pageSize: errorsPageSize, type: type || undefined }, signal),
  );
  const data = errors.data;

  const toggle = (rowId: number) =>
    setExpanded((current) => {
      const next = new Set(current);
      if (next.has(rowId)) next.delete(rowId);
      else next.add(rowId);
      return next;
    });

  return (
    <section>
      <Card className="overflow-hidden">
        <CardHeader className="flex-wrap border-b pb-[var(--card-padding)]">
          <CardTitle>
            {t("importDetail.errors.title")}{" "}
            <span className="font-normal text-muted-foreground tabular">{formatNumber(errorCount, lng)}</span>
          </CardTitle>
          {errorCount > 0 ? (
            <div className="flex flex-wrap items-center gap-2">
              <NativeSelect
                fieldSize="sm"
                aria-label={t("importDetail.errors.typeFilter")}
                value={type}
                onChange={(event) => {
                  setType(event.target.value);
                  setPage(1);
                }}
                className="w-52"
              >
                <option value="">{t("importDetail.errors.allTypes")}</option>
                {data?.types.map((item) => (
                  <option key={item.value} value={item.value}>
                    {t("importDetail.errors.typeOption", { type: item.value, count: formatNumber(item.count, lng) })}
                  </option>
                ))}
              </NativeSelect>
              <a
                href={api.importErrorsCsvUrl(id)}
                download={`import-${id}-errors.csv`}
                className={buttonVariants({ variant: "outline", size: "sm" })}
              >
                <Download />
                {t("importDetail.errors.downloadCsv")}
              </a>
            </div>
          ) : null}
        </CardHeader>
        {running ? (
          <EmptyState>{t("importDetail.errors.running")}</EmptyState>
        ) : errors.error && !data ? (
          <ErrorCard error={errors.error} onRetry={errors.reload} className="border-0 shadow-none" />
        ) : data && data.total === 0 ? (
          <EmptyState>{type ? t("importDetail.errors.emptyType") : t("importDetail.errors.empty")}</EmptyState>
        ) : (
          <div className="app-scrollbar overflow-x-auto">
            <table className="w-full min-w-[40rem] table-fixed border-collapse text-sm">
              <thead className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
                <tr>
                  <th scope="col" className="w-16 px-3 py-2 text-right font-medium">
                    {t("importDetail.errors.row")}
                  </th>
                  <th scope="col" className="w-28 px-3 py-2 font-medium">
                    {t("importDetail.errors.code")}
                  </th>
                  <th scope="col" className="w-52 px-3 py-2 font-medium">
                    {t("importDetail.errors.type")}
                  </th>
                  <th scope="col" className="px-3 py-2 font-medium">
                    {t("importDetail.errors.message")}
                  </th>
                  <th scope="col" className="w-48 px-3 py-2 font-medium">
                    {t("importDetail.errors.rawValue")}
                  </th>
                </tr>
              </thead>
              <tbody className={cn(errors.loading && data && "opacity-60")}>
                {data
                  ? data.items.map((item) => {
                      const open = expanded.has(item.id);
                      return (
                        <tr key={item.id} className="border-b align-top last:border-b-0">
                          <td className="px-3 py-2 text-right tabular">{formatNumber(item.rowNumber, lng)}</td>
                          <td
                            className="truncate px-3 py-2 font-mono text-[0.8125rem]"
                            title={item.workCode ?? undefined}
                          >
                            {item.workCode ?? "—"}
                          </td>
                          <td className="truncate px-3 py-2 font-mono text-xs" title={item.errorType}>
                            {item.errorType}
                          </td>
                          <td className="px-3 py-2">{item.message}</td>
                          <td className="px-3 py-2">
                            {item.rawValue ? (
                              <button
                                type="button"
                                onClick={() => toggle(item.id)}
                                aria-expanded={open}
                                title={open ? t("importDetail.errors.collapse") : t("importDetail.errors.expand")}
                                className="flex w-full min-w-0 items-start gap-1 rounded text-left font-mono text-xs hover:text-primary"
                              >
                                <span
                                  className={cn("min-w-0 flex-1", open ? "whitespace-pre-wrap break-all" : "truncate")}
                                >
                                  {item.rawValue}
                                </span>
                                <ChevronDown
                                  className={cn(
                                    "mt-0.5 h-3.5 w-3.5 shrink-0 transition-transform",
                                    open && "rotate-180",
                                  )}
                                />
                              </button>
                            ) : (
                              <span className="text-muted-foreground">—</span>
                            )}
                          </td>
                        </tr>
                      );
                    })
                  : Array.from({ length: 3 }, (_, index) => (
                      <tr key={index} className="border-b last:border-b-0">
                        <td className="px-3 py-3" colSpan={5}>
                          <Skeleton className="h-4 w-full" />
                        </td>
                      </tr>
                    ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
      {data && data.total > errorsPageSize ? (
        <Pager page={page} pageSize={errorsPageSize} total={data.total} onPage={setPage} />
      ) : null}
    </section>
  );
}
