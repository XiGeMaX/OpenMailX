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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	firefoxBiDiFile = "WebDriverBiDiServer.json"
)

type bidiError struct {
	Code    string `json:"error"`
	Message string `json:"message"`
}

type bidiReply struct {
	result json.RawMessage
	err    error
}

type bidiEvent struct {
	method string
	params json.RawMessage
}

type bidiClient struct {
	conn      *websocket.Conn
	nextID    atomic.Int64
	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[int64]chan bidiReply
	events    chan bidiEvent
	done      chan struct{}
	closeOnce sync.Once

	closeMu  sync.Mutex
	closeErr error
}

func newBiDiClient(ctx context.Context, endpoint string) (*bidiClient, error) {
	dialer := websocket.Dialer{HandshakeTimeout: cdpControlTimeout}
	conn, _, err := dialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		return nil, err
	}
	client := &bidiClient{
		conn:    conn,
		pending: make(map[int64]chan bidiReply),
		events:  make(chan bidiEvent, 64),
		done:    make(chan struct{}),
	}
	go client.readLoop()
	return client, nil
}

func (c *bidiClient) readLoop() {
	for {
		var message struct {
			Type   string          `json:"type"`
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *bidiError      `json:"error"`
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
				callErr = fmt.Errorf("WebDriver BiDi %s: %s", message.Error.Code, message.Error.Message)
			}
			waiter <- bidiReply{result: message.Result, err: callErr}
			continue
		}
		if message.Method == "" {
			continue
		}
		select {
		case c.events <- bidiEvent{method: message.Method, params: message.Params}:
		case <-c.done:
			return
		}
	}
}

func (c *bidiClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	waiter := make(chan bidiReply, 1)
	c.pendingMu.Lock()
	select {
	case <-c.done:
		c.pendingMu.Unlock()
		return nil, c.err()
	default:
	}
	c.pending[id] = waiter
	c.pendingMu.Unlock()

	if err := c.writeJSON(map[string]any{"id": id, "method": method, "params": params}); err != nil {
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

func (c *bidiClient) send(method string, params any) error {
	id := c.nextID.Add(1)
	return c.writeJSON(map[string]any{"id": id, "method": method, "params": params})
}

func (c *bidiClient) writeJSON(value any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.done:
		return c.err()
	default:
	}
	return c.conn.WriteJSON(value)
}

func (c *bidiClient) shutdown(err error) {
	c.closeOnce.Do(func() {
		c.closeMu.Lock()
		c.closeErr = err
		c.closeMu.Unlock()
		close(c.done)
		_ = c.conn.Close()

		c.pendingMu.Lock()
		pending := c.pending
		c.pending = make(map[int64]chan bidiReply)
		c.pendingMu.Unlock()
		for _, waiter := range pending {
			waiter <- bidiReply{err: err}
		}
	})
}

func (c *bidiClient) close() {
	c.shutdown(errors.New("Firefox authorization window closed"))
}

func (c *bidiClient) err() error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closeErr != nil {
		return c.closeErr
	}
	return errors.New("Firefox authorization window closed")
}

func startFirefoxOAuthWindow(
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

	serverFile := filepath.Join(profileDirectory, firefoxBiDiFile)
	if err := os.Remove(serverFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return windowProcess{}, fmt.Errorf("clearing stale Firefox authorization endpoint: %w", err)
	}
	command := exec.Command(
		browserPath,
		"--no-remote",
		"--new-instance",
		"--profile", profileDirectory,
		"--remote-debugging-port", "0",
		"about:blank",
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
	var client *bidiClient
	var terminateOnce sync.Once
	var terminateErr error
	terminate := func() error {
		terminateOnce.Do(func() {
			cancelWatch()
			if client != nil {
				_ = client.send("session.end", map[string]any{})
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

	endpoint, err := waitForFirefoxBiDiEndpoint(serverFile, process, devToolsReadyTimeout)
	if err != nil {
		_ = terminate()
		return windowProcess{}, err
	}
	controlCtx, cancelControl := context.WithTimeout(watchCtx, devToolsReadyTimeout)
	defer cancelControl()
	client, err = newBiDiClient(controlCtx, endpoint)
	if err != nil {
		_ = terminate()
		return windowProcess{}, fmt.Errorf("connecting to the Firefox authorization window: %w", err)
	}
	contextID, err := initializeFirefoxSession(controlCtx, client, redirectURI)
	if err != nil {
		_ = terminate()
		return windowProcess{}, err
	}

	callbackResult := make(chan oauthCallbackResult, 1)
	go func() {
		callbackURL, err := waitForFirefoxOAuthCallback(
			watchCtx,
			client,
			redirectURI,
			expectedState,
		)
		callbackResult <- oauthCallbackResult{url: callbackURL, err: err}
	}()
	if err := client.send("browsingContext.navigate", map[string]any{
		"context": contextID,
		"url":     authorizationURL,
		"wait":    "none",
	}); err != nil {
		_ = terminate()
		return windowProcess{}, fmt.Errorf("navigating the Firefox authorization window: %w", err)
	}
	go func() {
		result := <-callbackResult
		handleProtocolCallbackResult(watchCtx, result, terminate, onCallback, windowClosed)
	}()
	return process, nil
}

func waitForFirefoxBiDiEndpoint(
	serverFile string,
	process windowProcess,
	timeout time.Duration,
) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for {
		data, err := os.ReadFile(serverFile)
		if err == nil {
			var server struct {
				Host string `json:"ws_host"`
				Port int    `json:"ws_port"`
			}
			if json.Unmarshal(data, &server) == nil && server.Port >= 1 && server.Port <= 65535 {
				return fmt.Sprintf("ws://127.0.0.1:%d/session", server.Port), nil
			}
		}
		if !processAlive(process) {
			return "", errors.New("the Firefox authorization window exited before it was ready")
		}
		select {
		case <-ctx.Done():
			return "", errors.New("timed out waiting for the Firefox authorization window")
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func initializeFirefoxSession(
	ctx context.Context,
	client *bidiClient,
	redirectURI string,
) (string, error) {
	if _, err := client.call(ctx, "session.new", map[string]any{"capabilities": map[string]any{}}); err != nil {
		return "", fmt.Errorf("starting the Firefox authorization session: %w", err)
	}
	if _, err := client.call(ctx, "session.subscribe", map[string]any{
		"events": []string{"network.beforeRequestSent"},
	}); err != nil {
		return "", fmt.Errorf("subscribing to Firefox authorization requests: %w", err)
	}
	result, err := client.call(ctx, "browsingContext.getTree", map[string]any{})
	if err != nil {
		return "", fmt.Errorf("listing Firefox authorization windows: %w", err)
	}
	var tree struct {
		Contexts []struct {
			Context string `json:"context"`
			URL     string `json:"url"`
		} `json:"contexts"`
	}
	if err := json.Unmarshal(result, &tree); err != nil {
		return "", err
	}
	contextID := ""
	for _, browsingContext := range tree.Contexts {
		if browsingContext.Context == "" {
			continue
		}
		if browsingContext.URL == "about:blank" {
			contextID = browsingContext.Context
			break
		}
		if contextID == "" {
			contextID = browsingContext.Context
		}
	}
	if contextID == "" {
		return "", errors.New("the Firefox authorization window did not create a page")
	}
	pattern, err := firefoxCallbackURLPattern(redirectURI)
	if err != nil {
		return "", err
	}
	if _, err := client.call(ctx, "network.addIntercept", map[string]any{
		"phases":      []string{"beforeRequestSent"},
		"urlPatterns": []map[string]any{pattern},
	}); err != nil {
		return "", fmt.Errorf("installing the Firefox callback interceptor: %w", err)
	}
	return contextID, nil
}

func firefoxCallbackURLPattern(redirectURI string) (map[string]any, error) {
	callback, err := url.Parse(redirectURI)
	if err != nil || callback.Scheme == "" || callback.Hostname() == "" {
		return nil, errors.New("the mailbox authorization callback is invalid")
	}
	return map[string]any{
		"type":     "pattern",
		"protocol": callback.Scheme,
		"hostname": callback.Hostname(),
		"port":     effectivePort(callback),
		"pathname": callback.EscapedPath(),
	}, nil
}

func waitForFirefoxOAuthCallback(
	ctx context.Context,
	client *bidiClient,
	redirectURI, expectedState string,
) (string, error) {
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-client.done:
			return "", client.err()
		case event := <-client.events:
			if event.method != "network.beforeRequestSent" {
				continue
			}
			var paused struct {
				Request struct {
					ID  string `json:"request"`
					URL string `json:"url"`
				} `json:"request"`
				IsBlocked bool `json:"isBlocked"`
			}
			if err := json.Unmarshal(event.params, &paused); err != nil {
				return "", fmt.Errorf("reading Firefox authorization callback event: %w", err)
			}
			if !paused.IsBlocked || paused.Request.ID == "" ||
				!callbackURLMatches(paused.Request.URL, redirectURI) {
				continue
			}
			responseCtx, cancel := context.WithTimeout(ctx, cdpControlTimeout)
			_, responseErr := client.call(responseCtx, "network.provideResponse", map[string]any{
				"request":      paused.Request.ID,
				"statusCode":   204,
				"reasonPhrase": "No Content",
				"headers":      []any{},
			})
			cancel()
			if responseErr != nil {
				return "", fmt.Errorf("completing Firefox authorization callback: %w", responseErr)
			}
			callback, err := url.Parse(paused.Request.URL)
			if err != nil || callback.Query().Get("state") != expectedState {
				return "", errors.New("the authorization callback state does not match this flow")
			}
			return paused.Request.URL, nil
		}
	}
}
