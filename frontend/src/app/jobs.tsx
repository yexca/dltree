import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { api, type Job } from "@/lib/api";

type ActiveJobContextValue = {
  /** The newest queued or running job, or null. */
  active: Job | null;
  /** Polls again now, for example right after starting an import. */
  refresh: () => void;
};

const ActiveJobContext = createContext<ActiveJobContextValue>({ active: null, refresh: () => {} });

export function useActiveJob() {
  return useContext(ActiveJobContext);
}

const activeIntervalMs = 2_000;
const idleIntervalMs = 15_000;

/** Polls `GET /api/jobs?active=true`: every 2 seconds while a job runs, every 15 otherwise. */
export function ActiveJobProvider({ children }: { children: ReactNode }) {
  const [active, setActive] = useState<Job | null>(null);
  const [tick, setTick] = useState(0);
  const timer = useRef(0);

  useEffect(() => {
    const controller = new AbortController();
    let next = idleIntervalMs;
    api
      .jobs(true, controller.signal)
      .then((body) => {
        const job = body.items[0] ?? null;
        setActive(job);
        if (job) next = activeIntervalMs;
      })
      .catch(() => {
        // Keep the last answer; the next poll may succeed.
      })
      .finally(() => {
        if (controller.signal.aborted) return;
        timer.current = window.setTimeout(() => setTick((value) => value + 1), next);
      });
    return () => {
      controller.abort();
      window.clearTimeout(timer.current);
    };
  }, [tick]);

  const refresh = useCallback(() => setTick((value) => value + 1), []);
  const value = useMemo(() => ({ active, refresh }), [active, refresh]);
  return <ActiveJobContext.Provider value={value}>{children}</ActiveJobContext.Provider>;
}

/** Done over total as a fraction, or null when the total is unknown. */
export function jobFraction(job: Job): number | null {
  const progress = job.progress;
  if (!progress || !progress.total) return null;
  return Math.min(1, Math.max(0, progress.done / progress.total));
}
