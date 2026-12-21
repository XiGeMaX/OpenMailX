<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArrowRight,
  Clock3,
  Eye,
  EyeOff,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  RotateCcw,
  ShieldCheck,
  UserRound,
} from "lucide-vue-next";
import { CAPABILITY_IDS, capabilityAvailable } from "../capabilities";
import {
  logoutAccount,
  pinErrorMessage,
  resetPINWithPassword,
  resetPINThroughGateway,
  state,
  unlockPIN,
} from "../workspace";

const { t } = useI18n();
const pin = ref("");
const password = ref("");
const newPIN = ref("");
const confirmPIN = ref("");
const revealPIN = ref(false);
const resetMode = ref(false);
const working = ref(false);
const formError = ref("");
const retryRemaining = ref(state.pinRetryAfterSeconds);
const pinInput = ref<HTMLInputElement | null>(null);
let retryTimer: number | undefined;

const accountName = computed(() => state.currentUser?.name || t("pin.localAccount"));
const accountUsername = computed(() => state.currentUser?.username || "");
const timeoutLabel = computed(() => {
  const minutes = Math.round(state.pinTimeoutSeconds / 60);
  return t("common.minutes", { count: minutes });
});
const retryLabel = computed(() => {
  const minutes = Math.floor(retryRemaining.value / 60);
  const seconds = String(retryRemaining.value % 60).padStart(2, "0");
  return minutes > 0 ? `${minutes}:${seconds}` : t("common.seconds", { count: Number(seconds) });
});
const retryBlocked = computed(() => retryRemaining.value > 0);
const gatewayPINResetAvailable = computed(
  () =>
    state.gatewayIdentitySession &&
    capabilityAvailable(state.gatewayCapabilities, CAPABILITY_IDS.gatewayPINReset),
);

function startRetryCountdown(): void {
  if (retryTimer !== undefined) window.clearInterval(retryTimer);
  retryTimer = undefined;
  retryRemaining.value = state.pinRetryAfterSeconds;
  if (retryRemaining.value <= 0) return;
  retryTimer = window.setInterval(() => {
    retryRemaining.value = Math.max(0, retryRemaining.value - 1);
    if (retryRemaining.value === 0) {
      window.clearInterval(retryTimer);
      retryTimer = undefined;
    }
  }, 1000);
}

function focusPIN(): void {
  void nextTick(() => pinInput.value?.focus());
}

function showReset(): void {
  resetMode.value = true;
  formError.value = "";
  pin.value = "";
  focusPIN();
}

function showUnlock(): void {
  resetMode.value = false;
  formError.value = "";
  password.value = "";
  newPIN.value = "";
  confirmPIN.value = "";
  focusPIN();
}

async function submitUnlock(): Promise<void> {
  formError.value = "";
  if (!/^[0-9]{4,8}$/.test(pin.value)) {
    formError.value = t("pin.validation.pinFormat");
    focusPIN();
    return;
  }
  if (retryBlocked.value) return;
  working.value = true;
  try {
    await unlockPIN(pin.value);
  } catch (error) {
    formError.value = pinErrorMessage(error);
    pin.value = "";
    retryRemaining.value = state.pinRetryAfterSeconds;
    focusPIN();
  } finally {
    working.value = false;
  }
}

async function submitReset(): Promise<void> {
  formError.value = "";
  if (!gatewayPINResetAvailable.value && !password.value) {
    formError.value = t("pin.validation.passwordRequired");
    return;
  }
  if (!/^[0-9]{4,8}$/.test(newPIN.value)) {
    formError.value = t("pin.validation.newPinFormat");
    return;
  }
  if (newPIN.value !== confirmPIN.value) {
    formError.value = t("pin.validation.pinMismatch");
    return;
  }
  working.value = true;
  try {
    if (gatewayPINResetAvailable.value) {
      await resetPINThroughGateway(newPIN.value);
    } else {
      await resetPINWithPassword(password.value, newPIN.value);
    }
  } catch (error) {
    formError.value = pinErrorMessage(error);
    password.value = "";
  } finally {
    working.value = false;
  }
}

watch(() => state.pinRetryAfterSeconds, startRetryCountdown);
onMounted(() => {
  startRetryCountdown();
  focusPIN();
});
onBeforeUnmount(() => {
  if (retryTimer !== undefined) window.clearInterval(retryTimer);
});
</script>

<template>
  <main class="pin-screen">
    <div class="pin-screen__index" aria-hidden="true">
      <span></span><span></span><span></span><span></span>
    </div>

    <header class="pin-header">
      <div class="brand brand--large">
        <span class="brand__mark" aria-hidden="true"></span>
        <span>OpenMailX</span>
      </div>
      <span class="pin-header__status"><ShieldCheck :size="14" /> {{ t("pin.accessPaused") }}</span>
    </header>

    <section class="pin-stage" aria-labelledby="pin-title">
      <div class="pin-seal" aria-hidden="true">
        <span class="pin-seal__ring"></span>
        <span class="pin-seal__key"><LockKeyhole :size="29" /></span>
        <small>{{ t("pin.local") }}</small>
      </div>

      <div class="pin-panel">
        <div class="pin-account">
          <span class="pin-account__avatar">{{ accountName.slice(0, 1).toUpperCase() }}</span>
          <div><strong>{{ accountName }}</strong><p>{{ accountUsername }}</p></div>
          <span class="pin-account__lock"><LockKeyhole :size="15" /> {{ t("pin.locked") }}</span>
        </div>

        <div class="pin-heading">
          <p class="eyebrow">{{ resetMode ? t("pin.eyebrowReset") : t("pin.eyebrowUnlock") }}</p>
          <h1 id="pin-title">
            {{
              resetMode
                ? gatewayPINResetAvailable
                  ? t("pin.gatewayHeadingReset")
                  : t("pin.headingReset")
                : t("pin.headingUnlock")
            }}
          </h1>
          <p v-if="resetMode">
            {{ gatewayPINResetAvailable ? t("pin.gatewayDescriptionReset") : t("pin.descriptionReset") }}
          </p>
          <p v-else>
            {{
              state.pinAutoLockEnabled
                ? t("pin.descriptionUnlock", { time: timeoutLabel })
                : t("pin.descriptionUnlockManual")
            }}
          </p>
        </div>

        <form v-if="!resetMode" class="pin-form" @submit.prevent="submitUnlock">
          <label for="workspace-pin">PIN</label>
          <div class="pin-input" :class="{ 'has-error': formError }">
            <KeyRound :size="18" />
            <input
              id="workspace-pin"
              ref="pinInput"
              v-model="pin"
              :type="revealPIN ? 'text' : 'password'"
              inputmode="numeric"
              pattern="[0-9]*"
              maxlength="8"
              autocomplete="off"
              aria-describedby="pin-help pin-error"
              :placeholder="t('pin.placeholders.pin')"
              :disabled="working || retryBlocked"
              @input="pin = pin.replace(/\D/g, '').slice(0, 8)"
            />
            <button
              class="pin-input__reveal"
              type="button"
              :aria-label="revealPIN ? t('pin.hidePin') : t('pin.showPin')"
              :title="revealPIN ? t('pin.hidePin') : t('pin.showPin')"
              :aria-pressed="revealPIN"
              @click="revealPIN = !revealPIN"
            >
              <EyeOff v-if="revealPIN" :size="17" />
              <Eye v-else :size="17" />
            </button>
          </div>
          <div id="pin-help" class="pin-form__note">
            <span v-if="retryBlocked"><Clock3 :size="14" /> {{ t("pin.retryAfter", { time: retryLabel }) }}</span>
            <span v-else><ShieldCheck :size="14" /> {{ t("pin.noAccountPassword") }}</span>
          </div>
          <p v-if="formError" id="pin-error" class="pin-form__error" role="alert">{{ formError }}</p>
          <button class="pin-submit" type="submit" :disabled="working || retryBlocked">
            <LoaderCircle v-if="working" class="spinning" :size="18" />
            <LockKeyhole v-else :size="17" />
            <span>{{ working ? t("pin.verifying") : t("pin.unlockWorkspace") }}</span>
            <ArrowRight class="directional-icon" :size="17" />
          </button>
          <button class="pin-link" type="button" :disabled="working" @click="showReset">
            {{ gatewayPINResetAvailable ? t("pin.gatewayForgotPin") : t("pin.forgotPin") }}
          </button>
        </form>

        <form v-else class="pin-form pin-form--reset" @submit.prevent="submitReset">
          <div v-if="gatewayPINResetAvailable" class="pin-form__note pin-form__note--gateway">
            <ShieldCheck :size="15" />
            <span>{{ t("pin.gatewayResetNotice") }}</span>
          </div>
          <template v-else>
            <label for="local-password">{{ t("pin.currentPassword") }}</label>
            <div class="pin-input">
              <LockKeyhole :size="17" />
              <input
                id="local-password"
                v-model="password"
                type="password"
                autocomplete="current-password"
                :placeholder="t('pin.placeholders.loginPassword')"
                :disabled="working"
              />
            </div>
          </template>
          <div class="pin-form__pair">
            <label>
              <span>{{ t("pin.newPin") }}</span>
              <input
                v-model="newPIN"
                type="password"
                inputmode="numeric"
                pattern="[0-9]*"
                maxlength="8"
                autocomplete="new-password"
                :placeholder="t('pin.placeholders.pin')"
                :disabled="working"
                @input="newPIN = newPIN.replace(/\D/g, '').slice(0, 8)"
              />
            </label>
            <label>
              <span>{{ t("pin.confirmNewPin") }}</span>
              <input
                v-model="confirmPIN"
                type="password"
                inputmode="numeric"
                pattern="[0-9]*"
                maxlength="8"
                autocomplete="new-password"
                :placeholder="t('pin.placeholders.confirmPin')"
                :disabled="working"
                @input="confirmPIN = confirmPIN.replace(/\D/g, '').slice(0, 8)"
              />
            </label>
          </div>
          <p v-if="formError" class="pin-form__error" role="alert">{{ formError }}</p>
          <button class="pin-submit" type="submit" :disabled="working">
            <LoaderCircle v-if="working" class="spinning" :size="18" />
            <RotateCcw v-else :size="17" />
            <span>{{ working ? t("pin.resetting") : t("pin.resetAndUnlock") }}</span>
            <ArrowRight class="directional-icon" :size="17" />
          </button>
          <button class="pin-link" type="button" :disabled="working" @click="showUnlock">
            {{ t("pin.backToUnlock") }}
          </button>
        </form>

        <footer class="pin-panel__footer">
          <span><LockKeyhole :size="13" /> {{ t("pin.footerPrivate") }}</span>
          <button type="button" :disabled="working" @click="logoutAccount"><UserRound :size="14" /> {{ t("pin.useAnotherAccount") }}</button>
        </footer>
      </div>
    </section>
  </main>
</template>
