import { X } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Link } from "@/app/router";
import { CopyButton, CopyIconButton } from "@/components/copy-button";
import { ErrorCard } from "@/components/feedback";
import { Badge } from "@/components/ui/badge";
import { IconButton } from "@/components/ui/icon-button";
import { Skeleton } from "@/components/ui/skeleton";
import { api, ApiError, type SizeField, type WorkDetail } from "@/lib/api";
import { formatBytes, formatDateTime, formatNumber, formatSaleDate } from "@/lib/format";
import { useQuery } from "@/lib/hooks";
import { locale } from "@/lib/i18n";

export function WorkDrawer({
  code,
  onClose,
  onFilter,
}: {
  code: string;
  onClose: () => void;
  onFilter: (change: { circle?: string; voiceActor?: string }) => void;
}) {
  const { t } = useTranslation();
  const query = useQuery(`work:${code}`, (signal) => api.work(code, signal));
  const work = query.data?.code.toLowerCase() === code.toLowerCase() ? query.data : undefined;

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
          <WorkDetailBody work={work} onFilter={onFilter} />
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

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[7.5rem_minmax(0,1fr)] gap-3 py-2 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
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
}: {
  work: WorkDetail;
  onFilter: (change: { circle?: string; voiceActor?: string }) => void;
}) {
  const { t } = useTranslation();
  const lng = locale();
  const allLinks = work.links.map((link) => link.url).join("\n");
  return (
    <div>
      <h2 className="text-xl font-semibold leading-snug">{work.title ?? t("common.untitled")}</h2>
      {work.workType || work.deleted ? (
        <div className="mt-2 flex flex-wrap gap-1.5">
          {work.workType ? <Badge>{work.workType}</Badge> : null}
          {work.deleted ? <Badge variant="outline">{t("works.removed")}</Badge> : null}
        </div>
      ) : null}

      <dl className="mt-4 divide-y border-y">
        <Row label={t("works.drawer.circle")}>
          {work.circle ? (
            <FilterButton
              value={work.circle}
              title={t("works.drawer.filterBy", { value: work.circle })}
              onClick={() => onFilter({ circle: work.circle ?? undefined })}
            />
          ) : (
            "—"
          )}
        </Row>
        <Row label={t("works.drawer.voiceActors")}>
          {work.voiceActors.length ? (
            <span className="flex flex-wrap gap-x-3 gap-y-1">
              {work.voiceActors.map((name) => (
                <FilterButton
                  key={name}
                  value={name}
                  title={t("works.drawer.filterBy", { value: name })}
                  onClick={() => onFilter({ voiceActor: name })}
                />
              ))}
            </span>
          ) : (
            (work.voiceActorsRaw ?? "—")
          )}
        </Row>
        <Row label={t("works.drawer.saleDate")}>{formatSaleDate(work.saleDate, lng)}</Row>
        <Row label={t("works.drawer.tags")}>{work.tags || "—"}</Row>
        <Row label={t("works.drawer.note")}>
          {work.note ? <span className="whitespace-pre-wrap">{work.note}</span> : "—"}
        </Row>
        <Row label={t("works.drawer.archiveSize")}>{sizeText(work.archiveSize, lng)}</Row>
        <Row label={t("works.drawer.mp3Size")}>{sizeText(work.mp3Size, lng)}</Row>
        <Row label={t("works.drawer.firstImport")}>
          {work.firstImportId !== null ? (
            <Link href={`/imports/${work.firstImportId}`} className="font-medium text-primary hover:underline">
              {t("works.drawer.importNumber", { id: work.firstImportId })}
            </Link>
          ) : (
            "—"
          )}
        </Row>
        <Row label={t("works.drawer.lastImport")}>
          {work.lastImportId !== null ? (
            <Link href={`/imports/${work.lastImportId}`} className="font-medium text-primary hover:underline">
              {t("works.drawer.importNumber", { id: work.lastImportId })}
            </Link>
          ) : (
            "—"
          )}
        </Row>
        <Row label={t("works.drawer.changedRevision")}>
          <span className="tabular">{formatNumber(work.changedRevision, lng)}</span>
        </Row>
        {work.deleted ? <Row label={t("works.drawer.removedAt")}>{formatDateTime(work.deletedAt, lng)}</Row> : null}
      </dl>

      <section className="mt-6">
        <h3 className="mb-2 text-sm font-semibold">
          {t("works.drawer.files")}{" "}
          <span className="font-normal text-muted-foreground tabular">{formatNumber(work.links.length, lng)}</span>
        </h3>
        {work.links.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("works.drawer.noFiles")}</p>
        ) : (
          <>
            <ul className="divide-y rounded-md border">
              {work.links.map((link) => (
                <li key={link.id} className="flex items-center gap-2 py-1.5 pl-3 pr-1.5 text-sm">
                  <span
                    className="min-w-0 flex-1 truncate font-mono text-[0.8125rem]"
                    title={link.fileName ?? undefined}
                  >
                    {link.fileName ?? t("works.drawer.unnamedFile")}
                  </span>
                  <span className="shrink-0 text-muted-foreground tabular">{formatBytes(link.sizeBytes, lng)}</span>
                  <CopyIconButton text={link.url} label={t("works.drawer.copyLink")} />
                </li>
              ))}
            </ul>
            <div className="mt-2 flex items-center justify-between gap-3 px-1 text-sm">
              <span className="text-muted-foreground">
                {t("works.drawer.total")}{" "}
                <span className="font-medium text-foreground tabular">{formatBytes(work.linkBytes, lng)}</span>
              </span>
              <CopyButton text={allLinks} label={t("works.drawer.copyAllLinks")} />
            </div>
          </>
        )}
      </section>
    </div>
  );
}
