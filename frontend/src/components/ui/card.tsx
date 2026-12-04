import type { HTMLAttributes } from "react";

import { cn } from "@/lib/cn";

function Card({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div className={cn("theme-card-surface rounded-lg border bg-card text-card-foreground", className)} {...props} />
  );
}

function CardHeader({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cn(
        "flex min-h-12 items-center justify-between gap-3 p-[var(--card-padding)] pb-[var(--card-padding-tight)]",
        className,
      )}
      {...props}
    />
  );
}

function CardTitle({ className, ...props }: HTMLAttributes<HTMLHeadingElement>) {
  return <h2 className={cn("font-sans text-base font-semibold leading-none tracking-normal", className)} {...props} />;
}

function CardContent({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div className={cn("p-[var(--card-padding)] pt-[var(--card-padding-tight)]", className)} {...props} />;
}

export { Card, CardContent, CardHeader, CardTitle };
