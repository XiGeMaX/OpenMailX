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

	tcpListener, tcpCondition := listenOptionalTCP(paths, logger)
	capabilities := platformcaps.New(platformcaps.ProfileFnOSGateway, platformcaps.Conditions{
		StandaloneTCP: tcpCondition,
	})
	api := httpapi.NewWithCapabilities(app, bootstrapToken, logger, capabilities)
	apiHandler := api.Handler()
	gateway := gatewayUIHandler(apiHandler, api, app, bootstrapToken, newPasswordLimiter())

	unixServer := newHTTPServer(gateway)
	servers := []*http.Server{unixServer}
	gatewayErrors := make(chan error, 1)
	go func() {
		if serveErr := unixServer.Serve(unixListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			gatewayErrors <- serveErr
		}
	}()

	if tcpListener != nil {
		mcpHandler := mcpserver.NewHTTPHandler(app)
		tcpServer := newHTTPServer(standaloneTCPHandler(apiHandler, mcpHandler))
		servers = append(servers, tcpServer)
		go func() {
			if serveErr := tcpServer.Serve(tcpListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				capabilities.MarkUnavailable(platformcaps.APIStandaloneTCP, platformcaps.ReasonRuntimeStopped)
				logger.Error("optional standalone API listener stopped; unified gateway remains available", "error", serveErr)
			}
		}()
	}

	app.StartBackground()
	logger.Info("OpenMailX fnOS service started", "gateway_socket", paths.SocketPath(), "standalone_api", tcpListener != nil)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-gatewayErrors:
		logger.Error("fnOS gateway listener stopped", "error", runErr)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for _, server := range servers {
		if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = errors.Join(runErr, fmt.Errorf("shutting down fnOS HTTP service: %w", err))
		}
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
		_ = database.Close()
		return nil, fmt.Errorf("loading fnOS OAuth configuration: %w", err)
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

func listenOptionalTCP(paths Paths, logger *slog.Logger) (net.Listener, platformcaps.RuntimeCondition) {
	config, enabled, err := LoadNetworkConfig(paths.NetworkConfigPath())
	if err != nil {
		logger.Warn("standalone API disabled: invalid network configuration", "path", paths.NetworkConfigPath(), "error", err)
		return nil, platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigInvalid}
	}
	if !enabled {
		return nil, platformcaps.RuntimeCondition{Reason: platformcaps.ReasonConfigMissing}
	}
	listener, err := net.Listen("tcp", config.ListenAddress())
	if err != nil {
		logger.Warn("standalone API disabled: TCP listener could not bind", "address", config.ListenAddress(), "error", err)
		return nil, platformcaps.RuntimeCondition{
			Enabled: true,
			Reason:  platformcaps.ReasonBindFailed,
		}
	}
	if ip := net.ParseIP(config.BindAddress); ip != nil && ip.IsUnspecified() {
		logger.Warn("standalone API is reachable from every network interface; restrict bind_address when possible", "address", listener.Addr().String())
	}
	logger.Info("standalone REST API and MCP enabled on explicit TCP listener", "address", listener.Addr().String())
	return listener, platformcaps.RuntimeCondition{Enabled: true, Available: true}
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
