//go:build !darwin && !windows && !linux

package oauthwindow

import "github.com/pkg/browser"

func platformLauncher() launcher {
	return launcher{openDefault: browser.OpenURL}
}
