import { useSyncExternalStore } from "react";

export type ThemeMode = "light" | "dark" | "system";

const storageKey = "dltree:theme";
const darkQuery = "(prefers-color-scheme: dark)";

function readMode(): ThemeMode {
  try {
    const stored = localStorage.getItem(storageKey);
    if (stored === "light" || stored === "dark" || stored === "system") return stored;
  } catch {
    // Storage blocked: follow the system.
  }
  return "system";
}

function applyMode(mode: ThemeMode) {
  const dark = mode === "dark" || (mode === "system" && window.matchMedia(darkQuery).matches);
  document.documentElement.classList.toggle("dark", dark);
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", dark ? "#1a1715" : "#f7f3ed");
}

// One shared mode for every theme control (the sidebar and the mobile sheet
// both show one). public/theme-bootstrap.js applies it before the first paint.
let current: ThemeMode | null = null;
const listeners = new Set<() => void>();

function getMode(): ThemeMode {
  current ??= readMode();
  return current;
}

export function setThemeMode(mode: ThemeMode) {
  try {
    localStorage.setItem(storageKey, mode);
  } catch {
    // Not remembered, but still applied for this visit.
  }
  current = mode;
  applyMode(mode);
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

if (typeof window !== "undefined") {
  window.matchMedia(darkQuery).addEventListener("change", () => {
    if (getMode() === "system") applyMode("system");
  });
}

export function useThemeMode(): [ThemeMode, (mode: ThemeMode) => void] {
  const mode = useSyncExternalStore(subscribe, getMode, () => "system" as const);
  return [mode, setThemeMode];
}
