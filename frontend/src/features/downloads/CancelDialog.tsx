import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Notice } from "@/components/feedback";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { useQueue } from "@/features/downloads/queue";
import { api, type Download } from "@/lib/api";
import { useErrorText } from "@/lib/errorText";

/** Confirms canceling a download's queued and running files. */
export function CancelDialog({
  download,
  onClose,
  onCanceled,
}: {
  download: { id: number; workCode: string };
  onClose: () => void;
  onCanceled: (download: Download) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const queue = useQueue();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);

  const cancel = async () => {
    setPending(true);
    setError(null);
    try {
      const result = await api.cancelDownload(download.id);
      toast.success(t("downloads.cancel.done", { code: download.workCode }));
      queue.refresh();
      onCanceled(result);
    } catch (caught) {
      setError(caught);
      setPending(false);
    }
  };

  return (
    <Dialog onClose={onClose} dismissible={!pending} role="alertdialog" size="sm">
      <DialogHeader title={t("downloads.cancel.title", { code: download.workCode })} />
      <DialogBody className="space-y-3 text-sm">
        <p>{t("downloads.cancel.body")}</p>
        {error ? <Notice tone="error">{errorText(error)}</Notice> : null}
      </DialogBody>
      <DialogFooter>
        <Button variant="ghost" disabled={pending} onClick={onClose}>
          {t("downloads.cancel.keep")}
        </Button>
        <Button variant="destructive" disabled={pending} onClick={cancel}>
          {pending ? <Spinner /> : null}
          {t("downloads.cancel.confirm")}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
