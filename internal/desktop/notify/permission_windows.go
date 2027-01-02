//go:build windows

package notify

import "context"

// requestPermission reports the Windows notification permission model.
// WinRT toast notifications have no in-app permission prompt: delivery is
// controlled by the per-app switch in Settings > System > Notifications and
// by Focus Assist / Do Not Disturb. A notification the system suppresses is
// still reported as delivered by the WinRT API, so the desktop shell keeps the
// tray reminder as the visible fallback. Any WinRT failure is surfaced by
// Notify instead of being masked here.
func requestPermission(context.Context, runtimeAPI) (bool, error) { return true, nil }
