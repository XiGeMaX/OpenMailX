package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/openmailx/openmailx/internal/buildinfo"
	"github.com/openmailx/openmailx/internal/httpapi"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/mcpserver"
	"github.com/openmailx/openmailx/internal/security"
	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/store"
	"github.com/openmailx/openmailx/web"
	"github.com/pkg/browser"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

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
		case "desktop":
			os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		default:
			fmt.Fprintln(os.Stderr, "usage: openmailx [desktop|serve|mcp-stdio|version]")
			os.Exit(2)
		}
	}
	runDesktop()
}

type runtime struct {
	service      *service.Service
	sessionToken string
	httpServer   *http.Server
	apiAddress   string
	profileLock  *flock.Flock
}

var desktopRuntime *runtime

type App struct{}

type BootstrapResponse struct {
	APIBase      string `json:"apiBase"`
	SessionToken string `json:"sessionToken"`
	Version      string `json:"version"`
}

func (a *App) Bootstrap() BootstrapResponse {
	if desktopRuntime == nil {
		return BootstrapResponse{Version: buildinfo.Version}
	}
	return BootstrapResponse{
		APIBase:      "http://" + desktopRuntime.apiAddress,
		SessionToken: desktopRuntime.sessionToken,
		Version:      buildinfo.Version,
	}
}

func (a *App) OpenExternalURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" {
		return errors.New("only HTTPS authorization pages can open in the browser")
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "accounts.google.com", "login.microsoftonline.com":
	default:
		return errors.New("this authorization host is not allowed")
	}
	return browser.OpenURL(parsed.String())
}

func (a *App) startup(ctx context.Context) {
	runtime, err := startRuntime(ctx, dataDirectory(), "127.0.0.1:0", false)
	if err != nil {
		slog.Error("unable to start desktop service", "error", err)
		return
	}
	desktopRuntime = runtime
}

func (a *App) shutdown(ctx context.Context) {
	if desktopRuntime == nil {
		return
	}
	shutdownCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	desktopRuntime.close(shutdownCtx)
	desktopRuntime = nil
}

func runDesktop() {
	dist, err := fs.Sub(web.Assets, "dist")
	if err != nil {
		fmt.Fprintln(os.Stderr, "frontend assets are unavailable:", err)
		os.Exit(1)
	}
	app := &App{}
	background := &options.RGBA{R: 242, G: 241, B: 237, A: 1}
	if err := wails.Run(&options.App{
		Title:            "OpenMailX",
		Width:            1440,
		Height:           920,
		MinWidth:         960,
		MinHeight:        620,
		Frameless:        false,
		BackgroundColour: background,
		AssetServer:      &assetserver.Options{Assets: dist},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
	}); err != nil {
		fmt.Fprintln(os.Stderr, "unable to start desktop window:", err)
		os.Exit(1)
	}
}

func runServe(args []string) {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	address := flags.String("address", "127.0.0.1:8787", "loopback address for REST, MCP and the local web app")
	demo := flags.Bool("demo", false, "seed an empty profile with local demonstration data")
	_ = flags.Parse(args)
	if host, _, err := net.SplitHostPort(*address); err != nil || (host != "127.0.0.1" && host != "localhost") {
		fmt.Fprintln(os.Stderr, "refusing to listen outside 127.0.0.1 or localhost")
		os.Exit(2)
	}
	runtime, err := startRuntime(context.Background(), dataDirectory(), *address, *demo)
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
	runtime.close(ctx)
}

func runMCPStdio(args []string) {
	flags := flag.NewFlagSet("mcp-stdio", flag.ExitOnError)
	_ = flags.Parse(args)
	token := strings.TrimSpace(os.Getenv("OPENMAILX_MCP_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "OPENMAILX_MCP_TOKEN is required")
		os.Exit(2)
	}
	app, err := openService(context.Background(), dataDirectory())
	if err != nil {
		fmt.Fprintln(os.Stderr, "unable to open local profile:", err)
		os.Exit(1)
	}
	defer app.Close()
	principal, err := app.AuthenticateMcp(context.Background(), token)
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

func startRuntime(ctx context.Context, dataDir, address string, seedDemo bool) (*runtime, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating data directory: %w", err)
	}
	profileLock := flock.New(filepath.Join(dataDir, "openmailx.lock"))
	locked, err := profileLock.TryLock()
	if err != nil {
		return nil, fmt.Errorf("locking local profile: %w", err)
	}
	if !locked {
		return nil, errors.New("this local profile is already open in another OpenMailX window or service")
	}
	app, err := openService(ctx, dataDir)
	if err != nil {
		_ = profileLock.Unlock()
		return nil, err
	}
	if seedDemo {
		if err := app.SeedDemo(ctx); err != nil {
			_ = app.Close()
			_ = profileLock.Unlock()
			return nil, err
		}
	}
	token, err := httpapi.NewSessionToken()
	if err != nil {
		_ = app.Close()
		_ = profileLock.Unlock()
		return nil, err
	}
	app.StartBackground()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	api := httpapi.New(app, token, logger)
	apiHandler := api.Handler()
	mcpHandler := mcpserver.NewHTTPHandler(app)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/") {
			mcpHandler.ServeHTTP(w, r)
			return
		}
		apiHandler.ServeHTTP(w, r)
	})
	listener, err := net.Listen("tcp", address)
	if err != nil {
		_ = app.Close()
		_ = profileLock.Unlock()
		return nil, fmt.Errorf("binding local server: %w", err)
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
	return &runtime{service: app, sessionToken: token, httpServer: server, apiAddress: listener.Addr().String(), profileLock: profileLock}, nil
}

func (r *runtime) close(ctx context.Context) {
	if r == nil {
		return
	}
	if r.httpServer != nil {
		_ = r.httpServer.Shutdown(ctx)
	}
	if r.service != nil {
		_ = r.service.Close()
	}
	if r.profileLock != nil {
		_ = r.profileLock.Unlock()
	}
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
		_ = database.Close()
		return nil, err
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
