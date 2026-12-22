import { ChevronRight, CircleAlert, CircleCheck, RefreshCw, TriangleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Link } from "@/app/router";
import { Button } from "@/components/ui/button";
import { Card, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { usePauseNotice, usePauseReasonText } from "@/features/downloads/labels";
import type { AttentionItem } from "@/features/overview/attention";
import { ApiError } from "@/lib/api";
import { useErrorText } from "@/lib/errorText";
import { formatNumber } from "@/lib/format";
import { locale } from "@/lib/i18n";

type AttentionText = {
  tone: "error" | "warning";
  title: string;
  help?: string | null;
  link: { href: string; label: string };
};

/** What each item says, and the page that deals with it. */
function useAttentionText() {
  const { t } = useTranslation();
  const errorText = useErrorText();
  const pauseNotice = usePauseNotice();
  const reasonText = usePauseReasonText();
  const lng = locale();
  const downloads = { href: "/downloads", label: t("overview.attention.openDownloads") };
  return (item: AttentionItem): AttentionText => {
    switch (item.kind) {
      case "downloads_unavailable":
        return { tone: "error", title: t("overview.attention.unavailable"), help: item.message, link: downloads };
      case "queue_paused": {
        const { help, fix } = pauseNotice(item.reason);
        return {
          tone: "warning",
          title: t("overview.attention.paused", { reason: reasonText(item.reason) }),
          help,
          link: fix ?? downloads,
        };
      }
      case "mega_problem":
        return {
          tone: "warning",
          title: item.message,
          link: { href: "/settings", label: t("downloads.pauseAction.mega_unavailable") },
        };
      case "import_failed":
        return {
          tone: "error",
          title: t("overview.attention.importFailed"),
          help: errorText(new ApiError(0, item.errorCode, item.message ?? "")),
          link: { href: `/imports/${item.importId}`, label: t("overview.attention.viewImport") },
        };
      case "downloads_failed":
        return {
          tone: "error",
          title: t("overview.attention.failedDownloads", {
            count: item.count,
            formatted: formatNumber(item.count, lng),
          }),
          link: downloads,
        };
      case "import_errors":
        return {
          tone: "warning",
          title: t("overview.attention.rowErrors", { count: item.count, formatted: formatNumber(item.count, lng) }),
          link: { href: `/imports/${item.importId}`, label: t("overview.attention.viewErrors") },
        };
    }
  };
}

/**
 * The items as they become known. It says that nothing needs attention only
 * once every source has answered.
 */
export function AttentionCard({
  items,
  pending,
  onRetry,
}: {
  items: AttentionItem[];
  /** A source has not answered yet. */
  pending: boolean;
  /** Set when a source failed, to ask it again. */
  onRetry: (() => void) | null;
}) {
  const { t } = useTranslation();
  const text = useAttentionText();
  const unchecked = onRetry ? (
    <div className="flex min-h-12 items-center gap-3 px-4 py-2 text-sm text-muted-foreground">
      <TriangleAlert className="h-4 w-4 shrink-0 text-warning" aria-hidden="true" />
      <span className="min-w-0 flex-1">{t("overview.attention.unchecked")}</span>
      <Button variant="outline" size="sm" onClick={onRetry}>
        <RefreshCw />
        {t("common.retry")}
      </Button>
    </div>
  ) : null;

  if (items.length === 0) {
    return (
      <Card role="status">
        {unchecked ??
          (pending ? (
            <div className="flex min-h-12 items-center px-4">
              <Skeleton className="h-4 w-48" />
            </div>
          ) : (
            <div className="flex min-h-12 items-center gap-3 px-4 text-sm">
              <CircleCheck className="h-4 w-4 shrink-0 text-success" aria-hidden="true" />
              {t("overview.attention.clear")}
            </div>
          ))}
      </Card>
    );
  }
  return (
    <Card>
      <CardHeader className="border-b pb-[var(--card-padding)]">
        <CardTitle>
          {t("overview.attention.title")}{" "}
          <span className="font-normal text-muted-foreground tabular">{formatNumber(items.length, locale())}</span>
        </CardTitle>
      </CardHeader>
      <ul className="divide-y">
        {items.map((item) => (
          <AttentionRow key={item.kind} {...text(item)} />
        ))}
      </ul>
      {unchecked ? <div className="border-t">{unchecked}</div> : null}
    </Card>
  );
}

function AttentionRow({ tone, title, help, link }: AttentionText) {
  const Icon = tone === "error" ? CircleAlert : TriangleAlert;
  return (
    <li className="flex items-start gap-3 px-4 py-3 text-sm">
      <Icon
        className={tone === "error" ? "mt-0.5 h-4 w-4 shrink-0 text-error" : "mt-0.5 h-4 w-4 shrink-0 text-warning"}
        aria-hidden="true"
      />
      <div className="flex min-w-0 flex-1 flex-col gap-x-4 gap-y-1.5 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0 break-words">
          <div className="font-medium">{title}</div>
          {help ? <div className="mt-0.5 text-muted-foreground">{help}</div> : null}
        </div>
        <Link
          href={link.href}
          className="inline-flex shrink-0 items-center gap-0.5 self-start font-medium text-primary hover:underline"
        >
          {link.label}
          <ChevronRight className="h-4 w-4" aria-hidden="true" />
        </Link>
      </div>
    </li>
  );
}
