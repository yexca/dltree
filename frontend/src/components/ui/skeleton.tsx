import type { HTMLAttributes } from "react";

import { cn } from "@/lib/cn";

/** One pulsing block of a loading placeholder; size and shape come from `className`. */
export function Skeleton({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div aria-hidden="true" className={cn("animate-pulse rounded bg-muted", className)} {...props} />;
}
