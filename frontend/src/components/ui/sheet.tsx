import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

import { cn } from "@/lib/cn";

import { openModalLayer } from "./layer";

const transitionMs = 200;

/**
 * A full-height panel that slides in from a side over a scrim: the mobile
 * navigation (left) and the narrow-screen work drawer (right).
 */
export function Sheet({
  open,
  onClose,
  side,
  ariaLabel,
  className,
  children,
}: {
  open: boolean;
  onClose: () => void;
  side: "left" | "right";
  ariaLabel: string;
  className?: string;
  children: ReactNode;
}) {
  const [mounted, setMounted] = useState(open);
  const [entered, setEntered] = useState(false);
  const panelRef = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  useLayoutEffect(() => {
    onCloseRef.current = onClose;
  });

  useEffect(() => {
    let frame = 0;
    let timer = 0;
    if (open) {
      setMounted(true);
      frame = window.requestAnimationFrame(() => setEntered(true));
    } else {
      setEntered(false);
      timer = window.setTimeout(() => setMounted(false), transitionMs);
    }
    return () => {
      window.cancelAnimationFrame(frame);
      window.clearTimeout(timer);
    };
  }, [open]);

  useEffect(() => {
    if (!open || !mounted) return;
    const panel = panelRef.current;
    if (!panel) return;
    return openModalLayer(panel, () => onCloseRef.current());
  }, [open, mounted]);

  if (!mounted) return null;
  return createPortal(
    <div className="fixed inset-0 z-sheet">
      <div
        className={cn(
          "dialog-scrim absolute inset-0 transition-opacity duration-200",
          entered ? "opacity-100" : "opacity-0",
        )}
        onMouseDown={onClose}
      />
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel}
        tabIndex={-1}
        className={cn(
          "theme-floating-surface absolute inset-y-0 flex flex-col bg-popover text-popover-foreground outline-none transition-transform duration-200 ease-out motion-reduce:transition-none",
          side === "left" ? "left-0 border-r" : "right-0 border-l",
          entered ? "translate-x-0" : side === "left" ? "-translate-x-full" : "translate-x-full",
          className,
        )}
      >
        {children}
      </div>
    </div>,
    document.body,
  );
}
