//go:build darwin

package notify

import (
	"context"
	"errors"
	"testing"
)

func TestDarwinPermissionChecksBeforePrompting(t *testing.T) {
	ctx := context.Background()

	granted := newFakeRuntime()
	granted.checkResult = true
	allowed, err := requestPermission(ctx, granted.api())
	if err != nil || !allowed {
		t.Fatalf("requestPermission() = %v, %v, want granted", allowed, err)
	}
	if granted.callCount("check") != 1 || granted.callCount("request") != 0 {
		t.Fatalf("authorised app was prompted again: calls=%v", granted.calls)
	}

	undecided := newFakeRuntime()
	undecided.checkResult = false
	undecided.requestResult = true
	allowed, err = requestPermission(ctx, undecided.api())
	if err != nil || !allowed {
		t.Fatalf("requestPermission() = %v, %v, want prompt granted", allowed, err)
	}
	if undecided.callCount("check") != 1 || undecided.callCount("request") != 1 {
		t.Fatalf("undecided app did not prompt exactly once: calls=%v", undecided.calls)
	}

	denied := newFakeRuntime()
	denied.checkResult = false
	denied.requestResult = false
	allowed, err = requestPermission(ctx, denied.api())
	if err != nil || allowed {
		t.Fatalf("requestPermission() = %v, %v, want denied without error", allowed, err)
	}

	checkFailed := newFakeRuntime()
	checkFailed.checkErr = errors.New("notification settings unavailable")
	if _, err := requestPermission(ctx, checkFailed.api()); !errors.Is(err, checkFailed.checkErr) {
		t.Fatalf("requestPermission() check error = %v", err)
	}
	if checkFailed.callCount("request") != 0 {
		t.Fatal("permission prompt was shown although the check failed")
	}

	requestFailed := newFakeRuntime()
	requestFailed.requestErr = errors.New("authorization request failed")
	if _, err := requestPermission(ctx, requestFailed.api()); !errors.Is(err, requestFailed.requestErr) {
		t.Fatalf("requestPermission() prompt error = %v", err)
	}
}
