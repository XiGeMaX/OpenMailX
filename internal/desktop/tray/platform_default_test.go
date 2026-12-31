//go:build !windows && !linux

package tray

import (
	"context"
	"testing"

	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

func TestDefaultControllerKeepsNativeDesktopCloseBehavior(t *testing.T) {
	control := New(nil, shelltext.For(shelltext.English))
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
