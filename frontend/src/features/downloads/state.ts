import type { DownloadCounts, DownloadStatus, QueueStatus } from "@/lib/api";

type QueueActivity = Pick<QueueStatus, "paused" | "running">;

/** True while the queue is paused and its last running items have finished, so nothing moves. */
export function queueHeld(queue: QueueActivity | null): boolean {
  return queue !== null && queue.paused && queue.running === 0;
}

/**
 * The status to show for a download. The server keeps a partly finished
 * download `running` while its other items wait; in a paused queue with none
 * of them running, it is paused.
 */
export function shownDownloadStatus(
  download: { status: DownloadStatus; counts: Pick<DownloadCounts, "running"> },
  queue: Pick<QueueStatus, "paused"> | null,
): DownloadStatus | "paused" {
  if (download.status === "running" && download.counts.running === 0 && queue?.paused) return "paused";
  return download.status;
}
