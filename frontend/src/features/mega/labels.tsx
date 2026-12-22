import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import type { MegaCommand, MegaStatus } from "@/lib/api";

/** Signed in as …, Signed out, or MEGAcmd missing. */
export function MegaStatusBadge({ status }: { status: MegaStatus }) {
  const { t } = useTranslation();
  if (!status.installed) return <Badge variant="error">{t("mega.notInstalled")}</Badge>;
  if (status.loggedIn)
    return (
      <Badge variant="success" className="max-w-full">
        <span className="truncate">
          {status.email ? t("mega.signedInAs", { email: status.email }) : t("mega.signedIn")}
        </span>
      </Badge>
    );
  return <Badge variant="outline">{t("mega.signedOut")}</Badge>;
}

export function missingCommands(status: MegaStatus): string[] {
  return (Object.entries(status.commands) as [MegaCommand, string | null][])
    .filter(([, path]) => path === null)
    .map(([name]) => `mega-${name}`);
}
