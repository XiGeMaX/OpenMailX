//go:build windows

package oauthwindow

import (
	"os"
	"path/filepath"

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
	browserPaths := []string{
		filepath.Join("Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join("Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join("BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
	}
	for _, environment := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA"} {
		root := os.Getenv(environment)
		if root == "" {
			continue
		}
		candidates := make([]string, 0, len(browserPaths))
		for _, browserPath := range browserPaths {
			candidates = append(candidates, filepath.Join(root, browserPath))
		}
		if executable := firstExistingFile(candidates); executable != "" {
			return executable
		}
	}
	return ""
}
