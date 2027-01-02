package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/openmailx/openmailx/internal/buildinfo"
	"github.com/openmailx/openmailx/internal/desktop/menubar"
	"github.com/openmailx/openmailx/internal/desktop/notify"
	"github.com/openmailx/openmailx/internal/desktop/shelltext"
	desktoptray "github.com/openmailx/openmailx/internal/desktop/tray"
	"github.com/openmailx/openmailx/internal/desktop/windowconfig"
	"github.com/openmailx/openmailx/internal/httpapi"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/mcpserver"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/platformcaps"
	"github.com/openmailx/openmailx/internal/security"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
	"github.com/openmailx/openmailx/web"
	"github.com/pkg/browser"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	maxClipboardTextBytes        = 4 << 20
	maxClientDownloadBytes       = 64 << 20
	maxAttachmentFilterJSONBytes = 256 << 10
)

var (
	errDesktopRuntimeNotReady = errors.New("desktop runtime is not ready")
	errProfileLocked          = errors.New("this local profile is already open in another OpenMailX window or service")
)

const defaultServeAddress = "127.0.0.1:8787"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			runServe(os.Args[2:])
			return
		case "mcp-stdio":
			runMCPStdio(os.Args[2:])
			return
		case "version", "--version", "-v":
			fmt.Println("OpenMailX", buildinfo.Version)
			return
		case "uninstall":
			runUninstall(os.Args[2:])
			return
		case "desktop":
			os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		default:
			fmt.Fprintln(os.Stderr, "usage: openmailx [desktop|serve|mcp-stdio|uninstall|version]")
			os.Exit(2)
		}
	}
	runDesktop()
}

type runtime struct {
	service       *service.Service
	sessionToken  string
	httpServer    *http.Server
	apiAddress    string
	instanceID    string
	discoveryPath string
	profileLock   *flock.Flock
}

type App struct {
	mu            sync.Mutex
	ctx           context.Context
	runtime       *runtime
	starter       func(context.Context) (*runtime, error)
	startMenuBar  menuBarStarter
	stopMenuBar   func()
	systemTray    desktoptray.Controller
	menuBarUnread func(int)
	stopUnread    func()
	// notifier is the platform notification-centre adapter (nil when the
	// desktop shell was assembled without one, for example in tests).
	notifier notify.Notifier
	// userSession is the OpenMailX user session token the renderer is using.
	// It is held in memory only and is never logged or persisted here.
	userSession string
	// watcherMu serialises reminder watcher restarts; it is always acquired
	// before mu and released after the previous watcher has stopped.
	watcherMu sync.Mutex
	// permissionMu guards the one-shot notification permission request.
	permissionMu        sync.Mutex
	permissionRequested bool
}

type menuBarStarter func(show, hide, quit func()) (func(), error)

type BootstrapResponse struct {
	APIBase      string `json:"apiBase"`
	SessionToken string `json:"sessionToken"`
	Version      string `json:"version"`
	ErrorCode    string `json:"errorCode,omitempty"`
}

func (a *App) Bootstrap() BootstrapResponse {
	runtime, _, err := a.ensureRuntime()
	if err != nil {
		return BootstrapResponse{
			Version:   buildinfo.Version,
			ErrorCode: desktopErrorCode(err),
		}
	}
	return BootstrapResponse{
		APIBase:      "http://" + runtime.apiAddress,
		SessionToken: runtime.sessionToken,
		Version:      buildinfo.Version,
	}
}

func (a *App) OpenExternalURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return errors.New("invalid external URL")
	}
	runtime, _, runtimeErr := a.ensureRuntime()
	if runtimeErr != nil {
		return runtimeErr
	}
	if parsed.Scheme == "http" &&
		parsed.User == nil &&
		parsed.Host == runtime.apiAddress &&
		parsed.EscapedPath() == "/openapi.yaml" &&
		parsed.RawQuery == "" &&
		parsed.Fragment == "" {
		return browser.OpenURL(parsed.String())
	}
	if !validExternalBrowserURL(parsed) {
		return errors.New("only HTTPS mail setup pages and the local API reference can open in the browser")
	}
	return browser.OpenURL(parsed.String())
}

func (a *App) OpenMailExternalURL(rawURL string) error {
	if len(rawURL) > 8192 || containsControlCharacter(rawURL) {
		return errors.New("invalid external URL")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || !validMailExternalURL(parsed) {
		return errors.New("only web, email, and telephone links can open from mail")
	}
	return browser.OpenURL(parsed.String())
}

func containsControlCharacter(value string) bool {
	for _, character := range value {
		if character < 0x20 || character == 0x7f {
			return true
		}
	}
	return false
}

func validExternalBrowserURL(parsed *url.URL) bool {
	if parsed == nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "login.microsoftonline.com":
		if parsed.Fragment != "" {
			return false
		}
		segments := strings.Split(strings.Trim(parsed.EscapedPath(), "/"), "/")
		return len(segments) == 4 &&
			segments[0] != "" &&
			segments[1] == "oauth2" &&
			segments[2] == "v2.0" &&
			segments[3] == "authorize"
	case "myaccount.google.com":
		return parsed.EscapedPath() == "/apppasswords" &&
			parsed.RawQuery == "" &&
			parsed.Fragment == ""
	case "mail.google.com":
		return parsed.EscapedPath() == "/mail/u/0/" &&
			parsed.RawQuery == "" &&
			parsed.Fragment == "settings/fwdandpop"
	default:
		return false
	}
}

func validMailExternalURL(parsed *url.URL) bool {
	if parsed == nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return parsed.Hostname() != "" && parsed.User == nil
	case "mailto", "tel":
		target := parsed.Opaque
		if target == "" {
			target = strings.TrimLeft(parsed.Path, "/")
		}
		return parsed.Host == "" && target != ""
	default:
		return false
	}
}

func (a *App) CopyText(text string) error {
	if len(text) > maxClipboardTextBytes {
		return errors.New("clipboard text is too large")
	}
	_, ctx, err := a.ensureRuntime()
	if err != nil {
		return err
	}
	return wailsruntime.ClipboardSetText(ctx, text)
}

func (a *App) SaveAttachment(userSessionToken, attachmentID string) (bool, error) {
	runtime, ctx, err := a.ensureRuntime()
	if err != nil {
		return false, err
	}
	principal, err := desktopPrincipal(ctx, runtime, userSessionToken)
	if err != nil {
		return false, err
	}
	attachment, err := runtime.service.DownloadAttachment(ctx, principal, attachmentID)
	if err != nil {
		return false, err
	}
	saved, err := saveWithDialog(ctx, attachment.Filename, func(writer io.Writer) error {
		_, err := writer.Write(attachment.Content)
		return err
	})
	if saved && err == nil {
		if recordErr := runtime.service.RecordAttachmentDownload(ctx, principal, attachment.ID); recordErr != nil {
			slog.Warn("unable to record attachment download", "error", recordErr)
		}
	}
	return saved, err
}

// SaveAttachmentCollection builds a ZIP of matching attachments and lets the
// desktop user choose where to save it. The archive is created only after the
// filters and every matching attachment have been validated.
func (a *App) SaveAttachmentCollection(userSessionToken, filterJSON string) (bool, error) {
	runtime, ctx, err := a.ensureRuntime()
	if err != nil {
		return false, err
	}
	principal, err := desktopPrincipal(ctx, runtime, userSessionToken)
	if err != nil {
		return false, err
	}
	if len(filterJSON) > maxAttachmentFilterJSONBytes {
		return false, errors.New("attachment collection filter is too large")
	}
	filter, err := decodeAttachmentCollectionFilter(filterJSON)
	if err != nil {
		return false, err
	}
	archive, err := runtime.service.BuildAttachmentCollectionArchive(ctx, principal, filter)
	if err != nil {
		return false, err
	}
	defer os.Remove(archive.Path)
	source, err := os.Open(archive.Path)
	if err != nil {
		return false, errors.New("the attachment archive could not be opened")
	}
	defer source.Close()
	saved, err := saveWithDialog(ctx, archive.Filename, func(writer io.Writer) error {
		_, copyErr := io.Copy(writer, source)
		return copyErr
	})
	if saved && err == nil {
		if recordErr := runtime.service.RecordAttachmentDownloads(ctx, principal, archive.AttachmentIDs); recordErr != nil {
			slog.Warn("unable to record attachment collection downloads", "error", recordErr)
		}
	}
	return saved, err
}

// SaveAttachmentCollectionFiles saves every matching attachment into a chosen
// folder without packaging them into a ZIP archive.
func (a *App) SaveAttachmentCollectionFiles(userSessionToken, filterJSON string) (int, error) {
	runtime, ctx, err := a.ensureRuntime()
	if err != nil {
		return 0, err
	}
	principal, err := desktopPrincipal(ctx, runtime, userSessionToken)
	if err != nil {
		return 0, err
	}
	if len(filterJSON) > maxAttachmentFilterJSONBytes {
		return 0, errors.New("attachment collection filter is too large")
	}
	filter, err := decodeAttachmentCollectionFilter(filterJSON)
	if err != nil {
		return 0, err
	}
	result, err := runtime.service.ValidateAttachmentCollectionDownload(ctx, principal, filter)
	if err != nil {
		return 0, err
	}
	directory, err := wailsruntime.OpenDirectoryDialog(ctx, wailsruntime.OpenDialogOptions{})
	if err != nil {
		return 0, fmt.Errorf("selecting save folder: %w", err)
	}
	if directory == "" {
		return 0, nil
	}
	savedIDs := make([]string, 0, len(result.Items))
	var saveErr error
	for _, item := range result.Items {
		if err := ctx.Err(); err != nil {
			saveErr = err
			break
		}
		attachment, err := runtime.service.DownloadAttachment(ctx, principal, item.AttachmentID)
		if err != nil {
			saveErr = err
			break
		}
		if _, err := writeUniqueAttachmentFile(directory, attachment.Filename, attachment.Content); err != nil {
			saveErr = err
			break
		}
		savedIDs = append(savedIDs, attachment.ID)
	}
	if len(savedIDs) > 0 {
		if recordErr := runtime.service.RecordAttachmentDownloads(ctx, principal, savedIDs); recordErr != nil {
			slog.Warn("unable to record attachment collection downloads", "error", recordErr)
		}
	}
	if saveErr != nil {
		return len(savedIDs), saveErr
	}
	return len(savedIDs), nil
}

func decodeAttachmentCollectionFilter(filterJSON string) (service.AttachmentCollectionFilter, error) {
	var filter service.AttachmentCollectionFilter
	decoder := json.NewDecoder(strings.NewReader(filterJSON))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&filter); err != nil {
		return filter, errors.New("attachment collection filter is invalid")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return filter, errors.New("attachment collection filter must be one JSON object")
	}
	return filter, nil
}

func writeUniqueAttachmentFile(directory, rawName string, content []byte) (string, error) {
	filename := safeDownloadFilename(rawName, "attachment")
	extension := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, extension)
	for attempt := 1; ; attempt++ {
		candidate := filename
		if attempt > 1 {
			candidate = fmt.Sprintf("%s (%d)%s", base, attempt, extension)
		}
		target := filepath.Join(directory, candidate)
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("creating attachment file: %w", err)
		}
		writeErr := func() error {
			if _, err := file.Write(content); err != nil {
				return err
			}
			return nil
		}()
		closeErr := file.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			_ = os.Remove(target)
			return "", fmt.Errorf("saving attachment file: %w", err)
		}
		return target, nil
	}
}

func (a *App) SaveBackup(userSessionToken, filename, passphrase string) (bool, error) {
	runtime, ctx, err := a.ensureRuntime()
	if err != nil {
		return false, err
	}
	principal, err := desktopPrincipal(ctx, runtime, userSessionToken)
	if err != nil {
		return false, err
	}
	return saveWithDialog(ctx, filename, func(writer io.Writer) error {
		return runtime.service.ExportBackup(ctx, principal, filename, passphrase, writer)
	})
}

func (a *App) SaveBytes(filename string, data []byte) (bool, error) {
	if len(data) > maxClientDownloadBytes {
		return false, errors.New("download is too large")
	}
	_, ctx, err := a.ensureRuntime()
	if err != nil {
		return false, err
	}
	return saveWithDialog(ctx, filename, func(writer io.Writer) error {
		_, err := writer.Write(data)
		return err
	})
}

func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	startMenuBar := a.startMenuBar
	a.mu.Unlock()
	if startMenuBar != nil {
		stopMenuBar, err := startMenuBar(a.focusWindow, a.hideWindow, a.quitApplication)
		if err != nil {
			slog.Warn("unable to install desktop menu bar item", "error", err)
		} else {
			a.mu.Lock()
			a.stopMenuBar = stopMenuBar
			a.mu.Unlock()
		}
	}
	a.mu.Lock()
	systemTray := a.systemTray
	a.mu.Unlock()
	if systemTray != nil {
		if err := systemTray.Start(ctx, desktoptray.Actions{
			Show: a.focusWindow,
			Hide: a.hideWindow,
			Quit: a.quitApplication,
		}); err != nil {
			slog.Warn("unable to install system tray item", "error", err)
		}
	}
	a.startNotifications(ctx)
	if _, _, err := a.ensureRuntime(); err != nil {
		slog.Error("unable to start desktop service", "error", err)
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.watcherMu.Lock()
	a.mu.Lock()
	runtime := a.runtime
	stopMenuBar := a.stopMenuBar
	systemTray := a.systemTray
	stopUnread := a.stopUnread
	notifier := a.notifier
	a.runtime = nil
	a.stopMenuBar = nil
	a.stopUnread = nil
	a.userSession = ""
	a.ctx = nil
	a.mu.Unlock()
	if stopUnread != nil {
		stopUnread()
	}
	a.watcherMu.Unlock()
	if notifier != nil {
		notifier.Close(ctx)
	}
	if systemTray != nil {
		systemTray.Close()
	}
	if stopMenuBar != nil {
		stopMenuBar()
	}
	if runtime == nil {
		return
	}
	shutdownCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := runtime.close(shutdownCtx); err != nil {
		slog.Error("unable to close desktop service cleanly", "error", err)
	}
}

func (a *App) focusWindow() {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx == nil {
		return
	}
	wailsruntime.WindowUnminimise(ctx)
	wailsruntime.WindowShow(ctx)
}

func (a *App) hideWindow() {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx == nil {
		return
	}
	wailsruntime.WindowHide(ctx)
}

func (a *App) quitApplication() {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx == nil {
		return
	}
	wailsruntime.Quit(ctx)
}

const mailReceivedEventType = "mail.received"

// unreadSource is the slice of the local service that drives the desktop
// new-mail reminder and the system notification centre. It is scoped to the
// signed-in OpenMailX user: the shared bootstrap principal owns no mailboxes,
// so the reminder only follows a real user session token.
type unreadSource interface {
	Events() *service.EventBus
	Bootstrap(context.Context, model.Principal) (model.Bootstrap, error)
	AuthenticateUserSession(context.Context, string) (model.Principal, error)
}

// SyncUserSession binds the desktop new-mail reminder and the notification
// centre to the OpenMailX user session the renderer is actually using. An
// empty token (logout or a rejected session) stops the watcher and clears the
// reminder. The token stays in memory and is never logged.
func (a *App) SyncUserSession(userSessionToken string) {
	token := strings.TrimSpace(userSessionToken)
	a.mu.Lock()
	a.userSession = token
	notifier := a.notifier
	ctx := a.ctx
	a.mu.Unlock()

	go a.restartUnreadWatcher()

	if token != "" && notifier != nil && ctx != nil {
		a.ensureNotificationPermission(ctx, notifier)
	}
}

// startNotifications prepares the host notification centre on the Wails
// lifecycle context. A missing or misconfigured notification centre is never
// fatal: the tray icon and Dock badge remain the guaranteed reminder.
func (a *App) startNotifications(ctx context.Context) {
	a.mu.Lock()
	notifier := a.notifier
	a.mu.Unlock()
	if notifier == nil {
		return
	}
	if err := notifier.Initialize(ctx); err != nil {
		if errors.Is(err, notify.ErrUnsupported) {
			slog.Info("desktop notification centre is not supported on this platform", "error", err)
		} else {
			slog.Warn("unable to initialize desktop notification centre", "error", err)
		}
		return
	}
	a.mu.Lock()
	token := a.userSession
	a.mu.Unlock()
	if token != "" {
		a.ensureNotificationPermission(ctx, notifier)
	}
}

// ensureNotificationPermission asks the host for notification permission once
// a real user session exists. macOS keeps one system setting per app and only
// prompts while the setting is undecided, so a granted or denied app is not
// asked again; a transient failure is retried on the next session sync. The
// host call can wait for the user (macOS blocks until the prompt is answered),
// so it never runs on the window's main thread.
func (a *App) ensureNotificationPermission(ctx context.Context, notifier notify.Notifier) {
	a.permissionMu.Lock()
	if a.permissionRequested {
		a.permissionMu.Unlock()
		return
	}
	a.permissionRequested = true
	a.permissionMu.Unlock()
	go func() {
		allowed, err := notifier.RequestPermission(ctx)
		if err != nil {
			a.permissionMu.Lock()
			a.permissionRequested = false
			a.permissionMu.Unlock()
			if !errors.Is(err, notify.ErrUnsupported) && !errors.Is(err, notify.ErrClosed) {
				slog.Warn("unable to request desktop notification permission", "error", err)
			}
			return
		}
		if !allowed {
			slog.Info("desktop notifications are not authorised; the tray reminder remains available")
		}
	}()
}

// restartUnreadWatcher stops the previous reminder watcher and starts one for
// the current user session and runtime. Restarts are serialised so an old
// watcher can never outlive the state it was started for.
func (a *App) restartUnreadWatcher() {
	a.watcherMu.Lock()
	defer a.watcherMu.Unlock()

	a.mu.Lock()
	stopUnread := a.stopUnread
	token := a.userSession
	activeRuntime := a.runtime
	ctx := a.ctx
	a.stopUnread = nil
	a.mu.Unlock()

	if stopUnread != nil {
		stopUnread()
	}
	if token == "" || ctx == nil || activeRuntime == nil || activeRuntime.service == nil {
		a.setUnreadReminder(0)
		return
	}
	stop := a.startUnreadReminder(ctx, activeRuntime.service, token)

	a.mu.Lock()
	if a.userSession != token || a.runtime != activeRuntime || a.ctx != ctx {
		a.mu.Unlock()
		stop()
		return
	}
	a.stopUnread = stop
	a.mu.Unlock()
}

// startUnreadReminder mirrors the signed-in user's unread mail count onto the
// desktop tray, shows a system notification for every new-mail event and
// returns an idempotent stop function. hostCtx is the Wails lifecycle context
// the notification runtime requires; it never controls cancellation.
func (a *App) startUnreadReminder(hostCtx context.Context, source unreadSource, userSessionToken string) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.watchUnread(ctx, hostCtx, source, userSessionToken)
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

func (a *App) watchUnread(ctx context.Context, hostCtx context.Context, source unreadSource, userSessionToken string) {
	authCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	principal, err := source.AuthenticateUserSession(authCtx, userSessionToken)
	cancel()
	if err != nil {
		// There is no owner to follow for this token, so no reminder may be
		// shown. The renderer clears an expired session on its next request
		// and calls SyncUserSession("").
		a.setUnreadReminder(0)
		return
	}
	owner := principal.OwnerID
	if owner == "" {
		owner = principal.ID
	}
	if owner == "" {
		a.setUnreadReminder(0)
		return
	}
	_, events, unsubscribe := source.Events().Subscribe(owner, ^uint64(0))
	defer unsubscribe()

	a.refreshUnread(ctx, source, principal)
	notified := newNotificationLedger(notificationLedgerLimit)
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			if event.Type == mailReceivedEventType {
				if payload, ok := mailReceivedPayloadOf(event.Data); ok {
					a.showMailNotification(hostCtx, payload, notified)
				}
			}
			a.refreshUnread(ctx, source, principal)
		}
	}
}

func (a *App) refreshUnread(ctx context.Context, source unreadSource, principal model.Principal) {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	bootstrap, err := source.Bootstrap(callCtx, principal)
	if err != nil {
		return
	}
	a.setUnreadReminder(bootstrap.Unread)
}

// mailReceivedPayloadOf accepts the shared payload by value (in-process event
// bus) or pointer (a publisher may hand out &payload).
func mailReceivedPayloadOf(data any) (service.MailReceivedPayload, bool) {
	switch payload := data.(type) {
	case service.MailReceivedPayload:
		return payload, true
	case *service.MailReceivedPayload:
		if payload != nil {
			return *payload, true
		}
	}
	return service.MailReceivedPayload{}, false
}

// mailNotification maps the shared new-mail payload onto the desktop
// notification contract. Title and body reuse the shared wording so the
// system notification says exactly what webhook and push alerts say; the
// subtitle only adds the mailbox name on the hosts that render it.
func mailNotification(payload service.MailReceivedPayload) notify.Notification {
	return notify.Notification{
		ID:       "mail:" + payload.MessageID,
		Title:    payload.NotificationTitle(),
		Subtitle: strings.TrimSpace(payload.Account),
		Body:     payload.NotificationText(),
		Data: map[string]any{
			"accountId": payload.AccountID,
			"threadId":  payload.ThreadID,
			"messageId": payload.MessageID,
		},
	}
}

func (a *App) showMailNotification(hostCtx context.Context, payload service.MailReceivedPayload, notified *notificationLedger) {
	if hostCtx == nil || payload.MessageID == "" {
		return
	}
	a.mu.Lock()
	notifier := a.notifier
	a.mu.Unlock()
	if notifier == nil {
		return
	}
	if notified != nil && !notified.add(payload.MessageID) {
		return
	}
	if err := notifier.Notify(hostCtx, mailNotification(payload)); err != nil {
		// The tray reminder already carries the unread count, so a refused or
		// unavailable notification centre is logged and never blocks mail.
		if !errors.Is(err, notify.ErrClosed) && !errors.Is(err, notify.ErrUnsupported) {
			slog.Warn("unable to show desktop notification for new mail", "error", err)
		}
	}
}

const notificationLedgerLimit = 256

// notificationLedger remembers which messages already produced a system
// notification so a duplicate event cannot alert twice.
type notificationLedger struct {
	mu    sync.Mutex
	seen  map[string]struct{}
	order []string
	limit int
}

func newNotificationLedger(limit int) *notificationLedger {
	if limit <= 0 {
		limit = notificationLedgerLimit
	}
	return &notificationLedger{seen: make(map[string]struct{}, limit), limit: limit}
}

func (l *notificationLedger) add(messageID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.seen[messageID]; exists {
		return false
	}
	if len(l.order) >= l.limit {
		delete(l.seen, l.order[0])
		l.order = l.order[1:]
	}
	l.seen[messageID] = struct{}{}
	l.order = append(l.order, messageID)
	return true
}

func (a *App) setUnreadReminder(count int) {
	if count < 0 {
		count = 0
	}
	a.mu.Lock()
	systemTray := a.systemTray
	menuBarUnread := a.menuBarUnread
	a.mu.Unlock()
	if systemTray != nil {
		systemTray.SetUnread(count)
	}
	if menuBarUnread != nil {
		menuBarUnread(count)
	}
}

func (a *App) beforeClose(context.Context) bool {
	a.mu.Lock()
	systemTray := a.systemTray
	a.mu.Unlock()
	if systemTray == nil || !systemTray.ShouldHideOnClose() {
		return false
	}
	a.hideWindow()
	return true
}

func (a *App) ensureRuntime() (*runtime, context.Context, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runtime != nil && a.ctx != nil {
		return a.runtime, a.ctx, nil
	}
	if a.ctx == nil {
		return nil, nil, errDesktopRuntimeNotReady
	}
	starter := a.starter
	if starter == nil {
		starter = func(ctx context.Context) (*runtime, error) {
			return startRuntime(
				ctx,
				dataDirectory(),
				"127.0.0.1:0",
				platformcaps.ProfileDefaultDesktop,
			)
		}
	}
	runtime, err := starter(a.ctx)
	if err != nil {
		return nil, a.ctx, err
	}
	a.runtime = runtime
	// A user session may already be known when the runtime is (re)created.
	// Rebind the reminder watcher once the lock is released; without a user
	// session the watcher stays stopped because the shared bootstrap
	// principal owns no mailboxes.
	go a.restartUnreadWatcher()
	return runtime, a.ctx, nil
}

func desktopPrincipal(ctx context.Context, runtime *runtime, userSessionToken string) (model.Principal, error) {
	principal, err := runtime.service.AuthenticateUserSession(ctx, userSessionToken)
	if err != nil {
		return model.Principal{}, err
	}
	if _, err := runtime.service.TouchPINUnlocked(ctx, principal); err != nil {
		return model.Principal{}, err
	}
	return principal, nil
}

func desktopErrorCode(err error) string {
	switch {
	case errors.Is(err, errProfileLocked):
		return "PROFILE_LOCKED"
	default:
		return "DESKTOP_UNAVAILABLE"
	}
}

func saveWithDialog(ctx context.Context, filename string, write func(io.Writer) error) (bool, error) {
	selected, err := wailsruntime.SaveFileDialog(ctx, wailsruntime.SaveDialogOptions{
		DefaultFilename:      safeDownloadFilename(filename, "download"),
		CanCreateDirectories: true,
	})
	if err != nil {
		return false, fmt.Errorf("selecting save location: %w", err)
	}
	if selected == "" {
		return false, nil
	}
	file, err := os.OpenFile(selected, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return false, fmt.Errorf("opening selected file: %w", err)
	}
	writeErr := write(file)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return false, fmt.Errorf("saving selected file: %w", err)
	}
	return true, nil
}

func safeDownloadFilename(name, fallback string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if separator := strings.LastIndexByte(name, '/'); separator >= 0 {
		name = name[separator+1:]
	}
	name = strings.Map(func(char rune) rune {
		if char < 32 || char == 127 || strings.ContainsRune(`<>:"/\|?*`, char) {
			return '_'
		}
		return char
	}, name)
	name = strings.TrimSpace(strings.Trim(name, ". "))
	if name == "" || isWindowsReservedFilename(name) {
		return fallback
	}
	return name
}

func isWindowsReservedFilename(name string) bool {
	base := strings.ToUpper(name)
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	base = strings.TrimRight(base, " .")
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func runDesktop() {
	dist, err := fs.Sub(web.Assets, "dist")
	if err != nil {
		fmt.Fprintln(os.Stderr, "frontend assets are unavailable:", err)
		os.Exit(1)
	}
	trayIcon, trayIconErr := fs.ReadFile(dist, "favicon.ico")
	if trayIconErr != nil {
		slog.Warn("system tray icon is unavailable", "error", trayIconErr)
	}
	// The menu bar and tray are native surfaces, so they follow the host
	// language instead of the web locale bundles.
	shellText := shelltext.For(shelltext.System())
	app := &App{
		systemTray:    desktoptray.New(trayIcon, shellText),
		menuBarUnread: menubar.SetUnread,
		notifier:      notify.New(),
		startMenuBar: func(show, hide, quit func()) (func(), error) {
			return menubar.Start(menubar.Actions{
				Show: show,
				Hide: hide,
				Quit: quit,
			}, shellText)
		},
	}
	dataDir := dataDirectory()
	window := windowconfig.Default()
	desktop := desktopWindowOptions(window)
	desktop.HideWindowOnClose = goruntime.GOOS == "darwin"
	desktop.BackgroundColour = &options.RGBA{R: 242, G: 241, B: 237, A: 1}
	desktop.AssetServer = &assetserver.Options{Assets: dist}
	desktop.OnStartup = app.startup
	desktop.OnBeforeClose = app.beforeClose
	desktop.OnShutdown = app.shutdown
	desktop.Bind = []any{app}
	desktop.SingleInstanceLock = &options.SingleInstanceLock{
		UniqueId: desktopInstanceID(dataDir),
		OnSecondInstanceLaunch: func(options.SecondInstanceData) {
			app.focusWindow()
		},
	}
	if err := wails.Run(&desktop); err != nil {
		fmt.Fprintln(os.Stderr, "unable to start desktop window:", err)
		os.Exit(1)
	}
}

// desktopWindowOptions returns the window contract shared by every desktop
// build: a native frame with a title bar so the window can be dragged by the
// system chrome, freely resized, and zoomed.
//
// The macOS options are always present because Wails leaves the green zoom
// button disabled when they are nil, which takes zoom and full screen away from
// the macOS window. An empty value keeps the default title bar and appearance
// while leaving zoom enabled.
func desktopWindowOptions(window windowconfig.Config) options.App {
	return options.App{
		Title:     "OpenMailX",
		Width:     window.Width,
		Height:    window.Height,
		MinWidth:  window.MinWidth,
		MinHeight: window.MinHeight,
		Frameless: false,
		Mac:       &mac.Options{},
	}
}

func runServe(args []string) {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	address := flags.String("address", defaultServeAddress, "loopback address for REST, MCP and the local web app")
	strictPort := flags.Bool("strict-port", false, "fail instead of choosing another loopback port when the address is occupied")
	_ = flags.Parse(args)
	if host, _, err := net.SplitHostPort(*address); err != nil || (host != "127.0.0.1" && host != "localhost") {
		fmt.Fprintln(os.Stderr, "refusing to listen outside 127.0.0.1 or localhost")
		os.Exit(2)
	}
	dataDir := dataDirectory()
	runtime, err := startRuntime(
		context.Background(),
		dataDir,
		*address,
		platformcaps.ProfileDefaultWeb,
	)
	if err != nil && errors.Is(err, errProfileLocked) {
		if existing, ok := waitRuntimeDiscovery(
			context.Background(),
			runtimeDiscoveryPath(dataDir),
			2*time.Second,
		); ok {
			fmt.Printf(
				"OpenMailX %s is already running.\nLocal app: http://%s\nMCP endpoint: http://%s/mcp\n",
				buildinfo.Version,
				existing.Address,
				existing.Address,
			)
			return
		}
	}
	if err != nil && shouldFallbackServeAddress(*strictPort, err) {
		runtime, err = startRuntime(
			context.Background(),
			dataDir,
			"127.0.0.1:0",
			platformcaps.ProfileDefaultWeb,
		)
		if err == nil {
			fmt.Fprintf(os.Stderr, "Address %s is in use; using http://%s instead.\n", *address, runtime.apiAddress)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "unable to start service:", err)
		os.Exit(1)
	}
	fmt.Printf("OpenMailX %s\nLocal app: http://%s\nMCP endpoint: http://%s/mcp\n", buildinfo.Version, runtime.apiAddress, runtime.apiAddress)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := runtime.close(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "unable to close service cleanly:", err)
	}
}

func isAddressInUseError(err error) bool {
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr) && errors.Is(opErr.Err, syscall.EADDRINUSE)
}

func shouldFallbackServeAddress(strictPort bool, err error) bool {
	return !strictPort && isAddressInUseError(err)
}

func runMCPStdio(args []string) {
	flags := flag.NewFlagSet("mcp-stdio", flag.ExitOnError)
	_ = flags.Parse(args)
	token := strings.TrimSpace(os.Getenv("OPENMAILX_MCP_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "OPENMAILX_MCP_TOKEN is required")
		os.Exit(2)
	}
	ctx := context.Background()
	dataDir := dataDirectory()
	profileLock, err := acquireProfileLock(dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "unable to lock local profile:", err)
		os.Exit(1)
	}
	app, err := openService(ctx, dataDir)
	if err != nil {
		_ = profileLock.Unlock()
		fmt.Fprintln(os.Stderr, "unable to open local profile:", err)
		os.Exit(1)
	}
	defer func() {
		if err := app.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "unable to close local service:", err)
		}
		if err := profileLock.Unlock(); err != nil {
			fmt.Fprintln(os.Stderr, "unable to release local profile lock:", err)
		}
	}()
	principal, err := app.AuthenticateMcp(ctx, token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "MCP grant is invalid or revoked")
		os.Exit(1)
	}
	server := mcpserver.New(app, principal)
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "MCP server stopped:", err)
		os.Exit(1)
	}
}

func startRuntime(
	ctx context.Context,
	dataDir string,
	address string,
	profile platformcaps.Profile,
) (*runtime, error) {
	profileLock, err := acquireProfileLock(dataDir)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		_ = profileLock.Unlock()
		return nil, fmt.Errorf("binding local server: %w", err)
	}
	serving := false
	defer func() {
		if !serving {
			_ = listener.Close()
		}
	}()
	app, err := openService(ctx, dataDir)
	if err != nil {
		_ = profileLock.Unlock()
		return nil, err
	}
	instanceID, err := security.NewID("runtime")
	if err != nil {
		_ = app.Close()
		_ = profileLock.Unlock()
		return nil, err
	}
	token, err := httpapi.NewSessionToken()
	if err != nil {
		_ = app.Close()
		_ = profileLock.Unlock()
		return nil, err
	}
	app.StartBackground()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	api := httpapi.NewWithCapabilities(
		app,
		token,
		logger,
		platformcaps.New(profile, platformcaps.Conditions{}),
	)
	api.SetInstanceID(instanceID)
	api.SetAllowedHosts(allowedHostsFromEnv())
	apiHandler := api.Handler()
	mcpHandler := mcpserver.NewHTTPHandler(app)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/") {
			mcpHandler.ServeHTTP(w, r)
			return
		}
		apiHandler.ServeHTTP(w, r)
	})
	apiAddress := listener.Addr().String()
	discoveryPath := ""
	if path, discoveryErr := writeRuntimeDiscovery(dataDir, runtimeDiscoveryRecord{
		InstanceID: instanceID,
		Address:    apiAddress,
		PID:        os.Getpid(),
		Version:    buildinfo.Version,
		StartedAt:  time.Now().UTC().Format(time.RFC3339Nano),
	}); discoveryErr != nil {
		logger.Warn("unable to publish runtime discovery", "error", discoveryErr)
	} else {
		discoveryPath = path
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("local server stopped", "error", err)
		}
	}()
	serving = true
	return &runtime{
		service:       app,
		sessionToken:  token,
		httpServer:    server,
		apiAddress:    apiAddress,
		instanceID:    instanceID,
		discoveryPath: discoveryPath,
		profileLock:   profileLock,
	}, nil
}

func acquireProfileLock(dataDir string) (*flock.Flock, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating data directory: %w", err)
	}
	profileLock := flock.New(filepath.Join(dataDir, "openmailx.lock"))
	locked, err := profileLock.TryLock()
	if err != nil {
		return nil, fmt.Errorf("locking local profile: %w", err)
	}
	if !locked {
		return nil, errProfileLocked
	}
	return profileLock, nil
}

func (r *runtime) close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if r.discoveryPath != "" {
		if err := removeRuntimeDiscovery(r.discoveryPath, r.instanceID); err != nil {
			slog.Error("unable to remove runtime discovery", "error", err)
		}
	}
	if r.httpServer != nil {
		if err := r.httpServer.Shutdown(ctx); err != nil {
			return fmt.Errorf("shutting down local server: %w", err)
		}
	}
	if r.service != nil {
		if err := r.service.CloseContext(ctx); err != nil {
			return fmt.Errorf("closing local service: %w", err)
		}
	}
	if r.profileLock != nil {
		if err := r.profileLock.Unlock(); err != nil {
			return fmt.Errorf("releasing local profile lock: %w", err)
		}
	}
	return nil
}

func desktopInstanceID(dataDir string) string {
	absolutePath, err := filepath.Abs(dataDir)
	if err != nil {
		absolutePath = filepath.Clean(dataDir)
	}
	sum := sha256.Sum256([]byte(absolutePath))
	return fmt.Sprintf("openmailx-%x", sum[:16])
}

func openService(ctx context.Context, dataDir string) (*service.Service, error) {
	key, err := (security.SystemKeySource{DataDir: dataDir}).LoadOrCreate("default")
	if err != nil {
		return nil, err
	}
	database, err := store.Open(ctx, filepath.Join(dataDir, "openmailx.db"), key)
	if err != nil {
		return nil, err
	}
	oauthConfig, err := mailoauth.LoadConfig(dataDir)
	if err != nil {
		// A stale or mistyped oauth.json only affects Microsoft browser
		// sign-in. Skip that file and keep environment or bundled values
		// instead of refusing to start the local service, which would leave
		// the whole client unusable behind a "cannot connect" screen.
		slog.Warn("ignoring unreadable OAuth configuration", "error", err)
		oauthConfig = mailoauth.DefaultConfig()
	}
	return service.NewWithOAuth(database, oauthConfig), nil
}

func dataDirectory() string {
	if value := strings.TrimSpace(os.Getenv("OPENMAILX_DATA_DIR")); value != "" {
		return value
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "openmailx")
}

// allowedHostsFromEnv reads the operator-approved host authorities that may
// reach the web API in addition to loopback.
// It is used by published web and Docker deployments; "*" allows any Host.
func allowedHostsFromEnv() []string {
	raw := strings.TrimSpace(os.Getenv("OPENMAILX_ALLOWED_HOSTS"))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	hosts := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			hosts = append(hosts, value)
		}
	}
	return hosts
}
