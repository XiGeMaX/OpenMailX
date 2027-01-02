package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/desktop/notify"
	desktoptray "github.com/openmailx/openmailx/internal/desktop/tray"
	"github.com/openmailx/openmailx/internal/desktop/windowconfig"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/service"
)

type fakeSystemTray struct {
	mu          sync.Mutex
	actions     desktoptray.Actions
	hideOnClose bool
	closed      bool
	unread      int
	unreadCalls int
}

func (tray *fakeSystemTray) Start(_ context.Context, actions desktoptray.Actions) error {
	tray.actions = actions
	tray.hideOnClose = true
	return nil
}

func (tray *fakeSystemTray) Close() {
	tray.hideOnClose = false
	tray.closed = true
}

func (tray *fakeSystemTray) ShouldHideOnClose() bool {
	return tray.hideOnClose
}

func (tray *fakeSystemTray) SetUnread(count int) {
	tray.mu.Lock()
	defer tray.mu.Unlock()
	tray.unread = count
	tray.unreadCalls++
}

func (tray *fakeSystemTray) unreadState() (int, int) {
	tray.mu.Lock()
	defer tray.mu.Unlock()
	return tray.unread, tray.unreadCalls
}

func TestDesktopWindowOptionsKeepNativeFrameResizableAndZoomable(t *testing.T) {
	window := windowconfig.Config{Width: 1440, Height: 898, MinWidth: 960, MinHeight: 620}
	desktop := desktopWindowOptions(window)

	if desktop.Frameless {
		t.Fatal("desktop window must keep the native title bar so it can be moved and resized")
	}
	if desktop.DisableResize {
		t.Fatal("desktop window must stay resizable")
	}
	if desktop.Mac == nil {
		t.Fatal("macOS window options are required for Wails to enable the zoom button")
	}
	if desktop.Mac.DisableZoom {
		t.Fatal("macOS zoom and full screen must stay enabled")
	}
	if desktop.Title != "OpenMailX" {
		t.Fatalf("desktop window title = %q", desktop.Title)
	}
	if desktop.Width != window.Width || desktop.Height != window.Height {
		t.Fatalf("desktop window size = %dx%d, want %dx%d", desktop.Width, desktop.Height, window.Width, window.Height)
	}
	if desktop.MinWidth != window.MinWidth || desktop.MinHeight != window.MinHeight {
		t.Fatalf("desktop window minimum = %dx%d, want %dx%d", desktop.MinWidth, desktop.MinHeight, window.MinWidth, window.MinHeight)
	}
}

func TestServeAddressFallsBackWhenPortIsOccupiedUnlessStrict(t *testing.T) {
	err := &net.OpError{
		Op:  "listen",
		Net: "tcp",
		Err: os.NewSyscallError("bind", syscall.EADDRINUSE),
	}
	if !shouldFallbackServeAddress(false, err) {
		t.Fatal("occupied serve address did not trigger fallback")
	}
	if shouldFallbackServeAddress(true, err) {
		t.Fatal("strict port mode unexpectedly fell back")
	}
	if !shouldFallbackServeAddress(false, errors.Join(errors.New("startup"), err)) {
		t.Fatal("wrapped address-in-use error did not trigger fallback")
	}
	if shouldFallbackServeAddress(false, errors.New("profile locked")) {
		t.Fatal("unrelated startup error triggered a port fallback")
	}
}

func TestAppBootstrapRetriesAfterStartupFailure(t *testing.T) {
	var attempts int
	app := &App{
		starter: func(context.Context) (*runtime, error) {
			attempts++
			if attempts < 3 {
				return nil, errProfileLocked
			}
			return &runtime{
				apiAddress:   "127.0.0.1:43210",
				sessionToken: "session-token",
			}, nil
		},
	}

	app.startup(context.Background())
	locked := app.Bootstrap()
	if locked.ErrorCode != "PROFILE_LOCKED" {
		t.Fatalf("Bootstrap().ErrorCode = %q, want PROFILE_LOCKED", locked.ErrorCode)
	}
	if locked.APIBase != "" || locked.SessionToken != "" {
		t.Fatalf("Bootstrap() exposed partial runtime after startup failure: %+v", locked)
	}

	ready := app.Bootstrap()
	if ready.ErrorCode != "" {
		t.Fatalf("Bootstrap().ErrorCode = %q, want empty", ready.ErrorCode)
	}
	if ready.APIBase != "http://127.0.0.1:43210" || ready.SessionToken != "session-token" {
		t.Fatalf("Bootstrap() = %+v, want completed runtime", ready)
	}
	if attempts != 3 {
		t.Fatalf("starter attempts = %d, want 3", attempts)
	}
	app.shutdown(context.Background())
}

func TestAppBootstrapStartsRuntimeOnceConcurrently(t *testing.T) {
	var starts atomic.Int32
	app := &App{
		ctx: context.Background(),
		starter: func(context.Context) (*runtime, error) {
			starts.Add(1)
			return &runtime{
				apiAddress:   "127.0.0.1:43211",
				sessionToken: "shared-token",
			}, nil
		},
	}

	const callers = 24
	responses := make(chan BootstrapResponse, callers)
	var wait sync.WaitGroup
	wait.Add(callers)
	for range callers {
		go func() {
			defer wait.Done()
			responses <- app.Bootstrap()
		}()
	}
	wait.Wait()
	close(responses)

	if got := starts.Load(); got != 1 {
		t.Fatalf("starter calls = %d, want 1", got)
	}
	for response := range responses {
		if response.ErrorCode != "" || response.SessionToken != "shared-token" {
			t.Fatalf("Bootstrap() = %+v, want shared ready runtime", response)
		}
	}
	app.shutdown(context.Background())
}

func TestAppStartupInstallsAndStopsDesktopMenuBar(t *testing.T) {
	var installed bool
	var stopped bool
	app := &App{
		starter: func(context.Context) (*runtime, error) {
			return &runtime{
				apiAddress:   "127.0.0.1:43213",
				sessionToken: "menu-bar-token",
			}, nil
		},
		startMenuBar: func(show, hide, quit func()) (func(), error) {
			installed = true
			if show == nil || hide == nil || quit == nil {
				t.Fatal("menu bar callbacks were not wired")
			}
			return func() {
				stopped = true
			}, nil
		},
	}

	app.startup(context.Background())
	if !installed {
		t.Fatal("desktop menu bar was not installed during startup")
	}
	app.shutdown(context.Background())
	if !stopped {
		t.Fatal("desktop menu bar was not stopped during shutdown")
	}
}

func TestAppStartupContinuesWhenDesktopMenuBarFails(t *testing.T) {
	app := &App{
		starter: func(context.Context) (*runtime, error) {
			return &runtime{
				apiAddress:   "127.0.0.1:43214",
				sessionToken: "fallback-token",
			}, nil
		},
		startMenuBar: func(show, hide, quit func()) (func(), error) {
			return nil, errors.New("menu bar unavailable")
		},
	}

	app.startup(context.Background())
	response := app.Bootstrap()
	if response.ErrorCode != "" || response.APIBase != "http://127.0.0.1:43214" {
		t.Fatalf("Bootstrap() after menu bar failure = %+v", response)
	}
	app.shutdown(context.Background())
}

func TestAppStartupInstallsAndStopsWindowsSystemTray(t *testing.T) {
	systemTray := &fakeSystemTray{}
	app := &App{
		systemTray: systemTray,
		starter: func(context.Context) (*runtime, error) {
			return &runtime{
				apiAddress:   "127.0.0.1:43215",
				sessionToken: "system-tray-token",
			}, nil
		},
	}

	app.startup(context.Background())
	if !systemTray.hideOnClose {
		t.Fatal("system tray was not installed during startup")
	}
	if systemTray.actions.Show == nil || systemTray.actions.Hide == nil || systemTray.actions.Quit == nil {
		t.Fatal("system tray callbacks were not wired")
	}

	app.shutdown(context.Background())
	if !systemTray.closed {
		t.Fatal("system tray was not stopped during shutdown")
	}
}

type fakeUnreadSource struct {
	bus       *service.EventBus
	principal model.Principal
	token     string
	authErr   error
	mu        sync.Mutex
	unread    int
}

func (s *fakeUnreadSource) Events() *service.EventBus {
	return s.bus
}

func (s *fakeUnreadSource) AuthenticateUserSession(_ context.Context, token string) (model.Principal, error) {
	if s.authErr != nil {
		return model.Principal{}, s.authErr
	}
	if s.token != "" && token != s.token {
		return model.Principal{}, errors.New("user session rejected")
	}
	return s.principal, nil
}

func (s *fakeUnreadSource) Bootstrap(context.Context, model.Principal) (model.Bootstrap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return model.Bootstrap{Unread: s.unread}, nil
}

func (s *fakeUnreadSource) setUnread(count int) {
	s.mu.Lock()
	s.unread = count
	s.mu.Unlock()
}

type fakeNotifier struct {
	mu               sync.Mutex
	initializeCalls  int
	permissionCalls  int
	permissionResult bool
	permissionErr    error
	notified         []notify.Notification
	closed           int
}

func (n *fakeNotifier) Initialize(context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.initializeCalls++
	return nil
}

func (n *fakeNotifier) RequestPermission(context.Context) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.permissionCalls++
	return n.permissionResult, n.permissionErr
}

func (n *fakeNotifier) Notify(_ context.Context, notification notify.Notification) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notified = append(n.notified, notification)
	return nil
}

func (n *fakeNotifier) Close(context.Context) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.closed++
}

func (n *fakeNotifier) notificationCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.notified)
}

func (n *fakeNotifier) notifications() []notify.Notification {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]notify.Notification(nil), n.notified...)
}

func (n *fakeNotifier) permissionCallCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.permissionCalls
}

func (n *fakeNotifier) closeCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.closed
}

func TestUnreadReminderFollowsServiceEvents(t *testing.T) {
	owner := "usr_1"
	source := &fakeUnreadSource{
		bus:       service.NewEventBus(),
		principal: model.Principal{Kind: "user", ID: owner, OwnerID: owner},
		token:     "user-session-token",
		unread:    2,
	}
	systemTray := &fakeSystemTray{}
	menuBarCounts := make(chan int, 8)
	app := &App{
		systemTray:    systemTray,
		menuBarUnread: func(count int) { menuBarCounts <- count },
	}
	stop := app.startUnreadReminder(context.Background(), source, "user-session-token")
	t.Cleanup(stop)

	waitForCondition(t, func() bool {
		unread, _ := systemTray.unreadState()
		return unread == 2
	})

	source.setUnread(5)
	source.bus.Publish(owner, "thread.updated", map[string]string{"threadId": "thr_1"})
	waitForCondition(t, func() bool {
		unread, _ := systemTray.unreadState()
		return unread == 5
	})

	source.setUnread(0)
	source.bus.Publish(owner, "thread.updated", map[string]string{"threadId": "thr_1"})
	waitForCondition(t, func() bool {
		unread, _ := systemTray.unreadState()
		return unread == 0
	})

	for _, want := range []int{2, 5, 0} {
		select {
		case got := <-menuBarCounts:
			if got != want {
				t.Fatalf("menu bar unread = %d, want %d", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("menu bar never received unread count %d", want)
		}
	}
	stop()
}

func TestUnreadReminderIgnoresOtherOwners(t *testing.T) {
	source := &fakeUnreadSource{
		bus:       service.NewEventBus(),
		principal: model.Principal{Kind: "user", ID: "usr_1", OwnerID: "usr_1"},
		token:     "user-session-token",
	}
	systemTray := &fakeSystemTray{}
	app := &App{systemTray: systemTray}
	stop := app.startUnreadReminder(context.Background(), source, "user-session-token")
	t.Cleanup(stop)
	waitForCondition(t, func() bool {
		_, calls := systemTray.unreadState()
		return calls == 1
	})

	source.setUnread(9)
	source.bus.Publish("another-owner", "thread.updated", map[string]string{"threadId": "thr_2"})
	time.Sleep(20 * time.Millisecond)
	if unread, calls := systemTray.unreadState(); unread != 0 || calls != 1 {
		t.Fatalf("foreign owner event reached the tray: unread=%d calls=%d", unread, calls)
	}
	stop()
}

func TestUnreadReminderShowsSystemNotificationForNewMail(t *testing.T) {
	owner := "usr_1"
	source := &fakeUnreadSource{
		bus:       service.NewEventBus(),
		principal: model.Principal{Kind: "user", ID: owner, OwnerID: owner},
		token:     "user-session-token",
		unread:    3,
	}
	systemTray := &fakeSystemTray{}
	notifier := &fakeNotifier{permissionResult: true}
	app := &App{systemTray: systemTray, notifier: notifier}
	stop := app.startUnreadReminder(context.Background(), source, "user-session-token")
	t.Cleanup(stop)
	waitForCondition(t, func() bool {
		unread, _ := systemTray.unreadState()
		return unread == 3
	})

	payload := service.MailReceivedPayload{
		Event: "mail.received", AccountID: "acct_1", Account: "Studio Inbox",
		Email: "studio@example.test", ThreadID: "thr_1", MessageID: "msg_1",
		From: "maya@example.test", FromName: "Maya Lin",
		Subject: "Project update", Preview: "The new draft is ready.",
	}
	source.setUnread(4)
	source.bus.Publish(owner, "mail.received", payload)
	waitForCondition(t, func() bool {
		unread, _ := systemTray.unreadState()
		return unread == 4 && notifier.notificationCount() == 1
	})
	shown := notifier.notifications()[0]
	if shown.ID != "mail:msg_1" || shown.Title != "New mail from Maya Lin" ||
		shown.Subtitle != "Studio Inbox" || shown.Body != "Project update\nThe new draft is ready." {
		t.Fatalf("system notification = %+v", shown)
	}
	if shown.Data["threadId"] != "thr_1" || shown.Data["messageId"] != "msg_1" || shown.Data["accountId"] != "acct_1" {
		t.Fatalf("system notification data = %+v", shown.Data)
	}

	// The same message published twice (for example a sync retry) must not
	// alert twice. thread.updated is a refresh fence: once the tray reflects
	// it, every earlier event has been processed.
	source.setUnread(5)
	source.bus.Publish(owner, "mail.received", payload)
	source.setUnread(6)
	source.bus.Publish(owner, "thread.updated", map[string]any{"threadId": "thr_1", "messageId": "msg_1"})
	waitForCondition(t, func() bool {
		unread, _ := systemTray.unreadState()
		return unread == 6
	})
	if got := notifier.notificationCount(); got != 1 {
		t.Fatalf("duplicate mail event produced %d notifications, want 1", got)
	}

	// A different message alerts normally.
	second := payload
	second.MessageID = "msg_2"
	second.Subject = "Second message"
	source.setUnread(7)
	source.bus.Publish(owner, "mail.received", &second)
	waitForCondition(t, func() bool {
		unread, _ := systemTray.unreadState()
		return unread == 7 && notifier.notificationCount() == 2
	})
	if got := notifier.notifications()[1]; got.ID != "mail:msg_2" || got.Body != "Second message\n"+payload.Preview {
		t.Fatalf("second system notification = %+v", got)
	}
	stop()
}

func TestUnreadReminderClearsWhenSessionIsRejected(t *testing.T) {
	source := &fakeUnreadSource{
		bus:     service.NewEventBus(),
		token:   "valid-token",
		authErr: errors.New("user session rejected"),
	}
	systemTray := &fakeSystemTray{}
	app := &App{systemTray: systemTray, notifier: &fakeNotifier{}}
	stop := app.startUnreadReminder(context.Background(), source, "expired-token")
	t.Cleanup(stop)
	waitForCondition(t, func() bool {
		_, calls := systemTray.unreadState()
		return calls >= 1
	})
	if unread, _ := systemTray.unreadState(); unread != 0 {
		t.Fatalf("rejected session left unread reminder = %d", unread)
	}
	stop()
}

func TestAppShutdownStopsUnreadReminder(t *testing.T) {
	stopped := false
	notifier := &fakeNotifier{}
	app := &App{stopUnread: func() { stopped = true }, notifier: notifier}
	app.shutdown(context.Background())
	if !stopped {
		t.Fatal("shutdown did not stop the unread reminder watcher")
	}
	if notifier.closeCount() != 1 {
		t.Fatalf("shutdown closed the notifier %d times, want 1", notifier.closeCount())
	}
}

func TestSyncUserSessionRequestsNotificationPermissionOnce(t *testing.T) {
	notifier := &fakeNotifier{permissionResult: true}
	app := &App{ctx: context.Background(), notifier: notifier, systemTray: &fakeSystemTray{}}
	app.SyncUserSession("first-token")
	waitForCondition(t, func() bool { return notifier.permissionCallCount() == 1 })
	app.SyncUserSession("second-token")
	app.SyncUserSession("second-token")
	time.Sleep(20 * time.Millisecond)
	if got := notifier.permissionCallCount(); got != 1 {
		t.Fatalf("notification permission requested %d times, want 1", got)
	}
	app.shutdown(context.Background())
}

func TestSyncUserSessionWithoutTokenClearsUnreadReminder(t *testing.T) {
	systemTray := &fakeSystemTray{}
	app := &App{systemTray: systemTray}
	app.setUnreadReminder(4)
	if unread, _ := systemTray.unreadState(); unread != 4 {
		t.Fatalf("seeded tray unread = %d, want 4", unread)
	}
	app.SyncUserSession("")
	waitForCondition(t, func() bool {
		unread, calls := systemTray.unreadState()
		return calls >= 2 && unread == 0
	})
	app.shutdown(context.Background())
}

func TestAppStartupInitializesDesktopNotificationsAndClosesOnShutdown(t *testing.T) {
	notifier := &fakeNotifier{permissionResult: true}
	app := &App{
		notifier: notifier,
		starter: func(context.Context) (*runtime, error) {
			return &runtime{
				apiAddress:   "127.0.0.1:43216",
				sessionToken: "notification-token",
			}, nil
		},
	}
	app.startup(context.Background())
	notifier.mu.Lock()
	initialized := notifier.initializeCalls
	notifier.mu.Unlock()
	if initialized != 1 {
		t.Fatalf("notification centre initialized %d times, want 1", initialized)
	}
	if got := notifier.permissionCallCount(); got != 0 {
		t.Fatalf("startup requested notification permission %d times before a user session existed", got)
	}
	app.shutdown(context.Background())
	if got := notifier.closeCount(); got != 1 {
		t.Fatalf("shutdown closed the notification centre %d times, want 1", got)
	}
}

func waitForCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for condition")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestExternalBrowserURLOnlyAllowsMailSetupPages(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "https://accounts.google.com/signin", want: false},
		{raw: "https://login.microsoftonline.com/common/login", want: false},
		{raw: "https://login.microsoftonline.com/common/oauth2/v2.0/authorize?client_id=test&response_type=code", want: true},
		{raw: "https://login.microsoftonline.com/11111111-1111-1111-1111-111111111111/oauth2/v2.0/authorize", want: true},
		{raw: "https://login.microsoftonline.com/common/oauth2/v2.0/token", want: false},
		{raw: "https://login.microsoftonline.com/common/oauth2/v2.0/authorize#fragment", want: false},
		{raw: "https://myaccount.google.com/apppasswords", want: true},
		{raw: "https://mail.google.com/mail/u/0/#settings/fwdandpop", want: true},
		{raw: "https://microsoft.com/devicelogin", want: false},
		{raw: "https://login.microsoft.com/device", want: false},
		{raw: "https://myaccount.google.com/apppasswords?redirect=unexpected", want: false},
		{raw: "https://mail.google.com/mail/u/0/#settings/general", want: false},
		{raw: "https://microsoft.com/", want: false},
		{raw: "https://microsoft.com/devicelogin?code=unexpected", want: false},
		{raw: "https://attacker.example/devicelogin", want: false},
		{raw: "https://user@microsoft.com/devicelogin", want: false},
	}
	for _, test := range tests {
		parsed, err := url.Parse(test.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := validExternalBrowserURL(parsed); got != test.want {
			t.Fatalf("validExternalBrowserURL(%q) = %v, want %v", test.raw, got, test.want)
		}
	}
}

func TestMailExternalBrowserURLAllowsOnlySafeSchemes(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "https://example.test/message?id=1", want: true},
		{raw: "http://example.test/message", want: true},
		{raw: "mailto:person@example.test?subject=Hello", want: true},
		{raw: "tel:+15551234", want: true},
		{raw: "javascript:alert(1)", want: false},
		{raw: "data:text/html,unsafe", want: false},
		{raw: "file:///tmp/document", want: false},
		{raw: "https://user:password@example.test/", want: false},
		{raw: "mailto://example.test/path", want: false},
		{raw: "tel:", want: false},
	}
	for _, test := range tests {
		parsed, err := url.Parse(test.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := validMailExternalURL(parsed); got != test.want {
			t.Fatalf("validMailExternalURL(%q) = %v, want %v", test.raw, got, test.want)
		}
	}
}

func TestSafeDownloadFilename(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "plain", raw: "report.pdf", want: "report.pdf"},
		{name: "unix traversal", raw: "../../invoice.pdf", want: "invoice.pdf"},
		{name: "windows traversal", raw: `C:\Users\mail\contract.txt`, want: "contract.txt"},
		{name: "cross-platform invalid characters", raw: "bad<name>?.txt", want: "bad_name__.txt"},
		{name: "trailing dots and spaces", raw: "  report.  ", want: "report"},
		{name: "empty", raw: "...", want: "download"},
		{name: "windows reserved device", raw: "CON.txt", want: "download"},
		{name: "windows reserved device with multiple extensions", raw: "CON.tar.gz", want: "download"},
		{name: "windows numbered device", raw: "com1.log", want: "download"},
		{name: "similarly named file", raw: "CONSOLE.txt", want: "CONSOLE.txt"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := safeDownloadFilename(test.raw, "download"); got != test.want {
				t.Fatalf("safeDownloadFilename(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}

func TestWriteUniqueAttachmentFile(t *testing.T) {
	directory := t.TempDir()
	first, err := writeUniqueAttachmentFile(directory, "../../report.pdf", []byte("first"))
	if err != nil {
		t.Fatalf("write first attachment: %v", err)
	}
	second, err := writeUniqueAttachmentFile(directory, "report.pdf", []byte("second"))
	if err != nil {
		t.Fatalf("write second attachment: %v", err)
	}
	if filepath.Base(first) != "report.pdf" || filepath.Base(second) != "report (2).pdf" {
		t.Fatalf("unique attachment paths = %q, %q", first, second)
	}
	if filepath.Dir(first) != directory || filepath.Dir(second) != directory {
		t.Fatalf("attachments escaped target directory: %q, %q", first, second)
	}
	data, err := os.ReadFile(second)
	if err != nil {
		t.Fatalf("read second attachment: %v", err)
	}
	if string(data) != "second" {
		t.Fatalf("second attachment content = %q", data)
	}
}

func TestDesktopInstanceIDIsStablePerProfile(t *testing.T) {
	root := t.TempDir()
	first := desktopInstanceID(filepath.Join(root, "profile"))
	second := desktopInstanceID(filepath.Join(root, ".", "profile"))
	other := desktopInstanceID(filepath.Join(root, "other-profile"))

	if first != second {
		t.Fatalf("desktop instance ID differs after path normalization: %q != %q", first, second)
	}
	if first == other {
		t.Fatalf("distinct profiles shared desktop instance ID %q", first)
	}
}

func TestAcquireProfileLockExcludesSameProfile(t *testing.T) {
	dataDir := t.TempDir()
	first, err := acquireProfileLock(dataDir)
	if err != nil {
		t.Fatalf("acquire first profile lock: %v", err)
	}
	t.Cleanup(func() { _ = first.Unlock() })

	if second, err := acquireProfileLock(dataDir); !errors.Is(err, errProfileLocked) {
		if second != nil {
			_ = second.Unlock()
		}
		t.Fatalf("second profile lock error = %v, want errProfileLocked", err)
	}
	other, err := acquireProfileLock(filepath.Join(t.TempDir(), "other"))
	if err != nil {
		t.Fatalf("acquire other profile lock: %v", err)
	}
	if err := other.Unlock(); err != nil {
		t.Fatalf("release other profile lock: %v", err)
	}
	if err := first.Unlock(); err != nil {
		t.Fatalf("release first profile lock: %v", err)
	}
	retry, err := acquireProfileLock(dataDir)
	if err != nil {
		t.Fatalf("reacquire profile lock after release: %v", err)
	}
	if err := retry.Unlock(); err != nil {
		t.Fatalf("release reacquired profile lock: %v", err)
	}
}

func TestOpenServiceToleratesStaleOAuthConfig(t *testing.T) {
	t.Setenv("OPENMAILX_DATA_KEY", base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, 32)))
	t.Setenv("OPENMAILX_MICROSOFT_CLIENT_ID", "bundled-test-client")
	cases := map[string]string{
		// Written by OpenMailX 0.6.0 and earlier before Gmail moved to app
		// passwords. An upgraded installation keeps this file on disk, so the
		// local service has to start anyway.
		"legacy gmail block": `{
			"gmail": {"clientId": "legacy-gmail-client", "clientSecret": "legacy-secret"},
			"microsoft": {"clientId": "client-id", "tenant": "common"}
		}`,
		"mistyped field": `{"microsoftClientId": "client-id"}`,
		"not json":       `{`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			dataDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dataDir, "oauth.json"), []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			app, err := openService(t.Context(), dataDir)
			if err != nil {
				t.Fatalf("openService() with %s failed: %v", name, err)
			}
			configured := false
			for _, provider := range app.ListMailOAuthProviders() {
				if provider.ID == "microsoft" {
					configured = provider.Configured
				}
			}
			if err := app.Close(); err != nil {
				t.Fatalf("closing service: %v", err)
			}
			if !configured {
				t.Fatalf("openService() with %s left Microsoft OAuth unconfigured", name)
			}
		})
	}
}
