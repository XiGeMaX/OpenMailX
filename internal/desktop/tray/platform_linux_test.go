//go:build linux

package tray

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/openmailx/openmailx/internal/desktop/shelltext"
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
	control := New(nil, shelltext.For(shelltext.English)).(*linuxController)
	err := control.Start(context.Background(), Actions{})
	if err == nil {
		t.Fatal("Start() succeeded without callbacks")
	}
	if control.ShouldHideOnClose() {
		t.Fatal("failed tray start enabled close-to-tray")
	}
}

func TestLinuxTrayRejectsStartAfterClose(t *testing.T) {
	control := New(nil, shelltext.For(shelltext.English)).(*linuxController)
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

func TestLinuxAttentionPixmapAddsUnreadBadge(t *testing.T) {
	base, err := linuxPixmap(trayIconLinux)
	if err != nil {
		t.Fatalf("linuxPixmap() error = %v", err)
	}
	attention, err := linuxAttentionPixmap(trayIconLinux)
	if err != nil {
		t.Fatalf("linuxAttentionPixmap() error = %v", err)
	}
	if attention.Width != base.Width || attention.Height != base.Height || len(attention.Data) != len(base.Data) {
		t.Fatalf("attention pixmap = %dx%d (%d bytes), want the base dimensions", attention.Width, attention.Height, len(attention.Data))
	}
	if bytes.Equal(base.Data, attention.Data) {
		t.Fatal("attention pixmap did not differ from the base icon")
	}
	if !hasRedPixmapPixel(attention.Data) {
		t.Fatal("attention pixmap has no unread badge pixel")
	}
}

func TestLinuxReminderStateAdvertisesNeedsAttention(t *testing.T) {
	base, err := linuxPixmap(trayIconLinux)
	if err != nil {
		t.Fatalf("linuxPixmap() error = %v", err)
	}
	attention, err := linuxAttentionPixmap(trayIconLinux)
	if err != nil {
		t.Fatalf("linuxAttentionPixmap() error = %v", err)
	}
	overlay, err := linuxOverlayPixmap(trayIconLinux)
	if err != nil {
		t.Fatalf("linuxOverlayPixmap() error = %v", err)
	}

	text := shelltext.For(shelltext.English)
	idle := linuxReminderState(text, 0, base, attention, overlay)
	if idle.status != "Active" || len(idle.icons) != 1 || len(idle.attentionIcons) != 0 || len(idle.overlayIcons) != 0 {
		t.Fatalf("idle reminder state = %q with %d/%d/%d icons", idle.status, len(idle.icons), len(idle.attentionIcons), len(idle.overlayIcons))
	}
	if idle.tooltip.Description != "Local-first encrypted mail workspace" {
		t.Fatalf("idle tooltip description = %q", idle.tooltip.Description)
	}

	unread := linuxReminderState(text, 4, base, attention, overlay)
	if unread.status != "NeedsAttention" {
		t.Fatalf("unread reminder status = %q, want NeedsAttention", unread.status)
	}
	if len(unread.icons) != 1 || !bytes.Equal(unread.icons[0].Data, attention.Data) {
		t.Fatal("unread reminder left the base icon in IconPixmap")
	}
	if len(unread.attentionIcons) != 1 || !bytes.Equal(unread.attentionIcons[0].Data, attention.Data) {
		t.Fatal("unread reminder did not expose the attention icon")
	}
	if len(unread.overlayIcons) != 1 || !bytes.Equal(unread.overlayIcons[0].Data, overlay.Data) {
		t.Fatal("unread reminder did not expose the overlay badge")
	}
	if unread.tooltip.Description != "4 unread messages" {
		t.Fatalf("unread tooltip description = %q", unread.tooltip.Description)
	}
}

func TestLinuxOverlayPixmapCarriesOnlyTheBadge(t *testing.T) {
	overlay, err := linuxOverlayPixmap(trayIconLinux)
	if err != nil {
		t.Fatalf("linuxOverlayPixmap() error = %v", err)
	}
	if overlay.Width != 32 || overlay.Height != 32 || len(overlay.Data) != 32*32*4 {
		t.Fatalf("overlay pixmap = %dx%d (%d bytes)", overlay.Width, overlay.Height, len(overlay.Data))
	}
	if !hasRedPixmapPixel(overlay.Data) {
		t.Fatal("overlay pixmap has no unread badge pixel")
	}
	// The overlay must stay transparent outside the badge so it can be drawn
	// over the regular icon by the desktop host.
	if alpha := overlay.Data[0]; alpha != 0 {
		t.Fatalf("overlay pixmap corner alpha = %d, want transparent", alpha)
	}
}

func TestLinuxControllerStoresUnreadBeforeStart(t *testing.T) {
	control := New(nil, shelltext.For(shelltext.English)).(*linuxController)
	control.SetUnread(5)
	control.SetUnread(-2)
	control.SetUnread(3)
	if control.unread != 3 {
		t.Fatalf("unread before start = %d, want 3", control.unread)
	}
	control.Close()
	control.SetUnread(7)
	if control.unread != 7 {
		t.Fatalf("unread after close = %d, want 7", control.unread)
	}
}

func hasRedPixmapPixel(data []byte) bool {
	for offset := 0; offset+3 < len(data); offset += 4 {
		alpha, red, green, blue := data[offset], data[offset+1], data[offset+2], data[offset+3]
		if alpha > 0 && red > green && red > blue {
			return true
		}
	}
	return false
}

func waitForAction(t *testing.T, action <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-action:
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for %s action", name)
	}
}

func TestLinuxMenuExportsLocalizedWording(t *testing.T) {
	text := shelltext.For(shelltext.SimplifiedChinese)
	menu := &linuxMenu{controller: &linuxController{text: text}}
	_, layout, dbusErr := menu.GetLayout(0, -1, nil)
	if dbusErr != nil {
		t.Fatalf("GetLayout() D-Bus error = %v", dbusErr)
	}
	// Children are ordered show, hide, separator, quit. The separator carries
	// no label, so skip it when checking the localized wording.
	want := []struct {
		child int
		label string
	}{
		{0, "显示 OpenMailX"},
		{1, "隐藏到托盘"},
		{3, "退出 OpenMailX"},
	}
	for _, item := range want {
		child := layout.Children[item.child].Value().(linuxMenuLayout)
		if got := child.Properties["label"].Value(); got != item.label {
			t.Fatalf("menu child %d label = %v, want %q", item.child, got, item.label)
		}
	}
	separator := layout.Children[2].Value().(linuxMenuLayout)
	if got := separator.Properties["type"].Value(); got != "separator" {
		t.Fatalf("menu child 3 type = %v, want separator", got)
	}

	group, dbusErr := menu.GetGroupProperties([]int32{1, 2, 4}, nil)
	if dbusErr != nil {
		t.Fatalf("GetGroupProperties() D-Bus error = %v", dbusErr)
	}
	for index, label := range []string{"显示 OpenMailX", "隐藏到托盘", "退出 OpenMailX"} {
		if got := group[index].Properties["label"].Value(); got != label {
			t.Fatalf("group %d label = %v, want %q", index+1, got, label)
		}
	}

	property, dbusErr := menu.GetProperty(2, "label")
	if dbusErr != nil {
		t.Fatalf("GetProperty() D-Bus error = %v", dbusErr)
	}
	if got := property.Value(); got != "隐藏到托盘" {
		t.Fatalf("GetProperty(label) = %v, want the Chinese tray wording", got)
	}
}

func TestLinuxReminderTooltipUsesShellWording(t *testing.T) {
	base, err := linuxPixmap(trayIconLinux)
	if err != nil {
		t.Fatalf("linuxPixmap() error = %v", err)
	}
	text := shelltext.For(shelltext.SimplifiedChinese)
	state := linuxReminderState(text, 3, base, base, base)
	if state.tooltip.Description != "3 封未读邮件" {
		t.Fatalf("unread tooltip description = %q, want Chinese wording", state.tooltip.Description)
	}
	if idle := linuxReminderState(text, 0, base, base, base); idle.tooltip.Description != text.Description {
		t.Fatalf("idle tooltip description = %q, want %q", idle.tooltip.Description, text.Description)
	}
}
