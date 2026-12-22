//go:build windows

package oauthwindow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func platformLauncher() launcher {
	return launcher{
		findDefaultBrowser: findDefaultBrowser,
		findBrowser:        findChromiumBrowser,
		openDefault:        openDefaultBrowser,
		startWindow:        startOAuthWindow,
		startFirefoxWindow: startFirefoxOAuthWindow,
	}
}

func openDefaultBrowser(authorizationURL string) error {
	return startBrowserCommand(
		exec.Command("rundll32", "url.dll,FileProtocolHandler", authorizationURL),
		browserLaunchGrace,
	)
}

func findDefaultBrowser() preferredBrowser {
	key, err := registry.OpenKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`,
		registry.QUERY_VALUE,
	)
	if err != nil {
		return preferredBrowser{}
	}
	defer key.Close()
	progID, _, err := key.GetStringValue("ProgId")
	if err != nil {
		return preferredBrowser{}
	}
	progID = strings.ToLower(strings.TrimSpace(progID))
	var kind browserKind
	var browserPaths []string
	switch {
	case strings.Contains(progID, "firefox"):
		kind = browserFirefox
		browserPaths = []string{filepath.Join("Mozilla Firefox", "firefox.exe")}
	case strings.Contains(progID, "chrome"):
		kind = browserChromium
		browserPaths = []string{filepath.Join("Google", "Chrome", "Application", "chrome.exe")}
	case strings.Contains(progID, "msedge") || strings.Contains(progID, "edge"):
		kind = browserChromium
		browserPaths = []string{filepath.Join("Microsoft", "Edge", "Application", "msedge.exe")}
	case strings.Contains(progID, "brave"):
		kind = browserChromium
		browserPaths = []string{filepath.Join("BraveSoftware", "Brave-Browser", "Application", "brave.exe")}
	case strings.Contains(progID, "vivaldi"):
		kind = browserChromium
		browserPaths = []string{filepath.Join("Vivaldi", "Application", "vivaldi.exe")}
	case strings.Contains(progID, "opera"):
		kind = browserChromium
		browserPaths = []string{filepath.Join("Opera", "launcher.exe")}
	default:
		return preferredBrowser{}
	}
	if executable := windowsRegisteredExecutable(progID); executable != "" &&
		windowsExecutableMatchesBrowserKind(executable, kind) {
		return preferredBrowser{kind: kind, executable: executable}
	}
	return preferredBrowser{kind: kind, executable: windowsProgramFile(browserPaths)}
}

func windowsRegisteredExecutable(progID string) string {
	commandKey := progID + `\shell\open\command`
	key, err := registry.OpenKey(registry.CLASSES_ROOT, commandKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	command, _, err := key.GetStringValue("")
	if err != nil {
		return ""
	}
	return windowsCommandExecutable(command)
}

func windowsCommandExecutable(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	if command[0] == '"' {
		if end := strings.IndexByte(command[1:], '"'); end >= 0 {
			executable := strings.TrimSpace(command[1 : end+1])
			return windowsExistingExecutable(executable)
		}
		return ""
	}
	fields := strings.Fields(command)
	var candidate strings.Builder
	for _, field := range fields {
		if candidate.Len() > 0 {
			candidate.WriteByte(' ')
		}
		candidate.WriteString(strings.Trim(field, `"`))
		if strings.EqualFold(filepath.Ext(candidate.String()), ".exe") {
			return windowsExistingExecutable(candidate.String())
		}
	}
	return ""
}

func windowsExistingExecutable(executable string) string {
	if executable == "" {
		return ""
	}
	info, err := os.Stat(executable)
	if err != nil || info.IsDir() {
		return ""
	}
	return executable
}

func windowsExecutableMatchesBrowserKind(executable string, kind browserKind) bool {
	name := strings.ToLower(filepath.Base(executable))
	switch kind {
	case browserFirefox:
		return strings.Contains(name, "firefox")
	case browserChromium:
		return strings.Contains(name, "chrome") ||
			strings.Contains(name, "msedge") ||
			strings.Contains(name, "brave") ||
			strings.Contains(name, "vivaldi") ||
			strings.Contains(name, "opera") ||
			strings.Contains(name, "launcher")
	default:
		return false
	}
}

func windowsProgramFile(browserPaths []string) string {
	candidates := make([]string, 0, len(browserPaths)*3)
	for _, environment := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA"} {
		root := os.Getenv(environment)
		if root == "" {
			continue
		}
		for _, browserPath := range browserPaths {
			candidates = append(candidates, filepath.Join(root, browserPath))
		}
	}
	return firstExistingFile(candidates)
}

func findChromiumBrowser() string {
	browserPaths := []string{
		filepath.Join("Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join("Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join("BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
	}
	if executable := windowsProgramFile(browserPaths); executable != "" {
		return executable
	}
	return ""
}
