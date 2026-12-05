import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

/**
 * A label over its value, for summary grids inside a `<dl>` (the download
 * and import detail pages). Long values are cut with an ellipsis.
 */
export function DetailItem({ label, children, className }: { label: string; children: ReactNode; className?: string }) {
  return (
    <div className={cn("min-w-0", className)}>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 truncate text-sm">{children}</dd>
    </div>
  );
}

const rowLayouts = {
  /** Label column beside the value, for narrow panels such as the work drawer. */
  side: {
    row: "grid grid-cols-[7.5rem_minmax(0,1fr)] gap-3 py-2",
    value: "min-w-0 break-words",
  },
  /** Label above the value on phones, beside it from `sm` up, for full pages. */
  responsive: {
    row: "grid gap-1 py-2.5 sm:grid-cols-[9rem_minmax(0,1fr)] sm:gap-3",
    value: "min-w-0",
  },
  /** Label left, a number right, for figures in a dialog. */
  figure: {
    row: "flex items-baseline justify-between gap-4 py-1.5",
    value: "text-right font-medium tabular",
  },
} as const;

/** A label and its value as one line of a `<dl>`. */
export function DetailRow({
  label,
  layout,
  children,
}: {
  label: string;
  layout: keyof typeof rowLayouts;
  children: ReactNode;
}) {
  const classes = rowLayouts[layout];
  return (
    <div className={cn(classes.row, "text-sm")}>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className={classes.value}>{children}</dd>
    </div>
  );
}
