export type TouchGestureAxis = "horizontal" | "vertical" | null;

const GESTURE_ACTIVATION_DISTANCE = 8;
const HORIZONTAL_INTENT_RATIO = 1.15;
let activeSwipeReveal: (() => void) | null = null;

export function resolveTouchGestureAxis(
  deltaX: number,
  deltaY: number,
  threshold = GESTURE_ACTIVATION_DISTANCE,
): TouchGestureAxis {
  const horizontal = Math.abs(deltaX);
  const vertical = Math.abs(deltaY);
  if (Math.max(horizontal, vertical) < threshold) return null;
  return horizontal >= vertical * HORIZONTAL_INTENT_RATIO ? "horizontal" : "vertical";
}

export function pullRefreshDistance(
  deltaY: number,
  maximum = 104,
  resistance = 0.52,
): number {
  if (deltaY <= 0) return 0;
  return Math.min(maximum, Math.round(deltaY * resistance));
}

export function activateSwipeReveal(close: () => void): void {
  const previous = activeSwipeReveal;
  activeSwipeReveal = close;
  if (previous && previous !== close) previous();
}

export function deactivateSwipeReveal(close: () => void): void {
  if (activeSwipeReveal === close) activeSwipeReveal = null;
}

export function closeActiveSwipeReveal(): void {
  const active = activeSwipeReveal;
  activeSwipeReveal = null;
  active?.();
}
