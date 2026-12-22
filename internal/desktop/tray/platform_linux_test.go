//go:build linux

package tray

import (
	"context"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestLinuxTrayIconIsSmallARGBPixmap(t *testing.T) {
	pixmap, err := linuxPixmap(trayIconLinux)
	if err != nil {
		t.Fatalf("linuxPixmap() error = %v", err)
	}
	if pixmap.Width != 32 || pixmap.Height != 32 {
		t.Fatalf("pixmap dimensions = %dx%d, want 32x32", pixmap.Width, pixmap.Height)
	}
	if len(pixmap.Data) != 32*32*4 {
		t.Fatalf("pixmap data length = %d, want %d", len(pixmap.Data), 32*32*4)
	}
}

func TestLinuxMenuDispatchesDesktopActions(t *testing.T) {
	shown := make(chan struct{}, 1)
	hidden := make(chan struct{}, 1)
	quit := make(chan struct{}, 1)
	control := &linuxController{
		active: true,
		actions: Actions{
			Show: func() { shown <- struct{}{} },
			Hide: func() { hidden <- struct{}{} },
			Quit: func() { quit <- struct{}{} },
		},
	}
	menu := &linuxMenu{controller: control}

	menu.Event(1, "clicked", dbus.Variant{}, 0)
	waitForAction(t, shown, "show")
	menu.Event(2, "clicked", dbus.Variant{}, 0)
	waitForAction(t, hidden, "hide")
	if !control.ShouldHideOnClose() {
		t.Fatal("hiding through the menu disabled close-to-tray")
	}
	menu.Event(4, "clicked", dbus.Variant{}, 0)
	waitForAction(t, quit, "quit")
	if control.ShouldHideOnClose() {
		t.Fatal("explicit quit was intercepted as close-to-tray")
	}
}

func TestLinuxMenuExportsExpectedLayout(t *testing.T) {
	revision, layout, dbusErr := (&linuxMenu{}).GetLayout(0, -1, nil)
	if dbusErr != nil {
		t.Fatalf("GetLayout() D-Bus error = %v", dbusErr)
	}
	if revision != 1 {
		t.Fatalf("GetLayout() revision = %d, want 1", revision)
	}
	if layout.ID != 0 || len(layout.Children) != 4 {
		t.Fatalf("GetLayout() = id %d with %d children, want root with 4 children", layout.ID, len(layout.Children))
	}
}

func TestLinuxTrayRejectsIncompleteActionsBeforeConnecting(t *testing.T) {
	control := New(nil).(*linuxController)
	err := control.Start(context.Background(), Actions{})
	if err == nil {
		t.Fatal("Start() succeeded without callbacks")
	}
	if control.ShouldHideOnClose() {
		t.Fatal("failed tray start enabled close-to-tray")
	}
}

func TestLinuxTrayRejectsStartAfterClose(t *testing.T) {
	control := New(nil).(*linuxController)
	control.Close()
	err := control.Start(context.Background(), Actions{
		Show: func() {},
		Hide: func() {},
		Quit: func() {},
	})
	if err == nil {
		t.Fatal("Start() succeeded after the controller was closed")
	}
	if control.started || control.active {
		t.Fatalf("closed tray became active: started=%v active=%v", control.started, control.active)
	}
}

func waitForAction(t *testing.T, action <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-action:
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for %s action", name)
	}
}
