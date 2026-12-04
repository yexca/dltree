import type { MouseEvent, ReactNode } from "react";

import { Button } from "@/components/ui/button";

/** A compact, quiet icon action with its label as tooltip and accessible name. */
export function IconButton({
  title,
  disabled,
  children,
  onClick,
  className,
  variant = "toolbar",
  "aria-pressed": pressed,
}: {
  title: string;
  disabled?: boolean;
  children: ReactNode;
  onClick: (event: MouseEvent<HTMLButtonElement>) => void;
  className?: string;
  variant?: "toolbar" | "ghost";
  "aria-pressed"?: boolean;
}) {
  return (
    <Button
      variant={variant}
      size="icon-sm"
      className={className}
      title={title}
      aria-label={title}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
    >
      {children}
    </Button>
  );
}
