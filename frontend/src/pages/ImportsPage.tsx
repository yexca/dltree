import { useState } from "react";
import { useTranslation } from "react-i18next";

import { PageColumn, PageHeader } from "@/components/page";
import { ImportHistory } from "@/features/imports/ImportHistory";
import { UploadCard } from "@/features/imports/UploadCard";

export function ImportsPage() {
  const { t } = useTranslation();
  const [refreshKey, setRefreshKey] = useState(0);
  return (
    <PageColumn>
      <PageHeader title={t("imports.title")} />
      <div className="space-y-5">
        <UploadCard onFinished={() => setRefreshKey((value) => value + 1)} />
        <ImportHistory refreshKey={refreshKey} />
      </div>
    </PageColumn>
  );
}
