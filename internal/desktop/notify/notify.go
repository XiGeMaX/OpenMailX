// Package notify owns the shared contract for new-mail alerts raised through
// the desktop operating system's notification centre.
//
// The wording of an alert is a shared rule owned by the service payload
// (MailReceivedPayload.NotificationTitle / NotificationText); this package
// only defines how the desktop shell hands a ready notification to the host.
// Platform adapters (build-tagged files) implement the Notifier contract:
// macOS and Windows and Linux use the system notification centre through the
// Wails runtime, other platforms report ErrUnsupported without side effects.
//
// Nothing in this package reads the host operating system or guesses support
// from it; callers consume the Notifier contract and treat every error as a
// non-fatal alert failure (the tray reminder keeps working).
package notify

import (
	"context"
	"errors"
	"strings"
)

// ErrUnsupported reports that the host has no desktop notification surface.
// The call has no side effects and must not be retried.
var ErrUnsupported = errors.New("desktop notifications are not supported on this platform")

// ErrUnavailable reports that the host notification surface exists but could
// not be prepared, so alerts must not be attempted. It is distinct from
// ErrUnsupported so callers can tell a missing platform from a runtime fault.
var ErrUnavailable = errors.New("desktop notifications are unavailable")

// ErrClosed reports that the notifier was already closed by application
// shutdown. Late alerts are dropped instead of reaching a disposed host.
var ErrClosed = errors.New("desktop notifications are closed")

// errInvalidNotification keeps validation failures separate from host
// failures: a rejected notification never reaches the operating system.
var errInvalidNotification = errors.New("invalid desktop notification")

// Notification is one alert handed to the host notification centre. Platform
// adapters translate it into the host representation; the meaning of every
// field is the same on all platforms. Subtitle is shown by macOS and Linux
// and ignored by Windows, which only renders title and body.
type Notification struct {
	// ID uniquely identifies the alert so the host can replace or deduplicate
	// it. It is not a secret and never contains a session token.
	ID string
	// Title is the single-line heading, for example the mail sender.
	Title string
	// Subtitle optionally carries the mailbox or account context.
	Subtitle string
	// Body is the alert text, usually subject and preview.
	Body string
	// Data is opaque context returned to the host on activation. It must not
	// contain credentials or message content.
	Data map[string]any
}

// normalize trims and validates a notification before it reaches the host.
func (n Notification) normalize() (Notification, error) {
	n.ID = strings.TrimSpace(n.ID)
	n.Title = strings.TrimSpace(n.Title)
	n.Subtitle = strings.TrimSpace(n.Subtitle)
	n.Body = strings.TrimSpace(n.Body)
	if n.ID == "" {
		return Notification{}, errInvalidNotification
	}
	if n.Title == "" {
		return Notification{}, errInvalidNotification
	}
	return n, nil
}

// Notifier is the host-neutral desktop notification contract.
//
// Initialize prepares the host notification service with the Wails lifecycle
// context; it is idempotent and fails without side effects when the host
// cannot deliver alerts. RequestPermission asks the host for permission when
// the platform has a permission prompt and reports whether alerts may be
// delivered. Notify displays one notification. Close releases host resources
// and is safe to call more than once.
type Notifier interface {
	Initialize(ctx context.Context) error
	RequestPermission(ctx context.Context) (bool, error)
	Notify(ctx context.Context, notification Notification) error
	Close(ctx context.Context)
}
