import { useCallback } from "react";
import { useTranslation } from "react-i18next";

import { describeError } from "@/lib/api";

/** Returns a function that turns any thrown value into the sentence the UI shows. */
export function useErrorText() {
  const { t } = useTranslation();
  return useCallback(
    (error: unknown) => {
      const description = describeError(error);
      if (description.kind === "message") return description.text;
      if (description.seconds !== undefined) return t("errors.rateLimitedFor", { count: description.seconds });
      return t(description.key);
    },
    [t],
  );
}
