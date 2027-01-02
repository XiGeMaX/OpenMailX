<script setup lang="ts">
import { ref } from "vue";
import { useI18n } from "vue-i18n";
import { ArrowRight, MailPlus } from "lucide-vue-next";
import { usePinAsciiField, type PinAsciiFieldPhase } from "../usePinAsciiField";

const { t } = useI18n();
const emit = defineEmits<{ connect: []; skip: [] }>();
const screen = ref<HTMLElement | null>(null);
const asciiCanvas = ref<HTMLCanvasElement | null>(null);
const fieldPhase = ref<PinAsciiFieldPhase>("idle");
usePinAsciiField(asciiCanvas, screen, fieldPhase);
</script>

<template>
  <main ref="screen" class="onboarding onboarding--ascii">
    <canvas ref="asciiCanvas" class="pin-field onboarding-field" aria-hidden="true"></canvas>
    <header class="onboarding__header">
      <a class="brand brand--large" href="#" aria-label="OpenMailX" @click.prevent>
        <span class="brand__mark" aria-hidden="true"></span>
        <span>OpenMailX</span>
      </a>
    </header>

    <section class="onboarding__compact">
      <h1>{{ t("onboarding.heroLead") }}<br /><em>{{ t("onboarding.heroAccent") }}</em></h1>
      <div class="onboarding__actions">
        <button class="button button--hero" type="button" @click="emit('connect')">
          <MailPlus :size="18" />
          <span>{{ t("onboarding.connect") }}</span>
          <ArrowRight class="directional-icon" :size="17" />
        </button>
        <button class="button button--hero-quiet" type="button" @click="emit('skip')">
          {{ t("onboarding.skip") }}
        </button>
      </div>
    </section>
  </main>
</template>
