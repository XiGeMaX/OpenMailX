//go:build linux

package oauthwindow

import (
	"os/exec"

	"github.com/pkg/browser"
)

func platformLauncher() launcher {
	return launcher{
		findBrowser: findChromiumBrowser,
		startWindow: startAppWindow,
		openDefault: browser.OpenURL,
	}
}

func findChromiumBrowser() string {
	for _, candidate := range []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"microsoft-edge",
		"microsoft-edge-stable",
		"brave-browser",
	} {
		if executable, err := exec.LookPath(candidate); err == nil {
			return executable
		}
	}
	return ""
}
