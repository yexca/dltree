import { createContext, useContext, useMemo, useState, type ReactNode } from "react";

import { api, type Job } from "@/lib/api";
import { usePolling } from "@/lib/hooks";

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

  const refresh = usePolling(
    "active-job",
    (signal) => api.jobs(true, signal),
    (outcome) => {
      // A failure keeps the last answer; the next poll may succeed.
      if (!outcome.ok) return idleIntervalMs;
      const job = outcome.data.items[0] ?? null;
      setActive(job);
      return job ? activeIntervalMs : idleIntervalMs;
    },
  );

  const value = useMemo(() => ({ active, refresh }), [active, refresh]);
  return <ActiveJobContext.Provider value={value}>{children}</ActiveJobContext.Provider>;
}

/** Done over total as a fraction, or null when the total is unknown. */
export function jobFraction(job: Job): number | null {
  const progress = job.progress;
  if (!progress || !progress.total) return null;
  return Math.min(1, Math.max(0, progress.done / progress.total));
}
