import { navigate } from "@/app/router";

// "/" focuses the Works search from anywhere. When the shortcut comes from
// another page, the request waits until the Works search mounts.

export const FOCUS_SEARCH_EVENT = "dltree:focus-search";

let pending = false;

export function requestSearchFocus() {
  pending = true;
  if (window.location.pathname !== "/works") navigate("/works");
  window.dispatchEvent(new Event(FOCUS_SEARCH_EVENT));
}

/** Returns true once for each request. */
export function takeSearchFocusRequest(): boolean {
  const value = pending;
  pending = false;
  return value;
}

export function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}
