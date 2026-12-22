import { Check, Minus } from "lucide-react";
import type { ButtonHTMLAttributes } from "react";

import { cn } from "@/lib/cn";

export type CheckboxProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, "onChange"> & {
  checked: boolean;
  /** Some but not all of what this box stands for is checked (a header checkbox). */
  indeterminate?: boolean;
  onCheckedChange: (checked: boolean) => void;
};

export function Checkbox({
  checked,
  indeterminate = false,
  onCheckedChange,
  onClick,
  className,
  disabled,
  ...props
}: CheckboxProps) {
  const mixed = indeterminate && !checked;
  return (
    <button
      {...props}
      type="button"
      role="checkbox"
      aria-checked={mixed ? "mixed" : checked}
      disabled={disabled}
      data-state={mixed ? "indeterminate" : checked ? "checked" : "unchecked"}
      className={cn(
        "touch-target inline-flex h-5 w-5 shrink-0 items-center justify-center rounded border align-middle transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50",
        checked || mixed
          ? "border-primary bg-primary text-primary-foreground"
          : "border-input bg-background hover:bg-muted",
        className,
      )}
      onClick={(event) => {
        onClick?.(event);
        if (!event.defaultPrevented) onCheckedChange(!checked);
      }}
    >
      {checked ? <Check className="h-3.5 w-3.5" /> : mixed ? <Minus className="h-3.5 w-3.5" /> : null}
    </button>
  );
}
