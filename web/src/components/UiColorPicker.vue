<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  ref,
  watch,
} from "vue";
import { useI18n } from "vue-i18n";
import { Check } from "lucide-vue-next";
import {
  focusAdjacentTo,
  positionAnchoredPanel,
} from "../useAnchoredPanel";

interface RGB {
  r: number;
  g: number;
  b: number;
}

const props = withDefaults(
  defineProps<{
    modelValue: string;
    label: string;
    disabled?: boolean;
  }>(),
  { disabled: false },
);
const emit = defineEmits<{
  "update:modelValue": [value: string];
  change: [value: string];
}>();
const { t } = useI18n();
const trigger = ref<HTMLButtonElement>();
const panel = ref<HTMLElement>();
const field = ref<HTMLElement>();
const hueControl = ref<HTMLElement>();
const open = ref(false);
const panelStyle = ref<Record<string, string>>({});
const hue = ref(0);
const saturation = ref(1);
const value = ref(1);
const hexDraft = ref("");
const draggingField = ref(false);
const draggingHue = ref(false);
const panelId = `ui-color-${Math.random().toString(36).slice(2, 9)}`;
let viewportListening = false;

function clamp(valueToClamp: number, minimum = 0, maximum = 1): number {
  return Math.min(Math.max(valueToClamp, minimum), maximum);
}

function normalizeHex(input: string): string | null {
  let valueToParse = input.trim().replace(/^#/, "");
  if (/^[0-9a-f]{3}$/i.test(valueToParse)) {
    valueToParse = valueToParse
      .split("")
      .map((character) => `${character}${character}`)
      .join("");
  }
  return /^[0-9a-f]{6}$/i.test(valueToParse)
    ? `#${valueToParse.toLowerCase()}`
    : null;
}

function hexToRgb(hex: string): RGB {
  const normalized = normalizeHex(hex) ?? "#000000";
  return {
    r: Number.parseInt(normalized.slice(1, 3), 16),
    g: Number.parseInt(normalized.slice(3, 5), 16),
    b: Number.parseInt(normalized.slice(5, 7), 16),
  };
}

function rgbToHsv(rgb: RGB): { h: number; s: number; v: number } {
  const red = rgb.r / 255;
  const green = rgb.g / 255;
  const blue = rgb.b / 255;
  const maximum = Math.max(red, green, blue);
  const minimum = Math.min(red, green, blue);
  const delta = maximum - minimum;
  let nextHue = 0;
  if (delta) {
    if (maximum === red) {
      nextHue = ((green - blue) / delta) % 6;
    } else if (maximum === green) {
      nextHue = (blue - red) / delta + 2;
    } else {
      nextHue = (red - green) / delta + 4;
    }
    nextHue *= 60;
    if (nextHue < 0) nextHue += 360;
  }
  return {
    h: nextHue,
    s: maximum === 0 ? 0 : delta / maximum,
    v: maximum,
  };
}

function hsvToRgb(h: number, s: number, v: number): RGB {
  const chroma = v * s;
  const segment = (h % 360) / 60;
  const secondary = chroma * (1 - Math.abs((segment % 2) - 1));
  let red = 0;
  let green = 0;
  let blue = 0;
  if (segment < 1) [red, green, blue] = [chroma, secondary, 0];
  else if (segment < 2) [red, green, blue] = [secondary, chroma, 0];
  else if (segment < 3) [red, green, blue] = [0, chroma, secondary];
  else if (segment < 4) [red, green, blue] = [0, secondary, chroma];
  else if (segment < 5) [red, green, blue] = [secondary, 0, chroma];
  else [red, green, blue] = [chroma, 0, secondary];
  const match = v - chroma;
  return {
    r: Math.round((red + match) * 255),
    g: Math.round((green + match) * 255),
    b: Math.round((blue + match) * 255),
  };
}

function rgbToHex(rgb: RGB): string {
  return `#${[rgb.r, rgb.g, rgb.b]
    .map((channel) => channel.toString(16).padStart(2, "0"))
    .join("")}`;
}

const currentHex = computed(() =>
  rgbToHex(hsvToRgb(hue.value, saturation.value, value.value)),
);
const fieldStyle = computed(() => ({
  backgroundColor: `hsl(${hue.value} 100% 50%)`,
  "--sat": `${saturation.value * 100}%`,
  "--val": `${value.value * 100}%`,
}));
const hueStyle = computed(() => ({
  left: `${(hue.value / 360) * 100}%`,
}));

function syncFromModel(): void {
  const normalized = normalizeHex(props.modelValue);
  if (!normalized) return;
  const hsv = rgbToHsv(hexToRgb(normalized));
  hue.value = hsv.h;
  saturation.value = hsv.s;
  value.value = hsv.v;
  hexDraft.value = normalized;
}

function emitColor(): void {
  const next = currentHex.value;
  hexDraft.value = next;
  if (next === props.modelValue) return;
  emit("update:modelValue", next);
  emit("change", next);
}

function updateField(positionX: number, positionY: number): void {
  if (!field.value) return;
  const rect = field.value.getBoundingClientRect();
  saturation.value = clamp((positionX - rect.left) / rect.width);
  value.value = 1 - clamp((positionY - rect.top) / rect.height);
  emitColor();
}

function onFieldPointerDown(event: PointerEvent): void {
  draggingField.value = true;
  field.value?.setPointerCapture(event.pointerId);
  updateField(event.clientX, event.clientY);
}

function onFieldPointerMove(event: PointerEvent): void {
  if (draggingField.value) updateField(event.clientX, event.clientY);
}

function onFieldPointerUp(event: PointerEvent): void {
  draggingField.value = false;
  if (field.value?.hasPointerCapture(event.pointerId)) {
    field.value.releasePointerCapture(event.pointerId);
  }
}

function updateHue(positionX: number): void {
  if (!hueControl.value) return;
  const rect = hueControl.value.getBoundingClientRect();
  hue.value = clamp((positionX - rect.left) / rect.width) * 360;
  emitColor();
}

function onHuePointerDown(event: PointerEvent): void {
  draggingHue.value = true;
  hueControl.value?.setPointerCapture(event.pointerId);
  updateHue(event.clientX);
}

function onHuePointerMove(event: PointerEvent): void {
  if (draggingHue.value) updateHue(event.clientX);
}

function onHuePointerUp(event: PointerEvent): void {
  draggingHue.value = false;
  if (hueControl.value?.hasPointerCapture(event.pointerId)) {
    hueControl.value.releasePointerCapture(event.pointerId);
  }
}

function onFieldKeydown(event: KeyboardEvent): void {
  const step = event.shiftKey ? 0.1 : 0.02;
  if (event.key === "ArrowLeft") saturation.value = clamp(saturation.value - step);
  else if (event.key === "ArrowRight") saturation.value = clamp(saturation.value + step);
  else if (event.key === "ArrowUp") value.value = clamp(value.value + step);
  else if (event.key === "ArrowDown") value.value = clamp(value.value - step);
  else return;
  event.preventDefault();
  emitColor();
}

function onHueKeydown(event: KeyboardEvent): void {
  const step = event.shiftKey ? 10 : 1;
  if (event.key === "ArrowLeft" || event.key === "ArrowDown") hue.value = (hue.value - step + 360) % 360;
  else if (event.key === "ArrowRight" || event.key === "ArrowUp") hue.value = (hue.value + step) % 360;
  else if (event.key === "Home") hue.value = 0;
  else if (event.key === "End") hue.value = 359;
  else return;
  event.preventDefault();
  emitColor();
}

function onHexInput(event: Event): void {
  const input = event.target as HTMLInputElement;
  hexDraft.value = input.value;
  const normalized = normalizeHex(input.value);
  if (!normalized) return;
  const hsv = rgbToHsv(hexToRgb(normalized));
  hue.value = hsv.h;
  saturation.value = hsv.s;
  value.value = hsv.v;
  emitColor();
}

function onHexBlur(): void {
  hexDraft.value = currentHex.value;
}

function reposition(): void {
  panelStyle.value = positionAnchoredPanel(trigger.value, {
    minWidth: 300,
    maxWidth: 332,
    maxHeight: 440,
    preferredHeight: 380,
  }) as Record<string, string>;
}

function openPanel(): void {
  if (props.disabled || open.value) return;
  open.value = true;
  syncFromModel();
  void nextTick(() => {
    reposition();
    field.value?.focus({ preventScroll: true });
  });
}

function closePanel(restoreFocus = true): void {
  if (!open.value) return;
  open.value = false;
  if (restoreFocus) {
    void nextTick(() => trigger.value?.focus({ preventScroll: true }));
  }
}

function onPanelKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    event.preventDefault();
    event.stopPropagation();
    closePanel();
  } else if (event.key === "Tab") {
    event.preventDefault();
    event.stopPropagation();
    const backwards = event.shiftKey;
    closePanel(false);
    focusAdjacentTo(trigger.value, backwards);
  }
}

function onDocumentPointerDown(event: PointerEvent): void {
  const target = event.target as Node | null;
  if (
    target &&
    !trigger.value?.contains(target) &&
    !panel.value?.contains(target)
  ) {
    closePanel(false);
  }
}

function onViewportChange(): void {
  if (open.value) reposition();
}

function removeViewportListeners(): void {
  if (!viewportListening) return;
  window.removeEventListener("resize", onViewportChange);
  window.removeEventListener("scroll", onViewportChange, true);
  window.visualViewport?.removeEventListener("resize", onViewportChange);
  window.visualViewport?.removeEventListener("scroll", onViewportChange);
  document.removeEventListener("pointerdown", onDocumentPointerDown);
  viewportListening = false;
}

watch(
  () => props.modelValue,
  () => {
    if (!open.value) syncFromModel();
  },
  { immediate: true },
);

watch(open, (isOpen) => {
  if (isOpen && !viewportListening) {
    window.addEventListener("resize", onViewportChange, { passive: true });
    window.addEventListener("scroll", onViewportChange, {
      capture: true,
      passive: true,
    });
    window.visualViewport?.addEventListener("resize", onViewportChange, { passive: true });
    window.visualViewport?.addEventListener("scroll", onViewportChange, { passive: true });
    document.addEventListener("pointerdown", onDocumentPointerDown);
    viewportListening = true;
  } else if (!isOpen) {
    removeViewportListeners();
  }
});

syncFromModel();
onBeforeUnmount(removeViewportListeners);
</script>

<template>
  <div class="ui-color-picker" :class="{ 'is-open': open, 'is-disabled': props.disabled }">
    <button
      ref="trigger"
      class="ui-color-picker__trigger"
      type="button"
      aria-haspopup="dialog"
      :aria-expanded="open"
      :aria-controls="panelId"
      :aria-label="props.label"
      :disabled="props.disabled"
      @click="open ? closePanel() : openPanel()"
    >
      <slot name="trigger" :color="currentHex">
        <span class="ui-color-picker__swatch" :style="{ background: currentHex }"></span>
        <bdi>{{ currentHex }}</bdi>
      </slot>
    </button>

    <Teleport to="body">
      <Transition name="ui-popover">
        <div
          v-if="open"
          :id="panelId"
          ref="panel"
          class="ui-popover-layer ui-color-picker__panel"
          :style="panelStyle"
          role="dialog"
          :aria-label="props.label"
          @keydown="onPanelKeydown"
        >
          <div class="ui-color-picker__heading">
            <strong>{{ props.label }}</strong>
            <span :style="{ background: currentHex }"></span>
          </div>
          <div
            ref="field"
            class="ui-color-picker__field"
            :style="fieldStyle"
            role="slider"
            tabindex="0"
            aria-roledescription="2D"
            :aria-label="t('controls.color.saturationValue')"
            aria-valuemin="0"
            aria-valuemax="100"
            :aria-valuenow="Math.round(value * 100)"
            :aria-valuetext="`${Math.round(saturation * 100)}%, ${Math.round(value * 100)}%`"
            @pointerdown="onFieldPointerDown"
            @pointermove="onFieldPointerMove"
            @pointerup="onFieldPointerUp"
            @pointercancel="onFieldPointerUp"
            @keydown="onFieldKeydown"
          >
            <i
              :style="{
                left: `${saturation * 100}%`,
                top: `${(1 - value) * 100}%`,
                background: currentHex,
              }"
            ></i>
          </div>
          <div
            ref="hueControl"
            class="ui-color-picker__hue"
            role="slider"
            tabindex="0"
            :aria-label="t('controls.color.hue')"
            :aria-valuemin="0"
            :aria-valuemax="359"
            :aria-valuenow="Math.round(hue)"
            @pointerdown="onHuePointerDown"
            @pointermove="onHuePointerMove"
            @pointerup="onHuePointerUp"
            @pointercancel="onHuePointerUp"
            @keydown="onHueKeydown"
          >
            <i :style="hueStyle"></i>
          </div>
          <label class="ui-color-picker__hex">
            <span>{{ t("controls.color.hex") }}</span>
            <span>
              <i :style="{ background: currentHex }"></i>
              <input
                :value="hexDraft"
                dir="ltr"
                maxlength="7"
                autocomplete="off"
                spellcheck="false"
                inputmode="text"
                :aria-label="t('controls.color.hex')"
                @input="onHexInput"
                @blur="onHexBlur"
                @keydown.enter.prevent="($event.target as HTMLInputElement).blur()"
              />
              <Check v-if="hexDraft.toLowerCase() === currentHex" :size="14" aria-hidden="true" />
            </span>
          </label>
        </div>
      </Transition>
    </Teleport>
  </div>
</template>
