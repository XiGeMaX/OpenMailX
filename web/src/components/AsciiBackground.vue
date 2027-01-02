<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import {
  accentColor,
  accentEnabled,
  asciiBackgroundPreset,
  backgroundBlur,
  backgroundMode,
  backgroundOpacity,
  highContrast,
  reducedMotion,
  reducedTransparency,
  theme,
} from "../appearance";
import {
  AsciiBackgroundRenderer,
  parseCssColor,
  type AsciiRgb,
} from "../asciiBackground";

const FRAME_DELAY = 50;
const STATIC_TIME = 18000;

const props = withDefaults(defineProps<{ enabled?: boolean }>(), {
  enabled: true,
});
const host = ref<HTMLDivElement | null>(null);
const canvas = ref<HTMLCanvasElement | null>(null);
const systemReducedMotion = ref(false);
const systemReducedTransparency = ref(false);
const systemHighContrast = ref(false);
const active = computed(
  () =>
    backgroundMode.value === "ascii" &&
    props.enabled &&
    backgroundOpacity.value > 0 &&
    !reducedTransparency.value &&
    !highContrast.value &&
    !systemReducedTransparency.value &&
    !systemHighContrast.value,
);
const staticMotion = computed(() => reducedMotion.value || systemReducedMotion.value);
const frameDelay = computed(() => {
  if (backgroundBlur.value >= 28) return 83;
  if (backgroundBlur.value >= 8) return 66;
  return FRAME_DELAY;
});

const renderer = new AsciiBackgroundRenderer();
let context: CanvasRenderingContext2D | null = null;
let resizeObserver: ResizeObserver | undefined;
let frameTimer = 0;
let frameRequest = 0;
let paletteRequest = 0;
let destroyed = false;
let canvasAccent: AsciiRgb = { red: 106, green: 155, blue: 255 };
let motionQuery: MediaQueryList | undefined;
let transparencyQuery: MediaQueryList | undefined;
let contrastQuery: MediaQueryList | undefined;
let colorSchemeQuery: MediaQueryList | undefined;
let reducedMotionMediaHandler: ((event: MediaQueryListEvent) => void) | undefined;
let reducedTransparencyMediaHandler: ((event: MediaQueryListEvent) => void) | undefined;
let highContrastMediaHandler: ((event: MediaQueryListEvent) => void) | undefined;
let colorSchemeMediaHandler: (() => void) | undefined;

function stopAnimation(): void {
  if (frameTimer) {
    window.clearTimeout(frameTimer);
    frameTimer = 0;
  }
  if (frameRequest) {
    window.cancelAnimationFrame(frameRequest);
    frameRequest = 0;
  }
}

function clearCanvas(): void {
  if (context && canvas.value) {
    context.clearRect(0, 0, canvas.value.width, canvas.value.height);
  }
}

function refreshPalette(): void {
  const node = canvas.value;
  if (!node) return;
  canvasAccent = parseCssColor(getComputedStyle(node).color);
  if (active.value && staticMotion.value) {
    resizeAndDrawStatic();
  } else if (active.value) {
    scheduleNextFrame();
  }
}

function queuePaletteRefresh(): void {
  if (paletteRequest) return;
  paletteRequest = window.requestAnimationFrame(() => {
    paletteRequest = 0;
    refreshPalette();
  });
}

function drawFrame(time: number): void {
  if (!context || !canvas.value || !active.value) return;
  renderer.draw(context, staticMotion.value ? STATIC_TIME : time, canvasAccent);
}

function resizeCanvas(): void {
  const node = canvas.value;
  const container = host.value;
  if (!node || !container) return;
  const width = Math.max(1, Math.round(container.clientWidth));
  const height = Math.max(1, Math.round(container.clientHeight));
  if (node.width !== width || node.height !== height) {
    node.width = width;
    node.height = height;
  }
  context ??= node.getContext("2d", { alpha: true });
  if (context) {
    renderer.resize(width, height, asciiBackgroundPreset.value);
    canvasAccent = parseCssColor(getComputedStyle(node).color);
  }
}

function resizeAndDrawStatic(): void {
  resizeCanvas();
  drawFrame(STATIC_TIME);
}

function drawNextFrame(time: number): void {
  frameRequest = 0;
  if (destroyed || !active.value || document.hidden) return;
  drawFrame(time);
  scheduleNextFrame();
}

function scheduleNextFrame(): void {
  if (
    destroyed ||
    !active.value ||
    staticMotion.value ||
    document.hidden ||
    frameTimer ||
    frameRequest
  ) {
    return;
  }
  frameTimer = window.setTimeout(() => {
    frameTimer = 0;
    frameRequest = window.requestAnimationFrame(drawNextFrame);
  }, frameDelay.value);
}

function startRendering(): void {
  stopAnimation();
  if (!active.value) {
    clearCanvas();
    return;
  }
  resizeCanvas();
  if (staticMotion.value) {
    drawFrame(STATIC_TIME);
    return;
  }
  if (!document.hidden) drawFrame(performance.now());
  scheduleNextFrame();
}

function handleVisibilityChange(): void {
  if (document.hidden) stopAnimation();
  else startRendering();
}

watch(active, async () => {
  await nextTick();
  startRendering();
});

watch([asciiBackgroundPreset, staticMotion], async () => {
  await nextTick();
  startRendering();
});

watch([theme, accentEnabled, accentColor], queuePaletteRefresh, { flush: "post" });

onMounted(() => {
  context = canvas.value?.getContext("2d", { alpha: true }) ?? null;
  motionQuery = window.matchMedia("(prefers-reduced-motion: reduce)");
  transparencyQuery = window.matchMedia("(prefers-reduced-transparency: reduce)");
  contrastQuery = window.matchMedia("(prefers-contrast: more)");
  colorSchemeQuery = window.matchMedia("(prefers-color-scheme: dark)");
  reducedMotionMediaHandler = (event) => {
    systemReducedMotion.value = event.matches;
  };
  reducedTransparencyMediaHandler = (event) => {
    systemReducedTransparency.value = event.matches;
  };
  highContrastMediaHandler = (event) => {
    systemHighContrast.value = event.matches;
  };
  colorSchemeMediaHandler = () => queuePaletteRefresh();
  motionQuery.addEventListener("change", reducedMotionMediaHandler);
  transparencyQuery.addEventListener("change", reducedTransparencyMediaHandler);
  contrastQuery.addEventListener("change", highContrastMediaHandler);
  colorSchemeQuery.addEventListener("change", colorSchemeMediaHandler);
  systemReducedMotion.value = motionQuery.matches;
  systemReducedTransparency.value = transparencyQuery.matches;
  systemHighContrast.value = contrastQuery.matches;
  document.addEventListener("visibilitychange", handleVisibilityChange);
  if (host.value && "ResizeObserver" in window) {
    resizeObserver = new ResizeObserver(() => {
      if (!active.value) return;
      if (staticMotion.value) resizeAndDrawStatic();
      else {
        resizeCanvas();
        scheduleNextFrame();
      }
    });
    resizeObserver.observe(host.value);
  }
  startRendering();
});

onBeforeUnmount(() => {
  destroyed = true;
  stopAnimation();
  if (paletteRequest) window.cancelAnimationFrame(paletteRequest);
  resizeObserver?.disconnect();
  document.removeEventListener("visibilitychange", handleVisibilityChange);
  if (motionQuery && reducedMotionMediaHandler) {
    motionQuery.removeEventListener("change", reducedMotionMediaHandler);
  }
  if (transparencyQuery && reducedTransparencyMediaHandler) {
    transparencyQuery.removeEventListener("change", reducedTransparencyMediaHandler);
  }
  if (contrastQuery && highContrastMediaHandler) {
    contrastQuery.removeEventListener("change", highContrastMediaHandler);
  }
  if (colorSchemeQuery && colorSchemeMediaHandler) {
    colorSchemeQuery.removeEventListener("change", colorSchemeMediaHandler);
  }
});
</script>

<template>
  <div ref="host" class="ascii-background" :class="{ 'is-active': active }" aria-hidden="true">
    <canvas ref="canvas"></canvas>
  </div>
</template>
