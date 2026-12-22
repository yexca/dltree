import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";

export type QueryState<T> = {
  data: T | undefined;
  error: unknown;
  /** True until the first answer for the current key, and during a reload. */
  loading: boolean;
  /** True while `data` is still the previous key's answer; a reload of the same key keeps it false. */
  stale: boolean;
  reload: () => void;
};

/**
 * Loads data for `key` and reloads when the key changes. A null key loads
 * nothing. The previous data stays while the next key loads, so tables keep
 * their rows instead of flashing; `stale` tells the caller to dim them.
 */
export function useQuery<T>(key: string | null, fetcher: (signal: AbortSignal) => Promise<T>): QueryState<T> {
  const fetcherRef = useRef(fetcher);
  useLayoutEffect(() => {
    fetcherRef.current = fetcher;
  });
  const [nonce, setNonce] = useState(0);
  const [state, setState] = useState<{
    data: T | undefined;
    /** The key `data` answers. */
    dataKey: string | null;
    error: unknown;
    settledKey: string | null;
    settledNonce: number;
  }>({
    data: undefined,
    dataKey: null,
    error: undefined,
    settledKey: null,
    settledNonce: -1,
  });

  useEffect(() => {
    if (key === null) return;
    const controller = new AbortController();
    fetcherRef.current(controller.signal).then(
      (data) => {
        if (!controller.signal.aborted) {
          setState({ data, dataKey: key, error: undefined, settledKey: key, settledNonce: nonce });
        }
      },
      (error: unknown) => {
        if (!controller.signal.aborted) {
          setState((current) => ({ ...current, error, settledKey: key, settledNonce: nonce }));
        }
      },
    );
    return () => controller.abort();
  }, [key, nonce]);

  const reload = useCallback(() => setNonce((value) => value + 1), []);
  if (key === null) {
    return { data: undefined, error: undefined, loading: false, stale: false, reload };
  }
  const loading = state.settledKey !== key || state.settledNonce !== nonce;
  const stale = state.data !== undefined && state.dataKey !== key;
  return { data: state.data, error: state.error, loading, stale, reload };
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

/**
 * Calls `callback` when `value` changes. Null means not known yet, so the
 * first known value is not a change.
 */
export function useOnChange(value: string | number | null, callback: () => void) {
  const callbackRef = useRef(callback);
  useLayoutEffect(() => {
    callbackRef.current = callback;
  });
  const last = useRef(value);
  useEffect(() => {
    if (value === null || value === last.current) return;
    const known = last.current !== null;
    last.current = value;
    if (known) callbackRef.current();
  }, [value]);
}

export function useMediaQuery(query: string): boolean {
  const subscribe = useCallback(
    (notify: () => void) => {
      const list = window.matchMedia(query);
      list.addEventListener("change", notify);
      return () => list.removeEventListener("change", notify);
    },
    [query],
  );
  const getSnapshot = useCallback(() => window.matchMedia(query).matches, [query]);
  return useSyncExternalStore(subscribe, getSnapshot, () => false);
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
