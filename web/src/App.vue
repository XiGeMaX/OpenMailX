<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { Menu, RefreshCw, WifiOff } from "lucide-vue-next";
import AccountDialog from "./components/AccountDialog.vue";
import AppSidebar from "./components/AppSidebar.vue";
import AuthView from "./components/AuthView.vue";
import Onboarding from "./components/Onboarding.vue";
import PinLockView from "./components/PinLockView.vue";
import ToastStack from "./components/ToastStack.vue";
import MailView from "./components/MailView.vue";
import CalendarView from "./components/CalendarView.vue";
import ContactsView from "./components/ContactsView.vue";
import TasksView from "./components/TasksView.vue";
import SettingsView from "./components/SettingsView.vue";
import ComposeSheet from "./components/ComposeSheet.vue";
import LockableBrandMark from "./components/LockableBrandMark.vue";
import { expireSession, initializeWorkspace, logoutAccount, retryConnection, state } from "./workspace";
import type { Account, ComposeInitial, ViewMode } from "./types";

const { t } = useI18n();
const mode = ref<ViewMode>("mail");
const sidebarOpen = ref(false);
const accountDialog = ref(false);
const accountDialogAccount = ref<Account | null>(null);
const composeOpen = ref(false);
const composeReply = ref<ComposeInitial | null>(null);
const activeSection = ref<"main" | "settings">("main");
const showSettings = computed(() => activeSection.value === "settings");

function openCompose(payload: ComposeInitial | null = null): void {
  composeReply.value = payload;
  composeOpen.value = true;
}

function openSettings(): void {
  activeSection.value = "settings";
}

function openAccountDialog(account: Account | null = null): void {
  accountDialogAccount.value = account;
  accountDialog.value = true;
}

function closeAccountDialog(): void {
  accountDialog.value = false;
  accountDialogAccount.value = null;
}

function handleKeydown(event: KeyboardEvent): void {
  if (!state.currentUser || state.pinLocked) return;
  const target = event.target as HTMLElement | null;
  const typing = target?.matches("input, textarea, select, [contenteditable=true]") ?? false;
  if (event.key === "Escape" && sidebarOpen.value) sidebarOpen.value = false;
  if (typing) return;
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
    event.preventDefault();
    activeSection.value = "main";
    mode.value = "mail";
    window.dispatchEvent(new CustomEvent("openmailx-focus-search"));
  }
  if (!event.metaKey && !event.ctrlKey && !event.altKey && event.key.toLowerCase() === "c") {
    event.preventDefault();
    openCompose();
  }
}

async function handleLogout(): Promise<void> {
  sidebarOpen.value = false;
  await logoutAccount();
}

function handleSessionExpired(): void {
  expireSession();
}

watch(
  () => state.pinLocked,
  (locked) => {
    if (!locked) return;
    sidebarOpen.value = false;
    accountDialog.value = false;
    accountDialogAccount.value = null;
    composeOpen.value = false;
    composeReply.value = null;
    activeSection.value = "main";
  },
);

onMounted(() => {
  window.addEventListener("keydown", handleKeydown);
  window.addEventListener("openmailx-session-expired", handleSessionExpired);
  void initializeWorkspace();
});
onBeforeUnmount(() => {
  window.removeEventListener("keydown", handleKeydown);
  window.removeEventListener("openmailx-session-expired", handleSessionExpired);
});
</script>

<template>
  <div class="app-root" :class="{ 'is-booting': state.connecting }">
    <Transition name="screen-fade" mode="out-in">
      <div v-if="state.connecting && !state.ready" key="loading" class="boot-screen">
        <div class="boot-mark"><span class="brand__mark" aria-hidden="true"></span></div>
        <p>{{ t("app.openingWorkspace") }}</p>
      </div>
      <div v-else-if="state.bootError" key="error" class="boot-screen boot-screen--error">
        <span class="boot-error-icon"><WifiOff :size="24" /></span>
        <h1>{{ t("app.connectionTitle") }}</h1>
        <p>{{ state.bootError }}</p>
        <button class="button button--primary" type="button" @click="retryConnection">
          <RefreshCw :size="16" /> {{ t("app.reconnect") }}
        </button>
      </div>
      <AuthView v-else-if="!state.currentUser" key="auth" :setup-required="state.setupRequired" />
      <PinLockView v-else-if="state.pinLocked" key="pin-lock" />
      <Onboarding v-else-if="state.bootstrap.isEmpty" key="onboarding" @connect="openAccountDialog()" />
      <div v-else key="workspace" class="workspace-shell">
        <AppSidebar
          :mode="mode"
          :open="sidebarOpen"
          @update:mode="mode = $event; activeSection = 'main'"
          @compose="openCompose()"
          @settings="openSettings"
          @logout="handleLogout"
          @close="sidebarOpen = false"
        />
        <main class="workspace-main">
          <header class="mobile-header">
            <button class="icon-button mobile-header__menu" type="button" :aria-label="t('app.openNavigation')" @click="sidebarOpen = true">
              <Menu :size="20" />
            </button>
            <span class="brand brand--compact mobile-header__brand" aria-label="OpenMailX">
              <LockableBrandMark />
            </span>
            <span class="mobile-connection" :class="{ 'is-offline': !state.online }"></span>
          </header>
          <SettingsView
            v-if="showSettings"
            @back="activeSection = 'main'"
            @compose="openCompose()"
            @connect="openAccountDialog()"
            @manage="openAccountDialog"
          />
          <Transition v-else name="view-shift" mode="out-in">
            <MailView
              v-if="mode === 'mail'"
              key="mail"
              @compose="openCompose()"
              @reply="openCompose($event)"
            />
            <CalendarView v-else-if="mode === 'calendar'" key="calendar" />
            <ContactsView v-else-if="mode === 'contacts'" key="contacts" @compose="openCompose" />
            <TasksView v-else key="tasks" />
          </Transition>
        </main>
      </div>
    </Transition>

    <AccountDialog
      v-if="accountDialog"
      :account="accountDialogAccount"
      @close="closeAccountDialog"
    />
    <ComposeSheet
      v-if="composeOpen"
      :initial="composeReply"
      @close="composeOpen = false"
      @sent="composeOpen = false"
    />
    <ToastStack />
  </div>
</template>
