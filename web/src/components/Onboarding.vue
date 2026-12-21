<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArrowRight,
  Check,
  Database,
  KeyRound,
  ShieldCheck,
  Sparkles,
  WifiOff,
} from "lucide-vue-next";
import { applicationVersion, betaFeaturesEnabled } from "../version";
import { createLocalWorkspace, errorMessage, seedDemo, state } from "../workspace";

const { t } = useI18n();
const emit = defineEmits<{ connect: [] }>();
const showDemoWorkspace = computed(() => betaFeaturesEnabled.value);
const showLocal = ref(false);
const name = ref("");
const email = ref("");
const working = ref(false);
const formError = ref("");

async function createLocal(): Promise<void> {
  if (!name.value.trim() || !email.value.trim()) {
    formError.value = t("onboarding.validation.required");
    return;
  }
  working.value = true;
  formError.value = "";
  try {
    await createLocalWorkspace(name.value.trim(), email.value.trim());
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}
</script>

<template>
  <main class="onboarding">
    <div class="onboarding__wash" aria-hidden="true"></div>
    <header class="onboarding__header">
      <a class="brand brand--large" href="#" aria-label="OpenMailX">
        <span class="brand__mark" aria-hidden="true"></span>
        <span>OpenMailX</span>
      </a>
      <span class="onboarding__version">{{ t("onboarding.version", { version: applicationVersion }) }}</span>
    </header>

    <section class="onboarding__hero">
      <div class="onboarding__copy">
        <p class="eyebrow eyebrow--bright"><Sparkles :size="14" /> {{ t("onboarding.platforms") }}</p>
        <h1>{{ t("onboarding.heroLead") }}<br /><em>{{ t("onboarding.heroAccent") }}</em></h1>
        <p class="onboarding__lead">
          {{ t("onboarding.lead") }}
        </p>
        <div class="onboarding__actions">
          <button v-if="showDemoWorkspace" class="button button--hero" type="button" :disabled="state.connecting" @click="seedDemo">
            <span>{{ t("onboarding.demo") }}</span>
            <ArrowRight class="directional-icon" :size="18" />
          </button>
          <button :class="showDemoWorkspace ? 'button--hero-quiet' : 'button--hero'" class="button" type="button" @click="emit('connect')">
            {{ t("onboarding.connect") }}
          </button>
          <button class="text-action" type="button" @click="showLocal = !showLocal">
            <Database :size="15" /> {{ t("onboarding.localWorkspace") }}
          </button>
        </div>
        <Transition name="form-reveal">
          <form v-if="showLocal" class="onboarding__local-form" @submit.prevent="createLocal">
            <label>
              <span>{{ t("onboarding.workspaceName") }}</span>
              <input v-model="name" :placeholder="t('onboarding.placeholders.workspaceName')" autocomplete="name" />
            </label>
            <label>
              <span>{{ t("onboarding.emailAddress") }}</span>
              <input v-model="email" type="email" :placeholder="t('onboarding.placeholders.email')" autocomplete="email" />
            </label>
            <button class="button button--primary button--compact" type="submit" :disabled="working">
              {{ working ? t("common.creating") : t("actions.create") }}
            </button>
          </form>
        </Transition>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
      </div>

      <div class="onboarding__stage" :aria-label="t('onboarding.preview.label')">
        <div class="stage-window">
          <div class="stage-window__top">
            <span class="traffic traffic--red"></span>
            <span class="traffic traffic--amber"></span>
            <span class="traffic traffic--green"></span>
            <span class="stage-window__title">{{ t("onboarding.preview.windowTitle") }}</span>
          </div>
          <div class="stage-window__body">
            <aside class="stage-sidebar">
              <span class="stage-pill stage-pill--active"></span>
              <span class="stage-pill"></span>
              <span class="stage-pill stage-pill--short"></span>
              <span class="stage-pill stage-pill--lower"></span>
              <span class="stage-pill stage-pill--lower-short"></span>
            </aside>
            <div class="stage-list">
              <article class="stage-mail stage-mail--featured">
                <span class="stage-avatar stage-avatar--blue">M</span>
                <div><b>{{ t("onboarding.preview.mail1Title") }}</b><p>{{ t("onboarding.preview.mail1Body") }}</p></div>
                <small>12m</small>
              </article>
              <article class="stage-mail">
                <span class="stage-avatar stage-avatar--amber">J</span>
                <div><b>{{ t("onboarding.preview.mail2Title") }}</b><p>{{ t("onboarding.preview.mail2Body") }}</p></div>
                <small>54m</small>
              </article>
              <article class="stage-mail">
                <span class="stage-avatar stage-avatar--green">S</span>
                <div><b>{{ t("onboarding.preview.mail3Title") }}</b><p>{{ t("onboarding.preview.mail3Body") }}</p></div>
                <small>21h</small>
              </article>
              <div class="stage-reading">
                <p class="stage-reading__meta">{{ t("onboarding.preview.readerMeta") }}</p>
                <h3>{{ t("onboarding.preview.readerTitle") }}</h3>
                <p>{{ t("onboarding.preview.readerBody1") }}</p>
                <span class="stage-reading__rule"></span>
                <p>{{ t("onboarding.preview.readerBody2") }}</p>
              </div>
            </div>
          </div>
        </div>
        <span class="stage-chip stage-chip--encrypted"><ShieldCheck :size="15" /> {{ t("onboarding.chips.encrypted") }}</span>
        <span class="stage-chip stage-chip--offline"><WifiOff :size="15" /> {{ t("onboarding.chips.offline") }}</span>
        <span class="stage-chip stage-chip--keys"><KeyRound :size="15" /> {{ t("onboarding.chips.keychain") }}</span>
      </div>
    </section>

    <footer class="onboarding__footer">
      <div class="privacy-row">
        <span><Check :size="14" /> {{ t("onboarding.footer.loopback") }}</span>
        <span><Check :size="14" /> {{ t("onboarding.footer.tiers") }}</span>
        <span><Check :size="14" /> {{ t("onboarding.footer.openSource") }}</span>
      </div>
      <p>{{ t("onboarding.footer.tagline") }}</p>
    </footer>
  </main>
</template>
