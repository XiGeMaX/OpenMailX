<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  Activity,
  ArchiveRestore,
  ArrowLeft,
  BellRing,
  Ban,
  Check,
  CheckCircle2,
  ChevronRight,
  CircleAlert,
  CircleHelp,
  CloudCog,
  Contrast,
  Copy,
  DatabaseBackup,
  Download,
  Eye,
  FileKey2,
  Globe2,
  HardDrive,
  History,
  KeyRound,
  Languages,
  LoaderCircle,
  Lock,
  LockKeyhole,
  Mail,
  MonitorCog,
  Moon,
  Palette,
  Plus,
  RefreshCw,
  RotateCcw,
  Send,
  ServerCog,
  ShieldAlert,
  ShieldCheck,
  Sun,
  Timer,
  Trash2,
  UserCheck,
  UserPlus,
  UsersRound,
  UserX,
  Unplug,
  WandSparkles,
} from "lucide-vue-next";
import GrantDialog from "./GrantDialog.vue";
import InviteDialog from "./InviteDialog.vue";
import TokenDialog from "./TokenDialog.vue";
import { api } from "../api";
import { locale, localeOptions, setLocale, type Locale } from "../i18n";
import { mailDeleteMode, setMailDeleteMode, type MailDeleteMode } from "../mailPreferences";
import {
  addToast,
  configurePIN,
  disconnectAccount,
  disablePIN,
  errorMessage,
  isRemoteMailProvider,
  lockPIN,
  pinErrorMessage,
  reloadSettings,
  retryOutboxItem,
  state,
  syncAccount,
} from "../workspace";
import { dateTime, fileSize, formatNumber, relativeTime, shortTime } from "../format";
import type { Account, AccountConnection, ApprovalRequest, Backup, Invitation, McpGrant, OutboxItem, ThemeMode, User } from "../types";

type SettingsSection = "accounts" | "people" | "access" | "security" | "backups" | "approvals" | "audit" | "appearance";
const { t } = useI18n();
const emit = defineEmits<{ back: []; compose: []; connect: []; manage: [account: Account] }>();
const section = ref<SettingsSection>("accounts");
const compactSettings = ref(false);
const mobileSectionExpanded = ref(false);
const grantDialog = ref(false);
const tokenDialog = ref(false);
const inviteDialog = ref(false);
const creatingBackup = ref(false);
const verifyingBackup = ref("");
const syncingAccountId = ref("");
const disconnectingAccountId = ref("");
const confirmDisconnectId = ref("");
const retryingOutboxId = ref("");
const currentPIN = ref("");
const newPIN = ref("");
const confirmNewPIN = ref("");
const pinTimeout = ref(state.pinTimeoutSeconds);
const savingPIN = ref(false);
const changingPIN = ref(false);
const pinFormError = ref("");
const theme = ref<ThemeMode>((localStorage.getItem("openmailx-theme") as ThemeMode) || "system");
const reducedMotion = ref(localStorage.getItem("openmailx-motion") === "reduced");
const reducedTransparency = ref(localStorage.getItem("openmailx-transparency") === "reduced");
const highContrast = ref(localStorage.getItem("openmailx-contrast") === "high");
let compactSettingsQuery: MediaQueryList | undefined;
const baseUrl = computed(() => api.baseUrl());
const pendingApprovals = computed(() => state.approvals.filter((item) => item.status === "pending"));
const activeGrants = computed(() => state.grants.filter((item) => item.status === "active"));
const pendingUsers = computed(() => state.users.filter((item) => item.status === "pending"));
const activeUsers = computed(() => state.users.filter((item) => item.status === "active"));
const activeInvitations = computed(() => state.invitations.filter((item) => item.status === "active"));
const activePinTimeoutLabel = computed(() => {
  const option = [1, 5, 15, 30].find((minutes) => minutes * 60 === state.pinTimeoutSeconds);
  return t("common.minutes", { count: option ?? Math.round(state.pinTimeoutSeconds / 60) });
});
const navItems = computed(() => [
  { id: "accounts" as SettingsSection, label: t("settings.nav.accounts"), note: t("settings.nav.accountsNote"), icon: Mail },
  ...(state.currentUser?.role === "admin"
    ? [{ id: "people" as SettingsSection, label: t("settings.nav.people"), note: t("settings.nav.peopleNote"), icon: UsersRound, badge: () => pendingUsers.value.length }]
    : []),
  { id: "access" as SettingsSection, label: t("settings.nav.access"), note: t("settings.nav.accessNote"), icon: ShieldCheck },
  { id: "security" as SettingsSection, label: t("settings.nav.security"), note: t("settings.nav.securityNote"), icon: Lock },
  ...(state.currentUser?.role === "admin"
    ? [{ id: "backups" as SettingsSection, label: t("settings.nav.backups"), note: t("settings.nav.backupsNote"), icon: DatabaseBackup }]
    : []),
  { id: "approvals" as SettingsSection, label: t("settings.nav.approvals"), note: t("settings.nav.approvalsNote"), icon: BellRing, badge: () => pendingApprovals.value.length },
  { id: "audit" as SettingsSection, label: t("settings.nav.audit"), note: t("settings.nav.auditNote"), icon: Activity },
  { id: "appearance" as SettingsSection, label: t("settings.nav.appearance"), note: t("settings.nav.appearanceNote"), icon: Palette },
]);

const sectionTitle = computed(() => navItems.value.find((item) => item.id === section.value)?.label ?? t("settings.title"));
const activeSectionIndex = computed(() =>
  Math.max(0, navItems.value.findIndex((item) => item.id === section.value)),
);
const accountByID = computed(() => new Map(state.accounts.map((account) => [account.id, account])));
const connectionByAccount = computed(
  () => new Map(state.connections.map((connection) => [connection.accountId, connection])),
);
const deleteModes = computed(() => [
  { id: "ask" as MailDeleteMode, label: t("settings.deleteModes.ask"), note: t("settings.deleteModes.askNote"), icon: CircleHelp },
  { id: "local" as MailDeleteMode, label: t("settings.deleteModes.local"), note: t("settings.deleteModes.localNote"), icon: HardDrive },
  { id: "server" as MailDeleteMode, label: t("settings.deleteModes.server"), note: t("settings.deleteModes.serverNote"), icon: ServerCog },
]);
const tierLabel = (tier: string) =>
  tier === "BASIC" ? t("tiers.basic") : tier === "ADVANCED" ? t("tiers.advanced") : t("tiers.complete");
const actionLabel = computed<Record<string, string>>(() => ({
  "mcp_grant.create": t("activity.actions.mcpGrantCreate"),
  "mcp_grant.revoke": t("activity.actions.mcpGrantRevoke"),
  "api_token.revoke": t("activity.actions.apiTokenRevoke"),
  "setting.update": t("activity.actions.settingUpdate"),
  "mail.send": t("activity.actions.mailSend"),
  "thread.update": t("activity.actions.threadUpdate"),
  "event.create": t("activity.actions.eventCreate"),
  "event.update": t("activity.actions.eventUpdate"),
  "event.delete": t("activity.actions.eventDelete"),
  "contact.create": t("activity.actions.contactCreate"),
  "contact.update": t("activity.actions.contactUpdate"),
  "contact.delete": t("activity.actions.contactDelete"),
  "task.create": t("activity.actions.taskCreate"),
  "task.update": t("activity.actions.taskUpdate"),
  "task.delete": t("activity.actions.taskDelete"),
  "backup.create": t("activity.actions.backupCreate"),
  "backup.verify": t("activity.actions.backupVerify"),
  "approval.request": t("activity.actions.approvalRequest"),
  "approval.approved": t("activity.actions.approvalApproved"),
  "approval.denied": t("activity.actions.approvalDenied"),
  "account.imap.create": t("activity.actions.imapCreate"),
  "account.imap.update": t("activity.actions.imapUpdate"),
  "account.imap.disconnect": t("activity.actions.imapDisconnect"),
  "account.oauth.start": t("activity.actions.oauthStart"),
  "account.oauth.create": t("activity.actions.oauthCreate"),
  "account.oauth.reconnect": t("activity.actions.oauthReconnect"),
  "account.sync.request": t("activity.actions.syncRequest"),
  "outbox.retry": t("activity.actions.outboxRetry"),
  "user.register": t("activity.actions.userRegister"),
  "user.approve": t("activity.actions.userApprove"),
  "user.reject": t("activity.actions.userReject"),
  "invitation.create": t("activity.actions.invitationCreate"),
  "invitation.revoke": t("activity.actions.invitationRevoke"),
  "pin.configure": t("activity.actions.pinConfigure"),
  "pin.change": t("activity.actions.pinChange"),
  "pin.disable": t("activity.actions.pinDisable"),
  "pin.lock": t("activity.actions.pinLock"),
  "pin.unlock": t("activity.actions.pinUnlock"),
  "pin.reset": t("activity.actions.pinReset"),
}));

function connectionFor(account: Account): AccountConnection | undefined {
  return connectionByAccount.value.get(account.id);
}

function syncLabel(account: Account): string {
  if (!isRemoteMailProvider(account.provider)) return t("settings.sync.local");
  const connection = connectionFor(account);
  if (!connection || !connection.enabled || connection.syncState === "disconnected") return t("settings.sync.disconnected");
  if (connection.syncState === "syncing" || account.status === "syncing") return t("settings.sync.syncing");
  if (connection.syncState === "error" || connection.lastSyncError) return t("settings.sync.error");
  if (connection.lastSyncAt) return t("settings.sync.synced");
  return t("settings.sync.waiting");
}

function syncTone(account: Account): string {
  if (!isRemoteMailProvider(account.provider)) return "local";
  const connection = connectionFor(account);
  if (!connection || !connection.enabled || connection.syncState === "disconnected") return "off";
  if (connection.syncState === "syncing" || account.status === "syncing") return "busy";
  if (connection.syncState === "error" || connection.lastSyncError) return "error";
  if (connection.lastSyncAt) return "ok";
  return "waiting";
}

function providerLabel(account: Account): string {
  if (account.provider === "gmail") return "Gmail · OAuth 2.0";
  if (account.provider === "microsoft") return "Microsoft 365 / Outlook · OAuth 2.0";
  if (account.provider === "imap") return "IMAP / SMTP";
  return t("settings.sync.local");
}

function securityLabel(value: string): string {
  return value === "starttls" ? "STARTTLS" : "TLS";
}

async function requestSync(account: Account): Promise<void> {
  syncingAccountId.value = account.id;
  await syncAccount(account.id);
  syncingAccountId.value = "";
}

async function confirmDisconnect(account: Account): Promise<void> {
  disconnectingAccountId.value = account.id;
  const disconnected = await disconnectAccount(account.id);
  disconnectingAccountId.value = "";
  if (disconnected) confirmDisconnectId.value = "";
}

function openAccountManager(account: Account): void {
  emit("manage", account);
}

function outboxStatusLabel(status: string): string {
  const labels: Record<string, string> = {
    queued: t("settings.outbox.status.queued"),
    sending: t("settings.outbox.status.sending"),
    retry: t("settings.outbox.status.retry"),
    failed: t("settings.outbox.status.failed"),
    unknown: t("settings.outbox.status.unknown"),
    sent: t("settings.outbox.status.sent"),
  };
  return labels[status] ?? status;
}

function outboxTone(status: string): string {
  if (status === "sent") return "ok";
  if (status === "failed" || status === "unknown") return "error";
  if (status === "queued" || status === "sending" || status === "retry") return "busy";
  return "waiting";
}

function canRetryOutbox(item: OutboxItem): boolean {
  return item.status === "failed" || item.status === "retry";
}

async function retryOutbox(item: OutboxItem): Promise<void> {
  retryingOutboxId.value = item.id;
  await retryOutboxItem(item.id);
  retryingOutboxId.value = "";
}

function applyAppearance(): void {
  if (theme.value === "system") delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = theme.value;
  if (reducedMotion.value) document.documentElement.dataset.motion = "reduced";
  else delete document.documentElement.dataset.motion;
  if (reducedTransparency.value) document.documentElement.dataset.transparency = "reduced";
  else delete document.documentElement.dataset.transparency;
  if (highContrast.value) document.documentElement.dataset.contrast = "high";
  else delete document.documentElement.dataset.contrast;
  localStorage.setItem("openmailx-theme", theme.value);
  localStorage.setItem("openmailx-motion", reducedMotion.value ? "reduced" : "full");
  localStorage.setItem("openmailx-transparency", reducedTransparency.value ? "reduced" : "full");
  localStorage.setItem("openmailx-contrast", highContrast.value ? "high" : "normal");
}

function selectSection(id: SettingsSection): void {
  if (!compactSettings.value) {
    section.value = id;
    return;
  }
  const collapseCurrent = section.value === id && mobileSectionExpanded.value;
  section.value = id;
  mobileSectionExpanded.value = !collapseCurrent;
}

function handleCompactSettingsChange(event: MediaQueryListEvent): void {
  compactSettings.value = event.matches;
  if (event.matches) mobileSectionExpanded.value = false;
}

watch([theme, reducedMotion, reducedTransparency, highContrast], applyAppearance);
watch(() => state.pinTimeoutSeconds, (value) => {
  pinTimeout.value = value;
});
onMounted(() => {
  applyAppearance();
  compactSettingsQuery = window.matchMedia("(max-width: 840px)");
  compactSettings.value = compactSettingsQuery.matches;
  compactSettingsQuery.addEventListener("change", handleCompactSettingsChange);
});
onBeforeUnmount(() => {
  compactSettingsQuery?.removeEventListener("change", handleCompactSettingsChange);
});

const pinTimeoutOptions = computed(() => [
  { value: 60, label: t("common.minutes", { count: 1 }) },
  { value: 300, label: t("common.minutes", { count: 5 }) },
  { value: 900, label: t("common.minutes", { count: 15 }) },
  { value: 1800, label: t("common.minutes", { count: 30 }) },
]);

async function savePIN(): Promise<void> {
  pinFormError.value = "";
  const current = currentPIN.value.trim();
  const next = newPIN.value.trim();
  const confirmation = confirmNewPIN.value.trim();
  if (state.pinConfigured && !current) {
    pinFormError.value = t("settings.security.validation.currentRequired");
    return;
  }
  if (state.pinConfigured && !next) {
    if (confirmation) pinFormError.value = t("settings.security.validation.confirmationIncomplete");
    if (pinFormError.value) return;
  } else {
    if (!/^[0-9]{4,8}$/.test(next)) {
      pinFormError.value = t("pin.validation.newPinFormat");
      return;
    }
    if (next !== confirmation) {
      pinFormError.value = t("pin.validation.pinMismatch");
      return;
    }
  }
  if (!pinTimeoutOptions.value.some((option) => option.value === pinTimeout.value)) {
    pinFormError.value = t("settings.security.validation.timeout");
    return;
  }
  const wasConfigured = state.pinConfigured;
  savingPIN.value = true;
  try {
    await configurePIN({
      pin: next || undefined,
      currentPin: state.pinConfigured ? current : undefined,
      timeoutSeconds: pinTimeout.value,
    });
    currentPIN.value = "";
    newPIN.value = "";
    confirmNewPIN.value = "";
    addToast(
      wasConfigured
        ? next
          ? t("settings.security.toast.updated")
          : t("settings.security.toast.timeoutSaved")
        : t("settings.security.toast.enabled"),
      "success",
    );
  } catch (error) {
    pinFormError.value = pinErrorMessage(error);
  } finally {
    savingPIN.value = false;
  }
}

async function turnOffPIN(): Promise<void> {
  pinFormError.value = "";
  const current = currentPIN.value.trim();
  if (!/^[0-9]{4,8}$/.test(current)) {
    pinFormError.value = t("settings.security.validation.currentToDisable");
    return;
  }
  changingPIN.value = true;
  try {
    await disablePIN(current);
    currentPIN.value = "";
    newPIN.value = "";
    confirmNewPIN.value = "";
    addToast(t("settings.security.toast.disabled"), "success");
  } catch (error) {
    pinFormError.value = pinErrorMessage(error);
  } finally {
    changingPIN.value = false;
  }
}

async function lockNow(): Promise<void> {
  if (!state.pinConfigured || changingPIN.value) return;
  changingPIN.value = true;
  try {
    await lockPIN();
  } catch (error) {
    pinFormError.value = pinErrorMessage(error);
    changingPIN.value = false;
  }
}

async function revokeGrant(grant: McpGrant): Promise<void> {
  try {
    await api.delete(`/api/v1/mcp-grants/${grant.id}`);
    await reloadSettings();
    addToast(t("settings.access.toast.grantRevoked", { name: grant.name }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function revokeToken(id: string): Promise<void> {
  try {
    await api.delete(`/api/v1/api-tokens/${id}`);
    await reloadSettings();
    addToast(t("settings.access.toast.tokenRevoked"), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function createBackup(): Promise<void> {
  creatingBackup.value = true;
  try {
    const backup = await api.post<Backup>("/api/v1/backups");
    await reloadSettings();
    addToast(t("settings.backups.toast.created", { filename: backup.filename }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    creatingBackup.value = false;
  }
}

async function verifyBackup(backup: Backup): Promise<void> {
  verifyingBackup.value = backup.filename;
  try {
    await api.post(`/api/v1/backups/${encodeURIComponent(backup.filename)}/verify`);
    addToast(t("settings.backups.toast.verified"), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    verifyingBackup.value = "";
  }
}

async function downloadBackup(backup: Backup): Promise<void> {
  try {
    await api.download(`/api/v1/backups/${encodeURIComponent(backup.filename)}/download`, backup.filename);
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function decideApproval(approval: ApprovalRequest, approve: boolean): Promise<void> {
  try {
    await api.post(`/api/v1/approvals/${approval.id}/decision`, { approve });
    await reloadSettings();
    addToast(approve ? t("settings.approvals.toast.approved") : t("settings.approvals.toast.denied"), approve ? "success" : "neutral");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function decideUser(user: User, approve: boolean): Promise<void> {
  try {
    await api.post(`/api/v1/users/${encodeURIComponent(user.id)}/${approve ? "approve" : "reject"}`);
    await reloadSettings();
    addToast(
      approve
        ? t("settings.people.toast.userApproved", { name: user.name })
        : t("settings.people.toast.userRejected", { name: user.name }),
      approve ? "success" : "neutral",
    );
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function revokeInvitation(invitation: Invitation): Promise<void> {
  try {
    await api.delete(`/api/v1/invitations/${encodeURIComponent(invitation.id)}`);
    await reloadSettings();
    addToast(t("settings.people.toast.invitationRevoked"), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function copyInvitationCode(invitation: Invitation): Promise<void> {
  try {
    await navigator.clipboard.writeText(invitation.code);
    addToast(t("settings.people.toast.invitationCopied", { code: invitation.code }), "success");
  } catch {
    addToast(t("invite.toast.clipboardUnavailable"), "danger");
  }
}

async function invitationCreated(): Promise<void> {
  await reloadSettings();
}

function invitationStatusLabel(status: Invitation["status"]): string {
  const labels: Record<Invitation["status"], string> = {
    active: t("settings.people.invitationStatus.active"),
    exhausted: t("settings.people.invitationStatus.exhausted"),
    expired: t("settings.people.invitationStatus.expired"),
    revoked: t("settings.people.invitationStatus.revoked"),
  };
  return labels[status];
}

async function copyEndpoint(path: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(`${baseUrl.value}${path}`);
    addToast(t("settings.access.toast.endpointCopied"), "success");
  } catch {
    addToast(t("settings.access.toast.clipboardUnavailable"), "danger");
  }
}

function changeLocale(value: Locale): void {
  setLocale(value);
}

const endpoints = computed(() => [
  ["POST", "/api/v1/accounts/imap", t("settings.endpoints.imap")],
  ["GET/POST/DELETE", "/api/v1/accounts/oauth/...", t("settings.endpoints.oauth")],
  ["PATCH/DELETE", "/api/v1/accounts/{id}/connection", t("settings.endpoints.connection")],
  ["POST", "/api/v1/accounts/{id}/sync", t("settings.endpoints.sync")],
  ["GET", "/api/v1/threads", t("settings.endpoints.threads")],
  ["GET/PATCH", "/api/v1/threads/{id}", t("settings.endpoints.thread")],
  ["POST", "/api/v1/drafts", t("settings.endpoints.drafts")],
  ["POST", "/api/v1/outbox", t("settings.endpoints.outbox")],
  ["POST", "/api/v1/outbox/{id}/retry", t("settings.endpoints.outboxRetry")],
  ["GET", "/api/v1/attachments/{id}/download", t("settings.endpoints.attachments")],
  ["GET/POST", "/api/v1/events", t("settings.endpoints.events")],
  ["GET/POST", "/api/v1/contacts", t("settings.endpoints.contacts")],
  ["GET/POST", "/api/v1/tasks", t("settings.endpoints.tasks")],
  ["GET/POST", "/api/v1/mcp-grants", t("settings.endpoints.grants")],
  ["GET/POST", "/api/v1/backups", t("settings.endpoints.backups")],
  ["GET", "/api/v1/events/stream", t("settings.endpoints.stream")],
]);
</script>

<template>
  <div class="settings-view">
    <header class="settings-header">
      <button class="button button--quiet button--compact" type="button" @click="emit('back')"><ArrowLeft class="directional-icon" :size="16" /> {{ t("settings.header.back") }}</button>
      <div><p class="eyebrow">{{ t("settings.header.eyebrow") }}</p><h1>{{ sectionTitle }}</h1></div>
      <span class="settings-local-badge"><LockKeyhole :size="14" /> {{ t("settings.header.localOnly") }}</span>
    </header>

    <div class="settings-layout">
      <aside class="settings-nav">
        <p class="eyebrow">{{ t("settings.title") }}</p>
        <button
          v-for="(item, index) in navItems"
          :key="item.id"
          type="button"
          :class="{ active: section === item.id, 'is-expanded': section === item.id && mobileSectionExpanded }"
          :style="compactSettings ? { order: index * 2 } : undefined"
          :aria-expanded="compactSettings ? section === item.id && mobileSectionExpanded : undefined"
          :aria-controls="compactSettings ? 'settings-panel-content' : undefined"
          @click="selectSection(item.id)"
        >
          <span class="settings-nav__icon"><component :is="item.icon" :size="18" /></span>
          <span><strong>{{ item.label }}</strong><small>{{ item.note }}</small></span>
          <span class="settings-nav__meta">
            <span v-if="item.badge?.()" class="settings-nav__badge">{{ item.badge?.() }}</span>
            <ChevronRight class="settings-nav__chevron directional-icon" :size="15" />
          </span>
        </button>
        <div class="settings-nav__foot">
          <ShieldCheck :size="18" /><p><strong>OpenMailX 0.2</strong><small>{{ t("settings.footer.local") }}</small></p>
        </div>
      </aside>

      <main
        id="settings-panel-content"
        class="settings-content"
        :class="{ 'is-mobile-collapsed': !mobileSectionExpanded }"
        :style="compactSettings ? { order: activeSectionIndex * 2 + 1 } : undefined"
      >
        <Transition name="settings-panel" mode="out-in">
          <div v-if="section === 'accounts'" key="accounts" class="settings-panel">
            <section class="settings-intro settings-intro--accounts">
              <div>
                <p class="eyebrow">{{ t("settings.accounts.eyebrow") }}</p>
                <h2>{{ t("settings.accounts.introTitle") }}</h2>
                <p>{{ t("settings.accounts.introBody") }}</p>
              </div>
              <button class="button button--primary" type="button" @click="emit('connect')">
                <Plus :size="17" /> {{ t("settings.accounts.connect") }}
              </button>
            </section>

            <div class="section-heading">
              <div>
                <h3>{{ t("settings.accounts.listTitle") }}</h3>
                <p>{{ t("settings.accounts.listSummary", { accounts: state.accounts.length, connections: state.connections.filter((item) => item.enabled).length }) }}</p>
              </div>
            </div>

            <div v-if="state.accounts.length" class="account-sync-list">
              <article
                v-for="account in state.accounts"
                :key="account.id"
                class="account-sync-row"
                :class="`account-sync-row--${syncTone(account)}`"
              >
                <header class="account-sync-row__header">
                  <span class="account-sync-row__avatar" :style="{ background: account.accent }">
                    {{ account.name.slice(0, 1).toUpperCase() }}
                  </span>
                  <div class="account-sync-row__identity">
                    <div>
                      <h3>{{ account.name }}</h3>
                      <span class="account-provider">{{ providerLabel(account) }}</span>
                    </div>
                    <p>{{ account.email }}</p>
                  </div>
                  <span class="sync-status" :class="`sync-status--${syncTone(account)}`">
                    <LoaderCircle
                      v-if="syncTone(account) === 'busy'"
                      :size="13"
                      class="spinning"
                    />
                    <CheckCircle2 v-else-if="syncTone(account) === 'ok' || syncTone(account) === 'local'" :size="13" />
                    <CircleAlert v-else :size="13" />
                    {{ syncLabel(account) }}
                  </span>
                  <div v-if="isRemoteMailProvider(account.provider)" class="account-sync-row__actions">
                    <button
                      v-if="connectionFor(account)?.enabled"
                      class="button button--quiet button--compact"
                      type="button"
                      :disabled="syncingAccountId === account.id || connectionFor(account)?.syncState === 'syncing'"
                      @click="requestSync(account)"
                    >
                      <LoaderCircle v-if="syncingAccountId === account.id" :size="14" class="spinning" />
                      <RefreshCw v-else :size="14" /> {{ t("settings.accounts.syncNow") }}
                    </button>
                    <button class="button button--soft button--compact" type="button" @click="openAccountManager(account)">
                      <RotateCcw v-if="connectionFor(account)?.enabled === false" :size="14" />
                      <ServerCog v-else :size="14" />
                      {{
                        connectionFor(account)?.enabled === false
                          ? account.provider === "imap"
                            ? t("settings.accounts.reconnect")
                            : t("settings.accounts.reauthorize")
                          : account.provider === "imap"
                            ? t("settings.accounts.editConnection")
                            : t("settings.accounts.reauthorize")
                      }}
                    </button>
                    <button
                      v-if="connectionFor(account)?.enabled"
                      class="button button--danger-quiet button--compact"
                      type="button"
                      @click="confirmDisconnectId = account.id"
                    >
                      <Unplug :size="14" /> {{ t("settings.accounts.disconnect") }}
                    </button>
                  </div>
                </header>

                <div v-if="connectionFor(account)" class="account-connection-grid">
                  <div>
                    <span>{{ t("settings.accounts.incomingServer") }}</span>
                    <code>{{ connectionFor(account)?.imapHost }}:{{ connectionFor(account)?.imapPort }}</code>
                    <small>{{ securityLabel(connectionFor(account)?.imapSecurity || "") }} · {{ connectionFor(account)?.imapUsername }}</small>
                  </div>
                  <div>
                    <span>{{ t("settings.accounts.outgoingServer") }}</span>
                    <code>{{ connectionFor(account)?.smtpHost }}:{{ connectionFor(account)?.smtpPort }}</code>
                    <small>{{ securityLabel(connectionFor(account)?.smtpSecurity || "") }} · {{ connectionFor(account)?.smtpUsername }}</small>
                  </div>
                  <div>
                    <span>{{ t("settings.accounts.syncCadence") }}</span>
                    <strong>
                      {{ connectionFor(account)?.lastSyncAt ? t("settings.accounts.lastSync", { time: relativeTime(connectionFor(account)?.lastSyncAt || "") }) : t("settings.accounts.noFirstSync") }}
                    </strong>
                    <small v-if="connectionFor(account)?.enabled">
                      {{ connectionFor(account)?.nextSyncAt ? t("settings.accounts.nextSync", { time: relativeTime(connectionFor(account)?.nextSyncAt || "") }) : t("settings.accounts.backgroundSync") }}
                    </small>
                    <small v-else>{{ t("settings.accounts.disconnectedNote") }}</small>
                  </div>
                </div>

                <div v-if="connectionFor(account)?.lastSyncError" class="account-sync-error" role="alert">
                  <CircleAlert :size="16" />
                  <div><strong>{{ t("settings.accounts.syncErrorTitle") }}</strong><p>{{ connectionFor(account)?.lastSyncError }}</p></div>
                </div>

                <p v-if="!isRemoteMailProvider(account.provider)" class="local-account-note">
                  <HardDrive :size="15" /> {{ t("settings.accounts.localNote") }}
                </p>

                <div v-if="confirmDisconnectId === account.id" class="disconnect-confirm" role="alert">
                  <span><Unplug :size="16" /></span>
                  <div>
                    <strong>{{ t("settings.accounts.disconnectTitle", { name: account.name }) }}</strong>
                    <p>{{ t("settings.accounts.disconnectBody") }}</p>
                  </div>
                  <button class="button button--ghost button--compact" type="button" @click="confirmDisconnectId = ''">{{ t("actions.cancel") }}</button>
                  <button
                    class="button button--danger-solid button--compact"
                    type="button"
                    :disabled="disconnectingAccountId === account.id"
                    @click="confirmDisconnect(account)"
                  >
                    <LoaderCircle v-if="disconnectingAccountId === account.id" :size="14" class="spinning" />
                    <Unplug v-else :size="14" /> {{ t("settings.accounts.confirmDisconnect") }}
                  </button>
                </div>
              </article>
            </div>

            <div v-else class="module-empty module-empty--bordered">
              <Mail :size="28" /><h3>{{ t("settings.accounts.emptyTitle") }}</h3>
              <p>{{ t("settings.accounts.emptyBody") }}</p>
              <button class="button button--primary" type="button" @click="emit('connect')"><Plus :size="16" /> {{ t("settings.accounts.connectFirst") }}</button>
            </div>

            <div class="appearance-section mail-delete-preference">
              <div class="mail-delete-preference__heading">
                <div>
                  <h3>{{ t("settings.accounts.deleteTitle") }}</h3>
                  <p>{{ t("settings.accounts.deleteBody") }}</p>
                </div>
              </div>
              <div class="mail-delete-mode-grid" role="radiogroup" :aria-label="t('settings.accounts.deleteAria')">
                <button
                  v-for="mode in deleteModes"
                  :key="mode.id"
                  type="button"
                  role="radio"
                  :aria-checked="mailDeleteMode === mode.id"
                  :class="{ active: mailDeleteMode === mode.id }"
                  @click="setMailDeleteMode(mode.id)"
                >
                  <span class="mail-delete-mode__icon"><component :is="mode.icon" :size="17" /></span>
                  <span>
                    <strong>{{ mode.label }}</strong>
                    <small>{{ mode.note }}</small>
                  </span>
                  <CheckCircle2 v-if="mailDeleteMode === mode.id" :size="17" />
                </button>
              </div>
            </div>

            <div class="section-heading section-heading--list">
              <div>
                <h3>{{ t("settings.outbox.title") }}</h3>
                <p>{{ t("settings.outbox.description") }}</p>
              </div>
            </div>
            <div v-if="state.outbox.length" class="outbox-list">
              <article v-for="item in state.outbox.slice(0, 8)" :key="item.id" class="outbox-row">
                <span class="outbox-row__icon" :class="`outbox-row__icon--${outboxTone(item.status)}`">
                  <LoaderCircle v-if="outboxTone(item.status) === 'busy'" :size="17" class="spinning" />
                  <CircleAlert v-else-if="outboxTone(item.status) === 'error'" :size="17" />
                  <Send v-else :size="17" />
                </span>
                <div class="outbox-row__main">
                  <div>
                    <strong>{{ item.subject || t("common.noSubject") }}</strong>
                    <span class="outbox-status" :class="`outbox-status--${outboxTone(item.status)}`">
                      {{ outboxStatusLabel(item.status) }}
                    </span>
                  </div>
                  <p>
                    {{ t("settings.outbox.recipients", { recipients: item.to.map((participant) => participant.name || participant.address).join(", ") || t("settings.outbox.noRecipient") }) }}
                    · {{ accountByID.get(item.accountId)?.name || t("settings.outbox.unknownAccount") }}
                  </p>
                  <small>
                    {{ t("settings.outbox.updated", { time: relativeTime(item.updatedAt || item.createdAt) }) }}
                    <template v-if="item.attempts"> · {{ t("settings.outbox.attempts", { count: item.attempts }) }}</template>
                    <template v-if="item.attachments?.length"> · {{ t("settings.outbox.attachments", { count: item.attachments.length }) }}</template>
                  </small>
                  <p v-if="item.error" class="outbox-row__error">{{ item.error }}</p>
                  <p v-if="item.status === 'unknown'" class="outbox-row__unknown">
                    {{ t("settings.outbox.unknownWarning") }}
                  </p>
                </div>
                <button
                  v-if="canRetryOutbox(item)"
                  class="button button--soft button--compact"
                  type="button"
                  :disabled="retryingOutboxId === item.id"
                  @click="retryOutbox(item)"
                >
                  <LoaderCircle v-if="retryingOutboxId === item.id" :size="14" class="spinning" />
                  <RotateCcw v-else :size="14" /> {{ t("actions.retry") }}
                </button>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <History :size="26" /><h3>{{ t("settings.outbox.emptyTitle") }}</h3>
              <p>{{ t("settings.outbox.emptyBody") }}</p>
            </div>
          </div>

          <div v-else-if="section === 'people'" key="people" class="settings-panel">
            <section class="settings-intro settings-intro--people">
              <div>
                <p class="eyebrow">{{ t("settings.people.eyebrow") }}</p>
                <h2>{{ t("settings.people.title") }}</h2>
                <p>{{ t("settings.people.description") }}</p>
              </div>
              <button class="button button--primary" type="button" @click="inviteDialog = true">
                <UserPlus :size="17" /> {{ t("settings.people.createInvitation") }}
              </button>
            </section>

            <div class="member-overview">
              <article><span><UsersRound :size="18" /></span><div><strong>{{ formatNumber(activeUsers.length) }}</strong><small>{{ t("settings.people.stats.active") }}</small></div></article>
              <article :class="{ 'is-attention': pendingUsers.length }"><span><UserCheck :size="18" /></span><div><strong>{{ formatNumber(pendingUsers.length) }}</strong><small>{{ t("settings.people.stats.pending") }}</small></div></article>
              <article><span><ShieldCheck :size="18" /></span><div><strong>{{ formatNumber(state.users.filter((user) => user.role === 'admin').length) }}</strong><small>{{ t("settings.people.stats.admins") }}</small></div></article>
              <article><span><KeyRound :size="18" /></span><div><strong>{{ formatNumber(activeInvitations.length) }}</strong><small>{{ t("settings.people.stats.invitations") }}</small></div></article>
            </div>

            <div class="section-heading section-heading--list">
              <div><h3>{{ t("settings.people.pendingTitle") }}</h3><p>{{ t("settings.people.pendingDescription") }}</p></div>
            </div>
            <div v-if="pendingUsers.length" class="member-list">
              <article v-for="user in pendingUsers" :key="user.id" class="member-row member-row--pending">
                <span class="member-avatar">{{ user.name.slice(0, 1).toUpperCase() }}</span>
                <div class="member-row__identity">
                  <div><strong>{{ user.name }}</strong><span class="member-badge member-badge--pending">{{ t("settings.people.pendingBadge") }}</span></div>
                  <p>{{ t("settings.people.registered", { username: user.username, time: dateTime(user.createdAt) }) }}</p>
                </div>
                <div class="member-row__actions">
                  <button class="button button--danger-quiet button--compact" type="button" @click="decideUser(user, false)"><UserX :size="15" /> {{ t("settings.people.reject") }}</button>
                  <button class="button button--primary button--compact" type="button" @click="decideUser(user, true)"><UserCheck :size="15" /> {{ t("settings.people.approve") }}</button>
                </div>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <UserCheck :size="27" /><h3>{{ t("settings.people.noPendingTitle") }}</h3><p>{{ t("settings.people.noPendingBody") }}</p>
            </div>

            <div class="section-heading section-heading--list">
              <div><h3>{{ t("settings.people.membersTitle") }}</h3><p>{{ t("settings.people.membersDescription", { count: activeUsers.length }) }}</p></div>
            </div>
            <div class="member-list">
              <article v-for="user in state.users.filter((item) => item.status !== 'pending')" :key="user.id" class="member-row">
                <span class="member-avatar" :class="{ 'member-avatar--admin': user.role === 'admin' }">{{ user.name.slice(0, 1).toUpperCase() }}</span>
                <div class="member-row__identity">
                  <div>
                    <strong>{{ user.name }}</strong>
                    <span v-if="user.id === state.currentUser?.id" class="member-badge member-badge--self">{{ t("settings.people.currentAccount") }}</span>
                    <span class="member-badge" :class="`member-badge--${user.role}`">{{ user.role === "admin" ? t("settings.people.admin") : t("settings.people.member") }}</span>
                    <span v-if="user.status === 'rejected'" class="member-badge member-badge--rejected">{{ t("settings.people.rejected") }}</span>
                  </div>
                  <p>{{ user.username }} · {{ user.lastLoginAt ? t("settings.people.lastLogin", { time: relativeTime(user.lastLoginAt) }) : t("settings.people.neverLoggedIn") }}</p>
                </div>
                <span class="member-status" :class="{ 'is-inactive': user.status !== 'active' }"><i></i>{{ user.status === "active" ? t("settings.people.active") : t("settings.people.inactive") }}</span>
              </article>
            </div>

            <div class="section-heading section-heading--list">
              <div><h3>{{ t("settings.people.invitationsTitle") }}</h3><p>{{ t("settings.people.invitationsDescription") }}</p></div>
              <button class="button button--soft button--compact" type="button" @click="inviteDialog = true"><UserPlus :size="15" /> {{ t("settings.people.newInvitation") }}</button>
            </div>
            <div v-if="state.invitations.length" class="invitation-list">
              <article v-for="invitation in state.invitations" :key="invitation.id" class="invitation-row" :class="{ 'is-inactive': invitation.status !== 'active' }">
                <span class="invitation-row__icon"><KeyRound :size="18" /></span>
                <div class="invitation-row__main">
                  <div>
                    <button class="invitation-code" type="button" :disabled="invitation.status !== 'active'" @click="copyInvitationCode(invitation)">
                      <code>{{ invitation.code }}</code><Copy :size="13" />
                    </button>
                    <span class="invitation-status" :class="`invitation-status--${invitation.status}`">{{ invitationStatusLabel(invitation.status) }}</span>
                  </div>
                  <p>{{ invitation.label || t("invite.emptyLabel") }} · {{ invitation.maxUses === 0 ? t("settings.people.invitationUnlimitedUse", { used: invitation.usedCount }) : t("settings.people.invitationUse", { used: invitation.usedCount, total: invitation.maxUses }) }} · {{ invitation.expiresAt ? t("settings.people.invitationExpires", { time: dateTime(invitation.expiresAt) }) : t("invite.neverExpires") }}</p>
                  <small>{{ t("settings.people.invitationCreated", { creator: invitation.creatorName, time: dateTime(invitation.createdAt) }) }}</small>
                </div>
                <button v-if="invitation.status === 'active'" class="button button--danger-quiet button--compact" type="button" @click="revokeInvitation(invitation)"><Ban :size="14" /> {{ t("actions.revoke") }}</button>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <KeyRound :size="27" /><h3>{{ t("settings.people.noInvitationsTitle") }}</h3><p>{{ t("settings.people.noInvitationsBody") }}</p>
              <button class="button button--soft" type="button" @click="inviteDialog = true"><UserPlus :size="16" /> {{ t("settings.people.createFirstInvitation") }}</button>
            </div>
          </div>

          <div v-else-if="section === 'access'" key="access" class="settings-panel">
            <section class="settings-intro settings-intro--security">
              <div><p class="eyebrow">{{ t("settings.access.eyebrow") }}</p><h2>{{ t("settings.access.title") }}</h2><p>{{ t("settings.access.description") }}</p></div>
              <div class="security-orbit" aria-hidden="true"><span><ShieldCheck :size="25" /></span><i></i><i></i><i></i></div>
            </section>

            <div class="section-heading">
              <div><h3>{{ t("settings.access.tiersTitle") }}</h3><p>{{ t("settings.access.tiersDescription") }}</p></div>
              <button class="button button--primary button--compact" type="button" @click="grantDialog = true"><Plus :size="16" /> {{ t("settings.access.createGrant") }}</button>
            </div>
            <div class="permission-showcase">
              <article class="permission-card permission-card--basic">
                <span class="permission-card__icon"><Eye :size="21" /></span><div><p>{{ t("settings.access.basic.label") }}</p><h3>{{ t("tiers.basic") }}</h3><strong>{{ t("settings.access.basic.summary") }}</strong></div>
                <ul><li><Check :size="14" /> {{ t("settings.access.basic.feature1") }}</li><li><Check :size="14" /> {{ t("settings.access.basic.feature2") }}</li><li><span></span> {{ t("settings.access.basic.feature3") }}</li></ul>
              </article>
              <article class="permission-card permission-card--advanced">
                <span class="permission-card__icon"><WandSparkles :size="21" /></span><div><p>{{ t("settings.access.advanced.label") }}</p><h3>{{ t("tiers.advanced") }}</h3><strong>{{ t("settings.access.advanced.summary") }}</strong></div>
                <ul><li><Check :size="14" /> {{ t("settings.access.advanced.feature1") }}</li><li><Check :size="14" /> {{ t("settings.access.advanced.feature2") }}</li><li><span></span> {{ t("settings.access.advanced.feature3") }}</li></ul>
              </article>
              <article class="permission-card permission-card--complete">
                <span class="permission-card__icon"><ShieldAlert :size="21" /></span><div><p>{{ t("settings.access.complete.label") }}</p><h3>{{ t("tiers.complete") }}</h3><strong>{{ t("settings.access.complete.summary") }}</strong></div>
                <ul><li><Check :size="14" /> {{ t("settings.access.complete.feature1") }}</li><li><Check :size="14" /> {{ t("settings.access.complete.feature2") }}</li><li><LockKeyhole :size="13" /> {{ t("settings.access.complete.feature3") }}</li></ul>
              </article>
            </div>

            <div class="section-heading section-heading--list">
              <div><h3>{{ t("settings.access.grantsTitle") }}</h3><p>{{ t("settings.access.activeGrants", { count: activeGrants.length }) }}</p></div>
            </div>
            <div v-if="activeGrants.length" class="grant-list">
              <article v-for="grant in activeGrants" :key="grant.id" class="grant-row">
                <span class="grant-row__icon" :class="`grant-row__icon--${grant.tier.toLowerCase()}`"><KeyRound :size="18" /></span>
                <div class="grant-row__main">
                  <div><strong>{{ grant.name }}</strong><span class="tier-badge" :class="`tier-badge--${grant.tier.toLowerCase()}`">{{ tierLabel(grant.tier) }}</span></div>
                  <p>{{ t("settings.access.grantMeta", { client: grant.client, prefix: grant.tokenPrefix, lastUsed: grant.lastUsedAt ? t("settings.access.lastUsed", { time: relativeTime(grant.lastUsedAt) }) : t("settings.access.neverUsed") }) }}</p>
                  <div class="grant-scope-pills">
                    <span v-for="accountId in grant.accountIds" :key="accountId"><i :style="{ background: accountByID.get(accountId)?.accent }"></i>{{ accountByID.get(accountId)?.name || accountId }}</span>
                    <span v-if="!grant.accountIds.length">{{ t("settings.access.noAccountScope") }}</span>
                    <span v-if="grant.backupChoice === 'created'" class="grant-backup-pill"><DatabaseBackup :size="12" /> {{ t("settings.access.backedUp") }}</span>
                  </div>
                </div>
                <button class="button button--danger-quiet button--compact" type="button" @click="revokeGrant(grant)">{{ t("settings.access.revokeNow") }}</button>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <KeyRound :size="27" /><h3>{{ t("settings.access.noGrantsTitle") }}</h3><p>{{ t("settings.access.noGrantsBody") }}</p>
              <button class="button button--soft" type="button" @click="grantDialog = true"><Plus :size="16" /> {{ t("settings.access.createFirstGrant") }}</button>
            </div>
            <div class="inline-notice inline-notice--soft"><ServerCog :size="18" /><p>{{ t("settings.access.transportNotice") }}</p></div>

            <div class="section-heading section-heading--list access-api-heading">
              <div>
                <h3>{{ t("settings.access.apiTitle") }}</h3>
                <p>{{ t("settings.access.apiDescription") }}</p>
              </div>
              <span class="api-version">v1</span>
            </div>
            <div class="api-base-card">
              <div><span>{{ t("settings.access.localBaseUrl") }}</span><code>{{ baseUrl }}/api/v1</code></div>
              <button class="button button--soft button--compact" type="button" @click="copyEndpoint('/api/v1')">{{ t("settings.access.copyAddress") }}</button>
              <a class="button button--quiet button--compact" :href="`${baseUrl}/openapi.yaml`" target="_blank" rel="noreferrer"><FileKey2 :size="15" /> {{ t("settings.access.openapi") }}</a>
            </div>
            <div class="section-heading section-heading--list"><div><h3>{{ t("settings.access.tokensTitle") }}</h3><p>{{ t("settings.access.tokensDescription") }}</p></div><button class="button button--primary button--compact" type="button" @click="tokenDialog = true"><Plus :size="16" /> {{ t("settings.access.generateToken") }}</button></div>
            <div v-if="state.apiTokens.filter((item) => item.status === 'active').length" class="token-list">
              <article v-for="token in state.apiTokens.filter((item) => item.status === 'active')" :key="token.id" class="token-row">
                <span><KeyRound :size="17" /></span><div><strong>{{ token.name }}</strong><p><code>{{ token.prefix }}…</code> · {{ t("settings.access.tokenScopes", { count: token.scopes.length }) }} · {{ token.lastUsedAt ? t("settings.access.lastUsed", { time: relativeTime(token.lastUsedAt) }) : t("settings.access.neverUsed") }}</p></div>
                <button class="icon-button icon-button--danger" type="button" :aria-label="t('settings.access.revokeToken')" @click="revokeToken(token.id)"><Trash2 :size="16" /></button>
              </article>
            </div>
            <div v-else class="token-empty"><KeyRound :size="22" /><p>{{ t("settings.access.noTokens") }}</p></div>
            <div class="section-heading section-heading--list"><div><h3>{{ t("settings.access.resourcesTitle") }}</h3><p>{{ t("settings.access.resourcesDescription") }}</p></div></div>
            <div class="endpoint-table">
              <button v-for="[method, path, description] in endpoints" :key="path + method" type="button" @click="copyEndpoint(path.replace(/\{.*?\}/g, 'id'))">
                <span class="method-badge">{{ method }}</span><code>{{ path }}</code><span>{{ description }}</span><ChevronRight class="directional-icon" :size="15" />
              </button>
            </div>
            <div class="api-contract-grid">
              <article><span>01</span><h3>{{ t("settings.access.contracts.cursorTitle") }}</h3><p>{{ t("settings.access.contracts.cursorBefore") }} <code>nextCursor</code>{{ t("settings.access.contracts.cursorAfter") }}</p></article>
              <article><span>02</span><h3>{{ t("settings.access.contracts.idempotencyTitle") }}</h3><p>{{ t("settings.access.contracts.idempotencyBefore") }} <code>Idempotency-Key</code>{{ t("settings.access.contracts.idempotencyAfter") }}</p></article>
              <article><span>03</span><h3>{{ t("settings.access.contracts.errorTitle") }}</h3><p><code>error.code</code>, <code>message</code>, <code>details</code> {{ t("settings.access.contracts.errorAfter") }}</p></article>
            </div>
          </div>

          <div v-else-if="section === 'security'" key="security" class="settings-panel">
            <section class="settings-intro settings-intro--pin">
              <div>
                <p class="eyebrow">{{ t("settings.security.eyebrow") }}</p>
                <h2>{{ t("settings.security.title") }}</h2>
                <p>{{ t("settings.security.description") }}</p>
              </div>
              <span class="pin-settings-state" :class="{ 'is-active': state.pinConfigured }">
                <LockKeyhole :size="19" />
                <span><small>{{ t("settings.security.currentStatus") }}</small><strong>{{ state.pinConfigured ? t("settings.security.enabledWithTimeout", { timeout: activePinTimeoutLabel }) : t("settings.security.notEnabled") }}</strong></span>
              </span>
            </section>

            <div class="pin-settings-layout">
              <section class="pin-settings-editor">
                <div class="section-heading">
                  <div>
                    <h3>{{ state.pinConfigured ? t("settings.security.editorTitleConfigured") : t("settings.security.editorTitleNew") }}</h3>
                    <p>{{ state.pinConfigured ? t("settings.security.editorDescriptionConfigured") : t("settings.security.editorDescriptionNew") }}</p>
                  </div>
                </div>

                <form class="pin-settings-form" @submit.prevent="savePIN">
                  <label v-if="state.pinConfigured">
                    <span>{{ t("settings.security.currentPin") }}</span>
                    <input
                      v-model="currentPIN"
                      type="password"
                      inputmode="numeric"
                      pattern="[0-9]*"
                      maxlength="8"
                      autocomplete="off"
                      :placeholder="t('settings.security.currentPinPlaceholder')"
                      :disabled="savingPIN || changingPIN"
                      @input="currentPIN = currentPIN.replace(/\D/g, '').slice(0, 8)"
                    />
                  </label>

                  <div class="pin-settings-form__pair">
                    <label>
                      <span>{{ state.pinConfigured ? t("settings.security.newPinOptional") : t("settings.security.pin") }}</span>
                      <input
                        v-model="newPIN"
                        type="password"
                        inputmode="numeric"
                        pattern="[0-9]*"
                        maxlength="8"
                        autocomplete="new-password"
                        :placeholder="t('pin.placeholders.pin')"
                        :disabled="savingPIN || changingPIN"
                        @input="newPIN = newPIN.replace(/\D/g, '').slice(0, 8)"
                      />
                    </label>
                    <label>
                      <span>{{ t("settings.security.confirmPin") }}</span>
                      <input
                        v-model="confirmNewPIN"
                        type="password"
                        inputmode="numeric"
                        pattern="[0-9]*"
                        maxlength="8"
                        autocomplete="new-password"
                        :placeholder="t('pin.placeholders.confirmPin')"
                        :disabled="savingPIN || changingPIN"
                        @input="confirmNewPIN = confirmNewPIN.replace(/\D/g, '').slice(0, 8)"
                      />
                    </label>
                  </div>

                  <fieldset class="pin-timeout-field">
                    <legend><Timer :size="14" /> {{ t("settings.security.lockAfterInactivity") }}</legend>
                    <div class="pin-timeout-options">
                      <button
                        v-for="option in pinTimeoutOptions"
                        :key="option.value"
                        type="button"
                        :class="{ active: pinTimeout === option.value }"
                        :aria-pressed="pinTimeout === option.value"
                        :disabled="savingPIN || changingPIN"
                        @click="pinTimeout = option.value"
                      >
                        {{ option.label }}
                      </button>
                    </div>
                  </fieldset>

                  <p v-if="pinFormError" class="pin-settings-form__error" role="alert">{{ pinFormError }}</p>
                  <div class="pin-settings-form__actions">
                    <button class="button button--primary" type="submit" :disabled="savingPIN || changingPIN">
                      <LoaderCircle v-if="savingPIN" class="spinning" :size="16" />
                      <Check v-else :size="16" />
                      {{ savingPIN ? t("common.saving") : state.pinConfigured ? t("settings.security.save") : t("settings.security.enable") }}
                    </button>
                    <button
                      v-if="state.pinConfigured"
                      class="button button--danger-quiet"
                      type="button"
                      :disabled="savingPIN || changingPIN"
                      @click="turnOffPIN"
                    >
                      <Trash2 :size="15" /> {{ t("settings.security.disable") }}
                    </button>
                  </div>
                </form>
              </section>

              <aside class="pin-quick-lock">
                <span class="pin-quick-lock__icon"><Lock :size="24" /></span>
                <p class="eyebrow">{{ t("settings.security.quick.eyebrow") }}</p>
                <h3>{{ t("settings.security.quick.title") }}</h3>
                <p>{{ t("settings.security.quick.description") }}</p>
                <button
                  class="button button--soft"
                  type="button"
                  :disabled="!state.pinConfigured || changingPIN"
                  @click="lockNow"
                >
                  <LoaderCircle v-if="changingPIN" class="spinning" :size="16" />
                  <LockKeyhole v-else :size="16" />
                  {{ state.pinConfigured ? t("settings.security.quick.lockNow") : t("settings.security.quick.configureFirst") }}
                </button>
                <div class="pin-quick-lock__note">
                  <ShieldCheck :size="15" />
                  <p>{{ t("settings.security.quick.note") }}</p>
                </div>
              </aside>
            </div>
          </div>

          <div v-else-if="section === 'backups'" key="backups" class="settings-panel">
            <section class="settings-intro settings-intro--backup">
              <div><p class="eyebrow">{{ t("settings.backups.eyebrow") }}</p><h2>{{ t("settings.backups.title") }}</h2><p>{{ t("settings.backups.description") }}</p></div>
              <button class="button button--primary" type="button" :disabled="creatingBackup" @click="createBackup"><DatabaseBackup :size="17" /> {{ creatingBackup ? t("settings.backups.creating") : t("settings.backups.create") }}</button>
            </section>
            <div v-if="!state.backups.length" class="backup-warning">
              <span><CircleAlert :size="20" /></span><div><strong>{{ t("settings.backups.emptyTitle") }}</strong><p>{{ t("settings.backups.emptyBody") }}</p></div>
            </div>
            <div v-if="state.backups.length" class="backup-grid">
              <article v-for="backup in state.backups" :key="backup.filename" class="backup-card">
                <header><span class="backup-card__icon"><DatabaseBackup :size="21" /></span><span class="verified-badge"><CheckCircle2 :size="13" /> {{ t("settings.backups.verified") }}</span></header>
                <h3>{{ backup.filename }}</h3>
                <p>{{ dateTime(backup.createdAt) }}</p>
                <dl><div><dt>{{ t("settings.backups.size") }}</dt><dd>{{ fileSize(backup.size) }}</dd></div><div><dt>{{ t("settings.backups.encryption") }}</dt><dd>SQLCipher</dd></div></dl>
                <code>SHA-256 {{ backup.checksum.slice(0, 16) }}…</code>
                <footer>
                  <button class="button button--ghost button--compact" type="button" :disabled="verifyingBackup === backup.filename" @click="verifyBackup(backup)"><RefreshCw :size="14" :class="{ spinning: verifyingBackup === backup.filename }" /> {{ t("settings.backups.verify") }}</button>
                  <button class="button button--soft button--compact" type="button" @click="downloadBackup(backup)"><Download :size="14" /> {{ t("settings.backups.download") }}</button>
                </footer>
              </article>
            </div>
            <div class="backup-facts">
              <article><LockKeyhole :size="19" /><div><strong>{{ t("settings.backups.facts.boundTitle") }}</strong><p>{{ t("settings.backups.facts.boundBody") }}</p></div></article>
              <article><ArchiveRestore :size="19" /><div><strong>{{ t("settings.backups.facts.consistentTitle") }}</strong><p>{{ t("settings.backups.facts.consistentBody") }}</p></div></article>
              <article><ShieldCheck :size="19" /><div><strong>{{ t("settings.backups.facts.integrityTitle") }}</strong><p>{{ t("settings.backups.facts.integrityBody") }}</p></div></article>
            </div>
          </div>

          <div v-else-if="section === 'approvals'" key="approvals" class="settings-panel">
            <section class="settings-intro settings-intro--approval">
              <div><p class="eyebrow">{{ t("settings.approvals.eyebrow") }}</p><h2>{{ t("settings.approvals.title") }}</h2><p>{{ t("settings.approvals.description") }}</p></div>
              <span class="approval-count"><strong>{{ formatNumber(pendingApprovals.length) }}</strong><small>{{ t("settings.approvals.pendingCount") }}</small></span>
            </section>
            <div v-if="pendingApprovals.length" class="approval-list">
              <article v-for="approval in pendingApprovals" :key="approval.id" class="approval-card">
                <header><span><BellRing :size="19" /></span><div><p>{{ approval.requester }} · {{ relativeTime(approval.requestedAt) }}</p><h3>{{ approval.title }}</h3></div></header>
                <p>{{ approval.description }}</p>
                <footer>
                  <span>{{ t("settings.approvals.validUntil", { time: shortTime(approval.expiresAt) }) }}</span>
                  <div><button class="button button--ghost button--compact" type="button" @click="decideApproval(approval, false)">{{ t("settings.approvals.deny") }}</button><button class="button button--primary button--compact" type="button" @click="decideApproval(approval, true)"><Check :size="15" /> {{ t("settings.approvals.allow") }}</button></div>
                </footer>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <ShieldCheck :size="28" /><h3>{{ t("settings.approvals.emptyTitle") }}</h3><p>{{ t("settings.approvals.emptyBody") }}</p>
            </div>
            <div class="section-heading section-heading--list"><div><h3>{{ t("settings.approvals.recentTitle") }}</h3><p>{{ t("settings.approvals.recentDescription") }}</p></div></div>
            <div class="approval-history">
              <article v-for="approval in state.approvals.filter((item) => item.status !== 'pending').slice(0, 8)" :key="approval.id">
                <span :class="`decision-icon decision-icon--${approval.status}`"><CheckCircle2 v-if="approval.status === 'approved' || approval.status === 'consumed'" :size="16" /><CircleAlert v-else :size="16" /></span>
                <div><strong>{{ approval.title }}</strong><p>{{ approval.requester }} · {{ approval.status === "approved" ? t("settings.approvals.status.approved") : approval.status === "consumed" ? t("settings.approvals.status.consumed") : approval.status === "denied" ? t("settings.approvals.status.denied") : t("settings.approvals.status.expired") }}</p></div>
                <time>{{ relativeTime(approval.decidedAt || approval.requestedAt) }}</time>
              </article>
            </div>
          </div>

          <div v-else-if="section === 'audit'" key="audit" class="settings-panel">
            <section class="settings-intro">
              <div><p class="eyebrow">{{ t("settings.audit.eyebrow") }}</p><h2>{{ t("settings.audit.title") }}</h2><p>{{ t("settings.audit.description") }}</p></div>
              <span class="audit-lock"><LockKeyhole :size="16" /> {{ t("settings.audit.localOnly") }}</span>
            </section>
            <div class="audit-list">
              <article v-for="event in state.audit" :key="event.id" class="audit-row">
                <span class="audit-row__dot"><Activity :size="15" /></span>
                <div><strong>{{ actionLabel[event.action] || event.action }}</strong><p>{{ event.actor }} · <code>{{ event.targetType }}/{{ event.targetId.slice(0, 14) }}</code></p></div>
                <span class="audit-outcome" :class="{ 'is-failed': event.outcome !== 'succeeded' }">{{ event.outcome === "succeeded" ? t("settings.audit.success") : t("settings.audit.failed") }}</span>
                <time>{{ relativeTime(event.createdAt) }}</time>
              </article>
              <div v-if="!state.audit.length" class="module-empty"><Activity :size="28" /><h3>{{ t("settings.audit.emptyTitle") }}</h3><p>{{ t("settings.audit.emptyBody") }}</p></div>
            </div>
          </div>

          <div v-else key="appearance" class="settings-panel">
            <section class="settings-intro">
              <div><p class="eyebrow">{{ t("settings.appearance.eyebrow") }}</p><h2>{{ t("settings.appearance.title") }}</h2><p>{{ t("settings.appearance.description") }}</p></div>
              <Palette :size="36" />
            </section>
            <div class="appearance-section">
              <h3>{{ t("settings.appearance.modeTitle") }}</h3>
              <div class="theme-grid">
                <button v-for="option in [{ id: 'light', label: t('settings.appearance.themes.light'), note: t('settings.appearance.themes.lightNote'), icon: Sun }, { id: 'dark', label: t('settings.appearance.themes.dark'), note: t('settings.appearance.themes.darkNote'), icon: Moon }, { id: 'system', label: t('settings.appearance.themes.system'), note: t('settings.appearance.themes.systemNote'), icon: MonitorCog }]" :key="option.id" type="button" :class="{ active: theme === option.id }" @click="theme = option.id as ThemeMode">
                  <span class="theme-preview" :class="`theme-preview--${option.id}`"><i></i><b></b><em></em></span>
                  <span><component :is="option.icon" :size="17" /><strong>{{ option.label }}</strong><small>{{ option.note }}</small></span>
                  <CheckCircle2 v-if="theme === option.id" :size="18" />
                </button>
              </div>
            </div>
            <div class="appearance-section">
              <h3>{{ t("settings.appearance.accessibilityTitle") }}</h3>
              <div class="setting-toggles">
                <label><span class="toggle-icon"><WandSparkles :size="18" /></span><span><strong>{{ t("settings.appearance.motionTitle") }}</strong><small>{{ t("settings.appearance.motionNote") }}</small></span><input v-model="reducedMotion" type="checkbox" /><i></i></label>
                <label><span class="toggle-icon"><CloudCog :size="18" /></span><span><strong>{{ t("settings.appearance.transparencyTitle") }}</strong><small>{{ t("settings.appearance.transparencyNote") }}</small></span><input v-model="reducedTransparency" type="checkbox" /><i></i></label>
                <label><span class="toggle-icon"><Contrast :size="18" /></span><span><strong>{{ t("settings.appearance.contrastTitle") }}</strong><small>{{ t("settings.appearance.contrastNote") }}</small></span><input v-model="highContrast" type="checkbox" /><i></i></label>
              </div>
            </div>
            <div class="appearance-section">
              <h3>{{ t("settings.appearance.languageTitle") }}</h3>
              <div class="language-picker">
                <button v-for="option in localeOptions" :key="option.code" type="button" :class="{ active: locale === option.code }" :lang="option.code" @click="changeLocale(option.code)">
                  <component :is="option.code === 'en-US' ? Globe2 : Languages" :size="17" />
                  <span><strong>{{ option.nativeName }}</strong><small>{{ option.englishName }}</small></span>
                  <Check v-if="locale === option.code" :size="16" />
                </button>
              </div>
            </div>
          </div>
        </Transition>
      </main>
    </div>

    <GrantDialog v-if="grantDialog" @close="grantDialog = false" />
    <TokenDialog v-if="tokenDialog" @close="tokenDialog = false" />
    <InviteDialog v-if="inviteDialog" @close="inviteDialog = false" @created="invitationCreated" />
  </div>
</template>
