export type ViewMode = "mail" | "calendar" | "contacts" | "tasks";
export type ThemeMode = "system" | "light" | "dark";
export type McpTier = "BASIC" | "ADVANCED" | "COMPLETE";
export type UserRole = "admin" | "user";
export type UserStatus = "pending" | "active" | "rejected" | "disabled";

export interface User {
  id: string;
  username: string;
  name: string;
  role: UserRole;
  status: UserStatus;
  createdAt: string;
  approvedAt?: string;
  lastLoginAt?: string;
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

export interface PINStatus {
  configured: boolean;
  locked: boolean;
  timeoutSeconds: number;
  unlockedUntil?: string;
  retryAfterSeconds?: number;
}

export interface PINConfiguration {
  pin?: string;
  currentPin?: string;
  timeoutSeconds: number;
}

export interface RegistrationResult {
  user: User;
  requiresApproval: boolean;
  session?: AuthSession;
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
  smtpHost: string;
  smtpPort: number;
  smtpSecurity: "tls" | "starttls";
  smtpUsername: string;
  authType: "password" | "oauth2" | string;
  oauthProvider?: string;
  oauthExpiresAt?: string;
  syncState: "idle" | "syncing" | "error" | "disconnected" | string;
  lastSyncAt?: string;
  lastSyncError?: string;
  nextSyncAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface IMAPConnectionInput {
  name: string;
  email: string;
  accent: string;
  imapHost: string;
  imapPort: number;
  imapSecurity: "tls" | "starttls";
  imapUsername: string;
  imapPassword?: string;
  smtpHost: string;
  smtpPort: number;
  smtpSecurity: "tls" | "starttls";
  smtpUsername: string;
  smtpPassword?: string;
}

export interface MailOAuthProvider {
  id: "gmail" | "microsoft";
  label: string;
  configured: boolean;
}

export interface MailOAuthStart {
  flowId: string;
  authorizationUrl: string;
  expiresAt: string;
}

export interface MailOAuthStatus {
  flowId: string;
  status: "pending" | "completed" | "failed";
  accountId?: string;
  errorCode?: string;
  errorMessage?: string;
}

export interface Folder {
  id: string;
  accountId: string;
  name: string;
  role: string;
  unreadCount: number;
  totalCount: number;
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
  title: string;
  location?: string;
  startsAt: string;
  endsAt: string;
  allDay: boolean;
  attendees?: string[];
  notes?: string;
  contentAt: string;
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
  status: string;
  idempotencyKey: string;
  sendAt: string;
  createdAt: string;
  error?: string;
  attempts?: number;
  updatedAt?: string;
  attachments?: Attachment[];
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

export interface Backup {
  filename: string;
  size: number;
  checksum: string;
  createdAt: string;
  verified: boolean;
  encrypted: boolean;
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
}

export interface WorkspaceEvent {
  id: number;
  type: string;
  data: unknown;
  createdAt: string;
}
