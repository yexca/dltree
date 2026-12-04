import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { Spinner } from "@/components/ui/spinner";
import type { ImportStats, ImportStatus, ImportSummary, JobPhase } from "@/lib/api";

export function ImportStatusBadge({ status }: { status: ImportStatus }) {
  const { t } = useTranslation();
  if (status === "running")
    return (
      <Badge variant="info">
        <Spinner className="size-3" />
        {t("imports.status.running")}
      </Badge>
    );
  if (status === "completed") return <Badge variant="success">{t("imports.status.completed")}</Badge>;
  return <Badge variant="error">{t("imports.status.failed")}</Badge>;
}

export function useImportLabels() {
  const { t } = useTranslation();
  return {
    kind: (kind: ImportSummary["sourceKind"]) =>
      kind === "xlsx" ? t("imports.kind.xlsx") : kind === "legacy_sqlite" ? t("imports.kind.legacy") : kind,
    trigger: (trigger: string) =>
      trigger === "web" ? t("imports.trigger.web") : trigger === "cli" ? t("imports.trigger.cli") : trigger,
    phase: (phase: JobPhase) => {
      switch (phase) {
        case "reading":
          return t("imports.phase.reading");
        case "applying":
          return t("imports.phase.applying");
        case "removing":
          return t("imports.phase.removing");
        case "finishing":
          return t("imports.phase.finishing");
        default:
          return phase;
      }
    },
    stat: (key: keyof ImportStats) => t(`imports.stats.${key}`),
  };
}

/** The counts a result line shows: inserted, updated, restored, removed, and errors, when not zero. */
export const resultCounts = [
  "inserted",
  "updated",
  "restored",
  "removed",
  "errors",
] as const satisfies readonly (keyof ImportStats)[];
