<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  CalendarDays,
  Check,
  CheckCircle2,
  ChevronDown,
  CircleAlert,
  ContactRound,
  Copy,
  ExternalLink,
  Eye,
  EyeOff,
  Globe2,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  Mail,
  Palette,
  RefreshCw,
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
  copyText,
  isDesktopRuntime,
  openExternalURL,
  releaseExternalURLWindow,
  reserveExternalURLWindow,
} from "../api";
import { ACCENT_PRESETS } from "../appearance";
import {
  addToast,
  errorMessage,
  loadWorkspace,
  MAIL_SYNC_INTERVAL_DEFAULT_MINUTES,
  MAIL_SYNC_MESSAGE_LIMIT_DEFAULT,
  state,
} from "../workspace";
import type {
  Account,
  AccountConnection,
  ConnectionTestResult,
  IMAPConnectionInput,
  MailDiscoveryResult,
  MailProviderPreset,
  MicrosoftOAuthFlowStatus,
  MicrosoftOAuthProvider,
  MicrosoftOAuthStartResult,
  OAuthAccountInput,
} from "../types";

const { t, te } = useI18n();
type Security = "tls" | "starttls";
type ProgressStage = "idle" | "verify" | "commit" | "sync" | "done";
type MailProviderID = "gmail" | "microsoft" | "imap";

const props = defineProps<{
  account?: Account | null;
  initialProvider?: "gmail" | "microsoft" | "imap";
}>();
const emit = defineEmits<{ close: [] }>();

const providers = computed(() => [
  {
    id: "gmail" as const,
    label: "Gmail",
    note: t("account.providers.gmail"),
    icon: Mail,
  },
  {
    id: "microsoft" as const,
    label: t("account.providers.microsoftLabel"),
    note: t("account.providers.microsoft"),
    icon: ShieldCheck,
  },
  {
    id: "imap" as const,
    label: t("account.providers.imapLabel"),
    note: t("account.providers.imap"),
    icon: Server,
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
    authType: "password",
    imapHost: "imap.gmail.com",
    imapPort: 993,
    imapSecurity: "tls",
    pop3Host: "pop.gmail.com",
    pop3Port: 995,
    pop3Security: "tls",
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
    .filter((preset) => preset.authType !== "oauth2")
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
  if (provider !== "imap" && provider !== "microsoft") return null;
  return props.account ?? null;
});
const existingConnection = computed(() =>
  editingAccount.value
    ? state.connections.find((connection) => connection.accountId === editingAccount.value?.id)
    : undefined,
);
const isEditing = computed(() => Boolean(editingAccount.value));
const isGmailProvider = computed(() => form.provider === "gmail");
const isMicrosoftProvider = computed(() => form.provider === "microsoft");
const isGmailPassword = computed(() => isGmailProvider.value);
const isIMAPProvider = computed(() => form.provider === "imap" || isGmailProvider.value);
const isPOP3Receive = computed(() => isIMAPProvider.value && form.receiveProtocol === "pop3");
const needsPassword = computed(() => {
  if (!isEditing.value || !existingConnection.value?.enabled) return true;
  if (isGmailProvider.value) {
    return isPOP3Receive.value
      ? !existingConnection.value.pop3Host
      : !existingConnection.value.imapHost;
  }
  return false;
});
const wasDisconnected = Boolean(existingConnection.value && !existingConnection.value.enabled);

const form = reactive({
  provider: (editingAccount.value
    ? initialProvider(editingAccount.value)
    : props.initialProvider ?? "imap") as MailProviderID,
  name: editingAccount.value?.name ?? "",
  email: editingAccount.value?.email ?? "",
  accent: editingAccount.value?.accent ?? "#2563d9",
  syncIntervalMinutes: existingConnection.value?.syncIntervalMinutes || MAIL_SYNC_INTERVAL_DEFAULT_MINUTES,
  syncMessageLimit: existingConnection.value?.syncMessageLimit || MAIL_SYNC_MESSAGE_LIMIT_DEFAULT,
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
  get: () => (isPOP3Receive.value ? form.pop3Password : form.imapPassword),
  set: (value: string) => {
    const normalized = value.replace(/\s+/g, "");
    form.pop3Password = normalized;
    form.imapPassword = normalized;
    form.smtpPassword = normalized;
  },
});

const fieldError = ref("");
const microsoftOAuthConfigured = ref<boolean | null>(null);
type MicrosoftOAuthMode = "auto" | "device_code" | "authorization_code";
// The web interface defaults to Microsoft's device authorization grant: it
// needs no inbound callback, so it works from any browser or gateway. The
// desktop app keeps the browser redirect (loopback callback) as its default.
const microsoftOAuthMode = ref<MicrosoftOAuthMode>(
  isDesktopRuntime() ? "auto" : "device_code",
);
const microsoftOAuthModes = computed<MicrosoftOAuthMode[]>(() =>
  isDesktopRuntime() ? ["auto", "device_code"] : ["device_code", "authorization_code"],
);
const microsoftOAuthModeLabels: Record<MicrosoftOAuthMode, string> = {
  auto: "account.microsoftOAuth.mode.browser",
  device_code: "account.microsoftOAuth.mode.deviceCode",
  authorization_code: "account.microsoftOAuth.mode.authorizationCode",
};
const microsoftOAuthModeHelp = computed(() =>
  t(
    microsoftOAuthMode.value === "auto"
      ? "account.microsoftOAuth.mode.browserHelp"
      : microsoftOAuthMode.value === "device_code"
        ? "account.microsoftOAuth.mode.deviceCodeHelp"
        : "account.microsoftOAuth.mode.authorizationCodeHelp",
  ),
);
const microsoftOAuthChip = computed(() =>
  microsoftOAuthMode.value === "device_code"
    ? t("account.microsoftOAuth.chipDeviceCode")
    : "PKCE S256",
);
const microsoftOAuthSummary = computed(() =>
  microsoftOAuthMode.value === "device_code"
    ? t("account.microsoftOAuth.summaryDeviceCode")
    : t("account.microsoftOAuth.summary"),
);
const microsoftOAuthFlow = ref<{
  flowId: string;
  authorizationUrl: string;
  expiresAt: string;
  manual: boolean;
  userCode: string;
  status: string;
  accountId?: string;
} | null>(null);
const microsoftOAuthCode = ref("");
const microsoftOAuthError = ref("");
const microsoftOAuthLinkCopied = ref(false);
const microsoftOAuthCodeCopied = ref(false);
const microsoftOAuthStarting = ref(false);
const microsoftOAuthCompleting = ref(false);
let microsoftOAuthPollTimer: number | undefined;
let microsoftOAuthPollSequence = 0;
let microsoftOAuthFinishing = false;
const showSecrets = ref(false);
const stage = ref<ProgressStage>("idle");
const submitted = ref(false);
const testingConnection = ref(false);
const connectionTested = ref(false);
const selectedSyncCapabilities = computed<Array<"calendar" | "contacts">>(() => {
  if (isIMAPProvider.value && !isPOP3Receive.value && (form.preset === "icloud" || form.preset === "fastmail")) {
    return ["calendar", "contacts"];
  }
  return [];
});
const supportsCalendarSync = computed(() => selectedSyncCapabilities.value.includes("calendar"));
const supportsContactsSync = computed(() => selectedSyncCapabilities.value.includes("contacts"));
const working = computed(
  () =>
    testingConnection.value ||
    microsoftOAuthStarting.value ||
    microsoftOAuthCompleting.value ||
    stage.value === "verify" ||
    stage.value === "commit" ||
    stage.value === "sync",
);
const dialogTitle = computed(() => {
  if (!isEditing.value) return t("account.dialog.connect");
  return t("account.dialog.edit");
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
  if (stage.value === "verify") return t("account.submit.verifying");
  if (stage.value === "commit" || stage.value === "sync") return t("account.submit.saving");
  if (isMicrosoftProvider.value) {
    if (microsoftOAuthStarting.value) return t("account.microsoftOAuth.starting");
    if (microsoftOAuthFlow.value && microsoftOAuthFlow.value.status !== "pending") {
      return t("account.microsoftOAuth.retry");
    }
    return isEditing.value
      ? t("account.microsoftOAuth.reauthorize")
      : t("account.microsoftOAuth.connect");
  }
  if (existingConnection.value && !existingConnection.value.enabled) return t("account.submit.reconnect");
  return isEditing.value ? t("account.submit.save") : t("account.submit.connect");
});

function initialProvider(account: Account | null): MailProviderID {
  switch (account?.provider) {
    case "microsoft":
      return "microsoft";
    case "imap":
      return isGmailConnection(account, existingConnection.value) ? "gmail" : "imap";
    default:
      return "imap";
  }
}

function isGmailConnection(account: Account | null, connection?: AccountConnection): boolean {
  if (!account) return false;
  const emailDomain = account.email.trim().toLowerCase().split("@").pop() || "";
  if (emailDomain === "gmail.com" || emailDomain === "googlemail.com") return true;
  const imapHost = connection?.imapHost?.trim().toLowerCase() || "";
  const pop3Host = connection?.pop3Host?.trim().toLowerCase() || "";
  const smtpHost = connection?.smtpHost?.trim().toLowerCase() || "";
  return (
    imapHost === "imap.gmail.com" ||
    imapHost === "imap.googlemail.com" ||
    pop3Host === "pop.gmail.com" ||
    pop3Host === "pop.googlemail.com" ||
    smtpHost === "smtp.gmail.com" ||
    smtpHost === "smtp.googlemail.com"
  );
}

function detectPreset(connection?: AccountConnection): string {
  if (!connection) return "custom";
  const preset = presets.value.find(
    (item) =>
      ((item.imapHost && item.imapHost === connection.imapHost) ||
        (item.pop3Host && item.pop3Host === connection.pop3Host)) &&
      item.smtpHost === connection.smtpHost &&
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
    if (!preset.imapHost) form.receiveProtocol = "pop3";
  }
  form.smtpHost = preset.smtpHost;
  form.smtpPort = preset.smtpPort;
  form.smtpSecurity = preset.smtpSecurity;
}

function setReceiveProtocol(protocol: "imap" | "pop3"): void {
  if (working.value || form.receiveProtocol === protocol) return;
  form.receiveProtocol = protocol;
  fieldError.value = "";
  const preset = presets.value.find((item) => item.id === form.preset);
  if (protocol === "pop3") {
    if (!form.pop3Host.trim() && preset?.pop3Host) {
      form.pop3Host = preset.pop3Host;
      form.pop3Port = preset.pop3Port ?? 995;
      form.pop3Security = preset.pop3Security === "starttls" ? "starttls" : "tls";
    }
    if (!form.pop3Username.trim()) {
      form.pop3Username = form.imapUsername.trim() || form.email.trim();
    }
    return;
  }
  if (!form.imapHost.trim() && preset?.imapHost) {
    form.imapHost = preset.imapHost;
    form.imapPort = preset.imapPort ?? 993;
    form.imapSecurity = preset.imapSecurity === "starttls" ? "starttls" : "tls";
  }
  if (!form.imapUsername.trim()) {
    form.imapUsername = form.pop3Username.trim() || form.email.trim();
  }
}

function selectProvider(provider: MailProviderID): void {
  if (form.provider === provider) return;
  if (form.provider === "microsoft" && provider !== "microsoft") {
    void cancelMicrosoftOAuthFlow();
  }
  clearMailDiscoveryTimer();
  mailDiscoverySequence++;
  mailDiscoveryLoading.value = false;
  mailDiscoveryError.value = "";
  if (provider !== "imap" || isEditing.value) {
    mailDiscovery.value = null;
  }
  if (isGmailPassword.value && provider !== "gmail") {
    form.imapPassword = "";
    form.pop3Password = "";
    form.smtpPassword = "";
  }
  form.provider = provider;
  if (provider === "gmail" && !isEditing.value) {
    form.preset = "gmail";
    form.receiveProtocol = "imap";
    applyPreset();
    if (!form.imapUsername.trim()) form.imapUsername = form.email.trim();
    if (!form.pop3Username.trim()) form.pop3Username = form.email.trim();
    if (!form.smtpUsername.trim()) form.smtpUsername = form.email.trim();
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
  if (result.authType === "oauth2" && result.oauthProvider === "microsoft") {
    if (
      !form.name.trim() &&
      result.providerName &&
      result.providerId !== "custom" &&
      result.source !== "guess"
    ) {
      form.name = result.providerName.trim();
    }
    selectProvider("microsoft");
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
    if (form.provider !== "microsoft") {
      void cancelMicrosoftOAuthFlow();
    }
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
  void loadMailPresets();
  void loadMicrosoftOAuthProvider();
  if (form.provider === "gmail") {
    form.preset = "gmail";
    applyPreset();
    if (!form.imapUsername.trim()) form.imapUsername = form.email.trim();
    if (!form.pop3Username.trim()) form.pop3Username = form.email.trim();
    if (!form.smtpUsername.trim()) form.smtpUsername = form.email.trim();
  }
});

onBeforeUnmount(() => {
  cancelMailDiscovery();
  void cancelMicrosoftOAuthFlow();
});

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

async function loadMicrosoftOAuthProvider(): Promise<void> {
  try {
    const response = await api.get<{ items: MicrosoftOAuthProvider[] }>(
      "/api/v1/accounts/oauth/providers",
    );
    const provider = response.items.find((item) => item.id === "microsoft");
    microsoftOAuthConfigured.value = provider?.configured ?? false;
  } catch {
    microsoftOAuthConfigured.value = null;
  }
}

function oauthPayload(): OAuthAccountInput {
  const payload: OAuthAccountInput = {
    name: form.name.trim(),
    email: form.email.trim(),
    accent: form.accent,
    syncIntervalMinutes: Number(form.syncIntervalMinutes),
    syncMessageLimit: Number(form.syncMessageLimit),
    authorizationMode: microsoftOAuthMode.value,
  };
  if (form.proxyType !== "direct") {
    payload.proxyType = form.proxyType;
    payload.proxyHost = form.proxyHost.trim();
    payload.proxyPort = Number(form.proxyPort);
    payload.proxyUsername = form.proxyUsername.trim();
    if (form.proxyPassword) payload.proxyPassword = form.proxyPassword;
  }
  return payload;
}

function microsoftOAuthErrorMessage(code?: string, fallback?: string): string {
  switch (code) {
    case "OAUTH_NOT_CONFIGURED":
      return t("account.microsoftOAuth.notConfigured");
    case "OAUTH_STATE_INVALID":
    case "OAUTH_STATE_MISMATCH":
      return t("account.microsoftOAuth.expired");
    case "OAUTH_DENIED":
      return t("account.microsoftOAuth.denied");
    case "OAUTH_ACCOUNT_MISMATCH":
      return t("account.microsoftOAuth.accountMismatch");
    case "OAUTH_REAUTH_REQUIRED":
      return t("account.microsoftOAuth.reauthRequired");
    case "OAUTH_FLOW_IN_PROGRESS":
      return t("account.microsoftOAuth.inProgress");
    case "OAUTH_AUTHORIZATION_CODE_REQUIRED":
    case "OAUTH_AUTHORIZATION_CODE_INVALID":
      return t("account.microsoftOAuth.codeInvalid");
    default:
      return fallback || t("account.microsoftOAuth.failedHint");
  }
}

function stopMicrosoftOAuthPolling(): void {
  if (microsoftOAuthPollTimer !== undefined) {
    window.clearTimeout(microsoftOAuthPollTimer);
    microsoftOAuthPollTimer = undefined;
  }
  microsoftOAuthPollSequence++;
}

function scheduleMicrosoftOAuthPoll(flowId: string): void {
  stopMicrosoftOAuthPolling();
  const sequence = microsoftOAuthPollSequence;
  const poll = async (): Promise<void> => {
    if (
      sequence !== microsoftOAuthPollSequence ||
      microsoftOAuthFlow.value?.flowId !== flowId
    ) {
      return;
    }
    try {
      const status = await api.get<MicrosoftOAuthFlowStatus>(
        `/api/v1/accounts/oauth/flows/${encodeURIComponent(flowId)}`,
      );
      if (
        sequence !== microsoftOAuthPollSequence ||
        microsoftOAuthFlow.value?.flowId !== flowId
      ) {
        return;
      }
      await applyMicrosoftOAuthStatus(status);
      if (status.status === "pending" && sequence === microsoftOAuthPollSequence) {
        microsoftOAuthPollTimer = window.setTimeout(() => void poll(), 1500);
      }
    } catch (error) {
      if (sequence !== microsoftOAuthPollSequence) return;
      microsoftOAuthError.value = fieldMessage(error);
      if (
        error instanceof ApiError &&
        (error.code === "NOT_FOUND" || error.code === "OAUTH_STATE_INVALID")
      ) {
        if (microsoftOAuthFlow.value?.flowId === flowId) {
          microsoftOAuthFlow.value.status = "failed";
        }
        stopMicrosoftOAuthPolling();
        microsoftOAuthError.value = t("account.microsoftOAuth.expired");
        return;
      }
      microsoftOAuthPollTimer = window.setTimeout(() => void poll(), 3000);
    }
  };
  microsoftOAuthPollTimer = window.setTimeout(() => void poll(), 1200);
}

async function applyMicrosoftOAuthStatus(status: MicrosoftOAuthFlowStatus): Promise<void> {
  const flow = microsoftOAuthFlow.value;
  if (!flow || flow.flowId !== status.flowId) return;
  flow.status = status.status;
  if (status.accountId) flow.accountId = status.accountId;
  if (status.status === "completed") {
    stopMicrosoftOAuthPolling();
    await finishMicrosoftOAuth();
    return;
  }
  if (status.status !== "pending") {
    stopMicrosoftOAuthPolling();
    microsoftOAuthError.value = microsoftOAuthErrorMessage(
      status.errorCode,
      status.errorMessage,
    );
  }
}

async function finishMicrosoftOAuth(): Promise<void> {
  if (microsoftOAuthFinishing) return;
  microsoftOAuthFinishing = true;
  microsoftOAuthCompleting.value = true;
  microsoftOAuthError.value = "";
  try {
    await loadWorkspace();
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
    if (microsoftOAuthFlow.value) microsoftOAuthFlow.value.status = "failed";
    microsoftOAuthError.value = errorMessage(error);
  } finally {
    microsoftOAuthCompleting.value = false;
  }
}

async function cancelMicrosoftOAuthFlow(clear = true): Promise<void> {
  stopMicrosoftOAuthPolling();
  const flow = microsoftOAuthFlow.value;
  if (flow && flow.status === "pending") {
    try {
      await api.delete(`/api/v1/accounts/oauth/flows/${encodeURIComponent(flow.flowId)}`);
    } catch {
      // The flow may already have expired or completed.
    }
  }
  if (clear) {
    microsoftOAuthFinishing = false;
    microsoftOAuthFlow.value = null;
    microsoftOAuthCode.value = "";
    microsoftOAuthError.value = "";
  }
}

async function cancelMicrosoftOAuth(): Promise<void> {
  await cancelMicrosoftOAuthFlow();
  submitted.value = false;
}

async function reopenMicrosoftOAuth(): Promise<void> {
  const flow = microsoftOAuthFlow.value;
  if (!flow) return;
  microsoftOAuthError.value = "";
  const reservedWindow = reserveExternalURLWindow();
  const opened = await openExternalURL(flow.authorizationUrl, reservedWindow);
  if (!opened) {
    releaseExternalURLWindow(reservedWindow);
    microsoftOAuthError.value = t("account.microsoftOAuth.openFailed");
  }
}

async function copyMicrosoftOAuthLink(): Promise<void> {
  const flow = microsoftOAuthFlow.value;
  if (!flow) return;
  try {
    await copyText(flow.authorizationUrl);
    microsoftOAuthLinkCopied.value = true;
    window.setTimeout(() => {
      microsoftOAuthLinkCopied.value = false;
    }, 2400);
  } catch {
    microsoftOAuthError.value = t("account.microsoftOAuth.copyFailed");
  }
}

function markMicrosoftOAuthCodeCopied(): void {
  microsoftOAuthCodeCopied.value = true;
  window.setTimeout(() => {
    microsoftOAuthCodeCopied.value = false;
  }, 2400);
}

async function copyMicrosoftOAuthCode(): Promise<void> {
  const code = microsoftOAuthFlow.value?.userCode;
  if (!code) return;
  try {
    await copyText(code);
    markMicrosoftOAuthCodeCopied();
  } catch {
    microsoftOAuthError.value = t("account.microsoftOAuth.copyFailed");
  }
}

async function autoCopyMicrosoftOAuthCode(code: string): Promise<void> {
  try {
    await copyText(code);
    markMicrosoftOAuthCodeCopied();
  } catch {
    // Copying is best effort; the copy button stays available.
  }
}

function setMicrosoftOAuthMode(mode: MicrosoftOAuthMode): void {
  if (microsoftOAuthMode.value === mode || working.value) return;
  microsoftOAuthMode.value = mode;
  microsoftOAuthError.value = "";
  microsoftOAuthLinkCopied.value = false;
  microsoftOAuthCodeCopied.value = false;
  if (microsoftOAuthFlow.value && microsoftOAuthFlow.value.status !== "pending") {
    microsoftOAuthFlow.value = null;
    microsoftOAuthCode.value = "";
  }
}

async function startMicrosoftOAuth(): Promise<void> {
  if (microsoftOAuthStarting.value || microsoftOAuthCompleting.value) return;
  submitted.value = true;
  if (!validate()) {
    submitted.value = false;
    return;
  }
  microsoftOAuthStarting.value = true;
  microsoftOAuthLinkCopied.value = false;
  microsoftOAuthCodeCopied.value = false;
  microsoftOAuthError.value = "";
  fieldError.value = "";
  await cancelMicrosoftOAuthFlow();
  microsoftOAuthFinishing = false;
  const reservedWindow = reserveExternalURLWindow();
  let windowUsed = false;
  try {
    const path =
      editingAccount.value?.provider === "microsoft"
        ? `/api/v1/accounts/${encodeURIComponent(editingAccount.value.id)}/connection/oauth/microsoft/start`
        : "/api/v1/accounts/oauth/microsoft/start";
    const result = await api.post<MicrosoftOAuthStartResult>(path, oauthPayload());
    microsoftOAuthFlow.value = {
      flowId: result.flowId,
      authorizationUrl: result.authorizationUrl,
      expiresAt: result.expiresAt,
      manual: Boolean(result.manualAuthorizationCode),
      userCode: result.deviceCode?.userCode ?? "",
      status: "pending",
    };
    if (result.deviceCode?.userCode) {
      // Device code sign-in: copy the one-time code, then open Microsoft's
      // verification page. Swallowing a blocked popup is fine — the panel
      // below keeps its own copy and open buttons.
      void autoCopyMicrosoftOAuthCode(result.deviceCode.userCode);
      windowUsed = await openExternalURL(result.authorizationUrl, reservedWindow);
    } else if (!result.manualAuthorizationCode) {
      // Browser redirect: open Microsoft's authorization page straight away.
      windowUsed = await openExternalURL(result.authorizationUrl, reservedWindow);
    }
    scheduleMicrosoftOAuthPoll(result.flowId);
  } catch (error) {
    microsoftOAuthError.value = fieldMessage(error);
  } finally {
    if (!windowUsed) releaseExternalURLWindow(reservedWindow);
    microsoftOAuthStarting.value = false;
  }
}

async function completeMicrosoftOAuthCode(): Promise<void> {
  const flow = microsoftOAuthFlow.value;
  if (!flow || flow.status !== "pending" || !flow.manual) return;
  const code = microsoftOAuthCode.value.trim();
  if (!code) {
    microsoftOAuthError.value = t("account.microsoftOAuth.codeInvalid");
    return;
  }
  if (microsoftOAuthCompleting.value) return;
  microsoftOAuthCompleting.value = true;
  microsoftOAuthError.value = "";
  try {
    const status = await api.post<MicrosoftOAuthFlowStatus>(
      `/api/v1/accounts/oauth/flows/${encodeURIComponent(flow.flowId)}/authorization-code`,
      { code },
    );
    await applyMicrosoftOAuthStatus(status);
  } catch (error) {
    microsoftOAuthError.value = fieldMessage(error);
    if (
      error instanceof ApiError &&
      (error.code === "OAUTH_STATE_INVALID" ||
        error.code === "OAUTH_DENIED" ||
        error.code === "OAUTH_REAUTH_REQUIRED" ||
        error.code === "OAUTH_ACCOUNT_MISMATCH")
    ) {
      if (microsoftOAuthFlow.value) microsoftOAuthFlow.value.status = "failed";
      stopMicrosoftOAuthPolling();
    }
  } finally {
    microsoftOAuthCompleting.value = false;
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
  if (!isMicrosoftProvider.value && (!form.name.trim() || form.name.trim().length > 120)) {
    fieldError.value = t("account.validation.name");
    return false;
  }
  if (!isMicrosoftProvider.value && !validEmail(form.email.trim())) {
    fieldError.value = t("account.validation.email");
    return false;
  }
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
  if (isMicrosoftProvider.value) return true;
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
    if (
      isGmailPassword.value &&
      (needsPassword.value || form.pop3Password.trim()) &&
      !/^\S{16}$/.test(form.pop3Password)
    ) {
      fieldError.value = t("account.gmailPassword.invalid");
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
  if (needsPassword.value && (!form.imapPassword.trim() || !form.smtpPassword.trim())) {
    fieldError.value = t("account.validation.passwords");
    return false;
  }
  if (
    isGmailPassword.value &&
    (needsPassword.value || form.imapPassword.trim()) &&
    !/^\S{16}$/.test(form.imapPassword)
  ) {
    fieldError.value = t("account.gmailPassword.invalid");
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
  payload.proxyType = form.proxyType === "direct" ? "direct" : form.proxyType;
  if (form.proxyType !== "direct") {
    payload.proxyHost = form.proxyHost.trim();
    payload.proxyPort = Number(form.proxyPort);
    payload.proxyUsername = form.proxyUsername.trim();
    if (form.proxyPassword) payload.proxyPassword = form.proxyPassword;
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

function fieldMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code.startsWith("OAUTH_")) {
      return microsoftOAuthErrorMessage(error.code, error.message);
    }
    if (error.code === "MAIL_CONNECTION_FAILED") {
      const field = (error.details as { field?: string } | undefined)?.field;
      if (field === "imap") return t("account.validation.imapFailed");
      if (field === "pop3") return t("account.validation.pop3Failed");
      if (field === "smtp") return t("account.validation.smtpFailed");
    }
  }
  return errorMessage(error);
}

async function closeDialog(): Promise<void> {
  if (working.value) return;
  await cancelMicrosoftOAuthFlow();
  emit("close");
}

async function submit(): Promise<void> {
  if (working.value || mailDiscoveryLoading.value) return;
  submitted.value = true;
  if (!validate()) {
    submitted.value = false;
    return;
  }
  if (isMicrosoftProvider.value) {
    await startMicrosoftOAuth();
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
          :disabled="working"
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

      <section class="account-form__section">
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
        v-if="isIMAPProvider || isMicrosoftProvider"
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

      <section v-if="isMicrosoftProvider" class="account-form__section microsoft-oauth">
        <div class="imap-server-section__title">
          <span><ShieldCheck :size="17" /></span>
          <div>
            <h3>{{ t("account.microsoftOAuth.title") }}</h3>
            <p>{{ t("account.microsoftOAuth.body") }}</p>
          </div>
          <span class="security-chip"><ShieldCheck :size="13" /> {{ microsoftOAuthChip }}</span>
        </div>
        <div v-if="microsoftOAuthConfigured === false" class="inline-notice">
          <CircleAlert :size="18" />
          <p>{{ t("account.microsoftOAuth.notConfigured") }}</p>
        </div>
        <template v-else>
          <p class="form-help">
            {{
              isEditing
                ? t("account.microsoftOAuth.reauthorizeHelp")
                : t("account.microsoftOAuth.help")
            }}
          </p>
          <div
            v-if="!microsoftOAuthFlow || microsoftOAuthFlow.status !== 'pending'"
            class="microsoft-oauth__modes"
          >
            <div
              class="receive-protocol motion-choice microsoft-oauth__mode"
              role="radiogroup"
              :aria-label="t('account.microsoftOAuth.modeLabel')"
            >
              <button
                v-for="mode in microsoftOAuthModes"
                :key="mode"
                type="button"
                role="radio"
                :aria-checked="microsoftOAuthMode === mode"
                :class="{ 'is-selected': microsoftOAuthMode === mode }"
                :disabled="working"
                @click="setMicrosoftOAuthMode(mode)"
              >
                {{ t(microsoftOAuthModeLabels[mode]) }}
                <MotionTabSlider
                  :active="microsoftOAuthMode === mode"
                  layout-id="microsoft-oauth-mode-slider"
                  border-radius="var(--radius-sm)"
                  variant="soft"
                />
              </button>
            </div>
            <p class="form-help">{{ microsoftOAuthModeHelp }}</p>
          </div>
          <p
            v-if="microsoftOAuthError && !microsoftOAuthFlow"
            class="form-error"
            role="alert"
          >
            {{ microsoftOAuthError }}
          </p>
          <div v-if="microsoftOAuthFlow" class="microsoft-oauth__flow">
            <div class="credential-note" role="status">
              <LoaderCircle
                v-if="microsoftOAuthFlow.status === 'pending' && !microsoftOAuthFlow.manual"
                :size="16"
                class="spinning"
              />
              <CheckCircle2
                v-else-if="microsoftOAuthFlow.status === 'completed'"
                :size="16"
              />
              <CircleAlert v-else :size="16" />
              <p>
                <strong>
                  {{
                    microsoftOAuthFlow.status === "completed"
                      ? t("account.microsoftOAuth.completed")
                      : microsoftOAuthFlow.status === "pending"
                        ? microsoftOAuthFlow.userCode
                          ? t("account.microsoftOAuth.deviceWaiting")
                          : microsoftOAuthFlow.manual
                            ? t("account.microsoftOAuth.awaitingCode")
                            : t("account.microsoftOAuth.waiting")
                        : t("account.microsoftOAuth.failed")
                  }}
                </strong>
                <span v-if="microsoftOAuthFlow.status === 'pending' && microsoftOAuthFlow.userCode">
                  {{ t("account.microsoftOAuth.deviceWaitingHint") }}
                </span>
                <span
                  v-else-if="microsoftOAuthFlow.status === 'pending' && !microsoftOAuthFlow.manual"
                >
                  {{ t("account.microsoftOAuth.waitingHint") }}
                </span>
                <span
                  v-else-if="microsoftOAuthFlow.status === 'pending' && microsoftOAuthFlow.manual"
                >
                  {{ t("account.microsoftOAuth.manualHint") }}
                </span>
                <span
                  v-else-if="
                    microsoftOAuthFlow.status !== 'completed' && microsoftOAuthError
                  "
                >
                  {{ microsoftOAuthError }}
                </span>
              </p>
            </div>
            <template
              v-if="microsoftOAuthFlow.status === 'pending' && microsoftOAuthFlow.userCode"
            >
              <div class="microsoft-oauth__device">
                <span class="microsoft-oauth__device-label">
                  {{ t("account.microsoftOAuth.deviceCodeLabel") }}
                </span>
                <code class="microsoft-oauth__device-code">{{ microsoftOAuthFlow.userCode }}</code>
                <div class="microsoft-oauth__device-actions">
                  <button
                    class="button button--soft button--compact"
                    type="button"
                    :disabled="working"
                    @click="copyMicrosoftOAuthCode"
                  >
                    <Check v-if="microsoftOAuthCodeCopied" :size="14" />
                    <Copy v-else :size="14" />
                    {{
                      microsoftOAuthCodeCopied
                        ? t("account.microsoftOAuth.deviceCodeCopied")
                        : t("account.microsoftOAuth.copyDeviceCode")
                    }}
                  </button>
                  <button
                    class="button button--primary button--compact"
                    type="button"
                    :disabled="working"
                    @click="reopenMicrosoftOAuth"
                  >
                    <ExternalLink :size="14" />
                    {{ t("account.microsoftOAuth.openVerification") }}
                  </button>
                </div>
                <p class="form-help">{{ t("account.microsoftOAuth.deviceCodeHint") }}</p>
              </div>
              <div class="microsoft-oauth__actions">
                <button
                  class="button button--ghost button--compact"
                  type="button"
                  :disabled="working"
                  @click="cancelMicrosoftOAuth"
                >
                  {{ t("actions.cancel") }}
                </button>
              </div>
            </template>
            <template
              v-if="microsoftOAuthFlow.status === 'pending' && microsoftOAuthFlow.manual"
            >
              <ol class="microsoft-oauth__steps">
                <li>{{ t("account.microsoftOAuth.stepLink") }}</li>
                <li>{{ t("account.microsoftOAuth.stepSignIn") }}</li>
                <li>{{ t("account.microsoftOAuth.stepPaste") }}</li>
              </ol>
              <div class="microsoft-oauth__link">
                <span class="microsoft-oauth__link-label">{{ t("account.microsoftOAuth.linkLabel") }}</span>
                <code class="microsoft-oauth__link-url">{{ microsoftOAuthFlow.authorizationUrl }}</code>
                <div class="microsoft-oauth__link-actions">
                  <button
                    class="button button--soft button--compact"
                    type="button"
                    :disabled="working"
                    @click="copyMicrosoftOAuthLink"
                  >
                    <Check v-if="microsoftOAuthLinkCopied" :size="14" />
                    <Copy v-else :size="14" />
                    {{
                      microsoftOAuthLinkCopied
                        ? t("account.microsoftOAuth.linkCopied")
                        : t("account.microsoftOAuth.copyLink")
                    }}
                  </button>
                  <button
                    class="button button--primary button--compact"
                    type="button"
                    :disabled="working"
                    @click="reopenMicrosoftOAuth"
                  >
                    <ExternalLink :size="14" />
                    {{ t("account.microsoftOAuth.openLink") }}
                  </button>
                </div>
              </div>
              <label class="field">
                <span>{{ t("account.microsoftOAuth.codeLabel") }}</span>
                <textarea
                  v-model="microsoftOAuthCode"
                  rows="3"
                  autocomplete="off"
                  autocapitalize="none"
                  spellcheck="false"
                  :disabled="working"
                  :placeholder="t('account.microsoftOAuth.codePlaceholder')"
                ></textarea>
              </label>
              <p class="form-help">{{ t("account.microsoftOAuth.codeHelp") }}</p>
              <div class="microsoft-oauth__actions">
                <button
                  class="button button--primary button--compact"
                  type="button"
                  :disabled="working || !microsoftOAuthCode.trim()"
                  @click="completeMicrosoftOAuthCode"
                >
                  <LoaderCircle
                    v-if="microsoftOAuthCompleting"
                    :size="14"
                    class="spinning"
                  />
                  <Check v-else :size="14" />
                  {{
                    microsoftOAuthCompleting
                      ? t("account.microsoftOAuth.completing")
                      : t("account.microsoftOAuth.complete")
                  }}
                </button>
                <button
                  class="button button--ghost button--compact"
                  type="button"
                  :disabled="working"
                  @click="cancelMicrosoftOAuth"
                >
                  {{ t("actions.cancel") }}
                </button>
              </div>
            </template>
            <div
              v-if="
                microsoftOAuthFlow.status === 'pending' &&
                !microsoftOAuthFlow.manual &&
                !microsoftOAuthFlow.userCode
              "
              class="microsoft-oauth__actions"
            >
              <button
                class="button button--soft button--compact"
                type="button"
                :disabled="working"
                @click="reopenMicrosoftOAuth"
              >
                <ExternalLink :size="14" />
                {{ t("account.microsoftOAuth.openAgain") }}
              </button>
              <button
                class="button button--ghost button--compact"
                type="button"
                :disabled="working"
                @click="cancelMicrosoftOAuth"
              >
                {{ t("actions.cancel") }}
              </button>
            </div>
          </div>
          <p
            v-if="microsoftOAuthError && microsoftOAuthFlow?.status === 'pending'"
            class="form-error"
            role="alert"
          >
            {{ microsoftOAuthError }}
          </p>
        </template>
        <div class="credential-note">
          <LockKeyhole :size="16" />
          <p>
            <strong>{{ t("account.microsoftOAuth.securityTitle") }}</strong>
            <span>{{ t("account.microsoftOAuth.securityBody") }}</span>
          </p>
        </div>
      </section>

      <template v-if="isIMAPProvider">
        <section v-if="isGmailPassword" class="account-form__section gmail-app-password">
          <div class="imap-server-section__title">
            <span><KeyRound :size="17" /></span>
            <div>
              <h3>{{ t("account.gmailPassword.setupTitle") }}</h3>
              <p>{{ t("account.gmailPassword.setupBody") }}</p>
            </div>
            <span class="security-chip">
              <ShieldCheck :size="13" /> 2FA + {{ isPOP3Receive ? "POP" : "IMAP" }}
            </span>
          </div>
          <ol class="gmail-app-password__steps">
            <li>{{ t("account.gmailPassword.stepTwoFactor") }}</li>
            <li>
              {{
                t(
                  isPOP3Receive
                    ? "account.gmailPassword.stepPop"
                    : "account.gmailPassword.stepImap",
                )
              }}
            </li>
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
              {{ t("account.gmailPassword.openPopSettings") }}
            </button>
          </div>
          <div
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
                layout-id="gmail-receive-protocol-slider"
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
                layout-id="gmail-receive-protocol-slider"
                border-radius="var(--radius-sm)"
                variant="soft"
              />
            </button>
          </div>
          <p v-if="isPOP3Receive" class="form-help">
            {{ t("account.receiveProtocol.pop3Note") }}
          </p>
          <label class="field gmail-app-password__field">
            <span>{{ t("account.gmailPassword.field") }}</span>
            <span class="password-control">
              <input
                v-model="gmailAppPassword"
                :type="showSecrets ? 'text' : 'password'"
                autocomplete="off"
                autocapitalize="none"
                spellcheck="false"
                :placeholder="
                  needsPassword
                    ? t('account.gmailPassword.placeholder')
                    : t('account.placeholders.keepPassword')
                "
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
            <span v-if="isPOP3Receive"><strong>POP</strong> pop.gmail.com · 995 · TLS</span>
            <span v-else><strong>IMAP</strong> imap.gmail.com · 993 · TLS</span>
            <span><strong>SMTP</strong> smtp.gmail.com · 465 · TLS</span>
          </div>
          <p class="form-help">{{ t("account.gmailPassword.workspaceNote") }}</p>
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

      <section
        v-if="isIMAPProvider || isMicrosoftProvider"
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
        <span v-if="isIMAPProvider" class="account-form__summary">
          <CheckCircle2 :size="14" />
          {{ t("account.summary.imap") }}
        </span>
        <span v-else-if="isMicrosoftProvider" class="account-form__summary">
          <ShieldCheck :size="14" />
          {{ microsoftOAuthSummary }}
        </span>
        <span v-if="connectionTested" class="connection-test-status" role="status">
          <CheckCircle2 :size="14" /> {{ t("account.proxy.tested") }}
        </span>
        <button
          v-if="isIMAPProvider"
          class="button button--soft"
          type="button"
          :disabled="working"
          @click="testConnection"
        >
          <LoaderCircle v-if="testingConnection" :size="15" class="spinning" />
          <Globe2 v-else :size="15" />
          {{ testingConnection ? t("account.submit.testing") : t("account.proxy.test") }}
        </button>
        <button class="button button--ghost" type="button" :disabled="working" @click="closeDialog">{{ t("actions.cancel") }}</button>
        <button
          v-if="!isMicrosoftProvider || !microsoftOAuthFlow || microsoftOAuthFlow.status !== 'pending'"
          class="button button--primary"
          type="submit"
          :disabled="
            working ||
            mailDiscoveryLoading ||
            (isMicrosoftProvider && microsoftOAuthConfigured === false)
          "
        >
          <LoaderCircle v-if="working" :size="15" class="spinning" />
          {{ submitLabel }}
        </button>
      </div>
    </form>
  </ModalShell>
</template>
