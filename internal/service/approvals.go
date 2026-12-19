package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
)

func (s *Service) ListApprovals(ctx context.Context, principal model.Principal) ([]model.ApprovalRequest, error) {
	if principal.Kind != "user" {
		return nil, apperrors.ErrForbidden
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, kind, title, description, requester, status, requested_at, expires_at, decided_at
		FROM approvals WHERE owner_user_id = ? ORDER BY CASE status WHEN 'pending' THEN 0 ELSE 1 END, requested_at DESC LIMIT 100`, ownerID(principal))
	if err != nil {
		return nil, fmt.Errorf("listing approvals: %w", err)
	}
	defer rows.Close()
	var result []model.ApprovalRequest
	for rows.Next() {
		var request model.ApprovalRequest
		var requested, expires string
		var decided sql.NullString
		if err := rows.Scan(&request.ID, &request.Kind, &request.Title, &request.Description, &request.Requester, &request.Status, &requested, &expires, &decided); err != nil {
			return nil, err
		}
		request.RequestedAt = unixTime(requested)
		request.ExpiresAt = unixTime(expires)
		if decided.Valid {
			value := unixTime(decided.String)
			request.DecidedAt = &value
		}
		if request.Status == "pending" && request.ExpiresAt.Before(s.clock()) {
			request.Status = "expired"
		}
		result = append(result, request)
	}
	if result == nil {
		result = []model.ApprovalRequest{}
	}
	return result, rows.Err()
}

func (s *Service) DecideApproval(ctx context.Context, principal model.Principal, id string, approve bool) (model.ApprovalRequest, error) {
	if principal.Kind != "user" {
		return model.ApprovalRequest{}, apperrors.ErrForbidden
	}
	now := s.clock()
	status := "denied"
	if approve {
		status = "approved"
	}
	result, err := s.store.DB().ExecContext(ctx, `UPDATE approvals SET status = ?, decided_at = ?
		WHERE id = ? AND owner_user_id = ? AND status = 'pending' AND expires_at > ?`, status, formatTime(now), id, ownerID(principal), formatTime(now))
	if err != nil {
		return model.ApprovalRequest{}, fmt.Errorf("deciding approval: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return model.ApprovalRequest{}, apperrors.New(409, "APPROVAL_NOT_PENDING", "This request was already decided or has expired.")
	}
	s.audit(ctx, principal, "approval."+status, "approval", id, "succeeded", "")
	s.publish(principal, "approval.decided", map[string]any{"approvalId": id, "status": status})
	return s.approvalByID(ctx, principal, id)
}

func (s *Service) approvalByID(ctx context.Context, principal model.Principal, id string) (model.ApprovalRequest, error) {
	var request model.ApprovalRequest
	var requested, expires string
	var decided sql.NullString
	err := s.store.DB().QueryRowContext(ctx, `SELECT id, kind, title, description, requester, status, requested_at, expires_at, decided_at
		FROM approvals WHERE id = ? AND owner_user_id = ?`, id, ownerID(principal)).
		Scan(&request.ID, &request.Kind, &request.Title, &request.Description, &request.Requester, &request.Status, &requested, &expires, &decided)
	if errors.Is(err, sql.ErrNoRows) {
		return request, apperrors.ErrNotFound
	}
	if err != nil {
		return request, err
	}
	request.RequestedAt = unixTime(requested)
	request.ExpiresAt = unixTime(expires)
	if decided.Valid {
		value := unixTime(decided.String)
		request.DecidedAt = &value
	}
	return request, nil
}

func approvalKey(principal model.Principal, kind, key string, parts ...string) string {
	material := principal.Kind + ":" + principal.ID + ":" + kind + ":" + key
	for _, part := range parts {
		material += ":" + part
	}
	sum := sha256.Sum256([]byte(material))
	return hex.EncodeToString(sum[:])
}

type sendApprovalAttachment struct {
	Filename string `json:"filename"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}

func (s *Service) requireSendApproval(ctx context.Context, principal model.Principal, input SendInput, attachments []decodedAttachment) error {
	if principal.Kind != "mcp" {
		return nil
	}
	requestKey := approvalKey(principal, "mail.send", input.IdempotencyKey, hashSend(input))
	metadata := make([]sendApprovalAttachment, 0, len(attachments))
	for _, attachment := range attachments {
		metadata = append(metadata, sendApprovalAttachment{
			Filename: attachment.Filename,
			MimeType: attachment.MimeType,
			Size:     attachment.Size,
			SHA256:   attachment.SHA256,
		})
	}
	payload, err := json.Marshal(struct {
		AccountID   string                   `json:"accountId"`
		To          []model.Participant      `json:"to"`
		Cc          []model.Participant      `json:"cc,omitempty"`
		Bcc         []model.Participant      `json:"bcc,omitempty"`
		Subject     string                   `json:"subject"`
		Body        string                   `json:"body"`
		BodyHTML    string                   `json:"bodyHtml,omitempty"`
		ThreadID    string                   `json:"threadId,omitempty"`
		DraftID     string                   `json:"draftId,omitempty"`
		SendAt      *time.Time               `json:"sendAt,omitempty"`
		Attachments []sendApprovalAttachment `json:"attachments,omitempty"`
	}{
		AccountID: input.AccountID, To: input.To, Cc: input.Cc, Bcc: input.Bcc,
		Subject: input.Subject, Body: input.Body, BodyHTML: input.BodyHTML, ThreadID: input.ThreadID, DraftID: input.DraftID,
		SendAt: input.SendAt, Attachments: metadata,
	})
	if err != nil {
		return fmt.Errorf("encoding send approval: %w", err)
	}
	description := "An MCP connection with COMPLETE access wants to send an email to " + participantSummary(input.To) + "."
	if len(input.Cc) > 0 {
		description += " CC: " + participantSummary(input.Cc) + "."
	}
	if len(input.Bcc) > 0 {
		description += " BCC: " + participantSummary(input.Bcc) + "."
	}
	if input.SendAt != nil {
		description += " Scheduled for " + input.SendAt.UTC().Format(time.RFC3339) + "."
	} else {
		description += " Send immediately."
	}
	if len(metadata) > 0 {
		names := make([]string, 0, len(metadata))
		for _, attachment := range metadata {
			names = append(names, attachment.Filename)
		}
		description += fmt.Sprintf(" Attachments (%d): %s.", len(metadata), strings.Join(names, ", "))
	}
	if body := strings.TrimSpace(input.Body); body != "" {
		description += fmt.Sprintf(" Body preview: %q.", truncate(body, 240))
	}
	return s.requireApproval(ctx, principal, "mail.send", requestKey,
		"Send “"+truncate(input.Subject, 160)+"”",
		description,
		string(payload))
}

func (s *Service) requireApproval(ctx context.Context, principal model.Principal, kind, requestKey, title, description, payload string) error {
	base := strings.TrimSpace(principal.ID)
	if len(base) > 10 {
		base = base[:10]
	}
	var id, status, expiresRaw string
	err := s.store.DB().QueryRowContext(ctx, "SELECT id, status, expires_at FROM approvals WHERE request_key = ? AND owner_user_id = ?", requestKey, ownerID(principal)).Scan(&id, &status, &expiresRaw)
	if errors.Is(err, sql.ErrNoRows) {
		id, err = security.NewID("apr")
		if err != nil {
			return err
		}
		now := s.clock()
		_, insertErr := s.store.DB().ExecContext(ctx, `INSERT INTO approvals(id, owner_user_id, kind, request_key, title, description, requester, payload_json, status, requested_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
			id, ownerID(principal), kind, requestKey, title, description, "mcp:"+base, payload, formatTime(now), formatTime(now.Add(15*time.Minute)))
		if insertErr == nil {
			s.audit(ctx, principal, "approval.request", "approval", id, "pending", "")
			s.publish(principal, "approval.requested", map[string]any{"approvalId": id, "title": title})
			return apperrors.New(409, "DESKTOP_APPROVAL_REQUIRED", "This send needs confirmation in the openmailx desktop app before it can be released.")
		}
		// Another request may have claimed the same key between the read and insert.
		err = s.store.DB().QueryRowContext(ctx, "SELECT id, status, expires_at FROM approvals WHERE request_key = ? AND owner_user_id = ?", requestKey, ownerID(principal)).Scan(&id, &status, &expiresRaw)
	}
	if err != nil {
		return err
	}
	switch status {
	case "approved":
		return nil
	case "denied":
		return apperrors.New(403, "APPROVAL_DENIED", "The desktop user denied this send request.")
	case "pending":
		if unixTime(expiresRaw).Before(s.clock()) {
			return apperrors.New(409, "APPROVAL_EXPIRED", "The desktop confirmation expired. Start a new send request.")
		}
		return apperrors.New(409, "DESKTOP_APPROVAL_REQUIRED", "This send is still waiting for confirmation in the openmailx desktop app.")
	default:
		return apperrors.New(409, "APPROVAL_NOT_APPROVED", "This request is not approved for execution.")
	}
}

func (s *Service) consumeSendApproval(ctx context.Context, principal model.Principal, input SendInput) {
	s.consumeApproval(ctx, principal, approvalKey(principal, "mail.send", input.IdempotencyKey, hashSend(input)))
}

func (s *Service) consumeApproval(ctx context.Context, principal model.Principal, requestKey string) {
	if principal.Kind != "mcp" {
		return
	}
	_, _ = s.store.DB().ExecContext(ctx, "UPDATE approvals SET status = 'consumed' WHERE request_key = ? AND owner_user_id = ? AND status = 'approved'", requestKey, ownerID(principal))
}

func participantSummary(participants []model.Participant) string {
	names := make([]string, 0, len(participants))
	for _, participant := range participants {
		name := strings.Join(strings.Fields(participant.Name), " ")
		address := strings.Join(strings.Fields(participant.Address), " ")
		label := address
		if name != "" && address != "" && !strings.EqualFold(name, address) {
			label = name + " <" + address + ">"
		} else if label == "" {
			label = name
		}
		if label != "" {
			names = append(names, label)
		}
	}
	if len(names) == 0 {
		return "the selected recipients"
	}
	return strings.Join(names, "; ")
}
