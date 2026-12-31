<script setup lang="ts">
import {
  computed,
  onBeforeUnmount,
  onMounted,
  ref,
  type ComponentPublicInstance,
} from "vue";
import { useI18n } from "vue-i18n";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  CheckCircle2,
  Copy,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  LogIn,
  ShieldCheck,
  UserPlus,
  UserRound,
  Users,
} from "lucide-vue-next";
import { AnimatePresence, m } from "motion-v";
import MotionTabSlider from "./MotionTabSlider.vue";
import { viewportPixelsToLayout } from "../appearance";
import { copyText } from "../api";
import {
  AUTH_FORM_HEIGHT_TRANSITION,
  AUTH_MODE_TRANSITION,
  AUTH_MODE_VARIANTS,
  motionPointFromViewport,
} from "../motion";
import { applicationVersion } from "../version";
import {
  activateRegistrationSession,
  errorMessage,
  loginAccount,
  registerAccount,
  resetPasswordWithRecovery,
} from "../workspace";
import type { AuthSession } from "../types";

type AuthMode = "login" | "register" | "recovery";

const { t } = useI18n();
const props = withDefaults(
  defineProps<{ setupRequired: boolean; loginOnly?: boolean; loginNotice?: string }>(),
  { loginOnly: false, loginNotice: "" },
);
const emit = defineEmits<{ back: [] }>();
const effectiveSetupRequired = computed(() => props.setupRequired && !props.loginOnly);
const authModes = computed<AuthMode[]>(() =>
  props.loginOnly ? ["login"] : ["login", "register"],
);
const mode = ref<AuthMode>(props.loginOnly ? "login" : props.setupRequired ? "register" : "login");
const name = ref("");
const username = ref("");
const password = ref("");
const confirmPassword = ref("");
const inviteCode = ref("");
const working = ref(false);
const formError = ref("");
const awaitingApproval = ref(false);
const awaitingReset = ref(false);
const pendingRegistrationSession = ref<AuthSession | null>(null);
const registrationRecoveryCode = ref("");
const recoveryCodeCopied = ref(false);
const recoveryCode = ref("");
const isRegister = computed(
  () => effectiveSetupRequired.value || (!props.loginOnly && mode.value === "register"),
);
const isRecovery = computed(
  () => !effectiveSetupRequired.value && !props.loginOnly && mode.value === "recovery",
);
const activeAuthMode = computed<AuthMode>(() =>
  isRecovery.value ? "recovery" : isRegister.value ? "register" : "login",
);
const modeDirection = ref(1);
const formStageHeight = ref<number | "auto">("auto");
const switchingForm = ref(false);
const usernamePattern = /^[\p{L}\p{N}][\p{L}\p{N}._-]{1,31}$/u;
let activeFormElement: HTMLElement | null = null;
let formResizeObserver: ResizeObserver | undefined;

function syncActiveFormHeight(element: HTMLElement): void {
  const height = Math.ceil(viewportPixelsToLayout(element.getBoundingClientRect().height));
  if (height > 0) formStageHeight.value = height;
}

function setActiveFormRef(value: Element | ComponentPublicInstance | null): void {
  const element =
    value instanceof HTMLElement
      ? value
      : value && "$el" in value && value.$el instanceof HTMLElement
        ? value.$el
        : null;
  activeFormElement = element;
  formResizeObserver?.disconnect();
  if (!element || !formResizeObserver) return;
  formResizeObserver.observe(element);
  syncActiveFormHeight(element);
}

function authHeadingMotion(target: AuthMode): Record<string, string | number> {
  if (target === activeAuthMode.value) return { opacity: 1, x: 0 };
  return { opacity: 0, x: target === "login" ? -18 : 18 };
}

function chooseMode(next: AuthMode): void {
  if (next === mode.value && !awaitingApproval.value && !awaitingReset.value) return;
  modeDirection.value = next === "login" ? -1 : 1;
  mode.value = next;
  formError.value = "";
  awaitingApproval.value = false;
  awaitingReset.value = false;
  if (next !== "recovery") recoveryCode.value = "";
  if (next !== "login") {
    password.value = "";
    confirmPassword.value = "";
  }
  switchingForm.value = true;
}

async function finishRegistration(): Promise<void> {
  if (!pendingRegistrationSession.value || working.value) return;
  working.value = true;
  formError.value = "";
  try {
    await activateRegistrationSession(pendingRegistrationSession.value);
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}

async function copyRegistrationRecoveryCode(): Promise<void> {
  try {
    await copyText(registrationRecoveryCode.value);
    recoveryCodeCopied.value = true;
  } catch (error) {
    formError.value = errorMessage(error);
  }
}

function handleFormStageAnimationComplete(): void {
  switchingForm.value = false;
}

async function submit(): Promise<void> {
  formError.value = "";
  if (!username.value.trim() || !password.value) {
    formError.value = t("auth.validation.credentialsRequired");
    return;
  }
  if (isRecovery.value && !recoveryCode.value.trim()) {
    formError.value = t("auth.validation.recoveryCodeRequired");
    return;
  }
  if (isRegister.value) {
    if (!name.value.trim()) {
      formError.value = t("auth.validation.displayNameRequired");
      return;
    }
    if (!usernamePattern.test(username.value.trim())) {
      formError.value = t("auth.validation.usernameInvalid");
      return;
    }
    if (Array.from(password.value).length < 6) {
      formError.value = t("auth.validation.passwordTooShort");
      return;
    }
    if (password.value !== confirmPassword.value) {
      formError.value = t("auth.validation.passwordMismatch");
      return;
    }
  }
  if (isRecovery.value) {
    if (Array.from(password.value).length < 6) {
      formError.value = t("auth.validation.passwordTooShort");
      return;
    }
    if (password.value !== confirmPassword.value) {
      formError.value = t("auth.validation.passwordMismatch");
      return;
    }
  }
  working.value = true;
  try {
    if (isRecovery.value) {
      await resetPasswordWithRecovery({
        username: username.value.trim(),
        recoveryCode: recoveryCode.value.trim(),
        newPassword: password.value,
      });
      awaitingReset.value = true;
      recoveryCode.value = "";
      password.value = "";
      confirmPassword.value = "";
    } else if (isRegister.value) {
      const result = await registerAccount({
        name: name.value.trim(),
        username: username.value.trim(),
        password: password.value,
        inviteCode: inviteCode.value.trim() || undefined,
      });
      if (result.requiresApproval) {
        awaitingApproval.value = true;
        password.value = "";
        confirmPassword.value = "";
      } else if (result.session && result.recoveryCode) {
        pendingRegistrationSession.value = result.session;
        registrationRecoveryCode.value = result.recoveryCode;
        recoveryCodeCopied.value = false;
        password.value = "";
        confirmPassword.value = "";
      } else if (result.session) {
        await activateRegistrationSession(result.session);
      }
    } else {
      await loginAccount({ username: username.value.trim(), password: password.value });
    }
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}

onMounted(() => {
  formResizeObserver = new ResizeObserver(() => {
    if (activeFormElement) syncActiveFormHeight(activeFormElement);
  });
  if (activeFormElement) {
    formResizeObserver.observe(activeFormElement);
    syncActiveFormHeight(activeFormElement);
  }
});

onBeforeUnmount(() => {
  formResizeObserver?.disconnect();
  formResizeObserver = undefined;
});
</script>

<template>
  <m.main layout-scroll class="auth-screen" :transformPagePoint="motionPointFromViewport">
    <div class="auth-screen__texture" aria-hidden="true"></div>
    <header class="auth-header">
      <a class="brand brand--large" href="#" aria-label="OpenMailX" @click.prevent>
        <span class="auth-brand-mark"><span class="brand__mark" aria-hidden="true"></span></span>
        <span>OpenMailX</span>
      </a>
      <span class="auth-header__badge"><LockKeyhole :size="14" /> {{ t("auth.badge") }}</span>
    </header>

    <section class="auth-layout">
      <div class="auth-story">
        <p class="eyebrow eyebrow--bright"><ShieldCheck :size="14" /> {{ t("auth.privateByDefault") }}</p>
        <h1 v-if="effectiveSetupRequired">{{ t("auth.setup.headingLead") }}<br /><em>{{ t("auth.setup.headingAccent") }}</em></h1>
        <h1 v-else>{{ t("auth.login.headingLead") }}<br /><em>{{ t("auth.login.headingAccent") }}</em></h1>
        <p class="auth-story__lead">
          <template v-if="effectiveSetupRequired">
            {{ t("auth.setup.lead") }}
          </template>
          <template v-else>
            {{ t("auth.login.lead") }}
          </template>
        </p>
        <div class="auth-points">
          <article>
            <span><Users :size="18" /></span>
            <div><strong>{{ t("auth.features.workspaceTitle") }}</strong><p>{{ t("auth.features.workspaceBody") }}</p></div>
          </article>
          <article>
            <span><UserPlus :size="18" /></span>
            <div><strong>{{ t("auth.features.joinTitle") }}</strong><p>{{ t("auth.features.joinBody") }}</p></div>
          </article>
          <article>
            <span><KeyRound :size="18" /></span>
            <div><strong>{{ t("auth.features.hashTitle") }}</strong><p>{{ t("auth.features.hashBody") }}</p></div>
          </article>
        </div>
      </div>

      <section class="auth-panel" :aria-label="t('auth.accountAccess')">
        <div v-if="registrationRecoveryCode" class="auth-recovery-ready">
          <span class="auth-recovery-ready__icon"><ShieldCheck :size="28" /></span>
          <p class="eyebrow">{{ t("auth.recoveryCode.eyebrow") }}</p>
          <h2>{{ t("auth.recoveryCode.title") }}</h2>
          <p>{{ t("auth.recoveryCode.body") }}</p>
          <div class="auth-recovery-code">
            <code>{{ registrationRecoveryCode }}</code>
            <button
              class="icon-button"
              type="button"
              :aria-label="recoveryCodeCopied ? t('auth.recoveryCode.copied') : t('auth.recoveryCode.copy')"
              :title="recoveryCodeCopied ? t('auth.recoveryCode.copied') : t('auth.recoveryCode.copy')"
              @click="copyRegistrationRecoveryCode"
            >
              <Check v-if="recoveryCodeCopied" :size="17" />
              <Copy v-else :size="17" />
            </button>
          </div>
          <p class="auth-recovery-ready__warning">
            <LockKeyhole :size="15" />
            {{ recoveryCodeCopied ? t("auth.recoveryCode.copied") : t("auth.recoveryCode.warning") }}
          </p>
          <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
          <button
            class="button button--primary"
            type="button"
            :disabled="working"
            @click="finishRegistration"
          >
            <LoaderCircle v-if="working" :size="17" class="spinning" />
            <ArrowRight v-else class="directional-icon" :size="17" />
            {{ working ? t("auth.submit.working") : t("auth.recoveryCode.continue") }}
          </button>
        </div>

        <div v-else-if="awaitingReset" class="auth-pending">
          <span class="auth-pending__icon"><CheckCircle2 :size="28" /></span>
          <p class="eyebrow">{{ t("auth.resetComplete.eyebrow") }}</p>
          <h2>{{ t("auth.resetComplete.title") }}</h2>
          <p>{{ t("auth.resetComplete.body") }}</p>
          <button class="button button--primary" type="button" @click="chooseMode('login')">
            {{ t("auth.resetComplete.back") }}
          </button>
        </div>

        <div v-else-if="awaitingApproval" class="auth-pending">
          <span class="auth-pending__icon"><CheckCircle2 :size="28" /></span>
          <p class="eyebrow">{{ t("auth.pending.eyebrow") }}</p>
          <h2>{{ t("auth.pending.title") }}</h2>
          <p>{{ t("auth.pending.body") }}</p>
          <button class="button button--primary" type="button" @click="chooseMode('login')">
            {{ t("auth.pending.back") }}
          </button>
        </div>

        <template v-else>
          <button
            v-if="props.loginOnly"
            class="auth-local-back"
            type="button"
            @click="emit('back')"
          >
            <ArrowLeft class="directional-icon" :size="14" />
            {{ t("gatewayLogin.backToChoice") }}
          </button>
          <div v-if="props.loginNotice" class="auth-context-notice">
            <KeyRound :size="17" />
            <p>{{ props.loginNotice }}</p>
          </div>
          <div v-if="effectiveSetupRequired" class="auth-panel__heading">
            <p class="eyebrow">{{ t("auth.eyebrow.firstAdmin") }}</p>
            <h2>{{ t("auth.heading.createAdmin") }}</h2>
            <p>{{ t("auth.description.createAdmin") }}</p>
          </div>
          <div v-else-if="isRecovery" class="auth-panel__heading">
            <p class="eyebrow">{{ t("auth.recovery.eyebrow") }}</p>
            <h2>{{ t("auth.recovery.title") }}</h2>
            <p>{{ t("auth.recovery.body") }}</p>
          </div>
          <div v-else class="auth-panel__headings">
            <m.div
              v-for="headingMode in authModes"
              :key="headingMode"
              class="auth-panel__heading"
              :transformPagePoint="motionPointFromViewport"
              :initial="false"
              :animate="authHeadingMotion(headingMode)"
              :transition="AUTH_MODE_TRANSITION"
              :aria-hidden="headingMode === activeAuthMode ? undefined : 'true'"
              :inert="headingMode === activeAuthMode ? undefined : true"
            >
              <p class="eyebrow">{{ headingMode === "register" ? t("auth.eyebrow.join") : t("auth.eyebrow.welcome") }}</p>
              <h2>{{ headingMode === "register" ? t("auth.heading.register") : t("auth.heading.login") }}</h2>
              <p>{{ headingMode === "register" ? t("auth.description.register") : t("auth.description.login") }}</p>
            </m.div>
          </div>

          <div v-if="!effectiveSetupRequired && !props.loginOnly" class="auth-tabs motion-choice" role="tablist" :aria-label="t('auth.tabs.label')">
            <button type="button" role="tab" :aria-selected="mode === 'login'" :class="{ active: mode === 'login' }" @click="chooseMode('login')">
              <LogIn :size="15" /> {{ t("auth.tabs.login") }}
              <MotionTabSlider
                :active="mode === 'login'"
                layout-id="auth-mode-slider"
                border-radius="var(--radius-sm)"
                variant="raised"
              />
            </button>
            <button type="button" role="tab" :aria-selected="mode === 'register'" :class="{ active: mode === 'register' }" @click="chooseMode('register')">
              <UserPlus :size="15" /> {{ t("auth.tabs.register") }}
              <MotionTabSlider
                :active="mode === 'register'"
                layout-id="auth-mode-slider"
                border-radius="var(--radius-sm)"
                variant="raised"
              />
            </button>
          </div>

          <m.div
            class="auth-form-stage"
            :class="{ 'is-form-switching': switchingForm }"
            :transformPagePoint="motionPointFromViewport"
            :initial="false"
            :animate="{ height: formStageHeight }"
            :transition="AUTH_FORM_HEIGHT_TRANSITION"
            :inert="switchingForm ? true : undefined"
            @animation-complete="handleFormStageAnimationComplete"
          >
            <AnimatePresence :initial="false" mode="popLayout" :custom="modeDirection">
              <m.form
                :key="activeAuthMode"
                :ref="setActiveFormRef"
                class="auth-form"
                :transformPagePoint="motionPointFromViewport"
                :custom="modeDirection"
                :variants="AUTH_MODE_VARIANTS"
                initial="enter"
                animate="center"
                exit="exit"
                :transition="AUTH_MODE_TRANSITION"
                novalidate
                @submit.prevent="submit"
              >
                <label v-if="isRegister">
                  <span>{{ t("auth.fields.displayName") }}</span>
                  <input v-model="name" autocomplete="name" maxlength="120" :placeholder="t('auth.placeholders.displayName')" :disabled="working" />
                </label>
                <label>
                  <span>{{ t("auth.fields.username") }}</span>
                  <div class="auth-input"><UserRound :size="16" /><input v-model="username" type="text" autocomplete="username" autocapitalize="none" maxlength="32" :placeholder="t('auth.placeholders.username')" spellcheck="false" :disabled="working" /></div>
                </label>
                <label>
                  <span>{{ isRecovery ? t("auth.fields.newPassword") : t("auth.fields.password") }}</span>
                  <div class="auth-input"><LockKeyhole :size="16" /><input v-model="password" type="password" minlength="6" maxlength="72" :autocomplete="isRegister || isRecovery ? 'new-password' : 'current-password'" :placeholder="t('auth.placeholders.password')" :disabled="working" /></div>
                </label>
                <button
                  v-if="!props.loginOnly && !isRegister && !isRecovery"
                  class="auth-forgot-link"
                  type="button"
                  @click="chooseMode('recovery')"
                >
                  {{ t("auth.forgotPassword") }}
                </button>
                <label v-if="isRecovery">
                  <span>{{ t("auth.fields.recoveryCode") }}</span>
                  <div class="auth-input"><KeyRound :size="16" /><input v-model="recoveryCode" type="text" autocomplete="one-time-code" autocapitalize="characters" maxlength="40" :placeholder="t('auth.placeholders.recoveryCode')" spellcheck="false" :disabled="working" /></div>
                </label>
                <label v-if="isRegister || isRecovery">
                  <span>{{ t("auth.fields.confirmPassword") }}</span>
                  <div class="auth-input"><LockKeyhole :size="16" /><input v-model="confirmPassword" type="password" maxlength="72" autocomplete="new-password" :placeholder="t('auth.placeholders.confirmPassword')" :disabled="working" /></div>
                </label>
                <label v-if="isRegister && !effectiveSetupRequired">
                  <span>{{ t("auth.fields.inviteCode") }} <small>{{ t("common.optional") }}</small></span>
                  <div class="auth-input"><KeyRound :size="16" /><input v-model="inviteCode" autocomplete="off" autocapitalize="characters" placeholder="OMX-XXXX-XXXX" :disabled="working" /></div>
                </label>
                <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
                <button class="button button--primary auth-submit" type="submit" :disabled="working">
                  <LoaderCircle v-if="working" :size="17" class="spinning" />
                  <component :is="isRecovery ? KeyRound : isRegister ? UserPlus : LogIn" v-else :size="17" />
                  {{ working ? t("auth.submit.working") : effectiveSetupRequired ? t("auth.submit.createAdmin") : isRecovery ? t("auth.submit.resetPassword") : isRegister ? t("auth.submit.register") : t("auth.submit.login") }}
                  <ArrowRight v-if="!working" class="directional-icon auth-submit__arrow" :size="16" />
                </button>
              </m.form>
            </AnimatePresence>
          </m.div>
        </template>
      </section>
    </section>

    <footer class="auth-footer">
      <span>{{ t("auth.footer.encrypted") }}</span><i></i><span>{{ t("auth.footer.isolated") }}</span><i></i><span>OpenMailX v{{ applicationVersion }}</span>
    </footer>
  </m.main>
</template>
