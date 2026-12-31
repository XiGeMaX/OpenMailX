package tray

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

type fakeBackend struct {
	mu sync.Mutex

	onExit     func()
	started    bool
	ended      bool
	readyGate  chan struct{}
	icon       []byte
	tooltip    string
	reminder   int
	onClick    func()
	menu       []*fakeMenuItem
	separators int
}

type fakeMenuItem struct {
	title   string
	tooltip string
	click   func()
}

type fakeSnapshot struct {
	started    bool
	ended      bool
	icon       []byte
	tooltip    string
	reminder   int
	onExit     func()
	onClick    func()
	menu       []*fakeMenuItem
	separators int
}

func (item *fakeMenuItem) Click(fn func()) {
	item.click = fn
}

func (f *fakeBackend) run(onReady, onExit func()) {
	f.mu.Lock()
	f.started = true
	f.onExit = onExit
	readyGate := f.readyGate
	f.mu.Unlock()
	if readyGate != nil {
		<-readyGate
	}
	onReady()
}

func (f *fakeBackend) setIcon(icon []byte) {
	f.mu.Lock()
	f.icon = append([]byte(nil), icon...)
	f.mu.Unlock()
}

func (f *fakeBackend) setTooltip(tooltip string) {
	f.mu.Lock()
	f.tooltip = tooltip
	f.mu.Unlock()
}

func (f *fakeBackend) setReminder(unread int) {
	f.mu.Lock()
	f.reminder = unread
	f.mu.Unlock()
}

func (f *fakeBackend) setOnClick(fn func()) {
	f.mu.Lock()
	f.onClick = fn
	f.mu.Unlock()
}

func (f *fakeBackend) addMenuItem(title, tooltip string) menuItem {
	item := &fakeMenuItem{title: title, tooltip: tooltip}
	f.mu.Lock()
	f.menu = append(f.menu, item)
	f.mu.Unlock()
	return item
}

func (f *fakeBackend) addSeparator() {
	f.mu.Lock()
	f.separators++
	f.mu.Unlock()
}

func (f *fakeBackend) quit() {
	f.mu.Lock()
	f.ended = true
	onExit := f.onExit
	f.mu.Unlock()
	if onExit != nil {
		onExit()
	}
}

func (f *fakeBackend) snapshot() fakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return fakeSnapshot{
		started:    f.started,
		ended:      f.ended,
		icon:       append([]byte(nil), f.icon...),
		tooltip:    f.tooltip,
		reminder:   f.reminder,
		onExit:     f.onExit,
		onClick:    f.onClick,
		menu:       append([]*fakeMenuItem(nil), f.menu...),
		separators: f.separators,
	}
}

func testIcon() []byte {
	icon := make([]byte, 6+16)
	icon[2] = 1
	icon[4] = 1
	return icon
}

func englishText() shelltext.Text {
	return shelltext.For(shelltext.English)
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for system tray state")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestControllerExposesTrayActionsAndGuardsClose(t *testing.T) {
	backend := &fakeBackend{}
	control := newController(backend, testIcon(), englishText())
	shown := make(chan struct{}, 2)
	hidden := make(chan struct{}, 1)
	quit := make(chan struct{}, 1)
	actions := Actions{
		Show: func() { shown <- struct{}{} },
		Hide: func() { hidden <- struct{}{} },
		Quit: func() { quit <- struct{}{} },
	}

	if err := control.Start(context.Background(), actions); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitFor(t, func() bool { return control.ShouldHideOnClose() })

	snapshot := backend.snapshot()
	if len(snapshot.icon) != len(testIcon()) || snapshot.tooltip != "OpenMailX" {
		t.Fatalf("tray identity was not configured: %+v", snapshot)
	}
	if snapshot.reminder != 0 {
		t.Fatalf("tray started with a stale reminder: %+v", snapshot)
	}
	if snapshot.separators != 1 || len(snapshot.menu) != 3 {
		t.Fatalf("tray menu = %d items and %d separators, want 3 and 1", len(snapshot.menu), snapshot.separators)
	}

	snapshot.onClick()
	<-shown
	snapshot.menu[0].click()
	<-shown
	snapshot.menu[1].click()
	<-hidden

	if !control.ShouldHideOnClose() {
		t.Fatal("hidden window should still close to tray")
	}
	snapshot.menu[2].click()
	<-quit
	if control.ShouldHideOnClose() {
		t.Fatal("explicit tray exit must not be intercepted as close-to-tray")
	}

	control.Close()
	closed := backend.snapshot()
	if !closed.started || !closed.ended {
		t.Fatalf("tray loop not started and ended cleanly: %+v", closed)
	}
	control.Close()
}

func TestControllerReminderFollowsUnreadCount(t *testing.T) {
	backend := &fakeBackend{}
	control := newController(backend, testIcon(), englishText())
	actions := Actions{
		Show: func() {},
		Hide: func() {},
		Quit: func() {},
	}
	if err := control.Start(context.Background(), actions); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitFor(t, func() bool { return control.ShouldHideOnClose() })

	control.SetUnread(3)
	waitFor(t, func() bool { return backend.snapshot().reminder == 3 })
	if got := backend.snapshot().tooltip; got != "OpenMailX — 3 unread messages" {
		t.Fatalf("unread tooltip = %q, want the unread count", got)
	}

	control.SetUnread(1)
	waitFor(t, func() bool { return backend.snapshot().reminder == 1 })
	if got := backend.snapshot().tooltip; got != "OpenMailX — 1 unread message" {
		t.Fatalf("single unread tooltip = %q", got)
	}

	control.SetUnread(0)
	waitFor(t, func() bool { return backend.snapshot().reminder == 0 })
	if got := backend.snapshot().tooltip; got != "OpenMailX" {
		t.Fatalf("cleared tooltip = %q, want the base tooltip", got)
	}

	control.SetUnread(-4)
	if got := backend.snapshot().reminder; got != 0 {
		t.Fatalf("negative unread count produced reminder %d, want 0", got)
	}
	control.Close()
}

func TestControllerAppliesUnreadCountSetBeforeStart(t *testing.T) {
	backend := &fakeBackend{}
	control := newController(backend, testIcon(), englishText())
	control.SetUnread(2)
	if got := backend.snapshot().reminder; got != 0 {
		t.Fatalf("reminder reached the backend before Start: %d", got)
	}
	actions := Actions{
		Show: func() {},
		Hide: func() {},
		Quit: func() {},
	}
	if err := control.Start(context.Background(), actions); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitFor(t, func() bool { return control.ShouldHideOnClose() })
	if snapshot := backend.snapshot(); snapshot.reminder != 2 || snapshot.tooltip != "OpenMailX — 2 unread messages" {
		t.Fatalf("tray did not apply the pre-start reminder: %+v", snapshot)
	}
	control.Close()

	// Late updates after shutdown must not reach the torn-down backend.
	control.SetUnread(9)
	if got := backend.snapshot().reminder; got != 2 {
		t.Fatalf("reminder changed after Close: %d", got)
	}
}

func TestControllerCloseBeforeInitializationStopsBackend(t *testing.T) {
	backend := &fakeBackend{readyGate: make(chan struct{})}
	control := newController(backend, testIcon(), englishText())
	actions := Actions{
		Show: func() {},
		Hide: func() {},
		Quit: func() {},
	}
	if err := control.Start(context.Background(), actions); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitFor(t, func() bool { return backend.snapshot().started })

	control.Close()
	close(backend.readyGate)
	waitFor(t, func() bool { return backend.snapshot().ended })
}

func TestControllerRejectsInvalidStartWithoutCallingBackend(t *testing.T) {
	validActions := Actions{
		Show: func() {},
		Hide: func() {},
		Quit: func() {},
	}
	tests := []struct {
		name    string
		ctx     context.Context
		icon    []byte
		actions Actions
	}{
		{name: "missing context", icon: testIcon(), actions: validActions},
		{name: "missing icon", ctx: context.Background(), actions: validActions},
		{
			name:    "invalid icon",
			ctx:     context.Background(),
			icon:    []byte("not-an-icon"),
			actions: validActions,
		},
		{
			name:    "missing show",
			ctx:     context.Background(),
			icon:    testIcon(),
			actions: Actions{Hide: validActions.Hide, Quit: validActions.Quit},
		},
		{
			name:    "missing hide",
			ctx:     context.Background(),
			icon:    testIcon(),
			actions: Actions{Show: validActions.Show, Quit: validActions.Quit},
		},
		{
			name:    "missing quit",
			ctx:     context.Background(),
			icon:    testIcon(),
			actions: Actions{Show: validActions.Show, Hide: validActions.Hide},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			backend := &fakeBackend{}
			control := newController(backend, test.icon, englishText())
			if err := control.Start(test.ctx, test.actions); err == nil {
				t.Fatal("Start() succeeded, want validation error")
			}
			if snapshot := backend.snapshot(); snapshot.started || snapshot.ended {
				t.Fatalf("invalid start reached backend: %+v", snapshot)
			}
		})
	}
}

func TestControllerUsesLocalizedShellWording(t *testing.T) {
	backend := &fakeBackend{}
	control := newController(backend, testIcon(), shelltext.For(shelltext.SimplifiedChinese))
	actions := Actions{
		Show: func() {},
		Hide: func() {},
		Quit: func() {},
	}
	if err := control.Start(context.Background(), actions); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitFor(t, func() bool { return control.ShouldHideOnClose() })

	snapshot := backend.snapshot()
	if got := snapshot.menu[0].title; got != "显示 OpenMailX" {
		t.Fatalf("show menu label = %q, want Chinese wording", got)
	}
	if got := snapshot.menu[1].title; got != "隐藏到托盘" {
		t.Fatalf("hide menu label = %q, want Chinese wording", got)
	}
	if got := snapshot.menu[2].title; got != "退出 OpenMailX" {
		t.Fatalf("quit menu label = %q, want Chinese wording", got)
	}
	if got := snapshot.menu[0].tooltip; got != "显示 OpenMailX 窗口" {
		t.Fatalf("show menu tooltip = %q, want Chinese wording", got)
	}

	control.SetUnread(2)
	waitFor(t, func() bool { return backend.snapshot().reminder == 2 })
	if got := backend.snapshot().tooltip; got != "OpenMailX — 2 封未读邮件" {
		t.Fatalf("unread tooltip = %q, want Chinese wording", got)
	}
	control.Close()
}

func TestControllerEnglishMenuWording(t *testing.T) {
	backend := &fakeBackend{}
	control := newController(backend, testIcon(), englishText())
	actions := Actions{
		Show: func() {},
		Hide: func() {},
		Quit: func() {},
	}
	if err := control.Start(context.Background(), actions); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitFor(t, func() bool { return control.ShouldHideOnClose() })

	snapshot := backend.snapshot()
	if snapshot.menu[0].title != "Show OpenMailX" || snapshot.menu[1].title != "Hide to tray" || snapshot.menu[2].title != "Quit OpenMailX" {
		t.Fatalf("English tray menu labels = %q/%q/%q", snapshot.menu[0].title, snapshot.menu[1].title, snapshot.menu[2].title)
	}
	if snapshot.menu[1].tooltip != "Keep OpenMailX running in the system tray" {
		t.Fatalf("English hide tooltip = %q", snapshot.menu[1].tooltip)
	}
	control.Close()
}
