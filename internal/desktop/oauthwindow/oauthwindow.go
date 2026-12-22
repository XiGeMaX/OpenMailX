package oauthwindow

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Mode describes which browser surface completed the authorization request.
type Mode string

const (
	ModeDedicatedWindow Mode = "dedicated-window"
	ModeSystemBrowser   Mode = "system-browser"
)

const appWindowSize = "--window-size=560,760"

type browserKind uint8

const (
	browserUnknown browserKind = iota
	browserChromium
	browserFirefox
)

type preferredBrowser struct {
	kind       browserKind
	executable string
}

type launcher struct {
	findDefaultBrowser func() preferredBrowser
	findBrowser        func() string
	openDefault        func(authorizationURL string) error
	startWindow        func(browserPath, profileDirectory, authorizationURL string, onCallback func(string), onClosed func()) (windowProcess, error)
	startFirefoxWindow func(browserPath, profileDirectory, authorizationURL string, onCallback func(string), onClosed func()) (windowProcess, error)
}

type windowProcess struct {
	alive     func() bool
	terminate func() error
}

type managedWindow struct {
	process windowProcess
	active  atomic.Bool
}

// Manager owns authorization windows so desktop controls can close them
// without relying on a browser's script window-close policy.
type Manager struct {
	mu       sync.Mutex
	launcher launcher
	// The dedicated browser profile isolates authorization from everyday tabs
	// while retaining the provider sign-in for later mailbox connections.
	profileDirectory string
	windows          map[string]*managedWindow
}

func NewManager(profileDirectory string) *Manager {
	return &Manager{
		launcher:         platformLauncher(),
		profileDirectory: profileDirectory,
		windows:          make(map[string]*managedWindow),
	}
}

// Open first uses the operating system's normal default-browser surface so
// providers see the user's everyday browser instead of an automation window.
// If that launch fails, Chromium and Firefox can launch an isolated protocol
// window that intercepts the callback before navigation.
func (m *Manager) Open(
	flowID, authorizationURL string,
	onCallback func(callbackURL string),
	windowClosed func(),
) (Mode, error) {
	if err := ValidateAuthorizationURL(authorizationURL); err != nil {
		return "", err
	}
	if strings.TrimSpace(flowID) == "" {
		return "", errors.New("mailbox authorization flow is missing")
	}
	if onCallback == nil {
		return "", errors.New("mailbox authorization callback handler is missing")
	}
	parsed, err := url.Parse(authorizationURL)
	if err != nil || flowID != parsed.Query().Get("state") {
		return "", errors.New("mailbox authorization window does not match its flow")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if current, exists := m.windows[flowID]; exists {
		if processAlive(current.process) {
			return ModeDedicatedWindow, nil
		}
		return "", errors.New("the mailbox authorization window for this flow has already closed")
	}
	m.closeAllLocked()

	if m.launcher.openDefault != nil {
		if err := m.launcher.openDefault(authorizationURL); err == nil {
			return ModeSystemBrowser, nil
		}
	}

	window := &managedWindow{}
	window.active.Store(true)
	guardedCallback := func(callbackURL string) {
		if window.active.CompareAndSwap(true, false) {
			onCallback(callbackURL)
		}
	}
	guardedClose := func() {
		if window.active.CompareAndSwap(true, false) && windowClosed != nil {
			windowClosed()
		}
	}

	var preferred preferredBrowser
	if m.launcher.findDefaultBrowser != nil {
		preferred = m.launcher.findDefaultBrowser()
	}
	if preferred.kind != browserUnknown && strings.TrimSpace(preferred.executable) != "" {
		if process, err := m.startPreferredWindow(
			preferred,
			authorizationURL,
			guardedCallback,
			guardedClose,
		); err == nil {
			window.process = process
			m.windows[flowID] = window
			return ModeDedicatedWindow, nil
		}
	}

	if browserPath := m.launcher.findBrowser(); browserPath != "" && m.launcher.startWindow != nil {
		if process, err := m.startBrowserWindow(
			browserChromium,
			browserPath,
			"chromium",
			authorizationURL,
			guardedCallback,
			guardedClose,
		); err == nil {
			window.process = process
			m.windows[flowID] = window
			return ModeDedicatedWindow, nil
		}
	}
	window.active.Store(false)
	return "", errors.New("unable to open the default browser or a compatible authorization window")
}

func (m *Manager) startPreferredWindow(
	preferred preferredBrowser,
	authorizationURL string,
	onCallback func(string),
	onClosed func(),
) (windowProcess, error) {
	switch preferred.kind {
	case browserChromium:
		return m.startBrowserWindow(
			browserChromium,
			preferred.executable,
			"chromium",
			authorizationURL,
			onCallback,
			onClosed,
		)
	case browserFirefox:
		return m.startBrowserWindow(
			browserFirefox,
			preferred.executable,
			"firefox",
			authorizationURL,
			onCallback,
			onClosed,
		)
	default:
		return windowProcess{}, errors.New("the default browser cannot use a managed authorization window")
	}
}

func (m *Manager) startBrowserWindow(
	kind browserKind,
	browserPath, profileName, authorizationURL string,
	onCallback func(string),
	onClosed func(),
) (windowProcess, error) {
	profileDirectory := filepath.Join(
		m.profileDirectory,
		profileName,
		browserProfileLeaf(browserPath),
	)
	if err := os.MkdirAll(profileDirectory, 0o700); err != nil {
		return windowProcess{}, fmt.Errorf("preparing the authorization window profile: %w", err)
	}
	if err := os.Chmod(profileDirectory, 0o700); err != nil {
		return windowProcess{}, fmt.Errorf("securing the authorization window profile: %w", err)
	}
	switch kind {
	case browserChromium:
		if m.launcher.startWindow == nil {
			return windowProcess{}, errors.New("no Chromium authorization window launcher is available")
		}
		return m.launcher.startWindow(browserPath, profileDirectory, authorizationURL, onCallback, onClosed)
	case browserFirefox:
		if m.launcher.startFirefoxWindow == nil {
			return windowProcess{}, errors.New("no Firefox authorization window launcher is available")
		}
		return m.launcher.startFirefoxWindow(browserPath, profileDirectory, authorizationURL, onCallback, onClosed)
	default:
		return windowProcess{}, errors.New("unknown authorization browser")
	}
}

func browserProfileLeaf(browserPath string) string {
	normalizedPath := filepath.Clean(browserPath)
	var label strings.Builder
	for _, character := range strings.ToLower(filepath.Base(normalizedPath)) {
		if (character >= 'a' && character <= 'z') ||
			(character >= '0' && character <= '9') ||
			character == '-' || character == '_' {
			label.WriteRune(character)
		} else {
			label.WriteByte('-')
		}
	}
	safeLabel := strings.Trim(label.String(), "-")
	if safeLabel == "" {
		safeLabel = "browser"
	}
	if len(safeLabel) > 32 {
		safeLabel = safeLabel[:32]
	}
	digest := sha256.Sum256([]byte(normalizedPath))
	return fmt.Sprintf("%s-%x", safeLabel, digest[:8])
}

func (m *Manager) Close(flowID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	process, exists := m.windows[flowID]
	if !exists {
		return
	}
	delete(m.windows, flowID)
	process.active.Store(false)
	closeManagedWindow(process.process)
}

func (m *Manager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeAllLocked()
}

func (m *Manager) closeAllLocked() {
	for flowID, window := range m.windows {
		delete(m.windows, flowID)
		window.active.Store(false)
		closeManagedWindow(window.process)
	}
}

func closeManagedWindow(process windowProcess) {
	terminateProcess(process)
	deadline := time.Now().Add(time.Second)
	for processAlive(process) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
}

func processAlive(process windowProcess) bool {
	return process.alive != nil && process.alive()
}

func terminateProcess(process windowProcess) {
	if process.terminate != nil {
		_ = process.terminate()
	}
}

func startAppWindow(browserPath, profileDirectory, authorizationURL string) (windowProcess, error) {
	command := exec.Command(
		browserPath,
		"--app="+authorizationURL,
		"--user-data-dir="+profileDirectory,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-mode",
		appWindowSize,
	)
	if err := command.Start(); err != nil {
		return windowProcess{}, err
	}
	done := make(chan struct{})
	go func() {
		_ = command.Wait()
		close(done)
	}()
	return windowProcess{
		alive: func() bool {
			select {
			case <-done:
				return false
			default:
				return true
			}
		},
		terminate: func() error {
			if command.Process == nil {
				return nil
			}
			return command.Process.Kill()
		},
	}, nil
}

func firstExistingFile(candidates []string) string {
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// ValidateAuthorizationURL limits the desktop bridge to the two official
// authorization endpoints and the parameters generated by OpenMailX.
func ValidateAuthorizationURL(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Host == "" || parsed.Fragment != "" {
		return errors.New("invalid mailbox authorization URL")
	}

	validEndpoint := false
	switch strings.ToLower(parsed.Hostname()) {
	case "accounts.google.com":
		validEndpoint = parsed.Port() == "" && parsed.EscapedPath() == "/o/oauth2/v2/auth"
	case "login.microsoftonline.com":
		segments := strings.Split(strings.Trim(parsed.EscapedPath(), "/"), "/")
		validEndpoint = len(segments) == 4 &&
			segments[0] != "" &&
			segments[1] == "oauth2" &&
			segments[2] == "v2.0" &&
			segments[3] == "authorize"
	}
	if !validEndpoint {
		return errors.New("this authorization page is not from Gmail or Microsoft")
	}

	query := parsed.Query()
	if query.Get("response_type") != "code" ||
		query.Get("client_id") == "" ||
		query.Get("state") == "" ||
		query.Get("code_challenge") == "" ||
		query.Get("code_challenge_method") != "S256" {
		return errors.New("the mailbox authorization request is incomplete")
	}
	if err := validateRedirectURI(query.Get("redirect_uri")); err != nil {
		return err
	}
	return nil
}

func validateRedirectURI(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil ||
		parsed.User != nil ||
		parsed.Hostname() == "" ||
		!strings.HasSuffix(parsed.EscapedPath(), "/oauth/callback") ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return errors.New("the mailbox authorization callback is invalid")
	}
	switch parsed.Scheme {
	case "https":
		return nil
	case "http":
		if !isLoopbackHTTPHost(parsed.Hostname()) {
			return errors.New("plain HTTP mailbox authorization callbacks must use a loopback host")
		}
		port, err := strconv.Atoi(parsed.Port())
		if err != nil || port < 1 || port > 65535 {
			return errors.New("the mailbox authorization callback port is invalid")
		}
	default:
		return errors.New("the mailbox authorization callback must use HTTPS or localhost HTTP")
	}
	return nil
}

func isLoopbackHTTPHost(hostname string) bool {
	hostname = strings.TrimSuffix(strings.ToLower(hostname), ".")
	if hostname == "localhost" {
		return true
	}
	ip := net.ParseIP(hostname)
	return ip != nil && ip.IsLoopback()
}
