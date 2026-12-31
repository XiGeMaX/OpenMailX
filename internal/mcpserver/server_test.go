package mcpserver

import (
	"bytes"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
	"github.com/openmailx/openmailx/internal/testsupport"
)

func TestToolsFollowGrantTier(t *testing.T) {
	app := newMCPTestService(t)
	tests := []struct {
		name      string
		tier      string
		want      []string
		doNotWant []string
	}{
		{
			name: "basic", tier: model.TierBasic,
			want:      []string{"openmailx_search", "openmailx_read_thread", "openmailx_read_attachment", "openmailx_list_events", "openmailx_list_contacts", "openmailx_list_tasks"},
			doNotWant: []string{"openmailx_create_draft", "openmailx_create_event", "openmailx_create_contact", "openmailx_create_task", "openmailx_send_message", "openmailx_complete_task", "openmailx_list_settings", "openmailx_create_backup", "openmailx_revoke_access"},
		},
		{
			name: "advanced", tier: model.TierAdvanced,
			want:      []string{"openmailx_create_draft", "openmailx_create_event", "openmailx_create_contact", "openmailx_create_task"},
			doNotWant: []string{"openmailx_send_message", "openmailx_complete_task"},
		},
		{
			name: "complete", tier: model.TierComplete,
			want: []string{
				"openmailx_send_message", "openmailx_complete_task",
				"openmailx_list_settings", "openmailx_update_setting",
				"openmailx_list_access", "openmailx_revoke_access",
				"openmailx_list_audit_events",
			},
			doNotWant: []string{"openmailx_list_backups", "openmailx_create_backup"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			principal := createTestGrant(t, app, test.tier)
			names := listToolNames(t, app, principal)
			for _, name := range test.want {
				if !names[name] {
					t.Errorf("tool %q is missing", name)
				}
			}
			for _, name := range test.doNotWant {
				if names[name] {
					t.Errorf("tool %q should not be exposed at %s tier", name, test.tier)
				}
			}
		})
	}
}

func TestAttachmentChunkBoundsAndContinuation(t *testing.T) {
	content := bytes.Repeat([]byte("a"), 70<<10)
	tests := []struct {
		name         string
		offset       int
		limit        int
		wantOffset   int
		wantNext     int
		wantLen      int
		wantComplete bool
	}{
		{name: "middle chunk", offset: 2, limit: 4, wantOffset: 2, wantNext: 6, wantLen: 4},
		{name: "final partial chunk", offset: len(content) - 3, limit: 99, wantOffset: len(content) - 3, wantNext: len(content), wantLen: 3, wantComplete: true},
		{name: "default size", offset: 0, limit: 0, wantOffset: 0, wantNext: 16 << 10, wantLen: 16 << 10},
		{name: "capped size", offset: 0, limit: 1 << 20, wantOffset: 0, wantNext: 64 << 10, wantLen: 64 << 10},
		{name: "negative offset", offset: -10, limit: 4, wantOffset: 0, wantNext: 4, wantLen: 4},
		{name: "offset past end", offset: 1 << 20, limit: 10, wantOffset: len(content), wantNext: len(content), wantLen: 0, wantComplete: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := attachmentChunk(service.AttachmentContent{
				ID: "att_test", Filename: "blob.bin", MimeType: "application/octet-stream", Content: content,
			}, test.offset, test.limit)
			data, err := base64.StdEncoding.DecodeString(got.DataBase64)
			if err != nil {
				t.Fatalf("decode chunk: %v", err)
			}
			if got.Offset != test.wantOffset || got.NextOffset != test.wantNext || len(data) != test.wantLen || got.Complete != test.wantComplete {
				t.Fatalf("chunk = offset %d next %d len %d complete %v, want offset %d next %d len %d complete %v",
					got.Offset, got.NextOffset, len(data), got.Complete,
					test.wantOffset, test.wantNext, test.wantLen, test.wantComplete)
			}
		})
	}
}

func TestReadAttachmentToolEnforcesThirtyDayBoundary(t *testing.T) {
	app, database := newMCPTestServiceWithStore(t)
	testsupport.SeedWorkspace(t, database, app.UserPrincipal(), time.Now().UTC())
	old := time.Now().UTC().Add(-31 * 24 * time.Hour).Format(time.RFC3339Nano)
	if _, err := database.DB().ExecContext(t.Context(), "UPDATE messages SET content_at = ? WHERE id = 'msg_demo_7'", old); err != nil {
		t.Fatalf("age demo message: %v", err)
	}
	for _, attachment := range []struct {
		id, messageID string
		content       []byte
	}{
		{id: "att_mcp_recent", messageID: "msg_demo_1", content: []byte("recent attachment")},
		{id: "att_mcp_old", messageID: "msg_demo_7", content: []byte("old attachment")},
	} {
		if _, err := database.DB().ExecContext(t.Context(), `INSERT INTO mail_attachments(
			id, message_id, account_id, filename, mime_type, size, sha256, content, created_at
		) SELECT ?, id, account_id, 'note.txt', 'text/plain', ?, ?, ?, ? FROM messages WHERE id = ?`,
			attachment.id, len(attachment.content), strings.Repeat("0", 64), attachment.content,
			time.Now().UTC().Format(time.RFC3339Nano), attachment.messageID); err != nil {
			t.Fatalf("insert attachment %s: %v", attachment.id, err)
		}
	}

	principal := createTestGrant(t, app, model.TierBasic)
	client := newMCPTestClient(t, app, principal)
	recent, err := client.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "openmailx_read_attachment",
		Arguments: map[string]any{"attachmentId": "att_mcp_recent", "limit": 64},
	})
	if err != nil {
		t.Fatalf("read recent attachment through MCP: %v", err)
	}
	if recent.IsError {
		t.Fatalf("recent attachment was rejected: %+v", recent.Content)
	}
	structured, ok := recent.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured attachment content has type %T", recent.StructuredContent)
	}
	data, ok := structured["dataBase64"].(string)
	if !ok {
		t.Fatalf("attachment chunk is missing dataBase64: %+v", structured)
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil || string(decoded) != "recent attachment" {
		t.Fatalf("attachment chunk = %q, decode error %v", decoded, err)
	}

	blocked, err := client.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "openmailx_read_attachment",
		Arguments: map[string]any{"attachmentId": "att_mcp_old"},
	})
	if err != nil {
		t.Fatalf("call old attachment through MCP: %v", err)
	}
	if !blocked.IsError {
		t.Fatalf("BASIC grant read an attachment outside the 30-day boundary: %+v", blocked.StructuredContent)
	}
}

func TestSendToolIncludesDeliveryMetadataInApproval(t *testing.T) {
	app, database := newMCPTestServiceWithStore(t)
	testsupport.SeedWorkspace(t, database, app.UserPrincipal(), time.Now().UTC())
	accounts, err := app.ListAccounts(t.Context(), app.UserPrincipal())
	if err != nil || len(accounts) == 0 {
		t.Fatalf("list accounts: %v", err)
	}
	principal := createTestGrant(t, app, model.TierComplete)
	client := newMCPTestClient(t, app, principal)
	attachmentData := base64.StdEncoding.EncodeToString([]byte("MCP attachment"))
	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "openmailx_send_message",
		Arguments: map[string]any{
			"accountId": accounts[0].ID,
			"to":        []map[string]string{{"name": "Maya", "address": "maya@example.test"}},
			"cc":        []map[string]string{{"name": "Copy Desk", "address": "copy@example.test"}},
			"bcc":       []map[string]string{{"name": "Vault", "address": "vault@example.test"}},
			"subject":   "MCP approval",
			"body":      "Review every delivery detail before approving.",
			"sendAt":    time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
			"attachments": []map[string]string{{
				"filename": "brief.txt", "mimeType": "text/plain", "data": attachmentData,
			}},
			"idempotencyKey": "mcp-approval-metadata",
		},
	})
	if err != nil {
		t.Fatalf("call send tool: %v", err)
	}
	if !result.IsError {
		t.Fatalf("send tool bypassed desktop approval: %+v", result.StructuredContent)
	}
	approvals, err := app.ListApprovals(t.Context(), app.UserPrincipal())
	if err != nil {
		t.Fatalf("list approvals: %v", err)
	}
	if len(approvals) != 1 {
		t.Fatalf("approvals = %+v, want one pending send", approvals)
	}
	for _, expected := range []string{
		"Maya <maya@example.test>",
		"CC: Copy Desk <copy@example.test>",
		"BCC: Vault <vault@example.test>",
		"Attachments (1): brief.txt",
		"Body preview:",
	} {
		if !strings.Contains(approvals[0].Description, expected) {
			t.Fatalf("approval description %q does not contain %q", approvals[0].Description, expected)
		}
	}
	var payload string
	if err := database.DB().QueryRowContext(t.Context(), "SELECT payload_json FROM approvals WHERE id = ?", approvals[0].ID).Scan(&payload); err != nil {
		t.Fatalf("load approval payload: %v", err)
	}
	if strings.Contains(payload, attachmentData) || !strings.Contains(payload, `"cc"`) || !strings.Contains(payload, `"bcc"`) {
		t.Fatalf("approval payload did not retain safe delivery metadata: %s", payload)
	}
}

func newMCPTestService(t *testing.T) *service.Service {
	t.Helper()
	app, _ := newMCPTestServiceWithStore(t)
	return app
}

func newMCPTestServiceWithStore(t *testing.T) (*service.Service, *store.Store) {
	t.Helper()
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), bytes.Repeat([]byte{0x61}, 32))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	app := service.New(database)
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})
	return app, database
}

func createTestGrant(t *testing.T, app *service.Service, tier string) model.Principal {
	t.Helper()
	input := service.CreateMcpGrantInput{Name: tier, Client: "test-client", Tier: tier}
	if tier == model.TierComplete {
		input.WarningAck = true
		input.BackupChoice = "skipped"
	}
	secret, err := app.CreateMcpGrant(t.Context(), app.UserPrincipal(), input)
	if err != nil {
		t.Fatalf("create grant: %v", err)
	}
	principal, err := app.AuthenticateMcp(t.Context(), secret.Token)
	if err != nil {
		t.Fatalf("authenticate grant: %v", err)
	}
	return principal
}

func listToolNames(t *testing.T, app *service.Service, principal model.Principal) map[string]bool {
	t.Helper()
	clientSession := newMCPTestClient(t, app, principal)
	result, err := clientSession.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list MCP tools: %v", err)
	}
	names := make(map[string]bool, len(result.Tools))
	for _, tool := range result.Tools {
		names[tool.Name] = true
	}
	return names
}

func newMCPTestClient(t *testing.T, app *service.Service, principal model.Principal) *mcp.ClientSession {
	t.Helper()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := New(app, principal).Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("connect MCP server: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	clientSession, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil).Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	return clientSession
}
