import type { InputHTMLAttributes, Ref, SelectHTMLAttributes } from "react";
import { cva, type VariantProps } from "class-variance-authority";

import { cn } from "@/lib/cn";

/**
 * Shared field treatment for text inputs and native selects so forms keep one
 * border, focus, and disabled language.
 */
const fieldBase =
  "rounded-[var(--control-radius)] border border-input bg-card text-sm text-foreground shadow-[inset_0_1px_1px_hsl(var(--foreground)/0.03)] outline-none transition-[border-color,box-shadow] placeholder:text-muted-foreground/80 hover:border-muted-foreground/40 focus:border-ring/70 focus:ring-2 focus:ring-ring/35 disabled:cursor-not-allowed disabled:opacity-60 aria-[invalid=true]:border-error-border aria-[invalid=true]:focus:ring-error/30";

const fieldSizeVariants = {
  sm: "h-[var(--control-height-sm)] px-2.5",
  default: "h-[var(--control-height)] px-3",
};

const inputVariants = cva(fieldBase, {
  variants: { fieldSize: fieldSizeVariants },
  defaultVariants: { fieldSize: "default" },
});

export type InputProps = Omit<InputHTMLAttributes<HTMLInputElement>, "size"> &
  VariantProps<typeof inputVariants> & { ref?: Ref<HTMLInputElement> };

function Input({ className, fieldSize, ...props }: InputProps) {
  return <input className={cn(inputVariants({ fieldSize }), className)} {...props} />;
}

/**
 * For a credential that is not this DLTree's own sign-in (the MEGA account).
 * Browsers and password managers then neither fill the DLTree password nor
 * offer to save the value as it.
 */
const otherCredentialFieldProps = {
  autoComplete: "off",
  "data-1p-ignore": "",
  "data-bwignore": "",
  "data-lpignore": "true",
} as const;

const nativeSelectVariants = cva(cn(fieldBase, "cursor-pointer pr-8"), {
  variants: { fieldSize: fieldSizeVariants },
  defaultVariants: { fieldSize: "default" },
});

export type NativeSelectProps = Omit<SelectHTMLAttributes<HTMLSelectElement>, "size"> &
  VariantProps<typeof nativeSelectVariants>;

function NativeSelect({ className, fieldSize, ...props }: NativeSelectProps) {
  return <select className={cn(nativeSelectVariants({ fieldSize }), className)} {...props} />;
}

export { Input, NativeSelect, inputVariants, otherCredentialFieldProps };
