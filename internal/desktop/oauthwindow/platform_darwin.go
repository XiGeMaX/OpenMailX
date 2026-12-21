//go:build darwin

package oauthwindow

import (
	"os"
	"os/exec"
	"path/filepath"
)

func platformLauncher() launcher {
	return launcher{
		findBrowser: findChromiumBrowser,
		startWindow: startAppWindow,
		openDefault: openDefaultBrowser,
	}
}

func openDefaultBrowser(authorizationURL string) error {
	return startBrowserCommand(exec.Command("open", authorizationURL), browserLaunchGrace)
}

func findChromiumBrowser() string {
	applications := []string{
		"Google Chrome.app/Contents/MacOS/Google Chrome",
		"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"Brave Browser.app/Contents/MacOS/Brave Browser",
		"Chromium.app/Contents/MacOS/Chromium",
	}
	roots := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		roots = append(roots, filepath.Join(home, "Applications"))
	}
	for _, application := range applications {
		candidates := make([]string, 0, len(roots))
		for _, root := range roots {
			candidates = append(candidates, filepath.Join(root, application))
		}
		if executable := firstExistingFile(candidates); executable != "" {
			return executable
		}
	}
	return ""
}
