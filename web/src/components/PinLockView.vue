<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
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
import {
  logoutAccount,
  pinErrorMessage,
  resetPINWithPassword,
  state,
  unlockPIN,
} from "../workspace";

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

const accountName = computed(() => state.currentUser?.name || "本地账户");
const accountEmail = computed(() => state.currentUser?.email || "");
const timeoutLabel = computed(() => {
  const minutes = Math.round(state.pinTimeoutSeconds / 60);
  return minutes === 1 ? "1 分钟" : minutes === 30 ? "30 分钟" : `${minutes} 分钟`;
});
const retryLabel = computed(() => {
  const minutes = Math.floor(retryRemaining.value / 60);
  const seconds = String(retryRemaining.value % 60).padStart(2, "0");
  return minutes > 0 ? `${minutes}:${seconds}` : `${seconds} 秒`;
});
const retryBlocked = computed(() => retryRemaining.value > 0);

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
    formError.value = "PIN 必须是 4 至 8 位数字。";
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
  if (!password.value) {
    formError.value = "请输入当前本地账户的密码。";
    return;
  }
  if (!/^[0-9]{4,8}$/.test(newPIN.value)) {
    formError.value = "新 PIN 必须是 4 至 8 位数字。";
    return;
  }
  if (newPIN.value !== confirmPIN.value) {
    formError.value = "两次输入的新 PIN 不一致。";
    return;
  }
  working.value = true;
  try {
    await resetPINWithPassword(password.value, newPIN.value);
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
        <img class="brand__mark" src="/icon.svg" alt="" aria-hidden="true" />
        <span>OpenMailX</span>
      </div>
      <span class="pin-header__status"><ShieldCheck :size="14" /> 本机访问已暂停</span>
    </header>

    <section class="pin-stage" aria-labelledby="pin-title">
      <div class="pin-seal" aria-hidden="true">
        <span class="pin-seal__ring"></span>
        <span class="pin-seal__key"><LockKeyhole :size="29" /></span>
        <small>LOCAL</small>
      </div>

      <div class="pin-panel">
        <div class="pin-account">
          <span class="pin-account__avatar">{{ accountName.slice(0, 1).toUpperCase() }}</span>
          <div><strong>{{ accountName }}</strong><p>{{ accountEmail }}</p></div>
          <span class="pin-account__lock"><LockKeyhole :size="15" /> 已锁定</span>
        </div>

        <div class="pin-heading">
          <p class="eyebrow">{{ resetMode ? "RECOVER LOCAL ACCESS" : "PIN REQUIRED" }}</p>
          <h1 id="pin-title">{{ resetMode ? "用本地账户重设 PIN" : "工作区已锁定" }}</h1>
          <p v-if="resetMode">验证当前账户的登录密码后，设置一个新的 4 至 8 位数字 PIN。</p>
          <p v-else>输入 PIN 继续访问邮件。无操作超过 {{ timeoutLabel }}后会自动锁定。</p>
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
              placeholder="4 至 8 位数字"
              :disabled="working || retryBlocked"
              @input="pin = pin.replace(/\D/g, '').slice(0, 8)"
            />
            <button
              class="pin-input__reveal"
              type="button"
              :aria-label="revealPIN ? '隐藏 PIN' : '显示 PIN'"
              :title="revealPIN ? '隐藏 PIN' : '显示 PIN'"
              :aria-pressed="revealPIN"
              @click="revealPIN = !revealPIN"
            >
              <EyeOff v-if="revealPIN" :size="17" />
              <Eye v-else :size="17" />
            </button>
          </div>
          <div id="pin-help" class="pin-form__note">
            <span v-if="retryBlocked"><Clock3 :size="14" /> {{ retryLabel }}后可再次尝试</span>
            <span v-else><ShieldCheck :size="14" /> 无需直接输入本地账户密码</span>
          </div>
          <p v-if="formError" id="pin-error" class="pin-form__error" role="alert">{{ formError }}</p>
          <button class="pin-submit" type="submit" :disabled="working || retryBlocked">
            <LoaderCircle v-if="working" class="spinning" :size="18" />
            <LockKeyhole v-else :size="17" />
            <span>{{ working ? "正在验证" : "解锁工作区" }}</span>
            <ArrowRight :size="17" />
          </button>
          <button class="pin-link" type="button" :disabled="working" @click="showReset">
            忘记 PIN？使用本地账户重置
          </button>
        </form>

        <form v-else class="pin-form pin-form--reset" @submit.prevent="submitReset">
          <label for="local-password">当前账户密码</label>
          <div class="pin-input">
            <LockKeyhole :size="17" />
            <input
              id="local-password"
              v-model="password"
              type="password"
              autocomplete="current-password"
              placeholder="输入登录密码"
              :disabled="working"
            />
          </div>
          <div class="pin-form__pair">
            <label>
              <span>新 PIN</span>
              <input
                v-model="newPIN"
                type="password"
                inputmode="numeric"
                pattern="[0-9]*"
                maxlength="8"
                autocomplete="new-password"
                placeholder="4 至 8 位数字"
                :disabled="working"
                @input="newPIN = newPIN.replace(/\D/g, '').slice(0, 8)"
              />
            </label>
            <label>
              <span>确认新 PIN</span>
              <input
                v-model="confirmPIN"
                type="password"
                inputmode="numeric"
                pattern="[0-9]*"
                maxlength="8"
                autocomplete="new-password"
                placeholder="再次输入"
                :disabled="working"
                @input="confirmPIN = confirmPIN.replace(/\D/g, '').slice(0, 8)"
              />
            </label>
          </div>
          <p v-if="formError" class="pin-form__error" role="alert">{{ formError }}</p>
          <button class="pin-submit" type="submit" :disabled="working">
            <LoaderCircle v-if="working" class="spinning" :size="18" />
            <RotateCcw v-else :size="17" />
            <span>{{ working ? "正在重设" : "重设 PIN 并解锁" }}</span>
            <ArrowRight :size="17" />
          </button>
          <button class="pin-link" type="button" :disabled="working" @click="showUnlock">
            返回 PIN 解锁
          </button>
        </form>

        <footer class="pin-panel__footer">
          <span><LockKeyhole :size="13" /> 邮件内容仅在解锁后载入</span>
          <button type="button" :disabled="working" @click="logoutAccount"><UserRound :size="14" /> 使用其他账户</button>
        </footer>
      </div>
    </section>
  </main>
</template>
