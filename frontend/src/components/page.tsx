import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

/** The page title (h1, serif) with the page's own actions at the end. */
export function PageHeader({
  title,
  actions,
  leading,
}: {
  title: ReactNode;
  actions?: ReactNode;
  leading?: ReactNode;
}) {
  return (
    <header className="mb-5 flex min-h-10 flex-wrap items-center justify-between gap-3">
      <div className="flex min-w-0 items-center gap-2">
        {leading}
        <h1 className="truncate text-2xl font-semibold leading-tight tracking-normal sm:text-[1.75rem]">{title}</h1>
      </div>
      {actions ? <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div> : null}
    </header>
  );
}

/** One centered column, 80rem at most: every page, so its edges stay put from one page to the next. */
export function PageColumn({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn("mx-auto w-full max-w-7xl", className)}>{children}</div>;
}
