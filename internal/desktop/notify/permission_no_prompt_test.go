//go:build windows || linux

package notify

import (
	"context"
	"testing"
)

func TestPlatformWithoutPermissionPromptReportsAllowed(t *testing.T) {
	runtime := newFakeRuntime()
	allowed, err := requestPermission(context.Background(), runtime.api())
	if err != nil || !allowed {
		t.Fatalf("requestPermission() = %v, %v, want true, nil", allowed, err)
	}
	if len(runtime.calls) != 0 {
		t.Fatalf("platform without a permission prompt called the host: calls=%v", runtime.calls)
	}
}
