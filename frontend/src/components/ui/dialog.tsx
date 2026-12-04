import { X } from "lucide-react";
import { createContext, useContext, useEffect, useId, useLayoutEffect, useRef, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";

import { cn } from "@/lib/cn";

import { openModalLayer } from "./layer";

const DialogTitleContext = createContext<string | undefined>(undefined);

export type DialogProps = {
  onClose: () => void;
  children: ReactNode;
  size?: "sm" | "md" | "lg";
  /** Close on the backdrop or Escape. Off while a command is in flight. */
  dismissible?: boolean;
  role?: "dialog" | "alertdialog";
  className?: string;
};

const sizes = { sm: "max-w-sm", md: "max-w-md", lg: "max-w-lg" };

export function Dialog({
  onClose,
  children,
  size = "md",
  dismissible = true,
  role = "dialog",
  className,
}: DialogProps) {
  const titleId = useId();
  const panelRef = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  const dismissibleRef = useRef(dismissible);
  useLayoutEffect(() => {
    onCloseRef.current = onClose;
    dismissibleRef.current = dismissible;
  });

  useEffect(() => {
    const panel = panelRef.current;
    if (!panel) return;
    return openModalLayer(panel, () => {
      if (dismissibleRef.current) onCloseRef.current();
    });
  }, []);

  return createPortal(
    <div
      className="dialog-scrim fixed inset-0 z-overlay grid place-items-center p-[var(--dialog-edge)] duration-150 animate-in fade-in-0"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget && dismissible) onClose();
      }}
    >
      <DialogTitleContext.Provider value={titleId}>
        <div
          ref={panelRef}
          role={role}
          aria-modal="true"
          aria-labelledby={titleId}
          tabIndex={-1}
          className={cn(
            "theme-floating-surface flex max-h-[var(--dialog-max-height)] w-full flex-col overflow-hidden rounded-[var(--radius)] border bg-popover text-popover-foreground outline-none duration-200 animate-in fade-in-0 zoom-in-[0.97] slide-in-from-bottom-2",
            sizes[size],
            className,
          )}
        >
          {children}
        </div>
      </DialogTitleContext.Provider>
    </div>,
    document.body,
  );
}

export function DialogHeader({ title, onClose }: { title: ReactNode; onClose?: () => void }) {
  const { t } = useTranslation();
  const titleId = useContext(DialogTitleContext);
  return (
    <div className="flex shrink-0 items-start justify-between gap-3 border-b px-5 py-4">
      <h2 id={titleId} className="min-w-0 font-sans text-base font-semibold leading-6">
        {title}
      </h2>
      {onClose ? (
        <button
          type="button"
          className="-mr-1.5 -mt-1 inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
          title={t("common.close")}
          aria-label={t("common.close")}
          onClick={onClose}
        >
          <X className="h-4 w-4" />
        </button>
      ) : null}
    </div>
  );
}

export function DialogBody({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <div className={cn("app-scrollbar min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 py-4", className)}>
      {children}
    </div>
  );
}

export function DialogFooter({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <div
      className={cn("flex shrink-0 flex-wrap items-center justify-end gap-2 border-t bg-muted/35 px-5 py-3", className)}
    >
      {children}
    </div>
  );
}
