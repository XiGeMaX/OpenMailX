package model

import (
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/platformcaps"
)

const (
	TierBasic    = "BASIC"
	TierAdvanced = "ADVANCED"
	TierComplete = "COMPLETE"
)

type User struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	Name        string     `json:"name"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	Avatar      string     `json:"avatar,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	ApprovedAt  *time.Time `json:"approvedAt,omitempty"`
	LastLoginAt *time.Time `json:"lastLoginAt,omitempty"`
}

type AuthStatus struct {
	SetupRequired bool  `json:"setupRequired"`
	Authenticated bool  `json:"authenticated"`
	User          *User `json:"user,omitempty"`
}

type AuthSession struct {
	User         User      `json:"user"`
	SessionToken string    `json:"sessionToken"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

type PINStatus struct {
	Configured        bool       `json:"configured"`
	Locked            bool       `json:"locked"`
	AutoLockEnabled   bool       `json:"autoLockEnabled"`
	TimeoutSeconds    int        `json:"timeoutSeconds"`
	UnlockedUntil     *time.Time `json:"unlockedUntil,omitempty"`
	RetryAfterSeconds int        `json:"retryAfterSeconds,omitempty"`
}

type RegistrationResult struct {
	User             User         `json:"user"`
	RequiresApproval bool         `json:"requiresApproval"`
	Session          *AuthSession `json:"session,omitempty"`
	RecoveryCode     string       `json:"recoveryCode,omitempty"`
}

type Invitation struct {
	ID          string     `json:"id"`
	Code        string     `json:"code"`
	Label       string     `json:"label"`
	MaxUses     int        `json:"maxUses"`
	UsedCount   int        `json:"usedCount"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
	CreatedBy   string     `json:"createdBy"`
	CreatorName string     `json:"creatorName"`
	CreatedAt   time.Time  `json:"createdAt"`
	Status      string     `json:"status"`
}

type Account struct {
	ID           string    `json:"id"`
	Provider     string    `json:"provider"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	Status       string    `json:"status"`
	Accent       string    `json:"accent"`
	Capabilities []string  `json:"capabilities"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type AccountConnection struct {
	AccountID           string     `json:"accountId"`
	Enabled             bool       `json:"enabled"`
	IMAPHost            string     `json:"imapHost"`
	IMAPPort            int        `json:"imapPort"`
	IMAPSecurity        string     `json:"imapSecurity"`
	IMAPUsername        string     `json:"imapUsername"`
	POP3Host            string     `json:"pop3Host,omitempty"`
	POP3Port            int        `json:"pop3Port,omitempty"`
	POP3Security        string     `json:"pop3Security,omitempty"`
	POP3Username        string     `json:"pop3Username,omitempty"`
	SMTPHost            string     `json:"smtpHost"`
	SMTPPort            int        `json:"smtpPort"`
	SMTPSecurity        string     `json:"smtpSecurity"`
	SMTPUsername        string     `json:"smtpUsername"`
	AuthType            string     `json:"authType"`
	OAuthProvider       string     `json:"oauthProvider,omitempty"`
	OAuthExpiresAt      *time.Time `json:"oauthExpiresAt,omitempty"`
	ProxyType           string     `json:"proxyType,omitempty"`
	ProxyHost           string     `json:"proxyHost,omitempty"`
	ProxyPort           int        `json:"proxyPort,omitempty"`
	ProxyUsername       string     `json:"proxyUsername,omitempty"`
	SyncIntervalMinutes int        `json:"syncIntervalMinutes"`
	SyncMessageLimit    int        `json:"syncMessageLimit"`
	DeleteBehavior      string     `json:"deleteBehavior"`
	SyncState           string     `json:"syncState"`
	LastSyncAt          *time.Time `json:"lastSyncAt,omitempty"`
	LastSyncError       string     `json:"lastSyncError,omitempty"`
	NextSyncAt          *time.Time `json:"nextSyncAt,omitempty"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
}

// ReceiveProtocol reports how the connection receives mail: "pop3" when a
// POP3 host is configured and "imap" otherwise.
func (c AccountConnection) ReceiveProtocol() string {
	if strings.TrimSpace(c.POP3Host) != "" {
		return "pop3"
	}
	return "imap"
}

type Folder struct {
	ID          string `json:"id"`
	AccountID   string `json:"accountId"`
	Name        string `json:"name"`
	Role        string `json:"role"`
	UnreadCount int    `json:"unreadCount"`
	TotalCount  int    `json:"totalCount"`
}

type Participant struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type Thread struct {
	ID             string        `json:"id"`
	AccountID      string        `json:"accountId"`
	FolderID       string        `json:"folderId"`
	Subject        string        `json:"subject"`
	Participants   []Participant `json:"participants"`
	Preview        string        `json:"preview"`
	IsRead         bool          `json:"isRead"`
	IsFlagged      bool          `json:"isFlagged"`
	HasAttachments bool          `json:"hasAttachments"`
	MessageCount   int           `json:"messageCount"`
	UnreadCount    int           `json:"unreadCount"`
	ContentAt      time.Time     `json:"contentAt"`
	UpdatedAt      time.Time     `json:"updatedAt"`
}

type Attachment struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
}

type Message struct {
	ID          string        `json:"id"`
	ThreadID    string        `json:"threadId"`
	AccountID   string        `json:"accountId"`
	FolderID    string        `json:"folderId"`
	From        Participant   `json:"from"`
	To          []Participant `json:"to"`
	Cc          []Participant `json:"cc,omitempty"`
	Subject     string        `json:"subject"`
	Preview     string        `json:"preview"`
	Body        string        `json:"body"`
	BodyHTML    string        `json:"bodyHtml,omitempty"`
	ReceivedAt  time.Time     `json:"receivedAt"`
	ContentAt   time.Time     `json:"contentAt"`
	IsRead      bool          `json:"isRead"`
	IsFlagged   bool          `json:"isFlagged"`
	IsDraft     bool          `json:"isDraft"`
	Attachments []Attachment  `json:"attachments,omitempty"`
}

type Calendar struct {
	ID        string `json:"id"`
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	IsPrimary bool   `json:"isPrimary"`
}

type Event struct {
	ID             string    `json:"id"`
	CalendarID     string    `json:"calendarId"`
	AccountID      string    `json:"accountId"`
	SubscriptionID string    `json:"subscriptionId,omitempty"`
	Title          string    `json:"title"`
	Location       string    `json:"location,omitempty"`
	StartsAt       time.Time `json:"startsAt"`
	EndsAt         time.Time `json:"endsAt"`
	AllDay         bool      `json:"allDay"`
	Attendees      []string  `json:"attendees,omitempty"`
	Notes          string    `json:"notes,omitempty"`
	ContentAt      time.Time `json:"contentAt"`
}

type CalendarSubscription struct {
	ID           string     `json:"id"`
	CalendarID   string     `json:"calendarId"`
	AccountID    string     `json:"accountId"`
	Name         string     `json:"name"`
	URL          string     `json:"url"`
	Color        string     `json:"color"`
	Enabled      bool       `json:"enabled"`
	LastSyncedAt *time.Time `json:"lastSyncedAt,omitempty"`
	SyncError    string     `json:"syncError,omitempty"`
	EventCount   int        `json:"eventCount"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

type AddressBook struct {
	ID        string `json:"id"`
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
}

type Contact struct {
	ID            string   `json:"id"`
	AddressBookID string   `json:"addressBookId"`
	AccountID     string   `json:"accountId"`
	Name          string   `json:"name"`
	Email         string   `json:"email"`
	Phone         string   `json:"phone,omitempty"`
	Company       string   `json:"company,omitempty"`
	Notes         string   `json:"notes,omitempty"`
	Tags          []string `json:"tags,omitempty"`
}

type TaskList struct {
	ID        string `json:"id"`
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
}

type Task struct {
	ID          string     `json:"id"`
	TaskListID  string     `json:"taskListId"`
	AccountID   string     `json:"accountId"`
	Title       string     `json:"title"`
	Notes       string     `json:"notes,omitempty"`
	IsCompleted bool       `json:"isCompleted"`
	DueAt       *time.Time `json:"dueAt,omitempty"`
	ContentAt   time.Time  `json:"contentAt"`
}

type OutboxItem struct {
	ID             string        `json:"id"`
	AccountID      string        `json:"accountId"`
	ThreadID       string        `json:"threadId,omitempty"`
	To             []Participant `json:"to"`
	Cc             []Participant `json:"cc,omitempty"`
	Bcc            []Participant `json:"bcc,omitempty"`
	Subject        string        `json:"subject"`
	Body           string        `json:"body"`
	BodyHTML       string        `json:"bodyHtml,omitempty"`
	Status         string        `json:"status"`
	IdempotencyKey string        `json:"idempotencyKey"`
	SendAt         time.Time     `json:"sendAt"`
	CreatedAt      time.Time     `json:"createdAt"`
	Error          string        `json:"error,omitempty"`
	Attempts       int           `json:"attempts,omitempty"`
	UpdatedAt      time.Time     `json:"updatedAt,omitempty"`
	Attachments    []Attachment  `json:"attachments,omitempty"`
}

type McpGrant struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Client       string     `json:"client"`
	Tier         string     `json:"tier"`
	AccountIDs   []string   `json:"accountIds"`
	TokenPrefix  string     `json:"tokenPrefix"`
	Status       string     `json:"status"`
	WarningAckAt time.Time  `json:"warningAckAt,omitempty"`
	BackupChoice string     `json:"backupChoice"`
	CreatedAt    time.Time  `json:"createdAt"`
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty"`
}

type ApiToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scopes     []string   `json:"scopes"`
	AccountIDs []string   `json:"accountIds"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

type AuditEvent struct {
	ID         string    `json:"id"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	TargetType string    `json:"targetType"`
	TargetID   string    `json:"targetId"`
	Outcome    string    `json:"outcome"`
	RequestID  string    `json:"requestId,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

type Bootstrap struct {
	Accounts       int                       `json:"accounts"`
	Threads        int                       `json:"threads"`
	Unread         int                       `json:"unread"`
	UpcomingEvents int                       `json:"upcomingEvents"`
	OpenTasks      int                       `json:"openTasks"`
	IsEmpty        bool                      `json:"isEmpty"`
	Capabilities   []platformcaps.Capability `json:"capabilities"`
}

type Backup struct {
	Filename    string         `json:"filename"`
	Size        int64          `json:"size"`
	Checksum    string         `json:"checksum"`
	CreatedAt   time.Time      `json:"createdAt"`
	Verified    bool           `json:"verified"`
	Encrypted   bool           `json:"encrypted"`
	Protected   bool           `json:"protected"`
	Incremental bool           `json:"incremental"`
	Full        bool           `json:"full"`
	SavedBytes  int64          `json:"savedBytes"`
	Scope       BackupScope    `json:"scope"`
	Contents    BackupContents `json:"contents"`
}

type BackupScope struct {
	From               string   `json:"from,omitempty"`
	To                 string   `json:"to,omitempty"`
	AccountIDs         []string `json:"accountIds,omitempty"`
	AllAccounts        bool     `json:"allAccounts"`
	IncludeAttachments bool     `json:"includeAttachments"`
}

type BackupContents struct {
	Accounts    int `json:"accounts"`
	Messages    int `json:"messages"`
	Attachments int `json:"attachments"`
	Events      int `json:"events"`
	Contacts    int `json:"contacts"`
	Tasks       int `json:"tasks"`
}

type BackupCreateInput struct {
	From               string   `json:"from,omitempty"`
	To                 string   `json:"to,omitempty"`
	AccountIDs         []string `json:"accountIds,omitempty"`
	AllAccounts        bool     `json:"allAccounts,omitempty"`
	IncludeAttachments *bool    `json:"includeAttachments,omitempty"`
	Incremental        bool     `json:"incremental"`
	Passphrase         string   `json:"passphrase,omitempty"`
}

type BackupSchedule struct {
	Enabled       bool        `json:"enabled"`
	Frequency     string      `json:"frequency"`
	RunTime       string      `json:"runTime"`
	Weekday       int         `json:"weekday"`
	DayOfMonth    int         `json:"dayOfMonth"`
	Timezone      string      `json:"timezone"`
	Scope         BackupScope `json:"scope"`
	Incremental   bool        `json:"incremental"`
	PassphraseSet bool        `json:"passphraseSet"`
	NextRunAt     *time.Time  `json:"nextRunAt,omitempty"`
	LastRunAt     *time.Time  `json:"lastRunAt,omitempty"`
	LastError     string      `json:"lastError,omitempty"`
	UpdatedAt     time.Time   `json:"updatedAt"`
}

type BackupScheduleInput struct {
	Enabled         bool        `json:"enabled"`
	Frequency       string      `json:"frequency"`
	RunTime         string      `json:"runTime"`
	Weekday         int         `json:"weekday"`
	DayOfMonth      int         `json:"dayOfMonth"`
	Timezone        string      `json:"timezone"`
	Scope           BackupScope `json:"scope"`
	Incremental     bool        `json:"incremental"`
	Passphrase      string      `json:"passphrase,omitempty"`
	ClearPassphrase bool        `json:"clearPassphrase,omitempty"`
}

type Setting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type ApprovalRequest struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Requester   string     `json:"requester"`
	Status      string     `json:"status"`
	RequestedAt time.Time  `json:"requestedAt"`
	ExpiresAt   time.Time  `json:"expiresAt"`
	DecidedAt   *time.Time `json:"decidedAt,omitempty"`
}

type NotificationChannel struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Type             string    `json:"type"`
	Enabled          bool      `json:"enabled"`
	URL              string    `json:"url,omitempty"`
	ServerURL        string    `json:"serverUrl,omitempty"`
	Target           string    `json:"target,omitempty"`
	Group            string    `json:"group,omitempty"`
	TargetSummary    string    `json:"targetSummary,omitempty"`
	TokenConfigured  bool      `json:"tokenConfigured"`
	SecretConfigured bool      `json:"secretConfigured"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type NotificationDelivery struct {
	ID          string     `json:"id"`
	ChannelID   string     `json:"channelId"`
	ChannelName string     `json:"channelName"`
	EventType   string     `json:"eventType"`
	Subject     string     `json:"subject,omitempty"`
	Status      string     `json:"status"`
	Attempts    int        `json:"attempts"`
	LastError   string     `json:"lastError,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	SentAt      *time.Time `json:"sentAt,omitempty"`
}
