import { Pause, Play } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { PageColumn, PageHeader } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { ActiveDownloads } from "@/features/downloads/ActiveDownloads";
import { DownloadHistory } from "@/features/downloads/DownloadHistory";
import { FailedDownloads } from "@/features/downloads/FailedDownloads";
import { QueueStateBadge } from "@/features/downloads/labels";
import { useQueue } from "@/features/downloads/queue";
import { QueueNotice, QueueSummary } from "@/features/downloads/QueueSummary";
import { autoPauseReason } from "@/features/downloads/state";
import { api } from "@/lib/api";
import { useErrorText } from "@/lib/errorText";

export function DownloadsPage() {
  const { t } = useTranslation();
  // Counts the changes that move downloads between the lists below the queue.
  const [refreshKey, setRefreshKey] = useState(0);
  const refresh = () => setRefreshKey((value) => value + 1);
  return (
    <PageColumn>
      <PageHeader title={t("downloads.title")} actions={<QueueControl />} />
      <div className="space-y-5">
        <QueueNotice />
        <QueueSummary />
        <ActiveDownloads onFinished={refresh} />
        <FailedDownloads refreshKey={refreshKey} onRetried={refresh} />
        <DownloadHistory refreshKey={refreshKey} />
      </div>
    </PageColumn>
  );
}

/** The queue's state beside the button that changes it. */
function QueueControl() {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const queue = useQueue();
  const [pending, setPending] = useState(false);
  const paused = queue.status?.paused ?? false;

  const toggle = async () => {
    setPending(true);
    try {
      const next = await api.setQueuePaused(!paused);
      queue.set(next);
      toast.success(next.paused ? t("downloads.pausedToast") : t("downloads.resumedToast"));
    } catch (caught) {
      toast.error(errorText(caught));
    } finally {
      setPending(false);
    }
  };

  // When the queue stopped by itself, the notice below says so and why.
  const stated = !queue.status?.available || autoPauseReason(queue.status) !== null;
  return (
    <>
      {queue.status && !stated ? <QueueStateBadge status={queue.status} /> : null}
      <Button variant={paused ? "default" : "outline"} disabled={!queue.status || pending} onClick={toggle}>
        {pending ? <Spinner /> : paused ? <Play /> : <Pause />}
        {paused ? t("downloads.resume") : t("downloads.pause")}
      </Button>
    </>
  );
}
