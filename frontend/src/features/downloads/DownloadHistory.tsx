import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Link, navigate } from "@/app/router";
import { EmptyState, ErrorCard } from "@/components/feedback";
import { Card, CardHeader, CardTitle } from "@/components/ui/card";
import { NativeSelect } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { DownloadStatusBadge, useDownloadStatusText } from "@/features/downloads/labels";
import { Pager } from "@/features/works/Pager";
import { api, type DownloadResult } from "@/lib/api";
import { cn } from "@/lib/cn";
import { formatBytes, formatDateTime, formatDuration, formatNumber, formatRelative } from "@/lib/format";
import { useNow, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

const pageSize = 20;

const results: DownloadResult[] = ["completed", "failed", "canceled"];

// Columns appear as the card's own width allows.
const col = {
  finished: "hidden @md:table-cell",
  code: "hidden @lg:table-cell",
  files: "hidden @2xl:table-cell",
  size: "hidden @xl:table-cell",
  duration: "hidden @3xl:table-cell",
};

/** Finished downloads, newest first, by result. */
export function DownloadHistory({ refreshKey }: { refreshKey: number }) {
  const { t } = useTranslation();
  const now = useNow();
  const lng = locale();
  const [page, setPage] = useState(1);
  const [result, setResult] = useState<DownloadResult | null>(null);
  const statusText = useDownloadStatusText();
  const history = useQuery(`downloads:history:${result}:${page}:${refreshKey}`, (signal) =>
    api.downloads({ view: "history", status: result ?? undefined, page, pageSize }, signal),
  );
  const items = history.data?.items;
  return (
    <section>
      <Card className="overflow-hidden">
        <CardHeader className="border-b pb-[var(--card-padding)]">
          <CardTitle>{t("downloads.history.title")}</CardTitle>
          <NativeSelect
            fieldSize="sm"
            aria-label={t("downloads.history.result")}
            value={result ?? ""}
            onChange={(event) => {
              setResult((event.target.value || null) as DownloadResult | null);
              setPage(1);
            }}
            className="-my-1 w-36"
          >
            <option value="">{t("downloads.history.allResults")}</option>
            {results.map((value) => (
              <option key={value} value={value}>
                {statusText(value)}
              </option>
            ))}
          </NativeSelect>
        </CardHeader>
        {history.error && !items ? (
          <ErrorCard error={history.error} onRetry={history.reload} className="border-0 shadow-none" />
        ) : items && items.length === 0 ? (
          <EmptyState>{result ? t("downloads.history.emptyResult") : t("downloads.history.empty")}</EmptyState>
        ) : (
          <div className="@container">
            <table className="w-full table-fixed border-collapse text-sm">
              <thead className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
                <tr>
                  <th scope="col" className={cn("w-32 px-3 py-2 font-medium", col.finished)}>
                    {t("downloads.history.finished")}
                  </th>
                  <th scope="col" className={cn("w-28 px-3 py-2 font-medium", col.code)}>
                    {t("downloads.history.code")}
                  </th>
                  <th scope="col" className="px-3 py-2 font-medium">
                    {t("downloads.history.work")}
                  </th>
                  <th scope="col" className="w-28 px-3 py-2 font-medium">
                    {t("downloads.history.status")}
                  </th>
                  <th scope="col" className={cn("w-20 px-3 py-2 text-right font-medium", col.files)}>
                    {t("downloads.history.files")}
                  </th>
                  <th scope="col" className={cn("w-24 px-3 py-2 text-right font-medium", col.size)}>
                    {t("downloads.history.size")}
                  </th>
                  <th scope="col" className={cn("w-24 px-3 py-2 text-right font-medium", col.duration)}>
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
                          className={cn("truncate px-3 py-2.5 text-muted-foreground", col.finished)}
                          title={formatDateTime(item.finishedAt, lng)}
                        >
                          {formatRelative(item.finishedAt, now, lng)}
                        </td>
                        <td
                          className={cn("truncate px-3 py-2.5 font-mono text-[0.8125rem]", col.code)}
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
                        <td className={cn("px-3 py-2.5 text-right tabular", col.files)}>
                          {t("works.filesOf", {
                            done: formatNumber(item.counts.completed, lng),
                            total: formatNumber(item.counts.total, lng),
                          })}
                        </td>
                        <td className={cn("truncate px-3 py-2.5 text-right tabular", col.size)}>
                          {formatBytes(item.totalBytes, lng)}
                        </td>
                        <td className={cn("px-3 py-2.5 text-right tabular", col.duration)}>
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
      {history.data && history.data.total > pageSize ? (
        <Pager page={page} pageSize={pageSize} total={history.data.total} onPage={setPage} />
      ) : null}
    </section>
  );
}
