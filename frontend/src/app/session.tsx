import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import { api, UNAUTHORIZED_EVENT, type Session } from "@/lib/api";

type SessionState = { status: "loading" } | { status: "error"; error: unknown } | { status: "ready"; session: Session };

type SessionContextValue = {
  session: Session;
  /** Re-reads the session, for example after signing in. */
  refresh: () => Promise<Session>;
  signOut: () => Promise<void>;
};

const SessionContext = createContext<SessionContextValue | null>(null);

export function useSession() {
  const value = useContext(SessionContext);
  if (!value) throw new Error("useSession must be used inside SessionProvider");
  return value;
}

/**
 * Loads `GET /api/session` once and keeps it. Any later 401 marks the session
 * signed out, which sends the app to the sign-in page.
 */
export function SessionProvider({
  children,
  renderLoading,
  renderError,
}: {
  children: ReactNode;
  renderLoading: () => ReactNode;
  renderError: (error: unknown, retry: () => void) => ReactNode;
}) {
  const [state, setState] = useState<SessionState>({ status: "loading" });

  const load = useCallback(async () => {
    try {
      const session = await api.session();
      setState({ status: "ready", session });
      return session;
    } catch (error) {
      setState((current) => (current.status === "ready" ? current : { status: "error", error }));
      throw error;
    }
  }, []);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  useEffect(() => {
    const onUnauthorized = () =>
      setState((current) =>
        current.status === "ready"
          ? { status: "ready", session: { ...current.session, authRequired: true, authenticated: false } }
          : current,
      );
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
  }, []);

  const signOut = useCallback(async () => {
    await api.signOut();
    setState((current) =>
      current.status === "ready" ? { status: "ready", session: { ...current.session, authenticated: false } } : current,
    );
  }, []);

  const value = useMemo<SessionContextValue | null>(
    () => (state.status === "ready" ? { session: state.session, refresh: load, signOut } : null),
    [state, load, signOut],
  );

  if (state.status === "loading") return renderLoading();
  if (state.status === "error")
    return renderError(state.error, () => {
      setState({ status: "loading" });
      load().catch(() => {});
    });
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

/** A same-origin path to return to after signing in, or "/" for anything else. */
export function safeNext(value: string | null): string {
  if (!value || !value.startsWith("/") || value.startsWith("//") || value.startsWith("/\\")) return "/";
  if (value.startsWith("/sign-in")) return "/";
  return value;
}
