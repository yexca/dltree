import { cn } from "@/lib/cn";

/** A thin bar; a null fraction shows an indeterminate sweep. */
export function ProgressBar({
  fraction,
  label,
  className,
}: {
  fraction: number | null;
  label: string;
  className?: string;
}) {
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={fraction === null ? undefined : Math.round(fraction * 100)}
      className={cn("relative h-2 overflow-hidden rounded-full bg-muted", className)}
    >
      {fraction === null ? (
        <div className="absolute inset-y-0 w-1/3 animate-pulse rounded-full bg-primary/70" />
      ) : (
        <div
          className="h-full rounded-full bg-primary transition-[width] duration-300"
          style={{ width: `${Math.round(fraction * 1000) / 10}%` }}
        />
      )}
    </div>
  );
}
