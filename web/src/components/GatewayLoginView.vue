<script setup lang="ts">
import { computed, ref, type ComponentPublicInstance } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArrowRight,
  KeyRound,
  LoaderCircle,
  LogIn,
  UserRound,
} from "lucide-vue-next";
import { m } from "motion-v";
import { CAPABILITY_IDS, capabilityAvailable } from "../capabilities";
import { motionPointFromViewport } from "../motion";
import { usePinAsciiField, type PinAsciiFieldPhase } from "../usePinAsciiField";
import {
  errorMessage,
  loginThroughGateway,
  openGatewayOtherLogin,
  state,
} from "../workspace";

const { t } = useI18n();
const working = ref(false);
const formError = ref("");
const gatewayScreen = ref<HTMLElement | null>(null);
const gatewayCanvas = ref<HTMLCanvasElement | null>(null);
const gatewayFieldPhase = ref<PinAsciiFieldPhase>("idle");
usePinAsciiField(gatewayCanvas, gatewayScreen, gatewayFieldPhase);

function setGatewayScreenRef(value: Element | ComponentPublicInstance | null): void {
  gatewayScreen.value =
    value instanceof HTMLElement
      ? value
      : value && "$el" in value && value.$el instanceof HTMLElement
        ? value.$el
        : null;
}

const gatewayLoginAvailable = computed(() =>
  capabilityAvailable(state.gatewayCapabilities, CAPABILITY_IDS.gatewayExplicitLogin),
);

async function useGatewayAccount(): Promise<void> {
  if (!gatewayLoginAvailable.value || working.value) return;
  working.value = true;
  formError.value = "";
  try {
    await loginThroughGateway();
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}
</script>

<template>
  <m.main
    :ref="setGatewayScreenRef"
    layout-scroll
    class="auth-screen auth-screen--ascii gateway-login-screen"
    :transformPagePoint="motionPointFromViewport"
  >
    <canvas ref="gatewayCanvas" class="pin-field auth-field" aria-hidden="true"></canvas>
    <header class="auth-header">
      <a class="brand brand--large" href="#" aria-label="OpenMailX" @click.prevent>
        <span class="auth-brand-mark"><span class="brand__mark" aria-hidden="true"></span></span>
        <span>OpenMailX</span>
      </a>
    </header>

    <section class="auth-layout gateway-login-layout">
      <div class="auth-story gateway-login-story">
        <h1>{{ t("gatewayLogin.headingLead") }}<br /><em>{{ t("gatewayLogin.headingAccent") }}</em></h1>
      </div>

      <section class="auth-panel gateway-login-panel" :aria-label="t('gatewayLogin.title')">
        <span class="gateway-login-panel__icon"><UserRound :size="27" /></span>
        <h2>{{ t("gatewayLogin.title") }}</h2>

        <div class="gateway-login-account">
          <span class="gateway-login-account__avatar">{{ state.gatewayIdentityUsername.slice(0, 1).toUpperCase() }}</span>
          <div>
            <small>{{ t("gatewayLogin.currentAccount") }}</small>
            <strong>{{ state.gatewayIdentityUsername }}</strong>
          </div>
          <span v-if="state.gatewayIdentityAdministrator" class="gateway-login-account__role">
            {{ t("gatewayLogin.administrator") }}
          </span>
        </div>

        <div class="gateway-login-actions">
          <button
            v-if="gatewayLoginAvailable"
            class="button button--primary gateway-login-primary"
            type="button"
            :disabled="working"
            @click="useGatewayAccount"
          >
            <LoaderCircle v-if="working" :size="17" class="spinning" />
            <LogIn v-else :size="17" />
            <span>{{ working ? t("auth.submit.working") : t("gatewayLogin.useGateway") }}</span>
            <ArrowRight v-if="!working" class="directional-icon gateway-login-primary__arrow" :size="16" />
          </button>
          <button
            class="button button--soft gateway-login-secondary"
            type="button"
            :disabled="working"
            @click="openGatewayOtherLogin"
          >
            <KeyRound :size="16" />
            <span>{{ t("gatewayLogin.otherAccount") }}</span>
          </button>
        </div>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
      </section>
    </section>
  </m.main>
</template>
