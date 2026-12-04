// Shared behavior for modal layers (dialogs and sheets): only the top layer
// reacts to Escape and traps Tab, the page under it does not scroll, and focus
// returns to where it was when the layer closes.

const layerStack: symbol[] = [];

const focusableSelector = [
  "a[href]",
  "button",
  "input:not([type='hidden'])",
  "select",
  "textarea",
  "summary",
  "[tabindex]",
].join(",");

function tabbable(panel: HTMLElement) {
  return Array.from(panel.querySelectorAll<HTMLElement>(focusableSelector)).filter(
    (element) =>
      element.tabIndex >= 0 &&
      !element.matches(":disabled") &&
      !element.closest("[hidden], [inert], [aria-hidden='true']") &&
      element.getClientRects().length > 0,
  );
}

let scrollLocks = 0;
let savedOverflow = "";
let savedPadding = "";

function lockScroll() {
  const root = document.documentElement;
  if (scrollLocks === 0) {
    savedOverflow = root.style.overflow;
    savedPadding = root.style.paddingRight;
    const scrollbar = window.innerWidth - root.clientWidth;
    root.style.overflow = "hidden";
    if (scrollbar > 0) root.style.paddingRight = `${scrollbar}px`;
  }
  scrollLocks += 1;
  return () => {
    scrollLocks -= 1;
    if (scrollLocks === 0) {
      root.style.overflow = savedOverflow;
      root.style.paddingRight = savedPadding;
    }
  };
}

/**
 * Registers a modal layer. Returns a cleanup function. `onEscape` runs when
 * Escape is pressed while this layer is on top.
 */
export function openModalLayer(panel: HTMLElement, onEscape: () => void, options: { lockScroll?: boolean } = {}) {
  const token = Symbol("layer");
  layerStack.push(token);
  const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  if (!panel.contains(document.activeElement)) panel.focus({ preventScroll: true });
  const handleKeyDown = (event: KeyboardEvent) => {
    if (event.defaultPrevented || layerStack[layerStack.length - 1] !== token) return;
    if (event.key === "Escape") {
      event.preventDefault();
      onEscape();
      return;
    }
    if (event.key !== "Tab") return;
    const items = tabbable(panel);
    if (items.length === 0) {
      event.preventDefault();
      panel.focus();
      return;
    }
    const first = items[0];
    const last = items[items.length - 1];
    const active = document.activeElement;
    if (event.shiftKey && (active === first || active === panel || !panel.contains(active))) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && (active === last || !panel.contains(active))) {
      event.preventDefault();
      first.focus();
    }
  };
  window.addEventListener("keydown", handleKeyDown);
  const unlock = options.lockScroll === false ? () => {} : lockScroll();
  return () => {
    window.removeEventListener("keydown", handleKeyDown);
    const index = layerStack.indexOf(token);
    if (index >= 0) layerStack.splice(index, 1);
    unlock();
    if (previous?.isConnected) previous.focus({ preventScroll: true });
  };
}

/** True while any modal layer is open; global shortcuts stay quiet then. */
export function hasOpenLayer() {
  return layerStack.length > 0;
}
