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
import { usePinAsciiField, type PinAsciiFieldPhase } from "../usePinAsciiField";
import {
  logoutAccount,
  pinErrorMessage,
  resetPINWithPassword,
  resetPINThroughGateway,
  state,
  unlockPIN,
  unlockPINThroughGateway,
} from "../workspace";

const emit = defineEmits<{
  "verify-start": [];
  "verify-cancel": [];
  "unlock-transition": [];
}>();

const { t } = useI18n();
const screen = ref<HTMLElement | null>(null);
const asciiCanvas = ref<HTMLCanvasElement | null>(null);
const fieldPhase = ref<PinAsciiFieldPhase>("locking");
usePinAsciiField(asciiCanvas, screen, fieldPhase);

const pin = ref("");
const password = ref("");
const newPIN = ref("");
const confirmPIN = ref("");
const revealPIN = ref(false);
const resetMode = ref(false);
const working = ref(false);
const gatewayUnlocking = ref(false);
const formError = ref("");
const retryRemaining = ref(state.pinRetryAfterSeconds);
const pinInput = ref<HTMLInputElement | null>(null);
const passwordInput = ref<HTMLInputElement | null>(null);
const newPINInput = ref<HTMLInputElement | null>(null);
let retryTimer: number | undefined;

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
  void nextTick(() => {
    if (!resetMode.value) {
      pinInput.value?.focus();
      return;
    }
    if (gatewayPINResetAvailable.value) newPINInput.value?.focus();
    else passwordInput.value?.focus();
  });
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

function beginVerification(): void {
  working.value = true;
  fieldPhase.value = "verifying";
  emit("verify-start");
}

function finishVerification(): void {
  fieldPhase.value = "unlocking";
  emit("unlock-transition");
}

function cancelVerification(): void {
  fieldPhase.value = "idle";
  emit("verify-cancel");
}

async function submitUnlock(): Promise<void> {
  formError.value = "";
  if (!/^[0-9]{4,8}$/.test(pin.value)) {
    formError.value = t("pin.validation.pinFormat");
    focusPIN();
    return;
  }
  if (retryBlocked.value) return;
  beginVerification();
  try {
    await unlockPIN(pin.value);
    finishVerification();
  } catch (error) {
    formError.value = pinErrorMessage(error);
    pin.value = "";
    retryRemaining.value = state.pinRetryAfterSeconds;
    cancelVerification();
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
  beginVerification();
  try {
    if (gatewayPINResetAvailable.value) {
      await resetPINThroughGateway(newPIN.value);
    } else {
      await resetPINWithPassword(password.value, newPIN.value);
    }
    finishVerification();
  } catch (error) {
    formError.value = pinErrorMessage(error);
    password.value = "";
    cancelVerification();
  } finally {
    working.value = false;
  }
}

async function useGatewayUnlock(): Promise<void> {
  if (!gatewayPINResetAvailable.value || working.value) return;
  formError.value = "";
  gatewayUnlocking.value = true;
  beginVerification();
  try {
    await unlockPINThroughGateway();
    finishVerification();
  } catch (error) {
    formError.value = pinErrorMessage(error);
    cancelVerification();
  } finally {
    gatewayUnlocking.value = false;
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
  <main
    ref="screen"
    class="pin-screen"
    :class="{ 'is-verifying': working, 'is-reset': resetMode }"
    :aria-busy="working"
  >
    <canvas ref="asciiCanvas" class="pin-field" aria-hidden="true"></canvas>

    <header class="pin-header">
      <div class="brand brand--large">
        <span class="brand__mark" aria-hidden="true"></span>
        <span>OpenMailX</span>
      </div>
    </header>

    <section class="pin-stage" aria-labelledby="pin-title">
      <div class="pin-story">
        <div class="pin-story__eyebrow">
          <span>01</span>
          <i aria-hidden="true"></i>
          <span>{{ resetMode ? t("pin.eyebrowReset") : t("pin.eyebrowUnlock") }}</span>
        </div>

        <h1 id="pin-title">
          {{
            resetMode
              ? gatewayPINResetAvailable
                ? t("pin.gatewayHeadingReset")
                : t("pin.headingReset")
              : t("pin.headingUnlock")
          }}
        </h1>
      </div>

      <div class="pin-panel">
        <div class="pin-panel__head">
          <div class="pin-seal" aria-hidden="true"><LockKeyhole :size="22" /></div>
          <div class="pin-panel__legend">
            <span>PIN / {{ t("pin.local") }}</span>
            <strong>{{ resetMode ? t("pin.eyebrowReset") : t("pin.eyebrowUnlock") }}</strong>
          </div>
        </div>

        <Transition name="pin-form-flow" mode="out-in">
          <form v-if="!resetMode" key="unlock" class="pin-form" @submit.prevent="submitUnlock">
            <template v-if="gatewayPINResetAvailable">
              <div class="pin-form__note pin-form__note--gateway">
                <ShieldCheck :size="15" />
                <span>{{ t("pin.gatewayUnlockNotice") }}</span>
              </div>
              <button
                class="pin-submit"
                type="button"
                :disabled="working"
                @click="useGatewayUnlock"
              >
                <LoaderCircle v-if="gatewayUnlocking" class="spinning" :size="18" />
                <ShieldCheck v-else :size="17" />
                <span>
                  {{
                    gatewayUnlocking ? t("pin.gatewayUnlocking") : t("pin.gatewayUnlock")
                  }}
                </span>
                <ArrowRight class="directional-icon" :size="17" />
              </button>
              <div class="pin-form__divider" role="separator">
                <span>{{ t("pin.orUsePin") }}</span>
              </div>
            </template>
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
                :aria-invalid="formError ? 'true' : undefined"
                :aria-describedby="formError ? 'pin-error' : retryBlocked ? 'pin-help' : undefined"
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
            <div v-if="retryBlocked" id="pin-help" class="pin-form__note">
              <span>
                <Clock3 :size="14" />
                {{ t("pin.retryAfter", { time: retryLabel }) }}
              </span>
            </div>
            <p v-if="formError" id="pin-error" class="pin-form__error" role="alert">
              {{ formError }}
            </p>
            <button
              class="pin-submit"
              :class="{ 'pin-submit--quiet': gatewayPINResetAvailable }"
              type="submit"
              :disabled="working || retryBlocked"
            >
              <LoaderCircle
                v-if="working && !gatewayUnlocking"
                class="spinning"
                :size="18"
              />
              <LockKeyhole v-else :size="17" />
              <span>
                {{
                  working && !gatewayUnlocking
                    ? t("pin.verifying")
                    : t("pin.unlockWorkspace")
                }}
              </span>
              <ArrowRight class="directional-icon" :size="17" />
            </button>
            <button class="pin-link" type="button" :disabled="working" @click="showReset">
              {{ gatewayPINResetAvailable ? t("pin.gatewayForgotPin") : t("pin.forgotPin") }}
            </button>
          </form>

          <form v-else key="reset" class="pin-form pin-form--reset" @submit.prevent="submitReset">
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
                  ref="passwordInput"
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
                  ref="newPINInput"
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
        </Transition>

        <footer class="pin-panel__footer">
          <button type="button" :disabled="working" @click="logoutAccount">
            <UserRound :size="14" />
            {{ t("pin.useAnotherAccount") }}
          </button>
        </footer>
      </div>
    </section>
  </main>
</template>
