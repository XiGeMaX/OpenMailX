const gestureEvents = ["gesturestart", "gesturechange", "gestureend"] as const;

function preventGesture(event: Event): void {
  event.preventDefault();
}

function preventMultiTouchZoom(event: TouchEvent): void {
  if (event.touches.length > 1) event.preventDefault();
}

export function initializeViewportLock(): () => void {
  if (typeof window === "undefined" || typeof document === "undefined") {
    return () => {};
  }

  const touchCapable =
    navigator.maxTouchPoints > 0 ||
    "ontouchstart" in window ||
    window.matchMedia("(pointer: coarse)").matches;
  if (!touchCapable) return () => {};

  const listenerOptions: AddEventListenerOptions = {
    capture: true,
    passive: false,
  };
  for (const eventName of gestureEvents) {
    document.addEventListener(eventName, preventGesture, listenerOptions);
  }
  document.addEventListener("touchmove", preventMultiTouchZoom, listenerOptions);

  return () => {
    for (const eventName of gestureEvents) {
      document.removeEventListener(eventName, preventGesture, listenerOptions);
    }
    document.removeEventListener("touchmove", preventMultiTouchZoom, listenerOptions);
  };
}
