//go:build !darwin && !windows && !linux

package notify

import (
	"context"
	"errors"
	"testing"
)

func TestUnsupportedNotifierFailsWithoutSideEffects(t *testing.T) {
	ctx := context.Background()
	notifier := New()
	if err := notifier.Initialize(ctx); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Initialize() = %v, want ErrUnsupported", err)
	}
	if allowed, err := notifier.RequestPermission(ctx); allowed || !errors.Is(err, ErrUnsupported) {
		t.Fatalf("RequestPermission() = %v, %v, want false, ErrUnsupported", allowed, err)
	}
	if err := notifier.Notify(ctx, Notification{ID: "mail:1", Title: "New mail"}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Notify() = %v, want ErrUnsupported", err)
	}
	notifier.Close(ctx)
	notifier.Close(ctx)
}
