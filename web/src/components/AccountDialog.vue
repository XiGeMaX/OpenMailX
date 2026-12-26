<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  CalendarDays,
  Check,
  CheckCircle2,
  ChevronDown,
  CircleAlert,
  CloudCog,
  ContactRound,
  Copy,
  ExternalLink,
  Eye,
  EyeOff,
  Globe2,
  HardDrive,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  Mail,
  Palette,
  Server,
  ShieldCheck,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import MotionTabSlider from "./MotionTabSlider.vue";
import UiColorPicker from "./UiColorPicker.vue";
import UiSelect from "./UiSelect.vue";
import {
  api,
  ApiError,
  closeMailOAuthWindow,
  copyText,
  isDesktopRuntime,
  isStandaloneWebApp,
  openMailOAuthWindow,
  openExternalURL,
  releaseExternalURLWindow,
  reserveExternalURLWindow,
} from "../api";
import { ACCENT_PRESETS } from "../appearance";
import type { MailOAuthLaunchMode } from "../api";
import { CAPABILITY_IDS, capabilityAvailable, capabilityExplicitlyUnavailable } from "../capabilities";
import {
  addToast,
  createLocalWorkspace,
  errorMessage,
  loadWorkspace,
  onWorkspaceEvent,
  state,
} from "../workspace";
import { shortTime } from "../format";
import type {
  Account,
  AccountConnection,
  ConnectionTestResult,
  IMAPConnectionInput,
  MailDiscoveryResult,
  MailOAuthProvider,
  MailOAuthStart,
  MailOAuthStatus,
  MailProviderPreset,
  WorkspaceEvent,
} from "../types";

const { t, te } = useI18n();
type Security = "tls" | "starttls";
type ProgressStage = "idle" | "verify" | "commit" | "sync" | "done";
type MailProviderID = "gmail" | "microsoft" | "imap" | "local";
type OAuthProviderID = "gmail" | "microsoft";
type ActiveOAuthFlow = MailOAuthStart & { launchMode: MailOAuthLaunchMode | null };

const props = defineProps<{
  account?: Account | null;
  initialProvider?: "gmail" | "microsoft" | "imap" | "local";
}>();
const emit = defineEmits<{ close: [] }>();
// Gmail connects with an app-specific password (应用专用密码) by default.
// Google browser authorization stays available as an explicit alternative.
const gmailAuthMode = ref<"oauth" | "password">("password");

const providers = computed(() => [
  {
    id: "gmail" as const,
    label: "Gmail",
    note: t("account.providers.gmail"),
    icon: Mail,
  },
  {
    id: "microsoft" as const,
    label: "Microsoft 365 / Outlook",
    note: t("account.providers.microsoft"),
    icon: CloudCog,
  },
  {
    id: "imap" as const,
    label: t("account.providers.imapLabel"),
    note: t("account.providers.imap"),
    icon: Server,
  },
  {
    id: "local" as const,
    label: t("account.providers.localLabel"),
    note: t("account.providers.local"),
    icon: HardDrive,
  },
]);
const accentPresets = computed(() =>
  ACCENT_PRESETS.map((preset) => ({
    id: preset.id,
    color: preset.swatch,
    label: t(preset.labelKey),
  })),
);

type ConnectionPreset = MailProviderPreset & {
  id: string;
  label: string;
  imapHost: string;
  imapPort: number;
  imapSecurity: Security;
  smtpHost: string;
  smtpPort: number;
  smtpSecurity: Security;
};

const fallbackPresets: MailProviderPreset[] = [
  { id: "custom", label: "Custom IMAP / SMTP", authType: "password" },
  {
    id: "gmail",
    label: "Gmail",
    authType: "oauth",
    oauthProvider: "gmail",
    imapHost: "imap.gmail.com",
    imapPort: 993,
    imapSecurity: "tls",
    smtpHost: "smtp.gmail.com",
    smtpPort: 465,
    smtpSecurity: "tls",
  },
  {
    id: "icloud",
    label: "iCloud Mail",
    authType: "password",
    imapHost: "imap.mail.me.com",
    imapPort: 993,
    imapSecurity: "tls",
    smtpHost: "smtp.mail.me.com",
    smtpPort: 587,
    smtpSecurity: "starttls",
  },
  {
    id: "fastmail",
    label: "Fastmail",
    authType: "password",
    imapHost: "imap.fastmail.com",
    imapPort: 993,
    imapSecurity: "tls",
    smtpHost: "smtp.fastmail.com",
    smtpPort: 465,
    smtpSecurity: "tls",
  },
  {
    id: "qq",
    label: "QQ / Foxmail",
    authType: "password",
    imapHost: "imap.qq.com",
    imapPort: 993,
    imapSecurity: "tls",
    smtpHost: "smtp.qq.com",
    smtpPort: 465,
    smtpSecurity: "tls",
  },
  {
    id: "netease163",
    label: "NetEase 163 Mail",
    authType: "password",
    imapHost: "imap.163.com",
    imapPort: 993,
    imapSecurity: "tls",
    smtpHost: "smtp.163.com",
    smtpPort: 465,
    smtpSecurity: "tls",
  },
  {
    id: "netease126",
    label: "NetEase 126 Mail",
    authType: "password",
    imapHost: "imap.126.com",
    imapPort: 993,
    imapSecurity: "tls",
    smtpHost: "smtp.126.com",
    smtpPort: 465,
    smtpSecurity: "tls",
  },
  {
    id: "tencent-exmail",
    label: "Tencent Exmail",
    authType: "password",
    imapHost: "imap.exmail.qq.com",
    imapPort: 993,
    imapSecurity: "tls",
    smtpHost: "smtp.exmail.qq.com",
    smtpPort: 465,
    smtpSecurity: "tls",
  },
  {
    id: "yahoo",
    label: "Yahoo Mail",
    authType: "password",
    imapHost: "imap.mail.yahoo.com",
    imapPort: 993,
    imapSecurity: "tls",
    smtpHost: "smtp.mail.yahoo.com",
    smtpPort: 465,
    smtpSecurity: "tls",
  },
];
const mailPresets = ref<MailProviderPreset[]>([]);
const mailDiscovery = ref<MailDiscoveryResult | null>(null);
const mailDiscoveryLoading = ref(false);
const mailDiscoveryError = ref("");
let mailDiscoveryTimer: number | undefined;
let mailDiscoverySequence = 0;

function presetLabel(preset: MailProviderPreset): string {
  const key = `account.presets.${preset.id}`;
  return te(key) ? t(key) : preset.label;
}

const presets = computed<ConnectionPreset[]>(() => {
  const source = mailPresets.value.length ? mailPresets.value : fallbackPresets;
  return source.map((preset) => ({
    ...preset,
    label: presetLabel(preset),
    imapHost: preset.imapHost ?? "",
    imapPort: preset.imapPort ?? 993,
    imapSecurity: (preset.imapSecurity ?? "tls") as Security,
    smtpHost: preset.smtpHost ?? "",
    smtpPort: preset.smtpPort ?? 465,
    smtpSecurity: (preset.smtpSecurity ?? "tls") as Security,
  }));
});
const presetOptions = computed(() =>
  presets.value
    .filter((preset) => preset.id !== "microsoft")
    .map((preset) => ({
      value: preset.id,
      label: preset.label,
    })),
);
const securityOptions = computed<Array<{ value: Security; label: string }>>(() => [
  { value: "tls", label: t("account.security.implicitTls") },
  { value: "starttls", label: "STARTTLS" },
]);
const proxyOptions = computed<Array<{ value: "direct" | "socks5" | "http"; label: string }>>(() => [
  { value: "direct", label: t("account.proxy.direct") },
  { value: "socks5", label: "SOCKS5" },
  { value: "http", label: "HTTP CONNECT" },
]);

const editingAccount = computed(() => {
  const provider = props.account?.provider;
  if (provider !== "imap" && provider !== "gmail" && provider !== "microsoft") return null;
  return props.account ?? null;
});
const existingConnection = computed(() =>
  editingAccount.value
    ? state.connections.find((connection) => connection.accountId === editingAccount.value?.id)
    : undefined,
);
const isEditing = computed(() => Boolean(editingAccount.value));
const isLocal = computed(() => form.provider === "local" && !isEditing.value);
const isGmailProvider = computed(() => form.provider === "gmail");
const isGmailPassword = computed(
  () => isGmailProvider.value && !props.account && gmailAuthMode.value === "password",
);
const isOAuthProvider = computed(
  () => form.provider === "microsoft" || (isGmailProvider.value && !isGmailPassword.value),
);
const isIMAPProvider = computed(() => form.provider === "imap" || isGmailPassword.value);
const needsPassword = computed(() => !isEditing.value || !existingConnection.value?.enabled);
const wasDisconnected = Boolean(existingConnection.value && !existingConnection.value.enabled);

const form = reactive({
  provider: (editingAccount.value
    ? initialProvider(editingAccount.value)
    : props.initialProvider ?? "imap") as MailProviderID,
  name: editingAccount.value?.name ?? "",
  email: editingAccount.value?.email ?? "",
  accent: editingAccount.value?.accent ?? "#2563d9",
  syncIntervalMinutes:
    existingConnection.value?.syncIntervalMinutes || state.mailSyncIntervalMinutes || 2,
  syncMessageLimit: existingConnection.value?.syncMessageLimit || 1000,
  preset: detectPreset(existingConnection.value),
  receiveProtocol: (existingConnection.value?.pop3Host ? "pop3" : "imap") as "imap" | "pop3",
  imapHost: existingConnection.value?.imapHost ?? "",
  imapPort: existingConnection.value?.imapPort ?? 993,
  imapSecurity: (existingConnection.value?.imapSecurity ?? "tls") as Security,
  imapUsername: existingConnection.value?.imapUsername ?? "",
  imapPassword: "",
  pop3Host: existingConnection.value?.pop3Host ?? "",
  pop3Port: existingConnection.value?.pop3Port || 995,
  pop3Security: (existingConnection.value?.pop3Security === "starttls" ? "starttls" : "tls") as Security,
  pop3Username: existingConnection.value?.pop3Username ?? "",
  pop3Password: "",
  smtpHost: existingConnection.value?.smtpHost ?? "",
  smtpPort: existingConnection.value?.smtpPort ?? 465,
  smtpSecurity: (existingConnection.value?.smtpSecurity ?? "tls") as Security,
  smtpUsername: existingConnection.value?.smtpUsername ?? "",
  smtpPassword: "",
  proxyType: (existingConnection.value?.proxyType || "direct") as "" | "direct" | "socks5" | "http",
  proxyHost: existingConnection.value?.proxyHost ?? "",
  proxyPort: existingConnection.value?.proxyPort || 1080,
  proxyUsername: existingConnection.value?.proxyUsername ?? "",
  proxyPassword: "",
  syncCalendar: editingAccount.value ? editingAccount.value.capabilities.includes("calendar") : true,
  syncContacts: editingAccount.value ? editingAccount.value.capabilities.includes("contacts") : true,
});
const gmailAppPassword = computed({
  get: () => form.imapPassword,
  set: (value: string) => {
    const normalized = value.replace(/\s+/g, "");
    form.imapPassword = normalized;
    form.smtpPassword = normalized;
  },
});
// POP3 is offered for password-based connections; Gmail app-password and
// OAuth connections stay on IMAP.
const isPOP3Receive = computed(
  () => isIMAPProvider.value && !isGmailPassword.value && form.receiveProtocol === "pop3",
);

const fieldError = ref("");
const showSecrets = ref(false);
const stage = ref<ProgressStage>("idle");
const submitted = ref(false);
const oauthProviders = ref<MailOAuthProvider[]>([]);
const oauthProvidersLoading = ref(true);
const oauthProvidersError = ref("");
const oauthStarting = ref(false);
const oauthCancelling = ref(false);
const testingConnection = ref(false);
const connectionTested = ref(false);
const oauthFlow = ref<ActiveOAuthFlow | null>(null);
const oauthAdvancedOpen = shallowRef(false);
const oauthCopied = ref(false);
const oauthCodeCopied = ref(false);
const oauthManualCode = ref("");
const oauthManualSubmitting = ref(false);
let oauthPollTimer: number | undefined;
let oauthPollInFlight = false;
let oauthEventPending = false;
let unsubscribeWorkspaceEvents: (() => void) | undefined;
let oauthManualRecovery = false;
const oauthDeviceFallbackDelay = 30_000;

const selectedOAuthProvider = computed(() =>
  oauthProviders.value.find((provider) => provider.id === form.provider),
);
const oauthBrowserLoginAvailable = computed(() => {
  const capabilities = state.bootstrap.capabilities;
  const hasBrowserCapability = capabilities?.some(
    (capability) => capability.id === CAPABILITY_IDS.oauthBrowserLogin,
  );
  if (hasBrowserCapability) return capabilityAvailable(capabilities, CAPABILITY_IDS.oauthBrowserLogin);
  return !capabilityExplicitlyUnavailable(capabilities, CAPABILITY_IDS.oauthLoopbackCallback);
});
const oauthUnavailable = computed(
  () =>
    isOAuthProvider.value &&
    (!oauthBrowserLoginAvailable.value ||
      oauthProvidersLoading.value ||
      !selectedOAuthProvider.value?.configured),
);
const oauthUsesDeviceCode = computed(() => Boolean(oauthFlow.value?.userCode));
const oauthUsesManualCode = computed(() => Boolean(oauthFlow.value?.manualAuthorizationCode));
const oauthFlowLabel = computed(() => {
  if (oauthUsesManualCode.value) return t("account.oauth.manualCodeFlow");
  if (oauthUsesDeviceCode.value) return t("account.oauth.deviceCodeFlow");
  return "PKCE S256";
});
const oauthIntroDescription = computed(() => {
  if (isEditing.value) {
    return t("account.oauth.editDescription");
  }
  return t("account.oauth.newDescription");
});
const oauthProviderName = computed(
  () => providers.value.find((provider) => provider.id === form.provider)?.label ?? t("account.mailbox"),
);
const selectedSyncCapabilities = computed<Array<"calendar" | "contacts">>(() => {
  if (isOAuthProvider.value) return selectedOAuthProvider.value?.syncCapabilities ?? [];
  if (isIMAPProvider.value && !isPOP3Receive.value && (form.preset === "icloud" || form.preset === "fastmail")) {
    return ["calendar", "contacts"];
  }
  return [];
});
const supportsCalendarSync = computed(() => selectedSyncCapabilities.value.includes("calendar"));
const supportsContactsSync = computed(() => selectedSyncCapabilities.value.includes("contacts"));
const working = computed(
  () =>
    oauthStarting.value ||
    oauthManualSubmitting.value ||
    testingConnection.value ||
    Boolean(oauthFlow.value) ||
    stage.value === "verify" ||
    stage.value === "commit" ||
    stage.value === "sync",
);
const dialogTitle = computed(() => {
  if (!isEditing.value) {
    return form.provider === "local"
      ? t("account.dialog.createLocal")
      : t("account.dialog.connect");
  }
  return isOAuthProvider.value ? t("account.dialog.reauthorize", { provider: oauthProviderName.value }) : t("account.dialog.edit");
});

const progressSteps = computed(() =>
  isEditing.value
    ? [t("account.progress.editVerify"), t("account.progress.editSave"), t("account.progress.editSync")]
    : [t("account.progress.newVerify"), t("account.progress.newCreate"), t("account.progress.newSync")],
);
const stageNumber = computed(() => {
  const values: Record<ProgressStage, number> = { idle: -1, verify: 0, commit: 1, sync: 2, done: 3 };
  return values[stage.value];
});
const submitLabel = computed(() => {
  if (oauthStarting.value) return t("account.submit.startingOAuth");
  if (oauthFlow.value) return t("account.submit.waitingOAuth");
  if (isOAuthProvider.value) {
    return isEditing.value
      ? t("account.dialog.reauthorize", { provider: oauthProviderName.value })
      : t("account.submit.oauthLogin", { provider: oauthProviderName.value });
  }
  if (stage.value === "verify") return t("account.submit.verifying");
  if (stage.value === "commit" || stage.value === "sync") return t("account.submit.saving");
  if (isLocal.value) return t("account.submit.createLocal");
  if (existingConnection.value && !existingConnection.value.enabled) return t("account.submit.reconnect");
  return isEditing.value ? t("account.submit.save") : t("account.submit.connect");
});

function initialProvider(account: Account | null): MailProviderID {
  switch (account?.provider) {
    case "gmail":
      return "gmail";
    case "microsoft":
      return "microsoft";
    case "imap":
      return "imap";
    default:
      return "imap";
  }
}

function detectPreset(connection?: AccountConnection): string {
  if (!connection) return "custom";
  const preset = presets.value.find(
    (item) =>
      item.imapHost === connection.imapHost &&
      item.smtpHost === connection.smtpHost &&
      item.imapPort === connection.imapPort &&
      item.smtpPort === connection.smtpPort,
  );
  return preset?.id ?? "custom";
}

function applyPreset(): void {
  const preset = presets.value.find((item) => item.id === form.preset);
  if (!preset || preset.id === "custom") return;
  form.imapHost = preset.imapHost;
  form.imapPort = preset.imapPort;
  form.imapSecurity = preset.imapSecurity;
  if (preset.pop3Host) {
    form.pop3Host = preset.pop3Host;
    form.pop3Port = preset.pop3Port ?? 995;
    form.pop3Security = preset.pop3Security === "starttls" ? "starttls" : "tls";
  }
  form.smtpHost = preset.smtpHost;
  form.smtpPort = preset.smtpPort;
  form.smtpSecurity = preset.smtpSecurity;
}

function setReceiveProtocol(protocol: "imap" | "pop3"): void {
  if (working.value || form.receiveProtocol === protocol) return;
  form.receiveProtocol = protocol;
  fieldError.value = "";
  if (protocol === "pop3") {
    const preset = presets.value.find((item) => item.id === form.preset);
    if (!form.pop3Host.trim() && preset?.pop3Host) {
      form.pop3Host = preset.pop3Host;
      form.pop3Port = preset.pop3Port ?? 995;
      form.pop3Security = preset.pop3Security === "starttls" ? "starttls" : "tls";
    }
    if (!form.pop3Username.trim()) {
      form.pop3Username = form.imapUsername.trim() || form.email.trim();
    }
  }
}

function setGmailAuthMode(mode: "oauth" | "password"): void {
  if (working.value || isEditing.value) return;
  gmailAuthMode.value = mode;
  fieldError.value = "";
  if (mode === "password") {
    form.provider = "gmail";
    form.preset = "gmail";
    applyPreset();
    return;
  }
  form.imapPassword = "";
  form.smtpPassword = "";
}

function selectProvider(provider: MailProviderID): void {
  if (form.provider === provider) return;
  clearMailDiscoveryTimer();
  mailDiscoverySequence++;
  mailDiscoveryLoading.value = false;
  mailDiscoveryError.value = "";
  if (provider === "imap" || provider === "local" || isEditing.value) {
    mailDiscovery.value = null;
  }
  if (isGmailPassword.value && provider !== "gmail") {
    form.imapPassword = "";
    form.smtpPassword = "";
  }
  form.provider = provider;
  if (provider === "gmail" && !isEditing.value) {
    setGmailAuthMode("password");
  }
}

async function openGmailSetupPage(url: string): Promise<void> {
  const reservedWindow = reserveExternalURLWindow();
  const opened = await openExternalURL(url, reservedWindow);
  if (!opened) {
    releaseExternalURLWindow(reservedWindow);
    fieldError.value = t("account.gmailPassword.openFailed");
  }
}

function clearMailDiscoveryTimer(): void {
  if (mailDiscoveryTimer !== undefined) {
    window.clearTimeout(mailDiscoveryTimer);
    mailDiscoveryTimer = undefined;
  }
}

function cancelMailDiscovery(): void {
  clearMailDiscoveryTimer();
  mailDiscoverySequence++;
  mailDiscoveryLoading.value = false;
}

function scheduleMailDiscovery(delay = 450): void {
  clearMailDiscoveryTimer();
  if (
    form.provider !== "imap" ||
    isEditing.value ||
    isGmailPassword.value ||
    working.value ||
    !validEmail(form.email.trim())
  ) {
    return;
  }
  mailDiscoveryTimer = window.setTimeout(() => {
    mailDiscoveryTimer = undefined;
    void runMailDiscovery();
  }, delay);
}

async function runMailDiscovery(): Promise<void> {
  if (
    form.provider !== "imap" ||
    isEditing.value ||
    isGmailPassword.value ||
    working.value
  ) {
    return;
  }
  const email = form.email.trim();
  if (!validEmail(email)) {
    fieldError.value = t("account.validation.email");
    return;
  }
  const sequence = ++mailDiscoverySequence;
  mailDiscoveryLoading.value = true;
  mailDiscoveryError.value = "";
  try {
    const result = await api.post<MailDiscoveryResult>("/api/v1/accounts/discover", { email });
    if (
      sequence !== mailDiscoverySequence ||
      form.provider !== "imap" ||
      email !== form.email.trim()
    ) {
      return;
    }
    mailDiscovery.value = result;
    applyMailDiscovery(result);
  } catch {
    if (sequence !== mailDiscoverySequence) return;
    mailDiscovery.value = null;
    mailDiscoveryError.value = t("account.discovery.failed");
  } finally {
    if (sequence === mailDiscoverySequence) mailDiscoveryLoading.value = false;
  }
}

function applyMailDiscovery(result: MailDiscoveryResult): void {
  if (result.oauthProvider === "gmail" || result.oauthProvider === "microsoft") {
    selectProvider(result.oauthProvider);
    fieldError.value = "";
    return;
  }
  form.imapHost = result.imapHost;
  form.imapPort = result.imapPort;
  form.imapSecurity = result.imapSecurity === "starttls" ? "starttls" : "tls";
  form.pop3Host = result.pop3Host ?? "";
  form.pop3Port = result.pop3Port ?? 995;
  form.pop3Security = result.pop3Security === "starttls" ? "starttls" : "tls";
  form.pop3Username = result.username || form.email.trim();
  if (!result.imapHost && result.pop3Host) {
    form.receiveProtocol = "pop3";
  }
  form.smtpHost = result.smtpHost;
  form.smtpPort = result.smtpPort;
  form.smtpSecurity = result.smtpSecurity === "starttls" ? "starttls" : "tls";
  form.imapUsername = result.username || form.email.trim();
  form.smtpUsername = result.username || form.email.trim();
  form.preset = presets.value.some((preset) => preset.id === result.providerId)
    ? result.providerId
    : "custom";
  if (
    !form.name.trim() &&
    result.providerName &&
    result.providerId !== "custom" &&
    result.source !== "guess"
  ) {
    form.name = result.providerName.trim();
  }
}

function discoverySourceLabel(source: string): string {
  const key = `account.discovery.sources.${source}`;
  return te(key) ? t(key) : t("account.discovery.sources.guess");
}

async function discoverMailboxNow(): Promise<void> {
  clearMailDiscoveryTimer();
  await runMailDiscovery();
}

watch(
  () => form.email,
  (email, previousEmail) => {
    const address = email.trim();
    if (!form.imapUsername.trim() || form.imapUsername === previousEmail) form.imapUsername = address;
    if (!form.pop3Username.trim() || form.pop3Username === previousEmail) form.pop3Username = address;
    if (!form.smtpUsername.trim() || form.smtpUsername === previousEmail) form.smtpUsername = address;
    if (form.provider === "imap") scheduleMailDiscovery();
  },
);

watch(
  () => form.provider,
  () => {
    fieldError.value = "";
    oauthAdvancedOpen.value = false;
    if (form.provider !== "imap") {
      clearMailDiscoveryTimer();
      mailDiscoveryLoading.value = false;
      mailDiscoveryError.value = "";
    } else if (!isEditing.value) {
      scheduleMailDiscovery(200);
    }
  },
);

watch(
  form,
  () => {
    connectionTested.value = false;
  },
  { deep: true },
);

onMounted(() => {
  window.addEventListener("pageshow", handleOAuthWindowReturn);
  document.addEventListener("visibilitychange", handleOAuthVisibility);
  unsubscribeWorkspaceEvents = onWorkspaceEvent(handleWorkspaceEvent);
  void loadOAuthProviders();
  void loadMailPresets();
  // Opening the dialog directly on Gmail starts in app-password mode, which
  // needs the Gmail server preset filled in before the first submit.
  if (form.provider === "gmail" && !isEditing.value) {
    form.preset = "gmail";
    applyPreset();
  }
});

onBeforeUnmount(() => {
  window.removeEventListener("pageshow", handleOAuthWindowReturn);
  document.removeEventListener("visibilitychange", handleOAuthVisibility);
  unsubscribeWorkspaceEvents?.();
  unsubscribeWorkspaceEvents = undefined;
  cancelMailDiscovery();
  stopOAuthPolling();
  const activeFlow = oauthFlow.value;
  if (activeFlow) {
    void closeMailOAuthWindow(activeFlow.flowId);
    void api
      .delete(`/api/v1/accounts/oauth/flows/${encodeURIComponent(activeFlow.flowId)}`)
      .catch(() => undefined);
  }
});

async function loadOAuthProviders(): Promise<void> {
  if (!oauthBrowserLoginAvailable.value) {
    oauthProviders.value = [];
    oauthProvidersError.value = "";
    oauthProvidersLoading.value = false;
    return;
  }
  oauthProvidersLoading.value = true;
  oauthProvidersError.value = "";
  try {
    const response = await api.get<{ items: MailOAuthProvider[] }>("/api/v1/accounts/oauth/providers");
    oauthProviders.value = response.items;
  } catch (error) {
    oauthProvidersError.value = errorMessage(error);
  } finally {
    oauthProvidersLoading.value = false;
  }
}

async function loadMailPresets(): Promise<void> {
  try {
    const response = await api.get<{ items: MailProviderPreset[] }>("/api/v1/accounts/presets");
    if (Array.isArray(response.items) && response.items.length) {
      mailPresets.value = response.items;
    }
  } catch {
    // The local fallback list keeps manual IMAP setup usable offline.
    mailPresets.value = [];
  }
}

function validEmail(address: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(address);
}

function validPort(port: number): boolean {
  return Number.isInteger(port) && port >= 1 && port <= 65535;
}

function validate(): boolean {
  fieldError.value = "";
  if (!isOAuthProvider.value && (!form.name.trim() || form.name.trim().length > 120)) {
    fieldError.value = t("account.validation.name");
    return false;
  }
  if (!isOAuthProvider.value && !validEmail(form.email.trim())) {
    fieldError.value = t("account.validation.email");
    return false;
  }
  if (!isLocal.value) {
    const interval = Number(form.syncIntervalMinutes);
    if (!Number.isInteger(interval) || interval < 1 || interval > 1440) {
      fieldError.value = t("account.validation.syncInterval");
      return false;
    }
    const messageLimit = Number(form.syncMessageLimit);
    if (!Number.isInteger(messageLimit) || messageLimit < 10 || messageLimit > 5000) {
      fieldError.value = t("account.validation.syncMessageLimit");
      return false;
    }
  }
  if (form.proxyType !== "direct" && (!form.proxyHost.trim() || !validPort(Number(form.proxyPort)))) {
    fieldError.value = t("account.validation.proxy");
    return false;
  }
  if (
    form.proxyType !== "direct" &&
    needsPassword.value &&
    form.proxyUsername.trim() &&
    !form.proxyPassword.trim()
  ) {
    fieldError.value = t("account.validation.proxyPassword");
    return false;
  }
  if (isLocal.value || isOAuthProvider.value) return true;
  if (isPOP3Receive.value) {
    if (!form.pop3Host.trim() || !form.smtpHost.trim()) {
      fieldError.value = t("account.validation.hostsPop3");
      return false;
    }
    if (!validPort(form.pop3Port) || !validPort(form.smtpPort)) {
      fieldError.value = t("account.validation.port");
      return false;
    }
    if (!form.pop3Username.trim() || !form.smtpUsername.trim()) {
      fieldError.value = t("account.validation.usernamesPop3");
      return false;
    }
    if (needsPassword.value && (!form.pop3Password.trim() || !form.smtpPassword.trim())) {
      fieldError.value = t("account.validation.passwordsPop3");
      return false;
    }
    return true;
  }
  if (!form.imapHost.trim() || !form.smtpHost.trim()) {
    fieldError.value = t("account.validation.hosts");
    return false;
  }
  if (!validPort(form.imapPort) || !validPort(form.smtpPort)) {
    fieldError.value = t("account.validation.port");
    return false;
  }
  if (!form.imapUsername.trim() || !form.smtpUsername.trim()) {
    fieldError.value = t("account.validation.usernames");
    return false;
  }
  if (isGmailPassword.value && needsPassword.value && !/^\S{16}$/.test(form.imapPassword)) {
    fieldError.value = t("account.gmailPassword.invalid");
    return false;
  }
  if (needsPassword.value && (!form.imapPassword.trim() || !form.smtpPassword.trim())) {
    fieldError.value = t("account.validation.passwords");
    return false;
  }
  return true;
}

function connectionPayload(): IMAPConnectionInput {
  const payload: IMAPConnectionInput = {
    name: form.name.trim(),
    email: form.email.trim(),
    accent: form.accent,
    syncIntervalMinutes: Number(form.syncIntervalMinutes),
    syncMessageLimit: Number(form.syncMessageLimit),
    receiveProtocol: isPOP3Receive.value ? "pop3" : "imap",
    imapHost: form.imapHost.trim(),
    imapPort: Number(form.imapPort),
    imapSecurity: form.imapSecurity,
    imapUsername: form.imapUsername.trim(),
    ...(form.imapPassword ? { imapPassword: form.imapPassword } : {}),
    ...(isPOP3Receive.value
      ? {
          pop3Host: form.pop3Host.trim(),
          pop3Port: Number(form.pop3Port),
          pop3Security: form.pop3Security,
          pop3Username: form.pop3Username.trim(),
          ...(form.pop3Password ? { pop3Password: form.pop3Password } : {}),
        }
      : {}),
    smtpHost: form.smtpHost.trim(),
    smtpPort: Number(form.smtpPort),
    smtpSecurity: form.smtpSecurity,
    smtpUsername: form.smtpUsername.trim(),
    ...(form.smtpPassword ? { smtpPassword: form.smtpPassword } : {}),
  };
  if (!isLocal.value) {
    payload.proxyType = form.proxyType === "direct" ? "direct" : form.proxyType;
    if (form.proxyType !== "direct") {
      payload.proxyHost = form.proxyHost.trim();
      payload.proxyPort = Number(form.proxyPort);
      payload.proxyUsername = form.proxyUsername.trim();
      if (form.proxyPassword) payload.proxyPassword = form.proxyPassword;
    }
  }
  if (isIMAPProvider.value && selectedSyncCapabilities.value.length > 0) {
    payload.syncCalendar = supportsCalendarSync.value && form.syncCalendar;
    payload.syncContacts = supportsContactsSync.value && form.syncContacts;
  }
  return payload;
}

async function testConnection(): Promise<void> {
  if (testingConnection.value || working.value) return;
  submitted.value = true;
  connectionTested.value = false;
  if (!validate()) return;
  testingConnection.value = true;
  fieldError.value = "";
  try {
    const result = await api.post<ConnectionTestResult>("/api/v1/accounts/imap/test", {
      ...connectionPayload(),
      ...(editingAccount.value ? { accountId: editingAccount.value.id } : {}),
    });
    connectionTested.value = result.ok && (result.imap || result.pop3 === true) && result.smtp;
    addToast(t(result.proxy ? "account.toast.proxyTestPassed" : "account.toast.testPassed"), "success");
  } catch (error) {
    fieldError.value = fieldMessage(error);
  } finally {
    testingConnection.value = false;
    submitted.value = false;
  }
}

function oauthErrorCodeMessage(code?: string): string {
  switch (code) {
    case "OAUTH_DENIED":
      return t("account.oauth.errors.denied");
    case "OAUTH_STATE_INVALID":
      return t("account.oauth.errors.stateInvalid");
    case "OAUTH_ACCOUNT_MISMATCH":
      return t("account.oauth.errors.accountMismatch");
    case "OAUTH_NOT_CONFIGURED":
      return t("account.oauth.errors.notConfigured");
    case "OAUTH_CLIENT_CONFIGURATION":
      return t("account.oauth.errors.clientConfiguration");
    case "OAUTH_CONSENT_REQUIRED":
      return t("account.oauth.errors.consentRequired");
    case "OAUTH_IDENTITY_FAILED":
      return t("account.oauth.errors.identityFailed");
    case "OAUTH_TOKEN_RESPONSE_INVALID":
      return t("account.oauth.errors.tokenResponseInvalid");
    case "OAUTH_PROVIDER_UNAVAILABLE":
      return t("account.oauth.errors.providerUnavailable");
    case "OAUTH_START_FAILED":
      return t("account.oauth.errors.startFailed");
    case "OAUTH_CALLBACK_UNAVAILABLE":
      return t("account.oauth.errors.callbackUnavailable");
    case "OAUTH_AUTHORIZATION_CODE_REQUIRED":
      return t("account.oauth.errors.authorizationCodeRequired");
    case "OAUTH_AUTHORIZATION_CODE_INVALID":
      return t("account.oauth.errors.authorizationCodeInvalid");
    case "MAIL_CONNECTION_FAILED":
      return t("account.oauth.errors.connectionFailed");
    case "OAUTH_EXCHANGE_FAILED":
      return t("account.oauth.errors.exchangeFailed");
    default:
      return t("account.oauth.errors.generic");
  }
}

function fieldMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === "MAIL_CONNECTION_FAILED") {
      const field = (error.details as { field?: string } | undefined)?.field;
      if (field === "imap") return t("account.validation.imapFailed");
      if (field === "pop3") return t("account.validation.pop3Failed");
      if (field === "smtp") return t("account.validation.smtpFailed");
    }
    if (
      error.code === "OAUTH_NOT_CONFIGURED" ||
      error.code === "OAUTH_CLIENT_CONFIGURATION" ||
      error.code === "OAUTH_CONSENT_REQUIRED" ||
      error.code === "OAUTH_IDENTITY_FAILED" ||
      error.code === "OAUTH_TOKEN_RESPONSE_INVALID" ||
      error.code === "OAUTH_PROVIDER_UNAVAILABLE" ||
      error.code === "OAUTH_START_FAILED" ||
      error.code === "OAUTH_CALLBACK_UNAVAILABLE" ||
      error.code === "OAUTH_AUTHORIZATION_CODE_REQUIRED" ||
      error.code === "OAUTH_AUTHORIZATION_CODE_INVALID" ||
      error.code === "OAUTH_STATE_INVALID" ||
      error.code === "OAUTH_EXCHANGE_FAILED"
    ) {
      return oauthErrorCodeMessage(error.code);
    }
    if (error.code === "OAUTH_REAUTH_REQUIRED") {
      return t("account.oauth.errors.reauthRequired");
    }
    if (error.code === "OAUTH_REFRESH_FAILED") {
      return t("account.oauth.errors.refreshFailed");
    }
    if (error.code === "OAUTH_ACCOUNT_MISMATCH") {
      return oauthErrorCodeMessage(error.code);
    }
  }
  return errorMessage(error);
}

function stopOAuthPolling(): void {
  if (oauthPollTimer !== undefined) {
    window.clearTimeout(oauthPollTimer);
    oauthPollTimer = undefined;
  }
}

function scheduleOAuthPoll(delay = 1500, includeManual = false): void {
  stopOAuthPolling();
  const activeFlow = oauthFlow.value;
  if (!activeFlow || (activeFlow.manualAuthorizationCode && !includeManual)) return;
  oauthPollTimer = window.setTimeout(() => {
    oauthPollTimer = undefined;
    void pollOAuth();
  }, delay);
}

function oauthPollDelay(seconds?: number, fallback = 1500): number {
  if (!seconds || seconds <= 0) return fallback;
  return Math.max(250, Math.round(seconds * 1000));
}

function externalLaunchMode(opened: boolean): MailOAuthLaunchMode | null {
  if (!opened) return null;
  return isDesktopRuntime() ? "system-browser" : "current-browser";
}

function oauthUsesPublicCallback(rawURL: string): boolean {
  try {
    const redirectURI = new URL(rawURL).searchParams.get("redirect_uri");
    return redirectURI ? new URL(redirectURI).protocol === "https:" : false;
  } catch {
    return false;
  }
}

async function submitOAuth(): Promise<void> {
  if (!oauthBrowserLoginAvailable.value) {
    fieldError.value = t("account.oauth.unavailableBody");
    return;
  }
  if (!selectedOAuthProvider.value?.configured) {
    fieldError.value =
      oauthProvidersError.value ||
      t("account.oauth.errors.notConfigured");
    return;
  }
  oauthStarting.value = true;
  oauthCopied.value = false;
  oauthCodeCopied.value = false;
  oauthManualCode.value = "";
  oauthManualRecovery = false;
  oauthEventPending = false;
  fieldError.value = "";
  const reservedWindow = reserveExternalURLWindow();
  try {
    const provider = form.provider as OAuthProviderID;
    const path = editingAccount.value
      ? `/api/v1/accounts/${encodeURIComponent(editingAccount.value.id)}/connection/oauth/${provider}/start`
      : `/api/v1/accounts/oauth/${provider}/start`;
    const started = await api.post<MailOAuthStart>(path, {
      ...(form.name.trim() ? { name: form.name.trim() } : {}),
      ...(form.email.trim() ? { email: form.email.trim() } : {}),
      accent: form.accent,
      syncIntervalMinutes: Number(form.syncIntervalMinutes),
      syncMessageLimit: Number(form.syncMessageLimit),
      syncCalendar: supportsCalendarSync.value && form.syncCalendar,
      syncContacts: supportsContactsSync.value && form.syncContacts,
      proxyType: form.proxyType === "direct" ? "direct" : form.proxyType,
      ...(form.proxyType !== "direct"
        ? {
            proxyHost: form.proxyHost.trim(),
            proxyPort: Number(form.proxyPort),
            proxyUsername: form.proxyUsername.trim(),
            ...(form.proxyPassword ? { proxyPassword: form.proxyPassword } : {}),
          }
        : {}),
    });
    const flow: ActiveOAuthFlow = { ...started, launchMode: null };
    oauthFlow.value = flow;
    stage.value = "verify";
    try {
      let launchMode: MailOAuthLaunchMode | null;
      if (
        started.userCode ||
        started.manualAuthorizationCode ||
        (!isDesktopRuntime() && oauthUsesPublicCallback(started.authorizationUrl))
      ) {
        const opened = await openExternalURL(started.authorizationUrl, reservedWindow);
        if (!opened) releaseExternalURLWindow(reservedWindow);
        launchMode = externalLaunchMode(opened);
      } else {
        launchMode = await openMailOAuthWindow(started.flowId, started.authorizationUrl, reservedWindow);
      }
      if (oauthFlow.value?.flowId === started.flowId) {
        oauthFlow.value.launchMode = launchMode;
        scheduleOAuthPoll(
          started.userCode
            ? oauthDeviceFallbackDelay
            : oauthPollDelay(started.pollIntervalSeconds),
        );
      }
    } catch (error) {
      if (oauthFlow.value?.flowId !== started.flowId) throw error;
      releaseExternalURLWindow(reservedWindow);
      fieldError.value = fieldMessage(error);
      scheduleOAuthPoll();
    }
  } catch (error) {
    releaseExternalURLWindow(reservedWindow);
    fieldError.value = fieldMessage(error);
  } finally {
    oauthStarting.value = false;
  }
}

function handleWorkspaceEvent(event: WorkspaceEvent): void {
  if (event.type !== "oauth.flow") return;
  const data = event.data as { flowId?: unknown; status?: unknown } | null;
  if (
    typeof data?.flowId !== "string" ||
    oauthFlow.value?.flowId !== data.flowId
  ) {
    return;
  }
  if (data.status === "cancelled") {
    oauthEventPending = false;
    resetCancelledOAuth(data.flowId);
    void cleanupOAuthFlow(data.flowId);
    return;
  }
  oauthEventPending = true;
  void pollOAuth();
}

async function pollOAuth(): Promise<void> {
  if (oauthPollInFlight) return;
  const activeFlow = oauthFlow.value;
  if (!activeFlow) return;
  if (Date.now() >= new Date(activeFlow.expiresAt).getTime()) {
    await failOAuth(activeFlow.flowId, oauthErrorCodeMessage("OAUTH_STATE_INVALID"));
    return;
  }
  oauthPollInFlight = true;
  try {
    const status = await api.get<MailOAuthStatus>(
      `/api/v1/accounts/oauth/flows/${encodeURIComponent(activeFlow.flowId)}`,
    );
    if (oauthFlow.value?.flowId !== activeFlow.flowId) return;
    if (status.status === "completed") {
      await completeOAuth(activeFlow);
      return;
    }
    if (status.status === "failed") {
      await failOAuth(activeFlow.flowId, oauthErrorCodeMessage(status.errorCode));
      return;
    }
    if (status.status === "cancelled") {
      resetCancelledOAuth(activeFlow.flowId);
      void cleanupOAuthFlow(activeFlow.flowId);
      return;
    }
    if (fieldError.value === t("account.oauth.pendingRetry")) fieldError.value = "";
    scheduleOAuthPoll(
      activeFlow.userCode
        ? Math.max(oauthDeviceFallbackDelay, oauthPollDelay(status.pollIntervalSeconds))
        : oauthPollDelay(status.pollIntervalSeconds),
      activeFlow.manualAuthorizationCode && oauthManualRecovery,
    );
  } catch (error) {
    if (oauthFlow.value?.flowId !== activeFlow.flowId) return;
    if (error instanceof ApiError && error.status === 404) {
      await failOAuth(activeFlow.flowId, oauthErrorCodeMessage("OAUTH_STATE_INVALID"));
      return;
    }
    fieldError.value = t("account.oauth.pendingRetry");
    scheduleOAuthPoll(
      3000,
      activeFlow.manualAuthorizationCode && oauthManualRecovery,
    );
  } finally {
    oauthPollInFlight = false;
    if (oauthEventPending) {
      oauthEventPending = false;
      const pendingFlow = oauthFlow.value;
      if (pendingFlow) {
        scheduleOAuthPoll(
          250,
          pendingFlow.manualAuthorizationCode && oauthManualRecovery,
        );
      }
    }
  }
}

async function completeOAuth(activeFlow: ActiveOAuthFlow): Promise<void> {
  stopOAuthPolling();
  oauthFlow.value = null;
  oauthManualCode.value = "";
  oauthManualRecovery = false;
  void closeMailOAuthWindow(activeFlow.flowId);
  stage.value = "commit";
  await loadWorkspace();
  await nextTick();
  stage.value = "sync";
  addToast(
    wasDisconnected
      ? t("account.toast.oauthReauthorized")
      : isEditing.value
        ? t("account.toast.oauthUpdated")
        : t("account.toast.oauthConnected"),
    "success",
  );
  stage.value = "done";
  emit("close");
}

async function cleanupOAuthFlow(flowID: string): Promise<void> {
  await api.delete(`/api/v1/accounts/oauth/flows/${encodeURIComponent(flowID)}`).catch(() => undefined);
}

function resetCancelledOAuth(flowID: string): void {
  stopOAuthPolling();
  if (oauthFlow.value?.flowId === flowID) {
    oauthFlow.value = null;
    oauthManualCode.value = "";
    oauthManualRecovery = false;
    void closeMailOAuthWindow(flowID);
    stage.value = "idle";
    submitted.value = false;
    fieldError.value = "";
  }
  oauthCancelling.value = false;
}

async function failOAuth(flowID: string, message: string): Promise<void> {
  stopOAuthPolling();
  oauthFlow.value = null;
  oauthManualCode.value = "";
  oauthManualSubmitting.value = false;
  oauthManualRecovery = false;
  void closeMailOAuthWindow(flowID);
  stage.value = "idle";
  submitted.value = false;
  fieldError.value = message;
  await cleanupOAuthFlow(flowID);
}

async function cancelOAuth(): Promise<boolean> {
  const activeFlow = oauthFlow.value;
  if (!activeFlow || oauthCancelling.value) return false;
  oauthCancelling.value = true;
  stopOAuthPolling();
  try {
    await api.delete(`/api/v1/accounts/oauth/flows/${encodeURIComponent(activeFlow.flowId)}`);
  } catch (error) {
    if (oauthFlow.value?.flowId === activeFlow.flowId) {
      const completionInProgress =
        error instanceof ApiError && error.code === "OAUTH_FLOW_IN_PROGRESS";
      fieldError.value =
        completionInProgress
          ? t("account.oauth.alreadyCompleting")
          : fieldMessage(error);
      if (completionInProgress && activeFlow.manualAuthorizationCode) {
        oauthManualRecovery = true;
      }
      scheduleOAuthPoll(
        activeFlow.userCode ? oauthPollDelay(activeFlow.pollIntervalSeconds, 5000) : 1500,
        activeFlow.manualAuthorizationCode && oauthManualRecovery,
      );
    }
    oauthCancelling.value = false;
    return false;
  }
  if (oauthFlow.value?.flowId === activeFlow.flowId) {
    resetCancelledOAuth(activeFlow.flowId);
  }
  oauthCancelling.value = false;
  return true;
}

async function resumeOAuth(): Promise<void> {
  const activeFlow = oauthFlow.value;
  if (!activeFlow) return;
  fieldError.value = "";
  try {
    let launchMode: MailOAuthLaunchMode | null;
    if (
      activeFlow.userCode ||
      activeFlow.manualAuthorizationCode ||
      (!isDesktopRuntime() && oauthUsesPublicCallback(activeFlow.authorizationUrl))
    ) {
      const reservedWindow = reserveExternalURLWindow();
      const opened = await openExternalURL(activeFlow.authorizationUrl, reservedWindow);
      if (!opened) releaseExternalURLWindow(reservedWindow);
      launchMode = externalLaunchMode(opened);
    } else {
      launchMode = await openMailOAuthWindow(activeFlow.flowId, activeFlow.authorizationUrl);
    }
    if (oauthFlow.value?.flowId !== activeFlow.flowId) return;
    oauthFlow.value.launchMode = launchMode;
    scheduleOAuthPoll(
      activeFlow.userCode ? oauthPollDelay(activeFlow.pollIntervalSeconds, 5000) : 500,
    );
  } catch (error) {
    if (oauthFlow.value?.flowId !== activeFlow.flowId) return;
    fieldError.value = fieldMessage(error);
    scheduleOAuthPoll();
  }
}

async function submitManualOAuthCode(): Promise<void> {
  const activeFlow = oauthFlow.value;
  if (!activeFlow || !activeFlow.manualAuthorizationCode || oauthManualSubmitting.value) return;
  const raw = oauthManualCode.value.trim();
  if (!raw) {
    fieldError.value = t("account.oauth.errors.authorizationCodeRequired");
    return;
  }
  let code = raw;
  if (/^https?:\/\//i.test(raw)) {
    let callback: URL;
    try {
      callback = new URL(raw);
    } catch {
      fieldError.value = t("account.oauth.errors.authorizationCodeInvalid");
      return;
    }
    const parameters = new URLSearchParams(callback.search || callback.hash.slice(1));
    if (parameters.get("error") === "access_denied") {
      fieldError.value = t("account.oauth.errors.denied");
      return;
    }
    if (parameters.get("state") !== activeFlow.flowId) {
      fieldError.value = t("account.oauth.errors.authorizationStateMismatch");
      return;
    }
    code = parameters.get("code")?.trim() ?? "";
  }
  if (!code) {
    fieldError.value = t("account.oauth.errors.authorizationCodeRequired");
    return;
  }

  stopOAuthPolling();
  oauthManualRecovery = false;
  oauthManualSubmitting.value = true;
  fieldError.value = "";
  try {
    const status = await api.post<MailOAuthStatus>(
      `/api/v1/accounts/oauth/flows/${encodeURIComponent(activeFlow.flowId)}/authorization-code`,
      { code },
    );
    if (oauthFlow.value?.flowId !== activeFlow.flowId) return;
    if (status.status !== "completed") {
      fieldError.value = oauthErrorCodeMessage(status.errorCode);
      oauthManualRecovery = true;
      scheduleOAuthPoll(700, true);
      return;
    }
    await completeOAuth(activeFlow);
  } catch (error) {
    if (oauthFlow.value?.flowId !== activeFlow.flowId) return;
    if (error instanceof ApiError && error.status === 404) {
      await failOAuth(activeFlow.flowId, oauthErrorCodeMessage("OAUTH_STATE_INVALID"));
      return;
    }
    fieldError.value = fieldMessage(error);
    oauthManualRecovery =
      !(error instanceof ApiError) || error.status === 409 || error.status >= 500;
    if (oauthManualRecovery) {
      scheduleOAuthPoll(700, true);
    }
  } finally {
    oauthManualSubmitting.value = false;
  }
}

function openBackupOAuthLink(event: MouseEvent): void {
  if (!isDesktopRuntime() && !isStandaloneWebApp()) return;
  event.preventDefault();
  void resumeOAuth();
}

async function copyOAuthLink(): Promise<void> {
  const activeFlow = oauthFlow.value;
  if (!activeFlow) return;
  try {
    await copyText(activeFlow.authorizationUrl);
    oauthCopied.value = true;
    addToast(t("account.oauth.copied"), "success");
  } catch (error) {
    fieldError.value = errorMessage(error);
  }
}

async function copyOAuthCode(): Promise<void> {
  const code = oauthFlow.value?.userCode;
  if (!code) return;
  try {
    await copyText(code);
    oauthCodeCopied.value = true;
    addToast(t("account.oauth.codeCopied"), "success");
  } catch (error) {
    fieldError.value = errorMessage(error);
  }
}

function handleOAuthWindowReturn(): void {
  if (oauthFlow.value) void pollOAuth();
}

function handleOAuthVisibility(): void {
  if (document.visibilityState === "visible") handleOAuthWindowReturn();
}

async function closeDialog(): Promise<void> {
  if (oauthFlow.value) {
    if (await cancelOAuth()) emit("close");
    return;
  }
  if (working.value) return;
  emit("close");
}

async function submit(): Promise<void> {
  if (working.value || mailDiscoveryLoading.value) return;
  submitted.value = true;
  if (!validate()) {
    submitted.value = false;
    return;
  }
  if (isLocal.value) {
    try {
      await createLocalWorkspace(form.name.trim(), form.email.trim());
      emit("close");
    } catch (error) {
      fieldError.value = errorMessage(error);
      submitted.value = false;
    }
    return;
  }
  if (isOAuthProvider.value) {
    await submitOAuth();
    return;
  }

  stage.value = "verify";
  connectionTested.value = false;
  try {
    const payload = connectionPayload();
    if (editingAccount.value) {
      await api.patch<{ account: Account; connection: AccountConnection }>(
        `/api/v1/accounts/${encodeURIComponent(editingAccount.value.id)}/connection`,
        payload,
      );
    } else {
      await api.post<{ account: Account; connection: AccountConnection }>("/api/v1/accounts/imap", payload);
    }
    stage.value = "commit";
    await loadWorkspace();
    await nextTick();
    stage.value = "sync";
    addToast(
      wasDisconnected
        ? t("account.toast.reconnected")
        : isEditing.value
          ? t("account.toast.updated")
          : t("account.toast.connected"),
      "success",
    );
    stage.value = "done";
    emit("close");
  } catch (error) {
    stage.value = "idle";
    submitted.value = false;
    fieldError.value = fieldMessage(error);
  }
}
</script>

<template>
  <ModalShell
    :title="dialogTitle"
    :eyebrow="t('account.eyebrow')"
    size="large"
    fixed-height
    @close="closeDialog"
  >
    <form class="stack-form account-form" novalidate @submit.prevent="submit">
      <div v-if="!isEditing" class="provider-grid motion-choice" role="radiogroup" :aria-label="t('account.providerType')">
        <button
          v-for="provider in providers"
          :key="provider.id"
          class="provider-option"
          :class="{ 'is-selected': form.provider === provider.id }"
          type="button"
          role="radio"
          :aria-checked="form.provider === provider.id"
          :disabled="working || (provider.id === 'microsoft' && !oauthBrowserLoginAvailable)"
          @click="selectProvider(provider.id)"
        >
          <span class="provider-option__icon"><component :is="provider.icon" :size="21" /></span>
          <span class="provider-option__copy">
            <strong>{{ provider.label }}</strong>
            <small>{{ provider.note }}</small>
          </span>
          <span v-if="form.provider === provider.id" class="provider-option__check"><Check :size="14" /></span>
          <MotionTabSlider
            :active="form.provider === provider.id"
            layout-id="account-provider-slider"
            border-radius="var(--radius-md)"
            variant="soft"
          />
        </button>
      </div>

      <section v-if="!isOAuthProvider" class="account-form__section">
        <div class="account-form__section-head">
          <div>
            <p class="eyebrow">{{ t("account.identity.eyebrow") }}</p>
            <h3>{{ t("account.identity.title") }}</h3>
          </div>
          <span class="account-form__privacy"><LockKeyhole :size="13" /> {{ t("account.identity.private") }}</span>
        </div>
        <div class="form-grid">
          <label class="field">
            <span>{{ t("account.fields.displayName") }}</span>
            <input v-model="form.name" autocomplete="name" placeholder="Aster Studio" autofocus />
          </label>
          <label class="field">
            <span>{{ t("account.fields.email") }}</span>
            <input
              v-model="form.email"
              type="email"
              autocomplete="email"
              placeholder="hello@example.com"
              :readonly="isEditing"
            />
          </label>
        </div>
        <div v-if="isIMAPProvider && !isGmailPassword && !isEditing" class="mail-discovery">
          <div class="mail-discovery__action">
            <button
              class="button button--soft button--compact"
              type="button"
              :disabled="mailDiscoveryLoading || working"
              @click="discoverMailboxNow"
            >
              <LoaderCircle v-if="mailDiscoveryLoading" :size="14" class="spinning" />
              <RefreshCw v-else :size="14" />
              {{
                mailDiscoveryLoading
                  ? t("account.discovery.detecting")
                  : t("account.discovery.action")
              }}
            </button>
            <p class="form-help">{{ t("account.discovery.hint") }}</p>
          </div>
          <p v-if="mailDiscovery" class="mail-discovery__result" role="status">
            <CheckCircle2 :size="15" />
            <span>
              {{
                t("account.discovery.found", {
                  source: discoverySourceLabel(mailDiscovery.source),
                })
              }}
              <template v-if="mailDiscovery.providerName"> · {{ mailDiscovery.providerName }}</template>
            </span>
          </p>
          <p v-else-if="mailDiscoveryError" class="form-error" role="alert">
            {{ mailDiscoveryError }}
          </p>
          <p v-if="mailDiscovery?.appPasswordHint" class="mail-discovery__hint">
            {{ t("account.discovery.appPassword") }}
            <a
              v-if="mailDiscovery.appPasswordHint.url"
              :href="mailDiscovery.appPasswordHint.url"
              target="_blank"
              rel="noopener noreferrer"
            >
              {{ mailDiscovery.appPasswordHint.provider || t("account.discovery.appPasswordLink") }}
            </a>
          </p>
        </div>
      </section>

      <section
        v-if="supportsCalendarSync || supportsContactsSync"
        class="account-form__section account-sync-section"
      >
        <div class="account-form__section-head">
          <div>
            <p class="eyebrow">{{ t("account.sync.eyebrow") }}</p>
            <h3>{{ t("account.sync.title") }}</h3>
          </div>
          <span class="security-chip">{{ t("account.sync.readOnly") }}</span>
        </div>
        <div class="account-sync-grid">
          <label v-if="supportsCalendarSync" class="account-sync-choice" :class="{ 'is-selected': form.syncCalendar }">
            <input v-model="form.syncCalendar" type="checkbox" :disabled="working" />
            <span class="account-sync-choice__icon" aria-hidden="true"><CalendarDays :size="18" /></span>
            <span>
              <strong>{{ t("account.sync.calendar") }}</strong>
              <small>{{ t("account.sync.calendarNote") }}</small>
            </span>
          </label>
          <label v-if="supportsContactsSync" class="account-sync-choice" :class="{ 'is-selected': form.syncContacts }">
            <input v-model="form.syncContacts" type="checkbox" :disabled="working" />
            <span class="account-sync-choice__icon" aria-hidden="true"><ContactRound :size="18" /></span>
            <span>
              <strong>{{ t("account.sync.contacts") }}</strong>
              <small>{{ t("account.sync.contactsNote") }}</small>
            </span>
          </label>
        </div>
      </section>

      <section
        v-if="!isLocal && (isOAuthProvider || isIMAPProvider)"
        class="account-form__section account-sync-policy"
      >
        <div class="account-form__section-head">
          <div>
            <p class="eyebrow">{{ t("account.syncPolicy.eyebrow") }}</p>
            <h3>{{ t("account.syncPolicy.title") }}</h3>
          </div>
          <span class="security-chip">{{ t("account.syncPolicy.perAccount") }}</span>
        </div>
        <div class="account-sync-policy__grid">
          <label class="field account-sync-policy__field">
            <span>{{ t("account.syncPolicy.interval") }}</span>
            <span class="account-sync-policy__input">
              <input
                v-model.number="form.syncIntervalMinutes"
                type="number"
                min="1"
                max="1440"
                step="1"
                inputmode="numeric"
                :disabled="working"
              />
              <span>{{ t("account.syncPolicy.minutes") }}</span>
            </span>
            <small>{{ t("account.syncPolicy.intervalNote") }}</small>
          </label>
          <label class="field account-sync-policy__field">
            <span>{{ t("account.syncPolicy.messageLimit") }}</span>
            <span class="account-sync-policy__input">
              <input
                v-model.number="form.syncMessageLimit"
                type="number"
                min="10"
                max="5000"
                step="10"
                inputmode="numeric"
                :disabled="working"
              />
              <span>{{ t("account.syncPolicy.messages") }}</span>
            </span>
            <small>{{ t("account.syncPolicy.messageLimitNote") }}</small>
          </label>
        </div>
      </section>

      <template v-if="isOAuthProvider">
        <section class="oauth-connect-panel">
          <div class="oauth-connect-panel__intro">
            <span class="oauth-connect-panel__icon">
              <ShieldCheck :size="20" />
            </span>
            <div>
              <p class="eyebrow">
                {{
                  form.provider === "microsoft"
                    ? t("account.oauth.microsoftEyebrow")
                    : t("account.oauth.eyebrow")
                }}
              </p>
              <h3>{{ isEditing ? t("account.dialog.reauthorize", { provider: oauthProviderName }) : t("account.oauth.connectTitle", { provider: oauthProviderName }) }}</h3>
              <p v-if="isEditing">
                {{ oauthIntroDescription }}
              </p>
              <p v-else>
                {{ oauthIntroDescription }}
              </p>
              <p
                v-if="!isEditing && mailDiscovery?.oauthProvider === form.provider"
                class="form-help"
              >
                {{
                  t("account.discovery.oauthFound", {
                    source: discoverySourceLabel(mailDiscovery.source),
                    provider: oauthProviderName,
                  })
                }}
              </p>
            </div>
            <span class="security-chip">
              <ShieldCheck :size="13" />
              {{ oauthFlowLabel }}
            </span>
          </div>
          <ul class="oauth-facts">
            <li><Check :size="14" /> {{ t("account.oauth.facts.noPassword") }}</li>
            <li><Check :size="14" /> {{ t("account.oauth.facts.refresh") }}</li>
            <li><Check :size="14" /> {{ t("account.oauth.facts.reconnect") }}</li>
          </ul>
        </section>

        <div v-if="oauthFlow" class="oauth-authorization" aria-live="polite">
          <div class="oauth-authorization__status">
            <span><LoaderCircle :size="19" class="spinning" /></span>
            <div>
              <strong>
                {{
                  oauthUsesManualCode
                    ? t("account.oauth.manualCodeTitle", { provider: oauthProviderName })
                    : oauthUsesDeviceCode
                      ? t("account.oauth.deviceTitle")
                      : t("account.oauth.waitingTitle")
                }}
              </strong>
              <p>
                {{
                  oauthUsesManualCode
                    ? t("account.oauth.manualCodeBody", { provider: oauthProviderName })
                    : oauthUsesDeviceCode
                      ? t("account.oauth.deviceBody")
                      : oauthFlow.launchMode === "system-browser"
                        ? t("account.oauth.waitingBodySystem")
                        : oauthFlow.launchMode
                          ? t("account.oauth.waitingBodyOpen")
                          : t("account.oauth.waitingBodyManual")
                }}
              </p>
            </div>
          </div>
          <div v-if="oauthFlow.userCode" class="oauth-device-code">
            <span>{{ t("account.oauth.deviceCodeLabel") }}</span>
            <div>
              <code>{{ oauthFlow.userCode }}</code>
              <button
                class="button button--soft button--compact"
                type="button"
                :aria-label="t('account.oauth.copyCode')"
                @click="copyOAuthCode"
              >
                <Check v-if="oauthCodeCopied" :size="14" />
                <Copy v-else :size="14" />
                {{ oauthCodeCopied ? t("account.oauth.copied") : t("account.oauth.copyCode") }}
              </button>
            </div>
          </div>
          <form
            v-if="oauthUsesManualCode"
            class="oauth-manual-code"
            @submit.prevent="submitManualOAuthCode"
          >
            <label>
              <span>{{ t("account.oauth.manualCodeLabel") }}</span>
              <textarea
                v-model="oauthManualCode"
                rows="2"
                autocomplete="off"
                autocapitalize="none"
                spellcheck="false"
                :placeholder="t('account.oauth.manualCodePlaceholder')"
                :disabled="oauthManualSubmitting"
              ></textarea>
              <small>{{ t("account.oauth.manualCodeHint") }}</small>
            </label>
            <button
              class="button button--primary button--compact"
              type="submit"
              :disabled="oauthManualSubmitting || !oauthManualCode.trim()"
            >
              <LoaderCircle v-if="oauthManualSubmitting" :size="14" class="spinning" />
              <ShieldCheck v-else :size="14" />
              {{
                oauthManualSubmitting
                  ? t("account.oauth.manualCodeSubmitting")
                  : t("account.oauth.manualCodeSubmit")
              }}
            </button>
          </form>
          <div class="oauth-authorization__actions">
            <button class="button button--soft button--compact" type="button" @click="resumeOAuth">
              <ExternalLink :size="14" />
              {{
                oauthUsesDeviceCode
                  ? oauthFlow.launchMode
                    ? t("account.oauth.reopenVerification")
                    : t("account.oauth.openVerification")
                  : oauthFlow.launchMode
                    ? t("account.oauth.reopen")
                    : t("account.oauth.open")
              }}
            </button>
            <a
              class="oauth-authorization__link"
              :href="oauthFlow.authorizationUrl"
              target="_blank"
              rel="noopener noreferrer"
              @click="openBackupOAuthLink"
            >
              {{
                oauthUsesDeviceCode
                  ? t("account.oauth.verificationLink")
                  : t("account.oauth.fallbackLink")
              }}
            </a>
            <button class="oauth-authorization__link" type="button" @click="copyOAuthLink">
              <Copy :size="12" aria-hidden="true" />
              {{
                oauthCopied
                  ? t("account.oauth.copied")
                  : oauthUsesDeviceCode
                    ? t("account.oauth.copyVerificationLink")
                    : t("account.oauth.copyLink")
              }}
            </button>
            <button
              class="button button--quiet button--compact"
              type="button"
              :disabled="oauthCancelling || oauthManualSubmitting"
              @click="cancelOAuth"
            >
              {{ t("account.oauth.cancel") }}
            </button>
          </div>
          <p class="oauth-authorization__meta">
            {{ t("account.oauth.expires", { time: shortTime(oauthFlow.expiresAt) }) }}
            {{ t("account.oauth.identityCheck") }}
          </p>
        </div>

        <div v-else-if="oauthProvidersError" class="oauth-config-notice" role="alert">
          <CircleAlert :size="18" />
          <div>
            <strong>{{ t("account.oauth.configErrorTitle") }}</strong>
            <p>{{ oauthProvidersError }}</p>
          </div>
        </div>

        <div v-else-if="!oauthBrowserLoginAvailable" class="oauth-config-notice" role="status">
          <CircleAlert :size="18" />
          <div>
            <strong>{{ t("account.oauth.configUnavailable") }}</strong>
            <p>{{ t("account.oauth.unavailableBody") }}</p>
          </div>
        </div>

        <div
          v-else-if="!oauthProvidersLoading && !selectedOAuthProvider?.configured"
          class="oauth-config-notice"
          role="status"
        >
          <CircleAlert :size="18" />
          <div>
            <strong>{{ t("account.oauth.notConfiguredTitle", { provider: oauthProviderName }) }}</strong>
            <p>
              {{ t("account.oauth.notConfiguredBefore") }}
              <code>&lt;dataDir&gt;/oauth.json</code>
              {{ t("account.oauth.notConfiguredMiddle") }}
              <code>docs/mail-accounts/oauth-setup.md</code>.
            </p>
          </div>
        </div>

        <div v-else-if="!oauthFlow" class="credential-note">
          <LockKeyhole :size="16" />
          <p>
            <strong>{{ t("account.oauth.credentialTitle") }}</strong>
            <span>{{ t("account.oauth.credentialBody") }}</span>
          </p>
        </div>
      </template>

      <template v-else-if="isIMAPProvider">
        <section v-if="isGmailPassword" class="account-form__section gmail-app-password">
          <div class="imap-server-section__title">
            <span><KeyRound :size="17" /></span>
            <div>
              <h3>{{ t("account.gmailPassword.setupTitle") }}</h3>
              <p>{{ t("account.gmailPassword.setupBody") }}</p>
            </div>
            <span class="security-chip"><ShieldCheck :size="13" /> 2FA + IMAP</span>
          </div>
          <ol class="gmail-app-password__steps">
            <li>{{ t("account.gmailPassword.stepTwoFactor") }}</li>
            <li>{{ t("account.gmailPassword.stepImap") }}</li>
            <li>{{ t("account.gmailPassword.stepGenerate") }}</li>
          </ol>
          <div class="gmail-app-password__links">
            <button
              class="button button--soft button--compact"
              type="button"
              @click="openGmailSetupPage('https://myaccount.google.com/apppasswords')"
            >
              <ExternalLink :size="14" />
              {{ t("account.gmailPassword.openAppPasswords") }}
            </button>
            <button
              class="button button--soft button--compact"
              type="button"
              @click="openGmailSetupPage('https://mail.google.com/mail/u/0/#settings/fwdandpop')"
            >
              <ExternalLink :size="14" />
              {{ t("account.gmailPassword.openImapSettings") }}
            </button>
          </div>
          <label class="field gmail-app-password__field">
            <span>{{ t("account.gmailPassword.field") }}</span>
            <span class="password-control">
              <input
                v-model="gmailAppPassword"
                :type="showSecrets ? 'text' : 'password'"
                autocomplete="off"
                autocapitalize="none"
                spellcheck="false"
                :placeholder="t('account.gmailPassword.placeholder')"
              />
              <button
                type="button"
                :aria-label="showSecrets ? t('account.hidePassword') : t('account.showPassword')"
                @click="showSecrets = !showSecrets"
              >
                <EyeOff v-if="showSecrets" :size="15" /><Eye v-else :size="15" />
              </button>
            </span>
          </label>
          <div class="gmail-app-password__servers">
            <span><strong>IMAP</strong> imap.gmail.com · 993 · TLS</span>
            <span><strong>SMTP</strong> smtp.gmail.com · 465 · TLS</span>
          </div>
          <p class="form-help">{{ t("account.gmailPassword.workspaceNote") }}</p>
          <button
            class="button button--soft button--compact"
            type="button"
            :disabled="working"
            @click="setGmailAuthMode('oauth')"
          >
            <ShieldCheck :size="14" />
            {{ t("account.gmailPassword.useBrowser") }}
          </button>
        </section>

        <template v-if="!isGmailPassword">
        <section class="account-form__section">
          <div class="account-form__section-head">
            <div>
              <p class="eyebrow">{{ t("account.imap.presetEyebrow") }}</p>
              <h3>{{ t("account.imap.configTitle") }}</h3>
            </div>
            <label class="preset-select">
              <span class="sr-only">{{ t("account.imap.presetLabel") }}</span>
              <UiSelect
                v-model="form.preset"
                :options="presetOptions"
                :aria-label="t('account.imap.presetLabel')"
                @change="applyPreset"
              />
            </label>
          </div>
          <p class="form-help">{{ t("account.imap.help") }}</p>
        </section>

        <section class="account-form__section imap-server-section">
          <div class="imap-server-section__title">
            <span><Server :size="17" /></span>
            <div>
              <h3>{{ isPOP3Receive ? t("account.pop3.incomingTitle") : t("account.imap.incomingTitle") }}</h3>
              <p>{{ isPOP3Receive ? t("account.pop3.incomingBody") : t("account.imap.incomingBody") }}</p>
            </div>
            <span class="security-chip"><ShieldCheck :size="13" /> TLS 1.2+</span>
          </div>
          <div
            v-if="!isGmailPassword"
            class="receive-protocol motion-choice"
            role="radiogroup"
            :aria-label="t('account.receiveProtocol.label')"
          >
            <button
              type="button"
              role="radio"
              :aria-checked="!isPOP3Receive"
              :class="{ 'is-selected': !isPOP3Receive }"
              :disabled="working"
              @click="setReceiveProtocol('imap')"
            >
              {{ t("account.receiveProtocol.imap") }}
              <MotionTabSlider
                :active="!isPOP3Receive"
                layout-id="account-receive-protocol-slider"
                border-radius="var(--radius-sm)"
                variant="soft"
              />
            </button>
            <button
              type="button"
              role="radio"
              :aria-checked="isPOP3Receive"
              :class="{ 'is-selected': isPOP3Receive }"
              :disabled="working"
              @click="setReceiveProtocol('pop3')"
            >
              {{ t("account.receiveProtocol.pop3") }}
              <MotionTabSlider
                :active="isPOP3Receive"
                layout-id="account-receive-protocol-slider"
                border-radius="var(--radius-sm)"
                variant="soft"
              />
            </button>
          </div>
          <p v-if="isPOP3Receive" class="form-help">{{ t("account.receiveProtocol.pop3Note") }}</p>
          <template v-if="isPOP3Receive">
            <div class="form-grid form-grid--endpoint">
              <label class="field imap-server-section__host">
                <span>{{ t("account.fields.pop3Host") }}</span>
                <input v-model="form.pop3Host" autocomplete="off" placeholder="pop.example.com" spellcheck="false" />
              </label>
              <label class="field">
                <span>{{ t("account.fields.port") }}</span>
                <input v-model.number="form.pop3Port" type="number" min="1" max="65535" inputmode="numeric" />
              </label>
              <label class="field">
                <span>{{ t("account.fields.security") }}</span>
                <UiSelect
                  v-model="form.pop3Security"
                  :options="securityOptions"
                  :aria-label="t('account.fields.security')"
                />
              </label>
            </div>
            <div class="form-grid">
              <label class="field">
                <span>{{ t("account.fields.pop3Username") }}</span>
                <input v-model="form.pop3Username" autocomplete="username" placeholder="name@example.com" spellcheck="false" />
              </label>
              <label class="field">
                <span>{{ needsPassword ? t("account.fields.pop3Password") : t("account.fields.pop3NewPassword") }}</span>
                <span class="password-control">
                  <input
                    v-model="form.pop3Password"
                    :type="showSecrets ? 'text' : 'password'"
                    autocomplete="new-password"
                    :placeholder="needsPassword ? t('account.placeholders.password') : t('account.placeholders.keepPassword')"
                  />
                  <button
                    type="button"
                    :aria-label="showSecrets ? t('account.hidePassword') : t('account.showPassword')"
                    @click="showSecrets = !showSecrets"
                  >
                    <EyeOff v-if="showSecrets" :size="15" /><Eye v-else :size="15" />
                  </button>
                </span>
              </label>
            </div>
          </template>
          <template v-else>
            <div class="form-grid form-grid--endpoint">
              <label class="field imap-server-section__host">
                <span>{{ t("account.fields.imapHost") }}</span>
                <input v-model="form.imapHost" autocomplete="off" placeholder="imap.example.com" spellcheck="false" />
              </label>
              <label class="field">
                <span>{{ t("account.fields.port") }}</span>
                <input v-model.number="form.imapPort" type="number" min="1" max="65535" inputmode="numeric" />
              </label>
              <label class="field">
                <span>{{ t("account.fields.security") }}</span>
                <UiSelect
                  v-model="form.imapSecurity"
                  :options="securityOptions"
                  :aria-label="t('account.fields.security')"
                />
              </label>
            </div>
            <div class="form-grid">
              <label class="field">
                <span>{{ t("account.fields.imapUsername") }}</span>
                <input v-model="form.imapUsername" autocomplete="username" placeholder="name@example.com" spellcheck="false" />
              </label>
              <label class="field">
                <span>{{ needsPassword ? t("account.fields.imapPassword") : t("account.fields.imapNewPassword") }}</span>
                <span class="password-control">
                  <input
                    v-model="form.imapPassword"
                    :type="showSecrets ? 'text' : 'password'"
                    autocomplete="new-password"
                    :placeholder="needsPassword ? t('account.placeholders.password') : t('account.placeholders.keepPassword')"
                  />
                  <button
                    type="button"
                    :aria-label="showSecrets ? t('account.hidePassword') : t('account.showPassword')"
                    @click="showSecrets = !showSecrets"
                  >
                    <EyeOff v-if="showSecrets" :size="15" /><Eye v-else :size="15" />
                  </button>
                </span>
              </label>
            </div>
          </template>
        </section>

        <section class="account-form__section imap-server-section">
          <div class="imap-server-section__title">
            <span><KeyRound :size="17" /></span>
            <div><h3>{{ t("account.smtp.outgoingTitle") }}</h3><p>{{ t("account.smtp.outgoingBody") }}</p></div>
            <span class="security-chip"><ShieldCheck :size="13" /> AUTH + TLS</span>
          </div>
          <div class="form-grid form-grid--endpoint">
            <label class="field imap-server-section__host">
              <span>{{ t("account.fields.smtpHost") }}</span>
              <input v-model="form.smtpHost" autocomplete="off" placeholder="smtp.example.com" spellcheck="false" />
            </label>
            <label class="field">
              <span>{{ t("account.fields.port") }}</span>
              <input v-model.number="form.smtpPort" type="number" min="1" max="65535" inputmode="numeric" />
            </label>
            <label class="field">
              <span>{{ t("account.fields.security") }}</span>
              <UiSelect
                v-model="form.smtpSecurity"
                :options="securityOptions"
                :aria-label="t('account.fields.security')"
              />
            </label>
          </div>
          <div class="form-grid">
            <label class="field">
              <span>{{ t("account.fields.smtpUsername") }}</span>
              <input v-model="form.smtpUsername" autocomplete="username" placeholder="name@example.com" spellcheck="false" />
            </label>
            <label class="field">
              <span>{{ needsPassword ? t("account.fields.smtpPassword") : t("account.fields.smtpNewPassword") }}</span>
              <span class="password-control">
                <input
                  v-model="form.smtpPassword"
                  :type="showSecrets ? 'text' : 'password'"
                  autocomplete="new-password"
                  :placeholder="needsPassword ? t('account.placeholders.password') : t('account.placeholders.keepPassword')"
                />
                <button
                  type="button"
                  :aria-label="showSecrets ? t('account.hidePassword') : t('account.showPassword')"
                  @click="showSecrets = !showSecrets"
                >
                  <EyeOff v-if="showSecrets" :size="15" /><Eye v-else :size="15" />
                </button>
              </span>
            </label>
          </div>
        </section>
        </template>

        <div class="credential-note">
          <LockKeyhole :size="16" />
          <p><strong>{{ t("account.credentials.title") }}</strong><span>{{ t("account.credentials.body") }}</span></p>
        </div>
      </template>

      <div v-else class="inline-notice">
        <HardDrive :size="18" />
        <p>{{ t("account.localNotice") }}</p>
      </div>

      <button
        v-if="isOAuthProvider"
        class="oauth-advanced-toggle"
        type="button"
        :aria-expanded="oauthAdvancedOpen"
        aria-controls="oauth-advanced-options"
        @click="oauthAdvancedOpen = !oauthAdvancedOpen"
      >
        <span>{{ t("account.oauth.advanced") }}</span>
        <ChevronDown :size="16" :class="{ 'is-open': oauthAdvancedOpen }" />
      </button>

      <template v-if="!isOAuthProvider || oauthAdvancedOpen">
      <button
        v-if="form.provider === 'gmail' && !isEditing && isOAuthProvider"
        class="button button--soft button--compact"
        type="button"
        :disabled="working"
        @click="setGmailAuthMode('password')"
      >
        <KeyRound :size="14" />
        {{ t("account.gmailPassword.usePassword") }}
      </button>

      <section
        id="oauth-advanced-options"
        v-if="isOAuthProvider || isIMAPProvider"
        class="account-form__section proxy-section"
      >
        <div class="account-form__section-head">
          <div>
            <p class="eyebrow">{{ t("account.proxy.eyebrow") }}</p>
            <h3>{{ t("account.proxy.title") }}</h3>
          </div>
          <label class="preset-select">
            <span class="sr-only">{{ t("account.proxy.type") }}</span>
            <UiSelect
              v-model="form.proxyType"
              :options="proxyOptions"
              :aria-label="t('account.proxy.type')"
            />
          </label>
        </div>
        <p v-if="form.proxyType === 'direct'" class="form-help">{{ t("account.proxy.directHelp") }}</p>
        <template v-else>
          <div class="form-grid form-grid--endpoint">
            <label class="field imap-server-section__host">
              <span>{{ t("account.proxy.host") }}</span>
              <input v-model="form.proxyHost" autocomplete="off" placeholder="127.0.0.1" spellcheck="false" />
            </label>
            <label class="field">
              <span>{{ t("account.fields.port") }}</span>
              <input v-model.number="form.proxyPort" type="number" min="1" max="65535" inputmode="numeric" />
            </label>
          </div>
          <div class="form-grid">
            <label class="field">
              <span>{{ t("account.proxy.username") }}</span>
              <input v-model="form.proxyUsername" autocomplete="username" :placeholder="t('account.proxy.optional')" spellcheck="false" />
            </label>
            <label class="field">
              <span>{{ t("account.proxy.password") }}</span>
              <span class="password-control">
                <input
                  v-model="form.proxyPassword"
                  :type="showSecrets ? 'text' : 'password'"
                  autocomplete="new-password"
                  :placeholder="existingConnection?.enabled && existingConnection?.proxyUsername ? t('account.placeholders.keepPassword') : t('account.proxy.optional')"
                />
                <button type="button" :aria-label="showSecrets ? t('account.hidePassword') : t('account.showPassword')" @click="showSecrets = !showSecrets">
                  <EyeOff v-if="showSecrets" :size="15" /><Eye v-else :size="15" />
                </button>
              </span>
            </label>
          </div>
          <p class="form-help"><Globe2 :size="13" /> {{ t("account.proxy.help") }}</p>
        </template>
      </section>

      <div class="field field--accent">
        <span>{{ t("account.fields.accent") }}</span>
        <div class="accent-row">
          <button
            v-for="preset in accentPresets"
            :key="preset.id"
            type="button"
            class="account-accent-swatch"
            :class="{ 'is-selected': form.accent === preset.color }"
            :style="{ '--swatch': preset.color }"
            :aria-label="t('account.selectColor', { color: preset.label })"
            :title="preset.label"
            @click="form.accent = preset.color"
          ></button>
          <UiColorPicker
            v-model="form.accent"
            class="account-accent-custom"
            :label="t('settings.appearance.accentColors.custom')"
          >
            <template #trigger="{ color }">
              <span
                class="account-accent-custom__swatch"
                :style="{ background: color }"
              >
                <Palette :size="14" />
              </span>
              <span>
                <strong>{{ t("settings.appearance.accentColors.custom") }}</strong>
                <small><bdi>{{ color.toUpperCase() }}</bdi></small>
              </span>
            </template>
          </UiColorPicker>
        </div>
      </div>
      </template>

      <Transition name="connection-progress">
        <ol v-if="submitted && isIMAPProvider" class="connection-progress" :aria-label="t('account.progress.label')">
          <li
            v-for="(label, index) in progressSteps"
            :key="label"
            :class="{ 'is-active': stageNumber === index, 'is-done': stageNumber > index }"
            :aria-current="stageNumber === index ? 'step' : undefined"
          >
            <span>
              <Check v-if="stageNumber > index" :size="13" />
              <LoaderCircle v-else-if="stageNumber === index" :size="13" class="spinning" />
              <b v-else>{{ index + 1 }}</b>
            </span>
            <strong>{{ label }}</strong>
          </li>
        </ol>
      </Transition>

      <div v-if="fieldError" class="form-error account-form__error" role="alert">
        <CircleAlert :size="16" />
        <span>{{ fieldError }}</span>
      </div>

      <div class="dialog-actions account-form__actions">
        <span v-if="isOAuthProvider" class="account-form__summary">
          <ShieldCheck :size="14" /> {{ t("account.summary.oauth") }}
        </span>
        <span v-else-if="!isLocal" class="account-form__summary">
          <CheckCircle2 :size="14" /> {{ t("account.summary.imap") }}
        </span>
        <span v-if="connectionTested" class="connection-test-status" role="status">
          <CheckCircle2 :size="14" /> {{ t("account.proxy.tested") }}
        </span>
        <button
          v-if="isIMAPProvider"
          class="button button--soft"
          type="button"
          :disabled="working || oauthCancelling"
          @click="testConnection"
        >
          <LoaderCircle v-if="testingConnection" :size="15" class="spinning" />
          <Globe2 v-else :size="15" />
          {{ testingConnection ? t("account.submit.testing") : t("account.proxy.test") }}
        </button>
        <button class="button button--ghost" type="button" :disabled="working" @click="closeDialog">{{ t("actions.cancel") }}</button>
        <button
          class="button button--primary"
          type="submit"
          :disabled="working || mailDiscoveryLoading || oauthUnavailable || oauthCancelling"
        >
          <LoaderCircle v-if="working" :size="15" class="spinning" />
          {{ submitLabel }}
        </button>
      </div>
    </form>
  </ModalShell>
</template>
