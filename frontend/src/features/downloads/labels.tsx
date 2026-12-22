import { Pause } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { Spinner } from "@/components/ui/spinner";
import type { AutoPauseReason } from "@/features/downloads/state";
import type { DownloadStatus, PauseReason, QueueStatus } from "@/lib/api";

export type QueueState = "unavailable" | "paused" | "running" | "idle";

/** What the queue is doing, from a QueueStatus or the overview's `downloads`. */
export function queueState(status: Pick<QueueStatus, "paused" | "running" | "queued"> & { available?: boolean }) {
  if (status.available === false) return "unavailable";
  if (status.paused) return "paused";
  if (status.running + status.queued > 0) return "running";
  return "idle";
}

export function usePauseReasonText() {
  const { t } = useTranslation();
  return (reason: PauseReason | string | null) => {
    switch (reason) {
      case "manual":
        return t("downloads.pauseReason.manual");
      case "disk_space":
        return t("downloads.pauseReason.disk_space");
      case "mega_quota":
        return t("downloads.pauseReason.mega_quota");
      case "mega_unavailable":
        return t("downloads.pauseReason.mega_unavailable");
      case "mega_signed_out":
        return t("downloads.pauseReason.mega_signed_out");
      default:
        return null;
    }
  };
}

/** What an automatic pause says: the reason, what to do before Resume, and where, when that is another page. */
export function usePauseNotice() {
  const { t } = useTranslation();
  const reasonText = usePauseReasonText();
  return (reason: AutoPauseReason) => ({
    title: t("downloads.pausedNotice", { reason: reasonText(reason) }),
    help: t(`downloads.pauseHelp.${reason}`),
    fix: {
      disk_space: { href: "/settings", label: t("downloads.pauseAction.disk_space") },
      mega_quota: null,
      mega_unavailable: { href: "/settings", label: t("downloads.pauseAction.mega_unavailable") },
      mega_signed_out: { href: "/settings", label: t("downloads.pauseAction.mega_signed_out") },
    }[reason],
  });
}

/** Running, Idle, Unavailable, or Paused with its reason in words. */
export function QueueStateBadge({
  status,
}: {
  status: Pick<QueueStatus, "paused" | "pauseReason" | "running" | "queued"> & { available?: boolean };
}) {
  const { t } = useTranslation();
  const reasonText = usePauseReasonText();
  const state = queueState(status);
  if (state === "unavailable") return <Badge variant="error">{t("downloads.state.unavailable")}</Badge>;
  if (state === "paused") {
    const reason = reasonText(status.pauseReason);
    return (
      <Badge variant={status.pauseReason === "manual" ? "secondary" : "warning"} className="max-w-full">
        <Pause />
        <span className="truncate">
          {reason ? t("downloads.state.pausedWith", { reason }) : t("downloads.state.paused")}
        </span>
      </Badge>
    );
  }
  if (state === "running")
    return (
      <Badge variant="info">
        <Spinner className="size-3" />
        {t("downloads.state.running")}
      </Badge>
    );
  return <Badge variant="outline">{t("downloads.state.idle")}</Badge>;
}

export function useDownloadStatusText() {
  const { t } = useTranslation();
  return (status: DownloadStatus | "paused") => {
    switch (status) {
      case "paused":
        return t("downloads.status.paused");
      case "queued":
        return t("downloads.status.queued");
      case "running":
        return t("downloads.status.running");
      case "completed":
        return t("downloads.status.completed");
      case "failed":
        return t("downloads.status.failed");
      case "canceled":
        return t("downloads.status.canceled");
      default:
        return status;
    }
  };
}

export function DownloadStatusBadge({
  status,
  percent,
}: {
  /** An item's own status, or a download's from `shownDownloadStatus`. */
  status: DownloadStatus | "paused";
  percent?: string | null;
}) {
  const text = useDownloadStatusText();
  if (status === "paused")
    return (
      <Badge variant="secondary">
        <Pause />
        {text(status)}
      </Badge>
    );
  if (status === "running")
    return (
      <Badge variant="info" className="tabular">
        <Spinner className="size-3" />
        {percent ?? text(status)}
      </Badge>
    );
  const variant =
    status === "completed"
      ? "success"
      : status === "failed"
        ? "error"
        : status === "canceled"
          ? "secondary"
          : "outline";
  return <Badge variant={variant}>{text(status)}</Badge>;
}

export function useDownloadErrorText() {
  const { t } = useTranslation();
  return (code: string | null) => {
    switch (code) {
      case null:
        return null;
      case "link_removed":
        return t("downloads.errorCode.link_removed");
      case "link_unavailable":
        return t("downloads.errorCode.link_unavailable");
      case "mega_failed":
        return t("downloads.errorCode.mega_failed");
      case "stalled":
        return t("downloads.errorCode.stalled");
      default:
        return code;
    }
  };
}

export function useSkipReasonText() {
  const { t } = useTranslation();
  return (reason: string) => {
    switch (reason) {
      case "already_downloaded":
        return t("downloads.skipReason.already_downloaded");
      case "already_queued":
        return t("downloads.skipReason.already_queued");
      case "no_links":
        return t("downloads.skipReason.no_links");
      default:
        return reason;
    }
  };
}

/** Done over total as a fraction from 0 to 1, or null when the total is unknown. */
export function byteFraction(done: number, total: number | null): number | null {
  if (!total || total <= 0) return null;
  return Math.min(1, Math.max(0, done / total));
}
