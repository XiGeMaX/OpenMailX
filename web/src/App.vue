<script setup lang="ts">
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { Menu, RefreshCw, WifiOff } from "lucide-vue-next";
import { LazyMotion, MotionConfig } from "motion-v";
import AsciiBackground from "./components/AsciiBackground.vue";
import AppSidebar from "./components/AppSidebar.vue";
import ToastStack from "./components/ToastStack.vue";
import MailView from "./components/MailView.vue";
import LockableBrandMark from "./components/LockableBrandMark.vue";
import {
  dismissOnboarding,
  expireSession,
  initializeWorkspace,
  logoutAccount,
  retryConnection,
  returnToGatewayLoginChoice,
  state,
} from "./workspace";
import { reducedMotion } from "./appearance";
import { hasOpenDialog } from "./dialogFocus";
import type { Account, ComposeInitial, ViewMode } from "./types";

const AccountDialog = defineAsyncComponent(() => import("./components/AccountDialog.vue"));
const AuthView = defineAsyncComponent(() => import("./components/AuthView.vue"));
const Onboarding = defineAsyncComponent(() => import("./components/Onboarding.vue"));
const PinLockView = defineAsyncComponent(() => import("./components/PinLockView.vue"));
const CalendarView = defineAsyncComponent(() => import("./components/CalendarView.vue"));
const ContactsView = defineAsyncComponent(() => import("./components/ContactsView.vue"));
const TasksView = defineAsyncComponent(() => import("./components/TasksView.vue"));
const SettingsView = defineAsyncComponent(() => import("./components/SettingsView.vue"));
const ComposeSheet = defineAsyncComponent(() => import("./components/ComposeSheet.vue"));
const DailyDigestModal = defineAsyncComponent(() => import("./components/DailyDigestModal.vue"));
const GatewayLoginView = defineAsyncComponent(
  () => import("./components/GatewayLoginView.vue"),
);

const { t } = useI18n();
const mode = ref<ViewMode>("mail");
const sidebarOpen = ref(false);
const accountDialog = ref(false);
const accountDialogAccount = ref<Account | null>(null);
const accountDialogProvider = ref<"gmail" | "microsoft" | "imap">();
const composeOpen = ref(false);
const composeReply = ref<ComposeInitial | null>(null);
const dailyDigestOpen = ref(false);
const activeSection = ref<"main" | "settings">("main");
const settingsSection = ref<"accounts" | "spam">("accounts");
const calendarInitialMode = ref<"month" | "week" | "agenda">("month");
const pinOverlayHeld = ref(false);
const showSettings = computed(() => activeSection.value === "settings");
const loadMotionFeatures = () => import("motion-v").then((features) => features.domMax);

function openCompose(payload: ComposeInitial | null = null): void {
  composeReply.value = payload;
  composeOpen.value = true;
}

function openSettings(section: "accounts" | "spam" = "accounts"): void {
  settingsSection.value = section;
  activeSection.value = "settings";
}

function selectMode(next: ViewMode): void {
  if (next === "calendar" && (mode.value !== "calendar" || activeSection.value === "settings")) {
    calendarInitialMode.value = "month";
  }
  mode.value = next;
  activeSection.value = "main";
}

function openCalendarAgenda(): void {
  calendarInitialMode.value = "agenda";
  mode.value = "calendar";
  activeSection.value = "main";
}

function openAccountDialog(
  account: Account | null = null,
  initialProvider?: "gmail" | "microsoft" | "imap",
): void {
  accountDialogAccount.value = account;
  accountDialogProvider.value = initialProvider;
  accountDialog.value = true;
}

function closeAccountDialog(): void {
  accountDialog.value = false;
  accountDialogAccount.value = null;
  accountDialogProvider.value = undefined;
}

function openDailyDigest(): void {
  dailyDigestOpen.value = true;
}

function handleKeydown(event: KeyboardEvent): void {
  if (!state.currentUser || state.pinLocked) return;
  if (event.defaultPrevented || event.repeat || hasOpenDialog()) return;
  const target = event.target instanceof Element ? event.target : null;
  const typing =
    target !== null &&
    (target.matches("input, textarea, select, [contenteditable=true]") ||
      target.closest("[contenteditable=true]") !== null);
  if (event.key === "Escape" && sidebarOpen.value) sidebarOpen.value = false;
  if (typing) return;
  if (
    (event.metaKey || event.ctrlKey) &&
    !event.altKey &&
    !event.shiftKey &&
    event.key.toLowerCase() === "k"
  ) {
    event.preventDefault();
    activeSection.value = "main";
    mode.value = "mail";
    window.dispatchEvent(new CustomEvent("openmailx-focus-search"));
  }
  if (
    !event.metaKey &&
    !event.ctrlKey &&
    !event.altKey &&
    !event.shiftKey &&
    event.key.toLowerCase() === "c"
  ) {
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

function holdPinOverlay(): void {
  pinOverlayHeld.value = true;
}

function cancelPinOverlay(): void {
  pinOverlayHeld.value = false;
}

function releasePinOverlay(): void {
  pinOverlayHeld.value = false;
}

watch(
  () => state.pinLocked,
  (locked) => {
    if (!locked) return;
    sidebarOpen.value = false;
    accountDialog.value = false;
    accountDialogAccount.value = null;
    accountDialogProvider.value = undefined;
    composeOpen.value = false;
    composeReply.value = null;
    dailyDigestOpen.value = false;
    activeSection.value = "main";
  },
);

watch(
  () => state.currentUser,
  (user) => {
    if (!user) pinOverlayHeld.value = false;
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
  <MotionConfig :reduced-motion="reducedMotion ? 'always' : 'user'">
    <LazyMotion :features="loadMotionFeatures" strict>
      <div class="app-root" :class="{ 'is-booting': state.connecting }">
        <AsciiBackground
          :enabled="
            Boolean(state.currentUser) &&
            !state.pinLocked &&
            !pinOverlayHeld &&
            (!state.bootstrap.isEmpty || state.onboardingDismissed)
          "
        />
        <Transition name="screen-fade" mode="out-in">
      <div
        v-if="state.connecting && !state.ready && !pinOverlayHeld"
        key="loading"
        class="boot-screen"
      >
        <div class="boot-mark"><span class="brand__mark" aria-hidden="true"></span></div>
        <p>{{ t("app.openingWorkspace") }}</p>
      </div>
      <div v-else-if="state.bootError" key="error" class="boot-screen boot-screen--error">
        <span class="boot-error-icon"><WifiOff :size="24" /></span>
        <h1>
          {{
            t(
              state.bootErrorCode === "PROFILE_LOCKED"
                ? "app.connectionLockedTitle"
                : "app.connectionTitle",
            )
          }}
        </h1>
        <p>{{ state.bootError }}</p>
        <button class="button button--primary" type="button" @click="retryConnection">
          <RefreshCw :size="16" /> {{ t("app.reconnect") }}
        </button>
      </div>
      <GatewayLoginView
        v-else-if="state.gatewayLoginRequired && !state.currentUser && !state.gatewayOtherLoginOpen"
        key="gateway-login"
      />
      <AuthView
        v-else-if="state.gatewayLoginRequired && !state.currentUser && state.gatewayOtherLoginOpen"
        key="gateway-other-login"
        :setup-required="false"
        login-only
        :login-notice="t('gatewayLogin.otherAccountNotice')"
        @back="returnToGatewayLoginChoice"
      />
      <AuthView v-else-if="!state.currentUser" key="auth" :setup-required="state.setupRequired" />
      <PinLockView
        v-else-if="state.pinLocked || pinOverlayHeld"
        key="pin-lock"
        @verify-start="holdPinOverlay"
        @verify-cancel="cancelPinOverlay"
        @unlock-transition="releasePinOverlay"
      />
      <Onboarding
        v-else-if="state.bootstrap.isEmpty && !state.onboardingDismissed"
        key="onboarding"
        @connect="openAccountDialog()"
        @skip="dismissOnboarding"
      />
      <div v-else key="workspace" class="workspace-shell">
        <AppSidebar
          :mode="mode"
          :open="sidebarOpen"
          @update:mode="selectMode"
          @compose="openCompose()"
          @daily-digest="openDailyDigest"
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
          </header>
          <SettingsView
            v-if="showSettings"
            :initial-section="settingsSection"
            @back="activeSection = 'main'"
            @compose="openCompose()"
            @connect="openAccountDialog(null, $event)"
            @manage="openAccountDialog"
          />
          <Transition v-else name="view-shift" mode="out-in">
            <MailView
              v-if="mode === 'mail'"
              key="mail"
              @compose="openCompose()"
              @reply="openCompose($event)"
              @settings="openSettings('spam')"
            />
            <CalendarView v-else-if="mode === 'calendar'" key="calendar" :initial-mode="calendarInitialMode" />
            <ContactsView v-else-if="mode === 'contacts'" key="contacts" @compose="openCompose" />
            <TasksView v-else key="tasks" @show-calendar="openCalendarAgenda" />
          </Transition>
        </main>
      </div>
    </Transition>

    <AccountDialog
      v-if="accountDialog"
      :account="accountDialogAccount"
      :initial-provider="accountDialogProvider"
      @close="closeAccountDialog"
    />
    <ComposeSheet
      v-if="composeOpen"
      :initial="composeReply"
      @close="composeOpen = false"
      @sent="composeOpen = false"
    />
    <DailyDigestModal v-if="dailyDigestOpen" @close="dailyDigestOpen = false" />
        <ToastStack />
      </div>
    </LazyMotion>
  </MotionConfig>
</template>
