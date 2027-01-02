export type TouchGestureAxis = "horizontal" | "vertical" | null;

const GESTURE_ACTIVATION_DISTANCE = 8;
const HORIZONTAL_INTENT_RATIO = 1.15;
const VELOCITY_SAMPLE_MAX_AGE = 50;
let activeSwipeReveal: (() => void) | null = null;

export interface GestureCommitOptions {
  offset: number;
  velocity: number;
  distanceThreshold: number;
  velocityThreshold: number;
  cancelVelocityThreshold?: number;
}

export class GestureVelocityTracker {
  private lastPosition = 0;
  private lastTime = 0;
  private velocity = 0;

  reset(position: number, time: number): void {
    this.lastPosition = position;
    this.lastTime = time;
    this.velocity = 0;
  }

  sample(position: number, time: number): void {
    if (!this.lastTime) {
      this.reset(position, time);
      return;
    }
    const elapsed = time - this.lastTime;
    if (elapsed <= 0) return;
    const instantaneous = (position - this.lastPosition) / Math.max(elapsed, 8) * 1000;
    this.velocity = instantaneous;
    this.lastPosition = position;
    this.lastTime = time;
  }

  velocityAt(time: number): number {
    if (!this.lastTime || time - this.lastTime > VELOCITY_SAMPLE_MAX_AGE) return 0;
    return this.velocity;
  }
}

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

export function constrainWithRubberBand(
  value: number,
  minimum: number,
  maximum: number,
  elasticity = 0.24,
): number {
  if (value >= minimum && value <= maximum) return value;
  const edge = value < minimum ? minimum : maximum;
  const overflow = Math.abs(value - edge) * elasticity;
  const resisted = (overflow * 96) / (96 + overflow);
  return edge + Math.sign(value - edge) * resisted;
}

export function pullRefreshDistance(
  deltaY: number,
  maximum = 104,
  resistance = 0.52,
  base = 0,
): number {
  const safeBase = Math.min(maximum, Math.max(0, base));
  if (deltaY <= 0) return Math.round(Math.max(0, safeBase + deltaY));
  const directLimit = maximum * 0.72;
  const kneeInput = directLimit / resistance;
  if (deltaY <= kneeInput) {
    return Math.round(Math.min(maximum, safeBase + deltaY * resistance));
  }
  const remainder = Math.max(0, maximum - safeBase - directLimit);
  const overflow = deltaY - kneeInput;
  const easedOverflow = remainder * (1 - Math.exp(-(overflow * resistance) / Math.max(1, remainder)));
  return Math.round(Math.min(maximum, safeBase + directLimit + easedOverflow));
}

export function shouldCommitGesture({
  offset,
  velocity,
  distanceThreshold,
  velocityThreshold,
  cancelVelocityThreshold = 180,
}: GestureCommitOptions): boolean {
  if (velocity <= -cancelVelocityThreshold) return false;
  if (offset >= distanceThreshold) return true;
  return offset > 0 && velocity >= velocityThreshold;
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
