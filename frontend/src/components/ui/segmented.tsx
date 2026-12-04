import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

/** A muted track with the selected segment raised onto the card surface. */
export function segmentedListClassName(className?: string) {
  return cn("flex w-fit max-w-full gap-1 overflow-x-auto overflow-y-hidden rounded-lg bg-muted p-1", className);
}

export function segmentedItemClassName(active: boolean, className?: string) {
  return cn(
    "inline-flex h-8 shrink-0 items-center justify-center gap-2 whitespace-nowrap rounded-md px-3 text-sm font-medium transition-[color,background-color,box-shadow] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50 [&_svg]:size-4",
    active
      ? "bg-card text-foreground shadow-sm ring-1 ring-foreground/5 [&>svg]:text-primary"
      : "text-muted-foreground hover:bg-card/60 hover:text-foreground",
    className,
  );
}

export type SegmentedOption<T extends string> = { value: T; label: string; icon?: ReactNode; iconOnly?: boolean };

/** A single-choice segmented control (radio group semantics). */
export function Segmented<T extends string>({
  value,
  options,
  onChange,
  label,
  className,
  itemClassName,
}: {
  value: T;
  options: SegmentedOption<T>[];
  onChange: (value: T) => void;
  label: string;
  className?: string;
  itemClassName?: string;
}) {
  return (
    <div role="radiogroup" aria-label={label} className={segmentedListClassName(className)}>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          role="radio"
          aria-checked={option.value === value}
          aria-label={option.iconOnly ? option.label : undefined}
          title={option.iconOnly ? option.label : undefined}
          className={segmentedItemClassName(option.value === value, itemClassName)}
          onClick={() => onChange(option.value)}
        >
          {option.icon}
          {option.iconOnly ? null : option.label}
        </button>
      ))}
    </div>
  );
}

/** A removable filter chip. */
export function filterChipClassName(className?: string) {
  return cn(
    "inline-flex h-7 max-w-full shrink-0 items-center gap-1.5 rounded-[var(--badge-radius)] border border-primary/30 bg-primary/10 pl-2.5 pr-1 text-xs font-medium text-primary",
    className,
  );
}
