<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArrowRight,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  LogIn,
  ShieldCheck,
  UserRound,
} from "lucide-vue-next";
import { m } from "motion-v";
import { CAPABILITY_IDS, capabilityAvailable } from "../capabilities";
import { motionPointFromViewport } from "../motion";
import {
  errorMessage,
  loginThroughGateway,
  openGatewayOtherLogin,
  state,
} from "../workspace";
import { applicationVersion } from "../version";

const { t } = useI18n();
const working = ref(false);
const formError = ref("");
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
    layout-scroll
    class="auth-screen gateway-login-screen"
    :transformPagePoint="motionPointFromViewport"
  >
    <div class="auth-screen__texture" aria-hidden="true"></div>
    <header class="auth-header">
      <a class="brand brand--large" href="#" aria-label="OpenMailX" @click.prevent>
        <span class="auth-brand-mark"><span class="brand__mark" aria-hidden="true"></span></span>
        <span>OpenMailX</span>
      </a>
      <span class="auth-header__badge"><LockKeyhole :size="14" /> {{ t("auth.badge") }}</span>
    </header>

    <section class="auth-layout gateway-login-layout">
      <div class="auth-story gateway-login-story">
        <p class="eyebrow eyebrow--bright"><ShieldCheck :size="14" /> {{ t("gatewayLogin.eyebrow") }}</p>
        <h1>{{ t("gatewayLogin.headingLead") }}<br /><em>{{ t("gatewayLogin.headingAccent") }}</em></h1>
        <p class="auth-story__lead">{{ t("gatewayLogin.lead") }}</p>
      </div>

      <section class="auth-panel gateway-login-panel" :aria-label="t('gatewayLogin.title')">
        <span class="gateway-login-panel__icon"><UserRound :size="27" /></span>
        <p class="eyebrow">{{ t("gatewayLogin.verifiedByFnOS") }}</p>
        <h2>{{ t("gatewayLogin.title") }}</h2>
        <p class="gateway-login-panel__description">{{ t("gatewayLogin.description") }}</p>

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
        <p class="gateway-login-panel__footnote"><ShieldCheck :size="14" /> {{ t("gatewayLogin.noContentBeforeChoice") }}</p>
      </section>
    </section>

    <footer class="auth-footer">
      <span>{{ t("auth.footer.encrypted") }}</span><i></i><span>{{ t("auth.footer.isolated") }}</span><i></i><span>OpenMailX v{{ applicationVersion }}</span>
    </footer>
  </m.main>
</template>
