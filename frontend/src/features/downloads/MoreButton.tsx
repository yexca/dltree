import { useTranslation } from "react-i18next";

import { formatNumber } from "@/lib/format";
import { locale } from "@/lib/i18n";

/** The last line of a shortened list: shows the `hidden` rest, or folds an expanded list again. */
export function MoreButton({
  hidden,
  expanded,
  onToggle,
}: {
  hidden: number;
  expanded: boolean;
  onToggle: () => void;
}) {
  const { t } = useTranslation();
  if (hidden <= 0 && !expanded) return null;
  return (
    <button
      type="button"
      aria-expanded={expanded}
      onClick={onToggle}
      className="block w-full border-t px-4 py-2 text-left text-sm font-medium text-primary transition-colors hover:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
    >
      {expanded
        ? t("downloads.fewer")
        : t("downloads.more", { count: hidden, formatted: formatNumber(hidden, locale()) })}
    </button>
  );
}
