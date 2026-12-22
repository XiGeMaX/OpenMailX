package oauthwindow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	devToolsReadyTimeout = 8 * time.Second
	cdpControlTimeout    = 3 * time.Second
	browserCloseTimeout  = 800 * time.Millisecond
)

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cdpReply struct {
	result json.RawMessage
	err    error
}

type cdpEvent struct {
	sessionID string
	method    string
	params    json.RawMessage
}

type oauthCallbackResult struct {
	url string
	err error
}

type cdpClient struct {
	conn      *websocket.Conn
	nextID    atomic.Int64
	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[int64]chan cdpReply
	events    chan cdpEvent
	done      chan struct{}
	closeOnce sync.Once

	closeMu  sync.Mutex
	closeErr error
}

func newCDPClient(ctx context.Context, endpoint string) (*cdpClient, error) {
	dialer := websocket.Dialer{
		HandshakeTimeout: cdpControlTimeout,
	}
	conn, _, err := dialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		return nil, err
	}
	client := &cdpClient{
		conn:    conn,
		pending: make(map[int64]chan cdpReply),
		events:  make(chan cdpEvent, 64),
		done:    make(chan struct{}),
	}
	go client.readLoop()
	return client, nil
}

func (c *cdpClient) readLoop() {
	for {
		var message struct {
			ID        int64           `json:"id"`
			SessionID string          `json:"sessionId"`
			Method    string          `json:"method"`
			Params    json.RawMessage `json:"params"`
			Result    json.RawMessage `json:"result"`
			Error     *cdpError       `json:"error"`
		}
		if err := c.conn.ReadJSON(&message); err != nil {
			c.shutdown(err)
			return
		}
		if message.ID != 0 {
			c.pendingMu.Lock()
			waiter := c.pending[message.ID]
			delete(c.pending, message.ID)
			c.pendingMu.Unlock()
			if waiter == nil {
				continue
			}
			var callErr error
			if message.Error != nil {
				callErr = fmt.Errorf("DevTools %s (%d)", message.Error.Message, message.Error.Code)
			}
			waiter <- cdpReply{result: message.Result, err: callErr}
			continue
		}
		if message.Method == "" {
			continue
		}
		event := cdpEvent{
			sessionID: message.SessionID,
			method:    message.Method,
			params:    message.Params,
		}
		select {
		case c.events <- event:
		case <-c.done:
			return
		}
	}
}

func (c *cdpClient) call(
	ctx context.Context,
	sessionID, method string,
	params any,
) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	waiter := make(chan cdpReply, 1)
	c.pendingMu.Lock()
	select {
	case <-c.done:
		c.pendingMu.Unlock()
		return nil, c.err()
	default:
	}
	c.pending[id] = waiter
	c.pendingMu.Unlock()

	message := map[string]any{"id": id, "method": method}
	if sessionID != "" {
		message["sessionId"] = sessionID
	}
	if params != nil {
		message["params"] = params
	}
	if err := c.writeJSON(message); err != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, err
	}

	select {
	case reply := <-waiter:
		return reply.result, reply.err
	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.err()
	}
}

func (c *cdpClient) send(
	sessionID, method string,
	params any,
) error {
	id := c.nextID.Add(1)
	message := map[string]any{"id": id, "method": method}
	if sessionID != "" {
		message["sessionId"] = sessionID
	}
	if params != nil {
		message["params"] = params
	}
	return c.writeJSON(message)
}

func (c *cdpClient) writeJSON(value any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.done:
		return c.err()
	default:
	}
	return c.conn.WriteJSON(value)
}

func (c *cdpClient) shutdown(err error) {
	c.closeOnce.Do(func() {
		c.closeMu.Lock()
		c.closeErr = err
		c.closeMu.Unlock()
		close(c.done)
		_ = c.conn.Close()

		c.pendingMu.Lock()
		pending := c.pending
		c.pending = make(map[int64]chan cdpReply)
		c.pendingMu.Unlock()
		for _, waiter := range pending {
			waiter <- cdpReply{err: err}
		}
	})
}

func (c *cdpClient) close() {
	c.shutdown(errors.New("authorization window closed"))
}

func (c *cdpClient) err() error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closeErr != nil {
		return c.closeErr
	}
	return errors.New("authorization window closed")
}

func startOAuthWindow(
	browserPath, profileDirectory, authorizationURL string,
	onCallback func(callbackURL string),
	windowClosed func(),
) (windowProcess, error) {
	parsedAuthorization, err := url.Parse(authorizationURL)
	if err != nil {
		return windowProcess{}, errors.New("invalid mailbox authorization URL")
	}
	expectedState := strings.TrimSpace(parsedAuthorization.Query().Get("state"))
	redirectURI := strings.TrimSpace(parsedAuthorization.Query().Get("redirect_uri"))
	if expectedState == "" {
		return windowProcess{}, errors.New("mailbox authorization state is missing")
	}
	if err := validateRedirectURI(redirectURI); err != nil {
		return windowProcess{}, err
	}
	if onCallback == nil {
		return windowProcess{}, errors.New("mailbox authorization callback handler is missing")
	}

	activePortPath := filepath.Join(profileDirectory, "DevToolsActivePort")
	if err := os.Remove(activePortPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return windowProcess{}, fmt.Errorf("clearing stale authorization window endpoint: %w", err)
	}
	command := exec.Command(
		browserPath,
		"--app=about:blank",
		"--user-data-dir="+profileDirectory,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-mode",
		"--disable-sync",
		"--disable-restore-session-state",
		"--no-service-autorun",
		"--remote-debugging-port=0",
		"--remote-debugging-address=127.0.0.1",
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

	alive := func() bool {
		select {
		case <-done:
			return false
		default:
			return true
		}
	}
	watchCtx, cancelWatch := context.WithCancel(context.Background())
	var client *cdpClient
	var terminateOnce sync.Once
	var terminateErr error
	terminate := func() error {
		terminateOnce.Do(func() {
			cancelWatch()
			if client != nil {
				_ = client.send("", "Browser.close", nil)
			}
			if alive() {
				timer := time.NewTimer(browserCloseTimeout)
				select {
				case <-done:
					timer.Stop()
				case <-timer.C:
					if command.Process != nil {
						if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
							terminateErr = err
						}
					}
				}
			}
			if client != nil {
				client.close()
			}
		})
		return terminateErr
	}
	process := windowProcess{alive: alive, terminate: terminate}

	endpoint, err := waitForDevToolsEndpoint(activePortPath, process, devToolsReadyTimeout)
	if err != nil {
		_ = terminate()
		return windowProcess{}, err
	}
	controlCtx, cancelControl := context.WithTimeout(watchCtx, devToolsReadyTimeout)
	defer cancelControl()
	client, err = newCDPClient(controlCtx, endpoint)
	if err != nil {
		_ = terminate()
		return windowProcess{}, fmt.Errorf("connecting to the authorization protocol window: %w", err)
	}
	sessionID, err := attachProtocolPage(controlCtx, client)
	if err != nil {
		_ = terminate()
		return windowProcess{}, err
	}
	if err := enableCallbackInterception(controlCtx, client, sessionID, redirectURI); err != nil {
		_ = terminate()
		return windowProcess{}, err
	}
	// Consume paused callbacks before navigation starts. Some Chromium builds
	// keep the Page.navigate command pending until the request is resolved, so
	// starting this consumer afterward can deadlock a fast provider redirect.
	callbackResult := make(chan oauthCallbackResult, 1)
	go func() {
		callbackURL, err := waitForOAuthCallback(
			watchCtx,
			client,
			sessionID,
			redirectURI,
			expectedState,
		)
		callbackResult <- oauthCallbackResult{url: callbackURL, err: err}
	}()
	if err := navigateProtocolPage(controlCtx, client, sessionID, authorizationURL); err != nil {
		select {
		case result := <-callbackResult:
			if result.err == nil {
				onCallback(result.url)
				_ = terminate()
				return process, nil
			}
		default:
		}
		_ = terminate()
		return windowProcess{}, err
	}

	go func() {
		result := <-callbackResult
		handleProtocolCallbackResult(watchCtx, result, terminate, onCallback, windowClosed)
	}()
	return process, nil
}

func handleProtocolCallbackResult(
	ctx context.Context,
	result oauthCallbackResult,
	terminate func() error,
	onCallback func(string),
	onClosed func(),
) {
	if result.err != nil {
		// Explicit cancellation and successful completion both cancel the
		// watcher before terminating the browser, so only an independently
		// closed window should invalidate the backend flow.
		if ctx.Err() != nil {
			return
		}
		if onClosed != nil {
			onClosed()
		}
		_ = terminate()
		return
	}
	onCallback(result.url)
	_ = terminate()
}

func waitForDevToolsEndpoint(
	activePortPath string,
	process windowProcess,
	timeout time.Duration,
) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for {
		data, err := os.ReadFile(activePortPath)
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) >= 2 {
				port, parseErr := strconv.Atoi(strings.TrimSpace(lines[0]))
				path := strings.TrimSpace(lines[1])
				if parseErr == nil && port >= 1 && port <= 65535 &&
					strings.HasPrefix(path, "/devtools/browser/") {
					return fmt.Sprintf("ws://127.0.0.1:%d%s", port, path), nil
				}
			}
		}
		if !processAlive(process) {
			return "", errors.New("the authorization protocol window exited before it was ready")
		}
		select {
		case <-ctx.Done():
			return "", errors.New("timed out waiting for the authorization protocol window")
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func attachProtocolPage(ctx context.Context, client *cdpClient) (string, error) {
	var targetID string
	for targetID == "" {
		result, err := client.call(ctx, "", "Target.getTargets", nil)
		if err != nil {
			return "", fmt.Errorf("listing authorization protocol window targets: %w", err)
		}
		var targets struct {
			Targets []struct {
				ID   string `json:"targetId"`
				Type string `json:"type"`
				URL  string `json:"url"`
			} `json:"targetInfos"`
		}
		if err := json.Unmarshal(result, &targets); err != nil {
			return "", err
		}
		for _, target := range targets.Targets {
			if target.Type == "page" && target.URL == "about:blank" {
				targetID = target.ID
				break
			}
		}
		if targetID == "" {
			for _, target := range targets.Targets {
				if target.Type == "page" {
					targetID = target.ID
					break
				}
			}
		}
		if targetID == "" {
			select {
			case <-ctx.Done():
				return "", errors.New("the authorization protocol window did not create a page")
			case <-time.After(40 * time.Millisecond):
			}
		}
	}

	result, err := client.call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetID,
		"flatten":  true,
	})
	if err != nil {
		return "", fmt.Errorf("attaching to the authorization protocol window: %w", err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(result, &attached); err != nil {
		return "", err
	}
	if attached.SessionID == "" {
		return "", errors.New("the authorization protocol window returned no page session")
	}
	return attached.SessionID, nil
}

func enableCallbackInterception(
	ctx context.Context,
	client *cdpClient,
	sessionID, redirectURI string,
) error {
	patterns, err := callbackURLPatterns(redirectURI)
	if err != nil {
		return err
	}
	_, err = client.call(ctx, sessionID, "Fetch.enable", map[string]any{
		"patterns": patterns,
	})
	if err != nil {
		return fmt.Errorf("installing the authorization callback interceptor: %w", err)
	}
	return nil
}

func callbackURLPatterns(redirectURI string) ([]map[string]string, error) {
	expected, err := url.Parse(redirectURI)
	if err != nil {
		return nil, errors.New("the mailbox authorization callback is invalid")
	}
	patterns := []map[string]string{{
		"urlPattern":   expected.Scheme + "://" + expected.Host + expected.EscapedPath() + "*",
		"requestStage": "Request",
	}}
	if (expected.Scheme == "https" && expected.Port() == "443") ||
		(expected.Scheme == "http" && expected.Port() == "80") {
		hostname := expected.Hostname()
		if strings.Contains(hostname, ":") {
			hostname = "[" + hostname + "]"
		}
		patterns = append(patterns, map[string]string{
			"urlPattern":   expected.Scheme + "://" + hostname + expected.EscapedPath() + "*",
			"requestStage": "Request",
		})
	}
	return patterns, nil
}

func navigateProtocolPage(
	ctx context.Context,
	client *cdpClient,
	sessionID, authorizationURL string,
) error {
	result, err := client.call(ctx, sessionID, "Page.navigate", map[string]any{
		"url": authorizationURL,
	})
	if err != nil {
		return fmt.Errorf("navigating the authorization protocol window: %w", err)
	}
	var navigation struct {
		ErrorText string `json:"errorText"`
	}
	if err := json.Unmarshal(result, &navigation); err != nil {
		return err
	}
	if navigation.ErrorText != "" {
		return fmt.Errorf("opening the authorization provider page: %s", navigation.ErrorText)
	}
	return nil
}

func waitForOAuthCallback(
	ctx context.Context,
	client *cdpClient,
	sessionID, redirectURI, expectedState string,
) (string, error) {
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-client.done:
			return "", client.err()
		case event := <-client.events:
			if event.method != "Fetch.requestPaused" || event.sessionID != sessionID {
				continue
			}
			var paused struct {
				RequestID string `json:"requestId"`
				Request   struct {
					URL string `json:"url"`
				} `json:"request"`
			}
			if err := json.Unmarshal(event.params, &paused); err != nil {
				return "", fmt.Errorf("reading authorization callback event: %w", err)
			}
			if !callbackURLMatches(paused.Request.URL, redirectURI) {
				shortCtx, cancel := context.WithTimeout(ctx, cdpControlTimeout)
				_, err := client.call(shortCtx, sessionID, "Fetch.continueRequest", map[string]any{
					"requestId": paused.RequestID,
				})
				cancel()
				if err != nil {
					return "", fmt.Errorf("continuing authorization resource request: %w", err)
				}
				continue
			}
			callback, err := url.Parse(paused.Request.URL)
			if err != nil || callback.Query().Get("state") != expectedState {
				_ = client.send(sessionID, "Fetch.fulfillRequest", map[string]any{
					"requestId":    paused.RequestID,
					"responseCode": 204,
				})
				return "", errors.New("the authorization callback state does not match this flow")
			}
			if err := client.send(sessionID, "Fetch.fulfillRequest", map[string]any{
				"requestId":    paused.RequestID,
				"responseCode": 204,
				"responseHeaders": []map[string]string{{
					"name":  "Cache-Control",
					"value": "no-store",
				}},
			}); err != nil {
				return "", fmt.Errorf("completing intercepted authorization callback: %w", err)
			}
			return paused.Request.URL, nil
		}
	}
}

func callbackURLMatches(rawCallbackURL, expectedRedirectURI string) bool {
	actual, err := url.Parse(rawCallbackURL)
	if err != nil {
		return false
	}
	expected, err := url.Parse(expectedRedirectURI)
	if err != nil {
		return false
	}
	if actual.User != nil || !strings.EqualFold(actual.Scheme, expected.Scheme) ||
		!strings.EqualFold(actual.Hostname(), expected.Hostname()) ||
		effectivePort(actual) != effectivePort(expected) ||
		actual.EscapedPath() != expected.EscapedPath() {
		return false
	}
	return true
}

func effectivePort(value *url.URL) string {
	if port := value.Port(); port != "" {
		return port
	}
	switch strings.ToLower(value.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}
