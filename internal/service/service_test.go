package service

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/store"
)

var testEpoch = time.Date(2026, time.December, 16, 8, 0, 0, 0, time.UTC)

func newTestService(t *testing.T, seed bool) *Service {
	t.Helper()
	key := bytes.Repeat([]byte{0x5a}, 32)
	database, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "openmailx.db"), key)
	if err != nil {
		t.Fatalf("open encrypted test store: %v", err)
	}
	app := New(database)
	app.clock = func() time.Time { return testEpoch }
	if seed {
		if err := app.SeedDemo(t.Context()); err != nil {
			_ = database.Close()
			t.Fatalf("seed test workspace: %v", err)
		}
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Errorf("close test service: %v", err)
		}
	})
	return app
}

func createGrant(t *testing.T, app *Service, tier string) model.Principal {
	t.Helper()
	input := CreateMcpGrantInput{Name: tier, Client: "test-client", Tier: tier}
	if tier == model.TierComplete {
		input.WarningAck = true
		input.BackupChoice = "skipped"
	}
	secret, err := app.CreateMcpGrant(t.Context(), app.UserPrincipal(), input)
	if err != nil {
		t.Fatalf("create %s grant: %v", tier, err)
	}
	principal, err := app.AuthenticateMcp(t.Context(), secret.Token)
	if err != nil {
		t.Fatalf("authenticate %s grant: %v", tier, err)
	}
	return principal
}

func requireErrorCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", code)
	}
	appErr, ok := apperrors.As(err)
	if !ok || appErr.Code != code {
		t.Fatalf("expected %s error, got %v", code, err)
	}
}

func testAccount(t *testing.T, app *Service) model.Account {
	t.Helper()
	accounts, err := app.ListAccounts(t.Context(), app.UserPrincipal())
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	for _, account := range accounts {
		if account.Name == "Aster Studio" {
			return account
		}
	}
	t.Fatal("seeded Aster Studio account not found")
	return model.Account{}
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func requireErrorIs(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("expected error %v, got %v", target, err)
	}
}

func contextWithoutCancel() context.Context {
	return context.Background()
}
