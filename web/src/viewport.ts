import { watch } from "vue";
import { interfaceScale, viewportPixelsToLayout } from "./appearance";

function preventGesture(event: Event): void {
  if (event.cancelable) event.preventDefault();
}

function preventMultiTouchGesture(event: TouchEvent): void {
  if (event.touches.length > 1 && event.cancelable) event.preventDefault();
}

export function initializeViewport(): () => void {
  if (typeof window === "undefined" || typeof document === "undefined") {
    return () => {};
  }

  const root = document.documentElement;
  const visualViewport = window.visualViewport;
  let frame = 0;

  const update = (): void => {
    frame = 0;
    const height = viewportPixelsToLayout(visualViewport?.height ?? window.innerHeight);
    const width = viewportPixelsToLayout(visualViewport?.width ?? window.innerWidth);
    const offsetTop = viewportPixelsToLayout(visualViewport?.offsetTop ?? 0);
    const offsetLeft = viewportPixelsToLayout(visualViewport?.offsetLeft ?? 0);
    root.style.setProperty("--app-viewport-height", `${Math.max(0, height).toFixed(3)}px`);
    root.style.setProperty("--app-viewport-width", `${Math.max(0, width).toFixed(3)}px`);
    root.style.setProperty(
      "--app-viewport-offset-top",
      `${Math.max(0, offsetTop).toFixed(3)}px`,
    );
    root.style.setProperty(
      "--app-viewport-offset-left",
      `${Math.max(0, offsetLeft).toFixed(3)}px`,
    );
  };

  const scheduleUpdate = (): void => {
    if (frame) return;
    frame = window.requestAnimationFrame(update);
  };

  window.addEventListener("resize", scheduleUpdate, { passive: true });
  window.addEventListener("orientationchange", scheduleUpdate, { passive: true });
  visualViewport?.addEventListener("resize", scheduleUpdate, { passive: true });
  visualViewport?.addEventListener("scroll", scheduleUpdate, { passive: true });
  const stopScaleWatch = watch(interfaceScale, scheduleUpdate);
  const gestureEvents = ["gesturestart", "gesturechange", "gestureend"];
  for (const eventName of gestureEvents) {
    document.addEventListener(eventName, preventGesture, { capture: true, passive: false });
  }
  document.addEventListener("touchmove", preventMultiTouchGesture, {
    capture: true,
    passive: false,
  });
  update();

  return () => {
    stopScaleWatch();
    if (frame) window.cancelAnimationFrame(frame);
    window.removeEventListener("resize", scheduleUpdate);
    window.removeEventListener("orientationchange", scheduleUpdate);
    visualViewport?.removeEventListener("resize", scheduleUpdate);
    visualViewport?.removeEventListener("scroll", scheduleUpdate);
    for (const eventName of gestureEvents) {
      document.removeEventListener(eventName, preventGesture, { capture: true });
    }
    document.removeEventListener("touchmove", preventMultiTouchGesture, { capture: true });
  };
}
