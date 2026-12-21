//go:build linux

package oauthwindow

import "os/exec"

func platformLauncher() launcher {
	return launcher{
		findBrowser: findChromiumBrowser,
		startWindow: startAppWindow,
		openDefault: openDefaultBrowser,
	}
}

func openDefaultBrowser(authorizationURL string) error {
	return launchFirstBrowser(
		[]string{"xdg-open", "x-www-browser", "www-browser"},
		authorizationURL,
		exec.LookPath,
		func(provider, url string) *exec.Cmd {
			return exec.Command(provider, url)
		},
		browserLaunchGrace,
	)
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
