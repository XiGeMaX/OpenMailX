<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { AnimatePresence, m } from "motion-v";
import {
  Accessibility,
  Activity,
  ArchiveRestore,
  ArrowLeft,
  BellRing,
  Ban,
  Bot,
  Braces,
  BrainCircuit,
  CalendarClock,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CircleAlert,
  CircleHelp,
  CloudCog,
  Contrast,
  Copy,
  DatabaseBackup,
  Download,
  Eye,
  EyeOff,
  FileText,
  FileKey2,
  Globe2,
  HardDrive,
  History,
  ImagePlus,
  Info,
  KeyRound,
  Languages,
  LoaderCircle,
  Lock,
  LockKeyhole,
  Mail,
  MonitorCog,
  Moon,
  Palette,
  Pencil,
  PenLine,
  Plus,
  RefreshCw,
  RotateCcw,
  Send,
  ServerCog,
  ShieldAlert,
  ShieldBan,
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
  X,
} from "lucide-vue-next";
import GrantDialog from "./GrantDialog.vue";
import AttachmentCollectionPanel from "./AttachmentCollectionPanel.vue";
import InvitationEditDialog from "./InvitationEditDialog.vue";
import InviteDialog from "./InviteDialog.vue";
import MailFilterSettings from "./MailFilterSettings.vue";
import MemberManagementDialog from "./MemberManagementDialog.vue";
import NotificationSettingsPanel from "./NotificationSettingsPanel.vue";
import PwaPreferences from "./PwaPreferences.vue";
import MotionTabSlider from "./MotionTabSlider.vue";
import TokenDialog from "./TokenDialog.vue";
import UiColorPicker from "./UiColorPicker.vue";
import UiSelect from "./UiSelect.vue";
import UserAvatar from "./UserAvatar.vue";
import {
  aiOutputLanguageOptions,
  aiProviderPresets,
  aiReasoningOptions,
} from "../ai";
import {
  api,
  changeGatewayPassword,
  copyText,
  getStandaloneTCPConfig,
  openOpenAPIReference,
  updateStandaloneTCPConfig,
} from "../api";
import { CAPABILITY_IDS, capabilityAvailable } from "../capabilities";
import {
  ACCENT_PRESETS,
  ACCEPTED_BACKGROUND_TYPES,
  BACKGROUND_BLUR_MAX,
  BACKGROUND_BLUR_STEP,
  INTERFACE_SCALE_DEFAULT,
  INTERFACE_SCALE_MAX,
  INTERFACE_SCALE_MIN,
  INTERFACE_SCALE_STEP,
  MATERIAL_OPACITY_DEFAULT,
  MATERIAL_OPACITY_MAX,
  MATERIAL_OPACITY_MIN,
  SETTINGS_CONTENT_MIN_WIDTH,
  SETTINGS_NAV_WIDTH_DEFAULT,
  SETTINGS_NAV_WIDTH_MAX,
  SETTINGS_NAV_WIDTH_MIN,
  accentColor,
  accentEnabled,
  applyAppearance,
  asciiBackgroundPreset,
  backgroundBlur,
  backgroundImageUrl,
  backgroundMode,
  backgroundName,
  backgroundOpacity,
  clearCustomBackground,
  highContrast,
  interfaceScale,
  mailPageGradient,
  materialOpacity,
  reducedMotion,
  reducedTransparency,
  settingsNavWidth,
  setCustomBackground,
  setAsciiBackgroundPreset,
  setBackgroundMode,
  setSettingsNavWidth,
  setThemeAccent,
  theme,
  viewportPixelsToLayout,
  type BackgroundMode,
} from "../appearance";
import { locale, localeOptions, setLocale, type Locale } from "../i18n";
import {
  ASCII_BACKGROUND_PRESETS,
  type AsciiBackgroundPreset,
} from "../asciiBackground";
import { logoLockEnabled } from "../lockPreferences";
import {
  DISCLOSURE_TRANSITION,
  PANEL_SWITCH_TRANSITION,
  SETTINGS_COLLAPSE_TRANSITION,
  SETTINGS_EXPAND_TRANSITION,
  SETTINGS_PANEL_VARIANTS,
  motionPointFromViewport,
} from "../motion";
import {
  testTranslationProvider,
  translationProviderPresets,
} from "../translation";
import { applicationVersion } from "../version";
import {
  addToast,
  cancelOutboxItem,
  configurePIN,
  disconnectAccount,
  disablePIN,
  errorMessage,
  getRecoveryCodeStatus,
  isRemoteMailProvider,
  lockPIN,
  MAIL_SYNC_INTERVAL_DEFAULT_MINUTES,
  MAIL_SYNC_INTERVAL_MAX_MINUTES,
  MAIL_SYNC_INTERVAL_MIN_MINUTES,
  MAIL_SYNC_MESSAGE_LIMIT_DEFAULT,
  MAIL_SYNC_MESSAGE_LIMIT_MAX,
  MAIL_SYNC_MESSAGE_LIMIT_MIN,
  pinErrorMessage,
  persistLogoLockEnabled,
  reloadSettings,
  restoreBackup,
  rotateRecoveryCode,
  retryOutboxItem,
  state,
  syncAccount,
  syncTranslationResultLanguageForLocale,
  updateAccountAccent,
  updateAccountSettings,
  updateMailContentPolicy,
  updateMailSignature,
} from "../workspace";
import { dateTime, fileSize, formatNumber, relativeTime, shortTime } from "../format";
import type {
  Account,
  AccountConnection,
  AIAssistantConfig,
  AIAssistantTestResult,
  ApprovalRequest,
  Backup,
  Invitation,
  MailContentPolicy,
  McpGrant,
  McpTier,
  OutboxItem,
  StandaloneTCPConfig,
  ThemeMode,
  TranslationConfig,
  TranslationConfigInput,
  TranslationTestResult,
  User,
} from "../types";

type SettingsSection = "accounts" | "notifications" | "spam" | "accessibility" | "people" | "access" | "security" | "backups" | "approvals" | "audit" | "appearance" | "about";
const { t } = useI18n();
const props = defineProps<{ initialSection?: SettingsSection }>();
const emit = defineEmits<{
  back: [];
  compose: [];
  connect: [provider?: "gmail" | "microsoft" | "imap"];
  manage: [account: Account];
}>();
const section = ref<SettingsSection>(props.initialSection ?? "accounts");
const compactSettingsMedia = "(max-width: 840px)";
let compactSettingsQuery: MediaQueryList | undefined =
  typeof window === "undefined" ? undefined : window.matchMedia(compactSettingsMedia);
const compactSettings = ref(compactSettingsQuery?.matches ?? false);
const mobileSectionExpanded = ref(false);
const pendingCompactSection = ref<SettingsSection | null>(null);
const panelDirection = ref(1);
const settingsLayoutWidth = ref(0);
const resizingSettingsNav = ref(false);
let settingsNavPointerId: number | null = null;
let settingsNavStartX = 0;
let settingsNavStartWidth = SETTINGS_NAV_WIDTH_DEFAULT;
let settingsLayoutResizeObserver: ResizeObserver | undefined;
const settingsDirectionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));
const settingsNavBounds = computed(() => {
  const available = Math.max(0, settingsLayoutWidth.value - SETTINGS_CONTENT_MIN_WIDTH);
  const minimum = Math.min(
    SETTINGS_NAV_WIDTH_MIN,
    Math.max(160, available),
  );
  const maximum = Math.max(
    minimum,
    Math.min(SETTINGS_NAV_WIDTH_MAX, available),
  );
  return { min: minimum, max: maximum };
});
const renderedSettingsNavWidth = computed(() =>
  Math.min(
    settingsNavBounds.value.max,
    Math.max(settingsNavBounds.value.min, settingsNavWidth.value),
  ),
);
const languageExpanded = ref(false);
const aiConfigExpanded = ref(false);
const translationConfigExpanded = ref(false);
const grantDialog = ref(false);
const selectedGrantTier = ref<McpTier>("BASIC");
const tokenDialog = ref(false);
const inviteDialog = ref(false);
const editingUser = ref<User | null>(null);
const memberDialogMode = ref<"profile" | "password">("profile");
const editingInvitation = ref<Invitation | null>(null);
const creatingBackup = ref(false);
const verifyingBackup = ref("");
const restoringBackup = ref("");
const confirmRestoreFilename = ref("");
const confirmDeleteFilename = ref("");
const deletingBackup = ref("");
const restoreChooserOpen = ref(false);
const restoreCandidateFilename = ref("");
const syncingAccountId = ref("");
const disconnectingAccountId = ref("");
const confirmDisconnectId = ref("");
const expandedAccountIds = ref<string[]>([]);
const accountSettingsDrafts = reactive<Record<string, AccountSettingsDraft>>({});
const accountSettingsErrors = reactive<Record<string, string>>({});
const savingAccountSettingsId = ref("");
const retryingOutboxId = ref("");
const cancelingOutboxId = ref("");
const signatureDraft = ref(state.mailSignature);
const savingSignature = ref(false);
const updatingContentPolicy = ref<MailContentPolicy | "">("");
const currentPIN = ref("");
const newPIN = ref("");
const confirmNewPIN = ref("");
const pinTimeout = ref(state.pinTimeoutSeconds);
const pinAutoLockEnabled = ref(state.pinAutoLockEnabled);
const savingPIN = ref(false);
const savingLogoLock = ref(false);
const changingPIN = ref(false);
const pinFormError = ref("");
const recoveryCodeConfigured = ref(false);
const recoveryCodeLoading = ref(false);
const recoveryPassword = ref("");
const rotatingRecoveryCode = ref(false);
const recoveryCodeResult = ref("");
const recoveryCodeCopied = ref(false);
const recoveryCodeError = ref("");
const gatewayPassword = ref("");
const gatewayPasswordConfirmation = ref("");
const savingGatewayPassword = ref(false);
const gatewayPasswordError = ref("");
const gatewayPasswordAvailable = computed(() =>
  capabilityAvailable(state.bootstrap.capabilities, CAPABILITY_IDS.gatewayPasswordChange),
);
const standaloneTCPConfig = ref<StandaloneTCPConfig | null>(null);
const standaloneTCPBindAddress = ref("");
const standaloneTCPPort = ref<string | number>("");
const standaloneTCPLoading = ref(false);
const standaloneTCPSaving = ref(false);
const standaloneTCPLoaded = ref(false);
const standaloneTCPError = ref("");
const standaloneTCPCapability = computed(() =>
  state.bootstrap.capabilities?.find((capability) => capability.id === CAPABILITY_IDS.standaloneTCP),
);
const standaloneTCPSupported = computed(() => standaloneTCPCapability.value?.supported === true);
const standaloneTCPAdministrator = computed(() => state.currentUser?.role === "admin");
const accessTransportAvailable = computed(
  () => !standaloneTCPSupported.value || standaloneTCPCapability.value?.available === true,
);
const backgroundBusy = ref(false);
const backgroundMessage = ref("");
const accountAccentDrafts = reactive<Record<string, string>>({});
const accountAccentTimers = new Map<string, number>();
const accountAccentSequences = new Map<string, number>();
const aiDraft = ref<AIAssistantConfig>(cloneAIAssistantConfig(state.aiAssistantConfig));
const aiAPIKey = ref("");
const clearAIKey = ref(false);
const showAIAPIKey = ref(false);
const savingAI = ref(false);
const testingAI = ref(false);
const aiTestResult = ref<AIAssistantTestResult | null>(null);
const aiFormError = ref("");
const translationDraft = ref<TranslationConfig>(cloneTranslationConfig(state.translationConfig));
const savingTranslation = ref(false);
const testingTranslation = ref(false);
const translationTestResult = ref<TranslationTestResult | null>(null);
const translationFormError = ref("");
const baseUrl = computed(() => api.baseUrl());
const standaloneTCPOrigin = computed(() => {
  const config = standaloneTCPConfig.value;
  if (!standaloneTCPSupported.value || !config?.available || !config.bindAddress || !config.servicePort) {
    return "";
  }
  const host = config.bindAddress.includes(":") ? `[${config.bindAddress}]` : config.bindAddress;
  return `http://${host}:${config.servicePort}`;
});
const accessEndpointBase = computed(() =>
  standaloneTCPSupported.value ? standaloneTCPOrigin.value : baseUrl.value,
);
const accessMCPEndpoint = computed(() =>
  accessEndpointBase.value ? `${accessEndpointBase.value}/mcp` : "",
);
const accessEndpointsReady = computed(
  () => accessTransportAvailable.value && Boolean(accessEndpointBase.value),
);
const standaloneTCPStatusReason = computed(() => {
  switch (standaloneTCPCapability.value?.reason) {
    case "config.invalid":
      return t("settings.access.standaloneTCP.reasons.invalid");
    case "network.bind_failed":
      return t("settings.access.standaloneTCP.reasons.bindFailed");
    case "runtime.stopped":
    case "runtime.unavailable":
      return t("settings.access.standaloneTCP.reasons.runtimeStopped");
    default:
      return t("settings.access.standaloneTCP.reasons.missing");
  }
});
const standaloneTCPUsesAllInterfaces = computed(() =>
  standaloneTCPConfig.value?.bindAddress === "0.0.0.0" ||
  standaloneTCPConfig.value?.bindAddress === "::",
);
const pendingApprovals = computed(() => state.approvals.filter((item) => item.status === "pending"));
const activeGrants = computed(() => state.grants.filter((item) => item.status === "active"));
const activeGrantCounts = computed<Record<McpTier, number>>(() => {
  const counts: Record<McpTier, number> = { BASIC: 0, ADVANCED: 0, COMPLETE: 0 };
  for (const grant of activeGrants.value) counts[grant.tier] += 1;
  return counts;
});
const selectedGrantTierGrants = computed(() =>
  activeGrants.value.filter((grant) => grant.tier === selectedGrantTier.value),
);
const pendingUsers = computed(() => state.users.filter((item) => item.status === "pending"));
const activeUsers = computed(() => state.users.filter((item) => item.status === "active"));
const activeInvitations = computed(() => state.invitations.filter((item) => item.status === "active"));
const aiEndpointChanged = computed(() => !sameAIEndpoint(aiDraft.value.baseUrl, state.aiAssistantConfig.baseUrl));
const aiStoredKeyAvailable = computed(
  () => aiDraft.value.apiKeyConfigured && !aiEndpointChanged.value,
);
const aiProviderNeedsKey = computed(() => {
  const preset = aiProviderPresets.find((item) => item.id === aiDraft.value.provider);
  return !preset?.local && !aiEndpointIsLocal(aiDraft.value.baseUrl);
});
const aiKeyAvailable = computed(
  () => aiStoredKeyAvailable.value || Boolean(aiAPIKey.value.trim()),
);
const aiConfigurationReady = computed(
  () =>
    aiEndpointIsValid(aiDraft.value.baseUrl) &&
    Boolean(aiDraft.value.model.trim()) &&
    (!aiProviderNeedsKey.value || aiKeyAvailable.value),
);
const aiConfigurationHint = computed(() => {
  if (!aiEndpointIsValid(aiDraft.value.baseUrl)) {
    return t("settings.ai.validation.baseUrl");
  }
  if (!aiDraft.value.model.trim()) {
    return t("settings.ai.validation.model");
  }
  if (aiProviderNeedsKey.value && !aiKeyAvailable.value) {
    return t("settings.ai.apiKeyNotStored");
  }
  return t("settings.ai.enable");
});
const aiAPIKeyPlaceholder = computed(() =>
  aiStoredKeyAvailable.value ? t("settings.ai.apiKeyKeep") : t("settings.ai.apiKeyPlaceholder"),
);
watch(
  aiConfigurationReady,
  (ready) => {
    if (ready || !aiDraft.value.enabled) return;
    aiDraft.value.enabled = false;
    resetAITestState();
  },
  { immediate: true },
);
const activePinTimeoutLabel = computed(() => {
  const option = [1, 5, 15, 30].find((minutes) => minutes * 60 === state.pinTimeoutSeconds);
  return t("common.minutes", { count: option ?? Math.round(state.pinTimeoutSeconds / 60) });
});
const activePinStatusLabel = computed(() =>
  state.pinAutoLockEnabled
    ? t("settings.security.enabledWithTimeout", { timeout: activePinTimeoutLabel.value })
    : t("settings.security.enabledManual"),
);
const activeLocaleOption = computed(
  () =>
    localeOptions.find((option) => option.code === locale.value) ??
    localeOptions[0],
);
const navItems = computed(() => [
  { id: "accounts" as SettingsSection, label: t("settings.nav.accounts"), note: t("settings.nav.accountsNote"), icon: Mail },
  { id: "notifications" as SettingsSection, label: t("settings.nav.notifications"), note: t("settings.nav.notificationsNote"), icon: BellRing },
  { id: "spam" as SettingsSection, label: t("settings.nav.spam"), note: t("settings.nav.spamNote"), icon: ShieldBan },
  { id: "accessibility" as SettingsSection, label: t("settings.nav.accessibility"), note: t("settings.nav.accessibilityNote"), icon: Accessibility },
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
  { id: "about" as SettingsSection, label: t("settings.nav.about"), note: t("settings.nav.aboutNote"), icon: Info },
]);

const sectionTitle = computed(() => navItems.value.find((item) => item.id === section.value)?.label ?? t("settings.title"));
const activeSectionIndex = computed(() =>
  Math.max(0, navItems.value.findIndex((item) => item.id === section.value)),
);
const settingsContentCollapsed = computed(
  () => compactSettings.value && !mobileSectionExpanded.value,
);
const settingsContentMotion = computed(() =>
  settingsContentCollapsed.value
    ? {
        height: 0,
        opacity: 0,
      }
    : {
        height: "auto",
        opacity: 1,
      },
);
const settingsContentStyle = computed<Record<string, string | number>>(() => {
  const style: Record<string, string | number> = {};
  if (!compactSettings.value) return style;
  style.order = activeSectionIndex.value * 2 + 1;
  style.pointerEvents = mobileSectionExpanded.value ? "auto" : "none";
  return style;
});
const settingsContentTransition = computed(() =>
  settingsContentCollapsed.value
    ? SETTINGS_COLLAPSE_TRANSITION
    : SETTINGS_EXPAND_TRANSITION,
);
const settingsPanelVariants = computed(() =>
  compactSettings.value
    ? {
        enter: { opacity: 1 },
        center: { opacity: 1 },
        exit: { opacity: 1 },
      }
    : SETTINGS_PANEL_VARIANTS,
);
const settingsPanelTransition = computed(() =>
  compactSettings.value ? { duration: 0 } : PANEL_SWITCH_TRANSITION,
);
const accountByID = computed(() => new Map(state.accounts.map((account) => [account.id, account])));
const connectionByAccount = computed(
  () => new Map(state.connections.map((connection) => [connection.accountId, connection])),
);
type DeleteBehavior = "ask" | "local" | "server";
interface AccountSettingsDraft {
  syncIntervalMinutes: string | number;
  syncMessageLimit: string | number;
  deleteBehavior: DeleteBehavior;
}
const deleteBehaviors = computed(() => [
  { id: "ask" as DeleteBehavior, label: t("settings.deleteModes.ask"), note: t("settings.deleteModes.askNote"), icon: CircleHelp },
  { id: "local" as DeleteBehavior, label: t("settings.deleteModes.local"), note: t("settings.deleteModes.localNote"), icon: HardDrive },
  { id: "server" as DeleteBehavior, label: t("settings.deleteModes.server"), note: t("settings.deleteModes.serverNote"), icon: ServerCog },
]);
const contentPolicies = computed(() => [
  {
    id: "allow_all" as MailContentPolicy,
    label: t("settings.security.content.modes.allowAll"),
    note: t("settings.security.content.modes.allowAllNote"),
    icon: Globe2,
  },
  {
    id: "limit_trackers" as MailContentPolicy,
    label: t("settings.security.content.modes.limitTrackers"),
    note: t("settings.security.content.modes.limitTrackersNote"),
    icon: ShieldCheck,
  },
  {
    id: "block_remote" as MailContentPolicy,
    label: t("settings.security.content.modes.blockRemote"),
    note: t("settings.security.content.modes.blockRemoteNote"),
    icon: ShieldBan,
  },
]);
const accentPresets = computed(() => [
  ...ACCENT_PRESETS.map((preset) => ({
    color: preset.color,
    swatch: preset.swatch,
    label: t(preset.labelKey),
  })),
]);
const aiProviderOptions = computed(() =>
  aiProviderPresets.map((preset) => ({
    value: preset.id,
    label: preset.label,
  })),
);
const translationProviderOptions = computed(() =>
  translationProviderPresets.map((preset) => ({
    value: preset.id,
    label: t(preset.key),
    description: t(preset.detailKey),
  })),
);
const translationLanguageOptions = computed(() =>
  aiOutputLanguageOptions.map((option) => ({
    value: option.id,
    label: t(option.key),
  })),
);
const activeTranslationProvider = computed(() =>
  translationProviderPresets.find((preset) => preset.id === translationDraft.value.provider),
);
const customAccentActive = computed(
  () =>
    accentEnabled.value &&
    !accentPresets.value.some((preset) => preset.color?.toLowerCase() === accentColor.value),
);
const backgroundOpacityLabel = computed(() => `${Math.round(backgroundOpacity.value)}%`);
const materialOpacityLabel = computed(() =>
  `${reducedTransparency.value ? 100 : Math.round(materialOpacity.value)}%`,
);
const backgroundBlurLabel = computed(() => {
  const rounded = Math.round(backgroundBlur.value * 10) / 10;
  return `${rounded.toLocaleString(locale.value, { maximumFractionDigits: 1 })} px`;
});
const backgroundActive = computed(
  () =>
    backgroundMode.value === "ascii" ||
    (backgroundMode.value === "image" && Boolean(backgroundImageUrl.value)),
);
const backgroundBlurDisplay = computed(() =>
  backgroundMode.value === "ascii" ? "0 px" : backgroundBlurLabel.value,
);
const interfaceScalePercent = (value: number) =>
  ((value - INTERFACE_SCALE_MIN) /
    (INTERFACE_SCALE_MAX - INTERFACE_SCALE_MIN)) *
  100;
const interfaceScaleProgress = computed(() => interfaceScalePercent(interfaceScale.value));
const interfaceScaleStops = [INTERFACE_SCALE_MIN, INTERFACE_SCALE_DEFAULT, INTERFACE_SCALE_MAX].map(
  (value) => ({
    value,
    progress: interfaceScalePercent(value),
  }),
);
const acceptedBackgroundTypes = ACCEPTED_BACKGROUND_TYPES.join(",");
const tierLabel = (tier: string) =>
  tier === "BASIC" ? t("tiers.basic") : tier === "ADVANCED" ? t("tiers.advanced") : t("tiers.complete");
const selectedGrantTierSummary = computed(
  () =>
    `${tierLabel(selectedGrantTier.value)} · ${t("settings.access.activeGrants", {
      count: selectedGrantTierGrants.value.length,
    })}`,
);
const grantTierFilterLabel = (tier: McpTier): string =>
  `${tierLabel(tier)} · ${t("settings.access.activeGrants", {
    count: activeGrantCounts.value[tier],
  })}`;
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
  "translation.config.update": t("activity.actions.translationConfigUpdate"),
  "translation.config.test": t("activity.actions.translationConfigTest"),
  "translation.action": t("activity.actions.translationAction"),
  "backup.create": t("activity.actions.backupCreate"),
  "backup.verify": t("activity.actions.backupVerify"),
  "backup.restore": t("activity.actions.backupRestore"),
  "backup.delete": t("activity.actions.backupDelete"),
  "approval.request": t("activity.actions.approvalRequest"),
  "approval.approved": t("activity.actions.approvalApproved"),
  "approval.denied": t("activity.actions.approvalDenied"),
  "account.imap.create": t("activity.actions.imapCreate"),
  "account.imap.update": t("activity.actions.imapUpdate"),
  "account.imap.disconnect": t("activity.actions.imapDisconnect"),
  "account.oauth.start": t("activity.actions.oauthStart"),
  "account.oauth.cancel": t("activity.actions.oauthCancel"),
  "account.oauth.create": t("activity.actions.oauthCreate"),
  "account.oauth.reconnect": t("activity.actions.oauthReconnect"),
  "account.sync.request": t("activity.actions.syncRequest"),
  "account.settings.update": t("activity.actions.accountSettingsUpdate"),
  "outbox.retry": t("activity.actions.outboxRetry"),
  "user.register": t("activity.actions.userRegister"),
  "user.update": t("activity.actions.userUpdate"),
  "user.password.reset": t("activity.actions.userPasswordReset"),
  "user.approve": t("activity.actions.userApprove"),
  "user.reject": t("activity.actions.userReject"),
  "invitation.create": t("activity.actions.invitationCreate"),
  "invitation.update": t("activity.actions.invitationUpdate"),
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

function normalizeDeleteBehavior(value: string | undefined): DeleteBehavior {
  return value === "local" || value === "server" ? value : "ask";
}

function isAccountExpanded(accountId: string): boolean {
  return expandedAccountIds.value.includes(accountId);
}

function accountSettingsDraftFor(account: Account): AccountSettingsDraft {
  if (!accountSettingsDrafts[account.id]) resetAccountSettingsDraft(account);
  return accountSettingsDrafts[account.id];
}

function resetAccountSettingsDraft(account: Account): void {
  const connection = connectionFor(account);
  accountSettingsDrafts[account.id] = {
    syncIntervalMinutes: connection?.syncIntervalMinutes || MAIL_SYNC_INTERVAL_DEFAULT_MINUTES,
    syncMessageLimit: connection?.syncMessageLimit || MAIL_SYNC_MESSAGE_LIMIT_DEFAULT,
    deleteBehavior: normalizeDeleteBehavior(connection?.deleteBehavior),
  };
  accountSettingsErrors[account.id] = "";
}

function accountSettingsError(account: Account): string {
  return accountSettingsErrors[account.id] ?? "";
}

function toggleAccountExpanded(account: Account): void {
  if (isAccountExpanded(account.id)) {
    expandedAccountIds.value = expandedAccountIds.value.filter((id) => id !== account.id);
    return;
  }
  resetAccountSettingsDraft(account);
  expandedAccountIds.value = [...expandedAccountIds.value, account.id];
}

async function saveAccountSettings(account: Account): Promise<void> {
  if (savingAccountSettingsId.value) return;
  const draft = accountSettingsDraftFor(account);
  const interval = Number(String(draft.syncIntervalMinutes).trim());
  const limit = Number(String(draft.syncMessageLimit).trim());
  if (
    !Number.isInteger(interval) ||
    interval < MAIL_SYNC_INTERVAL_MIN_MINUTES ||
    interval > MAIL_SYNC_INTERVAL_MAX_MINUTES
  ) {
    accountSettingsErrors[account.id] = t("settings.accounts.accountSettings.invalidInterval", {
      min: MAIL_SYNC_INTERVAL_MIN_MINUTES,
      max: MAIL_SYNC_INTERVAL_MAX_MINUTES,
    });
    return;
  }
  if (
    !Number.isInteger(limit) ||
    limit < MAIL_SYNC_MESSAGE_LIMIT_MIN ||
    limit > MAIL_SYNC_MESSAGE_LIMIT_MAX
  ) {
    accountSettingsErrors[account.id] = t("settings.accounts.accountSettings.invalidLimit", {
      min: MAIL_SYNC_MESSAGE_LIMIT_MIN,
      max: MAIL_SYNC_MESSAGE_LIMIT_MAX,
    });
    return;
  }
  accountSettingsErrors[account.id] = "";
  savingAccountSettingsId.value = account.id;
  try {
    const saved = await updateAccountSettings(account.id, {
      syncIntervalMinutes: interval,
      syncMessageLimit: limit,
      deleteBehavior: draft.deleteBehavior,
    });
    if (saved) {
      resetAccountSettingsDraft(account);
      addToast(t("settings.accounts.accountSettings.saved"), "success");
    }
  } finally {
    savingAccountSettingsId.value = "";
  }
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

function accountIsSyncing(account: Account): boolean {
  const connection = connectionFor(account);
  return (
    syncingAccountId.value === account.id ||
    connection?.syncState === "syncing" ||
    account.status === "syncing"
  );
}

function syncTone(account: Account): string {
  if (!isRemoteMailProvider(account.provider)) return "local";
  const connection = connectionFor(account);
  if (!connection || !connection.enabled || connection.syncState === "disconnected") return "off";
  if (accountIsSyncing(account)) return "busy";
  if (connection.syncState === "error" || connection.lastSyncError) return "error";
  if (connection.lastSyncAt) return "ok";
  return "waiting";
}

function providerLabel(account: Account): string {
  if (account.provider === "microsoft") {
    return t("settings.accounts.providerLabel.microsoftOAuth");
  }
  if (account.provider === "imap") {
    const connection = connectionFor(account);
    const emailDomain = account.email.trim().toLowerCase().split("@").pop() || "";
    const gmailHosts = new Set([
      "imap.gmail.com",
      "imap.googlemail.com",
      "pop.gmail.com",
      "pop.googlemail.com",
      "smtp.gmail.com",
      "smtp.googlemail.com",
    ]);
    if (
      emailDomain === "gmail.com" ||
      emailDomain === "googlemail.com" ||
      gmailHosts.has(connection?.imapHost?.trim().toLowerCase() ?? "") ||
      gmailHosts.has(connection?.pop3Host?.trim().toLowerCase() ?? "") ||
      gmailHosts.has(connection?.smtpHost?.trim().toLowerCase() ?? "")
    ) {
      return t("settings.accounts.providerLabel.gmailAppPassword");
    }
    return t("settings.accounts.providerLabel.imap");
  }
  return t("settings.sync.local");
}

function sameAIEndpoint(left: string, right: string): boolean {
  try {
    const a = new URL(left.trim().replace(/\/+$/, ""));
    const b = new URL(right.trim().replace(/\/+$/, ""));
    return (
      a.protocol === b.protocol &&
      a.host.toLowerCase() === b.host.toLowerCase() &&
      a.pathname.replace(/\/+$/, "") === b.pathname.replace(/\/+$/, "")
    );
  } catch {
    return false;
  }
}

function aiEndpointIsValid(raw: string): boolean {
  try {
    const endpoint = new URL(raw.trim());
    return (
      (endpoint.protocol === "https:" || endpoint.protocol === "http:") &&
      Boolean(endpoint.hostname) &&
      !endpoint.username &&
      !endpoint.password &&
      !endpoint.search &&
      !endpoint.hash
    );
  } catch {
    return false;
  }
}

function aiEndpointIsLocal(raw: string): boolean {
  try {
    const host = new URL(raw.trim()).hostname.toLowerCase().replace(/^\[|\]$/g, "");
    return (
      host === "localhost" ||
      host.endsWith(".localhost") ||
      host.endsWith(".local") ||
      host === "::1" ||
      host === "0.0.0.0" ||
      /^127\./.test(host)
    );
  } catch {
    return false;
  }
}

function cloneAIAssistantConfig(config: AIAssistantConfig): AIAssistantConfig {
  return {
    ...config,
    features: { ...config.features },
  };
}

function cloneTranslationConfig(config: TranslationConfig): TranslationConfig {
  return { ...config };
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

async function loadRecoveryCodeStatus(): Promise<void> {
  recoveryCodeLoading.value = true;
  recoveryCodeError.value = "";
  try {
    const status = await getRecoveryCodeStatus();
    recoveryCodeConfigured.value = status.configured;
  } catch (error) {
    recoveryCodeError.value = errorMessage(error);
  } finally {
    recoveryCodeLoading.value = false;
  }
}

async function rotatePasswordRecoveryCode(): Promise<void> {
  if (!recoveryPassword.value || rotatingRecoveryCode.value) return;
  rotatingRecoveryCode.value = true;
  recoveryCodeError.value = "";
  try {
    const result = await rotateRecoveryCode(recoveryPassword.value);
    recoveryCodeConfigured.value = true;
    recoveryCodeResult.value = result.recoveryCode;
    recoveryCodeCopied.value = false;
    recoveryPassword.value = "";
    addToast(t("settings.security.recovery.saved"), "success");
  } catch (error) {
    recoveryCodeError.value = errorMessage(error);
  } finally {
    rotatingRecoveryCode.value = false;
  }
}

async function copyPasswordRecoveryCode(): Promise<void> {
  try {
    await copyText(recoveryCodeResult.value);
    recoveryCodeCopied.value = true;
  } catch (error) {
    recoveryCodeError.value = errorMessage(error);
  }
}

function openAccountManager(account: Account): void {
  emit("manage", account);
}

function accountAccent(account: Account): string {
  return accountAccentDrafts[account.id] ?? account.accent;
}

function previewAccountAccent(account: Account, color: string): void {
  accountAccentDrafts[account.id] = color;
}

function queueAccountAccentSave(account: Account, color: string): void {
  const active = accountAccentTimers.get(account.id);
  if (active !== undefined) window.clearTimeout(active);
  const sequence = (accountAccentSequences.get(account.id) ?? 0) + 1;
  accountAccentSequences.set(account.id, sequence);
  const timer = window.setTimeout(async () => {
    accountAccentTimers.delete(account.id);
    await updateAccountAccent(account.id, color);
    if (
      accountAccentSequences.get(account.id) === sequence &&
      accountAccentDrafts[account.id] === color
    ) {
      delete accountAccentDrafts[account.id];
    }
  }, 320);
  accountAccentTimers.set(account.id, timer);
}

function outboxStatusLabel(status: string): string {
  const labels: Record<string, string> = {
    queued: t("settings.outbox.status.queued"),
    sending: t("settings.outbox.status.sending"),
    retry: t("settings.outbox.status.retry"),
    failed: t("settings.outbox.status.failed"),
    unknown: t("settings.outbox.status.unknown"),
    sent: t("settings.outbox.status.sent"),
    canceled: t("settings.outbox.status.canceled"),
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

function canCancelOutbox(item: OutboxItem): boolean {
  return item.status === "queued" && Date.parse(item.sendAt) > Date.now();
}

async function retryOutbox(item: OutboxItem): Promise<void> {
  retryingOutboxId.value = item.id;
  await retryOutboxItem(item.id);
  retryingOutboxId.value = "";
}

async function cancelOutbox(item: OutboxItem): Promise<void> {
  cancelingOutboxId.value = item.id;
  await cancelOutboxItem(item.id);
  cancelingOutboxId.value = "";
}

async function saveSignature(): Promise<void> {
  savingSignature.value = true;
  await updateMailSignature(signatureDraft.value);
  savingSignature.value = false;
}

async function chooseContentPolicy(policy: MailContentPolicy): Promise<void> {
  if (updatingContentPolicy.value || state.mailContentPolicy === policy) return;
  updatingContentPolicy.value = policy;
  try {
    await updateMailContentPolicy(policy);
  } finally {
    updatingContentPolicy.value = "";
  }
}

function resetAITestState(): void {
  aiTestResult.value = null;
  aiFormError.value = "";
}

function onAIKeyInput(): void {
  clearAIKey.value = false;
  resetAITestState();
}

function removeSavedAIKey(): void {
  clearAIKey.value = true;
  aiAPIKey.value = "";
  aiDraft.value.apiKeyConfigured = false;
  resetAITestState();
}

function applyAIProvider(provider: string): void {
  aiDraft.value.provider = provider;
  const preset = aiProviderPresets.find((item) => item.id === provider);
  if (preset && preset.id !== "custom") {
    aiDraft.value.baseUrl = preset.baseUrl;
    aiDraft.value.model = preset.model;
  }
  resetAITestState();
}

function aiConfigInput() {
  return {
    enabled: aiDraft.value.enabled,
    provider: aiDraft.value.provider,
    baseUrl: aiDraft.value.baseUrl.trim(),
    model: aiDraft.value.model.trim(),
    reasoningEffort: aiDraft.value.reasoningEffort,
    features: { ...aiDraft.value.features },
    apiKey: aiAPIKey.value.trim() || undefined,
    clearApiKey: clearAIKey.value || (aiEndpointChanged.value && !aiAPIKey.value.trim()),
  };
}

function validateAIForm(requireRequestConfig: boolean): boolean {
  resetAITestState();
  if (aiDraft.value.enabled && !aiConfigurationReady.value) {
    aiFormError.value = aiConfigurationHint.value;
    return false;
  }
  if (requireRequestConfig || aiDraft.value.enabled) {
    if (!aiDraft.value.baseUrl.trim()) {
      aiFormError.value = t("settings.ai.validation.baseUrl");
      return false;
    }
    if (!aiDraft.value.model.trim()) {
      aiFormError.value = t("settings.ai.validation.model");
      return false;
    }
  }
  return true;
}

async function saveAIAssistant(): Promise<void> {
  if (savingAI.value || !validateAIForm(false)) return;
  savingAI.value = true;
  try {
    const config = await api.put<AIAssistantConfig>(
      "/api/v1/ai-assistant/config",
      aiConfigInput(),
    );
    state.aiAssistantConfig = config;
    aiDraft.value = cloneAIAssistantConfig(config);
    aiAPIKey.value = "";
    clearAIKey.value = false;
    showAIAPIKey.value = false;
    aiTestResult.value = null;
    addToast(t("settings.ai.toast.saved"), "success");
  } catch (error) {
    aiFormError.value = errorMessage(error);
  } finally {
    savingAI.value = false;
  }
}

async function testAIAssistant(): Promise<void> {
  if (testingAI.value || !validateAIForm(true)) return;
  testingAI.value = true;
  try {
    const result = await api.post<AIAssistantTestResult>(
      "/api/v1/ai-assistant/test",
      aiConfigInput(),
    );
    aiTestResult.value = result;
  } catch (error) {
    aiFormError.value = errorMessage(error);
  } finally {
    testingAI.value = false;
  }
}

function resetTranslationTestState(): void {
  translationTestResult.value = null;
  translationFormError.value = "";
}

function onTranslationResultLanguageChange(): void {
  translationDraft.value.resultLanguageFollowsInterface = false;
  resetTranslationTestState();
}

function translationConfigInput(): TranslationConfigInput {
  return {
    enabled: translationDraft.value.enabled,
    provider: translationDraft.value.provider,
    resultLanguage: translationDraft.value.resultLanguage,
    resultLanguageFollowsInterface: translationDraft.value.resultLanguageFollowsInterface,
    saveResults: translationDraft.value.saveResults,
    resultRetentionHours: Number(translationDraft.value.resultRetentionHours),
  };
}

function validateTranslationForm(): boolean {
  resetTranslationTestState();
  if (
    !Number.isInteger(Number(translationDraft.value.resultRetentionHours)) ||
      Number(translationDraft.value.resultRetentionHours) < 1 ||
      Number(translationDraft.value.resultRetentionHours) > 8760
  ) {
    translationFormError.value = t("settings.translation.validation.retention");
    return false;
  }
  return true;
}

async function saveTranslationConfig(): Promise<void> {
  if (savingTranslation.value || !validateTranslationForm()) return;
  savingTranslation.value = true;
  try {
    const config = await api.put<TranslationConfig>(
      "/api/v1/translation/config",
      translationConfigInput(),
    );
    state.translationConfig = config;
    translationDraft.value = cloneTranslationConfig(config);
    translationTestResult.value = null;
    addToast(t("settings.translation.toast.saved"), "success");
  } catch (error) {
    translationFormError.value = errorMessage(error);
  } finally {
    savingTranslation.value = false;
  }
}

async function testTranslation(): Promise<void> {
  if (testingTranslation.value || !validateTranslationForm()) return;
  testingTranslation.value = true;
  try {
    translationTestResult.value = await testTranslationProvider(translationConfigInput());
  } catch (error) {
    translationFormError.value = errorMessage(error);
  } finally {
    testingTranslation.value = false;
  }
}

function translationTestFailureLabel(): string {
  switch (translationTestResult.value?.errorCode) {
    case "TRANSLATION_PROVIDER_AUTH":
      return t("settings.translation.testErrors.auth");
    case "TRANSLATION_PROVIDER_RATE_LIMITED":
      return t("settings.translation.testErrors.rateLimited");
    case "TRANSLATION_PROVIDER_TIMEOUT":
      return t("settings.translation.testErrors.timeout");
    default:
      return t("settings.translation.testFailed");
  }
}

function accentIsActive(color: string | null): boolean {
  return color === null
    ? !accentEnabled.value
    : accentEnabled.value && accentColor.value === color.toLowerCase();
}

function syncSettingsLayoutWidth(): void {
  const width = document.getElementById("settings-layout")?.clientWidth ?? 0;
  if (width > 0) settingsLayoutWidth.value = width;
}

function updateSettingsNavWidth(value: number, persist = false): void {
  const { min, max } = settingsNavBounds.value;
  setSettingsNavWidth(Math.min(max, Math.max(min, value)), persist);
}

function startSettingsNavResize(event: PointerEvent): void {
  if (event.button !== 0 || compactSettings.value) return;
  syncSettingsLayoutWidth();
  const { min, max } = settingsNavBounds.value;
  settingsNavPointerId = event.pointerId;
  settingsNavStartX = event.clientX;
  settingsNavStartWidth = Math.min(max, Math.max(min, renderedSettingsNavWidth.value));
  resizingSettingsNav.value = true;
  (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
}

function moveSettingsNavResize(event: PointerEvent): void {
  if (!resizingSettingsNav.value || event.pointerId !== settingsNavPointerId) return;
  const logicalDelta =
    viewportPixelsToLayout(event.clientX - settingsNavStartX) * settingsDirectionMultiplier.value;
  updateSettingsNavWidth(settingsNavStartWidth + logicalDelta);
}

function finishSettingsNavResize(event: PointerEvent): void {
  if (!resizingSettingsNav.value || event.pointerId !== settingsNavPointerId) return;
  resizingSettingsNav.value = false;
  const target = event.currentTarget as HTMLElement;
  if (target.hasPointerCapture(event.pointerId)) {
    target.releasePointerCapture(event.pointerId);
  }
  settingsNavPointerId = null;
  setSettingsNavWidth(renderedSettingsNavWidth.value, true);
}

function resetSettingsNavWidth(): void {
  const { min, max } = settingsNavBounds.value;
  updateSettingsNavWidth(
    Math.min(max, Math.max(min, SETTINGS_NAV_WIDTH_DEFAULT)),
    true,
  );
}

function handleSettingsNavResizeKey(event: KeyboardEvent): void {
  const { min, max } = settingsNavBounds.value;
  const step = event.shiftKey ? 48 : 16;
  let next = renderedSettingsNavWidth.value;
  if (event.key === "ArrowLeft") {
    next -= step * settingsDirectionMultiplier.value;
  } else if (event.key === "ArrowRight") {
    next += step * settingsDirectionMultiplier.value;
  } else if (event.key === "Home") {
    next = min;
  } else if (event.key === "End") {
    next = max;
  } else if (event.key === "Enter") {
    event.preventDefault();
    resetSettingsNavWidth();
    return;
  } else {
    return;
  }
  event.preventDefault();
  updateSettingsNavWidth(next, true);
}

function backgroundErrorMessage(): string {
  if (backgroundMessage.value === "unsupported") return t("settings.appearance.background.unsupported");
  if (backgroundMessage.value === "too-large") return t("settings.appearance.background.tooLarge");
  if (backgroundMessage.value === "storage") return t("settings.appearance.background.storageError");
  return "";
}

async function chooseBackground(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  backgroundMessage.value = "";
  backgroundBusy.value = true;
  backgroundMessage.value = await setCustomBackground(file);
  backgroundBusy.value = false;
}

async function removeBackground(): Promise<void> {
  backgroundMessage.value = "";
  backgroundBusy.value = true;
  backgroundMessage.value = await clearCustomBackground();
  backgroundBusy.value = false;
}

function changeBackgroundMode(mode: BackgroundMode): void {
  backgroundMessage.value = "";
  setBackgroundMode(mode);
}

function chooseAsciiBackground(preset: AsciiBackgroundPreset): void {
  backgroundMessage.value = "";
  setAsciiBackgroundPreset(preset);
}

function setPanelDirection(next: SettingsSection): void {
  const currentIndex = Math.max(
    0,
    navItems.value.findIndex((item) => item.id === section.value),
  );
  const nextIndex = Math.max(
    0,
    navItems.value.findIndex((item) => item.id === next),
  );
  const visualDirection = locale.value === "ar-SA" ? -1 : 1;
  panelDirection.value = (nextIndex >= currentIndex ? 1 : -1) * visualDirection;
}

function selectSection(id: SettingsSection): void {
  setPanelDirection(id);
  if (!compactSettings.value) {
    pendingCompactSection.value = null;
    section.value = id;
    return;
  }

  if (section.value === id) {
    pendingCompactSection.value = null;
    mobileSectionExpanded.value = !mobileSectionExpanded.value;
    return;
  }

  if (mobileSectionExpanded.value) {
    pendingCompactSection.value = id;
    mobileSectionExpanded.value = false;
    return;
  }

  pendingCompactSection.value = null;
  section.value = id;
  mobileSectionExpanded.value = true;
}

async function handleSettingsContentAnimationComplete(): Promise<void> {
  if (!compactSettings.value || mobileSectionExpanded.value) return;
  const nextSection = pendingCompactSection.value;
  if (!nextSection) return;
  pendingCompactSection.value = null;
  section.value = nextSection;
  await nextTick();
  if (
    compactSettings.value &&
    section.value === nextSection &&
    !mobileSectionExpanded.value
  ) {
    mobileSectionExpanded.value = true;
  }
}

function handleCompactSettingsChange(event: MediaQueryListEvent): void {
  const pendingSection = pendingCompactSection.value;
  compactSettings.value = event.matches;
  pendingCompactSection.value = null;
  if (event.matches) {
    mobileSectionExpanded.value = false;
    return;
  }
  if (pendingSection) section.value = pendingSection;
  mobileSectionExpanded.value = true;
}

watch(
  [
    theme,
    reducedMotion,
    reducedTransparency,
    highContrast,
    mailPageGradient,
    interfaceScale,
    accentEnabled,
    accentColor,
    backgroundBlur,
    backgroundOpacity,
    materialOpacity,
    backgroundImageUrl,
  ],
  applyAppearance,
);
watch(() => state.pinTimeoutSeconds, (value) => {
  pinTimeout.value = value;
});
watch(() => state.pinAutoLockEnabled, (value) => {
  pinAutoLockEnabled.value = value;
});
watch(() => state.mailSignature, (value) => {
  signatureDraft.value = value;
});
watch(section, () => {
  window.requestAnimationFrame(() => {
    const content = document.getElementById("settings-panel-content");
    if (content) content.scrollTop = 0;
  });
});
watch(
  () => [
    section.value,
    standaloneTCPSupported.value,
    standaloneTCPAdministrator.value,
    standaloneTCPLoaded.value,
  ],
  ([currentSection, supported, administrator, loaded]) => {
    if (currentSection === "access" && supported && administrator && !loaded) {
      void loadStandaloneTCPConfig();
    }
  },
  { immediate: true },
);
watch(
  () => `${standaloneTCPCapability.value?.available ?? false}:${standaloneTCPCapability.value?.reason ?? ""}`,
  () => {
    if (
      section.value === "access" &&
      standaloneTCPSupported.value &&
      standaloneTCPAdministrator.value &&
      standaloneTCPLoaded.value
    ) {
      void loadStandaloneTCPConfig(true);
    }
  },
);
watch(
  section,
  (currentSection, previousSection) => {
    if (currentSection === "security") {
      void loadRecoveryCodeStatus();
      return;
    }
    if (previousSection === "security") {
      recoveryPassword.value = "";
      recoveryCodeResult.value = "";
      recoveryCodeCopied.value = false;
      recoveryCodeError.value = "";
    }
  },
  { immediate: true },
);
onMounted(() => {
  applyAppearance();
  compactSettingsQuery ??= window.matchMedia(compactSettingsMedia);
  compactSettings.value = compactSettingsQuery.matches;
  compactSettingsQuery.addEventListener("change", handleCompactSettingsChange);
  syncSettingsLayoutWidth();
  const settingsLayoutElement = document.getElementById("settings-layout");
  if (settingsLayoutElement) {
    settingsLayoutResizeObserver = new ResizeObserver(syncSettingsLayoutWidth);
    settingsLayoutResizeObserver.observe(settingsLayoutElement);
  }
});
onBeforeUnmount(() => {
  compactSettingsQuery?.removeEventListener("change", handleCompactSettingsChange);
  settingsLayoutResizeObserver?.disconnect();
  settingsLayoutResizeObserver = undefined;
  for (const timer of accountAccentTimers.values()) window.clearTimeout(timer);
  accountAccentTimers.clear();
  accountAccentSequences.clear();
  for (const [accountId, accent] of Object.entries(accountAccentDrafts)) {
    void updateAccountAccent(accountId, accent);
  }
});

const pinTimeoutOptions = computed(() => [
  { value: 60, label: t("common.minutes", { count: 1 }) },
  { value: 300, label: t("common.minutes", { count: 5 }) },
  { value: 900, label: t("common.minutes", { count: 15 }) },
  { value: 1800, label: t("common.minutes", { count: 30 }) },
]);

async function saveGatewayPassword(): Promise<void> {
  gatewayPasswordError.value = "";
  if (!gatewayPasswordAvailable.value) return;
  if (
    Array.from(gatewayPassword.value).length < 6 ||
    new TextEncoder().encode(gatewayPassword.value).length > 72
  ) {
    gatewayPasswordError.value = t("settings.security.gatewayPassword.validation.password");
    return;
  }
  if (gatewayPassword.value !== gatewayPasswordConfirmation.value) {
    gatewayPasswordError.value = t("settings.security.gatewayPassword.validation.mismatch");
    return;
  }
  savingGatewayPassword.value = true;
  try {
    await changeGatewayPassword({
      password: gatewayPassword.value,
      confirmPassword: gatewayPasswordConfirmation.value,
    });
    gatewayPassword.value = "";
    gatewayPasswordConfirmation.value = "";
    addToast(t("settings.security.gatewayPassword.toast.changed"), "success");
  } catch (error) {
    gatewayPasswordError.value = errorMessage(error);
  } finally {
    savingGatewayPassword.value = false;
  }
}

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
  const wasAutoLockEnabled = state.pinAutoLockEnabled;
  savingPIN.value = true;
  try {
    await configurePIN({
      pin: next || undefined,
      currentPin: state.pinConfigured ? current : undefined,
      timeoutSeconds: pinTimeout.value,
      autoLockEnabled: pinAutoLockEnabled.value,
    });
    currentPIN.value = "";
    newPIN.value = "";
    confirmNewPIN.value = "";
    addToast(
      wasConfigured
        ? next
          ? t("settings.security.toast.updated")
          : wasAutoLockEnabled !== pinAutoLockEnabled.value
            ? t("settings.security.toast.autoLockSaved")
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
    backup.verified = true;
    addToast(t("settings.backups.toast.verified"), "success");
  } catch (error) {
    backup.verified = false;
    addToast(errorMessage(error), "danger");
  } finally {
    verifyingBackup.value = "";
  }
}

async function restoreFromBackup(backup: Backup): Promise<void> {
  if (restoringBackup.value) return;
  restoringBackup.value = backup.filename;
  try {
    const result = await restoreBackup(backup.filename);
    if (!result) return;
    confirmRestoreFilename.value = "";
    restoreCandidateFilename.value = "";
    restoreChooserOpen.value = false;
    addToast(
      t("settings.backups.toast.restored", {
        filename: result.restored,
        safety: result.safetyBackup.filename,
      }),
      "success",
    );
  } finally {
    restoringBackup.value = "";
  }
}

async function downloadBackup(backup: Backup): Promise<void> {
  try {
    await api.saveBackup(backup.filename);
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

function toggleRestoreChooser(): void {
  restoreChooserOpen.value = !restoreChooserOpen.value;
  restoreCandidateFilename.value = "";
}

function restoreCandidate(): Backup | undefined {
  return state.backups.find((backup) => backup.filename === restoreCandidateFilename.value);
}

function restoreSelectedCandidate(): void {
  const backup = restoreCandidate();
  if (backup) void restoreFromBackup(backup);
}

function openRestoreConfirm(backup: Backup): void {
  confirmDeleteFilename.value = "";
  confirmRestoreFilename.value = confirmRestoreFilename.value === backup.filename ? "" : backup.filename;
}

function openDeleteConfirm(backup: Backup): void {
  confirmRestoreFilename.value = "";
  confirmDeleteFilename.value = confirmDeleteFilename.value === backup.filename ? "" : backup.filename;
}

async function deleteBackup(backup: Backup): Promise<void> {
  if (deletingBackup.value) return;
  deletingBackup.value = backup.filename;
  try {
    await api.delete(`/api/v1/backups/${encodeURIComponent(backup.filename)}`);
    confirmDeleteFilename.value = "";
    if (restoreCandidateFilename.value === backup.filename) restoreCandidateFilename.value = "";
    await reloadSettings();
    addToast(t("settings.backups.toast.deleted", { filename: backup.filename }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    deletingBackup.value = "";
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
    await copyText(invitation.code);
    addToast(t("settings.people.toast.invitationCopied", { code: invitation.code }), "success");
  } catch {
    addToast(t("invite.toast.clipboardUnavailable"), "danger");
  }
}

async function invitationCreated(): Promise<void> {
  await reloadSettings();
}

function openMemberDialog(user: User, mode: "profile" | "password"): void {
  memberDialogMode.value = mode;
  editingUser.value = user;
}

function memberUpdated(user: User): void {
  const index = state.users.findIndex((item) => item.id === user.id);
  if (index >= 0) state.users[index] = user;
  if (state.currentUser?.id === user.id) state.currentUser = user;
}

function invitationUpdated(invitation: Invitation): void {
  const index = state.invitations.findIndex((item) => item.id === invitation.id);
  if (index >= 0) state.invitations[index] = invitation;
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
  if (!accessEndpointsReady.value) return;
  try {
    await copyText(`${accessEndpointBase.value}${path}`);
    addToast(t("settings.access.toast.endpointCopied"), "success");
  } catch {
    addToast(t("settings.access.toast.clipboardUnavailable"), "danger");
  }
}

async function openAPIReference(): Promise<void> {
  if (!accessEndpointsReady.value) return;
  try {
    if (!(await openOpenAPIReference())) throw new Error("Unable to open the API reference.");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

function applyStandaloneTCPStatus(config: StandaloneTCPConfig, syncDraft = true): void {
  standaloneTCPConfig.value = config;
  if (syncDraft) {
    standaloneTCPBindAddress.value = config.bindAddress;
    standaloneTCPPort.value = config.servicePort || "";
  }
  const capability = {
    id: CAPABILITY_IDS.standaloneTCP,
    supported: config.supported,
    enabled: config.enabled,
    available: config.available,
    reason: config.reason,
  };
  const capabilities = [...(state.bootstrap.capabilities ?? [])];
  const index = capabilities.findIndex((item) => item.id === CAPABILITY_IDS.standaloneTCP);
  if (index >= 0) capabilities[index] = capability;
  else capabilities.push(capability);
  state.bootstrap.capabilities = capabilities;
}

async function loadStandaloneTCPConfig(force = false): Promise<void> {
  if (
    !standaloneTCPSupported.value ||
    !standaloneTCPAdministrator.value ||
    standaloneTCPLoading.value ||
    (standaloneTCPLoaded.value && !force)
  ) {
    return;
  }
  standaloneTCPLoading.value = true;
  standaloneTCPError.value = "";
  try {
    applyStandaloneTCPStatus(await getStandaloneTCPConfig());
    standaloneTCPLoaded.value = true;
  } catch (error) {
    standaloneTCPError.value = errorMessage(error);
  } finally {
    standaloneTCPLoading.value = false;
  }
}

async function saveStandaloneTCPConfig(): Promise<void> {
  const bindAddress = standaloneTCPBindAddress.value.trim();
  const servicePort = Number(standaloneTCPPort.value);
  if (!bindAddress || !Number.isInteger(servicePort) || servicePort < 1 || servicePort > 65535) {
    standaloneTCPError.value = t("settings.access.standaloneTCP.invalid");
    return;
  }
  standaloneTCPSaving.value = true;
  standaloneTCPError.value = "";
  try {
    applyStandaloneTCPStatus(
      await updateStandaloneTCPConfig({ bindAddress, servicePort }),
    );
    addToast(t("settings.access.standaloneTCP.toast.saved"), "success");
  } catch (error) {
    standaloneTCPError.value = errorMessage(error);
  } finally {
    standaloneTCPSaving.value = false;
  }
}

async function disableStandaloneTCPConfig(): Promise<void> {
  standaloneTCPSaving.value = true;
  standaloneTCPError.value = "";
  try {
    applyStandaloneTCPStatus(await updateStandaloneTCPConfig({ bindAddress: "", servicePort: 0 }));
    addToast(t("settings.access.standaloneTCP.toast.disabled"), "success");
  } catch (error) {
    standaloneTCPError.value = errorMessage(error);
  } finally {
    standaloneTCPSaving.value = false;
  }
}

async function changeLocale(value: Locale): Promise<void> {
  await setLocale(value);
  if (!translationDraft.value.resultLanguageFollowsInterface) return;
  const updated = await syncTranslationResultLanguageForLocale(value);
  if (!updated || !translationDraft.value.resultLanguageFollowsInterface) return;
  translationDraft.value.resultLanguage = updated.resultLanguage;
  resetTranslationTestState();
}

async function updateLogoLock(event: Event): Promise<void> {
  if (savingLogoLock.value) return;
  savingLogoLock.value = true;
  try {
    await persistLogoLockEnabled((event.target as HTMLInputElement).checked);
  } finally {
    savingLogoLock.value = false;
  }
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
    </header>

    <m.div
      id="settings-layout"
      layout-scroll
      class="settings-layout"
      :class="{ 'is-resizing-settings-nav': resizingSettingsNav }"
      :transformPagePoint="motionPointFromViewport"
    >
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
          <MotionTabSlider
            :active="section === item.id"
            layout-id="settings-section-slider"
            :border-radius="compactSettings ? 'var(--radius)' : 'var(--radius-sm)'"
          />
        </button>
      </aside>

      <div
        class="settings-nav-resizer"
        role="separator"
        aria-orientation="vertical"
        aria-controls="settings-panel-content"
        tabindex="0"
        :aria-label="t('settings.layout.resizeLabel')"
        :aria-valuemin="settingsNavBounds.min"
        :aria-valuemax="settingsNavBounds.max"
        :aria-valuenow="renderedSettingsNavWidth"
        :aria-valuetext="`${renderedSettingsNavWidth}px`"
        :title="t('settings.layout.resizeHint')"
        @pointerdown="startSettingsNavResize"
        @pointermove="moveSettingsNavResize"
        @pointerup="finishSettingsNavResize"
        @pointercancel="finishSettingsNavResize"
        @dblclick="resetSettingsNavWidth"
        @keydown="handleSettingsNavResizeKey"
      ></div>

      <m.main
        id="settings-panel-content"
        class="settings-content"
        :transformPagePoint="motionPointFromViewport"
        :class="{ 'is-mobile-collapsed': !mobileSectionExpanded }"
        :style="settingsContentStyle"
        :initial="false"
        :animate="settingsContentMotion"
        :transition="settingsContentTransition"
        :inert="settingsContentCollapsed ? true : undefined"
        :aria-hidden="settingsContentCollapsed ? 'true' : undefined"
        @animation-complete="handleSettingsContentAnimationComplete"
      >
        <AnimatePresence
          :initial="false"
          mode="popLayout"
          :custom="panelDirection"
        >
          <m.div
            :key="`${section}-${compactSettings ? 'compact' : 'wide'}`"
            class="settings-panel-motion"
            :transformPagePoint="motionPointFromViewport"
            :custom="panelDirection"
            :variants="settingsPanelVariants"
            initial="enter"
            animate="center"
            exit="exit"
            :transition="settingsPanelTransition"
          >
          <div v-if="section === 'accounts'" key="accounts" class="settings-panel">
            <section class="settings-intro settings-intro--accounts">
              <div>
                <p class="eyebrow">{{ t("settings.accounts.eyebrow") }}</p>
                <h2>{{ t("settings.accounts.introTitle") }}</h2>
                <p>{{ t("settings.accounts.introBody") }}</p>
              </div>
              <div class="settings-intro__actions">
                <button class="button button--primary" type="button" @click="emit('connect')">
                  <Plus :size="17" /> {{ t("settings.accounts.connect") }}
                </button>
              </div>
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
                :class="[`account-sync-row--${syncTone(account)}`, { 'is-expanded': isAccountExpanded(account.id) }]"
                :style="{ '--account-color': accountAccent(account) }"
              >
                <header class="account-sync-row__header">
                  <button
                    class="account-sync-row__toggle"
                    type="button"
                    :aria-expanded="isAccountExpanded(account.id)"
                    :aria-controls="`account-panel-${account.id}`"
                    :aria-label="t('settings.accounts.toggleDetails', { name: account.name })"
                    @click="toggleAccountExpanded(account)"
                  >
                    <ChevronRight class="account-sync-row__chevron directional-icon" :size="15" />
                    <span class="account-sync-row__avatar" :style="{ background: accountAccent(account) }">
                      {{ account.name.slice(0, 1).toUpperCase() }}
                    </span>
                    <span class="account-sync-row__identity">
                      <span class="account-sync-row__name">
                        <strong>{{ account.name }}</strong>
                        <span class="account-provider">{{ providerLabel(account) }}</span>
                      </span>
                      <small>{{ account.email }}</small>
                    </span>
                  </button>
                  <div v-if="isRemoteMailProvider(account.provider)" class="account-sync-row__actions">
                    <button
                      v-if="connectionFor(account)?.enabled"
                      class="button button--quiet button--compact"
                      type="button"
                      :disabled="accountIsSyncing(account)"
                      :aria-busy="accountIsSyncing(account)"
                      @click="requestSync(account)"
                    >
                      <LoaderCircle v-if="accountIsSyncing(account)" :size="14" class="spinning" />
                      <RefreshCw v-else :size="14" />
                      {{ accountIsSyncing(account) ? t("settings.sync.syncing") : t("settings.accounts.syncNow") }}
                    </button>
                  </div>
                </header>

                <div
                  v-if="isAccountExpanded(account.id)"
                  :id="`account-panel-${account.id}`"
                  class="account-sync-row__panel"
                >
                  <div class="account-sync-row__panel-actions">
                    <UiColorPicker
                      class="account-accent-picker"
                      :model-value="accountAccent(account)"
                      :label="t('settings.accounts.accent', { name: account.name })"
                      @update:model-value="previewAccountAccent(account, $event)"
                      @change="queueAccountAccentSave(account, $event)"
                    >
                      <template #trigger="{ color }">
                        <span
                          class="account-accent-picker__swatch"
                          :style="{ background: color }"
                        >
                          <Palette :size="13" />
                        </span>
                        <span class="account-accent-picker__copy">
                          <small>{{ t("settings.accounts.accentShort") }}</small>
                          <bdi>{{ color.toUpperCase() }}</bdi>
                        </span>
                      </template>
                    </UiColorPicker>
                    <div
                      v-if="isRemoteMailProvider(account.provider)"
                      class="account-sync-row__actions"
                    >
                      <button class="button button--soft button--compact" type="button" @click="openAccountManager(account)">
                        <RotateCcw
                          v-if="
                            connectionFor(account)?.enabled === false ||
                            connectionFor(account)?.authType === 'oauth2'
                          "
                          :size="14"
                        />
                        <ServerCog v-else :size="14" />
                        {{
                          connectionFor(account)?.authType === "oauth2"
                            ? t("settings.accounts.reauthorize")
                            : connectionFor(account)?.enabled === false
                              ? t("settings.accounts.reconnect")
                              : t("settings.accounts.editConnection")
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
                  </div>
                  <div v-if="connectionFor(account)" class="account-connection-grid">
                    <div>
                      <span>{{ t("settings.accounts.incomingServer") }}</span>
                      <code v-if="connectionFor(account)?.pop3Host">{{ connectionFor(account)?.pop3Host }}:{{ connectionFor(account)?.pop3Port }}</code>
                      <code v-else>{{ connectionFor(account)?.imapHost }}:{{ connectionFor(account)?.imapPort }}</code>
                      <small v-if="connectionFor(account)?.pop3Host">{{ securityLabel(connectionFor(account)?.pop3Security || "") }} · {{ connectionFor(account)?.pop3Username }} · POP3</small>
                      <small v-else>{{ securityLabel(connectionFor(account)?.imapSecurity || "") }} · {{ connectionFor(account)?.imapUsername }}</small>
                    </div>
                    <div>
                      <span>{{ t("settings.accounts.outgoingServer") }}</span>
                      <code>{{ connectionFor(account)?.smtpHost }}:{{ connectionFor(account)?.smtpPort }}</code>
                      <small>{{ securityLabel(connectionFor(account)?.smtpSecurity || "") }} · {{ connectionFor(account)?.smtpUsername }}</small>
                    </div>
                    <div>
                      <span>{{ t("settings.accounts.syncCadence") }}</span>
                      <strong>{{ syncLabel(account) }}</strong>
                      <small v-if="connectionFor(account)?.lastSyncAt">
                        {{ t("settings.accounts.lastSync", { time: relativeTime(connectionFor(account)?.lastSyncAt || "") }) }}
                      </small>
                      <small v-else>{{ t("settings.accounts.noFirstSync") }}</small>
                      <small v-if="connectionFor(account)?.enabled">
                        {{ t("settings.accounts.accountSyncPolicy", { minutes: connectionFor(account)?.syncIntervalMinutes || MAIL_SYNC_INTERVAL_DEFAULT_MINUTES, count: connectionFor(account)?.syncMessageLimit || MAIL_SYNC_MESSAGE_LIMIT_DEFAULT }) }}
                      </small>
                      <small v-else>{{ t("settings.accounts.disconnectedNote") }}</small>
                    </div>
                  </div>

                  <div v-if="connectionFor(account)?.lastSyncError" class="account-sync-error" role="alert">
                    <CircleAlert :size="16" />
                    <div><strong>{{ t("settings.accounts.syncErrorTitle") }}</strong><p>{{ connectionFor(account)?.lastSyncError }}</p></div>
                  </div>

                  <form
                    v-if="connectionFor(account)"
                    class="account-settings"
                    novalidate
                    @submit.prevent="saveAccountSettings(account)"
                  >
                    <h4>{{ t("settings.accounts.accountSettings.title", { name: account.name }) }}</h4>
                    <div class="account-settings__grid">
                      <label class="account-settings__field">
                        <span>{{ t("settings.accounts.accountSettings.intervalLabel") }}</span>
                        <span class="account-settings__input">
                          <input
                            v-model="accountSettingsDraftFor(account).syncIntervalMinutes"
                            type="number"
                            :min="MAIL_SYNC_INTERVAL_MIN_MINUTES"
                            :max="MAIL_SYNC_INTERVAL_MAX_MINUTES"
                            step="1"
                            inputmode="numeric"
                          />
                          <span aria-hidden="true">{{ t("settings.accounts.syncInterval.unit") }}</span>
                        </span>
                        <small>{{ t("settings.accounts.accountSettings.intervalHint", { min: MAIL_SYNC_INTERVAL_MIN_MINUTES, max: MAIL_SYNC_INTERVAL_MAX_MINUTES, defaultValue: MAIL_SYNC_INTERVAL_DEFAULT_MINUTES }) }}</small>
                      </label>
                      <label class="account-settings__field">
                        <span>{{ t("settings.accounts.accountSettings.limitLabel") }}</span>
                        <span class="account-settings__input">
                          <input
                            v-model="accountSettingsDraftFor(account).syncMessageLimit"
                            type="number"
                            :min="MAIL_SYNC_MESSAGE_LIMIT_MIN"
                            :max="MAIL_SYNC_MESSAGE_LIMIT_MAX"
                            step="10"
                            inputmode="numeric"
                          />
                          <span aria-hidden="true">{{ t("settings.accounts.accountSettings.limitUnit") }}</span>
                        </span>
                        <small>{{ t("settings.accounts.accountSettings.limitHint", { min: MAIL_SYNC_MESSAGE_LIMIT_MIN, max: MAIL_SYNC_MESSAGE_LIMIT_MAX, defaultValue: MAIL_SYNC_MESSAGE_LIMIT_DEFAULT }) }}</small>
                      </label>
                      <div class="account-settings__field account-settings__field--wide">
                        <span>{{ t("settings.accounts.accountSettings.deleteLabel") }}</span>
                        <div class="mail-delete-mode-grid account-settings__delete-grid" role="radiogroup" :aria-label="t('settings.accounts.accountSettings.deleteLabel')">
                          <button
                            v-for="mode in deleteBehaviors"
                            :key="mode.id"
                            type="button"
                            role="radio"
                            :aria-checked="accountSettingsDraftFor(account).deleteBehavior === mode.id"
                            :class="{ active: accountSettingsDraftFor(account).deleteBehavior === mode.id }"
                            @click="accountSettingsDraftFor(account).deleteBehavior = mode.id"
                          >
                            <span class="mail-delete-mode__icon"><component :is="mode.icon" :size="17" /></span>
                            <span>
                              <strong>{{ mode.label }}</strong>
                              <small>{{ mode.note }}</small>
                            </span>
                            <CheckCircle2 v-if="accountSettingsDraftFor(account).deleteBehavior === mode.id" :size="17" />
                          </button>
                        </div>
                      </div>
                    </div>
                    <p v-if="accountSettingsError(account)" class="form-error" role="alert">{{ accountSettingsError(account) }}</p>
                    <div class="account-settings__actions">
                      <button class="button button--ghost button--compact" type="button" @click="resetAccountSettingsDraft(account)">
                        {{ t("actions.cancel") }}
                      </button>
                      <button
                        class="button button--primary button--compact"
                        type="submit"
                        :disabled="savingAccountSettingsId === account.id"
                      >
                        <LoaderCircle v-if="savingAccountSettingsId === account.id" :size="15" class="spinning" />
                        <Check v-else :size="15" />
                        {{ savingAccountSettingsId === account.id ? t("common.saving") : t("settings.accounts.accountSettings.save") }}
                      </button>
                    </div>
                  </form>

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
                </div>
              </article>
            </div>

            <div v-else class="module-empty module-empty--bordered">
              <Mail :size="28" /><h3>{{ t("settings.accounts.emptyTitle") }}</h3>
              <p>{{ t("settings.accounts.emptyBody") }}</p>
              <div class="module-empty__actions">
                <button class="button button--primary" type="button" @click="emit('connect')"><Mail :size="16" /> {{ t("settings.accounts.connect") }}</button>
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
                  <small v-if="canCancelOutbox(item)" class="outbox-row__schedule">
                    <CalendarClock :size="13" /> {{ t("settings.outbox.scheduledFor", { time: dateTime(item.sendAt) }) }}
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
                <button
                  v-else-if="canCancelOutbox(item)"
                  class="button button--ghost button--compact outbox-cancel"
                  type="button"
                  :disabled="cancelingOutboxId === item.id"
                  @click="cancelOutbox(item)"
                >
                  <LoaderCircle v-if="cancelingOutboxId === item.id" :size="14" class="spinning" />
                  <X v-else :size="14" /> {{ t("actions.cancel") }}
                </button>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <History :size="26" /><h3>{{ t("settings.outbox.emptyTitle") }}</h3>
              <p>{{ t("settings.outbox.emptyBody") }}</p>
            </div>
          </div>

          <div v-else-if="section === 'notifications'" key="notifications" class="settings-panel notifications-settings-panel">
            <NotificationSettingsPanel />
          </div>

          <div v-else-if="section === 'spam'" key="spam" class="settings-panel">
            <section class="settings-intro settings-intro--spam">
              <div>
                <p class="eyebrow">{{ t("settings.spam.eyebrow") }}</p>
                <h2>{{ t("settings.spam.introTitle") }}</h2>
                <p>{{ t("settings.spam.introBody") }}</p>
              </div>
              <ShieldBan :size="36" />
            </section>
            <MailFilterSettings
              :settings="state.spamFilter"
              @saved="state.spamFilter = $event"
            />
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
              <div><h3>{{ t("settings.people.membersTitle") }}</h3><p>{{ t("settings.people.membersDescription", { count: activeUsers.length }) }}</p></div>
            </div>
            <div class="member-list">
              <article v-for="user in state.users.filter((item) => item.status !== 'pending')" :key="user.id" class="member-row">
                <UserAvatar :name="user.name" :avatar="user.avatar" :admin="user.role === 'admin'" />
                <div class="member-row__identity">
                  <div>
                    <strong>{{ user.name }}</strong>
                    <span v-if="user.id === state.currentUser?.id" class="member-badge member-badge--self">{{ t("settings.people.currentAccount") }}</span>
                    <span class="member-badge" :class="`member-badge--${user.role}`">{{ user.role === "admin" ? t("settings.people.admin") : t("settings.people.member") }}</span>
                    <span v-if="user.status === 'rejected'" class="member-badge member-badge--rejected">{{ t("settings.people.rejected") }}</span>
                  </div>
                  <p>{{ user.username }} · {{ user.lastLoginAt ? t("settings.people.lastLogin", { time: relativeTime(user.lastLoginAt) }) : t("settings.people.neverLoggedIn") }}</p>
                </div>
                <span class="member-status" :class="{ 'is-inactive': user.status !== 'active' }">
                  <i></i>{{
                    user.status === "active"
                      ? t("settings.people.active")
                      : user.status === "disabled"
                        ? t("settings.people.disabled")
                        : t("settings.people.inactive")
                  }}
                </span>
                <div
                  v-if="user.status === 'active' || user.status === 'disabled'"
                  class="member-row__actions"
                >
                  <button
                    class="button button--soft button--compact"
                    type="button"
                    @click="openMemberDialog(user, 'profile')"
                  >
                    <Pencil :size="14" /> {{ t("settings.people.edit") }}
                  </button>
                  <button
                    class="button button--ghost button--compact"
                    type="button"
                    @click="openMemberDialog(user, 'password')"
                  >
                    <KeyRound :size="14" /> {{ t("settings.people.changePassword") }}
                  </button>
                </div>
              </article>
            </div>

            <div class="section-heading section-heading--list">
              <div><h3>{{ t("settings.people.pendingTitle") }}</h3><p>{{ t("settings.people.pendingDescription") }}</p></div>
            </div>
            <div v-if="pendingUsers.length" class="member-list">
              <article v-for="user in pendingUsers" :key="user.id" class="member-row member-row--pending">
                <UserAvatar :name="user.name" :avatar="user.avatar" />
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
                <div
                  v-if="invitation.status !== 'revoked'"
                  class="invitation-row__actions"
                >
                  <button
                    class="button button--soft button--compact"
                    type="button"
                    @click="editingInvitation = invitation"
                  >
                    <Pencil :size="14" /> {{ t("settings.people.edit") }}
                  </button>
                  <button
                    v-if="invitation.status === 'active'"
                    class="button button--danger-quiet button--compact"
                    type="button"
                    @click="revokeInvitation(invitation)"
                  >
                    <Ban :size="14" /> {{ t("actions.revoke") }}
                  </button>
                </div>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <KeyRound :size="27" /><h3>{{ t("settings.people.noInvitationsTitle") }}</h3><p>{{ t("settings.people.noInvitationsBody") }}</p>
              <button class="button button--soft" type="button" @click="inviteDialog = true"><UserPlus :size="16" /> {{ t("settings.people.createFirstInvitation") }}</button>
            </div>
          </div>

          <div v-else-if="section === 'access' || section === 'accessibility'" key="access-tools" class="settings-panel">
            <section v-if="section === 'access'" class="settings-intro settings-intro--security">
              <div><p class="eyebrow">{{ t("settings.access.eyebrow") }}</p><h2>{{ t("settings.access.title") }}</h2><p>{{ t("settings.access.description") }}</p></div>
              <div class="security-orbit" aria-hidden="true"><span><ShieldCheck :size="25" /></span><i></i><i></i><i></i></div>
            </section>
            <section v-else class="settings-intro settings-intro--accessibility">
              <div>
                <p class="eyebrow">{{ t("settings.accessibility.eyebrow") }}</p>
                <h2>{{ t("settings.accessibility.title") }}</h2>
                <p>{{ t("settings.accessibility.description") }}</p>
              </div>
              <Accessibility :size="36" />
            </section>

            <section
              v-if="section === 'accessibility'"
              class="ai-assistant-config translation-config"
              :class="{
                'is-enabled': translationDraft.enabled,
                'is-expanded': translationConfigExpanded,
              }"
            >
              <header class="ai-assistant-config__header">
                <button
                  class="ai-assistant-config__disclosure"
                  type="button"
                  aria-controls="translation-config-panel"
                  :aria-expanded="translationConfigExpanded"
                  @click="translationConfigExpanded = !translationConfigExpanded"
                >
                  <span class="ai-assistant-config__mark ai-assistant-config__mark--translation" aria-hidden="true">
                    <Languages :size="21" />
                  </span>
                  <span class="ai-assistant-config__copy">
                    <span class="eyebrow">{{ t("settings.translation.eyebrow") }}</span>
                    <span class="ai-assistant-config__title">{{ t("settings.translation.title") }}</span>
                    <span class="ai-assistant-config__description">{{ t("settings.translation.description") }}</span>
                  </span>
                  <ChevronDown
                    class="ai-assistant-config__chevron"
                    :class="{ 'is-open': translationConfigExpanded }"
                    :size="18"
                    aria-hidden="true"
                  />
                </button>
                <label class="ai-enable-toggle">
                  <span>
                    <strong>
                      {{
                        translationDraft.enabled
                          ? t("settings.translation.statusOn")
                          : t("settings.translation.statusOff")
                      }}
                    </strong>
                  </span>
                  <input
                    v-model="translationDraft.enabled"
                    type="checkbox"
                    @change="resetTranslationTestState"
                  />
                  <i aria-hidden="true"></i>
                </label>
              </header>

              <AnimatePresence :initial="false">
                <m.div
                  v-if="translationConfigExpanded"
                  id="translation-config-panel"
                  class="settings-disclosure__motion"
                  :transformPagePoint="motionPointFromViewport"
                  :initial="{ height: 0, opacity: 0, y: -8, filter: 'blur(6px)' }"
                  :animate="{ height: 'auto', opacity: 1, y: 0, filter: 'blur(0px)' }"
                  :exit="{ height: 0, opacity: 0, y: -6, filter: 'blur(5px)' }"
                  :transition="DISCLOSURE_TRANSITION"
                >
                  <form class="ai-assistant-config__form" @submit.prevent="saveTranslationConfig">
                    <div class="ai-config-grid">
                      <label class="ai-field">
                        <span>{{ t("settings.translation.provider") }}</span>
                        <UiSelect
                          v-model="translationDraft.provider"
                          :options="translationProviderOptions"
                          :aria-label="t('settings.translation.provider')"
                          @change="resetTranslationTestState"
                        />
                        <small v-if="activeTranslationProvider">
                          {{ t(activeTranslationProvider.detailKey) }}
                        </small>
                      </label>
                      <label class="ai-field">
                        <span>{{ t("settings.translation.resultLanguage") }}</span>
                        <UiSelect
                          v-model="translationDraft.resultLanguage"
                          :options="translationLanguageOptions"
                          :aria-label="t('settings.translation.resultLanguage')"
                          @change="onTranslationResultLanguageChange"
                        />
                        <small>
                          {{
                            t(
                              translationDraft.resultLanguageFollowsInterface
                                ? "settings.translation.resultLanguageFollowing"
                                : "settings.translation.resultLanguageFixed",
                            )
                          }}
                        </small>
                        <small>{{ t("settings.translation.resultLanguageNote") }}</small>
                      </label>
                    </div>

                    <div class="translation-storage">
                      <label class="ai-enable-toggle translation-storage__toggle">
                        <span>
                          <strong>
                            {{
                              translationDraft.saveResults
                                ? t("settings.translation.cache.statusOn")
                                : t("settings.translation.cache.statusOff")
                            }}
                          </strong>
                          <small>{{ t("settings.translation.cache.enable") }}</small>
                        </span>
                        <input
                          v-model="translationDraft.saveResults"
                          type="checkbox"
                          @change="resetTranslationTestState"
                        />
                        <i aria-hidden="true"></i>
                      </label>
                      <label v-if="translationDraft.saveResults" class="ai-field translation-storage__duration">
                        <span>{{ t("settings.translation.cache.retention") }}</span>
                        <input
                          v-model.number="translationDraft.resultRetentionHours"
                          type="number"
                          min="1"
                          max="8760"
                          step="1"
                          inputmode="numeric"
                          @input="resetTranslationTestState"
                        />
                        <small>{{ t("settings.translation.cache.retentionNote") }}</small>
                      </label>
                    </div>

                    <div class="ai-config-security">
                      <LockKeyhole :size="16" />
                      <p>{{ t("settings.translation.privacyNote") }}</p>
                    </div>

                    <p v-if="translationFormError" class="form-error" role="alert">
                      {{ translationFormError }}
                    </p>
                    <p
                      v-else-if="translationTestResult"
                      class="ai-test-result"
                      :class="{
                        'is-success': translationTestResult.ok,
                        'is-error': !translationTestResult.ok,
                      }"
                      role="status"
                    >
                      <CheckCircle2 v-if="translationTestResult.ok" :size="16" />
                      <CircleAlert v-else :size="16" />
                      <span>
                        {{
                          translationTestResult.ok
                            ? t("settings.translation.testSuccess", {
                                latency: translationTestResult.latencyMs,
                              })
                            : translationTestFailureLabel()
                        }}
                      </span>
                    </p>

                    <footer class="ai-assistant-config__actions">
                      <button
                        class="button button--ghost"
                        type="button"
                        :disabled="testingTranslation || savingTranslation"
                        @click="testTranslation"
                      >
                        <LoaderCircle v-if="testingTranslation" class="spinning" :size="16" />
                        <RefreshCw v-else :size="16" />
                        {{
                          testingTranslation
                            ? t("settings.translation.testing")
                            : t("settings.translation.test")
                        }}
                      </button>
                      <button
                        class="button button--primary"
                        type="submit"
                        :disabled="savingTranslation || testingTranslation"
                      >
                        <LoaderCircle v-if="savingTranslation" class="spinning" :size="16" />
                        <Check v-else :size="16" />
                        {{
                          savingTranslation
                            ? t("settings.translation.saving")
                            : t("settings.translation.save")
                        }}
                      </button>
                    </footer>
                  </form>
                </m.div>
              </AnimatePresence>
            </section>

            <section
              v-if="section === 'accessibility'"
              class="ai-assistant-config"
              :class="{
                'is-enabled': aiDraft.enabled,
                'is-expanded': aiConfigExpanded,
              }"
            >
              <header class="ai-assistant-config__header">
                <button
                  class="ai-assistant-config__disclosure"
                  type="button"
                  aria-controls="ai-assistant-config-panel"
                  :aria-expanded="aiConfigExpanded"
                  @click="aiConfigExpanded = !aiConfigExpanded"
                >
                  <span class="ai-assistant-config__mark" aria-hidden="true"><Bot :size="21" /></span>
                  <span class="ai-assistant-config__copy">
                    <span class="eyebrow">{{ t("settings.ai.eyebrow") }}</span>
                    <span class="ai-assistant-config__title">{{ t("settings.ai.title") }}</span>
                    <span class="ai-assistant-config__description">{{ t("settings.ai.description") }}</span>
                  </span>
                  <ChevronDown
                    class="ai-assistant-config__chevron"
                    :class="{ 'is-open': aiConfigExpanded }"
                    :size="18"
                    aria-hidden="true"
                  />
                </button>
                <label
                  class="ai-enable-toggle"
                  :class="{ 'is-disabled': !aiConfigurationReady && !aiDraft.enabled }"
                  :title="!aiConfigurationReady ? aiConfigurationHint : undefined"
                >
                  <span>
                    <strong>{{ aiDraft.enabled ? t("settings.ai.statusOn") : t("settings.ai.statusOff") }}</strong>
                    <small
                      v-if="!aiConfigurationReady"
                      id="ai-enable-hint"
                      :class="{ 'is-blocked': !aiConfigurationReady }"
                    >
                      {{ aiConfigurationHint }}
                    </small>
                  </span>
                  <input
                    v-model="aiDraft.enabled"
                    type="checkbox"
                    :disabled="!aiConfigurationReady && !aiDraft.enabled"
                    :aria-describedby="!aiConfigurationReady ? 'ai-enable-hint' : undefined"
                    @change="resetAITestState"
                  />
                  <i aria-hidden="true"></i>
                </label>
              </header>

              <AnimatePresence :initial="false">
                <m.div
                  v-if="aiConfigExpanded"
                  id="ai-assistant-config-panel"
                  class="settings-disclosure__motion"
                  :transformPagePoint="motionPointFromViewport"
                  :initial="{ height: 0, opacity: 0, y: -8, filter: 'blur(6px)' }"
                  :animate="{ height: 'auto', opacity: 1, y: 0, filter: 'blur(0px)' }"
                  :exit="{ height: 0, opacity: 0, y: -6, filter: 'blur(5px)' }"
                  :transition="DISCLOSURE_TRANSITION"
                >
                  <form class="ai-assistant-config__form" @submit.prevent="saveAIAssistant">
                <div class="ai-config-grid">
                  <label class="ai-field">
                    <span>{{ t("settings.ai.provider") }}</span>
                    <UiSelect
                      v-model="aiDraft.provider"
                      :options="aiProviderOptions"
                      :aria-label="t('settings.ai.provider')"
                      @change="applyAIProvider"
                    />
                  </label>
                  <label class="ai-field">
                    <span>{{ t("settings.ai.model") }}</span>
                    <input
                      v-model="aiDraft.model"
                      autocomplete="off"
                      maxlength="200"
                      :placeholder="t('settings.ai.modelPlaceholder')"
                      @input="resetAITestState"
                    />
                  </label>
                  <label class="ai-field ai-field--wide">
                    <span>{{ t("settings.ai.baseUrl") }}</span>
                    <input
                      v-model="aiDraft.baseUrl"
                      type="url"
                      inputmode="url"
                      autocomplete="off"
                      spellcheck="false"
                      :placeholder="t('settings.ai.baseUrlPlaceholder')"
                      @input="resetAITestState"
                    />
                    <small>{{ t("settings.ai.baseUrlNote") }}</small>
                  </label>
                  <div class="ai-field ai-field--key">
                    <label for="ai-assistant-api-key">{{ t("settings.ai.apiKey") }}</label>
                    <span class="ai-secret">
                      <input
                        id="ai-assistant-api-key"
                        v-model="aiAPIKey"
                        :type="showAIAPIKey ? 'text' : 'password'"
                        autocomplete="new-password"
                        spellcheck="false"
                        :placeholder="aiAPIKeyPlaceholder"
                        @input="onAIKeyInput"
                      />
                      <button
                        type="button"
                        :aria-label="showAIAPIKey ? t('settings.ai.hideKey') : t('settings.ai.showKey')"
                        :title="showAIAPIKey ? t('settings.ai.hideKey') : t('settings.ai.showKey')"
                        @click="showAIAPIKey = !showAIAPIKey"
                      >
                        <EyeOff v-if="showAIAPIKey" :size="16" />
                        <Eye v-else :size="16" />
                      </button>
                    </span>
                    <span class="ai-key-meta">
                      <small :class="{ 'is-configured': aiStoredKeyAvailable }">
                        {{ aiStoredKeyAvailable ? t("settings.ai.apiKeyStored") : t("settings.ai.apiKeyNotStored") }}
                      </small>
                      <button v-if="aiStoredKeyAvailable" type="button" @click="removeSavedAIKey">
                        {{ t("settings.ai.removeKey") }}
                      </button>
                    </span>
                  </div>
                  <div class="ai-field ai-field--thinking">
                    <span class="ai-thinking-title"><BrainCircuit :size="16" /> {{ t("settings.ai.reasoningTitle") }}</span>
                    <div class="ai-thinking-control motion-choice" role="radiogroup" :aria-label="t('settings.ai.reasoningTitle')">
                      <button
                        v-for="option in aiReasoningOptions"
                        :key="option.id"
                        type="button"
                        role="radio"
                        :aria-checked="aiDraft.reasoningEffort === option.id"
                        :class="{ active: aiDraft.reasoningEffort === option.id }"
                        @click="aiDraft.reasoningEffort = option.id; resetAITestState()"
                      >
                        {{ t(option.key) }}
                        <MotionTabSlider
                          :active="aiDraft.reasoningEffort === option.id"
                          layout-id="settings-ai-reasoning-slider"
                          border-radius="var(--radius-sm)"
                          variant="raised"
                        />
                      </button>
                    </div>
                    <small>{{ t("settings.ai.reasoningNote") }}</small>
                  </div>
                </div>

                <fieldset class="ai-feature-settings">
                  <legend>{{ t("settings.ai.featuresTitle") }}</legend>
                  <p>{{ t("settings.ai.featuresDescription") }}</p>
                  <div class="ai-feature-grid">
                    <label class="ai-feature-option">
                      <span class="ai-feature-option__icon"><CalendarClock :size="17" /></span>
                      <span class="ai-feature-option__copy">
                        <strong>{{ t("settings.ai.features.dailySummary") }}</strong>
                        <small>{{ t("settings.ai.features.dailySummaryNote") }}</small>
                      </span>
                      <input v-model="aiDraft.features.dailySummary" type="checkbox" />
                      <i aria-hidden="true"></i>
                    </label>
                    <label class="ai-feature-option">
                      <span class="ai-feature-option__icon"><FileText :size="17" /></span>
                      <span class="ai-feature-option__copy">
                        <strong>{{ t("settings.ai.features.autoSummary") }}</strong>
                        <small>{{ t("settings.ai.features.autoSummaryNote") }}</small>
                      </span>
                      <input v-model="aiDraft.features.autoSummary" type="checkbox" />
                      <i aria-hidden="true"></i>
                    </label>
                    <label class="ai-feature-option">
                      <span class="ai-feature-option__icon"><PenLine :size="17" /></span>
                      <span class="ai-feature-option__copy">
                        <strong>{{ t("settings.ai.features.polish") }}</strong>
                        <small>{{ t("settings.ai.features.polishNote") }}</small>
                      </span>
                      <input v-model="aiDraft.features.polish" type="checkbox" />
                      <i aria-hidden="true"></i>
                    </label>
                    <label class="ai-feature-option">
                      <span class="ai-feature-option__icon"><Languages :size="17" /></span>
                      <span class="ai-feature-option__copy">
                        <strong>{{ t("settings.ai.features.translate") }}</strong>
                        <small>{{ t("settings.ai.features.translateNote") }}</small>
                      </span>
                      <input v-model="aiDraft.features.translate" type="checkbox" />
                      <i aria-hidden="true"></i>
                    </label>
                    <label class="ai-feature-option">
                      <span class="ai-feature-option__icon"><ShieldBan :size="17" /></span>
                      <span class="ai-feature-option__copy">
                        <strong>{{ t("settings.ai.features.spamFilter") }}</strong>
                        <small>{{ t("settings.ai.features.spamFilterNote") }}</small>
                      </span>
                      <input v-model="aiDraft.features.spamFilter" type="checkbox" />
                      <i aria-hidden="true"></i>
                    </label>
                    <label class="ai-feature-option">
                      <span class="ai-feature-option__icon"><Paperclip :size="17" /></span>
                      <span class="ai-feature-option__copy">
                        <strong>{{ t("settings.ai.features.attachmentFilter") }}</strong>
                        <small>{{ t("settings.ai.features.attachmentFilterNote") }}</small>
                      </span>
                      <input v-model="aiDraft.features.attachmentFilter" type="checkbox" />
                      <i aria-hidden="true"></i>
                    </label>
                  </div>
                </fieldset>

                <div class="ai-config-security">
                  <LockKeyhole :size="16" />
                  <p>{{ t("settings.ai.securityNote") }}</p>
                </div>

                <p v-if="aiFormError" class="form-error" role="alert">{{ aiFormError }}</p>
                <p
                  v-else-if="aiTestResult"
                  class="ai-test-result"
                  :class="{ 'is-success': aiTestResult.ok, 'is-error': !aiTestResult.ok }"
                  role="status"
                >
                  <CheckCircle2 v-if="aiTestResult.ok" :size="16" />
                  <CircleAlert v-else :size="16" />
                  <span>
                    {{
                      aiTestResult.ok
                        ? t("settings.ai.testSuccess", { model: aiTestResult.model, latency: aiTestResult.latencyMs })
                        : aiTestResult.message || t("settings.ai.testFailed")
                    }}
                  </span>
                </p>

                <footer class="ai-assistant-config__actions">
                  <button class="button button--ghost" type="button" :disabled="testingAI || savingAI" @click="testAIAssistant">
                    <LoaderCircle v-if="testingAI" class="spinning" :size="16" />
                    <RefreshCw v-else :size="16" />
                    {{ testingAI ? t("settings.ai.testing") : t("settings.ai.test") }}
                  </button>
                  <button class="button button--primary" type="submit" :disabled="savingAI || testingAI">
                    <LoaderCircle v-if="savingAI" class="spinning" :size="16" />
                    <Check v-else :size="16" />
                    {{ savingAI ? t("settings.ai.saving") : t("settings.ai.save") }}
                  </button>
                </footer>
                  </form>
                </m.div>
              </AnimatePresence>
            </section>

            <template v-if="section === 'access'">
            <section v-if="standaloneTCPSupported" class="standalone-tcp">
              <div class="section-heading section-heading--list">
                <div>
                  <h3>{{ t("settings.access.standaloneTCP.title") }}</h3>
                  <p>{{ t("settings.access.standaloneTCP.description") }}</p>
                </div>
                <span
                  class="standalone-tcp__state"
                  :class="{ 'is-active': accessTransportAvailable }"
                >{{ accessTransportAvailable ? t("settings.access.standaloneTCP.configured") : t("settings.access.standaloneTCP.disabled") }}</span>
              </div>
              <div
                class="inline-notice standalone-tcp__notice"
                :class="{ 'is-warning': !accessTransportAvailable }"
              >
                <Unplug :size="18" />
                <p v-if="accessEndpointsReady">
                  {{ t("settings.access.standaloneTCP.configuredDetail", { origin: standaloneTCPOrigin }) }}
                </p>
                <p v-else-if="accessTransportAvailable">
                  {{ standaloneTCPAdministrator && standaloneTCPLoading ? t("settings.access.standaloneTCP.loading") : t("settings.access.standaloneTCP.configured") }}
                </p>
                <p v-else>
                  <strong>{{ t("settings.access.standaloneTCP.disabled") }}</strong>
                  {{ t("settings.access.standaloneTCP.disabledDetail", { reason: standaloneTCPStatusReason }) }}
                </p>
              </div>
              <form
                v-if="standaloneTCPAdministrator"
                class="standalone-tcp__form"
                @submit.prevent="saveStandaloneTCPConfig"
              >
                <label>
                  <span>{{ t("settings.access.standaloneTCP.address") }}</span>
                  <input
                    v-model="standaloneTCPBindAddress"
                    type="text"
                    inputmode="url"
                    autocomplete="off"
                    spellcheck="false"
                    placeholder="127.0.0.1"
                    :disabled="standaloneTCPSaving"
                  />
                </label>
                <label>
                  <span>{{ t("settings.access.standaloneTCP.port") }}</span>
                  <input
                    v-model="standaloneTCPPort"
                    type="number"
                    inputmode="numeric"
                    min="1"
                    max="65535"
                    placeholder="8787"
                    :disabled="standaloneTCPSaving"
                  />
                </label>
                <div class="standalone-tcp__actions">
                  <button
                    class="button button--primary button--compact"
                    type="submit"
                    :disabled="standaloneTCPSaving || standaloneTCPLoading"
                  >
                    <LoaderCircle v-if="standaloneTCPSaving" :size="15" class="spinning" />
                    <ServerCog v-else :size="15" />
                    {{ standaloneTCPSaving ? t("common.saving") : t("settings.access.standaloneTCP.apply") }}
                  </button>
                  <button
                    class="button button--danger-quiet button--compact"
                    type="button"
                    :disabled="standaloneTCPSaving || !standaloneTCPCapability?.enabled"
                    @click="disableStandaloneTCPConfig"
                  >
                    <Unplug :size="15" />
                    {{ t("settings.access.standaloneTCP.disable") }}
                  </button>
                </div>
              </form>
              <p v-else class="standalone-tcp__hint">
                {{ t("settings.access.standaloneTCP.adminOnly") }}
              </p>
              <p v-if="standaloneTCPError" class="form-error" role="alert">
                {{ standaloneTCPError }}
                <button
                  v-if="!standaloneTCPLoaded"
                  class="button button--quiet button--compact"
                  type="button"
                  @click="loadStandaloneTCPConfig(true)"
                >{{ t("settings.access.standaloneTCP.retry") }}</button>
              </p>
              <div v-if="accessEndpointsReady" class="standalone-tcp__endpoints">
                <div>
                  <span>{{ t("settings.access.standaloneTCP.restEndpoint") }}</span>
                  <code>{{ accessEndpointBase }}/api/v1</code>
                  <button
                    class="icon-button"
                    type="button"
                    :aria-label="t('settings.access.copyAddress')"
                    @click="copyEndpoint('/api/v1')"
                  ><Copy :size="15" /></button>
                </div>
                <div>
                  <span>MCP</span>
                  <code>{{ accessMCPEndpoint }}</code>
                  <button
                    class="icon-button"
                    type="button"
                    :aria-label="t('settings.access.copyAddress')"
                    @click="copyEndpoint('/mcp')"
                  ><Copy :size="15" /></button>
                </div>
                <p v-if="standaloneTCPUsesAllInterfaces" class="standalone-tcp__warning">
                  <CircleAlert :size="15" />
                  {{ t("settings.access.standaloneTCP.wildcardWarning") }}
                </p>
              </div>
            </section>

            <div class="section-heading">
              <div><h3>{{ t("settings.access.tiersTitle") }}</h3><p>{{ t("settings.access.tiersDescription") }}</p></div>
              <button class="button button--primary button--compact" type="button" :disabled="!accessEndpointsReady" @click="grantDialog = true"><Plus :size="16" /> {{ t("settings.access.createGrant") }}</button>
            </div>
            <div
              class="permission-showcase"
              role="radiogroup"
              :aria-label="t('settings.access.tiersTitle')"
            >
              <article
                class="permission-card permission-card--basic"
                :class="{ 'is-selected': selectedGrantTier === 'BASIC' }"
              >
                <span class="permission-card__count" aria-hidden="true">{{ activeGrantCounts.BASIC }}</span>
                <span class="permission-card__icon"><Eye :size="21" /></span><div><p>{{ t("settings.access.basic.label") }}</p><h3>{{ t("tiers.basic") }}</h3><strong>{{ t("settings.access.basic.summary") }}</strong></div>
                <ul><li><Check :size="14" /> {{ t("settings.access.basic.feature1") }}</li><li><Check :size="14" /> {{ t("settings.access.basic.feature2") }}</li><li><span></span> {{ t("settings.access.basic.feature3") }}</li></ul>
                <button
                  class="permission-card__control"
                  type="button"
                  role="radio"
                  :aria-checked="selectedGrantTier === 'BASIC'"
                  :aria-label="grantTierFilterLabel('BASIC')"
                  @click="selectedGrantTier = 'BASIC'"
                ></button>
              </article>
              <article
                class="permission-card permission-card--advanced"
                :class="{ 'is-selected': selectedGrantTier === 'ADVANCED' }"
              >
                <span class="permission-card__count" aria-hidden="true">{{ activeGrantCounts.ADVANCED }}</span>
                <span class="permission-card__icon"><WandSparkles :size="21" /></span><div><p>{{ t("settings.access.advanced.label") }}</p><h3>{{ t("tiers.advanced") }}</h3><strong>{{ t("settings.access.advanced.summary") }}</strong></div>
                <ul><li><Check :size="14" /> {{ t("settings.access.advanced.feature1") }}</li><li><Check :size="14" /> {{ t("settings.access.advanced.feature2") }}</li><li><span></span> {{ t("settings.access.advanced.feature3") }}</li></ul>
                <button
                  class="permission-card__control"
                  type="button"
                  role="radio"
                  :aria-checked="selectedGrantTier === 'ADVANCED'"
                  :aria-label="grantTierFilterLabel('ADVANCED')"
                  @click="selectedGrantTier = 'ADVANCED'"
                ></button>
              </article>
              <article
                class="permission-card permission-card--complete"
                :class="{ 'is-selected': selectedGrantTier === 'COMPLETE' }"
              >
                <span class="permission-card__count" aria-hidden="true">{{ activeGrantCounts.COMPLETE }}</span>
                <span class="permission-card__icon"><ShieldAlert :size="21" /></span><div><p>{{ t("settings.access.complete.label") }}</p><h3>{{ t("tiers.complete") }}</h3><strong>{{ t("settings.access.complete.summary") }}</strong></div>
                <ul><li><Check :size="14" /> {{ t("settings.access.complete.feature1") }}</li><li><Check :size="14" /> {{ t("settings.access.complete.feature2") }}</li><li><LockKeyhole :size="13" /> {{ t("settings.access.complete.feature3") }}</li></ul>
                <button
                  class="permission-card__control"
                  type="button"
                  role="radio"
                  :aria-checked="selectedGrantTier === 'COMPLETE'"
                  :aria-label="grantTierFilterLabel('COMPLETE')"
                  @click="selectedGrantTier = 'COMPLETE'"
                ></button>
              </article>
            </div>

            <div class="section-heading section-heading--list">
              <div><h3>{{ t("settings.access.grantsTitle") }}</h3><p>{{ selectedGrantTierSummary }}</p></div>
            </div>
            <div v-if="selectedGrantTierGrants.length" class="grant-list">
              <article v-for="grant in selectedGrantTierGrants" :key="grant.id" class="grant-row">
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
            <div v-else-if="activeGrants.length" class="module-empty module-empty--bordered">
              <KeyRound :size="27" /><p>{{ t("settings.access.noTierGrants") }}</p>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <KeyRound :size="27" /><h3>{{ t("settings.access.noGrantsTitle") }}</h3><p>{{ t("settings.access.noGrantsBody") }}</p>
              <button class="button button--soft" type="button" :disabled="!accessEndpointsReady" @click="grantDialog = true"><Plus :size="16" /> {{ t("settings.access.createFirstGrant") }}</button>
            </div>
            <div v-if="!standaloneTCPSupported" class="inline-notice inline-notice--soft"><ServerCog :size="18" /><p>{{ t("settings.access.transportNotice") }}</p></div>

            <div class="section-heading section-heading--list access-api-heading">
              <div>
                <h3>{{ t("settings.access.apiTitle") }}</h3>
                <p>{{ t("settings.access.apiDescription") }}</p>
              </div>
              <span class="api-version">v1</span>
            </div>
            <div class="api-base-card">
              <div v-if="accessEndpointsReady"><span>{{ t("settings.access.localBaseUrl") }}</span><code>{{ accessEndpointBase }}/api/v1</code></div>
              <button class="button button--soft button--compact" type="button" :disabled="!accessEndpointsReady" @click="copyEndpoint('/api/v1')">{{ t("settings.access.copyAddress") }}</button>
              <button class="button button--quiet button--compact" type="button" :disabled="!accessEndpointsReady" @click="openAPIReference"><FileKey2 :size="15" /> {{ t("settings.access.openapi") }}</button>
            </div>
            <div class="section-heading section-heading--list"><div><h3>{{ t("settings.access.tokensTitle") }}</h3><p>{{ t("settings.access.tokensDescription") }}</p></div><button class="button button--primary button--compact" type="button" :disabled="!accessEndpointsReady" @click="tokenDialog = true"><Plus :size="16" /> {{ t("settings.access.generateToken") }}</button></div>
            <div v-if="state.apiTokens.filter((item) => item.status === 'active').length" class="token-list">
              <article v-for="token in state.apiTokens.filter((item) => item.status === 'active')" :key="token.id" class="token-row">
                <span><KeyRound :size="17" /></span><div><strong>{{ token.name }}</strong><p><code>{{ token.prefix }}…</code> · {{ t("settings.access.tokenScopes", { count: token.scopes.length }) }} · {{ token.lastUsedAt ? t("settings.access.lastUsed", { time: relativeTime(token.lastUsedAt) }) : t("settings.access.neverUsed") }}</p></div>
                <button class="icon-button icon-button--danger" type="button" :aria-label="t('settings.access.revokeToken')" @click="revokeToken(token.id)"><Trash2 :size="16" /></button>
              </article>
            </div>
            <div v-else class="token-empty"><KeyRound :size="22" /><p>{{ t("settings.access.noTokens") }}</p></div>
            <div class="section-heading section-heading--list"><div><h3>{{ t("settings.access.resourcesTitle") }}</h3><p>{{ t("settings.access.resourcesDescription") }}</p></div></div>
            <div class="endpoint-table">
              <button v-for="[method, path, description] in endpoints" :key="path + method" type="button" :disabled="!accessEndpointsReady" @click="copyEndpoint(path.replace(/\{.*?\}/g, 'id'))">
                <span class="method-badge">{{ method }}</span><code>{{ path }}</code><span>{{ description }}</span><ChevronRight class="directional-icon" :size="15" />
              </button>
            </div>
            <div class="api-contract-grid">
              <article><span>01</span><h3>{{ t("settings.access.contracts.cursorTitle") }}</h3><p>{{ t("settings.access.contracts.cursorBefore") }} <code>nextCursor</code>{{ t("settings.access.contracts.cursorAfter") }}</p></article>
              <article><span>02</span><h3>{{ t("settings.access.contracts.idempotencyTitle") }}</h3><p>{{ t("settings.access.contracts.idempotencyBefore") }} <code>Idempotency-Key</code>{{ t("settings.access.contracts.idempotencyAfter") }}</p></article>
              <article><span>03</span><h3>{{ t("settings.access.contracts.errorTitle") }}</h3><p><code>error.code</code>, <code>message</code>, <code>details</code> {{ t("settings.access.contracts.errorAfter") }}</p></article>
            </div>
            </template>
            <template v-else>
              <AttachmentCollectionPanel />
              <section class="appearance-section signature-editor">
                <h3>{{ t("settings.writing.signatureTitle") }}</h3>
                <label>
                  <span class="sr-only">{{ t("settings.writing.signatureTitle") }}</span>
                  <textarea
                    v-model="signatureDraft"
                    rows="7"
                    maxlength="4000"
                    :placeholder="t('settings.writing.placeholder')"
                  ></textarea>
                </label>
                <footer>
                  <small>{{ signatureDraft.length }} / 4000</small>
                  <button
                    class="button button--primary button--compact"
                    type="button"
                    :disabled="savingSignature || signatureDraft === state.mailSignature"
                    @click="saveSignature"
                  >
                    <LoaderCircle v-if="savingSignature" :size="15" class="spinning" />
                    <Check v-else :size="15" />
                    {{ savingSignature ? t("common.saving") : t("settings.writing.save") }}
                  </button>
                </footer>
              </section>
            </template>
          </div>

          <div v-else-if="section === 'security'" key="security" class="settings-panel">
            <section v-if="gatewayPasswordAvailable" class="appearance-section gateway-password-section">
              <div class="appearance-section__heading">
                <div>
                  <h3>{{ t("settings.security.gatewayPassword.title") }}</h3>
                  <p>{{ t("settings.security.gatewayPassword.description") }}</p>
                </div>
              </div>
              <form class="gateway-password-form" @submit.prevent="saveGatewayPassword">
                <label>
                  <span>{{ t("settings.security.gatewayPassword.new") }}</span>
                  <input
                    v-model="gatewayPassword"
                    type="password"
                    minlength="6"
                    maxlength="72"
                    autocomplete="new-password"
                    :disabled="savingGatewayPassword"
                  />
                </label>
                <label>
                  <span>{{ t("settings.security.gatewayPassword.confirm") }}</span>
                  <input
                    v-model="gatewayPasswordConfirmation"
                    type="password"
                    minlength="6"
                    maxlength="72"
                    autocomplete="new-password"
                    :disabled="savingGatewayPassword"
                  />
                </label>
                <p v-if="gatewayPasswordError" class="form-error" role="alert">{{ gatewayPasswordError }}</p>
                <button
                  class="button button--primary button--compact"
                  type="submit"
                  :disabled="savingGatewayPassword || !gatewayPassword || !gatewayPasswordConfirmation"
                >
                  <LoaderCircle v-if="savingGatewayPassword" :size="15" class="spinning" />
                  <KeyRound v-else :size="15" />
                  {{ t("settings.security.gatewayPassword.save") }}
                </button>
              </form>
            </section>
            <section class="settings-intro settings-intro--pin">
              <div>
                <p class="eyebrow">{{ t("settings.security.eyebrow") }}</p>
                <h2>{{ t("settings.security.title") }}</h2>
                <p>{{ t("settings.security.description") }}</p>
              </div>
              <span class="pin-settings-state" :class="{ 'is-active': state.pinConfigured }">
                <LockKeyhole :size="19" />
                <span><small>{{ t("settings.security.currentStatus") }}</small><strong>{{ state.pinConfigured ? activePinStatusLabel : t("settings.security.notEnabled") }}</strong></span>
              </span>
            </section>

            <section class="appearance-section recovery-code-section" aria-labelledby="settings-recovery-code-title">
              <div class="appearance-section__heading">
                <div>
                  <h3 id="settings-recovery-code-title">{{ t("settings.security.recovery.title") }}</h3>
                  <p>{{ t("settings.security.recovery.description") }}</p>
                </div>
                <span
                  class="recovery-code-status"
                  :class="{ 'is-active': recoveryCodeConfigured }"
                  aria-live="polite"
                >
                  <LoaderCircle v-if="recoveryCodeLoading" :size="13" class="spinning" />
                  <ShieldCheck v-else :size="13" />
                  {{
                    recoveryCodeLoading
                      ? t("settings.security.recovery.checking")
                      : recoveryCodeConfigured
                        ? t("settings.security.recovery.configured")
                        : t("settings.security.recovery.notConfigured")
                  }}
                </span>
              </div>

              <div v-if="recoveryCodeResult" class="recovery-code-secret">
                <div>
                  <strong>{{ t("settings.security.recovery.issuedTitle") }}</strong>
                  <code>{{ recoveryCodeResult }}</code>
                </div>
                <button
                  class="icon-button"
                  type="button"
                  :aria-label="recoveryCodeCopied ? t('settings.security.recovery.copied') : t('settings.security.recovery.copy')"
                  :title="recoveryCodeCopied ? t('settings.security.recovery.copied') : t('settings.security.recovery.copy')"
                  @click="copyPasswordRecoveryCode"
                >
                  <Check v-if="recoveryCodeCopied" :size="17" />
                  <Copy v-else :size="17" />
                </button>
                <p>
                  <LockKeyhole :size="14" />
                  {{
                    recoveryCodeCopied
                      ? t("settings.security.recovery.copied")
                      : t("settings.security.recovery.issuedNote")
                  }}
                </p>
                <button
                  class="button button--primary button--compact"
                  type="button"
                  @click="recoveryCodeResult = ''"
                >
                  {{ t("settings.security.recovery.hide") }}
                </button>
              </div>

              <form v-else class="recovery-code-form" @submit.prevent="rotatePasswordRecoveryCode">
                <label>
                  <span>{{ t("settings.security.recovery.currentPassword") }}</span>
                  <input
                    v-model="recoveryPassword"
                    type="password"
                    autocomplete="current-password"
                    maxlength="72"
                    :placeholder="t('settings.security.recovery.currentPasswordPlaceholder')"
                    :disabled="rotatingRecoveryCode"
                  />
                </label>
                <button
                  class="button button--primary"
                  type="submit"
                  :disabled="rotatingRecoveryCode || !recoveryPassword"
                >
                  <LoaderCircle v-if="rotatingRecoveryCode" :size="15" class="spinning" />
                  <RefreshCw v-else :size="15" />
                  {{
                    recoveryCodeConfigured
                      ? t("settings.security.recovery.rotate")
                      : t("settings.security.recovery.generate")
                  }}
                </button>
              </form>
              <p v-if="recoveryCodeError" class="form-error" role="alert">{{ recoveryCodeError }}</p>
            </section>

            <section class="appearance-section security-content-policy">
              <div class="appearance-section__heading">
                <div>
                  <h3>{{ t("settings.security.content.title") }}</h3>
                  <p>{{ t("settings.security.content.description") }}</p>
                </div>
              </div>
              <div
                class="mail-delete-mode-grid security-content-policy__grid motion-choice"
                role="radiogroup"
                :aria-label="t('settings.security.content.ariaLabel')"
                :aria-busy="Boolean(updatingContentPolicy)"
              >
                <button
                  v-for="mode in contentPolicies"
                  :key="mode.id"
                  type="button"
                  role="radio"
                  :aria-checked="state.mailContentPolicy === mode.id"
                  :class="{ active: state.mailContentPolicy === mode.id }"
                  :disabled="Boolean(updatingContentPolicy)"
                  @click="chooseContentPolicy(mode.id)"
                >
                  <span class="mail-delete-mode__icon">
                    <component :is="mode.icon" :size="17" />
                  </span>
                  <span>
                    <strong>{{ mode.label }}</strong>
                    <small>{{ mode.note }}</small>
                  </span>
                  <LoaderCircle
                    v-if="updatingContentPolicy === mode.id"
                    class="spinning"
                    :size="17"
                  />
                  <CheckCircle2
                    v-else-if="state.mailContentPolicy === mode.id"
                    :size="17"
                  />
                  <MotionTabSlider
                    :active="state.mailContentPolicy === mode.id"
                    layout-id="settings-content-policy-slider"
                    border-radius="var(--radius-md)"
                    variant="soft"
                  />
                </button>
              </div>
              <p class="security-content-policy__note">
                <LockKeyhole :size="14" />
                {{ t("settings.security.content.sanitizationNote") }}
              </p>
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

                  <fieldset
                    class="pin-timeout-field"
                    :class="{ 'is-auto-lock-off': !pinAutoLockEnabled }"
                  >
                    <legend class="sr-only">{{ t("settings.security.lockAfterInactivity") }}</legend>
                    <div class="pin-timeout-field__header">
                      <span class="pin-timeout-field__label">
                        <Timer :size="14" /> {{ t("settings.security.lockAfterInactivity") }}
                      </span>
                      <label class="pin-auto-lock-toggle">
                        <span class="sr-only">{{ t("settings.security.lockAfterInactivity") }}</span>
                        <input
                          v-model="pinAutoLockEnabled"
                          type="checkbox"
                          :disabled="savingPIN || changingPIN"
                          aria-describedby="pin-auto-lock-hint"
                        />
                        <i aria-hidden="true"></i>
                      </label>
                    </div>
                    <p id="pin-auto-lock-hint" class="pin-timeout-field__hint">
                      {{
                        pinAutoLockEnabled
                          ? t("settings.security.autoLock.on")
                          : t("settings.security.autoLock.off")
                      }}
                    </p>
                    <div class="pin-timeout-options motion-choice">
                      <button
                        v-for="option in pinTimeoutOptions"
                        :key="option.value"
                        type="button"
                        :class="{ active: pinTimeout === option.value }"
                        :aria-pressed="pinTimeout === option.value"
                        :disabled="savingPIN || changingPIN || !pinAutoLockEnabled"
                        @click="pinTimeout = option.value"
                      >
                        {{ option.label }}
                        <MotionTabSlider
                          :active="pinTimeout === option.value"
                          layout-id="settings-pin-timeout-slider"
                          border-radius="var(--radius-sm)"
                          variant="raised"
                        />
                      </button>
                    </div>
                  </fieldset>

                  <p v-if="pinFormError" class="pin-settings-form__error" role="alert">{{ pinFormError }}</p>
                  <div class="pin-settings-form__actions">
                    <label
                      class="pin-logo-lock-option"
                      :class="{ 'is-disabled': !state.pinConfigured }"
                      :title="state.pinConfigured ? undefined : t('settings.security.logoLock.requiresPin')"
                    >
                      <LockKeyhole class="pin-logo-lock-option__icon" :size="15" aria-hidden="true" />
                      <span>{{ t("settings.security.logoLock.toggle") }}</span>
                      <input
                        type="checkbox"
                        :checked="logoLockEnabled"
                        :disabled="!state.pinConfigured || savingLogoLock"
                        :aria-describedby="state.pinConfigured ? undefined : 'pin-logo-lock-hint'"
                        @change="updateLogoLock"
                      />
                      <i aria-hidden="true"></i>
                    </label>
                    <span id="pin-logo-lock-hint" class="sr-only">
                      {{ t("settings.security.logoLock.requiresPin") }}
                    </span>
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
              <div class="settings-intro__actions">
                <button
                  class="button button--soft"
                  type="button"
                  :disabled="!state.backups.length || Boolean(restoringBackup)"
                  :aria-expanded="restoreChooserOpen"
                  aria-controls="backup-restore-chooser"
                  @click="toggleRestoreChooser"
                >
                  <History :size="17" /> {{ t("settings.backups.restore") }}
                </button>
                <button class="button button--primary" type="button" :disabled="creatingBackup" @click="createBackup"><DatabaseBackup :size="17" /> {{ creatingBackup ? t("settings.backups.creating") : t("settings.backups.create") }}</button>
              </div>
            </section>
            <div v-if="restoreChooserOpen && state.backups.length" id="backup-restore-chooser" class="backup-restore-chooser">
              <header>
                <strong>{{ t("settings.backups.restoreChooserTitle") }}</strong>
                <small>{{ t("settings.backups.restoreChooserHint") }}</small>
              </header>
              <div class="backup-restore-chooser__list" role="radiogroup" :aria-label="t('settings.backups.restoreChooserTitle')">
                <button
                  v-for="backup in state.backups"
                  :key="backup.filename"
                  class="backup-restore-chooser__option"
                  :class="{ 'is-selected': restoreCandidateFilename === backup.filename }"
                  type="button"
                  role="radio"
                  :aria-checked="restoreCandidateFilename === backup.filename"
                  @click="restoreCandidateFilename = backup.filename"
                >
                  <span class="backup-restore-chooser__icon"><ArchiveRestore :size="16" /></span>
                  <span class="backup-restore-chooser__copy">
                    <strong>{{ backup.filename }}</strong>
                    <small>{{ dateTime(backup.createdAt) }} · {{ fileSize(backup.size) }}</small>
                  </span>
                  <CheckCircle2 v-if="restoreCandidateFilename === backup.filename" :size="16" />
                </button>
              </div>
              <div v-if="restoreCandidate()" class="backup-confirm" role="alert">
                <span class="backup-confirm__icon"><ArchiveRestore :size="16" /></span>
                <div class="backup-confirm__copy">
                  <strong>{{ t("settings.backups.restoreConfirmTitle") }}</strong>
                  <p>{{ t("settings.backups.restoreConfirmBody") }}</p>
                </div>
                <div class="backup-confirm__actions">
                  <button class="button button--ghost button--compact" type="button" :disabled="Boolean(restoringBackup)" @click="restoreCandidateFilename = ''">{{ t("actions.cancel") }}</button>
                  <button
                    class="button button--danger-solid button--compact"
                    type="button"
                    :disabled="Boolean(restoringBackup)"
                    @click="restoreSelectedCandidate"
                  >
                    <LoaderCircle v-if="restoringBackup === restoreCandidateFilename" :size="14" class="spinning" />
                    <ArchiveRestore v-else :size="14" /> {{ t("settings.backups.confirmRestore") }}
                  </button>
                </div>
              </div>
            </div>
            <div v-if="!state.backups.length" class="backup-warning">
              <span><CircleAlert :size="20" /></span><div><strong>{{ t("settings.backups.emptyTitle") }}</strong><p>{{ t("settings.backups.emptyBody") }}</p></div>
            </div>
            <div v-if="state.backups.length" class="backup-grid">
              <article v-for="backup in state.backups" :key="backup.filename" class="backup-card">
                <header><span class="backup-card__icon"><DatabaseBackup :size="21" /></span><span v-if="backup.verified" class="verified-badge"><CheckCircle2 :size="13" /> {{ t("settings.backups.verified") }}</span></header>
                <h3>{{ backup.filename }}</h3>
                <p>{{ dateTime(backup.createdAt) }}</p>
                <dl><div><dt>{{ t("settings.backups.size") }}</dt><dd>{{ fileSize(backup.size) }}</dd></div><div><dt>{{ t("settings.backups.encryption") }}</dt><dd>SQLCipher</dd></div></dl>
                <code>SHA-256 {{ backup.checksum.slice(0, 16) }}…</code>
                <footer>
                  <button class="button button--ghost button--compact" type="button" :disabled="verifyingBackup === backup.filename" @click="verifyBackup(backup)"><RefreshCw :size="14" :class="{ spinning: verifyingBackup === backup.filename }" /> {{ t("settings.backups.verify") }}</button>
                  <button class="button button--soft button--compact" type="button" :disabled="Boolean(restoringBackup)" @click="downloadBackup(backup)"><Download :size="14" /> {{ t("settings.backups.download") }}</button>
                  <button class="button button--danger-quiet button--compact" type="button" :disabled="Boolean(restoringBackup)" @click="openRestoreConfirm(backup)"><History :size="14" /> {{ t("settings.backups.restore") }}</button>
                  <button class="button button--danger-quiet button--compact backup-card__delete" type="button" :disabled="Boolean(restoringBackup) || deletingBackup === backup.filename" @click="openDeleteConfirm(backup)"><Trash2 :size="14" /> {{ t("settings.backups.delete") }}</button>
                </footer>
                <div v-if="confirmRestoreFilename === backup.filename" class="backup-confirm" role="alert">
                  <span class="backup-confirm__icon"><ArchiveRestore :size="16" /></span>
                  <div class="backup-confirm__copy">
                    <strong>{{ t("settings.backups.restoreConfirmTitle") }}</strong>
                    <p>{{ t("settings.backups.restoreConfirmBody") }}</p>
                  </div>
                  <div class="backup-confirm__actions">
                    <button class="button button--ghost button--compact" type="button" :disabled="Boolean(restoringBackup)" @click="confirmRestoreFilename = ''">{{ t("actions.cancel") }}</button>
                    <button
                      class="button button--danger-solid button--compact"
                      type="button"
                      :disabled="Boolean(restoringBackup)"
                      @click="restoreFromBackup(backup)"
                    >
                      <LoaderCircle v-if="restoringBackup === backup.filename" :size="14" class="spinning" />
                      <ArchiveRestore v-else :size="14" /> {{ t("settings.backups.confirmRestore") }}
                    </button>
                  </div>
                </div>
                <div v-if="confirmDeleteFilename === backup.filename" class="backup-confirm" role="alert">
                  <span class="backup-confirm__icon"><Trash2 :size="16" /></span>
                  <div class="backup-confirm__copy">
                    <strong>{{ t("settings.backups.deleteConfirmTitle") }}</strong>
                    <p>{{ t("settings.backups.deleteConfirmBody") }}</p>
                  </div>
                  <div class="backup-confirm__actions">
                    <button class="button button--ghost button--compact" type="button" :disabled="deletingBackup === backup.filename" @click="confirmDeleteFilename = ''">{{ t("actions.cancel") }}</button>
                    <button
                      class="button button--danger-solid button--compact"
                      type="button"
                      :disabled="deletingBackup === backup.filename"
                      @click="deleteBackup(backup)"
                    >
                      <LoaderCircle v-if="deletingBackup === backup.filename" :size="14" class="spinning" />
                      <Trash2 v-else :size="14" /> {{ t("settings.backups.confirmDelete") }}
                    </button>
                  </div>
                </div>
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
            <section class="settings-intro settings-intro--audit">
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

          <div v-else-if="section === 'appearance'" key="appearance" class="settings-panel">
            <section class="settings-intro settings-intro--appearance">
              <div><p class="eyebrow">{{ t("settings.appearance.eyebrow") }}</p><h2>{{ t("settings.appearance.title") }}</h2><p>{{ t("settings.appearance.description") }}</p></div>
              <Palette :size="36" />
            </section>
            <div class="appearance-section">
              <h3>{{ t("settings.appearance.modeTitle") }}</h3>
              <div class="theme-grid motion-choice">
                <button v-for="option in [{ id: 'light', label: t('settings.appearance.themes.light'), note: t('settings.appearance.themes.lightNote'), icon: Sun }, { id: 'dark', label: t('settings.appearance.themes.dark'), note: t('settings.appearance.themes.darkNote'), icon: Moon }, { id: 'system', label: t('settings.appearance.themes.system'), note: t('settings.appearance.themes.systemNote'), icon: MonitorCog }]" :key="option.id" type="button" :class="{ active: theme === option.id }" @click="theme = option.id as ThemeMode">
                  <span class="theme-preview" :class="`theme-preview--${option.id}`"><i></i><b></b><em></em></span>
                  <span><component :is="option.icon" :size="17" /><strong>{{ option.label }}</strong><small>{{ option.note }}</small></span>
                  <CheckCircle2 v-if="theme === option.id" :size="18" />
                  <MotionTabSlider
                    :active="theme === option.id"
                    layout-id="settings-theme-slider"
                    border-radius="var(--radius-md)"
                    variant="soft"
                  />
                </button>
              </div>
            </div>
            <div class="appearance-section">
              <div class="appearance-section__heading">
                <div>
                  <h3>{{ t("settings.appearance.scaleTitle") }}</h3>
                  <p>{{ t("settings.appearance.scaleNote") }}</p>
                </div>
                <div class="interface-scale-actions">
                  <output class="appearance-section__value interface-scale-value">
                    {{ interfaceScale }}%
                  </output>
                  <button
                    class="icon-button interface-scale-reset"
                    type="button"
                    :disabled="interfaceScale === INTERFACE_SCALE_DEFAULT"
                    :aria-label="t('settings.appearance.scaleReset')"
                    :title="t('settings.appearance.scaleReset')"
                    @click="interfaceScale = INTERFACE_SCALE_DEFAULT"
                  >
                    <RotateCcw :size="15" />
                  </button>
                </div>
              </div>
              <div class="background-range-grid interface-scale-grid">
                <label>
                  <span class="interface-scale-bounds" aria-hidden="true">
                    <span
                      v-for="stop in interfaceScaleStops"
                      :key="stop.value"
                      :style="{ '--scale-stop': `${stop.progress}%` }"
                    >
                      {{ stop.value }}%
                    </span>
                  </span>
                  <input
                    id="settings-interface-scale"
                    v-model.number="interfaceScale"
                    type="range"
                    :min="INTERFACE_SCALE_MIN"
                    :max="INTERFACE_SCALE_MAX"
                    :step="INTERFACE_SCALE_STEP"
                    :aria-label="t('settings.appearance.scaleTitle')"
                    :aria-valuetext="`${interfaceScale}%`"
                    :style="{ '--range-progress': `${interfaceScaleProgress}%` }"
                  />
                </label>
              </div>
            </div>
            <div class="appearance-section">
              <div class="appearance-section__heading">
                <div>
                  <h3>{{ t("settings.appearance.accentTitle") }}</h3>
                  <p>{{ t("settings.appearance.accentNote") }}</p>
                </div>
                <span class="appearance-section__value">{{ accentColor.toUpperCase() }}</span>
              </div>
              <div class="accent-picker-row">
                <div class="accent-swatches" role="group" :aria-label="t('settings.appearance.accentTitle')">
                  <button
                    v-for="preset in accentPresets"
                    :key="preset.label"
                    type="button"
                    class="accent-swatch"
                    :class="{ active: accentIsActive(preset.color) }"
                    :style="{ '--swatch-color': preset.swatch }"
                    :aria-label="preset.label"
                    :aria-pressed="accentIsActive(preset.color)"
                    :title="preset.label"
                    @click="setThemeAccent(preset.color)"
                  >
                    <Check v-if="accentIsActive(preset.color)" :size="15" :stroke-width="2.6" />
                    <MotionTabSlider
                      :active="accentIsActive(preset.color)"
                      layout-id="settings-accent-slider"
                      border-radius="var(--radius-pill)"
                      variant="ring"
                    />
                  </button>
                </div>
                <UiColorPicker
                  class="accent-custom-picker"
                  :class="{ active: customAccentActive }"
                  :model-value="accentColor"
                  :label="t('settings.appearance.accentColors.custom')"
                  @update:model-value="setThemeAccent"
                >
                  <template #trigger="{ color }">
                    <span
                      class="accent-custom__swatch"
                      :style="{ '--custom-swatch': color }"
                    >
                      <Palette :size="16" />
                    </span>
                    <span>
                      <strong>{{ t("settings.appearance.accentColors.custom") }}</strong>
                      <small><bdi>{{ color.toUpperCase() }}</bdi></small>
                    </span>
                  </template>
                </UiColorPicker>
              </div>
            </div>
            <div class="appearance-section">
              <div class="appearance-section__heading">
                <div>
                  <h3>{{ t("settings.appearance.background.title") }}</h3>
                  <p>{{ t("settings.appearance.background.note") }}</p>
                </div>
              </div>
              <div class="background-editor">
                <div class="background-editor__source">
                  <div
                    class="segmented-control"
                    role="tablist"
                    :aria-label="t('settings.appearance.background.modeLabel')"
                  >
                    <button
                      type="button"
                      role="tab"
                      id="background-source-image"
                      aria-controls="background-panel-image"
                      :class="{ active: backgroundMode === 'image' }"
                      :aria-selected="backgroundMode === 'image'"
                      @click="changeBackgroundMode('image')"
                    >
                      <ImagePlus :size="15" /> {{ t("settings.appearance.background.modeImage") }}
                    </button>
                    <button
                      type="button"
                      role="tab"
                      id="background-source-ascii"
                      aria-controls="background-panel-ascii"
                      :class="{ active: backgroundMode === 'ascii' }"
                      :aria-selected="backgroundMode === 'ascii'"
                      @click="changeBackgroundMode('ascii')"
                    >
                      <Braces :size="15" /> {{ t("settings.appearance.background.modeAscii") }}
                    </button>
                  </div>
                </div>
                <div
                  v-if="backgroundMode === 'image'"
                  id="background-panel-image"
                  class="background-editor__image-panel"
                  role="tabpanel"
                  aria-labelledby="background-source-image"
                >
                  <div class="background-editor__summary">
                    <span
                      class="background-editor__thumb"
                      :class="{ active: backgroundImageUrl }"
                      :style="backgroundImageUrl ? { backgroundImage: `url(&quot;${backgroundImageUrl}&quot;)` } : undefined"
                    >
                      <ImagePlus v-if="!backgroundImageUrl" :size="19" />
                    </span>
                    <span>
                      <strong>{{ backgroundImageUrl ? backgroundName : t("settings.appearance.background.emptyTitle") }}</strong>
                      <small>{{ t(backgroundImageUrl ? "settings.appearance.background.activeHint" : "settings.appearance.background.emptyHint") }}</small>
                    </span>
                    <div class="background-editor__actions">
                      <label class="button button--soft button--compact" :class="{ 'is-disabled': backgroundBusy }">
                        <input
                          type="file"
                          :accept="acceptedBackgroundTypes"
                          :disabled="backgroundBusy"
                          @change="chooseBackground"
                        />
                        <LoaderCircle v-if="backgroundBusy" :size="15" class="spinning" />
                        <ImagePlus v-else :size="15" />
                        {{ t(backgroundImageUrl ? "settings.appearance.background.replace" : "settings.appearance.background.choose") }}
                      </label>
                      <button
                        v-if="backgroundImageUrl"
                        class="icon-button background-editor__remove"
                        type="button"
                        :disabled="backgroundBusy"
                        :aria-label="t('settings.appearance.background.remove')"
                        :title="t('settings.appearance.background.remove')"
                        @click="removeBackground"
                      >
                        <Trash2 :size="16" />
                      </button>
                    </div>
                  </div>
                </div>
                <div
                  v-else
                  id="background-panel-ascii"
                  class="background-editor__ascii-panel"
                  role="tabpanel"
                  aria-labelledby="background-source-ascii"
                >
                  <p class="background-ascii-panel__note">
                    <WandSparkles :size="14" />
                    <span>{{ t("settings.appearance.background.ascii.note") }}</span>
                  </p>
                  <div
                    class="background-ascii-presets"
                    role="group"
                    :aria-label="t('settings.appearance.background.ascii.title')"
                  >
                    <button
                      v-for="preset in ASCII_BACKGROUND_PRESETS"
                      :key="preset.id"
                      class="background-ascii-preset"
                      :class="{ 'is-selected': asciiBackgroundPreset === preset.id }"
                      type="button"
                      :aria-pressed="asciiBackgroundPreset === preset.id"
                      @click="chooseAsciiBackground(preset.id)"
                    >
                      <pre aria-hidden="true">{{ preset.sample }}</pre>
                      <span>
                        <strong>{{ t(preset.labelKey) }}</strong>
                        <small>{{ t(preset.noteKey) }}</small>
                      </span>
                      <Check
                        v-if="asciiBackgroundPreset === preset.id"
                        :size="20"
                        :stroke-width="2.6"
                      />
                    </button>
                  </div>
                </div>
                <div class="background-range-grid">
                  <label>
                    <span>
                      <strong>{{ t("settings.appearance.background.blurTitle") }}</strong>
                      <output>{{ backgroundBlurDisplay }}</output>
                    </span>
                    <input
                      v-model.number="backgroundBlur"
                      type="range"
                      min="0"
                      :max="BACKGROUND_BLUR_MAX"
                      :step="BACKGROUND_BLUR_STEP"
                      :disabled="!backgroundActive || backgroundBusy || backgroundMode === 'ascii'"
                      :aria-label="t('settings.appearance.background.blurTitle')"
                      :style="{ '--range-progress': `${(backgroundBlur / BACKGROUND_BLUR_MAX) * 100}%` }"
                    />
                    <small>
                      {{
                        t(
                          backgroundMode === "ascii"
                            ? "settings.appearance.background.ascii.blurNote"
                            : "settings.appearance.background.blurNote",
                        )
                      }}
                    </small>
                  </label>
                  <label>
                    <span>
                      <strong>{{ t("settings.appearance.background.opacityTitle") }}</strong>
                      <output>{{ backgroundOpacityLabel }}</output>
                    </span>
                    <input
                      v-model.number="backgroundOpacity"
                      type="range"
                      min="0"
                      max="100"
                      step="1"
                      :disabled="!backgroundActive || backgroundBusy"
                      :aria-label="t('settings.appearance.background.opacityTitle')"
                      :style="{ '--range-progress': `${backgroundOpacity}%` }"
                    />
                    <small>{{ t("settings.appearance.background.opacityNote") }}</small>
                  </label>
                  <label>
                    <span>
                      <strong>{{ t("settings.appearance.background.materialOpacityTitle") }}</strong>
                      <output>{{ materialOpacityLabel }}</output>
                    </span>
                    <input
                      v-model.number="materialOpacity"
                      type="range"
                      :min="MATERIAL_OPACITY_MIN"
                      :max="MATERIAL_OPACITY_MAX"
                      step="1"
                      :disabled="!backgroundActive || backgroundBusy || reducedTransparency"
                      :aria-label="t('settings.appearance.background.materialOpacityTitle')"
                      :style="{
                        '--range-progress': `${((reducedTransparency ? 100 : materialOpacity) - MATERIAL_OPACITY_MIN) / (MATERIAL_OPACITY_MAX - MATERIAL_OPACITY_MIN) * 100}%`,
                      }"
                    />
                    <small>{{ t("settings.appearance.background.materialOpacityNote") }}</small>
                  </label>
                </div>
                <p
                  v-if="backgroundMode === 'image' && backgroundMessage && backgroundMessage !== 'ok'"
                  class="background-editor__error"
                  role="alert"
                >
                  <CircleAlert :size="14" /> {{ backgroundErrorMessage() }}
                </p>
              </div>
            </div>
            <PwaPreferences />
            <div class="appearance-section">
              <h3>{{ t("settings.appearance.accessibilityTitle") }}</h3>
              <div class="setting-toggles">
                <label><span class="toggle-icon"><Mail :size="18" /></span><span><strong>{{ t("settings.appearance.mailGradientTitle") }}</strong><small>{{ t("settings.appearance.mailGradientNote") }}</small></span><input v-model="mailPageGradient" type="checkbox" /><i></i></label>
                <label><span class="toggle-icon"><WandSparkles :size="18" /></span><span><strong>{{ t("settings.appearance.motionTitle") }}</strong><small>{{ t("settings.appearance.motionNote") }}</small></span><input v-model="reducedMotion" type="checkbox" /><i></i></label>
                <label><span class="toggle-icon"><CloudCog :size="18" /></span><span><strong>{{ t("settings.appearance.transparencyTitle") }}</strong><small>{{ t("settings.appearance.transparencyNote") }}</small></span><input v-model="reducedTransparency" type="checkbox" /><i></i></label>
                <label><span class="toggle-icon"><Contrast :size="18" /></span><span><strong>{{ t("settings.appearance.contrastTitle") }}</strong><small>{{ t("settings.appearance.contrastNote") }}</small></span><input v-model="highContrast" type="checkbox" /><i></i></label>
              </div>
            </div>
            <div
              class="appearance-section language-section"
              :class="{ 'is-expanded': languageExpanded }"
            >
              <button
                class="settings-disclosure__trigger"
                type="button"
                aria-controls="settings-language-picker"
                :aria-expanded="languageExpanded"
                @click="languageExpanded = !languageExpanded"
              >
                <span>
                  <strong>{{ t("settings.appearance.languageTitle") }}</strong>
                  <small>
                    {{ t("settings.appearance.languageSummary") }}
                    <bdi>{{ activeLocaleOption.nativeName }}</bdi>
                  </small>
                </span>
                <ChevronDown
                  class="settings-disclosure__chevron"
                  :class="{ 'is-open': languageExpanded }"
                  :size="17"
                  aria-hidden="true"
                />
              </button>
              <AnimatePresence :initial="false">
                <m.div
                  v-if="languageExpanded"
                  class="settings-disclosure__motion"
                  :transformPagePoint="motionPointFromViewport"
                  :initial="{ height: 0, opacity: 0, y: -8, filter: 'blur(6px)' }"
                  :animate="{ height: 'auto', opacity: 1, y: 0, filter: 'blur(0px)' }"
                  :exit="{ height: 0, opacity: 0, y: -6, filter: 'blur(5px)' }"
                  :transition="DISCLOSURE_TRANSITION"
                >
                  <div
                    id="settings-language-picker"
                    class="settings-disclosure__content"
                  >
                    <div class="language-picker motion-choice">
                      <button v-for="option in localeOptions" :key="option.code" type="button" :class="{ active: locale === option.code }" :lang="option.code" @click="changeLocale(option.code)">
                        <component :is="option.code === 'en-US' ? Globe2 : Languages" class="language-picker__mark" :size="17" />
                        <span><strong><bdi>{{ option.nativeName }}</bdi></strong><small><bdi>{{ option.englishName }}</bdi></small></span>
                        <Check v-if="locale === option.code" class="language-picker__check" :size="16" />
                        <MotionTabSlider
                          :active="locale === option.code"
                          layout-id="settings-language-slider"
                          border-radius="var(--radius-md)"
                          variant="soft"
                        />
                      </button>
                    </div>
                  </div>
                </m.div>
              </AnimatePresence>
            </div>
          </div>

          <div v-else key="about" class="settings-panel">
            <section class="settings-intro settings-intro--about">
              <div>
                <p class="eyebrow">{{ t("settings.about.eyebrow") }}</p>
                <h2>OpenMailX</h2>
                <p>{{ t("settings.about.description") }}</p>
              </div>
              <Info :size="36" />
            </section>
            <div class="appearance-section about-version">
              <div class="about-version__copy">
                <span class="about-version__icon"><Info :size="18" /></span>
                <div>
                  <h3>{{ t("settings.about.currentVersion") }}</h3>
                  <p>{{ t("settings.about.versionNote") }}</p>
                </div>
              </div>
              <strong class="about-version__number" :aria-label="t('settings.about.versionLabel', { version: applicationVersion })">
                <span aria-hidden="true">v</span><bdi>{{ applicationVersion }}</bdi>
              </strong>
            </div>
          </div>
          </m.div>
        </AnimatePresence>
      </m.main>
    </m.div>

    <GrantDialog
      v-if="grantDialog && accessEndpointsReady"
      :mcp-url="accessMCPEndpoint"
      @close="grantDialog = false"
    />
    <TokenDialog
      v-if="tokenDialog && accessEndpointsReady"
      :api-base-url="accessEndpointBase"
      @close="tokenDialog = false"
    />
    <InviteDialog v-if="inviteDialog" @close="inviteDialog = false" @created="invitationCreated" />
    <MemberManagementDialog
      v-if="editingUser"
      :user="editingUser"
      :mode="memberDialogMode"
      @close="editingUser = null"
      @updated="memberUpdated"
    />
    <InvitationEditDialog
      v-if="editingInvitation"
      :invitation="editingInvitation"
      @close="editingInvitation = null"
      @updated="invitationUpdated"
    />
  </div>
</template>
