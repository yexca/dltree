import { RotateCcw } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Link } from "@/app/router";
import { ErrorCard } from "@/components/feedback";
import { Button } from "@/components/ui/button";
import { Card, CardHeader, CardTitle } from "@/components/ui/card";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { useDownloadErrorText } from "@/features/downloads/labels";
import { MoreButton } from "@/features/downloads/MoreButton";
import { useQueue } from "@/features/downloads/queue";
import { api, type DownloadSummary } from "@/lib/api";
import { useErrorText } from "@/lib/errorText";
import { formatDateTime, formatNumber, formatRelative } from "@/lib/format";
import { useNow, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

/** The server's largest page: more failures than this show once these are dealt with. */
const pageSize = 100;
const preview = 5;

/** Failed downloads that a retry can still help. Nothing shows while there are none. */
export function FailedDownloads({ refreshKey, onRetried }: { refreshKey: number; onRetried: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const queue = useQueue();
  const lng = locale();
  const [expanded, setExpanded] = useState(false);
  /** The download being retried, or "all". */
  const [retrying, setRetrying] = useState<number | "all" | null>(null);
  const failed = useQuery(`downloads:unresolved:${refreshKey}`, (signal) =>
    api.downloads({ view: "unresolved", page: 1, pageSize }, signal),
  );
  const items = failed.data?.items;

  // One request per download; the first refusal (an import, the disk) would meet the rest too.
  const retry = async (downloads: DownloadSummary[], which: number | "all") => {
    setRetrying(which);
    let done = 0;
    try {
      for (const download of downloads) {
        await api.retryDownload(download.id);
        done += 1;
      }
    } catch (caught) {
      toast.error(errorText(caught));
    } finally {
      setRetrying(null);
      if (done > 0) {
        toast.success(t("downloads.failed.retried", { count: done }));
        queue.refresh();
        onRetried();
      }
    }
  };

  if (failed.error && !items) return <ErrorCard error={failed.error} onRetry={failed.reload} />;
  if (!items || items.length === 0) return null;
  const shown = expanded ? items : items.slice(0, preview);
  return (
    <Card className="overflow-hidden">
      <CardHeader className="border-b pb-[var(--card-padding)]">
        <CardTitle>
          {t("downloads.failed.title")}{" "}
          <span className="font-normal text-muted-foreground tabular">
            {formatNumber(failed.data?.total ?? items.length, lng)}
          </span>
        </CardTitle>
        {items.length > 1 ? (
          <Button
            variant="outline"
            size="sm"
            className="-my-1"
            disabled={retrying !== null}
            onClick={() => void retry(items, "all")}
          >
            {retrying === "all" ? <Spinner /> : <RotateCcw />}
            {t("downloads.failed.retryAll")}
          </Button>
        ) : null}
      </CardHeader>
      <ul className="divide-y">
        {shown.map((item) => (
          <FailedRow
            key={item.id}
            download={item}
            pending={retrying === item.id}
            disabled={retrying !== null}
            onRetry={() => void retry([item], item.id)}
          />
        ))}
      </ul>
      <MoreButton
        hidden={items.length - shown.length}
        expanded={expanded && items.length > preview}
        onToggle={() => setExpanded((value) => !value)}
      />
    </Card>
  );
}

function FailedRow({
  download,
  pending,
  disabled,
  onRetry,
}: {
  download: DownloadSummary;
  pending: boolean;
  disabled: boolean;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  const errorCodeText = useDownloadErrorText();
  const now = useNow();
  const lng = locale();
  const title = download.workTitle ?? t("common.untitled");
  const reasons = download.errorCodes.map((code) => errorCodeText(code)).join(", ");
  return (
    <li className="flex items-center gap-3 px-4 py-2">
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-baseline gap-x-2">
          <span className="shrink-0 font-mono text-[0.8125rem] text-muted-foreground">{download.workCode}</span>
          <Link
            href={`/downloads/${download.id}`}
            className="min-w-0 truncate text-sm font-medium hover:text-primary hover:underline"
            title={title}
          >
            {title}
          </Link>
        </div>
        <div className="mt-0.5 flex flex-wrap gap-x-1.5 text-xs text-muted-foreground tabular">
          {reasons ? <span className="text-error-foreground">{reasons}</span> : null}
          {reasons ? <span aria-hidden="true">·</span> : null}
          <span className="hidden sm:inline">
            {t("downloads.failed.files", {
              failed: formatNumber(download.counts.failed, lng),
              total: formatNumber(download.counts.total, lng),
            })}
          </span>
          <span className="hidden sm:inline" aria-hidden="true">
            ·
          </span>
          <span title={formatDateTime(download.finishedAt, lng)}>{formatRelative(download.finishedAt, now, lng)}</span>
        </div>
      </div>
      <Button
        variant="outline"
        size="sm"
        className="shrink-0"
        disabled={disabled}
        aria-label={t("downloads.failed.retryOne", { code: download.workCode })}
        onClick={onRetry}
      >
        {pending ? <Spinner /> : <RotateCcw />}
        {t("downloads.failed.retry")}
      </Button>
    </li>
  );
}
