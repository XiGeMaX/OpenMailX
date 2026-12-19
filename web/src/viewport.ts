export function initializeViewport(): () => void {
  if (typeof window === "undefined" || typeof document === "undefined") {
    return () => {};
  }

  const root = document.documentElement;
  const visualViewport = window.visualViewport;
  let frame = 0;

  const update = (): void => {
    frame = 0;
    const height = visualViewport?.height ?? window.innerHeight;
    const width = visualViewport?.width ?? window.innerWidth;
    root.style.setProperty("--app-viewport-height", `${Math.max(0, Math.round(height))}px`);
    root.style.setProperty("--app-viewport-width", `${Math.max(0, Math.round(width))}px`);
    root.style.setProperty(
      "--app-viewport-offset-top",
      `${Math.max(0, Math.round(visualViewport?.offsetTop ?? 0))}px`,
    );
    root.style.setProperty(
      "--app-viewport-offset-left",
      `${Math.max(0, Math.round(visualViewport?.offsetLeft ?? 0))}px`,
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
  update();

  return () => {
    if (frame) window.cancelAnimationFrame(frame);
    window.removeEventListener("resize", scheduleUpdate);
    window.removeEventListener("orientationchange", scheduleUpdate);
    visualViewport?.removeEventListener("resize", scheduleUpdate);
    visualViewport?.removeEventListener("scroll", scheduleUpdate);
  };
}
