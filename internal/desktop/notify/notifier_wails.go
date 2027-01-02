//go:build darwin || windows || linux

package notify

import (
	"context"
	"fmt"
	"sync"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// runtimeAPI is the slice of the Wails notification runtime this adapter
// consumes. It is a value so adapter tests can replace every host call
// without a running Wails application: the real runtime resolves its frontend
// from the lifecycle context and aborts the process when that context is
// missing, so it must never be reached with a plain background context.
type runtimeAPI struct {
	initialize           func(context.Context) error
	cleanup              func(context.Context)
	available            func(context.Context) bool
	checkAuthorization   func(context.Context) (bool, error)
	requestAuthorization func(context.Context) (bool, error)
	send                 func(context.Context, wailsruntime.NotificationOptions) error
}

func wailsRuntimeAPI() runtimeAPI {
	return runtimeAPI{
		initialize:           wailsruntime.InitializeNotifications,
		cleanup:              wailsruntime.CleanupNotifications,
		available:            wailsruntime.IsNotificationAvailable,
		checkAuthorization:   wailsruntime.CheckNotificationAuthorization,
		requestAuthorization: wailsruntime.RequestNotificationAuthorization,
		send:                 wailsruntime.SendNotification,
	}
}

// wailsNotifier adapts the shared Notifier contract to the Wails notification
// runtime shared by the supported desktop hosts. Platform permission rules
// live in the permission_<os>.go files so this file has no host conditionals.
type wailsNotifier struct {
	mu          sync.RWMutex
	api         runtimeAPI
	initialized bool
	closed      bool
}

// New returns the desktop notifier for the hosts that expose a system
// notification centre through the Wails runtime.
func New() Notifier { return newNotifier(wailsRuntimeAPI()) }

func newNotifier(api runtimeAPI) *wailsNotifier { return &wailsNotifier{api: api} }

// Initialize prepares the host notification service on the Wails lifecycle
// context. A host without a notification centre reports ErrUnavailable and
// stays uninitialised, so later Notify calls cannot fake success.
func (n *wailsNotifier) Initialize(ctx context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return ErrClosed
	}
	if n.initialized {
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("initializing desktop notifications: %w", ErrUnavailable)
	}
	if n.api.available != nil && !n.api.available(ctx) {
		return ErrUnavailable
	}
	if err := n.api.initialize(ctx); err != nil {
		return fmt.Errorf("initializing desktop notifications: %w", err)
	}
	n.initialized = true
	return nil
}

// RequestPermission applies the host permission model. It reports false with
// a nil error when the user denied alerts: that is a normal state, not a
// failure, and the tray reminder stays available.
func (n *wailsNotifier) RequestPermission(ctx context.Context) (bool, error) {
	n.mu.RLock()
	closed, initialized := n.closed, n.initialized
	api := n.api
	n.mu.RUnlock()
	if closed {
		return false, ErrClosed
	}
	if !initialized {
		return false, ErrUnavailable
	}
	if ctx == nil {
		return false, fmt.Errorf("requesting desktop notification permission: %w", ErrUnavailable)
	}
	return requestPermission(ctx, api)
}

// Notify validates the shared notification and hands it to the host centre.
func (n *wailsNotifier) Notify(ctx context.Context, notification Notification) error {
	normalized, err := notification.normalize()
	if err != nil {
		return err
	}
	n.mu.RLock()
	closed, initialized := n.closed, n.initialized
	api := n.api
	n.mu.RUnlock()
	if closed {
		return ErrClosed
	}
	if !initialized {
		return ErrUnavailable
	}
	if ctx == nil {
		return fmt.Errorf("sending desktop notification: %w", ErrUnavailable)
	}
	options := wailsruntime.NotificationOptions{
		ID:       normalized.ID,
		Title:    normalized.Title,
		Subtitle: normalized.Subtitle,
		Body:     normalized.Body,
		Data:     normalized.Data,
	}
	if err := api.send(ctx, options); err != nil {
		return fmt.Errorf("sending desktop notification: %w", err)
	}
	return nil
}

// Close releases the host notification service. It is idempotent and keeps
// ErrClosed for any alert that races with application shutdown.
func (n *wailsNotifier) Close(ctx context.Context) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	n.closed = true
	if !n.initialized {
		return
	}
	n.initialized = false
	if n.api.cleanup != nil && ctx != nil {
		n.api.cleanup(ctx)
	}
}
