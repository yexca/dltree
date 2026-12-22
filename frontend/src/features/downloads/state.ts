import type { DownloadCounts, DownloadStatus, PauseReason, QueueStatus } from "@/lib/api";

type QueueActivity = Pick<QueueStatus, "paused" | "running">;

/** True while the queue is paused and its last running items have finished, so nothing moves. */
export function queueHeld(queue: QueueActivity | null): boolean {
  return queue !== null && queue.paused && queue.running === 0;
}

/** The reasons the queue pauses for by itself: each needs something fixed before Resume helps. */
export type AutoPauseReason = Exclude<PauseReason, "manual">;

/** Why an available queue stopped by itself, or null. */
export function autoPauseReason(
  queue: Pick<QueueStatus, "available" | "paused" | "pauseReason"> | null,
): AutoPauseReason | null {
  if (!queue?.available || !queue.paused || !queue.pauseReason || queue.pauseReason === "manual") return null;
  return queue.pauseReason;
}

/**
 * Changes whenever an item starts, finishes, or joins the queue, for pages
 * that reload what downloads change; null before the queue's first answer.
 */
export function queueActivityKey(queue: Pick<QueueStatus, "running" | "queued"> | null): string | null {
  return queue ? `${queue.running}/${queue.queued}` : null;
}

/**
 * The status to show for a download. The server keeps a partly finished
 * download `running` while its other items wait; with none of them running, it
 * is paused in a paused queue and queued in any other.
 */
export function shownDownloadStatus(
  download: { status: DownloadStatus; counts: Pick<DownloadCounts, "running"> },
  queue: Pick<QueueStatus, "paused"> | null,
): DownloadStatus | "paused" {
  if (download.status !== "running" || download.counts.running > 0) return download.status;
  return queue?.paused ? "paused" : "queued";
}

/**
 * The active list in two parts: downloads with a running item, then the ones
 * that wait (partly finished or not), both in queue order. At most `limit`
 * waiting ones are kept.
 */
export function splitActive<T extends { counts: Pick<DownloadCounts, "running"> }>(items: T[], limit = Infinity) {
  return {
    running: items.filter((item) => item.counts.running > 0),
    waiting: items.filter((item) => item.counts.running === 0).slice(0, limit),
  };
}
