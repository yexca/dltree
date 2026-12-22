import { Download, X } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { Spinner } from "@/components/ui/spinner";
import { selectionLimit } from "@/features/works/selection";
import { formatNumber } from "@/lib/format";
import { locale } from "@/lib/i18n";

/**
 * The selection's count and actions, floating at the bottom of the list. It
 * comes last in the column, so the rows above never move when it appears.
 */
export function SelectionBar({
  count,
  matching,
  selectingAll,
  onSelectAll,
  onClear,
  onDownload,
}: {
  count: number;
  /** How many works the filters match, when selecting them all is on offer; else null. */
  matching: number | null;
  selectingAll: boolean;
  onSelectAll: () => void;
  onClear: () => void;
  onDownload: () => void;
}) {
  const { t } = useTranslation();
  const lng = locale();
  return (
    <div
      role="region"
      aria-label={t("works.select.label")}
      className="theme-floating-surface sticky bottom-[calc(1rem+var(--safe-area-bottom))] z-20 mx-auto mt-4 flex w-full items-center gap-2 rounded-lg border py-2 pl-2 pr-3 duration-150 animate-in fade-in-0 slide-in-from-bottom-2 sm:w-fit sm:min-w-96"
    >
      <IconButton title={t("works.select.clear")} disabled={selectingAll} onClick={onClear}>
        <X className="h-4 w-4" />
      </IconButton>
      <span className="whitespace-nowrap text-sm font-medium tabular">
        {t("works.select.count", { count, formatted: formatNumber(count, lng) })}
      </span>
      {matching !== null ? (
        <Button variant="ghost" size="sm" className="text-primary" disabled={selectingAll} onClick={onSelectAll}>
          {selectingAll ? <Spinner /> : null}
          {matching > selectionLimit
            ? t("works.select.first", { formatted: formatNumber(selectionLimit, lng) })
            : t("works.select.all", { formatted: formatNumber(matching, lng) })}
        </Button>
      ) : null}
      <Button size="sm" className="ml-auto" disabled={selectingAll} onClick={onDownload}>
        <Download />
        {t("works.select.download")}
      </Button>
    </div>
  );
}
