//go:build windows

package tray

import (
	"bytes"
	"testing"

	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

func TestWindowsReminderSwapsToBadgedIcon(t *testing.T) {
	icon := testICO(t)
	alert, err := badgedICO(icon)
	if err != nil {
		t.Fatalf("badgedICO() error = %v", err)
	}
	backend := &windowsBackend{baseIcon: icon, alertIcon: alert}

	if got := backend.reminderIcon(0); !bytes.Equal(got, icon) {
		t.Fatal("idle Windows tray did not keep the base icon")
	}
	if got := backend.reminderIcon(2); !bytes.Equal(got, alert) {
		t.Fatal("unread Windows tray did not switch to the badged icon")
	}

	// A base icon that cannot be badged must still fall back to the plain icon.
	fallback := &windowsBackend{baseIcon: icon}
	if got := fallback.reminderIcon(2); !bytes.Equal(got, icon) {
		t.Fatal("unbadgeable icon did not fall back to the base icon")
	}
}

func TestWindowsControllerAcceptsUnreadBeforeRun(t *testing.T) {
	control := New(testICO(t), shelltext.For(shelltext.English))
	control.SetUnread(4)
	control.SetUnread(0)
	control.Close()
}
