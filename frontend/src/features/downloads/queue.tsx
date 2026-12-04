import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { api, type QueueStatus } from "@/lib/api";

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
  const [tick, setTick] = useState(0);
  const timer = useRef(0);
  const busy = useRef(false);

  useEffect(() => {
    const controller = new AbortController();
    api
      .downloadQueue(controller.signal)
      .then((next) => {
        setStatus(next);
        setError(null);
        busy.current = queueBusy(next);
      })
      .catch((caught: unknown) => {
        if (!controller.signal.aborted) setError(caught);
      })
      .finally(() => {
        if (controller.signal.aborted) return;
        timer.current = window.setTimeout(
          () => setTick((value) => value + 1),
          busy.current ? activeIntervalMs : idleIntervalMs,
        );
      });
    return () => {
      controller.abort();
      window.clearTimeout(timer.current);
    };
  }, [tick]);

  const refresh = useCallback(() => setTick((value) => value + 1), []);
  const set = useCallback((next: QueueStatus) => {
    setStatus(next);
    setError(null);
    busy.current = queueBusy(next);
    setTick((value) => value + 1);
  }, []);
  const value = useMemo(() => ({ status, error, refresh, set }), [status, error, refresh, set]);
  return <QueueContext.Provider value={value}>{children}</QueueContext.Provider>;
}
