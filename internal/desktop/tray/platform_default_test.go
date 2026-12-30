//go:build !windows && !linux

package tray

import (
	"context"
	"testing"
)

func TestDefaultControllerKeepsNativeDesktopCloseBehavior(t *testing.T) {
	control := New(nil)
	if err := control.Start(context.Background(), Actions{}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if control.ShouldHideOnClose() {
		t.Fatal("non-Windows controller unexpectedly intercepted window close")
	}
	control.SetUnread(3)
	control.SetUnread(0)
	control.Close()
}
