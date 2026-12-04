import { useEffect, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Notice } from "@/components/feedback";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { useSkipReasonText } from "@/features/downloads/labels";
import { useQueue } from "@/features/downloads/queue";
import { requestSummary } from "@/features/works/selection";
import { api, type DownloadRequestResult, type WorkListItem } from "@/lib/api";
import { useErrorText } from "@/lib/errorText";
import { formatBytes, formatNumber } from "@/lib/format";
import { locale } from "@/lib/i18n";

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4 py-1.5 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="text-right font-medium tabular">{children}</dd>
    </div>
  );
}

/**
 * The confirm dialog for the Works selection: what is still to download, the
 * disk's free space and the queue's pending bytes, and Download. A 507 or 503
 * stays in the dialog; skipped works are listed after the request.
 */
export function RequestDialog({
  works,
  onClose,
  onRequested,
}: {
  works: WorkListItem[];
  onClose: () => void;
  onRequested: (result: DownloadRequestResult) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const skipText = useSkipReasonText();
  const queue = useQueue();
  const lng = locale();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [result, setResult] = useState<DownloadRequestResult | null>(null);
  const summary = requestSummary(works);
  const disk = queue.status?.disk ?? null;
  const pendingBytes = queue.status?.pendingBytes ?? 0;
  const lowSpace = disk !== null && disk.freeBytes - pendingBytes - summary.bytes < disk.minFreeBytes;

  const { refresh } = queue;
  useEffect(() => {
    refresh();
  }, [refresh]);

  const submit = async () => {
    setPending(true);
    setError(null);
    try {
      const answer = await api.requestDownloads({ works: works.map((work) => ({ code: work.code, linkIds: null })) });
      const queued = answer.downloads.length;
      if (queued > 0) toast.success(t("downloads.queuedWorks", { count: queued }));
      else toast.info(t("downloads.queuedNone"));
      onRequested(answer);
      if (answer.skipped.length > 0) setResult(answer);
      else onClose();
    } catch (caught) {
      setError(caught);
    } finally {
      setPending(false);
    }
  };

  if (result) {
    return (
      <Dialog onClose={onClose}>
        <DialogHeader title={t("works.request.skippedTitle", { count: result.skipped.length })} onClose={onClose} />
        <DialogBody className="space-y-3">
          {result.downloads.length > 0 ? (
            <Notice tone="success">{t("downloads.queuedWorks", { count: result.downloads.length })}</Notice>
          ) : null}
          <ul className="divide-y rounded-md border text-sm">
            {result.skipped.map((item) => (
              <li key={item.code} className="flex items-baseline justify-between gap-3 px-3 py-1.5">
                <span className="font-mono text-[0.8125rem]">{item.code}</span>
                <span className="text-muted-foreground">{skipText(item.reason)}</span>
              </li>
            ))}
          </ul>
        </DialogBody>
        <DialogFooter>
          <Button onClick={onClose}>{t("common.done")}</Button>
        </DialogFooter>
      </Dialog>
    );
  }

  return (
    <Dialog onClose={onClose} dismissible={!pending}>
      <DialogHeader
        title={t("works.request.title", { count: works.length, formatted: formatNumber(works.length, lng) })}
        onClose={pending ? undefined : onClose}
      />
      <DialogBody className="space-y-3">
        <dl className="divide-y">
          <Row label={t("works.request.works")}>
            {t("works.request.worksOf", {
              count: summary.works,
              formatted: formatNumber(summary.works, lng),
              total: formatNumber(works.length, lng),
            })}
          </Row>
          <Row label={t("works.request.files")}>{formatNumber(summary.files, lng)}</Row>
          <Row label={t("works.request.size")}>
            {summary.estimated
              ? t("works.request.about", { size: formatBytes(summary.bytes, lng) })
              : formatBytes(summary.bytes, lng)}
          </Row>
          <Row label={t("works.request.free")}>
            {queue.status ? disk ? formatBytes(disk.freeBytes, lng) : "—" : <Skeleton className="ml-auto h-4 w-16" />}
          </Row>
          <Row label={t("works.request.pending")}>
            {queue.status ? formatBytes(pendingBytes, lng) : <Skeleton className="ml-auto h-4 w-16" />}
          </Row>
        </dl>
        {summary.works === 0 ? <Notice tone="info">{t("works.request.nothing")}</Notice> : null}
        {lowSpace && summary.works > 0 && !error ? (
          <Notice tone="warning">
            {t("works.request.lowSpace", { size: formatBytes(disk?.minFreeBytes ?? 0, lng) })}
          </Notice>
        ) : null}
        {error ? <Notice tone="error">{errorText(error)}</Notice> : null}
      </DialogBody>
      <DialogFooter>
        <Button variant="ghost" disabled={pending} onClick={onClose}>
          {t("common.cancel")}
        </Button>
        <Button disabled={pending || summary.works === 0} onClick={submit}>
          {pending ? <Spinner /> : null}
          {t("works.request.submit")}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
