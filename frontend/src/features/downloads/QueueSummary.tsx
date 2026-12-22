import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Link } from "@/app/router";
import { ErrorCard, Notice } from "@/components/feedback";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { usePauseReasonText } from "@/features/downloads/labels";
import { useQueue } from "@/features/downloads/queue";
import type { PauseReason, QueueStatus } from "@/lib/api";
import { cn } from "@/lib/cn";
import { formatBytes, formatNumber } from "@/lib/format";
import { locale } from "@/lib/i18n";

/** The reasons the queue pauses for by itself: each needs something fixed before Resume helps. */
type AutoPauseReason = Exclude<PauseReason, "manual">;

export function autoPauseReason(status: QueueStatus | null): AutoPauseReason | null {
  if (!status?.available || !status.paused || !status.pauseReason || status.pauseReason === "manual") return null;
  return status.pauseReason;
}

/** Why the queue cannot move by itself, and where to fix it. Resume stays in the page header. */
export function QueueNotice() {
  const { t } = useTranslation();
  const reasonText = usePauseReasonText();
  const { status } = useQueue();
  if (status && !status.available)
    return <Notice tone="error">{status.message ?? t("errors.downloads_unavailable")}</Notice>;
  const reason = autoPauseReason(status);
  if (!reason) return null;
  const fix = {
    disk_space: { href: "/settings", label: t("downloads.pauseAction.disk_space") },
    mega_quota: null,
    mega_unavailable: { href: "/mega", label: t("downloads.pauseAction.mega_unavailable") },
    mega_signed_out: { href: "/mega", label: t("downloads.pauseAction.mega_signed_out") },
  }[reason];
  return (
    <Notice
      tone="warning"
      action={
        fix ? (
          <Link href={fix.href} className="font-medium underline-offset-2 hover:underline">
            {fix.label}
          </Link>
        ) : null
      }
    >
      <span className="font-medium">{t("downloads.pausedNotice", { reason: reasonText(reason) })}</span>{" "}
      <span>{t(`downloads.pauseHelp.${reason}`)}</span>
    </Notice>
  );
}

function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="truncate text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 truncate font-semibold tabular">{children}</dd>
    </div>
  );
}

/** The queue's counts and the disk, as one strip. */
export function QueueSummary() {
  const { t } = useTranslation();
  const { status, error, refresh } = useQueue();
  const lng = locale();
  if (!status) return error ? <ErrorCard error={error} onRetry={refresh} /> : <Skeleton className="h-20 rounded-lg" />;
  // The notice above says why; there are no counts worth reading.
  if (!status.available) return null;
  return (
    <Card className="grid gap-x-8 gap-y-3 px-4 py-3 md:grid-cols-2">
      <dl className="grid grid-cols-3 gap-4">
        <Stat label={t("downloads.queue.running")}>
          {formatNumber(status.running, lng)}
          <span className="text-sm font-normal text-muted-foreground">
            {" "}
            {t("downloads.queue.ofConcurrency", { count: status.concurrency })}
          </span>
        </Stat>
        <Stat label={t("downloads.queue.queued")}>{formatNumber(status.queued, lng)}</Stat>
        <Stat label={t("downloads.queue.pending")}>{formatBytes(status.pendingBytes, lng)}</Stat>
      </dl>
      <DiskBar disk={status.disk} />
    </Card>
  );
}

/** The disk as used / total, with the minimum free space marked where it begins. */
function DiskBar({ disk }: { disk: QueueStatus["disk"] }) {
  const { t } = useTranslation();
  const lng = locale();
  if (!disk) return <p className="self-center text-sm text-muted-foreground">{t("downloads.queue.diskUnknown")}</p>;
  const total = Math.max(1, disk.totalBytes);
  const used = Math.min(1, Math.max(0, (disk.totalBytes - disk.freeBytes) / total));
  const limit = Math.min(1, Math.max(0, 1 - disk.minFreeBytes / total));
  const low = disk.freeBytes < disk.minFreeBytes;
  const minFree = t("downloads.queue.minFree", { size: formatBytes(disk.minFreeBytes, lng) });
  return (
    <div className="flex min-w-0 flex-col justify-center gap-2">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-xs text-muted-foreground">
        <span>{t("downloads.queue.disk")}</span>
        <span className="tabular" title={minFree}>
          {t("downloads.queue.diskUsed", {
            used: formatBytes(disk.totalBytes - disk.freeBytes, lng),
            total: formatBytes(disk.totalBytes, lng),
            free: formatBytes(disk.freeBytes, lng),
          })}
        </span>
      </div>
      <div
        role="meter"
        aria-label={t("downloads.queue.disk")}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(used * 100)}
        className="relative h-2 rounded-full bg-muted"
      >
        <div
          className={cn("h-full rounded-full", low ? "bg-warning" : "bg-muted-foreground/50")}
          style={{ width: `${Math.round(used * 1000) / 10}%` }}
        />
        <div
          className="absolute -inset-y-1 w-0.5 rounded-full bg-foreground/70"
          style={{ left: `calc(${Math.round(limit * 1000) / 10}% - 1px)` }}
          title={minFree}
          aria-hidden="true"
        />
      </div>
    </div>
  );
}
