<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArrowRight,
  CheckCircle2,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  LogIn,
  ShieldCheck,
  UserPlus,
  UserRound,
  Users,
} from "lucide-vue-next";
import { m } from "motion-v";
import MotionTabSlider from "./MotionTabSlider.vue";
import { applicationVersion } from "../version";
import { errorMessage, loginAccount, registerAccount } from "../workspace";

const { t } = useI18n();
const props = defineProps<{ setupRequired: boolean }>();
const mode = ref<"login" | "register">(props.setupRequired ? "register" : "login");
const name = ref("");
const username = ref("");
const password = ref("");
const confirmPassword = ref("");
const inviteCode = ref("");
const working = ref(false);
const formError = ref("");
const awaitingApproval = ref(false);
const isRegister = computed(() => props.setupRequired || mode.value === "register");
const usernamePattern = /^[\p{L}\p{N}][\p{L}\p{N}._-]{1,31}$/u;

function chooseMode(next: "login" | "register"): void {
  mode.value = next;
  formError.value = "";
  awaitingApproval.value = false;
}

async function submit(): Promise<void> {
  formError.value = "";
  if (!username.value.trim() || !password.value) {
    formError.value = t("auth.validation.credentialsRequired");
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
  working.value = true;
  try {
    if (isRegister.value) {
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
</script>

<template>
  <m.main layout-scroll class="auth-screen">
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
        <h1 v-if="props.setupRequired">{{ t("auth.setup.headingLead") }}<br /><em>{{ t("auth.setup.headingAccent") }}</em></h1>
        <h1 v-else>{{ t("auth.login.headingLead") }}<br /><em>{{ t("auth.login.headingAccent") }}</em></h1>
        <p class="auth-story__lead">
          <template v-if="props.setupRequired">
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
        <div v-if="awaitingApproval" class="auth-pending">
          <span class="auth-pending__icon"><CheckCircle2 :size="28" /></span>
          <p class="eyebrow">{{ t("auth.pending.eyebrow") }}</p>
          <h2>{{ t("auth.pending.title") }}</h2>
          <p>{{ t("auth.pending.body") }}</p>
          <button class="button button--primary" type="button" @click="chooseMode('login')">
            {{ t("auth.pending.back") }}
          </button>
        </div>

        <template v-else>
          <div class="auth-panel__heading">
            <p class="eyebrow">{{ props.setupRequired ? t("auth.eyebrow.firstAdmin") : isRegister ? t("auth.eyebrow.join") : t("auth.eyebrow.welcome") }}</p>
            <h2>{{ props.setupRequired ? t("auth.heading.createAdmin") : isRegister ? t("auth.heading.register") : t("auth.heading.login") }}</h2>
            <p v-if="props.setupRequired">{{ t("auth.description.createAdmin") }}</p>
            <p v-else-if="isRegister">{{ t("auth.description.register") }}</p>
            <p v-else>{{ t("auth.description.login") }}</p>
          </div>

          <div v-if="!props.setupRequired" class="auth-tabs motion-choice" role="tablist" :aria-label="t('auth.tabs.label')">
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

          <form class="auth-form" novalidate @submit.prevent="submit">
            <label v-if="isRegister">
              <span>{{ t("auth.fields.displayName") }}</span>
              <input v-model="name" autocomplete="name" maxlength="120" :placeholder="t('auth.placeholders.displayName')" :disabled="working" />
            </label>
            <label>
              <span>{{ t("auth.fields.username") }}</span>
              <div class="auth-input"><UserRound :size="16" /><input v-model="username" type="text" autocomplete="username" autocapitalize="none" maxlength="32" :placeholder="t('auth.placeholders.username')" spellcheck="false" :disabled="working" /></div>
            </label>
            <label>
              <span>{{ t("auth.fields.password") }}</span>
              <div class="auth-input"><LockKeyhole :size="16" /><input v-model="password" type="password" minlength="6" maxlength="72" :autocomplete="isRegister ? 'new-password' : 'current-password'" :placeholder="t('auth.placeholders.password')" :disabled="working" /></div>
            </label>
            <label v-if="isRegister">
              <span>{{ t("auth.fields.confirmPassword") }}</span>
              <div class="auth-input"><LockKeyhole :size="16" /><input v-model="confirmPassword" type="password" maxlength="72" autocomplete="new-password" :placeholder="t('auth.placeholders.confirmPassword')" :disabled="working" /></div>
            </label>
            <label v-if="isRegister && !props.setupRequired">
              <span>{{ t("auth.fields.inviteCode") }} <small>{{ t("common.optional") }}</small></span>
              <div class="auth-input"><KeyRound :size="16" /><input v-model="inviteCode" autocomplete="off" autocapitalize="characters" placeholder="OMX-XXXX-XXXX" :disabled="working" /></div>
            </label>
            <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
            <button class="button button--primary auth-submit" type="submit" :disabled="working">
              <LoaderCircle v-if="working" :size="17" class="spinning" />
              <component :is="isRegister ? UserPlus : LogIn" v-else :size="17" />
              {{ working ? t("auth.submit.working") : props.setupRequired ? t("auth.submit.createAdmin") : isRegister ? t("auth.submit.register") : t("auth.submit.login") }}
              <ArrowRight v-if="!working" class="directional-icon" :size="16" />
            </button>
          </form>
        </template>
      </section>
    </section>

    <footer class="auth-footer">
      <span>{{ t("auth.footer.encrypted") }}</span><i></i><span>{{ t("auth.footer.isolated") }}</span><i></i><span>OpenMailX v{{ applicationVersion }}</span>
    </footer>
  </m.main>
</template>
