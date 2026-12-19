import { reducedMotion } from "./appearance";

export const MOTION_EASE_OUT: [number, number, number, number] = [0.16, 1, 0.3, 1];
export const MOTION_EASE_IN: [number, number, number, number] = [0.4, 0, 1, 1];
export const MOTION_EASE_IN_OUT: [number, number, number, number] = [0.65, 0, 0.35, 1];

export const TAB_SLIDER_TRANSITION = {
  type: "spring",
  stiffness: 520,
  damping: 42,
  mass: 0.72,
} as const;

export const PANEL_SWITCH_TRANSITION = {
  opacity: { duration: 0.2, ease: MOTION_EASE_OUT },
  x: { type: "spring", stiffness: 430, damping: 38, mass: 0.78 },
  y: { type: "spring", stiffness: 430, damping: 38, mass: 0.78 },
  filter: { duration: 0.26, ease: MOTION_EASE_OUT },
  layout: { type: "spring", stiffness: 390, damping: 40, mass: 0.82 },
} as const;

export const SETTINGS_EXPAND_TRANSITION = {
  height: { duration: 0.42, ease: MOTION_EASE_OUT },
  opacity: { duration: 0.24, ease: MOTION_EASE_OUT, delay: 0.07 },
  y: { type: "spring", stiffness: 390, damping: 40, mass: 0.82 },
  scaleY: { type: "spring", stiffness: 390, damping: 40, mass: 0.82 },
  filter: { duration: 0.3, ease: MOTION_EASE_OUT, delay: 0.04 },
} as const;

export const SETTINGS_COLLAPSE_TRANSITION = {
  height: { duration: 0.29, ease: MOTION_EASE_IN_OUT, delay: 0.05 },
  opacity: { duration: 0.16, ease: MOTION_EASE_IN },
  y: { duration: 0.24, ease: MOTION_EASE_IN },
  scaleY: { duration: 0.28, ease: MOTION_EASE_IN_OUT },
  filter: { duration: 0.2, ease: MOTION_EASE_IN },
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

export const SETTINGS_COMPACT_EXIT_MS = 340;

export function shouldReduceMotion(): boolean {
  return (
    reducedMotion.value ||
    (typeof window !== "undefined" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches)
  );
}
