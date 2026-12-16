import { CircleAlert, CircleCheck, Info, TriangleAlert, X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { cn } from "@/lib/cn";

export type ToastKind = "success" | "info" | "warning" | "error";

type ToastItem = { id: number; kind: ToastKind; message: string; durationMs: number };

type ToastContextValue = {
  notify: (kind: ToastKind, message: string) => void;
  success: (message: string) => void;
  info: (message: string) => void;
  warning: (message: string) => void;
  error: (message: string) => void;
};

const ToastContext = createContext<ToastContextValue | null>(null);

let nextId = 1;

function toastDuration(kind: ToastKind) {
  if (kind === "success") return 5000;
  if (kind === "info") return 3000;
  if (kind === "error") return 12000;
  return 8000;
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const timersRef = useRef<Map<number, number>>(new Map());

  const clearTimer = useCallback((id: number) => {
    const timer = timersRef.current.get(id);
    if (timer !== undefined) {
      window.clearTimeout(timer);
      timersRef.current.delete(id);
    }
  }, []);

  useEffect(() => {
    const timers = timersRef.current;
    return () => {
      for (const timer of timers.values()) window.clearTimeout(timer);
      timers.clear();
    };
  }, []);

  const remove = useCallback(
    (id: number) => {
      clearTimer(id);
      setItems((current) => current.filter((item) => item.id !== id));
    },
    [clearTimer],
  );

  const notify = useCallback(
    (kind: ToastKind, message: string) => {
      const item = { id: nextId++, kind, message, durationMs: toastDuration(kind) };
      setItems((current) => {
        const dropped = current.length >= 4 ? current.slice(0, current.length - 3) : [];
        for (const old of dropped) clearTimer(old.id);
        return [...current.slice(-3), item];
      });
      const timer = window.setTimeout(() => remove(item.id), item.durationMs);
      timersRef.current.set(item.id, timer);
    },
    [clearTimer, remove],
  );

  const value = useMemo<ToastContextValue>(
    () => ({
      notify,
      success: (message) => notify("success", message),
      info: (message) => notify("info", message),
      warning: (message) => notify("warning", message),
      error: (message) => notify("error", message),
    }),
    [notify],
  );

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div
        className="pointer-events-none fixed inset-x-3 top-3 z-toast flex flex-col gap-2 sm:left-auto sm:right-4 sm:top-4 sm:w-[min(360px,calc(100vw-2rem))]"
        aria-live="polite"
      >
        {[...items].reverse().map((item) => (
          <ToastNotice key={item.id} toast={item} onClose={() => remove(item.id)} />
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast() {
  const value = useContext(ToastContext);
  if (!value) throw new Error("useToast must be used inside ToastProvider");
  return value;
}

const tones: Record<ToastKind, string> = {
  error: "border-error-border bg-error-surface text-error-foreground",
  warning: "border-warning-border bg-warning-surface text-warning-foreground",
  success: "border-success-border bg-success-surface text-success-foreground",
  info: "border-info-border bg-info-surface text-info-foreground",
};

const progressTones: Record<ToastKind, string> = {
  error: "bg-error",
  warning: "bg-warning",
  success: "bg-success",
  info: "bg-info",
};

const icons = { error: CircleAlert, warning: TriangleAlert, success: CircleCheck, info: Info };

function ToastNotice({ toast, onClose }: { toast: ToastItem; onClose: () => void }) {
  const { t } = useTranslation();
  const Icon = icons[toast.kind];
  return (
    <div
      role={toast.kind === "error" ? "alert" : "status"}
      className={cn(
        "pointer-events-auto relative overflow-hidden rounded-lg border shadow-xl duration-200 animate-in fade-in-0 slide-in-from-top-2",
        tones[toast.kind],
      )}
    >
      <div className="flex items-start gap-3 p-3 pr-10 text-sm">
        <Icon className="mt-0.5 h-4 w-4 shrink-0" />
        <div className="min-w-0 flex-1 break-words">{toast.message}</div>
        <button
          type="button"
          className="absolute right-2 top-2 rounded p-1 opacity-70 hover:bg-foreground/5 hover:opacity-100"
          aria-label={t("common.dismiss")}
          onClick={onClose}
        >
          <X className="h-3.5 w-3.5" />
        </button>
      </div>
      <div className="h-1 bg-foreground/5">
        <div
          className={cn("h-full origin-left animate-toast-progress", progressTones[toast.kind])}
          style={{ animationDuration: `${toast.durationMs}ms` }}
        />
      </div>
    </div>
  );
}
