//go:build darwin

package notify

import "context"

// requestPermission applies the macOS notification authorisation model.
// macOS keeps a per-app setting in System Settings > Notifications: an
// authorised app needs no prompt, an undecided app gets the system prompt
// exactly once, and a denied app stays denied until the user changes the
// setting (macOS never re-prompts). Check first so a granted or denied app
// does not call the prompting API again.
//
// Both runtime calls block until the system answers and must run on a
// goroutine, never on the window's main thread.
func requestPermission(ctx context.Context, api runtimeAPI) (bool, error) {
	granted, err := api.checkAuthorization(ctx)
	if err != nil {
		return false, err
	}
	if granted {
		return true, nil
	}
	return api.requestAuthorization(ctx)
}
