<script setup lang="ts">
import { computed } from "vue";
import { m } from "motion-v";
import { motionPointFromViewport, TAB_SLIDER_TRANSITION } from "../motion";

type SliderVariant = "sidebar" | "raised" | "soft" | "tone" | "ring" | "account";

const props = withDefaults(defineProps<{
  active: boolean;
  layoutId: string;
  borderRadius: string;
  variant?: SliderVariant;
}>(), {
  variant: "sidebar",
});

const SLIDER_SHADOWS: Partial<Record<SliderVariant, string>> = {
  raised: "0 2px 8px rgba(20, 32, 50, 0.1)",
  soft: "0 0 0 2px color-mix(in srgb, var(--blue) 12%, transparent)",
  tone: "0 0 0 2px color-mix(in srgb, var(--choice-color, var(--blue)) 12%, transparent)",
  ring: "0 0 0 2px var(--surface), 0 0 0 4px var(--swatch-color)",
};

const sliderStyle = computed(() => ({
  borderRadius: props.borderRadius,
  boxShadow: SLIDER_SHADOWS[props.variant],
}));
</script>

<template>
  <m.span
    v-if="active"
    layout
    :layout-id="layoutId"
    :transformPagePoint="motionPointFromViewport"
    :class="['motion-tab-slider', `motion-tab-slider--${variant}`]"
    :style="sliderStyle"
    :transition="TAB_SLIDER_TRANSITION"
    aria-hidden="true"
  />
</template>
