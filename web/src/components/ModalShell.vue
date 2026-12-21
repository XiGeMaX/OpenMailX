<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { animate, m } from "motion-v";
import { X } from "lucide-vue-next";
import {
  focusDialog,
  isTopmostDialog,
  lockApplicationBackground,
  trapDialogFocus,
} from "../dialogFocus";
import { motionPointFromViewport, shouldReduceMotion } from "../motion";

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
const scrim = ref<HTMLElement>();
let previousFocus = document.activeElement as HTMLElement | null;
let releaseBackground: (() => void) | undefined;
let animation: ReturnType<typeof animate> | undefined;

function onKeydown(event: KeyboardEvent): void {
  if (event.defaultPrevented || !isTopmostDialog(panel.value)) return;
  if (event.key === "Escape") {
    if (event.repeat) return;
    event.preventDefault();
    event.stopPropagation();
    emit("close");
    return;
  }
  trapDialogFocus(event, panel.value);
}

onMounted(async () => {
  releaseBackground = lockApplicationBackground();
  window.addEventListener("keydown", onKeydown);
  await nextTick();
  const reduceMotion = shouldReduceMotion();
  if (scrim.value) {
    animate(scrim.value, { opacity: [0, 1] }, { duration: reduceMotion ? 0.01 : 0.2 });
  }
  if (panel.value) {
    animation = animate(
      panel.value,
      reduceMotion
        ? { opacity: [0, 1] }
        : { opacity: [0, 1], transform: ["translateY(18px) scale(.975)", "translateY(0) scale(1)"] },
      { type: "spring", bounce: 0.08, duration: 0.38 },
    );
    focusDialog(panel.value);
  }
});

onBeforeUnmount(() => {
  window.removeEventListener("keydown", onKeydown);
  animation?.stop();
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
      <div ref="scrim" class="modal-scrim" @click="emit('close')"></div>
      <section
        ref="panel"
        class="modal-panel"
        :class="[`modal-panel--${props.size}`, { 'modal-panel--fixed-height': props.fixedHeight }]"
        role="dialog"
        aria-modal="true"
        :aria-label="props.title"
        tabindex="-1"
      >
        <header class="modal-header">
          <div>
            <p v-if="props.eyebrow" class="eyebrow">{{ props.eyebrow }}</p>
            <h2>{{ props.title }}</h2>
          </div>
          <button class="icon-button" type="button" :aria-label="props.closeLabel || t('actions.close')" @click="emit('close')">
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
  </Teleport>
</template>
