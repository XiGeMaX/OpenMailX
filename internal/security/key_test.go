package security

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestDeleteSystemKeychainDeletesEveryProfile(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)

	for _, profileID := range []string{"default", "secondary"} {
		if err := keyring.Set(SystemKeychainService, profileID, "encoded-key"); err != nil {
			t.Fatalf("seed Keychain profile %q: %v", profileID, err)
		}
	}
	if err := DeleteSystemKeychain(); err != nil {
		t.Fatalf("DeleteSystemKeychain() error = %v", err)
	}
	for _, profileID := range []string{"default", "secondary"} {
		if _, err := keyring.Get(SystemKeychainService, profileID); !errors.Is(err, keyring.ErrNotFound) {
			t.Errorf("Keychain profile %q still exists: %v", profileID, err)
		}
	}
}

func TestDeleteSystemKeychainReportsFailure(t *testing.T) {
	keyring.MockInitWithError(errors.New("Keychain access denied"))
	t.Cleanup(keyring.MockInit)

	if err := DeleteSystemKeychain(); err == nil {
		t.Fatal("DeleteSystemKeychain() succeeded after Keychain deletion failed")
	}
}
