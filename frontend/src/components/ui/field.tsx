import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

export type FieldProps = {
  label: string;
  /** Muted text under the control, only for what the layout cannot show. */
  hint?: string;
  /** A rejected value's reason, shown in the error tone. */
  error?: string | null;
  className?: string;
  children: ReactNode;
};

/** A form control under its label. */
export function Field({ label, hint, error, className, children }: FieldProps) {
  return (
    <label className={cn("grid gap-1.5 text-sm", className)}>
      <span className="font-medium">{label}</span>
      {children}
      {error ? (
        <span className="text-xs text-error-foreground" role="alert">
          {error}
        </span>
      ) : hint ? (
        <span className="text-xs text-muted-foreground">{hint}</span>
      ) : null}
    </label>
  );
}
