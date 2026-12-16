package mcpserver

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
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
			want:      []string{"openmailx_search", "openmailx_read_thread", "openmailx_list_events", "openmailx_list_contacts", "openmailx_list_tasks"},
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
				"openmailx_list_backups", "openmailx_create_backup",
				"openmailx_list_access", "openmailx_revoke_access",
				"openmailx_list_audit_events",
			},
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

func newMCPTestService(t *testing.T) *service.Service {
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
	return app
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
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := New(app, principal).Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("connect MCP server: %v", err)
	}
	defer serverSession.Close()
	clientSession, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil).Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	defer clientSession.Close()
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
