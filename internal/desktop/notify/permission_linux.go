//go:build linux

package notify

import "context"

// requestPermission reports the freedesktop notification permission model.
// The org.freedesktop.Notifications D-Bus service has no standard permission
// prompt; each notification daemon applies its own Do Not Disturb rules. The
// adapter therefore reports true and lets Notify surface a missing session
// bus or notification daemon as a normal, non-fatal alert failure while the
// StatusNotifierItem tray reminder remains the fallback.
func requestPermission(context.Context, runtimeAPI) (bool, error) { return true, nil }
