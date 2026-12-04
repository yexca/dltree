import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Link, navigate } from "@/app/router";
import { EmptyState, ErrorCard } from "@/components/feedback";
import { Card, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Pager } from "@/features/works/Pager";
import { api } from "@/lib/api";
import { cn } from "@/lib/cn";
import { formatDateTime, formatDuration, formatNumber, formatRelative } from "@/lib/format";
import { useNow, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

import { ImportStatusBadge, useImportLabels } from "./labels";

const pageSize = 20;

// The fixed-width columns appear only once the file name keeps about 13rem.
const col = {
  started: "hidden @md:table-cell",
  duration: "hidden @4xl:table-cell",
  counts: "hidden @3xl:table-cell",
};

export function ImportHistory({ refreshKey }: { refreshKey: number }) {
  const { t } = useTranslation();
  const labels = useImportLabels();
  const now = useNow();
  const lng = locale();
  const [page, setPage] = useState(1);
  const history = useQuery(`imports:${page}:${refreshKey}`, (signal) => api.imports(page, pageSize, signal));
  const items = history.data?.items;

  return (
    <section>
      <Card className="overflow-hidden">
        <CardHeader className="border-b pb-[var(--card-padding)]">
          <CardTitle>{t("imports.history.title")}</CardTitle>
        </CardHeader>
        {history.error && !history.loading && !items ? (
          <ErrorCard error={history.error} onRetry={history.reload} className="border-0 shadow-none" />
        ) : items && items.length === 0 ? (
          <EmptyState>{t("imports.history.empty")}</EmptyState>
        ) : (
          <div className="@container">
            <table className="w-full table-fixed border-collapse text-sm">
              <thead className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
                <tr>
                  <th scope="col" className={cn("w-32 px-3 py-2 font-medium", col.started)}>
                    {t("imports.history.started")}
                  </th>
                  <th scope="col" className="px-3 py-2 font-medium">
                    {t("imports.history.file")}
                  </th>
                  <th scope="col" className="w-28 px-3 py-2 font-medium">
                    {t("imports.history.status")}
                  </th>
                  <th scope="col" className={cn("w-20 px-3 py-2 text-right font-medium", col.duration)}>
                    {t("imports.history.duration")}
                  </th>
                  {(["inserted", "updated", "removed", "errors"] as const).map((key) => (
                    <th
                      key={key}
                      scope="col"
                      className={cn("w-[4.75rem] px-3 py-2 text-right font-medium", col.counts)}
                    >
                      {labels.stat(key)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className={cn(history.loading && items && "opacity-60")}>
                {items
                  ? items.map((item) => (
                      <tr
                        key={item.id}
                        onClick={(event) => {
                          if ((event.target as HTMLElement).closest("a")) return;
                          navigate(`/imports/${item.id}`);
                        }}
                        className="cursor-pointer border-b transition-colors last:border-b-0 hover:bg-muted/60"
                      >
                        <td
                          className={cn("truncate px-3 py-2.5 text-muted-foreground", col.started)}
                          title={formatDateTime(item.startedAt, lng)}
                        >
                          {formatRelative(item.startedAt, now, lng)}
                        </td>
                        <td className="px-3 py-2">
                          <Link
                            href={`/imports/${item.id}`}
                            className="block truncate font-mono text-[0.8125rem] hover:text-primary hover:underline"
                            title={item.sourceName}
                          >
                            {item.sourceName}
                          </Link>
                          <div className="truncate text-xs text-muted-foreground">
                            {labels.kind(item.sourceKind)}
                            <span className="@md:hidden"> · {formatRelative(item.startedAt, now, lng)}</span>
                          </div>
                        </td>
                        <td className="px-3 py-2.5">
                          <ImportStatusBadge status={item.status} />
                        </td>
                        <td className={cn("px-3 py-2.5 text-right tabular", col.duration)}>
                          {item.finishedAt ? formatDuration(item.startedAt, item.finishedAt) : "—"}
                        </td>
                        {(["inserted", "updated", "removed", "errors"] as const).map((key) => (
                          <td
                            key={key}
                            className={cn(
                              "px-3 py-2.5 text-right tabular",
                              col.counts,
                              item.stats[key] === 0 && "text-muted-foreground",
                              key === "errors" && item.stats.errors > 0 && "font-medium text-warning-foreground",
                            )}
                          >
                            {item.status === "completed" ? formatNumber(item.stats[key], lng) : "—"}
                          </td>
                        ))}
                      </tr>
                    ))
                  : Array.from({ length: 4 }, (_, index) => (
                      <tr key={index} className="border-b last:border-b-0">
                        <td className="px-3 py-3" colSpan={8}>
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
