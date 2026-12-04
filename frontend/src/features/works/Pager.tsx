import { ChevronLeft, ChevronRight } from "lucide-react";
import { useTranslation } from "react-i18next";

import { IconButton } from "@/components/ui/icon-button";
import { NativeSelect } from "@/components/ui/input";
import { cn } from "@/lib/cn";
import { formatNumber } from "@/lib/format";
import { locale } from "@/lib/i18n";

import { pagerItems } from "./urlState";

export function Pager({
  page,
  pageSize,
  total,
  pageSizes,
  onPage,
  onPageSize,
}: {
  page: number;
  pageSize: number;
  total: number;
  /** Omit to hide the page size select. */
  pageSizes?: readonly number[];
  onPage: (page: number) => void;
  onPageSize?: (pageSize: number) => void;
}) {
  const { t } = useTranslation();
  const totalPages = Math.max(1, Math.ceil(total / pageSize));
  const items = pagerItems(Math.min(page, totalPages), totalPages);
  return (
    <nav aria-label={t("pager.label")} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 pt-3">
      {pageSizes && onPageSize ? (
        <label className="flex items-center gap-2 text-sm text-muted-foreground">
          <span>{t("pager.pageSize")}</span>
          <NativeSelect
            fieldSize="sm"
            value={pageSize}
            onChange={(event) => onPageSize(Number(event.target.value))}
            className="w-20"
          >
            {pageSizes.map((size) => (
              <option key={size} value={size}>
                {size}
              </option>
            ))}
          </NativeSelect>
        </label>
      ) : (
        <span />
      )}
      <div className="flex items-center gap-1">
        <IconButton title={t("pager.previous")} disabled={page <= 1} onClick={() => onPage(page - 1)}>
          <ChevronLeft className="h-4 w-4" />
        </IconButton>
        <span className="px-2 text-sm text-muted-foreground tabular sm:hidden">
          {t("pager.pageOf", { page: formatNumber(page, locale()), total: formatNumber(totalPages, locale()) })}
        </span>
        <div className="hidden items-center gap-1 sm:flex">
          {items.map((item, index) =>
            item === "gap" ? (
              <span key={`gap-${index}`} className="w-6 text-center text-sm text-muted-foreground" aria-hidden="true">
                …
              </span>
            ) : (
              <button
                key={item}
                type="button"
                aria-current={item === page ? "page" : undefined}
                aria-label={t("pager.page", { page: item })}
                onClick={() => onPage(item)}
                className={cn(
                  "h-8 min-w-8 rounded-md px-2 text-sm tabular transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  item === page
                    ? "bg-primary font-medium text-primary-foreground"
                    : "text-muted-foreground hover:bg-muted hover:text-foreground",
                )}
              >
                {formatNumber(item, locale())}
              </button>
            ),
          )}
        </div>
        <IconButton title={t("pager.next")} disabled={page >= totalPages} onClick={() => onPage(page + 1)}>
          <ChevronRight className="h-4 w-4" />
        </IconButton>
      </div>
    </nav>
  );
}
