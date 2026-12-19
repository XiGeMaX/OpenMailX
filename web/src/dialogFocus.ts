const focusableSelector = [
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled]):not([type='hidden'])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "[tabindex]:not([tabindex='-1'])",
].join(",");

let lockedDialogs = 0;
let previousInert = false;
let previousAriaHidden: string | null = null;

function isFocusable(element: HTMLElement): boolean {
  if (element.closest("[inert], [aria-hidden='true']")) return false;
  const style = window.getComputedStyle(element);
  return (
    style.display !== "none" &&
    style.visibility !== "hidden" &&
    element.getClientRects().length > 0
  );
}

function focusableElements(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(focusableSelector)).filter(isFocusable);
}

export function topmostDialog(): HTMLElement | undefined {
  if (typeof document === "undefined") return undefined;
  const dialogs = Array.from(
    document.querySelectorAll<HTMLElement>('[role="dialog"][aria-modal="true"]'),
  ).filter(isFocusable);
  return dialogs.at(-1);
}

export function hasOpenDialog(): boolean {
  return topmostDialog() !== undefined;
}

export function isTopmostDialog(container: HTMLElement | undefined): boolean {
  return container !== undefined && topmostDialog() === container;
}

export function focusDialog(container: HTMLElement | undefined): void {
  if (!container) return;
  const autofocus = container.querySelector<HTMLElement>("[autofocus]");
  const target =
    autofocus && isFocusable(autofocus) ? autofocus : focusableElements(container)[0] ?? container;
  target.focus({ preventScroll: true });
}

export function trapDialogFocus(
  event: KeyboardEvent,
  container: HTMLElement | undefined,
): void {
  if (event.key !== "Tab" || !container) return;
  const focusable = focusableElements(container);
  if (!focusable.length) {
    event.preventDefault();
    container.focus({ preventScroll: true });
    return;
  }
  const activeIndex = focusable.indexOf(document.activeElement as HTMLElement);
  if (activeIndex < 0) {
    event.preventDefault();
    focusable[event.shiftKey ? focusable.length - 1 : 0]?.focus({ preventScroll: true });
    return;
  }
  const leavingStart = event.shiftKey && activeIndex <= 0;
  const leavingEnd = !event.shiftKey && activeIndex === focusable.length - 1;
  if (!leavingStart && !leavingEnd) return;
  event.preventDefault();
  focusable[leavingStart ? focusable.length - 1 : 0]?.focus({ preventScroll: true });
}

export function lockApplicationBackground(): () => void {
  const app = document.getElementById("app");
  if (lockedDialogs === 0 && app) {
    previousInert = app.inert;
    previousAriaHidden = app.getAttribute("aria-hidden");
    app.inert = true;
    app.setAttribute("aria-hidden", "true");
  }
  lockedDialogs += 1;
  let released = false;
  return () => {
    if (released) return;
    released = true;
    lockedDialogs = Math.max(0, lockedDialogs - 1);
    if (lockedDialogs !== 0 || !app) return;
    app.inert = previousInert;
    if (previousAriaHidden === null) app.removeAttribute("aria-hidden");
    else app.setAttribute("aria-hidden", previousAriaHidden);
  };
}
