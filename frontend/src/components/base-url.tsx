import { useTranslation } from "react-i18next";

import { CopyButton } from "@/components/copy-button";

/** The Work Index base URL to give Kikoto: this site's origin. */
export function BaseUrlRow() {
  const { t } = useTranslation();
  const origin = window.location.origin;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <code className="min-w-0 flex-1 truncate rounded-[var(--control-radius)] border bg-muted/50 px-3 py-2 font-mono text-[0.8125rem]">
        {origin}
      </code>
      <CopyButton text={origin} label={t("common.copy")} />
    </div>
  );
}
