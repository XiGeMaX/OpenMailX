//go:build fnos

package fnos

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/openmailx/openmailx/internal/httpapi"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/mcpserver"
	"github.com/openmailx/openmailx/internal/platformcaps"
	"github.com/openmailx/openmailx/internal/security"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
)

func Run(ctx context.Context, paths Paths) error {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := os.MkdirAll(paths.DataDirectory(), 0o700); err != nil {
		return fmt.Errorf("creating fnOS data directory: %w", err)
	}
	profileLock := flock.New(filepath.Join(paths.PkgVar, "openmailx.lock"))
	locked, err := profileLock.TryLock()
	if err != nil {
		return fmt.Errorf("locking fnOS profile: %w", err)
	}
	if !locked {
		return errors.New("this fnOS profile is already open in another OpenMailX process")
	}
	defer profileLock.Unlock()

	app, err := openService(ctx, paths)
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			_ = app.Close()
		}
	}()

	bootstrapToken, err := httpapi.NewSessionToken()
	if err != nil {
		return err
	}

	unixListener, err := listenGateway(paths.SocketPath())
	if err != nil {
		return err
	}
	defer func() {
		_ = unixListener.Close()
		_ = removeSocket(paths.SocketPath())
	}()

	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{
		StandaloneTCP: platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing},
	})
	api := httpapi.NewWithCapabilities(app, bootstrapToken, logger, capabilities)
	apiHandler := api.Handler()
	// The optional TCP listener has no fnOS gateway identity: browsers there
	// use OpenMailX's own account sign-in and get the web profile contract
	// instead of the gateway-only capabilities.
	standaloneCapabilities := platformcaps.New(platformcaps.ProfileFnOSStandaloneWeb, platformcaps.Conditions{})
	standaloneAPI := httpapi.NewWithCapabilities(app, bootstrapToken, logger, standaloneCapabilities)
	standaloneTCP := newStandaloneTCPController(
		paths.NetworkConfigPath(),
		standaloneAPI.Handler(),
		mcpserver.NewHTTPHandler(app),
		capabilities,
		logger,
	)
	standaloneTCP.Start()
	gateway := gatewayUIHandler(apiHandler, api, app, bootstrapToken, newPasswordLimiter(), standaloneTCP)

	unixServer := newHTTPServer(gateway)
	gatewayErrors := make(chan error, 1)
	go func() {
		if serveErr := unixServer.Serve(unixListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			gatewayErrors <- serveErr
		}
	}()

	app.StartBackground()
	logger.Info("OpenMailX fnOS service started", "gateway_socket", paths.SocketPath(), "standalone_api", standaloneTCP.Status().Available)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-gatewayErrors:
		logger.Error("fnOS gateway listener stopped", "error", runErr)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := unixServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		runErr = errors.Join(runErr, fmt.Errorf("shutting down fnOS gateway: %w", err))
	}
	if err := standaloneTCP.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		runErr = errors.Join(runErr, fmt.Errorf("shutting down fnOS standalone API: %w", err))
	}
	if err := app.CloseContext(shutdownCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("closing fnOS service: %w", err))
	}
	closed = true
	return runErr
}

func openService(ctx context.Context, paths Paths) (*service.Service, error) {
	key, err := (security.SystemKeySource{
		DataDir: paths.DataDirectory(),
		Service: "app.openmailx.fnos",
	}).LoadOrCreate("fnos")
	if err != nil {
		return nil, fmt.Errorf("loading fnOS database key: %w", err)
	}
	database, err := store.Open(ctx, filepath.Join(paths.DataDirectory(), "openmailx.db"), key)
	if err != nil {
		return nil, fmt.Errorf("opening fnOS database: %w", err)
	}
	oauthConfig, err := mailoauth.LoadConfig(paths.DataDirectory())
	if err != nil {
		// A stale or mistyped oauth.json only affects Microsoft browser
		// sign-in. Skip that file and keep environment or bundled values
		// instead of refusing to start the local service.
		slog.Warn("ignoring unreadable OAuth configuration", "error", err)
		oauthConfig = mailoauth.DefaultConfig()
	}
	return service.NewWithOAuth(database, oauthConfig), nil
}

func listenGateway(socketPath string) (net.Listener, error) {
	if info, err := os.Lstat(socketPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("gateway socket path exists and is not a socket: %s", socketPath)
		}
		if err := os.Remove(socketPath); err != nil {
			return nil, fmt.Errorf("removing stale gateway socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("checking gateway socket: %w", err)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("opening fnOS gateway socket: %w", err)
	}
	if err := os.Chmod(socketPath, 0o660); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath)
		return nil, fmt.Errorf("securing fnOS gateway socket: %w", err)
	}
	return listener, nil
}

func newHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

func removeSocket(socketPath string) error {
	info, err := os.Lstat(socketPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return nil
	}
	return os.Remove(socketPath)
}
