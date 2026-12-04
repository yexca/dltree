import { FileSpreadsheet, RefreshCw, Upload, X } from "lucide-react";
import { useEffect, useRef, useState, type DragEvent } from "react";
import { useTranslation } from "react-i18next";

import { useActiveJob, jobFraction } from "@/app/jobs";
import { Link } from "@/app/router";
import { Notice } from "@/components/feedback";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { IconButton } from "@/components/ui/icon-button";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { useToast } from "@/components/ui/toast";
import { api, ApiError, uploadImport, type ImportSummary, type Job, type Upload as UploadHandle } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";
import { formatBytes, formatNumber, formatPercent } from "@/lib/format";
import { useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

import { resultCounts, useImportLabels } from "./labels";
import { ProgressBar } from "./ProgressBar";

const accept = ".xlsx,.sqlite3,.db";

type Phase =
  | { kind: "idle" }
  | { kind: "uploading"; fraction: number }
  | { kind: "job"; job: Job }
  | { kind: "done"; job: Job; summary: ImportSummary | null }
  | { kind: "rejected"; error: unknown };

const jobPollMs = 1_000;

/** `onFinished` runs when an import starts and when it ends, so the history can refresh. */
export function UploadCard({ onFinished }: { onFinished: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const labels = useImportLabels();
  const lng = locale();
  const activeJob = useActiveJob();
  const settings = useQuery("settings", (signal) => api.settings(signal));
  const threshold = settings.data?.import.largeRemovalThresholdPercent ?? 10;

  const [file, setFile] = useState<File | null>(null);
  const [fullSync, setFullSync] = useState(true);
  const [allowLargeRemoval, setAllowLargeRemoval] = useState(false);
  const [phase, setPhase] = useState<Phase>({ kind: "idle" });
  const [dragging, setDragging] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const uploadRef = useRef<UploadHandle | null>(null);
  // Stable handles for the polling effect, which must not restart on re-render.
  const handlesRef = useRef({ onFinished, toast, t, refreshActive: activeJob.refresh });
  useEffect(() => {
    handlesRef.current = { onFinished, toast, t, refreshActive: activeJob.refresh };
  });
  const finishedJobs = useRef(new Set<string>());

  const busy = phase.kind === "uploading" || phase.kind === "job";

  // Follow an import that is already running (started before this page opened).
  const running = activeJob.active;
  useEffect(() => {
    if (running && phase.kind === "idle" && !finishedJobs.current.has(running.id)) {
      setPhase({ kind: "job", job: running });
    }
  }, [running, phase.kind]);

  useEffect(() => () => uploadRef.current?.abort(), []);

  // Poll the job every second until it finishes.
  const followedJobId = phase.kind === "job" ? phase.job.id : null;
  useEffect(() => {
    if (!followedJobId) return;
    let stopped = false;
    let timer = 0;
    const finish = async (job: Job) => {
      finishedJobs.current.add(job.id);
      let summary: ImportSummary | null = null;
      if (job.importId !== null) summary = await api.import(job.importId).catch(() => null);
      if (stopped) return;
      setPhase({ kind: "done", job, summary });
      const { toast, t, refreshActive, onFinished } = handlesRef.current;
      if (job.status === "completed") toast.success(t("imports.upload.toastCompleted", { name: job.sourceName }));
      else if (job.error?.code === "large_removal")
        toast.warning(t("imports.upload.toastFailed", { name: job.sourceName }));
      else toast.error(t("imports.upload.toastFailed", { name: job.sourceName }));
      refreshActive();
      onFinished();
    };
    const poll = async () => {
      try {
        const job = await api.job(followedJobId);
        if (stopped) return;
        if (job.status === "completed" || job.status === "failed") {
          await finish(job);
          return;
        }
        setPhase((current) => (current.kind === "job" && current.job.id === job.id ? { kind: "job", job } : current));
      } catch (error) {
        if (stopped) return;
        if (error instanceof ApiError && error.code === "not_found") {
          // The server dropped the job: the history has the outcome.
          finishedJobs.current.add(followedJobId);
          setPhase({ kind: "idle" });
          handlesRef.current.onFinished();
          return;
        }
      }
      if (!stopped) timer = window.setTimeout(poll, jobPollMs);
    };
    timer = window.setTimeout(poll, jobPollMs);
    return () => {
      stopped = true;
      window.clearTimeout(timer);
    };
  }, [followedJobId]);

  const start = async (overrides: { allowLargeRemoval?: boolean } = {}) => {
    if (!file || busy) return;
    const options = { fullSync, allowLargeRemoval: fullSync && (overrides.allowLargeRemoval ?? allowLargeRemoval) };
    if (overrides.allowLargeRemoval) setAllowLargeRemoval(true);
    setPhase({ kind: "uploading", fraction: 0 });
    const upload = uploadImport(file, options, (fraction) =>
      setPhase((current) => (current.kind === "uploading" ? { kind: "uploading", fraction } : current)),
    );
    uploadRef.current = upload;
    try {
      const job = await upload.done;
      setPhase({ kind: "job", job });
      activeJob.refresh();
      handlesRef.current.onFinished();
    } catch (error) {
      if (error instanceof ApiError && error.code === "aborted") return;
      setPhase({ kind: "rejected", error });
    } finally {
      uploadRef.current = null;
    }
  };

  const choose = (files: FileList | null) => {
    const next = files?.[0];
    if (!next) return;
    setFile(next);
    if (!busy) setPhase({ kind: "idle" });
  };

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    setDragging(false);
    if (!busy) choose(event.dataTransfer.files);
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("imports.upload.title")}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <div
          onDragOver={(event) => {
            event.preventDefault();
            if (!busy) setDragging(true);
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={onDrop}
          className={cn(
            "flex flex-col items-center justify-center gap-3 rounded-lg border-2 border-dashed px-4 py-6 text-center transition-colors",
            dragging ? "border-primary bg-primary/5" : "border-input bg-muted/30",
            busy && "opacity-60",
          )}
        >
          {file ? (
            <div className="flex w-full max-w-md items-center gap-3 rounded-md border bg-card px-3 py-2 text-left">
              <FileSpreadsheet className="h-5 w-5 shrink-0 text-muted-foreground" aria-hidden="true" />
              <div className="min-w-0 flex-1">
                <div className="truncate font-mono text-sm" title={file.name}>
                  {file.name}
                </div>
                <div className="text-xs text-muted-foreground tabular">{formatBytes(file.size, lng)}</div>
              </div>
              <IconButton
                title={t("imports.upload.removeFile")}
                variant="ghost"
                disabled={busy}
                onClick={() => {
                  setFile(null);
                  setPhase({ kind: "idle" });
                  if (inputRef.current) inputRef.current.value = "";
                }}
              >
                <X className="h-4 w-4" />
              </IconButton>
            </div>
          ) : (
            <div className="flex flex-col items-center gap-1 text-sm text-muted-foreground">
              <Upload className="h-6 w-6" aria-hidden="true" />
              <span>{t("imports.upload.drop")}</span>
            </div>
          )}
          <Button variant="outline" size="sm" disabled={busy} onClick={() => inputRef.current?.click()}>
            {file ? t("imports.upload.chooseOther") : t("imports.upload.choose")}
          </Button>
          <input
            ref={inputRef}
            type="file"
            accept={accept}
            className="sr-only"
            tabIndex={-1}
            aria-label={t("imports.upload.choose")}
            onChange={(event) => choose(event.target.files)}
          />
        </div>

        <div className="space-y-3">
          <label className="flex items-center justify-between gap-4 text-sm">
            <span className="font-medium">{t("imports.upload.fullSync")}</span>
            <Switch checked={fullSync} disabled={busy} onCheckedChange={setFullSync} />
          </label>
          <label className={cn("flex items-center gap-3 text-sm", (!fullSync || busy) && "text-muted-foreground")}>
            <Checkbox
              checked={fullSync && allowLargeRemoval}
              disabled={!fullSync || busy}
              onCheckedChange={setAllowLargeRemoval}
            />
            <span>{t("imports.upload.allowLargeRemoval", { percent: threshold })}</span>
          </label>
        </div>

        <PhaseView
          phase={phase}
          canRetry={file !== null}
          onRetryLarge={() => start({ allowLargeRemoval: true })}
          errorText={errorText}
          labels={labels}
        />

        <div className="flex justify-end">
          <Button disabled={!file || busy} onClick={() => start()}>
            {busy ? <Spinner /> : null}
            {t("imports.upload.submit")}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

function PhaseView({
  phase,
  canRetry,
  onRetryLarge,
  errorText,
  labels,
}: {
  phase: Phase;
  canRetry: boolean;
  onRetryLarge: () => void;
  errorText: (error: unknown) => string;
  labels: ReturnType<typeof useImportLabels>;
}) {
  const { t } = useTranslation();
  const lng = locale();
  switch (phase.kind) {
    case "idle":
      return null;
    case "uploading":
      return (
        <div className="space-y-1.5" aria-live="polite">
          <div className="flex justify-between text-sm">
            <span>{t("imports.upload.uploading")}</span>
            <span className="text-muted-foreground tabular">{formatPercent(phase.fraction, lng)}</span>
          </div>
          <ProgressBar fraction={phase.fraction} label={t("imports.upload.uploading")} />
        </div>
      );
    case "job": {
      const { job } = phase;
      const progress = job.progress;
      const fraction = jobFraction(job);
      const step = job.status === "queued" || !progress ? t("imports.phase.queued") : labels.phase(progress.phase);
      return (
        <div className="space-y-1.5" aria-live="polite">
          <div className="flex flex-wrap justify-between gap-x-3 text-sm">
            <span className="flex min-w-0 items-center gap-2">
              <Spinner className="text-primary" />
              <span className="truncate">
                {step} <span className="font-mono text-muted-foreground">{job.sourceName}</span>
              </span>
            </span>
            {progress ? (
              <span className="text-muted-foreground tabular">
                {progress.total !== null
                  ? t("imports.upload.rows", {
                      done: formatNumber(progress.done, lng),
                      total: formatNumber(progress.total, lng),
                    })
                  : t("imports.upload.rowsNoTotal", { done: formatNumber(progress.done, lng) })}
              </span>
            ) : null}
          </div>
          <ProgressBar fraction={fraction} label={step} />
        </div>
      );
    }
    case "rejected":
      return <Notice tone="error">{errorText(phase.error)}</Notice>;
    case "done": {
      const { job, summary } = phase;
      if (job.status === "completed") {
        const counts = summary ? resultCounts.filter((key) => summary.stats[key] > 0) : [];
        return (
          <Notice
            tone="success"
            action={
              summary ? (
                <Link
                  href={`/imports/${summary.id}`}
                  className="text-sm font-medium underline-offset-2 hover:underline"
                >
                  {t("imports.upload.details")}
                </Link>
              ) : null
            }
          >
            <div className="font-medium">{t("imports.upload.completed", { name: job.sourceName })}</div>
            {summary ? (
              <div className="tabular">
                {counts.length
                  ? counts.map((key) => `${labels.stat(key)} ${formatNumber(summary.stats[key], lng)}`).join(" · ")
                  : t("imports.upload.noChanges")}
              </div>
            ) : null}
          </Notice>
        );
      }
      const large = job.error?.code === "large_removal";
      return (
        <Notice
          tone={large ? "warning" : "error"}
          action={
            large && canRetry ? (
              <Button variant="outline" size="sm" onClick={onRetryLarge}>
                <RefreshCw />
                {t("imports.upload.retryLarge")}
              </Button>
            ) : summary ? (
              <Link href={`/imports/${summary.id}`} className="text-sm font-medium underline-offset-2 hover:underline">
                {t("imports.upload.details")}
              </Link>
            ) : null
          }
        >
          <div className="font-medium">{t("imports.upload.failed", { name: job.sourceName })}</div>
          {job.error ? <div>{errorText(new ApiError(0, job.error.code, job.error.message))}</div> : null}
        </Notice>
      );
    }
  }
}
