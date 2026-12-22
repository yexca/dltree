import { autoPauseReason, type AutoPauseReason } from "@/features/downloads/state";
import type { ImportSummary, MegaStatus, QueueStatus } from "@/lib/api";

/** Something that will not get better without the administrator. */
export type AttentionItem =
  | { kind: "downloads_unavailable"; message: string | null }
  | { kind: "queue_paused"; reason: AutoPauseReason }
  | { kind: "mega_problem"; message: string }
  | { kind: "import_failed"; importId: number; errorCode: string; message: string | null }
  | { kind: "downloads_failed"; count: number }
  | { kind: "import_errors"; importId: number; count: number };

/** What the page knows so far; undefined or null while a source has not answered. */
export type AttentionSources = {
  queue: Pick<QueueStatus, "available" | "message" | "paused" | "pauseReason"> | null | undefined;
  mega: Pick<MegaStatus, "message"> | null | undefined;
  lastImport: Pick<ImportSummary, "id" | "status" | "errorCode" | "message" | "stats"> | null | undefined;
  /** Failed downloads that a retry can still help. */
  failedDownloads: number | null | undefined;
};

/**
 * What needs the administrator, most pressing first: what stops every
 * download, then what failed, then what a finished import left out. A pause
 * by hand is a choice, and public links download without a MEGA account, so
 * neither is listed.
 */
export function attentionItems({ queue, mega, lastImport, failedDownloads }: AttentionSources): AttentionItem[] {
  const items: AttentionItem[] = [];
  const reason = autoPauseReason(queue ?? null);
  if (queue && !queue.available) items.push({ kind: "downloads_unavailable", message: queue.message });
  if (reason) items.push({ kind: "queue_paused", reason });
  // The pause already says that MEGAcmd does not answer, and leads to the same page.
  if (mega?.message && reason !== "mega_unavailable") items.push({ kind: "mega_problem", message: mega.message });
  if (lastImport?.status === "failed")
    items.push({
      kind: "import_failed",
      importId: lastImport.id,
      errorCode: lastImport.errorCode ?? "internal",
      message: lastImport.message,
    });
  if (failedDownloads) items.push({ kind: "downloads_failed", count: failedDownloads });
  if (lastImport?.status === "completed" && lastImport.stats.errors > 0)
    items.push({ kind: "import_errors", importId: lastImport.id, count: lastImport.stats.errors });
  return items;
}
