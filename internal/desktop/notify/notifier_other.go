//go:build !darwin && !windows && !linux

package notify

import "context"

// New returns the default notifier for hosts without a supported desktop
// notification centre. Every call fails predictably with ErrUnsupported and
// has no side effects, so the tray reminder is the only alert surface.
func New() Notifier { return unsupportedNotifier{} }

type unsupportedNotifier struct{}

func (unsupportedNotifier) Initialize(context.Context) error { return ErrUnsupported }

func (unsupportedNotifier) RequestPermission(context.Context) (bool, error) {
	return false, ErrUnsupported
}

func (unsupportedNotifier) Notify(context.Context, Notification) error { return ErrUnsupported }

func (unsupportedNotifier) Close(context.Context) {}
