import type { CSSProperties, Ref } from "vue";
import { viewportPixelsToLayout } from "./appearance";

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
  const layoutWidth = viewportPixelsToLayout(document.documentElement.clientWidth);
  const layoutHeight = viewportPixelsToLayout(document.documentElement.clientHeight);
  const visualViewport = window.visualViewport;
  const viewportLeft = viewportPixelsToLayout(visualViewport?.offsetLeft ?? 0);
  const viewportTop = viewportPixelsToLayout(visualViewport?.offsetTop ?? 0);
  const viewportWidth = viewportPixelsToLayout(visualViewport?.width ?? window.innerWidth);
  const viewportHeight = viewportPixelsToLayout(visualViewport?.height ?? window.innerHeight);
  const triggerLeft = viewportPixelsToLayout(rect.left);
  const triggerRight = viewportPixelsToLayout(rect.right);
  const triggerTop = viewportPixelsToLayout(rect.top);
  const triggerBottom = viewportPixelsToLayout(rect.bottom);
  const triggerWidth = viewportPixelsToLayout(rect.width);
  const visibleLeft = triggerLeft - viewportLeft;
  const visibleRight = triggerRight - viewportLeft;
  const visibleTop = triggerTop - viewportTop;
  const visibleBottom = triggerBottom - viewportTop;
  const horizontalMargin = Math.min(margin, Math.max(0, viewportWidth / 2));
  const verticalMargin = Math.min(margin, Math.max(0, viewportHeight / 2));
  const availableWidth = Math.max(0, viewportWidth - horizontalMargin * 2);
  const width = Math.min(maxWidth, Math.max(minWidth, triggerWidth), availableWidth);
  const maximumInlineOffset = Math.max(
    horizontalMargin,
    viewportWidth - horizontalMargin - width,
  );
  const rtl = document.documentElement.dir === "rtl";
  const inlineOffset = rtl ? viewportWidth - visibleRight : visibleLeft;
  const alignedOffset = clamp(inlineOffset, horizontalMargin, maximumInlineOffset);
  const spaceBelow = Math.max(0, viewportHeight - visibleBottom - gap - verticalMargin);
  const spaceAbove = Math.max(0, visibleTop - gap - verticalMargin);
  const openBelow =
    spaceBelow >= preferredHeight || spaceBelow >= spaceAbove;
  const space = openBelow ? spaceBelow : spaceAbove;
  const overlayHeight = Math.max(0, viewportHeight - verticalMargin * 2);
  const overlayMode =
    space < Math.min(96, preferredHeight) && overlayHeight > space;
  const style: PositionedStyle = {
    position: "fixed",
    width: `${Math.round(width)}px`,
    maxHeight: `${Math.round(Math.min(desiredMaxHeight, overlayMode ? overlayHeight : space))}px`,
    transformOrigin: overlayMode
      ? "center center"
      : openBelow
        ? "center top"
        : "center bottom",
    "--ui-popover-gap": `${gap}px`,
  };

  if (rtl) {
    style.right = `${Math.round(layoutWidth - viewportLeft - viewportWidth + alignedOffset)}px`;
  } else {
    style.left = `${Math.round(viewportLeft + alignedOffset)}px`;
  }

  if (overlayMode) {
    style.top = `${Math.round(viewportTop + verticalMargin)}px`;
  } else if (openBelow) {
    style.top = `${Math.round(viewportTop + visibleBottom + gap)}px`;
  } else {
    style.bottom = `${Math.round(layoutHeight - viewportTop - visibleTop + gap)}px`;
  }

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
