package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

const (
	initialSyncWindow      = 30 * 24 * time.Hour
	defaultMessagesPerRun  = 1000
	minMessagesPerRun      = 10
	maxMessagesPerRun      = 5000
	messageImportBatchSize = 100
	retryInterval          = 5 * time.Minute
	workerTick             = 4 * time.Second
)

type IMAPConnectionInput struct {
	Name                string `json:"name"`
	Email               string `json:"email"`
	Accent              string `json:"accent,omitempty"`
	SyncCalendar        *bool  `json:"syncCalendar,omitempty"`
	SyncContacts        *bool  `json:"syncContacts,omitempty"`
	SyncIntervalMinutes int    `json:"syncIntervalMinutes"`
	SyncMessageLimit    int    `json:"syncMessageLimit"`
	// ReceiveProtocol selects the incoming mail protocol: "imap" (default)
	// or "pop3". POP3 only downloads the inbox; SMTP is still used to send.
	ReceiveProtocol string `json:"receiveProtocol,omitempty"`
	IMAPHost        string `json:"imapHost"`
	IMAPPort        int    `json:"imapPort"`
	IMAPSecurity    string `json:"imapSecurity"`
	IMAPUsername    string `json:"imapUsername"`
	IMAPPassword    string `json:"imapPassword,omitempty"`
	POP3Host        string `json:"pop3Host,omitempty"`
	POP3Port        int    `json:"pop3Port,omitempty"`
	POP3Security    string `json:"pop3Security,omitempty"`
	POP3Username    string `json:"pop3Username,omitempty"`
	POP3Password    string `json:"pop3Password,omitempty"`
	SMTPHost        string `json:"smtpHost"`
	SMTPPort        int    `json:"smtpPort"`
	SMTPSecurity    string `json:"smtpSecurity"`
	SMTPUsername    string `json:"smtpUsername"`
	SMTPPassword    string `json:"smtpPassword,omitempty"`
	ProxyType       string `json:"proxyType,omitempty"`
	ProxyHost       string `json:"proxyHost,omitempty"`
	ProxyPort       int    `json:"proxyPort,omitempty"`
	ProxyUsername   string `json:"proxyUsername,omitempty"`
	ProxyPassword   string `json:"proxyPassword,omitempty"`
}

type ConnectionTestInput struct {
	AccountID string `json:"accountId,omitempty"`
	IMAPConnectionInput
}

type ConnectionTestResult struct {
	OK    bool `json:"ok"`
	IMAP  bool `json:"imap"`
	POP3  bool `json:"pop3,omitempty"`
	SMTP  bool `json:"smtp"`
	Proxy bool `json:"proxy"`
}

func (s *Service) CreateIMAPAccount(ctx context.Context, principal model.Principal, input IMAPConnectionInput) (model.Account, model.AccountConnection, error) {
	if principal.Kind != "user" {
		return model.Account{}, model.AccountConnection{}, apperrors.ErrForbidden
	}
	normalized, credentials, err := normalizeConnectionInput(input, mailclient.Credentials{}, true)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	if err := rejectMicrosoftPasswordConnection(normalized.config); err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	syncInterval, syncMessageLimit, err := normalizeAccountSyncPolicy(
		input.SyncIntervalMinutes,
		input.SyncMessageLimit,
		defaultMailSyncMinutes,
		defaultMessagesPerRun,
	)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	verifyCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	if err := s.verifyConnection(verifyCtx, normalized, credentials); err != nil {
		return model.Account{}, model.AccountConnection{}, connectionValidationError(err)
	}
	accountID, err := security.NewID("acct")
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	now := s.clock()
	capabilities := []string{"mail"}
	if normalized.receiveProtocol == "imap" {
		capabilities, err = imapCapabilities(normalized.config.IMAP.Host, capabilities, input.SyncCalendar, input.SyncContacts)
		if err != nil {
			return model.Account{}, model.AccountConnection{}, err
		}
	}
	account := model.Account{
		ID: accountID, Provider: "imap", Name: normalized.name, Email: normalized.email,
		Status: "connected", Accent: normalized.accent, Capabilities: capabilities,
		CreatedAt: now, UpdatedAt: now,
	}
	sealed, err := s.sealCredentials(credentials)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("starting IMAP account transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO accounts(id, owner_user_id, provider, name, email, status, accent, capabilities, created_at, updated_at)
		VALUES (?, ?, 'imap', ?, ?, 'connected', ?, ?, ?, ?)`,
		account.ID, ownerID(principal), account.Name, account.Email, account.Accent, encodeJSON(account.Capabilities), formatTime(now), formatTime(now)); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("creating IMAP account: %w", err)
	}
	if err := createStandardAccountData(ctx, tx, account, now); err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO account_connections(
		account_id, imap_host, imap_port, imap_security, imap_username,
		pop3_host, pop3_port, pop3_security, pop3_username,
		smtp_host, smtp_port, smtp_security, smtp_username,
		proxy_type, proxy_host, proxy_port, proxy_username,
		credential_cipher, sync_interval_minutes, sync_message_limit,
		enabled, sync_state, next_sync_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 'idle', ?, ?, ?)`,
		account.ID, normalized.config.IMAP.Host, normalized.config.IMAP.Port, normalized.config.IMAP.Security, normalized.imapUsername,
		normalized.config.POP3.Host, normalized.config.POP3.Port, normalized.config.POP3.Security, normalized.pop3Username,
		normalized.config.SMTP.Host, normalized.config.SMTP.Port, normalized.config.SMTP.Security, normalized.smtpUsername,
		normalized.proxyType, normalized.proxyHost, normalized.proxyPort, normalized.proxyUsername,
		sealed, syncInterval, syncMessageLimit,
		formatTime(now), formatTime(now), formatTime(now)); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("saving IMAP connection: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("committing IMAP account: %w", err)
	}
	connection, err := s.accountConnection(ctx, account.ID)
	if err != nil {
		return account, model.AccountConnection{}, err
	}
	s.audit(ctx, principal, "account.imap.create", "account", account.ID, "succeeded", "")
	s.publish(principal, "account.created", map[string]string{"accountId": account.ID})
	s.requestAccountSync(account.ID)
	return account, connection, nil
}

func (s *Service) GetIMAPConnection(ctx context.Context, principal model.Principal, accountID string) (model.AccountConnection, error) {
	if principal.Kind != "user" {
		return model.AccountConnection{}, apperrors.ErrForbidden
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.AccountConnection{}, err
	}
	return s.accountConnection(ctx, accountID)
}

func (s *Service) TestIMAPConnection(ctx context.Context, principal model.Principal, input ConnectionTestInput) (ConnectionTestResult, error) {
	if principal.Kind != "user" {
		return ConnectionTestResult{}, apperrors.ErrForbidden
	}
	existingCredentials := mailclient.Credentials{}
	if input.AccountID != "" {
		if err := s.requireAccount(ctx, principal, input.AccountID); err != nil {
			return ConnectionTestResult{}, err
		}
		existing, err := s.accountConnection(ctx, input.AccountID)
		if err != nil {
			return ConnectionTestResult{}, err
		}
		credentials, credentialErr := s.openConnectionCredentials(ctx, input.AccountID)
		if credentialErr == nil {
			existingCredentials = credentials
		} else if appErr, ok := apperrors.As(credentialErr); !ok || appErr.Code != "ACCOUNT_DISCONNECTED" {
			return ConnectionTestResult{}, credentialErr
		}
		input.Name = firstNonEmpty(input.Name, "Connection test")
		input.Email = firstNonEmpty(input.Email, "test@example.invalid")
		input.Accent = firstNonEmpty(input.Accent, "#2563d9")
		input.ReceiveProtocol = firstNonEmpty(input.ReceiveProtocol, existing.ReceiveProtocol())
		input.IMAPHost = firstNonEmpty(input.IMAPHost, existing.IMAPHost)
		input.IMAPPort = firstPositive(input.IMAPPort, existing.IMAPPort)
		input.IMAPSecurity = firstNonEmpty(input.IMAPSecurity, existing.IMAPSecurity)
		input.IMAPUsername = firstNonEmpty(input.IMAPUsername, existing.IMAPUsername)
		input.POP3Host = firstNonEmpty(input.POP3Host, existing.POP3Host)
		input.POP3Port = firstPositive(input.POP3Port, existing.POP3Port)
		input.POP3Security = firstNonEmpty(input.POP3Security, existing.POP3Security)
		input.POP3Username = firstNonEmpty(input.POP3Username, existing.POP3Username)
		input.SMTPHost = firstNonEmpty(input.SMTPHost, existing.SMTPHost)
		input.SMTPPort = firstPositive(input.SMTPPort, existing.SMTPPort)
		input.SMTPSecurity = firstNonEmpty(input.SMTPSecurity, existing.SMTPSecurity)
		input.SMTPUsername = firstNonEmpty(input.SMTPUsername, existing.SMTPUsername)
		input.ProxyType = firstNonEmpty(input.ProxyType, existing.ProxyType)
		input.ProxyHost = firstNonEmpty(input.ProxyHost, existing.ProxyHost)
		input.ProxyPort = firstPositive(input.ProxyPort, existing.ProxyPort)
		input.ProxyUsername = firstNonEmpty(input.ProxyUsername, existing.ProxyUsername)
	} else {
		input.Name = firstNonEmpty(input.Name, "Connection test")
		input.Email = firstNonEmpty(input.Email, "test@example.invalid")
		input.Accent = firstNonEmpty(input.Accent, "#2563d9")
	}
	normalized, credentials, err := normalizeConnectionInput(input.IMAPConnectionInput, existingCredentials, input.AccountID == "")
	if err != nil {
		return ConnectionTestResult{}, err
	}
	if err := rejectMicrosoftPasswordConnection(normalized.config); err != nil {
		return ConnectionTestResult{}, err
	}
	verifyCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	if err := s.verifyConnection(verifyCtx, normalized, credentials); err != nil {
		s.audit(ctx, principal, "account.connection.test", "account", firstNonEmpty(input.AccountID, "new"), "failed", "")
		return ConnectionTestResult{}, connectionValidationError(err)
	}
	s.audit(ctx, principal, "account.connection.test", "account", firstNonEmpty(input.AccountID, "new"), "succeeded", "")
	return ConnectionTestResult{
		OK: true, IMAP: normalized.receiveProtocol == "imap", POP3: normalized.receiveProtocol == "pop3",
		SMTP: true, Proxy: credentials.Proxy != nil,
	}, nil
}

func (s *Service) UpdateIMAPConnection(ctx context.Context, principal model.Principal, accountID string, input IMAPConnectionInput) (model.Account, model.AccountConnection, error) {
	if principal.Kind != "user" {
		return model.Account{}, model.AccountConnection{}, apperrors.ErrForbidden
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	account, err := s.accountByID(ctx, accountID)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	if account.Provider != "imap" {
		return model.Account{}, model.AccountConnection{}, apperrors.ErrInvalid
	}
	existing, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	syncInterval, syncMessageLimit, err := normalizeAccountSyncPolicy(
		input.SyncIntervalMinutes,
		input.SyncMessageLimit,
		existing.SyncIntervalMinutes,
		firstPositive(existing.SyncMessageLimit, defaultMessagesPerRun),
	)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	existingCredentials, err := s.openConnectionCredentials(ctx, accountID)
	if err != nil {
		appErr, ok := apperrors.As(err)
		if !ok || appErr.Code != "ACCOUNT_DISCONNECTED" {
			return model.Account{}, model.AccountConnection{}, err
		}
		existingCredentials = mailclient.Credentials{}
	}
	input.Name = firstNonEmpty(input.Name, account.Name)
	input.Email = firstNonEmpty(input.Email, account.Email)
	input.Accent = firstNonEmpty(input.Accent, account.Accent)
	input.ReceiveProtocol = firstNonEmpty(input.ReceiveProtocol, existing.ReceiveProtocol())
	input.IMAPHost = firstNonEmpty(input.IMAPHost, existing.IMAPHost)
	input.IMAPPort = firstPositive(input.IMAPPort, existing.IMAPPort)
	input.IMAPSecurity = firstNonEmpty(input.IMAPSecurity, existing.IMAPSecurity)
	input.IMAPUsername = firstNonEmpty(input.IMAPUsername, existing.IMAPUsername)
	input.POP3Host = firstNonEmpty(input.POP3Host, existing.POP3Host)
	input.POP3Port = firstPositive(input.POP3Port, existing.POP3Port)
	input.POP3Security = firstNonEmpty(input.POP3Security, existing.POP3Security)
	input.POP3Username = firstNonEmpty(input.POP3Username, existing.POP3Username)
	input.SMTPHost = firstNonEmpty(input.SMTPHost, existing.SMTPHost)
	input.SMTPPort = firstPositive(input.SMTPPort, existing.SMTPPort)
	input.SMTPSecurity = firstNonEmpty(input.SMTPSecurity, existing.SMTPSecurity)
	input.SMTPUsername = firstNonEmpty(input.SMTPUsername, existing.SMTPUsername)
	input.ProxyType = firstNonEmpty(input.ProxyType, existing.ProxyType)
	input.ProxyHost = firstNonEmpty(input.ProxyHost, existing.ProxyHost)
	input.ProxyPort = firstPositive(input.ProxyPort, existing.ProxyPort)
	input.ProxyUsername = firstNonEmpty(input.ProxyUsername, existing.ProxyUsername)
	normalized, credentials, err := normalizeConnectionInput(input, existingCredentials, false)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	if err := rejectMicrosoftPasswordConnection(normalized.config); err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	verifyCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	if err := s.verifyConnection(verifyCtx, normalized, credentials); err != nil {
		return model.Account{}, model.AccountConnection{}, connectionValidationError(err)
	}
	sealed, err := s.sealCredentials(credentials)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	now := s.clock()
	capabilities := []string{"mail"}
	if normalized.receiveProtocol == "imap" {
		capabilities, err = imapCapabilities(
			normalized.config.IMAP.Host, account.Capabilities, input.SyncCalendar, input.SyncContacts,
		)
		if err != nil {
			return model.Account{}, model.AccountConnection{}, err
		}
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("starting connection update: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET provider = 'imap', name = ?, email = ?, accent = ?, capabilities = ?, status = 'connected', updated_at = ? WHERE id = ?`,
		normalized.name, normalized.email, normalized.accent, encodeJSON(capabilities), formatTime(now), accountID); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("updating account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE account_connections SET
		imap_host = ?, imap_port = ?, imap_security = ?, imap_username = ?,
		pop3_host = ?, pop3_port = ?, pop3_security = ?, pop3_username = ?,
		smtp_host = ?, smtp_port = ?, smtp_security = ?, smtp_username = ?,
		auth_type = 'password', oauth_provider = '', oauth_expires_at = NULL,
		proxy_type = ?, proxy_host = ?, proxy_port = ?, proxy_username = ?,
		sync_interval_minutes = ?, sync_message_limit = ?,
		credential_cipher = ?, enabled = 1, sync_state = 'idle', last_sync_error = '',
		next_sync_at = ?, updated_at = ? WHERE account_id = ?`,
		normalized.config.IMAP.Host, normalized.config.IMAP.Port, normalized.config.IMAP.Security, normalized.imapUsername,
		normalized.config.POP3.Host, normalized.config.POP3.Port, normalized.config.POP3.Security, normalized.pop3Username,
		normalized.config.SMTP.Host, normalized.config.SMTP.Port, normalized.config.SMTP.Security, normalized.smtpUsername,
		normalized.proxyType, normalized.proxyHost, normalized.proxyPort, normalized.proxyUsername,
		syncInterval, syncMessageLimit,
		sealed, formatTime(now), formatTime(now), accountID); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("updating connection: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return model.Account{}, model.AccountConnection{}, fmt.Errorf("committing connection update: %w", err)
	}
	updatedAccount, err := s.accountByID(ctx, accountID)
	if err != nil {
		return model.Account{}, model.AccountConnection{}, err
	}
	connection, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return updatedAccount, model.AccountConnection{}, err
	}
	s.audit(ctx, principal, "account.imap.update", "account", accountID, "succeeded", "")
	s.publish(principal, "account.updated", map[string]string{"accountId": accountID})
	s.requestAccountSync(accountID)
	return updatedAccount, connection, nil
}

func normalizeAccountSyncPolicy(
	intervalMinutes, messageLimit int,
	fallbackInterval, fallbackLimit int,
) (int, int, error) {
	if intervalMinutes == 0 {
		intervalMinutes = fallbackInterval
	}
	if intervalMinutes != 0 && (intervalMinutes < minMailSyncMinutes || intervalMinutes > maxMailSyncMinutes) {
		return 0, 0, invalidField("syncIntervalMinutes", "Use 1 to 1440 minutes for the sync interval.")
	}
	if messageLimit == 0 {
		messageLimit = fallbackLimit
	}
	if messageLimit == 0 {
		messageLimit = defaultMessagesPerRun
	}
	if messageLimit < minMessagesPerRun || messageLimit > maxMessagesPerRun {
		return 0, 0, invalidField("syncMessageLimit", "Use 10 to 5000 messages for each sync.")
	}
	return intervalMinutes, messageLimit, nil
}

func imapCapabilities(host string, existing []string, syncCalendar, syncContacts *bool) ([]string, error) {
	calendar := containsString(existing, "calendar")
	contacts := containsString(existing, "contacts")
	supported := imapSupportsDAV(host)
	if syncCalendar != nil {
		if *syncCalendar && !supported {
			return nil, invalidField("syncCalendar", "Calendar synchronization is not available for this IMAP provider.")
		}
		calendar = *syncCalendar
	}
	if syncContacts != nil {
		if *syncContacts && !supported {
			return nil, invalidField("syncContacts", "Contact synchronization is not available for this IMAP provider.")
		}
		contacts = *syncContacts
	}
	capabilities := []string{"mail"}
	if calendar && supported {
		capabilities = append(capabilities, "calendar")
	}
	if contacts && supported {
		capabilities = append(capabilities, "contacts")
	}
	return capabilities, nil
}

func (s *Service) DisconnectIMAPAccount(ctx context.Context, principal model.Principal, accountID string) (model.AccountConnection, error) {
	if principal.Kind != "user" {
		return model.AccountConnection{}, apperrors.ErrForbidden
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.AccountConnection{}, err
	}
	account, err := s.accountByID(ctx, accountID)
	if err != nil {
		return model.AccountConnection{}, err
	}
	if account.Provider != "imap" && account.Provider != "microsoft" {
		return model.AccountConnection{}, apperrors.ErrInvalid
	}
	now := formatTime(s.clock())
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.AccountConnection{}, fmt.Errorf("starting disconnect: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE account_connections SET credential_cipher = X'', enabled = 0,
		sync_state = 'disconnected', last_sync_error = '', next_sync_at = NULL, updated_at = ? WHERE account_id = ?`, now, accountID)
	if err != nil {
		return model.AccountConnection{}, fmt.Errorf("disconnecting account: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return model.AccountConnection{}, apperrors.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET status = 'disconnected', updated_at = ? WHERE id = ?", now, accountID); err != nil {
		return model.AccountConnection{}, fmt.Errorf("updating disconnected account: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return model.AccountConnection{}, fmt.Errorf("committing disconnect: %w", err)
	}
	connection, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return connection, err
	}
	s.audit(ctx, principal, "account.imap.disconnect", "account", accountID, "succeeded", "")
	s.publish(principal, "account.updated", map[string]string{"accountId": accountID})
	return connection, nil
}

func (s *Service) RequestAccountSync(ctx context.Context, principal model.Principal, accountID string) (model.AccountConnection, error) {
	if principal.Kind != "user" {
		return model.AccountConnection{}, apperrors.ErrForbidden
	}
	if err := s.requireAccount(ctx, principal, accountID); err != nil {
		return model.AccountConnection{}, err
	}
	connection, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return model.AccountConnection{}, err
	}
	if !connection.Enabled {
		return model.AccountConnection{}, apperrors.New(409, "ACCOUNT_DISCONNECTED", "Reconnect this account before syncing.")
	}
	if err := s.enqueueSync(ctx, accountID); err != nil {
		return model.AccountConnection{}, err
	}
	s.audit(ctx, principal, "account.sync.request", "account", accountID, "queued", "")
	s.publish(principal, "account.sync", map[string]string{"accountId": accountID})
	return connection, nil
}

func (s *Service) accountConnection(ctx context.Context, accountID string) (model.AccountConnection, error) {
	var connection model.AccountConnection
	var enabled int
	var lastSync, nextSync, oauthExpires sql.NullString
	var created, updated string
	err := s.store.DB().QueryRowContext(ctx, `SELECT account_id, enabled,
		imap_host, imap_port, imap_security, imap_username,
		pop3_host, pop3_port, pop3_security, pop3_username,
		smtp_host, smtp_port, smtp_security, smtp_username,
		auth_type, oauth_provider, oauth_expires_at,
		proxy_type, proxy_host, proxy_port, proxy_username,
		sync_interval_minutes, sync_message_limit, delete_behavior,
		sync_state, last_sync_at, last_sync_error, next_sync_at, created_at, updated_at
		FROM account_connections WHERE account_id = ?`, accountID).Scan(
		&connection.AccountID, &enabled,
		&connection.IMAPHost, &connection.IMAPPort, &connection.IMAPSecurity, &connection.IMAPUsername,
		&connection.POP3Host, &connection.POP3Port, &connection.POP3Security, &connection.POP3Username,
		&connection.SMTPHost, &connection.SMTPPort, &connection.SMTPSecurity, &connection.SMTPUsername,
		&connection.AuthType, &connection.OAuthProvider, &oauthExpires,
		&connection.ProxyType, &connection.ProxyHost, &connection.ProxyPort, &connection.ProxyUsername,
		&connection.SyncIntervalMinutes, &connection.SyncMessageLimit, &connection.DeleteBehavior,
		&connection.SyncState, &lastSync, &connection.LastSyncError, &nextSync, &created, &updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return connection, apperrors.ErrNotFound
	}
	if err != nil {
		return connection, fmt.Errorf("loading account connection: %w", err)
	}
	connection.Enabled = enabled != 0
	if lastSync.Valid && lastSync.String != "" {
		value := unixTime(lastSync.String)
		connection.LastSyncAt = &value
	}
	if oauthExpires.Valid && oauthExpires.String != "" {
		value := unixTime(oauthExpires.String)
		connection.OAuthExpiresAt = &value
	}
	if nextSync.Valid && nextSync.String != "" {
		value := unixTime(nextSync.String)
		connection.NextSyncAt = &value
	}
	connection.CreatedAt = unixTime(created)
	connection.UpdatedAt = unixTime(updated)
	return connection, nil
}

type normalizedConnectionInput struct {
	name            string
	email           string
	accent          string
	receiveProtocol string
	config          mailclient.Config
	imapUsername    string
	pop3Username    string
	smtpUsername    string
	proxyType       string
	proxyHost       string
	proxyPort       int
	proxyUsername   string
}

func normalizeConnectionInput(input IMAPConnectionInput, existing mailclient.Credentials, creating bool) (normalizedConnectionInput, mailclient.Credentials, error) {
	result := normalizedConnectionInput{
		name: strings.TrimSpace(input.Name), email: strings.TrimSpace(input.Email), accent: strings.TrimSpace(input.Accent),
	}
	if result.name == "" || len(result.name) > 120 {
		return result, mailclient.Credentials{}, invalidField("name", "Enter a display name.")
	}
	parsedAddress, err := mail.ParseAddress(result.email)
	if err != nil || parsedAddress.Address != result.email || len(result.email) > 320 {
		return result, mailclient.Credentials{}, invalidField("email", "Enter a valid email address.")
	}
	if result.accent == "" {
		result.accent = "#2563d9"
	}
	if !validColour(result.accent) {
		return result, mailclient.Credentials{}, invalidField("accent", "Choose a valid accent colour.")
	}
	protocol := strings.ToLower(strings.TrimSpace(input.ReceiveProtocol))
	if protocol == "" {
		protocol = "imap"
	}
	if protocol != "imap" && protocol != "pop3" {
		return result, mailclient.Credentials{}, invalidField("receiveProtocol", "Choose IMAP or POP3 for receiving mail.")
	}
	result.receiveProtocol = protocol

	smtpSecurity := strings.ToLower(strings.TrimSpace(input.SMTPSecurity))
	smtpPort := input.SMTPPort
	if smtpPort == 0 {
		if smtpSecurity == mailclient.SecuritySTARTTLS {
			smtpPort = 587
		} else {
			smtpPort = 465
		}
	}
	result.config = mailclient.Config{
		SMTP: mailclient.Endpoint{Host: strings.ToLower(strings.TrimSpace(input.SMTPHost)), Port: smtpPort, Security: smtpSecurity},
	}
	if err := validateEndpoint("smtp", result.config.SMTP); err != nil {
		return result, mailclient.Credentials{}, err
	}

	credentials := mailclient.Credentials{}
	incomingUsername := ""
	incomingPassword := ""
	incomingPasswordInput := ""
	if protocol == "pop3" {
		pop3Security := strings.ToLower(strings.TrimSpace(input.POP3Security))
		pop3Port := input.POP3Port
		if pop3Port == 0 {
			if pop3Security == mailclient.SecuritySTARTTLS {
				pop3Port = 110
			} else {
				pop3Port = 995
			}
		}
		result.config.POP3 = mailclient.Endpoint{
			Host: strings.ToLower(strings.TrimSpace(input.POP3Host)), Port: pop3Port, Security: pop3Security,
		}
		if err := validateEndpoint("pop3", result.config.POP3); err != nil {
			return result, mailclient.Credentials{}, err
		}
		result.pop3Username = strings.TrimSpace(input.POP3Username)
		if result.pop3Username == "" || len(result.pop3Username) > 320 {
			return result, mailclient.Credentials{}, invalidField("pop3Username", "Enter the POP3 username.")
		}
		incomingUsername = result.pop3Username
		incomingPasswordInput = input.POP3Password
		incomingPassword = input.POP3Password
		if incomingPassword == "" {
			incomingPassword = existing.POP3Password
		}
		if isGmailPOPHost(result.config.POP3.Host) {
			incomingPasswordInput = normalizeGoogleAppPassword(incomingPasswordInput)
			incomingPassword = normalizeGoogleAppPassword(incomingPassword)
			if incomingPassword == "" {
				incomingPassword = normalizeGoogleAppPassword(existing.POP3Password)
			}
		}
		if strings.TrimSpace(incomingPassword) == "" && (creating || incomingPasswordInput != "" || strings.TrimSpace(existing.POP3Password) == "") {
			return result, mailclient.Credentials{}, invalidField("pop3Password", "Enter the POP3 password or authorization code.")
		}
		if isGmailPOPHost(result.config.POP3.Host) && len(incomingPassword) != 16 {
			return result, mailclient.Credentials{}, invalidField("pop3Password", "Enter the 16-character Google app password.")
		}
		if len(incomingPassword) > 4096 {
			return result, mailclient.Credentials{}, apperrors.ErrInvalid
		}
		credentials.POP3Username = result.pop3Username
		credentials.POP3Password = incomingPassword
	} else {
		imapSecurity := strings.ToLower(strings.TrimSpace(input.IMAPSecurity))
		imapPort := input.IMAPPort
		if imapPort == 0 {
			if imapSecurity == mailclient.SecuritySTARTTLS {
				imapPort = 143
			} else {
				imapPort = 993
			}
		}
		result.config.IMAP = mailclient.Endpoint{
			Host: strings.ToLower(strings.TrimSpace(input.IMAPHost)), Port: imapPort, Security: imapSecurity,
		}
		if err := validateEndpoint("imap", result.config.IMAP); err != nil {
			return result, mailclient.Credentials{}, err
		}
		result.imapUsername = strings.TrimSpace(input.IMAPUsername)
		if result.imapUsername == "" || len(result.imapUsername) > 320 {
			return result, mailclient.Credentials{}, invalidField("imapUsername", "Enter the IMAP username.")
		}
		incomingUsername = result.imapUsername
		incomingPasswordInput = input.IMAPPassword
		incomingPassword = input.IMAPPassword
		if incomingPassword == "" {
			incomingPassword = existing.IMAPPassword
		}
		gmailIMAP := isGmailIMAPHost(result.config.IMAP.Host)
		if gmailIMAP {
			incomingPasswordInput = normalizeGoogleAppPassword(incomingPasswordInput)
			incomingPassword = normalizeGoogleAppPassword(incomingPassword)
			if incomingPassword == "" {
				incomingPassword = normalizeGoogleAppPassword(existing.IMAPPassword)
			}
		}
		if strings.TrimSpace(incomingPassword) == "" && (creating || incomingPasswordInput != "" || strings.TrimSpace(existing.IMAPPassword) == "") {
			return result, mailclient.Credentials{}, invalidField("imapPassword", "Enter an app password or mail password.")
		}
		if gmailIMAP && len(incomingPassword) != 16 {
			return result, mailclient.Credentials{}, invalidField("imapPassword", "Enter the 16-character Google app password.")
		}
		if len(incomingPassword) > 4096 {
			return result, mailclient.Credentials{}, apperrors.ErrInvalid
		}
		credentials.IMAPUsername = result.imapUsername
		credentials.IMAPPassword = incomingPassword
	}
	result.smtpUsername = strings.TrimSpace(input.SMTPUsername)
	if result.smtpUsername == "" {
		result.smtpUsername = incomingUsername
	}
	if len(result.smtpUsername) > 320 {
		return result, mailclient.Credentials{}, invalidField("smtpUsername", "The SMTP username is too long.")
	}
	smtpPassword := input.SMTPPassword
	if smtpPassword == "" {
		if incomingPasswordInput != "" && result.smtpUsername == incomingUsername {
			smtpPassword = incomingPasswordInput
		} else {
			smtpPassword = existing.SMTPPassword
		}
	}
	gmailSMTP := isGmailPOPHost(result.config.POP3.Host) || isGmailIMAPHost(result.config.IMAP.Host)
	if gmailSMTP {
		smtpPassword = normalizeGoogleAppPassword(smtpPassword)
	}
	if strings.TrimSpace(smtpPassword) == "" && (creating || input.SMTPPassword != "" || incomingPasswordInput != "" || strings.TrimSpace(existing.SMTPPassword) == "") {
		return result, mailclient.Credentials{}, invalidField("smtpPassword", "Enter the SMTP password.")
	}
	if gmailSMTP && len(smtpPassword) != 16 {
		return result, mailclient.Credentials{}, invalidField("smtpPassword", "Enter the 16-character Google app password.")
	}
	if len(smtpPassword) > 4096 {
		return result, mailclient.Credentials{}, apperrors.ErrInvalid
	}
	credentials.SMTPUsername = result.smtpUsername
	credentials.SMTPPassword = smtpPassword
	proxy, err := normalizeProxyConfig(input.ProxyType, input.ProxyHost, input.ProxyPort, input.ProxyUsername, input.ProxyPassword, existing.Proxy)
	if err != nil {
		return result, mailclient.Credentials{}, err
	}
	if proxy != nil {
		result.proxyType, result.proxyHost, result.proxyPort, result.proxyUsername = proxy.Type, proxy.Host, proxy.Port, proxy.Username
		credentials.Proxy = proxy
	}
	return result, credentials, nil
}

func normalizeProxyConfig(proxyType, host string, port int, username, password string, existing *mailclient.ProxyConfig) (*mailclient.ProxyConfig, error) {
	proxyType = strings.ToLower(strings.TrimSpace(proxyType))
	if proxyType == "" || proxyType == "direct" {
		return nil, nil
	}
	if proxyType != "socks5" && proxyType != "http" {
		return nil, invalidField("proxyType", "Choose SOCKS5 or HTTP CONNECT.")
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if port == 0 {
		port = 1080
		if proxyType == "http" {
			port = 8080
		}
	}
	if err := validateEndpoint("proxy", mailclient.Endpoint{
		Host: host, Port: port, Security: mailclient.SecurityTLS,
	}); err != nil {
		return nil, err
	}
	username = strings.TrimSpace(username)
	if len(username) > 320 || len(password) > 4096 {
		return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "proxy"})
	}
	if password == "" && existing != nil && existing.Type == proxyType &&
		existing.Host == host && existing.Port == port && existing.Username == username {
		password = existing.Password
	}
	return &mailclient.ProxyConfig{
		Type: proxyType, Host: host, Port: port, Username: username, Password: password,
	}, nil
}

func validateEndpoint(stage string, endpoint mailclient.Endpoint) error {
	if endpoint.Port < 1 || endpoint.Port > 65535 {
		return invalidField(stage+"Port", "Enter a port between 1 and 65535.")
	}
	if endpoint.Security != mailclient.SecurityTLS && endpoint.Security != mailclient.SecuritySTARTTLS {
		return invalidField(stage+"Security", "Choose TLS or STARTTLS.")
	}
	if endpoint.Host == "" || len(endpoint.Host) > 253 || strings.ContainsAny(endpoint.Host, " /\\:@\t\r\n") {
		return invalidField(stage+"Host", "Enter a valid server hostname.")
	}
	if net.ParseIP(endpoint.Host) == nil {
		labels := strings.Split(endpoint.Host, ".")
		for _, label := range labels {
			if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				return invalidField(stage+"Host", "Enter a valid server hostname.")
			}
			for _, char := range label {
				if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
					return invalidField(stage+"Host", "Enter a valid server hostname.")
				}
			}
		}
	}
	return nil
}

func isGmailPOPHost(host string) bool {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), ".")) {
	case "pop.gmail.com", "pop.googlemail.com":
		return true
	default:
		return false
	}
}

func isGmailIMAPHost(host string) bool {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), ".")) {
	case "imap.gmail.com", "imap.googlemail.com":
		return true
	default:
		return false
	}
}

func rejectMicrosoftPasswordConnection(config mailclient.Config) error {
	for _, endpoint := range []mailclient.Endpoint{config.IMAP, config.POP3, config.SMTP} {
		if isMicrosoftPasswordHost(endpoint.Host) {
			return apperrors.WithDetails(
				apperrors.New(
					422,
					"MICROSOFT_OAUTH_REQUIRED",
					"Microsoft 365 / Outlook mailboxes must sign in with Microsoft authorization.",
				),
				map[string]string{"field": "provider"},
			)
		}
	}
	return nil
}

func isMicrosoftPasswordHost(host string) bool {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), ".")) {
	case "outlook.office365.com",
		"outlook.office.com",
		"imap-mail.outlook.com",
		"pop-mail.outlook.com",
		"smtp.office365.com",
		"smtp-mail.outlook.com",
		"smtp.office.com":
		return true
	default:
		return false
	}
}

func normalizeGoogleAppPassword(value string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) {
			return -1
		}
		return char
	}, value)
}

func (s *Service) verifyConnection(ctx context.Context, normalized normalizedConnectionInput, credentials mailclient.Credentials) error {
	if normalized.receiveProtocol == "pop3" {
		return s.mailBackend.VerifyPOP3(ctx, normalized.config, credentials)
	}
	return s.mailBackend.Verify(ctx, normalized.config, credentials)
}

func connectionValidationError(err error) error {
	field := "connection"
	var stageErr *mailclient.StageError
	if errors.As(err, &stageErr) && (stageErr.Stage == "imap" || stageErr.Stage == "pop3" || stageErr.Stage == "smtp") {
		field = stageErr.Stage
	}
	message := "The mail server rejected the connection settings or credentials."
	if field == "imap" {
		message = "The IMAP server rejected the connection settings or credentials."
	} else if field == "pop3" {
		message = "The POP3 server rejected the connection settings or credentials."
	} else if field == "smtp" {
		message = "The SMTP server rejected the connection settings or credentials."
	}
	return apperrors.WithDetails(apperrors.New(422, "MAIL_CONNECTION_FAILED", message), map[string]string{"field": field})
}

func invalidField(field, message string) error {
	return apperrors.WithDetails(apperrors.New(422, "VALIDATION_ERROR", message), map[string]string{"field": field})
}

func validColour(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(value[1:], 16, 24)
	return err == nil
}

func (s *Service) sealCredentials(credentials mailclient.Credentials) ([]byte, error) {
	plaintext, err := json.Marshal(credentials)
	if err != nil {
		return nil, fmt.Errorf("encoding account credentials: %w", err)
	}
	sealed, err := s.store.SealSecret(plaintext)
	if err != nil {
		return nil, fmt.Errorf("sealing account credentials: %w", err)
	}
	return sealed, nil
}

func (s *Service) openConnectionCredentials(ctx context.Context, accountID string) (mailclient.Credentials, error) {
	credentials, err := s.openStoredCredentials(ctx, accountID)
	if err != nil {
		return mailclient.Credentials{}, err
	}
	return s.ensureFreshOAuthCredentials(ctx, accountID, credentials)
}

func (s *Service) openStoredCredentials(ctx context.Context, accountID string) (mailclient.Credentials, error) {
	var sealed []byte
	if err := s.store.DB().QueryRowContext(ctx, "SELECT credential_cipher FROM account_connections WHERE account_id = ?", accountID).Scan(&sealed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return mailclient.Credentials{}, apperrors.ErrNotFound
		}
		return mailclient.Credentials{}, fmt.Errorf("loading account credentials: %w", err)
	}
	if len(sealed) == 0 {
		return mailclient.Credentials{}, apperrors.New(409, "ACCOUNT_DISCONNECTED", "Reconnect this account before using it.")
	}
	plaintext, err := s.store.OpenSecret(sealed)
	if err != nil {
		return mailclient.Credentials{}, fmt.Errorf("opening account credentials: %w", err)
	}
	var credentials mailclient.Credentials
	if err := json.Unmarshal(plaintext, &credentials); err != nil {
		return mailclient.Credentials{}, fmt.Errorf("decoding account credentials: %w", err)
	}
	return credentials, nil
}

func (s *Service) connectionRuntime(ctx context.Context, accountID string) (model.AccountConnection, mailclient.Config, mailclient.Credentials, error) {
	connection, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return connection, mailclient.Config{}, mailclient.Credentials{}, err
	}
	config := mailclient.Config{
		IMAP: mailclient.Endpoint{Host: connection.IMAPHost, Port: connection.IMAPPort, Security: connection.IMAPSecurity},
		POP3: mailclient.Endpoint{Host: connection.POP3Host, Port: connection.POP3Port, Security: connection.POP3Security},
		SMTP: mailclient.Endpoint{Host: connection.SMTPHost, Port: connection.SMTPPort, Security: connection.SMTPSecurity},
	}
	credentials, err := s.openConnectionCredentials(ctx, accountID)
	return connection, config, credentials, err
}

func (s *Service) requestAccountSync(accountID string) {
	select {
	case s.syncRequests <- accountID:
	default:
	}
	s.signalWorker()
}

func (s *Service) enqueueSync(ctx context.Context, accountID string) error {
	_, err := s.store.DB().ExecContext(ctx, `UPDATE account_connections SET next_sync_at = ?, updated_at = ? WHERE account_id = ? AND enabled = 1`,
		formatTime(s.clock()), formatTime(s.clock()), accountID)
	if err != nil {
		return fmt.Errorf("scheduling account sync: %w", err)
	}
	s.requestAccountSync(accountID)
	return nil
}

func (s *Service) signalWorker() {
	select {
	case s.progressSignal <- struct{}{}:
	default:
	}
}

func (s *Service) runMailWorker(ctx context.Context) {
	s.recoverInterruptedMailWork(ctx)
	s.runWorkerCycle(ctx)
	ticker := time.NewTicker(workerTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case accountID := <-s.syncRequests:
			syncCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
			s.syncAccountByID(syncCtx, accountID, true)
			cancel()
		case <-s.progressSignal:
			s.runWorkerCycle(ctx)
		case <-ticker.C:
			s.runWorkerCycle(ctx)
		}
	}
}

func (s *Service) runWorkerCycle(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	s.ensureAccountWatchers(parent)
	s.processOutbox(ctx)
	s.processMailOperations(ctx)
	s.processMailDeletions(ctx)
	s.syncDueAccounts(ctx)
}

func (s *Service) ensureAccountWatchers(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT ac.account_id FROM account_connections ac
		JOIN accounts a ON a.id = ac.account_id WHERE ac.enabled = 1 AND a.provider <> 'local' AND ac.pop3_host = ''`)
	if err != nil {
		return
	}
	wanted := make(map[string]bool)
	for rows.Next() {
		var accountID string
		if err := rows.Scan(&accountID); err == nil {
			wanted[accountID] = true
		}
	}
	_ = rows.Close()
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	for accountID, cancel := range s.watchers {
		if !wanted[accountID] {
			cancel()
			delete(s.watchers, accountID)
		}
	}
	for accountID := range wanted {
		if _, exists := s.watchers[accountID]; exists {
			continue
		}
		watchCtx, cancel := context.WithCancel(ctx)
		s.watchers[accountID] = cancel
		s.workerWait.Add(1)
		go func(id string) {
			defer s.workerWait.Done()
			s.watchAccountMailbox(watchCtx, id)
		}(accountID)
	}
}

func (s *Service) watchAccountMailbox(ctx context.Context, accountID string) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		var remoteName string
		err := s.store.DB().QueryRowContext(ctx, `SELECT mf.remote_name FROM mailbox_folders mf
			JOIN folders f ON f.id = mf.folder_id
			WHERE f.account_id = ? AND f.role = 'inbox' LIMIT 1`, accountID).Scan(&remoteName)
		if err != nil || remoteName == "" {
			if !waitForWatcher(ctx, 5*time.Second) {
				return
			}
			continue
		}
		connection, config, credentials, runtimeErr := s.connectionRuntime(ctx, accountID)
		if runtimeErr != nil || !connection.Enabled {
			if !waitForWatcher(ctx, 20*time.Second) {
				return
			}
			continue
		}
		arrived, watchErr := s.mailBackend.WaitForMail(ctx, config.IMAP, credentials, remoteName)
		if ctx.Err() != nil {
			return
		}
		if watchErr == nil {
			if arrived {
				s.requestAccountSync(accountID)
				backoff = 5 * time.Second
			}
			if !waitForWatcher(ctx, time.Second) {
				return
			}
			continue
		}
		if !waitForWatcher(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, 2*time.Minute)
	}
}

func waitForWatcher(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *Service) recoverInterruptedMailWork(ctx context.Context) {
	now := formatTime(s.clock())
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE outbox SET status = 'unknown',
		error = 'Delivery could not be confirmed after an interruption. Check Sent before sending again.',
		next_attempt_at = NULL, updated_at = ? WHERE status = 'sending'`, now)
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE mail_operations SET status = 'pending', next_attempt_at = ?, updated_at = ? WHERE status = 'running'`,
		now, now)
}

func (s *Service) syncDueAccounts(ctx context.Context) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT account_id FROM account_connections
		WHERE enabled = 1 AND (next_sync_at IS NULL OR next_sync_at <= ?) ORDER BY updated_at LIMIT 10`, formatTime(s.clock()))
	if err != nil {
		return
	}
	defer rows.Close()
	var accountIDs []string
	for rows.Next() {
		var accountID string
		if err := rows.Scan(&accountID); err == nil {
			accountIDs = append(accountIDs, accountID)
		}
	}
	for _, accountID := range accountIDs {
		if ctx.Err() != nil {
			return
		}
		s.syncAccountByID(ctx, accountID, false)
	}
}

func createStandardAccountData(ctx context.Context, tx *sql.Tx, account model.Account, now time.Time) error {
	standardFolders := []struct{ name, role string }{
		{"Inbox", "inbox"}, {"Sent", "sent"}, {"Drafts", "drafts"},
		{"Archive", "archive"}, {"Junk", "junk"}, {"Trash", "trash"},
	}
	for _, folder := range standardFolders {
		folderID, err := security.NewID("fld")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO folders(id, account_id, name, role) VALUES (?, ?, ?, ?)`,
			folderID, account.ID, folder.name, folder.role); err != nil {
			return fmt.Errorf("creating folder: %w", err)
		}
	}
	for table, prefix := range map[string]string{"calendars": "cal", "address_books": "book", "task_lists": "list"} {
		itemID, err := security.NewID(prefix)
		if err != nil {
			return err
		}
		var query string
		switch table {
		case "calendars":
			query = "INSERT INTO calendars(id, account_id, name, color, is_primary) VALUES (?, ?, ?, '#2563d9', 1)"
		case "address_books":
			query = "INSERT INTO address_books(id, account_id, name) VALUES (?, ?, ?)"
		default:
			query = "INSERT INTO task_lists(id, account_id, name) VALUES (?, ?, ?)"
		}
		if _, err := tx.ExecContext(ctx, query, itemID, account.ID, account.Name); err != nil {
			return fmt.Errorf("creating %s: %w", table, err)
		}
	}
	_ = now
	return nil
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func firstPositive(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
