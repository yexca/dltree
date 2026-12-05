import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";

export type QueryState<T> = {
  data: T | undefined;
  error: unknown;
  /** True until the first answer for the current key, and during a reload. */
  loading: boolean;
  reload: () => void;
};

/**
 * Loads data for `key` and reloads when the key changes. A null key loads
 * nothing. The previous data stays while the next key loads, so tables keep
 * their rows instead of flashing; `loading` tells the caller it is stale.
 */
export function useQuery<T>(key: string | null, fetcher: (signal: AbortSignal) => Promise<T>): QueryState<T> {
  const fetcherRef = useRef(fetcher);
  useLayoutEffect(() => {
    fetcherRef.current = fetcher;
  });
  const [nonce, setNonce] = useState(0);
  const [state, setState] = useState<{ data: T | undefined; error: unknown; loading: boolean }>({
    data: undefined,
    error: undefined,
    loading: key !== null,
  });

  useEffect(() => {
    if (key === null) return;
    const controller = new AbortController();
    setState((current) => ({ ...current, loading: true }));
    fetcherRef.current(controller.signal).then(
      (data) => {
        if (!controller.signal.aborted) setState({ data, error: undefined, loading: false });
      },
      (error: unknown) => {
        if (!controller.signal.aborted) setState((current) => ({ data: current.data, error, loading: false }));
      },
    );
    return () => controller.abort();
  }, [key, nonce]);

  const reload = useCallback(() => setNonce((value) => value + 1), []);
  return { ...state, reload };
}

export type PollOutcome<T> = { ok: true; data: T } | { ok: false; error: unknown };

/**
 * Polls while `key` is not null. Each round calls `fetcher`, then hands its
 * answer or failure to `onAnswer`, which keeps whatever state it needs and
 * returns the wait before the next round, or null to stop. Rounds never
 * overlap. The first round waits `firstDelayMs`; the returned `poll` aborts
 * the round in flight and starts one now. A new key starts over.
 *
 * For page data reloaded on a timer, use `useQuery` with `useInterval`
 * instead; this is for polls whose next wait depends on the answer.
 */
export function usePolling<T>(
  key: string | null,
  fetcher: (signal: AbortSignal) => Promise<T>,
  onAnswer: (outcome: PollOutcome<T>, signal: AbortSignal) => number | null | Promise<number | null>,
  firstDelayMs = 0,
): () => void {
  const fetcherRef = useRef(fetcher);
  const onAnswerRef = useRef(onAnswer);
  useLayoutEffect(() => {
    fetcherRef.current = fetcher;
    onAnswerRef.current = onAnswer;
  });
  const [nonce, setNonce] = useState(0);
  const now = useRef(false);

  useEffect(() => {
    if (key === null) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer = 0;
    const round = async () => {
      let outcome: PollOutcome<T>;
      try {
        outcome = { ok: true, data: await fetcherRef.current(signal) };
      } catch (error) {
        outcome = { ok: false, error };
      }
      if (signal.aborted) return;
      const delayMs = await onAnswerRef.current(outcome, signal);
      if (signal.aborted || delayMs === null) return;
      timer = window.setTimeout(round, delayMs);
    };
    const delayMs = now.current ? 0 : firstDelayMs;
    now.current = false;
    if (delayMs > 0) timer = window.setTimeout(round, delayMs);
    else void round();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [key, nonce, firstDelayMs]);

  return useCallback(() => {
    now.current = true;
    setNonce((value) => value + 1);
  }, []);
}

/** Calls `callback` every `intervalMs` while enabled; the latest callback is always used. */
export function useInterval(callback: () => void, intervalMs: number | null) {
  const callbackRef = useRef(callback);
  useLayoutEffect(() => {
    callbackRef.current = callback;
  });
  useEffect(() => {
    if (intervalMs === null) return;
    const timer = window.setInterval(() => callbackRef.current(), intervalMs);
    return () => window.clearInterval(timer);
  }, [intervalMs]);
}

export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (notify) => {
      const list = window.matchMedia(query);
      list.addEventListener("change", notify);
      return () => list.removeEventListener("change", notify);
    },
    () => window.matchMedia(query).matches,
    () => false,
  );
}

/** A value that follows `value` after it has stayed unchanged for `delayMs`. */
export function useDebounced<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delayMs);
    return () => window.clearTimeout(timer);
  }, [value, delayMs]);
  return debounced;
}

/** Re-renders every `intervalMs` so relative times stay current. */
export function useNow(intervalMs = 30_000): Date {
  const [now, setNow] = useState(() => new Date());
  useInterval(() => setNow(new Date()), intervalMs);
  return now;
}
