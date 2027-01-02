import { interfaceScaleFactor, reducedMotion } from "./appearance";
import { normalizeMotionPoint, type MotionPoint } from "./motionCoordinates";

export const MOTION_EASE_OUT: [number, number, number, number] = [0.16, 1, 0.3, 1];
export const MOTION_EASE_IN: [number, number, number, number] = [0.4, 0, 1, 1];
export const MOTION_EASE_IN_OUT: [number, number, number, number] = [0.65, 0, 0.35, 1];

export const TAB_SLIDER_TRANSITION = {
  type: "spring",
  stiffness: 520,
  damping: 42,
  mass: 0.72,
} as const;

export const GESTURE_SETTLE_SPRING = {
  type: "spring",
  stiffness: 520,
  damping: 44,
  mass: 0.9,
} as const;

export const GESTURE_DISMISS_SPRING = {
  type: "spring",
  stiffness: 460,
  damping: 42,
  mass: 0.95,
} as const;

export const PANEL_SWITCH_TRANSITION = {
  opacity: { duration: 0.2, ease: MOTION_EASE_OUT },
  x: { type: "spring", stiffness: 430, damping: 38, mass: 0.78 },
  y: { type: "spring", stiffness: 430, damping: 38, mass: 0.78 },
  filter: { duration: 0.26, ease: MOTION_EASE_OUT },
  layout: { type: "spring", stiffness: 390, damping: 40, mass: 0.82 },
} as const;

export const SETTINGS_EXPAND_TRANSITION = {
  height: { duration: 0.34, ease: MOTION_EASE_OUT },
  opacity: { duration: 0.16, ease: MOTION_EASE_OUT, delay: 0.04 },
} as const;

export const SETTINGS_COLLAPSE_TRANSITION = {
  height: { duration: 0.24, ease: MOTION_EASE_IN_OUT },
  opacity: { duration: 0.12, ease: MOTION_EASE_IN },
} as const;

export const DISCLOSURE_TRANSITION = {
  height: { duration: 0.38, ease: MOTION_EASE_OUT },
  opacity: { duration: 0.22, ease: MOTION_EASE_OUT, delay: 0.04 },
  y: { duration: 0.34, ease: MOTION_EASE_OUT },
  filter: { duration: 0.28, ease: MOTION_EASE_OUT },
} as const;

export const SETTINGS_PANEL_VARIANTS = {
  enter: (direction: number) => ({
    opacity: 0,
    x: direction * 18,
    y: 12,
    filter: "blur(7px)",
  }),
  center: {
    opacity: 1,
    x: 0,
    y: 0,
    filter: "blur(0px)",
  },
  exit: (direction: number) => ({
    opacity: 0,
    x: direction * -12,
    y: -8,
    filter: "blur(5px)",
  }),
};

export const AUTH_MODE_VARIANTS = {
  enter: (direction: number) => ({
    opacity: 0,
    x: direction * 18,
  }),
  center: {
    opacity: 1,
    x: 0,
  },
  exit: (direction: number) => ({
    opacity: 0,
    x: direction * -12,
  }),
};

export const AUTH_MODE_TRANSITION = {
  opacity: { duration: 0.18, ease: MOTION_EASE_OUT },
  x: { duration: 0.28, ease: MOTION_EASE_OUT },
} as const;

export const AUTH_FORM_HEIGHT_TRANSITION = {
  duration: 0.3,
  ease: MOTION_EASE_IN_OUT,
} as const;

export function shouldReduceMotion(): boolean {
  return (
    reducedMotion.value ||
    (typeof window !== "undefined" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches)
  );
}

// WebKit applies CSS transforms inside a zoomed root in visual pixels. Motion
// measures the same boxes in visual pixels as well, so normalize both layout
// measurements and pointer coordinates back to the root's layout space.
export function motionPointFromViewport(point: MotionPoint): MotionPoint {
  return normalizeMotionPoint(point, interfaceScaleFactor());
}
