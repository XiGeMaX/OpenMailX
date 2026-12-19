import type { CSSProperties, Ref } from "vue";

interface AnchoredPanelOptions {
  gap?: number;
  margin?: number;
  minWidth?: number;
  maxWidth?: number;
  maxHeight?: number;
  preferredHeight?: number;
}

type PositionedStyle = CSSProperties & Record<`--${string}`, string>;

function clamp(value: number, minimum: number, maximum: number): number {
  return Math.min(Math.max(value, minimum), maximum);
}

export function positionAnchoredPanel(
  trigger: HTMLElement | undefined,
  options: AnchoredPanelOptions = {},
): PositionedStyle {
  if (!trigger) return {};

  const gap = options.gap ?? 6;
  const margin = options.margin ?? 12;
  const minWidth = options.minWidth ?? 180;
  const maxWidth = options.maxWidth ?? 420;
  const desiredMaxHeight = options.maxHeight ?? 520;
  const preferredHeight = options.preferredHeight ?? Math.min(desiredMaxHeight, 300);
  const rect = trigger.getBoundingClientRect();
  const viewportWidth = document.documentElement.clientWidth;
  const viewportHeight = document.documentElement.clientHeight;
  const availableWidth = Math.max(0, viewportWidth - margin * 2);
  const width = Math.min(maxWidth, Math.max(minWidth, rect.width), availableWidth);
  const maximumInlineOffset = Math.max(margin, viewportWidth - margin - width);
  const rtl = document.documentElement.dir === "rtl";
  const inlineOffset = rtl ? viewportWidth - rect.right : rect.left;
  const alignedOffset = clamp(inlineOffset, margin, maximumInlineOffset);
  const spaceBelow = Math.max(0, viewportHeight - rect.bottom - gap - margin);
  const spaceAbove = Math.max(0, rect.top - gap - margin);
  const openBelow =
    spaceBelow >= preferredHeight || spaceBelow >= spaceAbove;
  const space = openBelow ? spaceBelow : spaceAbove;
  const style: PositionedStyle = {
    position: "fixed",
    width: `${Math.round(width)}px`,
    maxHeight: `${Math.round(Math.min(desiredMaxHeight, Math.max(140, space)))}px`,
    transformOrigin: openBelow ? "center top" : "center bottom",
    "--ui-popover-gap": `${gap}px`,
  };

  if (rtl) style.right = `${Math.round(alignedOffset)}px`;
  else style.left = `${Math.round(alignedOffset)}px`;

  if (openBelow) style.top = `${Math.round(rect.bottom + gap)}px`;
  else style.bottom = `${Math.round(viewportHeight - rect.top + gap)}px`;

  return style;
}

const focusableSelector = [
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled]):not([type='hidden'])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "[tabindex]:not([tabindex='-1'])",
].join(",");

function isFocusable(element: HTMLElement): boolean {
  if (element.closest("[inert], [aria-hidden='true']")) return false;
  const style = window.getComputedStyle(element);
  return (
    style.display !== "none" &&
    style.visibility !== "hidden" &&
    element.getClientRects().length > 0
  );
}

export function focusAdjacentTo(
  source: HTMLElement | undefined,
  backwards = false,
): void {
  if (!source) return;
  const candidates = Array.from(
    document.querySelectorAll<HTMLElement>(focusableSelector),
  ).filter(isFocusable);
  const index = candidates.indexOf(source);
  if (index < 0) return;
  const target = candidates[index + (backwards ? -1 : 1)];
  target?.focus({ preventScroll: true });
}
