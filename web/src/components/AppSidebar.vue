<script setup lang="ts">
import {
  Archive,
  CalendarDays,
  ChevronDown,
  ContactRound,
  FilePenLine,
  Inbox,
  ListTodo,
  LogOut,
  Mail,
  PenLine,
  Send,
  Settings,
  ShieldAlert,
  Trash2,
  UserRound,
  X,
} from "lucide-vue-next";
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { loadThreads, pendingApprovals, state } from "../workspace";
import type { ViewMode } from "../types";

const { t } = useI18n();
const props = defineProps<{ mode: ViewMode; open: boolean }>();
const emit = defineEmits<{
  "update:mode": [mode: ViewMode];
  compose: [];
  settings: [];
  logout: [];
  close: [];
}>();

const modes = computed(() => [
  { id: "mail" as ViewMode, label: t("nav.mail"), icon: Mail, count: () => state.bootstrap.unread },
  { id: "calendar" as ViewMode, label: t("nav.calendar"), icon: CalendarDays, count: () => 0 },
  { id: "contacts" as ViewMode, label: t("nav.contacts"), icon: ContactRound, count: () => 0 },
  { id: "tasks" as ViewMode, label: t("nav.tasks"), icon: ListTodo, count: () => state.bootstrap.openTasks },
]);

const folders = computed(() => [
  { role: "inbox", label: t("folders.inbox"), icon: Inbox },
  { role: "sent", label: t("folders.sent"), icon: Send },
  { role: "drafts", label: t("folders.drafts"), icon: FilePenLine },
  { role: "archive", label: t("folders.archive"), icon: Archive },
  { role: "trash", label: t("folders.trash"), icon: Trash2 },
]);

const selectedFolder = computed(() =>
  !state.mailScope.folderId && !state.mailScope.accountId ? state.mailScope.role || "inbox" : "",
);

function switchMode(mode: ViewMode): void {
  emit("update:mode", mode);
  emit("close");
}

async function chooseFolder(role: string, accountId = ""): Promise<void> {
  state.mailScope.accountId = accountId;
  state.mailScope.folderId = "";
  state.mailScope.role = role;
  state.mailScope.view = "";
  state.selectedThreadId = "";
  state.selectedThread = null;
  emit("update:mode", "mail");
  await loadThreads();
  emit("close");
}
</script>

<template>
  <aside class="sidebar" :class="{ 'is-open': props.open }" :aria-label="t('sidebar.mainNavigation')">
    <header class="sidebar__brand-row">
      <a class="brand" href="#" @click.prevent="switchMode('mail')">
        <span class="brand__mark" aria-hidden="true"></span>
        <span>OpenMailX</span>
      </a>
      <button class="icon-button sidebar__mobile-close" type="button" :aria-label="t('sidebar.closeNavigation')" @click="emit('close')">
        <X :size="18" />
      </button>
    </header>

    <button class="compose-button" type="button" @click="emit('compose'); emit('close')">
      <PenLine :size="17" :stroke-width="2.2" />
      <span>{{ t("actions.compose") }}</span>
      <kbd>C</kbd>
    </button>

    <nav class="sidebar__section" :aria-label="t('sidebar.applications')">
      <button
        v-for="item in modes"
        :key="item.id"
        class="nav-row"
        :class="{ 'is-active': props.mode === item.id }"
        type="button"
        @click="switchMode(item.id)"
      >
        <component :is="item.icon" :size="18" :stroke-width="props.mode === item.id ? 2.25 : 1.8" />
        <span>{{ item.label }}</span>
        <span v-if="item.count() > 0" class="nav-count">{{ item.count() > 99 ? "99+" : item.count() }}</span>
      </button>
    </nav>

    <div class="sidebar__heading">
      <span>{{ t("sidebar.mailbox") }}</span>
      <button class="icon-button icon-button--tiny" type="button" :aria-label="t('sidebar.collapseMail')"><ChevronDown :size="13" /></button>
    </div>
    <nav class="sidebar__section sidebar__section--folders" :aria-label="t('sidebar.mailFolders')">
      <button
        v-for="folder in folders"
        :key="folder.role"
        class="nav-row nav-row--folder"
        :class="{ 'is-active': props.mode === 'mail' && selectedFolder === folder.role }"
        type="button"
        @click="chooseFolder(folder.role)"
      >
        <component :is="folder.icon" :size="17" :stroke-width="1.8" />
        <span>{{ folder.label }}</span>
      </button>
    </nav>

    <div class="sidebar__heading sidebar__heading--accounts">
      <span>{{ t("sidebar.accounts") }}</span>
      <span class="sidebar__count">{{ state.accounts.length }}</span>
    </div>
    <nav class="sidebar__section sidebar__section--accounts" :aria-label="t('sidebar.mailAccounts')">
      <button
        v-for="account in state.accounts"
        :key="account.id"
        class="account-row"
        :class="{ 'is-active': props.mode === 'mail' && state.mailScope.accountId === account.id }"
        type="button"
        @click="chooseFolder('inbox', account.id)"
      >
        <span class="account-dot" :style="{ '--account-color': account.accent }">{{ account.name.slice(0, 1).toUpperCase() }}</span>
        <span class="account-row__copy">
          <strong>{{ account.name }}</strong>
          <small>{{ account.email }}</small>
        </span>
        <span
          v-if="account.status === 'disconnected' || account.status === 'needs-setup' || account.status === 'error'"
          class="status-dot status-dot--warn"
          :title="account.status === 'error' ? t('sidebar.syncProblem') : t('sidebar.accountDisconnected')"
        ></span>
      </button>
    </nav>

    <div class="sidebar__spacer"></div>

    <button
      v-if="pendingApprovals.length"
      class="approval-callout"
      type="button"
      @click="emit('settings'); emit('close')"
    >
      <span class="approval-callout__icon"><ShieldAlert :size="17" /></span>
      <span><strong>{{ t("sidebar.approvalsWaiting", { count: pendingApprovals.length }) }}</strong><small>{{ t("sidebar.approvalsSource") }}</small></span>
      <span class="approval-callout__pulse"></span>
    </button>

    <footer class="sidebar__footer">
      <div class="sidebar-account">
        <button class="profile-button" type="button" @click="emit('settings'); emit('close')">
          <span class="profile-avatar"><UserRound :size="17" /></span>
          <span class="profile-button__copy">
            <strong>{{ state.currentUser?.name || t("sidebar.localUser") }}</strong>
            <small><i class="online-dot" :class="{ 'is-offline': !state.online }"></i>{{ state.currentUser?.role === "admin" ? t("sidebar.admin") : state.currentUser?.username || t("sidebar.localServiceConnected") }}</small>
          </span>
          <Settings :size="17" />
        </button>
        <button class="icon-button sidebar-logout" type="button" :aria-label="t('sidebar.logout')" :title="t('sidebar.logout')" @click="emit('logout')">
          <LogOut :size="16" />
        </button>
      </div>
    </footer>
  </aside>
  <Transition name="scrim">
    <button v-if="props.open" class="sidebar-mobile-scrim" type="button" :aria-label="t('sidebar.closeNavigation')" @click="emit('close')"></button>
  </Transition>
</template>
