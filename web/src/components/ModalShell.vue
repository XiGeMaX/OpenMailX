<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { animate, m, useMotionValue, useTransform } from "motion-v";
import { X } from "lucide-vue-next";
import { viewportPixelsToLayout } from "../appearance";
import {
  focusDialog,
  isTopmostDialog,
  lockApplicationBackground,
  trapDialogFocus,
} from "../dialogFocus";
import {
  GESTURE_DISMISS_SPRING,
  GESTURE_SETTLE_SPRING,
  motionPointFromViewport,
  shouldReduceMotion,
} from "../motion";
import {
  GestureVelocityTracker,
  constrainWithRubberBand,
  resolveTouchGestureAxis,
  shouldCommitGesture,
  type TouchGestureAxis,
} from "../touchGestures";

const { t } = useI18n();
const props = withDefaults(
  defineProps<{
    title: string;
    eyebrow?: string;
    size?: "small" | "medium" | "large";
    closeLabel?: string;
    fixedHeight?: boolean;
  }>(),
  { size: "medium", eyebrow: "", closeLabel: "", fixedHeight: false },
);
const emit = defineEmits<{ close: [] }>();
const panel = ref<HTMLElement>();
const compactQuery =
  typeof window === "undefined" ? undefined : window.matchMedia("(max-width: 760px)");
const compactSheet = ref(compactQuery?.matches ?? false);
const panelY = useMotionValue(
  compactSheet.value && typeof window !== "undefined" ? window.innerHeight : 18,
);
const panelOpacity = useMotionValue(0);
const panelScale = useMotionValue(compactSheet.value ? 1 : 0.975);
const sheetHeight = useMotionValue(1);
const scrimReveal = useMotionValue(0);
const scrimOpacity = useTransform(() => {
  const dismissalFade = Math.max(
    0,
    1 - Math.max(0, panelY.get()) / Math.max(1, sheetHeight.get()),
  );
  return scrimReveal.get() * dismissalFade;
});
let previousFocus = document.activeElement as HTMLElement | null;
let releaseBackground: (() => void) | undefined;
let animation: ReturnType<typeof animate> | undefined;
let introAnimations: ReturnType<typeof animate>[] = [];
let pointerId: number | null = null;
let dragStartX = 0;
let dragStartY = 0;
let dragBaseY = 0;
let gestureAxis: TouchGestureAxis = null;
let settleSequence = 0;
let sheetClosing = false;
let mounted = false;
const velocityTracker = new GestureVelocityTracker();

function sheetTravel(): number {
  const height = panel.value?.offsetHeight || window.innerHeight;
  sheetHeight.set(Math.max(1, height));
  return height + 24;
}

function animatePanelY(
  target: number,
  velocity = 0,
  spring: typeof GESTURE_SETTLE_SPRING | typeof GESTURE_DISMISS_SPRING = GESTURE_SETTLE_SPRING,
): ReturnType<typeof animate> {
  animation?.stop();
  animation = animate(
    panelY,
    target,
    shouldReduceMotion()
      ? { duration: 0.01 }
      : { ...spring, velocity },
  );
  return animation;
}

function dismissSheet(velocity = 0): void {
  if (!compactSheet.value) {
    emit("close");
    return;
  }
  const sequence = ++settleSequence;
  sheetClosing = true;
  const controls = animatePanelY(sheetTravel(), velocity, GESTURE_DISMISS_SPRING);
  void controls.finished.then(() => {
    if (mounted && sequence === settleSequence && sheetClosing) {
      sheetClosing = false;
      emit("close");
    }
  }).catch(() => undefined);
}

function pointerDown(event: PointerEvent): void {
  if (
    !compactSheet.value ||
    event.button !== 0 ||
    pointerId !== null
  ) {
    return;
  }
  pointerId = event.pointerId;
  dragStartX = event.clientX;
  dragStartY = event.clientY;
  gestureAxis = null;
  velocityTracker.reset(event.clientY, performance.now());
}

function pointerMove(event: PointerEvent): void {
  if (event.pointerId !== pointerId) return;
  velocityTracker.sample(event.clientY, performance.now());
  if (!gestureAxis) {
    const deltaX = viewportPixelsToLayout(event.clientX - dragStartX);
    const deltaY = viewportPixelsToLayout(event.clientY - dragStartY);
    gestureAxis = resolveTouchGestureAxis(deltaX, deltaY);
    if (!gestureAxis) return;
    if (gestureAxis !== "vertical") {
      pointerId = null;
      gestureAxis = null;
      return;
    }
    animation?.stop();
    animation = undefined;
    settleSequence += 1;
    sheetClosing = false;
    dragBaseY = panelY.get();
    dragStartX = event.clientX;
    dragStartY = event.clientY;
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
    return;
  }
  if (gestureAxis !== "vertical") return;
  if (event.cancelable) event.preventDefault();
  const height = sheetTravel();
  panelY.set(constrainWithRubberBand(
    dragBaseY + viewportPixelsToLayout(event.clientY - dragStartY),
    0,
    height,
    0.16,
  ));
}

function finishPointer(event: PointerEvent, cancelled = false): void {
  if (event.pointerId !== pointerId) return;
  const velocity = cancelled
    ? 0
    : viewportPixelsToLayout(velocityTracker.velocityAt(performance.now()));
  pointerId = null;
  if ((event.currentTarget as HTMLElement).hasPointerCapture(event.pointerId)) {
    (event.currentTarget as HTMLElement).releasePointerCapture(event.pointerId);
  }
  if (gestureAxis !== "vertical") {
    gestureAxis = null;
    return;
  }
  gestureAxis = null;
  const travel = sheetTravel();
  const close = !cancelled && shouldCommitGesture({
    offset: panelY.get(),
    velocity,
    distanceThreshold: Math.max(88, travel * 0.28),
    velocityThreshold: 620,
    cancelVelocityThreshold: 220,
  });
  if (!close) {
    sheetClosing = false;
    animatePanelY(0, velocity);
    return;
  }
  dismissSheet(velocity);
}

function handleCompactChange(event: MediaQueryListEvent): void {
  compactSheet.value = event.matches;
  if (event.matches) sheetTravel();
}

function onKeydown(event: KeyboardEvent): void {
  if (event.defaultPrevented || !isTopmostDialog(panel.value)) return;
  if (event.key === "Escape") {
    if (event.repeat) return;
    event.preventDefault();
    event.stopPropagation();
    dismissSheet();
    return;
  }
  trapDialogFocus(event, panel.value);
}

onMounted(async () => {
  mounted = true;
  releaseBackground = lockApplicationBackground();
  window.addEventListener("keydown", onKeydown);
  compactQuery?.addEventListener("change", handleCompactChange);
  await nextTick();
  const reduceMotion = shouldReduceMotion();
  const travel = sheetTravel();
  panelY.set(compactSheet.value ? travel : 18);
  panelOpacity.set(0);
  panelScale.set(compactSheet.value ? 1 : 0.975);
  scrimReveal.set(0);
  if (reduceMotion) {
    panelY.set(0);
    panelOpacity.set(1);
    panelScale.set(1);
    scrimReveal.set(1);
  } else {
    animation = animate(panelY, 0, GESTURE_SETTLE_SPRING);
    introAnimations = [
      animate(panelOpacity, 1, { duration: 0.2 }),
      animate(panelScale, 1, GESTURE_SETTLE_SPRING),
      animate(scrimReveal, 1, { duration: 0.2 }),
    ];
  }
  focusDialog(panel.value);
});

onBeforeUnmount(() => {
  mounted = false;
  window.removeEventListener("keydown", onKeydown);
  compactQuery?.removeEventListener("change", handleCompactChange);
  animation?.stop();
  for (const control of introAnimations) control.stop();
  introAnimations = [];
  releaseBackground?.();
  if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true });
});
</script>

<template>
  <Teleport to="body">
    <m.div
      layout-root
      class="modal-layer"
      :transformPagePoint="motionPointFromViewport"
      role="presentation"
    >
      <m.div
        class="modal-scrim"
        :style="{ opacity: scrimOpacity }"
        @click="dismissSheet()"
      ></m.div>
      <m.div
        class="modal-motion-frame"
        :style="{
          y: panelY,
          opacity: panelOpacity,
          scale: panelScale,
        }"
      >
        <section
          ref="panel"
          class="modal-panel"
          :class="[`modal-panel--${props.size}`, { 'modal-panel--fixed-height': props.fixedHeight }]"
          role="dialog"
          aria-modal="true"
          :aria-label="props.title"
          tabindex="-1"
        >
          <header
            class="modal-header"
            @pointerdown="pointerDown"
            @pointermove="pointerMove"
            @pointerup="finishPointer"
            @pointercancel="finishPointer($event, true)"
          >
            <div>
              <p v-if="props.eyebrow" class="eyebrow">{{ props.eyebrow }}</p>
              <h2>{{ props.title }}</h2>
            </div>
            <button
              class="icon-button"
              type="button"
              :aria-label="props.closeLabel || t('actions.close')"
              @pointerdown.stop
              @click="dismissSheet()"
            >
              <X :size="18" />
            </button>
          </header>
          <m.div
            layout-scroll
            class="modal-body"
            :transformPagePoint="motionPointFromViewport"
          >
            <slot />
          </m.div>
          <footer v-if="$slots.footer" class="modal-footer">
            <slot name="footer" />
          </footer>
        </section>
      </m.div>
    </m.div>
  </Teleport>
</template>
