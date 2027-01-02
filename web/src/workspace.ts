import { computed, reactive } from "vue";
import {
  api,
  ApiError,
  clearUserSession,
  ensureConnection,
  getGatewayLoginEntry,
  hasUserSession,
  loginWithGatewayIdentity,
  resetPINWithGatewayIdentity,
  setPINLockGate,
  setUserSession,
  subscribeEvents,
  unlockPINWithGatewayIdentity,
} from "./api";
import {
  locale,
  localeToAIOutputLanguage,
  translate as t,
  type Locale,
} from "./i18n";
import {
  MAIL_CONTENT_POLICY_SETTING,
  normalizeMailContentPolicy,
} from "./mailContent";
import {
  LOGO_LOCK_SETTING_KEY,
  logoLockEnabled,
  logoLockPreferenceFrom,
  setLogoLockEnabled,
} from "./lockPreferences";
import {
  applySyncedAppearanceSettings,
  resetAppearanceSync,
} from "./appearanceSync";
import type {
  Account,
  AccountConnection,
  AccountSettingsInput,
  AIAssistantConfig,
  ApiToken,
  AuthSession,
  AuthStatus,
  ApprovalRequest,
  AuditEvent,
  Backup,
  BackupRestoreResult,
  Bootstrap,
  Calendar,
  CalendarEvent,
  CalendarSubscription,
  Contact,
  Folder,
  GatewayLoginEntry,
  Invitation,
  MailContentPolicy,
  MailDeleteResult,
  McpGrant,
  OutboxItem,
  Task,
  TaskList,
  Thread,
  ThreadDetail,
  ThreadPage,
  PINConfiguration,
  PINStatus,
  PlatformCapability,
  TranslationConfig,
  TranslationConfigInput,
  User,
  RegistrationResult,
  RecoveryCodeResult,
  RecoveryCodeStatus,
  ResetPasswordInput,
  SpamFilterSettings,
  WorkspaceEvent,
} from "./types";

export interface MailScope {
  accountId: string;
  folderId: string;
  role: string;
  view: string;
}

export interface Toast {
  id: number;
  message: string;
  tone: "neutral" | "success" | "danger";
  actionLabel?: string;
  action?: () => void | Promise<void>;
}

export type MailSyncPhase = "idle" | "syncing" | "success" | "error";

type WorkspaceEventListener = (event: WorkspaceEvent) => void;
const workspaceEventListeners = new Set<WorkspaceEventListener>();

export function onWorkspaceEvent(listener: WorkspaceEventListener): () => void {
  workspaceEventListeners.add(listener);
  return () => workspaceEventListeners.delete(listener);
}

const emptyBootstrap: Bootstrap = {
  accounts: 0,
  threads: 0,
  unread: 0,
  upcomingEvents: 0,
  openTasks: 0,
  isEmpty: true,
  capabilities: [],
};

const onboardingStoragePrefix = "openmailx-onboarding-skipped:";

function onboardingDismissedFor(user: User | null): boolean {
  if (!user) return false;
  try {
    return localStorage.getItem(`${onboardingStoragePrefix}${user.id}`) === "1";
  } catch {
    return false;
  }
}

const emptyAIAssistantConfig: AIAssistantConfig = {
  enabled: false,
  provider: "openai",
  baseUrl: "https://api.openai.com/v1",
  model: "gpt-5-mini",
  apiKeyConfigured: false,
  reasoningEffort: "medium",
  features: {
    autoSummary: false,
    polish: true,
    translate: true,
    dailySummary: true,
    spamFilter: false,
    attachmentFilter: false,
  },
};

const emptyTranslationConfig: TranslationConfig = {
  enabled: true,
  provider: "microsoft",
  resultLanguage: "en",
  resultLanguageFollowsInterface: true,
  saveResults: false,
  resultRetentionHours: 24,
};

export const MAIL_SYNC_INTERVAL_DEFAULT_MINUTES = 2;
export const MAIL_SYNC_INTERVAL_MIN_MINUTES = 1;
export const MAIL_SYNC_INTERVAL_MAX_MINUTES = 1440;
export const MAIL_SYNC_MESSAGE_LIMIT_DEFAULT = 200;
export const MAIL_SYNC_MESSAGE_LIMIT_MIN = 10;
export const MAIL_SYNC_MESSAGE_LIMIT_MAX = 5000;

function emptySpamFilter(): SpamFilterSettings {
  return {
    enabled: true,
    blockedSenders: [],
    blockedKeywords: [],
    allowedSenders: [],
  };
}

export const state = reactive({
  authChecked: false,
  gatewayLoginRequired: false,
  gatewayOtherLoginOpen: false,
  gatewayIdentityUsername: "",
  gatewayIdentityAdministrator: false,
  gatewayIdentitySession: false,
  gatewayCapabilities: [] as PlatformCapability[],
  setupRequired: false,
  currentUser: null as User | null,
  pinConfigured: false,
  pinLocked: false,
  pinAutoLockEnabled: false,
  pinTimeoutSeconds: 300,
  pinUnlockedUntil: "",
  pinRetryAfterSeconds: 0,
  ready: false,
  connecting: true,
  bootError: "",
  bootErrorCode: "",
  onboardingDismissed: false,
  bootstrap: { ...emptyBootstrap } as Bootstrap,
  accounts: [] as Account[],
  connections: [] as AccountConnection[],
  folders: [] as Folder[],
  threads: [] as Thread[],
  nextCursor: "",
  threadsLoading: false,
  selectedThreadId: "",
  selectedThread: null as ThreadDetail | null,
  threadLoading: false,
  searchQuery: "",
  mailScope: { accountId: "", folderId: "", role: "inbox", view: "" } as MailScope,
  calendars: [] as Calendar[],
  calendarSubscriptions: [] as CalendarSubscription[],
  events: [] as CalendarEvent[],
  contacts: [] as Contact[],
  taskLists: [] as TaskList[],
  tasks: [] as Task[],
  outbox: [] as OutboxItem[],
  grants: [] as McpGrant[],
  apiTokens: [] as ApiToken[],
  backups: [] as Backup[],
  approvals: [] as ApprovalRequest[],
  audit: [] as AuditEvent[],
  users: [] as User[],
  invitations: [] as Invitation[],
  mailSignature: "",
  mailContentPolicy: "block_remote" as MailContentPolicy,
  spamFilter: emptySpamFilter(),
  aiAssistantConfig: { ...emptyAIAssistantConfig } as AIAssistantConfig,
  translationConfig: { ...emptyTranslationConfig } as TranslationConfig,
  toasts: [] as Toast[],
  mailSyncPhase: "idle" as MailSyncPhase,
  online: true,
});

let toastSequence = 0;
const MAX_VISIBLE_TOASTS = 5;
const MANUAL_SYNC_FEEDBACK_MS = 1500;
const MANUAL_SYNC_QUEUE_FALLBACK_MS = 10 * 60_000;
const MANUAL_SYNC_RUN_FALLBACK_MS = 190_000;

interface ManualSyncEntry {
  accountId: string;
  started: boolean;
  fallbackTimer: number;
}

interface ManualSyncBatch {
  pending: number;
  failures: number;
  firstError: string;
  startNotified: boolean;
  resetTimer?: number;
}

const manualSyncEntries = new Map<string, ManualSyncEntry[]>();
let manualSyncBatch: ManualSyncBatch | null = null;
let initialized = false;
let refreshTimer: number | undefined;
let eventAbort: AbortController | undefined;
let pinLockTimer: number | undefined;
let workspaceGeneration = 0;
let pinListenersInstalled = false;
let lastPINActivityAt = 0;
let pinActivityPending = false;

export const pendingApprovals = computed(() => state.approvals.filter((item) => item.status === "pending"));
export const activeGrants = computed(() => state.grants.filter((item) => item.status === "active"));

export function isRemoteMailProvider(provider: string): boolean {
  return provider === "imap" || provider === "microsoft";
}

export function errorMessage(error: unknown): string {
  if (!(error instanceof ApiError)) {
    if (error instanceof Error) console.error("OpenMailX operation failed", error);
    return t("errors.generic");
  }
  const keys: Record<string, string> = {
    AI_EMPTY_RESPONSE: "errors.aiEmptyResponse",
    AI_NOT_CONFIGURED: "errors.aiNotConfigured",
    AI_PROVIDER_ERROR: "errors.aiProviderError",
    AI_PROVIDER_TIMEOUT: "errors.aiProviderTimeout",
    AI_FEATURE_DISABLED: "errors.aiFeatureDisabled",
    TRANSLATION_DISABLED: "errors.translationDisabled",
    TRANSLATION_EMPTY_RESPONSE: "errors.translationEmptyResponse",
    TRANSLATION_PROVIDER_AUTH: "errors.translationProviderAuth",
    TRANSLATION_PROVIDER_ERROR: "errors.translationProviderError",
    TRANSLATION_PROVIDER_RATE_LIMITED: "errors.translationProviderRateLimited",
    TRANSLATION_PROVIDER_TIMEOUT: "errors.translationProviderTimeout",
    TRANSLATION_TEXT_TOO_LONG: "errors.translationTextTooLong",
    NOT_FOUND: "errors.notFound",
    FORBIDDEN: "errors.forbidden",
    VALIDATION_ERROR: "errors.validation",
    CONFLICT: "errors.conflict",
    UNAUTHORIZED: "errors.unauthorized",
    PROFILE_LOCKED: "errors.workspaceLocked",
    PIN_LOCKED: "errors.workspaceLocked",
    BACKUP_CHOICE_REQUIRED: "errors.backupChoiceRequired",
    ACCOUNT_DISCONNECTED: "errors.accountDisconnected",
    ACCOUNT_NOT_ACTIVE: "errors.accountNotActive",
    APPROVAL_DENIED: "errors.approvalDenied",
    APPROVAL_EXPIRED: "errors.approvalExpired",
    APPROVAL_NOT_APPROVED: "errors.approvalUnavailable",
    APPROVAL_NOT_PENDING: "errors.approvalUnavailable",
    ATTACHMENT_TOO_LARGE: "errors.attachmentTooLarge",
    DELIVERY_STATE_UNKNOWN: "errors.deliveryStateUnknown",
    DESKTOP_APPROVAL_REQUIRED: "errors.desktopApprovalRequired",
    DESKTOP_UNAVAILABLE: "errors.serviceUnavailable",
    IDEMPOTENCY_KEY_REUSED: "errors.idempotencyReused",
    INVALID_CREDENTIALS: "errors.invalidCredentials",
    INVALID_PIN_SETTINGS: "errors.invalidPinSettings",
    INVALID_SEND_TIME: "errors.invalidSendTime",
    INVITE_CODE_INVALID: "errors.inviteCodeInvalid",
    INVITE_CODE_TAKEN: "errors.inviteCodeTaken",
    INVITATION_REVOKED: "errors.invitationRevoked",
    MAIL_CONNECTION_FAILED: "errors.mailConnectionFailed",
    NOTIFICATION_DELIVERY_FAILED: "errors.notificationDeliveryFailed",
    OUTBOX_NOT_RETRYABLE: "errors.outboxNotRetryable",
    OUTBOX_NOT_CANCELABLE: "errors.outboxNotCancelable",
    PIN_INCORRECT: "errors.pinIncorrect",
    PIN_NOT_CONFIGURED: "errors.pinNotConfigured",
    PIN_RATE_LIMITED: "errors.pinRateLimited",
    REGISTRATION_PENDING: "errors.registrationPending",
    USERNAME_ALREADY_REGISTERED: "errors.usernameTaken",
    USER_NOT_EDITABLE: "errors.userNotEditable",
    USER_NOT_PENDING: "errors.userNotPending",
    USER_SELF_PROTECTED: "errors.userSelfProtected",
    WRONG_CREDENTIAL_KIND: "errors.wrongCredentialKind",
    STREAM_UNAVAILABLE: "errors.serviceUnavailable",
    INTERNAL_ERROR: "errors.serviceUnavailable",
    DOWNLOAD_FAILED: "errors.downloadFailed",
  };
  const key = keys[error.code];
  if (key) return t(key);
  if (error.status === 401) return t("errors.unauthorized");
  if (error.status === 403) return t("errors.forbidden");
  if (error.status === 404) return t("errors.notFound");
  if (error.status === 409) return t("errors.conflict");
  if (error.status === 422) return t("errors.validation");
  if (error.status >= 500) return t("errors.serviceUnavailable");
  return t("errors.requestFailed");
}

export function pinErrorMessage(error: unknown): string {
  if (!(error instanceof ApiError)) return errorMessage(error);
  const details = (error.details ?? {}) as {
    attemptsRemaining?: number;
    retryAfterSeconds?: number;
    field?: string;
  };
  switch (error.code) {
    case "PIN_INCORRECT":
      return typeof details.attemptsRemaining === "number"
        ? t("pin.errors.incorrectAttempts", { count: details.attemptsRemaining })
        : t("pin.errors.incorrect");
    case "PIN_RATE_LIMITED": {
      const seconds = details.retryAfterSeconds ?? state.pinRetryAfterSeconds;
      return seconds > 0
        ? t("pin.errors.rateLimitedSeconds", { count: seconds })
        : t("pin.errors.rateLimited");
    }
    case "INVALID_CREDENTIALS":
      return t("pin.errors.invalidPassword");
    case "INVALID_PIN_SETTINGS":
      return details.field === "timeoutSeconds" ? t("pin.errors.invalidTimeout") : t("pin.errors.invalidPin");
    case "PIN_NOT_CONFIGURED":
      return t("pin.errors.notConfigured");
    default:
      return errorMessage(error);
  }
}

function isPINLockedError(error: unknown): boolean {
  return error instanceof ApiError && error.status === 423 && error.code === "PIN_LOCKED";
}

export function addToast(
  message: string,
  tone: Toast["tone"] = "neutral",
  actionLabel?: string,
  action?: () => void | Promise<void>,
): void {
  const id = ++toastSequence;
  state.toasts.push({ id, message, tone, actionLabel, action });
  if (state.toasts.length > MAX_VISIBLE_TOASTS) {
    state.toasts.splice(0, state.toasts.length - MAX_VISIBLE_TOASTS);
  }
  window.setTimeout(() => dismissToast(id), action ? 7000 : 4200);
}

export function dismissToast(id: number): void {
  const index = state.toasts.findIndex((toast) => toast.id === id);
  if (index >= 0) state.toasts.splice(index, 1);
}

async function parallelLoad<T>(path: string, fallback: T): Promise<T> {
  try {
    return await api.get<T>(path);
  } catch {
    return fallback;
  }
}

interface StoredSetting {
  key: string;
  value: string;
}

function mailSignatureFrom(settings: StoredSetting[]): string {
  return settings.find((setting) => setting.key === "mail.signature")?.value ?? "";
}

function mailContentPolicyFrom(settings: StoredSetting[]): MailContentPolicy {
  return normalizeMailContentPolicy(
    settings.find((setting) => setting.key === MAIL_CONTENT_POLICY_SETTING)?.value,
  );
}

function applyStoredLogoLock(settings: StoredSetting[]): void {
  const stored = settings.find((setting) => setting.key === LOGO_LOCK_SETTING_KEY)?.value;
  const enabled = logoLockPreferenceFrom(stored);
  if (enabled !== undefined) setLogoLockEnabled(enabled);
}

function translationConfigInput(config: TranslationConfig): TranslationConfigInput {
  return {
    enabled: config.enabled,
    provider: config.provider,
    resultLanguage: config.resultLanguage,
    resultLanguageFollowsInterface: config.resultLanguageFollowsInterface,
    saveResults: config.saveResults,
    resultRetentionHours: config.resultRetentionHours,
  };
}

async function alignTranslationResultLanguage(config: TranslationConfig): Promise<TranslationConfig> {
  if (!config.resultLanguageFollowsInterface) return config;
  const resultLanguage = localeToAIOutputLanguage(locale.value);
  if (config.resultLanguage === resultLanguage) return config;
  const aligned = { ...config, resultLanguage };
  try {
    return await api.put<TranslationConfig>(
      "/api/v1/translation/config",
      translationConfigInput(aligned),
    );
  } catch {
    return aligned;
  }
}

export async function syncTranslationResultLanguageForLocale(
  nextLocale: Locale,
): Promise<TranslationConfig | null> {
  const current = state.translationConfig;
  if (!current.resultLanguageFollowsInterface) return current;
  const resultLanguage = localeToAIOutputLanguage(nextLocale);
  if (current.resultLanguage === resultLanguage) return current;
  try {
    const updated = await api.put<TranslationConfig>(
      "/api/v1/translation/config",
      translationConfigInput({ ...current, resultLanguage }),
    );
    state.translationConfig = updated;
    return updated;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

function stopEventStream(): void {
  eventAbort?.abort();
  eventAbort = undefined;
}

function clearPINLease(): void {
  if (pinLockTimer !== undefined) window.clearTimeout(pinLockTimer);
  pinLockTimer = undefined;
  state.pinUnlockedUntil = "";
}

function clearPINState(): void {
  clearPINLease();
  setPINLockGate(false);
  state.pinConfigured = false;
  state.pinLocked = false;
  state.pinAutoLockEnabled = false;
  state.pinTimeoutSeconds = 300;
  state.pinRetryAfterSeconds = 0;
  lastPINActivityAt = 0;
}

function engagePINLock(): void {
  if (!state.currentUser) return;
  setPINLockGate(true);
  clearPINLease();
  stopEventStream();
  if (refreshTimer !== undefined) window.clearTimeout(refreshTimer);
  refreshTimer = undefined;
  state.pinLocked = true;
  resetWorkspaceData();
}

function schedulePINLease(unlockedUntil?: string): void {
  clearPINLease();
  if (
    !state.pinConfigured ||
    !state.pinAutoLockEnabled ||
    state.pinLocked ||
    !state.currentUser ||
    !unlockedUntil
  ) {
    return;
  }
  const deadline = Date.parse(unlockedUntil);
  if (!Number.isFinite(deadline)) return;
  state.pinUnlockedUntil = unlockedUntil;
  const remaining = deadline - Date.now();
  if (remaining <= 0) {
    engagePINLock();
    return;
  }
  pinLockTimer = window.setTimeout(() => {
    if (state.pinConfigured && !state.pinLocked && state.currentUser) engagePINLock();
  }, remaining);
}

function applyPINStatus(status: PINStatus): void {
  state.pinConfigured = status.configured;
  state.pinAutoLockEnabled = status.configured && status.autoLockEnabled;
  state.pinTimeoutSeconds = status.configured ? status.timeoutSeconds : 300;
  state.pinRetryAfterSeconds = status.retryAfterSeconds ?? 0;
  if (!status.configured) {
    setPINLockGate(false);
    clearPINLease();
    state.pinLocked = false;
    return;
  }
  if (status.locked) {
    setPINLockGate(true);
    state.pinLocked = true;
    clearPINLease();
    engagePINLock();
    return;
  }
  setPINLockGate(false);
  state.pinLocked = false;
  schedulePINLease(status.unlockedUntil);
}

async function refreshPINState(): Promise<PINStatus> {
  const status = await api.get<PINStatus>("/api/v1/auth/pin/status");
  applyPINStatus(status);
  return status;
}

export async function loadWorkspace(showSkeleton = false): Promise<void> {
  if (state.pinLocked) return;
  if (showSkeleton) state.connecting = true;
  const generation = workspaceGeneration;
  const isAdmin = state.currentUser?.role === "admin";
  const [
    bootstrap,
    accounts,
    calendars,
    calendarSubscriptions,
    events,
    contacts,
    taskLists,
    tasks,
    outbox,
    grants,
    tokens,
    backups,
    approvals,
    audit,
    users,
    invitations,
    settings,
    spamFilter,
    aiAssistantConfig,
    translationConfig,
  ] = await Promise.all([
    api.get<Bootstrap>("/api/v1/bootstrap"),
    api.get<{ items: Account[] }>("/api/v1/accounts").then((result) => result.items),
    parallelLoad<{ items: Calendar[] }>("/api/v1/calendars", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: CalendarSubscription[] }>("/api/v1/calendar-subscriptions", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: CalendarEvent[] }>("/api/v1/events", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: Contact[] }>("/api/v1/contacts", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: TaskList[] }>("/api/v1/task-lists", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: Task[] }>("/api/v1/tasks", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: OutboxItem[] }>("/api/v1/outbox", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: McpGrant[] }>("/api/v1/mcp-grants", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: ApiToken[] }>("/api/v1/api-tokens", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: Backup[] }>("/api/v1/backups", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: ApprovalRequest[] }>("/api/v1/approvals", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: AuditEvent[] }>("/api/v1/audit?limit=60", { items: [] }).then((result) => result.items),
    isAdmin
      ? parallelLoad<{ items: User[] }>("/api/v1/users", { items: [] }).then((result) => result.items)
      : Promise.resolve([]),
    isAdmin
      ? parallelLoad<{ items: Invitation[] }>("/api/v1/invitations", { items: [] }).then((result) => result.items)
      : Promise.resolve([]),
    parallelLoad<{ items: StoredSetting[] }>("/api/v1/settings", { items: [] }).then((result) => result.items),
    parallelLoad<SpamFilterSettings>("/api/v1/mail/spam-filter", emptySpamFilter()),
    parallelLoad<AIAssistantConfig>("/api/v1/ai-assistant/config", { ...emptyAIAssistantConfig }),
    parallelLoad<TranslationConfig>("/api/v1/translation/config", { ...emptyTranslationConfig }),
  ]);
  if (generation !== workspaceGeneration || state.pinLocked) return;
  const alignedTranslationConfig = await alignTranslationResultLanguage(translationConfig);
  if (generation !== workspaceGeneration || state.pinLocked) return;
  state.bootstrap = bootstrap;
  state.accounts = accounts;
  state.calendars = calendars;
  state.calendarSubscriptions = calendarSubscriptions;
  state.events = events;
  state.contacts = contacts;
  state.taskLists = taskLists;
  state.tasks = tasks;
  state.outbox = outbox;
  state.grants = grants;
  state.apiTokens = tokens;
  state.backups = backups;
  state.approvals = approvals;
  state.audit = audit;
  state.users = users;
  state.invitations = invitations;
  state.mailSignature = mailSignatureFrom(settings);
  state.mailContentPolicy = mailContentPolicyFrom(settings);
  state.spamFilter = spamFilter;
  state.aiAssistantConfig = aiAssistantConfig;
  state.translationConfig = alignedTranslationConfig;
  applyStoredLogoLock(settings);
  applySyncedAppearanceSettings(settings);
  const [connectionGroups, folderGroups] = await Promise.all([
    Promise.all(
      accounts
        .filter((account) => isRemoteMailProvider(account.provider))
        .map(async (account) => {
          const connection = await parallelLoad<AccountConnection | null>(
            `/api/v1/accounts/${encodeURIComponent(account.id)}/connection`,
            null,
          );
          return connection ? [connection] : [];
        }),
    ),
    Promise.all(
      accounts.map((account) =>
        parallelLoad<{ items: Folder[] }>(`/api/v1/accounts/${encodeURIComponent(account.id)}/folders`, {
          items: [],
        }).then((result) => result.items),
      ),
    ),
  ]);
  if (generation !== workspaceGeneration || state.pinLocked) return;
  state.connections = connectionGroups.flat();
  state.folders = folderGroups.flat();
  await loadThreads();
  if (generation !== workspaceGeneration || state.pinLocked) return;
  state.ready = true;
  state.connecting = false;
}

export async function initializeWorkspace(): Promise<void> {
  if (initialized) return;
  initialized = true;
  try {
    state.connecting = true;
    state.bootError = "";
    state.bootErrorCode = "";
    installPINListeners();
    await ensureConnection();
    const gatewayEntry = await getGatewayLoginEntry();
    if (gatewayEntry?.loginRequired) {
      clearUserSession();
      applyGatewayLoginEntry(gatewayEntry);
      state.authChecked = true;
      state.setupRequired = false;
      state.currentUser = null;
      state.ready = false;
      state.connecting = false;
      return;
    }
    const auth = await api.get<AuthStatus>("/api/v1/auth/status");
    state.authChecked = true;
    state.setupRequired = auth.setupRequired;
    if (!auth.authenticated || !auth.user) {
      if (hasUserSession()) clearUserSession();
      state.currentUser = null;
      state.ready = false;
      state.connecting = false;
      return;
    }
    state.currentUser = auth.user;
    state.onboardingDismissed = onboardingDismissedFor(auth.user);
    const pin = await refreshPINState();
    if (pin.configured && pin.locked) {
      state.connecting = false;
      return;
    }
    await loadWorkspace();
    startEventStream();
  } catch (error) {
    if (isPINLockedError(error)) {
      state.bootError = "";
      state.bootErrorCode = "";
      engagePINLock();
      return;
    }
    state.bootError = errorMessage(error);
    state.bootErrorCode = error instanceof ApiError ? error.code : "";
    state.connecting = false;
    initialized = false;
  }
}

function applyGatewayLoginEntry(entry: GatewayLoginEntry): void {
  state.gatewayLoginRequired = entry.loginRequired;
  state.gatewayOtherLoginOpen = false;
  state.gatewayIdentityUsername = entry.identity.username;
  state.gatewayIdentityAdministrator = entry.identity.administrator;
  state.gatewayCapabilities = entry.capabilities;
}

function resetWorkspaceData(): void {
  workspaceGeneration += 1;
  clearManualSyncFeedback();
  state.bootstrap = { ...emptyBootstrap };
  state.accounts = [];
  state.connections = [];
  state.folders = [];
  state.threads = [];
  state.nextCursor = "";
  state.selectedThreadId = "";
  state.selectedThread = null;
  state.calendars = [];
  state.events = [];
  state.contacts = [];
  state.taskLists = [];
  state.tasks = [];
  state.outbox = [];
  state.grants = [];
  state.apiTokens = [];
  state.backups = [];
  state.approvals = [];
  state.audit = [];
  state.users = [];
  state.invitations = [];
  state.mailSignature = "";
  state.mailContentPolicy = "block_remote";
  state.spamFilter = emptySpamFilter();
  state.toasts = [];
  state.mailScope = { accountId: "", folderId: "", role: "inbox", view: "" };
  state.searchQuery = "";
  state.threadsLoading = false;
  state.threadLoading = false;
  state.ready = false;
  state.connecting = false;
  state.onboardingDismissed = false;
  resetAppearanceSync();
}

async function activateAuthSession(session: AuthSession, gatewayIdentity = false): Promise<void> {
  setUserSession(session.sessionToken);
  state.gatewayIdentitySession = gatewayIdentity;
  state.currentUser = session.user;
  state.setupRequired = false;
  state.authChecked = true;
  state.bootError = "";
  clearPINState();
  resetWorkspaceData();
  state.onboardingDismissed = onboardingDismissedFor(session.user);
  state.connecting = true;
  try {
    const pin = await refreshPINState();
    if (pin.configured && pin.locked) return;
    await loadWorkspace(true);
    startEventStream();
  } catch (error) {
    if (isPINLockedError(error)) {
      engagePINLock();
      return;
    }
    if (error instanceof ApiError && error.status === 401) {
      clearUserSession();
      clearPINState();
      state.gatewayIdentitySession = false;
      state.currentUser = null;
    } else {
      state.bootError = errorMessage(error);
      state.bootErrorCode = error instanceof ApiError ? error.code : "";
    }
    state.ready = false;
    state.connecting = false;
    throw error;
  }
}

export async function loginThroughGateway(): Promise<void> {
  const session = await loginWithGatewayIdentity();
  state.gatewayOtherLoginOpen = false;
  await activateAuthSession(session, true);
}

export function openGatewayOtherLogin(): void {
  state.gatewayOtherLoginOpen = true;
}

export function returnToGatewayLoginChoice(): void {
  state.gatewayOtherLoginOpen = false;
}

export async function registerAccount(input: {
  name: string;
  username: string;
  password: string;
  inviteCode?: string;
}): Promise<RegistrationResult> {
  return api.post<RegistrationResult>("/api/v1/auth/register", input);
}

export async function activateRegistrationSession(session: AuthSession): Promise<void> {
  state.setupRequired = false;
  await activateAuthSession(session);
}

export function dismissOnboarding(): void {
  state.onboardingDismissed = true;
  if (!state.currentUser) return;
  try {
    localStorage.setItem(`${onboardingStoragePrefix}${state.currentUser.id}`, "1");
  } catch {
    // The current session still enters the workspace when local storage is unavailable.
  }
}

export async function resetPasswordWithRecovery(input: ResetPasswordInput): Promise<void> {
  await api.post<void>("/api/v1/auth/password/reset", input);
}

export async function getRecoveryCodeStatus(): Promise<RecoveryCodeStatus> {
  return api.get<RecoveryCodeStatus>("/api/v1/auth/recovery-code");
}

export async function rotateRecoveryCode(password: string): Promise<RecoveryCodeResult> {
  return api.post<RecoveryCodeResult>("/api/v1/auth/recovery-code", { password });
}

export async function loginAccount(input: { username: string; password: string }): Promise<AuthSession> {
  const session = await api.post<AuthSession>("/api/v1/auth/login", input);
  state.gatewayOtherLoginOpen = false;
  await activateAuthSession(session);
  return session;
}

export async function logoutAccount(): Promise<void> {
  try {
    await api.post("/api/v1/auth/logout");
  } catch {
    // Local logout still clears the credential if the service already revoked it.
  }
  clearUserSession();
  stopEventStream();
  clearPINState();
  resetWorkspaceData();
  state.currentUser = null;
  state.gatewayIdentitySession = false;
  state.gatewayOtherLoginOpen = false;
  state.authChecked = true;
  try {
    const auth = await api.get<AuthStatus>("/api/v1/auth/status");
    state.setupRequired = auth.setupRequired;
  } catch {
    state.setupRequired = false;
  }
}

export function expireSession(): void {
  clearUserSession();
  stopEventStream();
  clearPINState();
  resetWorkspaceData();
  state.currentUser = null;
  state.gatewayIdentitySession = false;
  state.setupRequired = false;
  state.authChecked = true;
  state.connecting = false;
}

export async function retryConnection(): Promise<void> {
  initialized = false;
  await initializeWorkspace();
}

export async function refreshWorkspace(): Promise<void> {
  await loadWorkspace();
}

function capturePINRetry(error: unknown): void {
  if (!(error instanceof ApiError) || error.code !== "PIN_RATE_LIMITED") return;
  const details = error.details as { retryAfterSeconds?: unknown } | undefined;
  if (typeof details?.retryAfterSeconds === "number") {
    state.pinRetryAfterSeconds = details.retryAfterSeconds;
  }
}

async function resumeWorkspaceAfterPINUnlock(status: PINStatus): Promise<PINStatus> {
  state.connecting = true;
  applyPINStatus(status);
  try {
    await loadWorkspace(true);
    startEventStream();
    return status;
  } catch (error) {
    engagePINLock();
    throw error;
  }
}

export async function configurePIN(input: PINConfiguration): Promise<PINStatus> {
  const status = await api.post<PINStatus>("/api/v1/auth/pin/configure", input);
  applyPINStatus(status);
  return status;
}

export async function disablePIN(currentPin: string): Promise<PINStatus> {
  const status = await api.post<PINStatus>("/api/v1/auth/pin/disable", { pin: currentPin });
  applyPINStatus(status);
  return status;
}

export async function lockPIN(): Promise<PINStatus> {
  const status = await api.post<PINStatus>("/api/v1/auth/pin/lock");
  applyPINStatus(status);
  return status;
}

export async function unlockPIN(pin: string): Promise<PINStatus> {
  try {
    const status = await api.post<PINStatus>("/api/v1/auth/pin/unlock", { pin });
    return await resumeWorkspaceAfterPINUnlock(status);
  } catch (error) {
    capturePINRetry(error);
    throw error;
  }
}

export async function resetPINWithPassword(password: string, pin: string): Promise<PINStatus> {
  try {
    const status = await api.post<PINStatus>("/api/v1/auth/pin/reset", { password, pin });
    return await resumeWorkspaceAfterPINUnlock(status);
  } catch (error) {
    capturePINRetry(error);
    throw error;
  }
}

export async function resetPINThroughGateway(pin: string): Promise<PINStatus> {
  const status = await resetPINWithGatewayIdentity(pin);
  return await resumeWorkspaceAfterPINUnlock(status);
}

export async function unlockPINThroughGateway(): Promise<PINStatus> {
  const status = await unlockPINWithGatewayIdentity();
  return await resumeWorkspaceAfterPINUnlock(status);
}

function announceLocalPINActivity(): void {
  if (
    pinActivityPending ||
    !state.currentUser ||
    !state.pinConfigured ||
    !state.pinAutoLockEnabled ||
    state.pinLocked ||
    Date.now() - lastPINActivityAt < Math.min(15000, Math.max(4000, state.pinTimeoutSeconds * 250))
  ) {
    return;
  }
  pinActivityPending = true;
  lastPINActivityAt = Date.now();
  void api
    .post<void>("/api/v1/auth/pin/activity")
    .catch(() => {
      // The active request that renews or rejects the lease remains authoritative.
    })
    .finally(() => {
      pinActivityPending = false;
    });
}

function installPINListeners(): void {
  if (pinListenersInstalled) return;
  pinListenersInstalled = true;
  window.addEventListener("openmailx-pin-activity", (event) => {
    const detail = (event as CustomEvent<{ unlockedUntil?: string }>).detail;
    if (!state.pinConfigured || state.pinLocked || !state.currentUser) return;
    state.pinRetryAfterSeconds = 0;
    schedulePINLease(detail?.unlockedUntil);
  });
  window.addEventListener("openmailx-pin-locked", () => {
    if (state.currentUser && state.pinConfigured) engagePINLock();
  });
  window.addEventListener("pointerdown", announceLocalPINActivity, { passive: true });
  window.addEventListener("keydown", announceLocalPINActivity);
  window.addEventListener("wheel", announceLocalPINActivity, { passive: true });
}

export async function loadThreads(append = false): Promise<void> {
  if (state.pinLocked) return;
  const generation = workspaceGeneration;
  if (!state.accounts.length && !append) {
    state.threads = [];
    state.nextCursor = "";
    return;
  }
  state.threadsLoading = true;
  try {
    const query = new URLSearchParams();
    query.set("limit", "80");
    if (state.mailScope.accountId) query.set("accountId", state.mailScope.accountId);
    if (state.mailScope.folderId) query.set("folderId", state.mailScope.folderId);
    else if (state.mailScope.role) query.set("role", state.mailScope.role);
    if (state.mailScope.view) query.set("view", state.mailScope.view);
    if (state.searchQuery.trim()) query.set("q", state.searchQuery.trim());
    if (append && state.nextCursor) query.set("cursor", state.nextCursor);
    const page = await api.get<ThreadPage>(`/api/v1/threads?${query.toString()}`);
    if (generation !== workspaceGeneration || state.pinLocked) return;
    state.threads = append ? [...state.threads, ...page.items] : page.items;
    state.nextCursor = page.nextCursor ?? "";
    const selected = state.threads.find((thread) => thread.id === state.selectedThreadId);
    if (!selected && state.selectedThreadId) {
      state.selectedThreadId = "";
      state.selectedThread = null;
    }
  } catch (error) {
    if (!isPINLockedError(error)) addToast(errorMessage(error), "danger");
  } finally {
    if (generation === workspaceGeneration && !state.pinLocked) state.threadsLoading = false;
  }
}

export async function markAllThreadsRead(): Promise<number | null> {
  if (state.pinLocked) return null;
  const payload: Record<string, string> = {};
  if (state.mailScope.accountId) payload.accountId = state.mailScope.accountId;
  if (state.mailScope.folderId) payload.folderId = state.mailScope.folderId;
  else if (state.mailScope.role) payload.role = state.mailScope.role;
  if (state.mailScope.view) payload.view = state.mailScope.view;
  if (state.searchQuery.trim()) payload.query = state.searchQuery.trim();
  try {
    const result = await api.post<{ updated: number }>("/api/v1/threads/mark-all-read", payload);
    await loadThreads();
    if (state.selectedThreadId) await selectThread(state.selectedThreadId);
    try {
      state.bootstrap = await api.get<Bootstrap>("/api/v1/bootstrap");
    } catch {
      // The thread event refresh keeps the unread badge synchronized if this read fails.
    }
    return result.updated;
  } catch (error) {
    if (!isPINLockedError(error)) addToast(errorMessage(error), "danger");
    return null;
  }
}

export async function selectThread(
  threadId: string,
  markRead = true,
): Promise<void> {
  if (state.pinLocked) return;
  const generation = workspaceGeneration;
  state.selectedThreadId = threadId;
  state.threadLoading = true;
  try {
    const detail = await api.get<ThreadDetail>(`/api/v1/threads/${encodeURIComponent(threadId)}`);
    if (generation !== workspaceGeneration || state.pinLocked || state.selectedThreadId !== threadId) return;
    state.selectedThread = detail;
    if (markRead && !detail.thread.isRead) {
      const updated = await api.patch<ThreadDetail>(`/api/v1/threads/${encodeURIComponent(threadId)}`, {
        isRead: true,
      });
      if (generation !== workspaceGeneration || state.pinLocked) return;
      state.selectedThread = updated;
      const index = state.threads.findIndex((thread) => thread.id === threadId);
      if (index >= 0) state.threads[index] = updated.thread;
    }
  } catch (error) {
    if (!isPINLockedError(error)) addToast(errorMessage(error), "danger");
  } finally {
    if (generation === workspaceGeneration && !state.pinLocked && state.selectedThreadId === threadId) {
      state.threadLoading = false;
    }
  }
}

export async function updateThread(
  threadId: string,
  payload: { isRead?: boolean; isFlagged?: boolean; folderId?: string; syncToServer?: boolean },
): Promise<ThreadDetail | null> {
  try {
    const result = await api.patch<ThreadDetail>(`/api/v1/threads/${encodeURIComponent(threadId)}`, payload);
    const index = state.threads.findIndex((thread) => thread.id === threadId);
    if (index >= 0) state.threads[index] = result.thread;
    if (state.selectedThreadId === threadId) state.selectedThread = result;
    return result;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

function removeThreadFromWorkspace(threadId: string): void {
  state.threads = state.threads.filter((thread) => thread.id !== threadId);
  if (state.selectedThreadId === threadId) {
    state.selectedThreadId = "";
    state.selectedThread = null;
  }
}

export async function restoreThread(threadId: string): Promise<ThreadDetail | null> {
  try {
    const result = await api.post<ThreadDetail>(`/api/v1/threads/${encodeURIComponent(threadId)}/restore`);
    removeThreadFromWorkspace(threadId);
    return result;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

export async function deleteThreadForever(threadId: string): Promise<MailDeleteResult | null> {
  try {
    const result = await api.delete<MailDeleteResult>(`/api/v1/threads/${encodeURIComponent(threadId)}`);
    removeThreadFromWorkspace(threadId);
    return result;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

export async function emptyTrash(accountId = ""): Promise<MailDeleteResult | null> {
  try {
    const query = accountId ? `?accountId=${encodeURIComponent(accountId)}` : "";
    const result = await api.delete<MailDeleteResult>(`/api/v1/mail/trash${query}`);
    const trashFolderIds = new Set(
      state.folders
        .filter((folder) => folder.role === "trash" && (!accountId || folder.accountId === accountId))
        .map((folder) => folder.id),
    );
    state.threads = state.threads.filter((thread) => !trashFolderIds.has(thread.folderId));
    if (state.selectedThread && trashFolderIds.has(state.selectedThread.thread.folderId)) {
      state.selectedThreadId = "";
      state.selectedThread = null;
    }
    return result;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

export async function saveSpamFilter(
  settings: SpamFilterSettings,
  announce = true,
): Promise<SpamFilterSettings | null> {
  try {
    const result = await api.put<SpamFilterSettings>("/api/v1/mail/spam-filter", settings);
    state.spamFilter = result;
    if (announce) addToast(t("settings.spam.toast.saved"), "success");
    return result;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

export async function updateAccountSettings(
  accountId: string,
  input: AccountSettingsInput,
): Promise<AccountConnection | null> {
  try {
    const connection = await api.patch<AccountConnection>(
      `/api/v1/accounts/${encodeURIComponent(accountId)}/settings`,
      input,
    );
    const index = state.connections.findIndex((item) => item.accountId === accountId);
    if (index >= 0) state.connections[index] = connection;
    else state.connections = [...state.connections, connection];
    return connection;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

export async function restoreBackup(
  filename: string,
  passphrase = "",
): Promise<BackupRestoreResult | null> {
  let result: BackupRestoreResult;
  try {
    result = await api.post<BackupRestoreResult>(
      `/api/v1/backups/${encodeURIComponent(filename)}/restore`,
      { passphrase },
    );
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
  try {
    await loadWorkspace();
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      expireSession();
      return result;
    }
    addToast(errorMessage(error), "danger");
  }
  return result;
}

export async function restoreUploadedBackup(
  file: File,
  passphrase: string,
): Promise<BackupRestoreResult | null> {
  let result: BackupRestoreResult;
  try {
    result = await api.restoreUploadedBackup(file, passphrase);
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
  try {
    await loadWorkspace();
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      expireSession();
      return result;
    }
    addToast(errorMessage(error), "danger");
  }
  return result;
}

export async function reloadOutbox(): Promise<void> {
  const generation = workspaceGeneration;
  const result = await api.get<{ items: OutboxItem[] }>("/api/v1/outbox");
  if (generation === workspaceGeneration && !state.pinLocked) state.outbox = result.items;
}

function clearManualSyncFeedback(): void {
  for (const entries of manualSyncEntries.values()) {
    for (const entry of entries) window.clearTimeout(entry.fallbackTimer);
  }
  manualSyncEntries.clear();
  if (manualSyncBatch?.resetTimer !== undefined) {
    window.clearTimeout(manualSyncBatch.resetTimer);
  }
  manualSyncBatch = null;
  state.mailSyncPhase = "idle";
}

function beginManualSyncEntry(accountId: string, notifyStart: boolean): ManualSyncEntry {
  if (!manualSyncBatch || manualSyncBatch.pending === 0) {
    if (manualSyncBatch?.resetTimer !== undefined) {
      window.clearTimeout(manualSyncBatch.resetTimer);
    }
    manualSyncBatch = {
      pending: 0,
      failures: 0,
      firstError: "",
      startNotified: false,
    };
  }
  const batch = manualSyncBatch;
  state.mailSyncPhase = "syncing";
  if (notifyStart && !batch.startNotified) {
    batch.startNotified = true;
    addToast(t("workspace.toast.syncStarted"), "neutral");
  }
  const entry: ManualSyncEntry = {
    accountId,
    started: false,
    fallbackTimer: 0,
  };
  const entries = manualSyncEntries.get(accountId) ?? [];
  entries.push(entry);
  manualSyncEntries.set(accountId, entries);
  batch.pending += 1;
  entry.fallbackTimer = window.setTimeout(() => {
    settleManualSyncEntry(entry, false, t("workspace.toast.syncFailed"));
  }, MANUAL_SYNC_QUEUE_FALLBACK_MS);
  return entry;
}

function settleManualSyncEntry(entry: ManualSyncEntry, success: boolean, error = ""): void {
  const entries = manualSyncEntries.get(entry.accountId);
  const index = entries?.indexOf(entry) ?? -1;
  if (!entries || index < 0) return;
  entries.splice(index, 1);
  if (entries.length === 0) manualSyncEntries.delete(entry.accountId);
  window.clearTimeout(entry.fallbackTimer);

  const batch = manualSyncBatch;
  if (!batch) return;
  batch.pending = Math.max(0, batch.pending - 1);
  if (!success) {
    batch.failures += 1;
    if (!batch.firstError) batch.firstError = error || t("workspace.toast.syncFailed");
  }
  if (batch.pending > 0) return;

  state.mailSyncPhase = batch.failures > 0 ? "error" : "success";
  if (batch.failures > 0) {
    addToast(batch.firstError || t("workspace.toast.syncFailed"), "danger");
  } else {
    addToast(t("workspace.toast.syncCompleted"), "success");
  }
  batch.resetTimer = window.setTimeout(() => {
    if (manualSyncBatch !== batch || batch.pending > 0) return;
    manualSyncBatch = null;
    state.mailSyncPhase = "idle";
  }, MANUAL_SYNC_FEEDBACK_MS);
}

function workspaceEventData(event: WorkspaceEvent): Record<string, unknown> {
  return event.data && typeof event.data === "object"
    ? (event.data as Record<string, unknown>)
    : {};
}

function handleManualSyncEvent(event: WorkspaceEvent): void {
  if (event.type !== "account.sync.started" && event.type !== "account.synced" && event.type !== "account.sync.failed") {
    return;
  }
  const data = workspaceEventData(event);
  const accountId = typeof data.accountId === "string" ? data.accountId : "";
  if (!accountId) return;
  const entries = manualSyncEntries.get(accountId);
  if (!entries?.length) return;

  if (event.type === "account.sync.started") {
    if (data.manual !== true) return;
    const entry = entries.find((candidate) => !candidate.started);
    if (entry) {
      entry.started = true;
      window.clearTimeout(entry.fallbackTimer);
      entry.fallbackTimer = window.setTimeout(() => {
        settleManualSyncEntry(entry, false, t("workspace.toast.syncFailed"));
      }, MANUAL_SYNC_RUN_FALLBACK_MS);
    }
    return;
  }

  const entry = entries.find((candidate) => candidate.started)
    ?? (data.manual === true ? entries.find((candidate) => !candidate.started) : undefined);
  if (!entry) return;
  settleManualSyncEntry(
    entry,
    event.type === "account.synced",
    event.type === "account.sync.failed" ? t("workspace.toast.syncFailed") : "",
  );
}

export async function syncAccount(accountId: string, notifyStart = true): Promise<boolean> {
  const entry = beginManualSyncEntry(accountId, notifyStart);
  try {
    const connection = await api.post<AccountConnection>(
      `/api/v1/accounts/${encodeURIComponent(accountId)}/sync`,
    );
    const index = state.connections.findIndex((item) => item.accountId === accountId);
    if (index >= 0) state.connections[index] = connection;
    return true;
  } catch (error) {
    settleManualSyncEntry(entry, false, errorMessage(error));
    return false;
  }
}

export async function disconnectAccount(accountId: string): Promise<boolean> {
  try {
    const connection = await api.delete<AccountConnection>(
      `/api/v1/accounts/${encodeURIComponent(accountId)}/connection`,
    );
    const index = state.connections.findIndex((item) => item.accountId === accountId);
    if (index >= 0) state.connections[index] = connection;
    await loadWorkspace();
    addToast(t("workspace.toast.accountDisconnected"), "success");
    return true;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return false;
  }
}

export async function retryOutboxItem(outboxId: string): Promise<boolean> {
  try {
    await api.post(`/api/v1/outbox/${encodeURIComponent(outboxId)}/retry`);
    await reloadOutbox();
    addToast(t("workspace.toast.outboxRetried"), "success");
    return true;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return false;
  }
}

export async function cancelOutboxItem(outboxId: string): Promise<boolean> {
  try {
    await api.delete(`/api/v1/outbox/${encodeURIComponent(outboxId)}`);
    await reloadOutbox();
    addToast(t("workspace.toast.outboxCanceled"), "success");
    return true;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return false;
  }
}

export async function reloadSettings(): Promise<void> {
  if (state.pinLocked) return;
  const generation = workspaceGeneration;
  const isAdmin = state.currentUser?.role === "admin";
  const [
    grants,
    tokens,
    backups,
    approvals,
    audit,
    users,
    invitations,
    settings,
    spamFilter,
    aiAssistantConfig,
    translationConfig,
  ] = await Promise.all([
    parallelLoad<{ items: McpGrant[] }>("/api/v1/mcp-grants", { items: [] }),
    parallelLoad<{ items: ApiToken[] }>("/api/v1/api-tokens", { items: [] }),
    parallelLoad<{ items: Backup[] }>("/api/v1/backups", { items: [] }),
    parallelLoad<{ items: ApprovalRequest[] }>("/api/v1/approvals", { items: [] }),
    parallelLoad<{ items: AuditEvent[] }>("/api/v1/audit?limit=60", { items: [] }),
    isAdmin
      ? parallelLoad<{ items: User[] }>("/api/v1/users", { items: [] })
      : Promise.resolve({ items: [] }),
    isAdmin
      ? parallelLoad<{ items: Invitation[] }>("/api/v1/invitations", { items: [] })
      : Promise.resolve({ items: [] }),
    parallelLoad<{ items: StoredSetting[] }>("/api/v1/settings", { items: [] }),
    parallelLoad<SpamFilterSettings>("/api/v1/mail/spam-filter", emptySpamFilter()),
    parallelLoad<AIAssistantConfig>("/api/v1/ai-assistant/config", { ...emptyAIAssistantConfig }),
    parallelLoad<TranslationConfig>("/api/v1/translation/config", { ...emptyTranslationConfig }),
  ]);
  if (generation !== workspaceGeneration || state.pinLocked) return;
  const alignedTranslationConfig = await alignTranslationResultLanguage(translationConfig);
  if (generation !== workspaceGeneration || state.pinLocked) return;
  state.grants = grants.items;
  state.apiTokens = tokens.items;
  state.backups = backups.items;
  state.approvals = approvals.items;
  state.audit = audit.items;
  state.users = users.items;
  state.invitations = invitations.items;
  state.mailSignature = mailSignatureFrom(settings.items);
  state.mailContentPolicy = mailContentPolicyFrom(settings.items);
  state.spamFilter = spamFilter;
  state.aiAssistantConfig = aiAssistantConfig;
  state.translationConfig = alignedTranslationConfig;
  applyStoredLogoLock(settings.items);
  applySyncedAppearanceSettings(settings.items);
}

export async function persistLogoLockEnabled(enabled: boolean): Promise<boolean> {
  const previous = logoLockEnabled.value;
  setLogoLockEnabled(enabled);
  try {
    const setting = await api.patch<StoredSetting>(
      `/api/v1/settings/${encodeURIComponent(LOGO_LOCK_SETTING_KEY)}`,
      { value: enabled ? "enabled" : "disabled" },
    );
    setLogoLockEnabled(setting.value === "enabled");
    return true;
  } catch (error) {
    setLogoLockEnabled(previous);
    addToast(errorMessage(error), "danger");
    return false;
  }
}

export async function updateMailSignature(value: string): Promise<boolean> {
  try {
    const setting = await api.patch<StoredSetting>("/api/v1/settings/mail.signature", {
      value: value.trim(),
    });
    state.mailSignature = setting.value;
    addToast(t("settings.writing.saved"), "success");
    return true;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return false;
  }
}

export async function updateMailContentPolicy(policy: MailContentPolicy): Promise<boolean> {
  try {
    const setting = await api.patch<StoredSetting>(
      `/api/v1/settings/${encodeURIComponent(MAIL_CONTENT_POLICY_SETTING)}`,
      { value: policy },
    );
    state.mailContentPolicy = normalizeMailContentPolicy(setting.value);
    addToast(t("settings.security.content.toast.saved"), "success");
    return true;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return false;
  }
}

const accountAccentQueues = new Map<string, Promise<void>>();
const accountAccentRevisions = new Map<string, number>();

export async function updateAccountAccent(
  accountId: string,
  accent: string,
): Promise<Account | null> {
  const revision = (accountAccentRevisions.get(accountId) ?? 0) + 1;
  accountAccentRevisions.set(accountId, revision);
  let updated: Account | null = null;
  const previous = accountAccentQueues.get(accountId) ?? Promise.resolve();
  const operation = previous.then(async () => {
    try {
      const result = await api.patch<Account>(
        `/api/v1/accounts/${encodeURIComponent(accountId)}`,
        { accent },
      );
      if (accountAccentRevisions.get(accountId) !== revision) return;
      const index = state.accounts.findIndex((account) => account.id === accountId);
      if (index >= 0) state.accounts[index] = result;
      updated = result;
    } catch (error) {
      if (accountAccentRevisions.get(accountId) !== revision) return;
      addToast(errorMessage(error), "danger");
    }
  });
  accountAccentQueues.set(accountId, operation);
  try {
    await operation;
    return updated;
  } finally {
    if (accountAccentQueues.get(accountId) === operation) {
      accountAccentQueues.delete(accountId);
      if (accountAccentRevisions.get(accountId) === revision) {
        accountAccentRevisions.delete(accountId);
      }
    }
  }
}

function scheduleRefresh(event: WorkspaceEvent): void {
  window.clearTimeout(refreshTimer);
  refreshTimer = window.setTimeout(async () => {
    if (state.pinLocked) return;
    const generation = workspaceGeneration;
    const prefix = event.type.split(".")[0];
    try {
      if (prefix === "account") {
        await loadWorkspace();
      } else if (prefix === "outbox") {
        await reloadOutbox();
        if (generation !== workspaceGeneration || state.pinLocked) return;
        await loadThreads();
        if (generation !== workspaceGeneration || state.pinLocked) return;
        if (state.selectedThreadId) await selectThread(state.selectedThreadId, false);
        if (generation !== workspaceGeneration || state.pinLocked) return;
        state.bootstrap = await api.get<Bootstrap>("/api/v1/bootstrap");
      } else if (prefix === "thread" || prefix === "draft" || prefix === "mail") {
        await loadThreads();
        if (generation !== workspaceGeneration || state.pinLocked) return;
        if (state.selectedThreadId) await selectThread(state.selectedThreadId, false);
        if (generation !== workspaceGeneration || state.pinLocked) return;
        state.bootstrap = await api.get<Bootstrap>("/api/v1/bootstrap");
      } else if (prefix === "event") {
        const result = await api.get<{ items: CalendarEvent[] }>("/api/v1/events");
        if (generation === workspaceGeneration && !state.pinLocked) state.events = result.items;
      } else if (prefix === "calendar") {
        const [calendars, subscriptions, events] = await Promise.all([
          api.get<{ items: Calendar[] }>("/api/v1/calendars"),
          api.get<{ items: CalendarSubscription[] }>("/api/v1/calendar-subscriptions"),
          api.get<{ items: CalendarEvent[] }>("/api/v1/events"),
        ]);
        if (generation === workspaceGeneration && !state.pinLocked) {
          state.calendars = calendars.items;
          state.calendarSubscriptions = subscriptions.items;
          state.events = events.items;
        }
      } else if (prefix === "task") {
        const result = await api.get<{ items: Task[] }>("/api/v1/tasks");
        if (generation === workspaceGeneration && !state.pinLocked) state.tasks = result.items;
      } else if (prefix === "contact") {
        const result = await api.get<{ items: Contact[] }>("/api/v1/contacts");
        if (generation === workspaceGeneration && !state.pinLocked) state.contacts = result.items;
      } else {
        await reloadSettings();
        if (generation !== workspaceGeneration || state.pinLocked) return;
        if (prefix === "backup") {
          const result = await api.get<Bootstrap>("/api/v1/bootstrap");
          if (generation === workspaceGeneration && !state.pinLocked) state.bootstrap = result;
        }
      }
    } catch {
      // The foreground operation already reports failures; SSE refresh is best effort.
    }
  }, 180);
}

function startEventStream(): void {
  if (state.pinLocked) return;
  eventAbort?.abort();
  eventAbort = new AbortController();
  void subscribeEvents(
    eventAbort.signal,
    (event) => {
      state.online = true;
      handleManualSyncEvent(event);
      for (const listener of workspaceEventListeners) {
        try {
          listener(event);
        } catch {
          // A local observer must not interrupt workspace synchronization.
        }
      }
      scheduleRefresh(event);
    },
    () => {
      state.online = false;
      window.setTimeout(() => {
        if (eventAbort && !eventAbort.signal.aborted && initialized && !state.pinLocked) startEventStream();
      }, 2400);
    },
  );
}
