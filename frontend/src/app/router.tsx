import { useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent } from "react";

// A small history-API router: the location is an external store fed by
// popstate and by navigate().

const NAVIGATE_EVENT = "dltree:navigate";

function subscribe(notify: () => void) {
  window.addEventListener("popstate", notify);
  window.addEventListener(NAVIGATE_EVENT, notify);
  return () => {
    window.removeEventListener("popstate", notify);
    window.removeEventListener(NAVIGATE_EVENT, notify);
  };
}

const getPath = () => window.location.pathname;
const getSearch = () => window.location.search;

export function usePathname(): string {
  return useSyncExternalStore(subscribe, getPath, () => "/");
}

export function useSearch(): string {
  return useSyncExternalStore(subscribe, getSearch, () => "");
}

export function navigate(to: string, options: { replace?: boolean } = {}) {
  const current = window.location.pathname + window.location.search;
  if (to === current) return;
  const samePath = new URL(to, window.location.origin).pathname === window.location.pathname;
  if (options.replace) window.history.replaceState(null, "", to);
  else window.history.pushState(null, "", to);
  if (!samePath) window.scrollTo(0, 0);
  window.dispatchEvent(new Event(NAVIGATE_EVENT));
}

export type Route =
  | { name: "overview" }
  | { name: "works" }
  | { name: "imports" }
  | { name: "importDetail"; id: number }
  | { name: "downloads" }
  | { name: "downloadDetail"; id: number }
  | { name: "settings" }
  | { name: "signIn" }
  | { name: "redirect"; to: string }
  | { name: "notFound" };

export function matchRoute(pathname: string): Route {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  switch (path) {
    case "/":
      return { name: "overview" };
    case "/works":
      return { name: "works" };
    case "/imports":
      return { name: "imports" };
    case "/downloads":
      return { name: "downloads" };
    case "/settings":
      return { name: "settings" };
    case "/sign-in":
      return { name: "signIn" };
    // Links and bookmarks to the MEGA account, which is a card in Settings.
    case "/mega":
      return { name: "redirect", to: "/settings" };
  }
  const detail = /^\/imports\/(\d+)$/.exec(path);
  if (detail) return { name: "importDetail", id: Number(detail[1]) };
  const download = /^\/downloads\/(\d+)$/.exec(path);
  if (download) return { name: "downloadDetail", id: Number(download[1]) };
  return { name: "notFound" };
}

function isPlainClick(event: MouseEvent<HTMLAnchorElement>) {
  return (
    event.button === 0 &&
    !event.metaKey &&
    !event.ctrlKey &&
    !event.shiftKey &&
    !event.altKey &&
    !event.defaultPrevented &&
    (!event.currentTarget.target || event.currentTarget.target === "_self")
  );
}

export type LinkProps = AnchorHTMLAttributes<HTMLAnchorElement> & { href: string; replace?: boolean };

/** An anchor that navigates in-app on a plain click and stays a real link otherwise. */
export function Link({ href, replace, onClick, ...props }: LinkProps) {
  return (
    <a
      href={href}
      onClick={(event) => {
        onClick?.(event);
        if (!isPlainClick(event)) return;
        event.preventDefault();
        navigate(href, { replace });
      }}
      {...props}
    />
  );
}
