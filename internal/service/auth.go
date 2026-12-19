package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

type CreateMcpGrantInput struct {
	Name         string   `json:"name"`
	Client       string   `json:"client"`
	Tier         string   `json:"tier"`
	AccountIDs   []string `json:"accountIds"`
	WarningAck   bool     `json:"warningAck"`
	BackupChoice string   `json:"backupChoice"`
}

type McpGrantSecret struct {
	Grant model.McpGrant `json:"grant"`
	Token string         `json:"token"`
}

type CreateApiTokenInput struct {
	Name       string   `json:"name"`
	Scopes     []string `json:"scopes"`
	AccountIDs []string `json:"accountIds"`
}

type ApiTokenSecret struct {
	Token model.ApiToken `json:"tokenRecord"`
	Value string         `json:"value"`
}

func (s *Service) CreateMcpGrant(ctx context.Context, principal model.Principal, input CreateMcpGrantInput) (McpGrantSecret, error) {
	if principal.Kind != "user" {
		return McpGrantSecret{}, apperrors.ErrForbidden
	}
	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Client) == "" {
		return McpGrantSecret{}, apperrors.ErrInvalid
	}
	switch input.Tier {
	case model.TierBasic, model.TierAdvanced, model.TierComplete:
	default:
		return McpGrantSecret{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "tier"})
	}
	if input.Tier == model.TierComplete {
		if !input.WarningAck {
			return McpGrantSecret{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "warningAck"})
		}
		if input.BackupChoice != "created" && input.BackupChoice != "skipped" {
			return McpGrantSecret{}, apperrors.ErrBackupRequired
		}
	}
	accountIDs, err := s.validateAccountSnapshot(ctx, principal, input.AccountIDs)
	if err != nil {
		return McpGrantSecret{}, err
	}
	id, err := security.NewID("mcp")
	if err != nil {
		return McpGrantSecret{}, err
	}
	token, prefix, hash, err := security.NewToken("omx_mcp")
	if err != nil {
		return McpGrantSecret{}, err
	}
	now := s.clock()
	var ack any
	if input.WarningAck {
		ack = formatTime(now)
	}
	_, err = s.store.DB().ExecContext(ctx, `INSERT INTO mcp_grants(id, owner_user_id, name, client, tier, account_ids, token_hash, token_prefix, status, warning_ack_at, backup_choice, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?, ?)`, id, ownerID(principal), input.Name, input.Client, input.Tier, encodeJSON(accountIDs), hash, prefix, ack, input.BackupChoice, formatTime(now))
	if err != nil {
		return McpGrantSecret{}, fmt.Errorf("creating MCP grant: %w", err)
	}
	grant := model.McpGrant{ID: id, Name: input.Name, Client: input.Client, Tier: input.Tier, AccountIDs: accountIDs, TokenPrefix: prefix, Status: "active", BackupChoice: input.BackupChoice, CreatedAt: now}
	if input.WarningAck {
		grant.WarningAckAt = now
	}
	s.audit(ctx, principal, "mcp_grant.create", "mcp_grant", id, "succeeded", "")
	return McpGrantSecret{Grant: grant, Token: token}, nil
}

func (s *Service) validateAccountSnapshot(ctx context.Context, principal model.Principal, requested []string) ([]string, error) {
	if len(requested) == 0 {
		rows, err := s.store.DB().QueryContext(ctx, "SELECT id FROM accounts WHERE owner_user_id = ? ORDER BY created_at", ownerID(principal))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var all []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			all = append(all, id)
		}
		return all, rows.Err()
	}
	result := make([]string, 0, len(requested))
	for _, accountID := range requested {
		var exists int
		if err := s.store.DB().QueryRowContext(ctx, "SELECT 1 FROM accounts WHERE id = ? AND owner_user_id = ?", accountID, ownerID(principal)).Scan(&exists); err != nil {
			return nil, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"accountId": accountID})
		}
		result = append(result, accountID)
	}
	return result, nil
}

func (s *Service) ListMcpGrants(ctx context.Context, principal model.Principal) ([]model.McpGrant, error) {
	if err := s.require(principal, "settings.read"); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, name, client, tier, account_ids, token_prefix, status, warning_ack_at, backup_choice, created_at, last_used_at
		FROM mcp_grants WHERE owner_user_id = ? ORDER BY created_at DESC`, ownerID(principal))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.McpGrant
	for rows.Next() {
		var grant model.McpGrant
		var accounts, created string
		var ack, lastUsed sql.NullString
		if err := rows.Scan(&grant.ID, &grant.Name, &grant.Client, &grant.Tier, &accounts, &grant.TokenPrefix, &grant.Status, &ack, &grant.BackupChoice, &created, &lastUsed); err != nil {
			return nil, err
		}
		grant.AccountIDs = decodeJSON[[]string](accounts)
		grant.CreatedAt = unixTime(created)
		if ack.Valid {
			grant.WarningAckAt = unixTime(ack.String)
		}
		if lastUsed.Valid {
			value := unixTime(lastUsed.String)
			grant.LastUsedAt = &value
		}
		result = append(result, grant)
	}
	return result, rows.Err()
}

func (s *Service) RevokeMcpGrant(ctx context.Context, principal model.Principal, id string) error {
	requestKey := ""
	if principal.Kind != "user" {
		if err := s.require(principal, "governance.write"); err != nil {
			return err
		}
		requestKey = approvalKey(principal, "mcp_grant.revoke", id)
		if err := s.requireApproval(ctx, principal, "mcp_grant.revoke", requestKey,
			"Revoke an MCP connection",
			"An MCP connection with COMPLETE access wants to revoke another MCP connection permanently.",
			`{"grantId":`+strconv.Quote(id)+`}`); err != nil {
			return err
		}
	}
	result, err := s.store.DB().ExecContext(ctx, "UPDATE mcp_grants SET status = 'revoked' WHERE id = ? AND owner_user_id = ? AND status != 'revoked'", id, ownerID(principal))
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return apperrors.ErrNotFound
	}
	s.consumeApproval(ctx, principal, requestKey)
	s.audit(ctx, principal, "mcp_grant.revoke", "mcp_grant", id, "succeeded", "")
	return nil
}

func (s *Service) AuthenticateMcp(ctx context.Context, token string) (model.Principal, error) {
	hash := security.HashToken(token)
	var principal model.Principal
	var tier, accounts string
	err := s.store.DB().QueryRowContext(ctx, "SELECT id, owner_user_id, tier, account_ids FROM mcp_grants WHERE token_hash = ? AND status = 'active'", hash).Scan(&principal.ID, &principal.OwnerID, &tier, &accounts)
	if errors.Is(err, sql.ErrNoRows) {
		return principal, apperrors.ErrUnauthorized
	}
	if err != nil {
		return principal, err
	}
	principal.Kind = "mcp"
	principal.Tier = tier
	principal.Scopes = mcpScopes(tier)
	principal.AccountIDs = make(map[string]bool)
	for _, id := range decodeJSON[[]string](accounts) {
		principal.AccountIDs[id] = true
	}
	principal.Now = s.clock
	_, _ = s.store.DB().ExecContext(ctx, "UPDATE mcp_grants SET last_used_at = ? WHERE id = ?", formatTime(s.clock()), principal.ID)
	return principal, nil
}

func (s *Service) CreateApiToken(ctx context.Context, principal model.Principal, input CreateApiTokenInput) (ApiTokenSecret, error) {
	if principal.Kind != "user" {
		return ApiTokenSecret{}, apperrors.ErrForbidden
	}
	if strings.TrimSpace(input.Name) == "" || len(input.Scopes) == 0 {
		return ApiTokenSecret{}, apperrors.ErrInvalid
	}
	scopes := make([]string, 0, len(input.Scopes))
	seenScopes := make(map[string]bool, len(input.Scopes))
	for _, rawScope := range input.Scopes {
		scope := strings.TrimSpace(rawScope)
		if !automationScopeAllowed(scope) {
			return ApiTokenSecret{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"field": "scopes"})
		}
		if !seenScopes[scope] {
			seenScopes[scope] = true
			scopes = append(scopes, scope)
		}
	}
	accountIDs, err := s.validateAccountSnapshot(ctx, principal, input.AccountIDs)
	if err != nil {
		return ApiTokenSecret{}, err
	}
	id, err := security.NewID("tok")
	if err != nil {
		return ApiTokenSecret{}, err
	}
	value, prefix, hash, err := security.NewToken("omx")
	if err != nil {
		return ApiTokenSecret{}, err
	}
	now := s.clock()
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO api_tokens(id, owner_user_id, name, prefix, scopes, account_ids, token_hash, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'active', ?)`, id, ownerID(principal), input.Name, prefix, encodeJSON(scopes), encodeJSON(accountIDs), hash, formatTime(now)); err != nil {
		return ApiTokenSecret{}, err
	}
	record := model.ApiToken{ID: id, Name: input.Name, Prefix: prefix, Scopes: scopes, AccountIDs: accountIDs, Status: "active", CreatedAt: now}
	return ApiTokenSecret{Token: record, Value: value}, nil
}

func (s *Service) ListApiTokens(ctx context.Context, principal model.Principal) ([]model.ApiToken, error) {
	if err := s.require(principal, "settings.read"); err != nil {
		return nil, err
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, name, prefix, scopes, account_ids, status, created_at, last_used_at
		FROM api_tokens WHERE owner_user_id = ? ORDER BY created_at DESC`, ownerID(principal))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.ApiToken
	for rows.Next() {
		var record model.ApiToken
		var scopes, accounts, created string
		var last sql.NullString
		if err := rows.Scan(&record.ID, &record.Name, &record.Prefix, &scopes, &accounts, &record.Status, &created, &last); err != nil {
			return nil, err
		}
		record.Scopes = decodeJSON[[]string](scopes)
		record.AccountIDs = decodeJSON[[]string](accounts)
		record.CreatedAt = unixTime(created)
		if last.Valid {
			value := unixTime(last.String)
			record.LastUsedAt = &value
		}
		result = append(result, record)
	}
	return result, rows.Err()
}

func (s *Service) AuthenticateApiToken(ctx context.Context, token string) (model.Principal, error) {
	var principal model.Principal
	var scopes, accounts string
	err := s.store.DB().QueryRowContext(ctx, "SELECT id, owner_user_id, scopes, account_ids FROM api_tokens WHERE token_hash = ? AND status = 'active'", security.HashToken(token)).Scan(&principal.ID, &principal.OwnerID, &scopes, &accounts)
	if errors.Is(err, sql.ErrNoRows) {
		return principal, apperrors.ErrUnauthorized
	}
	if err != nil {
		return principal, err
	}
	principal.Kind = "api"
	principal.Scopes = make(map[string]bool)
	for _, scope := range decodeJSON[[]string](scopes) {
		principal.Scopes[scope] = true
	}
	principal.AccountIDs = make(map[string]bool)
	for _, id := range decodeJSON[[]string](accounts) {
		principal.AccountIDs[id] = true
	}
	_, _ = s.store.DB().ExecContext(ctx, "UPDATE api_tokens SET last_used_at = ? WHERE id = ?", formatTime(s.clock()), principal.ID)
	return principal, nil
}

func (s *Service) RevokeApiToken(ctx context.Context, principal model.Principal, id string) error {
	requestKey := ""
	if principal.Kind != "user" {
		if err := s.require(principal, "governance.write"); err != nil {
			return err
		}
		requestKey = approvalKey(principal, "api_token.revoke", id)
		if err := s.requireApproval(ctx, principal, "api_token.revoke", requestKey,
			"Revoke an API token",
			"An MCP connection with COMPLETE access wants to revoke an API token permanently.",
			`{"tokenId":`+strconv.Quote(id)+`}`); err != nil {
			return err
		}
	}
	result, err := s.store.DB().ExecContext(ctx, "UPDATE api_tokens SET status = 'revoked' WHERE id = ? AND owner_user_id = ? AND status != 'revoked'", id, ownerID(principal))
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return apperrors.ErrNotFound
	}
	s.consumeApproval(ctx, principal, requestKey)
	s.audit(ctx, principal, "api_token.revoke", "api_token", id, "succeeded", "")
	return nil
}

func (s *Service) ListAudit(ctx context.Context, principal model.Principal, limit int) ([]model.AuditEvent, error) {
	if err := s.require(principal, "audit.read"); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, actor, action, target_type, target_id, outcome, request_id, created_at
		FROM audit_events WHERE owner_user_id = ? ORDER BY created_at DESC LIMIT ?`, ownerID(principal), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []model.AuditEvent
	for rows.Next() {
		var event model.AuditEvent
		var created string
		if err := rows.Scan(&event.ID, &event.Actor, &event.Action, &event.TargetType, &event.TargetID, &event.Outcome, &event.RequestID, &created); err != nil {
			return nil, err
		}
		event.CreatedAt = unixTime(created)
		result = append(result, event)
	}
	return result, rows.Err()
}

func (s *Service) ProfileUnlocked() bool {
	return time.Now().After(time.Time{})
}
