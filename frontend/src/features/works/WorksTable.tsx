import { ArrowDown, ArrowUp, Check, Pause } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { countedFiles, pageSelection, type Selection } from "@/features/works/selection";
import type { SortOrder, WorkListItem, WorkSort } from "@/lib/api";
import { cn } from "@/lib/cn";
import { formatBytes, formatDateTime, formatNumber, formatRelative, formatSaleDate } from "@/lib/format";
import { locale } from "@/lib/i18n";
import { useNow } from "@/lib/hooks";

// Columns appear as the table's own width allows, so the table stays readable
// beside the detail drawer as well as on a phone.
const col = {
  code: "hidden @md:table-cell",
  type: "hidden @2xl:table-cell",
  /** Not beside the drawer, which shows the date too: the title needs the room. */
  saleDate: "hidden @4xl:table-cell",
  /** Below this width the size cell shows the file state on a second line. */
  files: "hidden @xl:table-cell",
  updated: "hidden @5xl:table-cell",
};

function SortHeader({
  label,
  sortKey,
  sort,
  order,
  onSort,
  align = "left",
  className,
}: {
  label: string;
  sortKey: WorkSort;
  sort: WorkSort;
  order: SortOrder;
  onSort: (sort: WorkSort) => void;
  align?: "left" | "right";
  className?: string;
}) {
  const active = sort === sortKey;
  const Arrow = order === "asc" ? ArrowUp : ArrowDown;
  return (
    <th
      scope="col"
      aria-sort={active ? (order === "asc" ? "ascending" : "descending") : undefined}
      className={cn("px-3 py-2 font-medium", align === "right" && "text-right", className)}
    >
      <button
        type="button"
        onClick={() => onSort(sortKey)}
        className={cn(
          "inline-flex items-center gap-1 rounded hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
          active && "text-foreground",
          align === "right" && "flex-row-reverse",
        )}
      >
        {label}
        {active ? <Arrow className="h-3.5 w-3.5 text-primary" aria-hidden="true" /> : null}
      </button>
    </th>
  );
}

function PlainHeader({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <th scope="col" className={cn("px-3 py-2 font-medium", className)}>
      {children}
    </th>
  );
}

/** How many of the work's files are downloaded, with an icon while they are queued or once all are. */
function FilesState({ work, held, className }: { work: WorkListItem; held: boolean; className?: string }) {
  const { t } = useTranslation();
  const lng = locale();
  const files = countedFiles(work);
  const complete = files > 0 && work.downloadedLinkCount >= files;
  const title = work.downloadActive
    ? held
      ? t("works.filesPaused")
      : t("works.filesActive")
    : complete
      ? t("works.filesComplete")
      : undefined;
  return (
    <span
      className={cn(
        "inline-flex items-center justify-end gap-1",
        work.downloadedLinkCount === 0 && "text-muted-foreground",
        className,
      )}
      title={title}
    >
      {work.downloadActive ? (
        held ? (
          <Pause className="size-3.5 text-warning" aria-hidden="true" />
        ) : (
          <Spinner className="size-3.5 text-primary" />
        )
      ) : complete ? (
        <Check className="h-3.5 w-3.5 text-success" aria-hidden="true" />
      ) : null}
      {t("works.filesOf", {
        done: formatNumber(work.downloadedLinkCount, lng),
        total: formatNumber(files, lng),
      })}
    </span>
  );
}

export function WorksTable({
  items,
  stale,
  held,
  pageSize,
  sort,
  order,
  selected,
  selection,
  onSort,
  onSelect,
  onToggle,
  onTogglePage,
}: {
  items: WorkListItem[] | undefined;
  /** The rows answer the previous filters or page: they are dimmed until the new ones come. */
  stale: boolean;
  /** The queue is paused with nothing running: queued works wait instead of downloading. */
  held: boolean;
  pageSize: number;
  sort: WorkSort;
  order: SortOrder;
  selected: string | null;
  selection: Selection;
  onSort: (sort: WorkSort) => void;
  onSelect: (code: string) => void;
  onToggle: (item: WorkListItem) => void;
  onTogglePage: () => void;
}) {
  const { t } = useTranslation();
  const now = useNow();
  const lng = locale();
  const pageState = items ? pageSelection(selection, items) : "none";
  return (
    <div className="@container">
      <table className="w-full table-fixed border-collapse text-sm">
        {/* Sticks under the narrow layout's top bar. The line is a shadow: a collapsed border stays behind. */}
        <thead className="sticky top-14 z-10 bg-card text-left text-xs text-muted-foreground lg:top-0">
          <tr className="bg-muted/40 [&>th]:shadow-[inset_0_-1px_0_hsl(var(--border))]">
            <th scope="col" className="w-10 py-2 pl-3 pr-0">
              <Checkbox
                checked={pageState === "all"}
                indeterminate={pageState === "some"}
                disabled={!items || items.length === 0}
                onCheckedChange={onTogglePage}
                aria-label={t("works.select.page")}
                title={t("works.select.page")}
              />
            </th>
            <SortHeader
              label={t("works.columns.code")}
              sortKey="code"
              {...{ sort, order, onSort }}
              className={cn("w-28 @lg:w-32", col.code)}
            />
            <SortHeader label={t("works.columns.title")} sortKey="title" {...{ sort, order, onSort }} />
            <PlainHeader className={cn("w-28", col.type)}>{t("works.columns.type")}</PlainHeader>
            <SortHeader
              label={t("works.columns.saleDate")}
              sortKey="saleDate"
              {...{ sort, order, onSort }}
              className={cn("w-32", col.saleDate)}
            />
            <SortHeader
              label={t("works.columns.size")}
              sortKey="size"
              align="right"
              {...{ sort, order, onSort }}
              className="w-28"
            />
            <PlainHeader className={cn("w-24 text-right", col.files)}>{t("works.columns.files")}</PlainHeader>
            <SortHeader
              label={t("works.columns.updated")}
              sortKey="updated"
              align="right"
              {...{ sort, order, onSort }}
              className={cn("w-32", col.updated)}
            />
          </tr>
        </thead>
        <tbody className={cn("transition-opacity", stale && "opacity-60")}>
          {items === undefined
            ? Array.from({ length: Math.min(pageSize, 12) }, (_, index) => (
                <tr key={index} className="border-b last:border-b-0">
                  <td className="py-3 pl-3 pr-0">
                    <Skeleton className="h-5 w-5" />
                  </td>
                  <td className={cn("px-3 py-3", col.code)}>
                    <Skeleton className="h-4 w-24" />
                  </td>
                  <td className="px-3 py-3">
                    <Skeleton className="h-4 w-3/4" />
                    <Skeleton className="mt-1.5 h-3 w-1/2" />
                  </td>
                  <td className={cn("px-3 py-3", col.type)}>
                    <Skeleton className="h-4 w-14" />
                  </td>
                  <td className={cn("px-3 py-3", col.saleDate)}>
                    <Skeleton className="h-4 w-20" />
                  </td>
                  <td className="px-3 py-3">
                    <Skeleton className="ml-auto h-4 w-14" />
                  </td>
                  <td className={cn("px-3 py-3", col.files)}>
                    <Skeleton className="ml-auto h-4 w-6" />
                  </td>
                  <td className={cn("px-3 py-3", col.updated)}>
                    <Skeleton className="ml-auto h-4 w-20" />
                  </td>
                </tr>
              ))
            : items.map((work) => {
                const byline = [work.circle, work.voiceActors.join(", ")].filter(Boolean).join(" · ");
                const isSelected = work.code === selected;
                const checked = selection.has(work.code);
                return (
                  <tr
                    key={work.code}
                    tabIndex={0}
                    aria-selected={isSelected}
                    onClick={() => onSelect(work.code)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        onSelect(work.code);
                      }
                    }}
                    className={cn(
                      "cursor-pointer scroll-mb-20 scroll-mt-24 border-b outline-none transition-colors last:border-b-0 lg:scroll-mt-10 hover:bg-muted/60 focus-visible:bg-muted/60 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
                      checked && "bg-primary/5",
                      isSelected && "bg-accent/70 hover:bg-accent/70",
                      work.deleted && "text-muted-foreground",
                    )}
                  >
                    <td
                      className="py-2.5 pl-3 pr-0"
                      onClick={(event) => event.stopPropagation()}
                      onKeyDown={(event) => event.stopPropagation()}
                    >
                      <Checkbox
                        checked={checked}
                        onCheckedChange={() => onToggle(work)}
                        aria-label={t("works.select.row", { code: work.code })}
                      />
                    </td>
                    <td className={cn("truncate px-3 py-2.5 font-mono text-[0.8125rem]", col.code)} title={work.code}>
                      {work.code}
                    </td>
                    <td className="px-3 py-2.5">
                      <div className="truncate font-mono text-xs text-muted-foreground @md:hidden">{work.code}</div>
                      <div className="flex min-w-0 items-center gap-2">
                        <span className="truncate font-medium" title={work.title ?? undefined}>
                          {work.title ?? t("common.untitled")}
                        </span>
                        {work.deleted ? (
                          <Badge variant="outline" className="py-0">
                            {t("works.removed")}
                          </Badge>
                        ) : null}
                      </div>
                      {byline ? (
                        <div className="truncate text-xs text-muted-foreground" title={byline}>
                          {byline}
                        </div>
                      ) : null}
                    </td>
                    <td className={cn("truncate px-3 py-2.5", col.type)} title={work.workType ?? undefined}>
                      {work.workType ?? "—"}
                    </td>
                    <td className={cn("truncate px-3 py-2.5 tabular", col.saleDate)} title={work.saleDate ?? undefined}>
                      {formatSaleDate(work.saleDate, lng)}
                    </td>
                    <td className="px-3 py-2.5 text-right tabular">
                      <div className="truncate">{formatBytes(work.sizeBytes, lng)}</div>
                      <FilesState work={work} held={held} className="flex text-xs @xl:hidden" />
                    </td>
                    <td className={cn("px-3 py-2.5 text-right tabular", col.files)}>
                      <FilesState work={work} held={held} />
                    </td>
                    <td
                      className={cn("truncate px-3 py-2.5 text-right text-muted-foreground tabular", col.updated)}
                      title={formatDateTime(work.updatedAt, lng)}
                    >
                      {formatRelative(work.updatedAt, now, lng)}
                    </td>
                  </tr>
                );
              })}
        </tbody>
      </table>
    </div>
  );
}
