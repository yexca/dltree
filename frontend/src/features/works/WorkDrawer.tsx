import { Download, X } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { Link } from "@/app/router";
import { DetailRow } from "@/components/details";
import { CopyButton, CopyIconButton } from "@/components/copy-button";
import { ErrorCard } from "@/components/feedback";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { IconButton } from "@/components/ui/icon-button";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { useToast } from "@/components/ui/toast";
import { byteFraction, DownloadStatusBadge, useSkipReasonText } from "@/features/downloads/labels";
import { useQueue } from "@/features/downloads/queue";
import { queueActivityKey } from "@/features/downloads/state";
import {
  countedFiles,
  defaultFileSelection,
  fileSelectable,
  keepSelectableFiles,
  selectedFileBytes,
} from "@/features/works/selection";
import { api, ApiError, type SizeField, type WorkDetail, type WorkLink } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";
import { formatBytes, formatDateTime, formatNumber, formatPercent, formatRelative, formatSaleDate } from "@/lib/format";
import { useInterval, useNow, useOnChange, useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

export function WorkDrawer({
  code,
  onClose,
  onFilter,
  onRequested,
}: {
  code: string;
  onClose: () => void;
  onFilter: (change: { circle?: string; voiceActor?: string }) => void;
  /** Called after the drawer queued files, so the list and the queue can refresh. */
  onRequested: () => void;
}) {
  const { t } = useTranslation();
  const query = useQuery(`work:${code}`, (signal) => api.work(code, signal));
  const work = query.data?.code.toLowerCase() === code.toLowerCase() ? query.data : undefined;
  // While any file is queued or running, follow it.
  const active = work ? work.links.some((link) => link.activeDownload !== null) : false;
  useInterval(query.reload, active ? 2_000 : null);
  // Files queued from elsewhere, such as the list's selection, show too.
  useOnChange(queueActivityKey(useQueue().status), query.reload);

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex h-14 shrink-0 items-center gap-1 border-b pl-4 pr-2">
        <span className="min-w-0 truncate font-mono text-sm font-medium">{work?.code ?? code}</span>
        <CopyIconButton text={work?.code ?? code} label={t("works.drawer.copyCode")} />
        <IconButton title={t("common.close")} variant="ghost" className="ml-auto" onClick={onClose}>
          <X className="h-4 w-4" />
        </IconButton>
      </div>
      <div className="app-scroll min-h-0 flex-1 overflow-y-auto px-4 py-4">
        {work ? (
          <WorkDetailBody
            work={work}
            onFilter={onFilter}
            onRequested={() => {
              query.reload();
              onRequested();
            }}
          />
        ) : query.error && !query.loading ? (
          query.error instanceof ApiError && query.error.code === "not_found" ? (
            <p className="py-8 text-center text-sm text-muted-foreground">{t("works.drawer.notFound")}</p>
          ) : (
            <ErrorCard error={query.error} onRetry={query.reload} />
          )
        ) : (
          <div className="space-y-3" aria-busy="true">
            <Skeleton className="h-7 w-4/5" />
            <Skeleton className="h-5 w-24" />
            <Skeleton className="mt-6 h-4 w-full" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-2/3" />
          </div>
        )}
      </div>
    </div>
  );
}

function FilterButton({ value, title, onClick }: { value: string; title: string; onClick: () => void }) {
  return (
    <button
      type="button"
      title={title}
      onClick={onClick}
      className="rounded text-left font-medium text-primary hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      {value}
    </button>
  );
}

/** The circle, then the voice actors, as in the list; each one filters it. */
function Credits({
  work,
  onFilter,
}: {
  work: WorkDetail;
  onFilter: (change: { circle?: string; voiceActor?: string }) => void;
}) {
  const { t } = useTranslation();
  const { circle, voiceActors, voiceActorsRaw } = work;
  if (!circle && voiceActors.length === 0 && !voiceActorsRaw) return null;
  return (
    <dl className="mt-2 space-y-1 text-sm">
      {circle ? (
        <div>
          <dt className="sr-only">{t("works.drawer.circle")}</dt>
          <dd>
            <FilterButton
              value={circle}
              title={t("works.drawer.filterBy", { value: circle })}
              onClick={() => onFilter({ circle })}
            />
          </dd>
        </div>
      ) : null}
      {voiceActors.length > 0 || voiceActorsRaw ? (
        <div>
          <dt className="sr-only">{t("works.drawer.voiceActors")}</dt>
          <dd className="flex flex-wrap gap-x-3 gap-y-1 text-muted-foreground">
            {voiceActors.length > 0
              ? voiceActors.map((name) => (
                  <FilterButton
                    key={name}
                    value={name}
                    title={t("works.drawer.filterBy", { value: name })}
                    onClick={() => onFilter({ voiceActor: name })}
                  />
                ))
              : voiceActorsRaw}
          </dd>
        </div>
      ) : null}
    </dl>
  );
}

function sizeText(size: SizeField, lng: string) {
  if (size.raw) {
    const formatted = size.bytes !== null ? formatBytes(size.bytes, lng) : null;
    return formatted && formatted !== size.raw ? `${size.raw} (${formatted})` : size.raw;
  }
  return size.bytes !== null ? formatBytes(size.bytes, lng) : "—";
}

function WorkDetailBody({
  work,
  onFilter,
  onRequested,
}: {
  work: WorkDetail;
  onFilter: (change: { circle?: string; voiceActor?: string }) => void;
  onRequested: () => void;
}) {
  const { t } = useTranslation();
  const lng = locale();
  return (
    <div>
      {/* Titles are Japanese: without lang, the browser picks a sans-serif for them in the serif heading. */}
      <h2 lang={work.title ? "ja" : undefined} className="text-xl font-semibold leading-snug">
        {work.title ?? t("common.untitled")}
      </h2>
      {work.workType || work.deleted ? (
        <div className="mt-2 flex flex-wrap gap-1.5">
          {work.workType ? <Badge>{work.workType}</Badge> : null}
          {work.deleted ? <Badge variant="outline">{t("works.removed")}</Badge> : null}
        </div>
      ) : null}

      <Credits work={work} onFilter={onFilter} />

      <FilesSection work={work} onRequested={onRequested} />

      <h3 className="mb-2 mt-6 text-sm font-semibold">{t("works.drawer.details")}</h3>
      <dl className="divide-y border-y">
        <DetailRow layout="side" label={t("works.drawer.saleDate")}>
          {formatSaleDate(work.saleDate, lng)}
        </DetailRow>
        <DetailRow layout="side" label={t("works.drawer.tags")}>
          {work.tags || "—"}
        </DetailRow>
        <DetailRow layout="side" label={t("works.drawer.note")}>
          {work.note ? <span className="whitespace-pre-wrap">{work.note}</span> : "—"}
        </DetailRow>
        <DetailRow layout="side" label={t("works.drawer.archiveSize")}>
          {sizeText(work.archiveSize, lng)}
        </DetailRow>
        <DetailRow layout="side" label={t("works.drawer.mp3Size")}>
          {sizeText(work.mp3Size, lng)}
        </DetailRow>
        <DetailRow layout="side" label={t("works.drawer.firstImport")}>
          {work.firstImportId !== null ? (
            <Link href={`/imports/${work.firstImportId}`} className="font-medium text-primary hover:underline">
              {t("works.drawer.importNumber", { id: work.firstImportId })}
            </Link>
          ) : (
            "—"
          )}
        </DetailRow>
        <DetailRow layout="side" label={t("works.drawer.lastImport")}>
          {work.lastImportId !== null ? (
            <Link href={`/imports/${work.lastImportId}`} className="font-medium text-primary hover:underline">
              {t("works.drawer.importNumber", { id: work.lastImportId })}
            </Link>
          ) : (
            "—"
          )}
        </DetailRow>
        <DetailRow layout="side" label={t("works.drawer.changedRevision")}>
          <span className="tabular">{formatNumber(work.changedRevision, lng)}</span>
        </DetailRow>
        {work.deleted ? (
          <DetailRow layout="side" label={t("works.drawer.removedAt")}>
            {formatDateTime(work.deletedAt, lng)}
          </DetailRow>
        ) : null}
      </dl>

      <WorkDownloads code={work.code} activeFiles={work.links.filter((link) => link.activeDownload).length} />
    </div>
  );
}

function FileState({ link }: { link: WorkLink }) {
  const { t } = useTranslation();
  const lng = locale();
  const active = link.activeDownload;
  if (active?.status === "running") {
    const fraction = byteFraction(active.doneBytes, link.sizeBytes);
    return <DownloadStatusBadge status="running" percent={fraction === null ? null : formatPercent(fraction, lng)} />;
  }
  if (active) return <DownloadStatusBadge status="queued" />;
  if (link.downloadedAt)
    return (
      <Badge variant="success" title={t("works.drawer.downloadedAt", { date: formatDateTime(link.downloadedAt, lng) })}>
        {t("works.drawer.downloaded")}
      </Badge>
    );
  if (link.par2)
    return (
      <Badge variant="outline" title={t("works.drawer.par2Hint")}>
        {t("works.drawer.par2")}
      </Badge>
    );
  return null;
}

function FilesSection({ work, onRequested }: { work: WorkDetail; onRequested: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const errorText = useErrorText();
  const skipText = useSkipReasonText();
  const lng = locale();
  const links = work.links;
  const [checked, setChecked] = useState(() => defaultFileSelection(links));
  const [pending, setPending] = useState(false);

  // A refresh may move checked files into the queue: they can no longer be checked.
  useEffect(() => {
    setChecked((current) => {
      const kept = keepSelectableFiles(current, links);
      return kept.size === current.size ? current : kept;
    });
  }, [links]);

  const allLinks = links.map((link) => link.url).join("\n");
  const checkedBytes = selectedFileBytes(links, checked);

  const toggle = (id: number) =>
    setChecked((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const download = async () => {
    setPending(true);
    try {
      const ids = links.filter((link) => checked.has(link.id)).map((link) => link.id);
      const result = await api.requestDownloads({ works: [{ code: work.code, linkIds: ids }] });
      const queued = result.downloads.reduce((sum, item) => sum + item.counts.total, 0);
      if (queued > 0) toast.success(t("works.drawer.queuedFiles", { count: queued }));
      for (const skipped of result.skipped) toast.info(skipText(skipped.reason));
      setChecked(new Set());
      onRequested();
    } catch (caught) {
      toast.error(errorText(caught));
    } finally {
      setPending(false);
    }
  };

  return (
    <section className="mt-6">
      <h3 className="mb-2 text-sm font-semibold">
        {t("works.drawer.files")}{" "}
        <span className="font-normal text-muted-foreground tabular">
          {work.downloadedLinkCount > 0
            ? t("works.filesOf", {
                done: formatNumber(work.downloadedLinkCount, lng),
                total: formatNumber(countedFiles(work), lng),
              })
            : formatNumber(links.length, lng)}
        </span>
      </h3>
      {links.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("works.drawer.noFiles")}</p>
      ) : (
        <>
          <ul className="divide-y rounded-md border">
            {links.map((link) => {
              const name = link.fileName ?? t("works.drawer.unnamedFile");
              return (
                <li key={link.id} className="flex items-center gap-3 py-1.5 pl-3 pr-1.5 text-sm">
                  <Checkbox
                    checked={checked.has(link.id)}
                    disabled={!fileSelectable(link) || pending}
                    onCheckedChange={() => toggle(link.id)}
                    aria-label={t("works.drawer.selectFile", { name })}
                  />
                  <div className="min-w-0 flex-1">
                    <div
                      className={cn("truncate font-mono text-[0.8125rem]", !link.fileName && "text-muted-foreground")}
                      title={link.fileName ?? undefined}
                    >
                      {name}
                    </div>
                    <div className="mt-0.5 flex min-h-5 flex-wrap items-center gap-x-2 gap-y-1">
                      <span className="text-xs text-muted-foreground tabular">{formatBytes(link.sizeBytes, lng)}</span>
                      <FileState link={link} />
                    </div>
                  </div>
                  <CopyIconButton text={link.url} label={t("works.drawer.copyLink")} />
                </li>
              );
            })}
          </ul>
          <div className="mt-2 flex flex-wrap items-center justify-between gap-x-3 gap-y-2 px-1 text-sm">
            <span className="text-muted-foreground">
              {t("works.drawer.total")}{" "}
              <span className="font-medium text-foreground tabular">{formatBytes(work.linkBytes, lng)}</span>
            </span>
            <div className="flex flex-wrap items-center gap-2">
              <CopyButton text={allLinks} label={t("works.drawer.copyAllLinks")} />
              <Button size="sm" disabled={checked.size === 0 || pending} onClick={download}>
                {pending ? <Spinner /> : <Download />}
                {checked.size === 0
                  ? t("works.drawer.download")
                  : t("works.drawer.downloadSize", { size: formatBytes(checkedBytes, lng) })}
              </Button>
            </div>
          </div>
        </>
      )}
    </section>
  );
}

const workDownloadsShown = 5;

/** The work's latest finished downloads, reloaded whenever its active file count changes. */
function WorkDownloads({ code, activeFiles }: { code: string; activeFiles: number }) {
  const { t } = useTranslation();
  const now = useNow();
  const lng = locale();
  const history = useQuery(`work-downloads:${code}:${activeFiles}`, (signal) =>
    api.downloads({ view: "history", work: code, page: 1, pageSize: workDownloadsShown }, signal),
  );
  const items = history.data?.items;
  if (history.error && !items) return null;
  return (
    <section className="mt-6">
      <h3 className="mb-2 text-sm font-semibold">{t("works.drawer.downloads")}</h3>
      {!items ? (
        <Skeleton className="h-9 w-full" />
      ) : items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("works.drawer.noDownloads")}</p>
      ) : (
        <ul className="divide-y rounded-md border">
          {items.map((item) => (
            <li key={item.id}>
              <Link
                href={`/downloads/${item.id}`}
                className="flex items-center gap-3 px-3 py-2 text-sm transition-colors hover:bg-muted/60"
              >
                <span className="font-medium text-primary tabular">
                  {t("works.drawer.downloadNumber", { id: item.id })}
                </span>
                <DownloadStatusBadge status={item.status} />
                <span className="text-xs text-muted-foreground tabular">
                  {t("works.filesOf", {
                    done: formatNumber(item.counts.completed, lng),
                    total: formatNumber(item.counts.total, lng),
                  })}
                </span>
                <span
                  className="ml-auto shrink-0 text-xs text-muted-foreground"
                  title={formatDateTime(item.finishedAt, lng)}
                >
                  {formatRelative(item.finishedAt, now, lng)}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
