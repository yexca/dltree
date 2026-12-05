import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from "react";

import { api, type QueueStatus } from "@/lib/api";
import { usePolling } from "@/lib/hooks";

type QueueContextValue = {
  /** The last QueueStatus, or null before the first answer. */
  status: QueueStatus | null;
  /** The last poll's failure, cleared by the next success. */
  error: unknown;
  /** Polls again now, for example right after a request or a pause. */
  refresh: () => void;
  /** Takes a QueueStatus a write returned, and polls from there. */
  set: (status: QueueStatus) => void;
};

const QueueContext = createContext<QueueContextValue>({
  status: null,
  error: null,
  refresh: () => {},
  set: () => {},
});

export function useQueue() {
  return useContext(QueueContext);
}

const activeIntervalMs = 2_000;
const idleIntervalMs = 15_000;

/** True while items are queued or running, which is when the shell polls fast. */
export function queueBusy(status: QueueStatus | null): boolean {
  return status !== null && status.running + status.queued > 0;
}

/**
 * Polls `GET /api/downloads/queue`: every 2 seconds while items are queued or
 * running, every 15 otherwise. The sidebar count, the Downloads page, the
 * request dialog, and the MEGA sign-out dialog all read this one status.
 */
export function QueueProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<QueueStatus | null>(null);
  const [error, setError] = useState<unknown>(null);
  const busy = useRef(false);

  const refresh = usePolling(
    "download-queue",
    (signal) => api.downloadQueue(signal),
    (outcome) => {
      if (outcome.ok) {
        setStatus(outcome.data);
        setError(null);
        busy.current = queueBusy(outcome.data);
      } else {
        setError(outcome.error);
      }
      return busy.current ? activeIntervalMs : idleIntervalMs;
    },
  );
  const set = useCallback(
    (next: QueueStatus) => {
      setStatus(next);
      setError(null);
      busy.current = queueBusy(next);
      refresh();
    },
    [refresh],
  );
  const value = useMemo(() => ({ status, error, refresh, set }), [status, error, refresh, set]);
  return <QueueContext.Provider value={value}>{children}</QueueContext.Provider>;
}
