export type ViewMode = "mail" | "calendar" | "contacts" | "tasks";
export type ThemeMode = "system" | "light" | "dark";
export type MailContentPolicy = "allow_all" | "limit_trackers" | "block_remote";
export type McpTier = "BASIC" | "ADVANCED" | "COMPLETE";
export type UserRole = "admin" | "user";
export type UserStatus = "pending" | "active" | "rejected" | "disabled";

export interface User {
  id: string;
  username: string;
  name: string;
  role: UserRole;
  status: UserStatus;
  avatar?: string;
  createdAt: string;
  approvedAt?: string;
  lastLoginAt?: string;
}

export interface UpdateUserInput {
  name?: string;
  username?: string;
  password?: string;
  role?: UserRole;
  status?: UserStatus;
  avatar?: string;
}

export interface AuthStatus {
  setupRequired: boolean;
  authenticated: boolean;
  user?: User;
}

export interface AuthSession {
  user: User;
  sessionToken: string;
  expiresAt: string;
}

export interface GatewayLoginEntry {
  loginRequired: boolean;
  identity: {
    username: string;
    administrator: boolean;
  };
  capabilities: PlatformCapability[];
}

export interface PINStatus {
  configured: boolean;
  locked: boolean;
  autoLockEnabled: boolean;
  timeoutSeconds: number;
  unlockedUntil?: string;
  retryAfterSeconds?: number;
}

export interface PINConfiguration {
  pin?: string;
  currentPin?: string;
  timeoutSeconds: number;
  autoLockEnabled: boolean;
}

export interface RegistrationResult {
  user: User;
  requiresApproval: boolean;
  session?: AuthSession;
  recoveryCode?: string;
}

export interface RecoveryCodeStatus {
  configured: boolean;
}

export interface RecoveryCodeResult {
  recoveryCode: string;
}

export interface ResetPasswordInput {
  username: string;
  recoveryCode: string;
  newPassword: string;
}

export interface Invitation {
  id: string;
  code: string;
  label: string;
  maxUses: number;
  usedCount: number;
  expiresAt?: string;
  revokedAt?: string;
  createdBy: string;
  creatorName: string;
  createdAt: string;
  status: "active" | "expired" | "exhausted" | "revoked";
}

export interface UpdateInvitationInput {
  label?: string;
  maxUses?: number;
  expiresAt?: string;
  clearExpiresAt?: boolean;
}

export interface Account {
  id: string;
  provider: string;
  name: string;
  email: string;
  status: string;
  accent: string;
  capabilities: string[];
  createdAt: string;
  updatedAt: string;
}

export interface AccountConnection {
  accountId: string;
  enabled: boolean;
  imapHost: string;
  imapPort: number;
  imapSecurity: "tls" | "starttls";
  imapUsername: string;
  pop3Host?: string;
  pop3Port?: number;
  pop3Security?: "tls" | "starttls" | string;
  pop3Username?: string;
  smtpHost: string;
  smtpPort: number;
  smtpSecurity: "tls" | "starttls";
  smtpUsername: string;
  authType: "password" | "oauth2" | string;
  oauthProvider?: "microsoft" | string;
  oauthExpiresAt?: string;
  proxyType?: "" | "socks5" | "http";
  proxyHost?: string;
  proxyPort?: number;
  proxyUsername?: string;
  syncIntervalMinutes: number;
  syncMessageLimit: number;
  deleteBehavior?: "ask" | "local" | "server" | string;
  syncState: "idle" | "syncing" | "error" | "disconnected" | string;
  lastSyncAt?: string;
  lastSyncError?: string;
  nextSyncAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface AccountSettingsInput {
  syncIntervalMinutes?: number;
  syncMessageLimit?: number;
  deleteBehavior?: "ask" | "local" | "server";
}

export interface IMAPConnectionInput {
  name: string;
  email: string;
  accent: string;
  syncCalendar?: boolean;
  syncContacts?: boolean;
  syncIntervalMinutes: number;
  syncMessageLimit: number;
  imapHost: string;
  imapPort: number;
  imapSecurity: "tls" | "starttls";
  imapUsername: string;
  imapPassword?: string;
  receiveProtocol?: "imap" | "pop3";
  pop3Host?: string;
  pop3Port?: number;
  pop3Security?: "tls" | "starttls";
  pop3Username?: string;
  pop3Password?: string;
  smtpHost: string;
  smtpPort: number;
  smtpSecurity: "tls" | "starttls";
  smtpUsername: string;
  smtpPassword?: string;
  proxyType?: "" | "direct" | "socks5" | "http";
  proxyHost?: string;
  proxyPort?: number;
  proxyUsername?: string;
  proxyPassword?: string;
}

export interface ConnectionTestResult {
  ok: boolean;
  imap: boolean;
  pop3?: boolean;
  smtp: boolean;
  proxy: boolean;
}

export type NotificationChannelType =
  | "webhook"
  | "ntfy"
  | "bark"
  | "telegram"
  | "discord"
  | "slack"
  | "feishu"
  | "dingtalk";

export interface NotificationChannel {
  id: string;
  name: string;
  type: NotificationChannelType;
  enabled: boolean;
  url?: string;
  serverUrl?: string;
  target?: string;
  group?: string;
  targetSummary?: string;
  tokenConfigured: boolean;
  secretConfigured: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface NotificationChannelInput {
  name?: string;
  type?: NotificationChannelType;
  enabled?: boolean;
  url?: string;
  serverUrl?: string;
  target?: string;
  group?: string;
  token?: string;
  secret?: string;
}

export interface NotificationDelivery {
  id: string;
  channelId: string;
  channelName: string;
  eventType: string;
  subject?: string;
  status: "queued" | "retry" | "sent" | "failed" | string;
  attempts: number;
  lastError?: string;
  createdAt: string;
  updatedAt: string;
  sentAt?: string;
}

export interface MailProviderPreset {
  id: string;
  label: string;
  domains?: string[];
  authType: "password" | string;
  oauthProvider?: string;
  imapHost?: string;
  imapPort?: number;
  imapSecurity?: "tls" | "starttls" | string;
  pop3Host?: string;
  pop3Port?: number;
  pop3Security?: "tls" | "starttls" | string;
  smtpHost?: string;
  smtpPort?: number;
  smtpSecurity?: "tls" | "starttls" | string;
  appPasswordHint?: string;
  appPasswordUrl?: string;
}

export interface MailDiscoveryResult {
  email: string;
  providerId: string;
  providerName?: string;
  authType: "password" | string;
  oauthProvider?: string;
  source: "known" | "mx" | "autoconfig" | "thunderbird" | "guess" | string;
  imapHost: string;
  imapPort: number;
  imapSecurity: "tls" | "starttls" | string;
  pop3Host?: string;
  pop3Port?: number;
  pop3Security?: "tls" | "starttls" | string;
  smtpHost: string;
  smtpPort: number;
  smtpSecurity: "tls" | "starttls" | string;
  username: string;
  appPasswordHint?: {
    provider: string;
    url: string;
  };
}

export interface MicrosoftOAuthProvider {
  id: "microsoft";
  label: string;
  configured: boolean;
  authorizationCodeAvailable: boolean;
  authorizationModes: string[];
}

export interface MicrosoftOAuthStartResult {
  flowId: string;
  authorizationUrl: string;
  expiresAt: string;
  manualAuthorizationCode?: boolean;
  deviceCode?: MicrosoftOAuthDeviceCode;
}

export interface MicrosoftOAuthDeviceCode {
  userCode: string;
  message?: string;
  expiresAt: string;
  intervalSeconds: number;
}

export interface MicrosoftOAuthFlowStatus {
  flowId: string;
  status: "pending" | "completed" | "failed" | "cancelled" | string;
  accountId?: string;
  errorCode?: string;
  errorMessage?: string;
}

export interface OAuthAccountInput {
  name: string;
  email: string;
  accent: string;
  syncIntervalMinutes: number;
  syncMessageLimit: number;
  authorizationMode?: "auto" | "authorization_code" | "device_code";
  proxyType?: "" | "direct" | "socks5" | "http";
  proxyHost?: string;
  proxyPort?: number;
  proxyUsername?: string;
  proxyPassword?: string;
}

export interface AttachmentCollectionFilter {
  filePatterns?: string[];
  keywords?: string[];
  senderEmails?: string[];
  sourceChannels?: string[];
  attachmentIds?: string[];
}

export interface AttachmentCollectionLimits {
  maxItems: number;
  maxArchiveBytes: number;
}

export interface AttachmentCollectionFolder {
  id: string;
  name: string;
  role: string;
  attachmentCount: number;
}

export interface AttachmentCollectionAccount {
  id: string;
  name: string;
  email: string;
  provider: string;
  attachmentCount: number;
  folders: AttachmentCollectionFolder[];
}

export interface AttachmentCollectionSender {
  name: string;
  email: string;
  attachmentCount: number;
}

export interface AttachmentCollectionOptions {
  accounts: AttachmentCollectionAccount[];
  senders: AttachmentCollectionSender[];
  limits: AttachmentCollectionLimits;
}

export interface AttachmentCollectionItem {
  attachmentId: string;
  filename: string;
  mimeType: string;
  size: number;
  messageId: string;
  threadId: string;
  subject: string;
  senderName: string;
  senderEmail: string;
  accountId: string;
  accountName: string;
  accountEmail: string;
  folderId: string;
  folderName: string;
  receivedAt: string;
}

export interface AttachmentCollectionResult {
  items: AttachmentCollectionItem[];
  totalCount: number;
  totalBytes: number;
  truncated: boolean;
}

export interface AttachmentCollectionFilterRule {
  id: string;
  name: string;
  filter: AttachmentCollectionFilter;
  createdAt: string;
  updatedAt: string;
}

export interface CreateAttachmentCollectionFilterRuleInput {
  name: string;
  filter: AttachmentCollectionFilter;
}

export interface AttachmentDownloadRecord {
  attachmentId: string;
  filename: string;
  mimeType: string;
  size: number;
  messageId: string;
  subject: string;
  senderName: string;
  senderEmail: string;
  accountId: string;
  accountName: string;
  accountEmail: string;
  folderName: string;
  receivedAt: string;
  downloadedAt: string;
  downloadCount: number;
  available: boolean;
}

export interface Folder {
  id: string;
  accountId: string;
  name: string;
  role: string;
  unreadCount: number;
  totalCount: number;
}

export interface SpamFilterSettings {
  enabled: boolean;
  blockedSenders: string[];
  blockedKeywords: string[];
  allowedSenders: string[];
}

export interface MailDeleteResult {
  deleted: number;
  serverPending: number;
}

export interface Participant {
  name: string;
  address: string;
}

export interface Thread {
  id: string;
  accountId: string;
  folderId: string;
  subject: string;
  participants: Participant[];
  preview: string;
  isRead: boolean;
  isFlagged: boolean;
  hasAttachments: boolean;
  messageCount: number;
  unreadCount: number;
  contentAt: string;
  updatedAt: string;
}

export interface Attachment {
  id: string;
  filename: string;
  mimeType: string;
  size: number;
}

export interface Message {
  id: string;
  threadId: string;
  accountId: string;
  folderId: string;
  from: Participant;
  to: Participant[];
  cc?: Participant[];
  subject: string;
  preview: string;
  body: string;
  bodyHtml?: string;
  receivedAt: string;
  contentAt: string;
  isRead: boolean;
  isFlagged: boolean;
  isDraft: boolean;
  attachments?: Attachment[];
}

export interface ThreadDetail {
  thread: Thread;
  messages: Message[];
}

export interface ThreadPage {
  items: Thread[];
  nextCursor?: string;
}

export interface Calendar {
  id: string;
  accountId: string;
  name: string;
  color: string;
  isPrimary: boolean;
}

export interface CalendarEvent {
  id: string;
  calendarId: string;
  accountId: string;
  subscriptionId?: string;
  title: string;
  location?: string;
  startsAt: string;
  endsAt: string;
  allDay: boolean;
  attendees?: string[];
  notes?: string;
  contentAt: string;
}

export interface CalendarSubscription {
  id: string;
  calendarId: string;
  accountId: string;
  name: string;
  url: string;
  color: string;
  enabled: boolean;
  lastSyncedAt?: string;
  syncError?: string;
  eventCount: number;
  createdAt: string;
  updatedAt: string;
}

export interface Contact {
  id: string;
  addressBookId: string;
  accountId: string;
  name: string;
  email: string;
  phone?: string;
  company?: string;
  notes?: string;
  tags?: string[];
}

export interface AddressBook {
  id: string;
  accountId: string;
  name: string;
}

export interface TaskList {
  id: string;
  accountId: string;
  name: string;
}

export interface Task {
  id: string;
  taskListId: string;
  accountId: string;
  title: string;
  notes?: string;
  isCompleted: boolean;
  dueAt?: string;
  contentAt: string;
}

export interface OutboxItem {
  id: string;
  accountId: string;
  threadId?: string;
  to: Participant[];
  cc?: Participant[];
  bcc?: Participant[];
  subject: string;
  body: string;
  bodyHtml?: string;
  status: string;
  idempotencyKey: string;
  sendAt: string;
  createdAt: string;
  error?: string;
  attempts?: number;
  updatedAt?: string;
  attachments?: Attachment[];
}

export interface ComposeInitial {
  to: string;
  cc?: string;
  subject: string;
  body?: string;
  bodyHtml?: string;
  threadId?: string;
  draftId?: string;
  accountId?: string;
  attachments?: Attachment[];
}

export type AIReasoningEffort = "off" | "low" | "medium" | "high";
export type AIAssistantAction =
  | "summarize"
  | "draft_reply"
  | "polish"
  | "expand"
  | "translate"
  | "daily_summary";
export type AIPolishStyle = "natural" | "concise" | "friendly" | "formal";
export type AISpamKeywordLevel = "light" | "standard" | "strict";
export type AIAttachmentFilterLevel = "light" | "standard" | "strict";
export type AIOutputLanguage =
  | "en"
  | "zh-CN"
  | "zh-TW"
  | "ja"
  | "ko"
  | "es"
  | "fr"
  | "de"
  | "pt"
  | "id"
  | "ru"
  | "hi"
  | "ar";
export type AITranslationTarget =
  | "bilingual"
  | AIOutputLanguage;

export interface AIAssistantFeatures {
  autoSummary: boolean;
  polish: boolean;
  translate: boolean;
  dailySummary: boolean;
  spamFilter: boolean;
  attachmentFilter: boolean;
}

export interface AIAssistantConfig {
  enabled: boolean;
  provider: string;
  baseUrl: string;
  model: string;
  apiKeyConfigured: boolean;
  reasoningEffort: AIReasoningEffort;
  features: AIAssistantFeatures;
  updatedAt?: string;
}

export interface AIAssistantConfigInput {
  enabled: boolean;
  provider: string;
  baseUrl: string;
  model: string;
  apiKey?: string;
  clearApiKey?: boolean;
  reasoningEffort: AIReasoningEffort;
  features: AIAssistantFeatures;
}

export interface AIAssistantTestResult {
  ok: boolean;
  model: string;
  latencyMs: number;
  message?: string;
}

export interface AIAssistantActionInput {
  action: AIAssistantAction;
  content: string;
  subject?: string;
  context?: string;
  targetLanguage?: string;
  outputLanguage?: AIOutputLanguage;
  style?: AIPolishStyle;
}

export interface AIAssistantDailySummaryInput {
  format: "text" | "visual";
  since: string;
  until: string;
  locale?: string;
  outputLanguage?: AIOutputLanguage;
  dateLabel?: string;
}

export interface AIDailyVisualPoint {
  label: string;
  text: string;
}

export interface AIDailyVisualAction {
  task: string;
  when: string;
  owner: string;
}

export interface AIDailyVisualSummary {
  title: string;
  subtitle: string;
  overview: string;
  highlights: AIDailyVisualPoint[];
  actions: AIDailyVisualAction[];
  closing: string;
}

export interface AIAssistantActionResult {
  action: AIAssistantAction;
  content: string;
  model: string;
  latencyMs: number;
}

export interface AISpamKeywordResult {
  level: AISpamKeywordLevel;
  keywords: string[];
}

export interface AIAttachmentFilterInput {
  criteria: string;
  level: AIAttachmentFilterLevel;
  outputLanguage?: AIOutputLanguage;
}

export interface AIAttachmentFilterResult {
  level: AIAttachmentFilterLevel;
  keywords: string[];
  filePatterns: string[];
  filter: AttachmentCollectionFilter;
}

export type TranslationProvider = "mymemory" | "microsoft";

export interface TranslationConfig {
  enabled: boolean;
  provider: TranslationProvider;
  resultLanguage: AIOutputLanguage;
  resultLanguageFollowsInterface: boolean;
  saveResults: boolean;
  resultRetentionHours: number;
  updatedAt?: string;
}

export interface TranslationConfigInput {
  enabled: boolean;
  provider: TranslationProvider;
  resultLanguage: AIOutputLanguage;
  resultLanguageFollowsInterface: boolean;
  saveResults: boolean;
  resultRetentionHours: number;
}

export interface TranslationTestResult {
  ok: boolean;
  provider: TranslationProvider;
  latencyMs: number;
  errorCode?: string;
}

export interface TranslationActionInput {
  text: string;
  sourceLanguage?: AIOutputLanguage;
  targetLanguage?: AIOutputLanguage;
}

export interface TranslationActionResult {
  translatedText: string;
  provider: TranslationProvider;
  sourceLanguage?: string;
  targetLanguage: AIOutputLanguage;
  detectedLanguage?: string;
  latencyMs: number;
  cached: boolean;
  savedUntil?: string;
}

export interface McpGrant {
  id: string;
  name: string;
  client: string;
  tier: McpTier;
  accountIds: string[];
  tokenPrefix: string;
  status: string;
  warningAckAt?: string;
  backupChoice: string;
  createdAt: string;
  lastUsedAt?: string;
}

export interface ApiToken {
  id: string;
  name: string;
  prefix: string;
  scopes: string[];
  accountIds: string[];
  status: string;
  createdAt: string;
  lastUsedAt?: string;
}

export interface BackupScope {
  from?: string;
  to?: string;
  accountIds?: string[];
  allAccounts: boolean;
  includeAttachments: boolean;
}

export interface BackupContents {
  accounts: number;
  messages: number;
  attachments: number;
  events: number;
  contacts: number;
  tasks: number;
}

export interface Backup {
  filename: string;
  size: number;
  checksum: string;
  createdAt: string;
  verified: boolean;
  encrypted: boolean;
  protected: boolean;
  incremental: boolean;
  full: boolean;
  savedBytes: number;
  scope: BackupScope;
  contents: BackupContents;
}

export interface BackupRestoreResult {
  restored: string;
  safetyBackup: Backup;
  scope: BackupScope;
  full: boolean;
}

export interface BackupSchedule {
  enabled: boolean;
  frequency: "daily" | "weekly" | "monthly";
  runTime: string;
  weekday: number;
  dayOfMonth: number;
  timezone: string;
  scope: BackupScope;
  incremental: boolean;
  passphraseSet: boolean;
  nextRunAt?: string;
  lastRunAt?: string;
  lastError?: string;
  updatedAt: string;
}

export interface BackupScheduleInput {
  enabled: boolean;
  frequency: "daily" | "weekly" | "monthly";
  runTime: string;
  weekday: number;
  dayOfMonth: number;
  timezone: string;
  scope: BackupScope;
  incremental: boolean;
  passphrase?: string;
  clearPassphrase?: boolean;
}

export interface ApprovalRequest {
  id: string;
  kind: string;
  title: string;
  description: string;
  requester: string;
  status: string;
  requestedAt: string;
  expiresAt: string;
  decidedAt?: string;
}

export interface AuditEvent {
  id: string;
  actor: string;
  action: string;
  targetType: string;
  targetId: string;
  outcome: string;
  requestId?: string;
  createdAt: string;
}

export interface Bootstrap {
  accounts: number;
  threads: number;
  unread: number;
  upcomingEvents: number;
  openTasks: number;
  isEmpty: boolean;
  capabilities?: PlatformCapability[];
}

export interface PlatformCapability {
  id: string;
  supported: boolean;
  enabled: boolean;
  available: boolean;
  reason?: string;
}

export interface StandaloneTCPConfig {
  supported: boolean;
  enabled: boolean;
  available: boolean;
  reason?: string;
  bindAddress: string;
  servicePort: number;
}

export interface WorkspaceEvent {
  id: number;
  type: string;
  data: unknown;
  createdAt: string;
}
