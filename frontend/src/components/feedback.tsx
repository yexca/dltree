import { CircleAlert, RefreshCw, TriangleAlert } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { cn } from "@/lib/cn";
import { useErrorText } from "@/lib/errorText";

/** A failure that still blocks the task: persistent, with Retry. */
export function ErrorCard({ error, onRetry, className }: { error: unknown; onRetry?: () => void; className?: string }) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  return (
    <Card className={cn("flex flex-col items-center gap-3 px-6 py-10 text-center", className)} role="alert">
      <CircleAlert className="h-6 w-6 text-error" aria-hidden="true" />
      <div className="max-w-md text-sm">{errorText(error)}</div>
      {onRetry ? (
        <Button variant="outline" size="sm" onClick={onRetry}>
          <RefreshCw />
          {t("common.retry")}
        </Button>
      ) : null}
    </Card>
  );
}

/** An inline notice inside a card or form. */
export function Notice({
  tone,
  children,
  action,
  className,
}: {
  tone: "error" | "warning" | "info" | "success";
  children: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  const tones = {
    error: "border-error-border bg-error-surface text-error-foreground",
    warning: "border-warning-border bg-warning-surface text-warning-foreground",
    info: "border-info-border bg-info-surface text-info-foreground",
    success: "border-success-border bg-success-surface text-success-foreground",
  };
  const Icon = tone === "error" ? CircleAlert : TriangleAlert;
  return (
    <div
      role={tone === "error" ? "alert" : "status"}
      className={cn(
        "flex flex-wrap items-start gap-x-3 gap-y-2 rounded-md border px-3 py-2.5 text-sm",
        tones[tone],
        className,
      )}
    >
      {tone === "error" || tone === "warning" ? <Icon className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" /> : null}
      <div className="min-w-0 flex-1 break-words">{children}</div>
      {action ? <div className="shrink-0">{action}</div> : null}
    </div>
  );
}

export function EmptyState({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-3 px-4 py-10 text-center text-sm text-muted-foreground">
      <div>{children}</div>
      {action}
    </div>
  );
}
