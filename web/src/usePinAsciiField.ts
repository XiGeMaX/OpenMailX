import { onBeforeUnmount, onMounted, watch, type Ref } from "vue";
import { reducedMotion } from "./appearance";

export type PinAsciiFieldPhase = "locking" | "idle" | "verifying" | "unlocking";

const GLYPHS = ".,:;+*x#%@";
const LOCK_DURATION = 920;
const UNLOCK_DURATION = 620;
const TARGET_CELL_COUNT = 5300;

function clamp(value: number, minimum = 0, maximum = 1): number {
  return Math.min(maximum, Math.max(minimum, value));
}

function easeInOutCubic(value: number): number {
  return value < 0.5 ? 4 * value * value * value : 1 - (-2 * value + 2) ** 3 / 2;
}

function smoothstep(edgeStart: number, edgeEnd: number, value: number): number {
  const progress = clamp((value - edgeStart) / (edgeEnd - edgeStart));
  return progress * progress * (3 - 2 * progress);
}

function cellNoise(column: number, row: number): number {
  const value = Math.sin(column * 12.9898 + row * 78.233) * 43758.5453;
  return value - Math.floor(value);
}

export function usePinAsciiField(
  canvas: Ref<HTMLCanvasElement | null>,
  host: Ref<HTMLElement | null>,
  phase: Ref<PinAsciiFieldPhase>,
): void {
  let context: CanvasRenderingContext2D | null = null;
  let resizeObserver: ResizeObserver | undefined;
  let themeObserver: MutationObserver | undefined;
  let animationFrame = 0;
  let width = 0;
  let height = 0;
  let cellSize = 14;
  let phaseStartedAt = performance.now();
  let previousFrameAt = phaseStartedAt;
  let flowTime = 0;
  let energy = 1;
  let pointerTargetX = 0;
  let pointerTargetY = 0;
  let pointerX = 0;
  let pointerY = 0;
  let colors = { ink: "#3c67b7", hot: "#1d9488" };
  let destroyed = false;

  function refreshColors(): void {
    const styles = getComputedStyle(document.documentElement);
    colors = {
      ink: styles.getPropertyValue("--pin-field-ink").trim() || colors.ink,
      hot: styles.getPropertyValue("--pin-field-hot").trim() || colors.hot,
    };
  }

  function resize(): void {
    const element = canvas.value;
    const container = host.value;
    if (!element || !container) return;
    const bounds = container.getBoundingClientRect();
    width = Math.max(1, Math.round(bounds.width));
    height = Math.max(1, Math.round(bounds.height));
    const pixelRatio = Math.min(1.75, Math.max(1, window.devicePixelRatio || 1));
    element.width = Math.round(width * pixelRatio);
    element.height = Math.round(height * pixelRatio);
    context = element.getContext("2d", { alpha: true });
    context?.setTransform(pixelRatio, 0, 0, pixelRatio, 0, 0);
    cellSize = clamp(Math.sqrt((width * height) / TARGET_CELL_COUNT), 12, 34);
    if (reducedMotion.value) drawStaticFrame();
  }

  function openingAt(now: number): number {
    const activePhase = phase.value;
    const duration = activePhase === "locking" ? LOCK_DURATION : UNLOCK_DURATION;
    const progress = clamp((now - phaseStartedAt) / duration);
    const eased = easeInOutCubic(progress);
    if (activePhase === "locking") return 1 - eased;
    if (activePhase === "unlocking") return eased;
    return 0;
  }

  function targetEnergy(): number {
    if (phase.value === "verifying") return 1.4;
    if (phase.value === "unlocking") return 1.18;
    if (phase.value === "locking") return 0.86;
    return 1;
  }

  function drawFrame(now: number, staticFrame = false): void {
    if (!context || width <= 0 || height <= 0) return;
    context.clearRect(0, 0, width, height);
    context.textAlign = "center";
    context.textBaseline = "middle";
    context.font = `560 ${Math.max(9, cellSize * 0.74)}px ui-monospace, "SFMono-Regular", Menlo, Consolas, monospace`;

    const opening = staticFrame ? 0 : openingAt(now);
    const apertureRadius = opening * Math.min(width, height) * 0.47;
    const centerX = width * 0.5;
    const centerY = height * 0.5;
    const scanY = staticFrame ? -1000 : (flowTime * 165) % (height + 180) - 90;
    const scanActive = phase.value === "verifying";
    const offsetX = (width % cellSize) * 0.5;
    const offsetY = (height % cellSize) * 0.5;
    const maxColumn = Math.ceil(width / cellSize);
    const maxRow = Math.ceil(height / cellSize);

    for (let row = 0; row <= maxRow; row += 1) {
      const y = offsetY + row * cellSize;
      for (let column = 0; column <= maxColumn; column += 1) {
        const x = offsetX + column * cellSize;
        const noise = cellNoise(column, row);
        const verticalBend = Math.sin((y / height) * Math.PI);
        const horizontalBend = Math.sin((x / width) * Math.PI);
        const flowX =
          x +
          pointerX * 52 * verticalBend +
          Math.sin(y * 0.016 + flowTime * 0.24) * 18;
        const flowY =
          y +
          pointerY * 40 * horizontalBend +
          Math.cos(x * 0.014 - flowTime * 0.2) * 15;
        const primary = flowX * 0.024 + flowY * 0.009 - flowTime * 0.64;
        const secondary = flowX * 0.011 - flowY * 0.022 + flowTime * 0.29;
        const wave = Math.sin(primary + Math.sin(secondary) * 1.55);
        const grain = Math.sin(secondary * 2.4 - primary * 0.32);
        const ridge = Math.abs(wave + grain * 0.13);
        const density = Math.max(0, 0.73 - ridge) * 1.08;
        if (density <= 0.035 || noise > density + 0.035) continue;

        const distance = Math.hypot(x - centerX, y - centerY);
        const angle = Math.atan2(y - centerY, x - centerX);
        const rippledEdge =
          apertureRadius +
          Math.sin(angle * 5 + flowTime * 0.7) * opening * 12 +
          Math.sin(angle * 9 - flowTime * 0.44) * opening * 5;
        const edgeDistance = distance - rippledEdge;
        if (opening > 0.002 && edgeDistance < 0) continue;

        const edgeGate = opening > 0.002 ? smoothstep(0, 72, edgeDistance) : 1;
        const edgeGlow =
          opening > 0.002
            ? Math.exp(-1 * (((edgeDistance - 11) / 24) ** 2)) * 1.15
            : 0;
        const scanGlow = scanActive ? Math.exp(-1 * (((y - scanY) / 38) ** 2)) : 0;
        const intensity = clamp((0.73 - ridge) / 0.73);
        const glyphIndex = Math.min(
          GLYPHS.length - 1,
          Math.floor(clamp(intensity * 0.86 + Math.abs(grain) * 0.14) * GLYPHS.length),
        );
        const glyph = GLYPHS[glyphIndex] ?? ".";
        const alpha = clamp(
          (0.16 + intensity * 0.52) * edgeGate * (1 + edgeGlow + scanGlow * 1.5),
          0.05,
          0.92,
        );
        const hot = intensity > 0.72 || edgeGlow > 0.2 || scanGlow > 0.45;

        context.globalAlpha = alpha;
        context.fillStyle = hot ? colors.hot : colors.ink;
        context.fillText(glyph, x, y);
      }
    }
    context.globalAlpha = 1;
  }

  function drawStaticFrame(): void {
    flowTime = 11.7;
    pointerX = 0;
    pointerY = 0;
    drawFrame(performance.now(), true);
  }

  function animate(now: number): void {
    if (destroyed) return;
    if (reducedMotion.value) {
      animationFrame = 0;
      drawStaticFrame();
      return;
    }
    const delta = Math.min(0.05, Math.max(0, (now - previousFrameAt) / 1000));
    previousFrameAt = now;
    energy += (targetEnergy() - energy) * Math.min(1, delta * 5.5);
    flowTime += delta * energy;
    pointerX += (pointerTargetX - pointerX) * Math.min(1, delta * 7);
    pointerY += (pointerTargetY - pointerY) * Math.min(1, delta * 7);
    drawFrame(now);
    animationFrame = requestAnimationFrame(animate);
  }

  function startAnimation(): void {
    if (animationFrame || destroyed || reducedMotion.value || document.hidden) return;
    previousFrameAt = performance.now();
    animationFrame = requestAnimationFrame(animate);
  }

  function stopAnimation(): void {
    if (!animationFrame) return;
    cancelAnimationFrame(animationFrame);
    animationFrame = 0;
  }

  function handleVisibilityChange(): void {
    if (document.hidden) stopAnimation();
    else if (reducedMotion.value) drawStaticFrame();
    else startAnimation();
  }

  function handlePointerMove(event: PointerEvent): void {
    if (reducedMotion.value || !width || !height) return;
    pointerTargetX = clamp(event.clientX / width - 0.5, -0.5, 0.5) * 2;
    pointerTargetY = clamp(event.clientY / height - 0.5, -0.5, 0.5) * 2;
  }

  function resetPointer(): void {
    pointerTargetX = 0;
    pointerTargetY = 0;
  }

  watch(phase, () => {
    phaseStartedAt = performance.now();
    if (reducedMotion.value) drawStaticFrame();
  });

  watch(reducedMotion, (reduced) => {
    stopAnimation();
    if (reduced) drawStaticFrame();
    else startAnimation();
  });

  onMounted(() => {
    refreshColors();
    resize();
    const container = host.value;
    if (!container) return;
    resizeObserver = new ResizeObserver(resize);
    resizeObserver.observe(container);
    themeObserver = new MutationObserver(() => {
      refreshColors();
      if (reducedMotion.value) drawStaticFrame();
    });
    themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["data-theme", "data-accent"],
    });
    container.addEventListener("pointermove", handlePointerMove, { passive: true });
    container.addEventListener("pointerleave", resetPointer, { passive: true });
    container.addEventListener("pointercancel", resetPointer, { passive: true });
    document.addEventListener("visibilitychange", handleVisibilityChange);
    if (reducedMotion.value) drawStaticFrame();
    else startAnimation();
  });

  onBeforeUnmount(() => {
    destroyed = true;
    stopAnimation();
    resizeObserver?.disconnect();
    themeObserver?.disconnect();
    const container = host.value;
    container?.removeEventListener("pointermove", handlePointerMove);
    container?.removeEventListener("pointerleave", resetPointer);
    container?.removeEventListener("pointercancel", resetPointer);
    document.removeEventListener("visibilitychange", handleVisibilityChange);
  });
}
