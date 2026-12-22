//go:build linux

package oauthwindow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func findDefaultBrowser() preferredBrowser {
	desktopID := defaultDesktopID()
	kind := browserKindForDesktopID(desktopID)
	if kind == browserUnknown {
		return preferredBrowser{}
	}
	executable := desktopExecutable(desktopID)
	if executable == "" || !executableMatchesBrowserKind(executable, kind) {
		return preferredBrowser{}
	}
	return preferredBrowser{kind: kind, executable: executable}
}

func defaultDesktopID() string {
	if output, err := exec.Command("xdg-settings", "get", "default-web-browser").Output(); err == nil {
		if identifier := strings.TrimSpace(string(output)); identifier != "" {
			return identifier
		}
	}
	if output, err := exec.Command("xdg-mime", "query", "default", "x-scheme-handler/https").Output(); err == nil {
		return strings.TrimSpace(string(output))
	}
	return ""
}

func browserKindForDesktopID(desktopID string) browserKind {
	desktopID = strings.ToLower(desktopID)
	switch {
	case strings.Contains(desktopID, "firefox"):
		return browserFirefox
	case strings.Contains(desktopID, "chrome"),
		strings.Contains(desktopID, "chromium"),
		strings.Contains(desktopID, "edge"),
		strings.Contains(desktopID, "brave"),
		strings.Contains(desktopID, "vivaldi"),
		strings.Contains(desktopID, "opera"):
		return browserChromium
	default:
		return browserUnknown
	}
}

func desktopExecutable(desktopID string) string {
	locations := make([]string, 0, 8)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		locations = append(locations,
			filepath.Join(home, ".local", "share", "applications"),
			filepath.Join(home, ".local", "share", "flatpak", "exports", "share", "applications"),
		)
	}
	if dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); dataHome != "" {
		locations = append(locations, filepath.Join(dataHome, "applications"))
	}
	dataDirectories := strings.Split(os.Getenv("XDG_DATA_DIRS"), string(os.PathListSeparator))
	if len(dataDirectories) == 0 || (len(dataDirectories) == 1 && dataDirectories[0] == "") {
		dataDirectories = []string{"/usr/local/share", "/usr/share"}
	}
	for _, directory := range dataDirectories {
		if strings.TrimSpace(directory) != "" {
			locations = append(locations, filepath.Join(directory, "applications"))
		}
	}
	locations = append(locations, "/var/lib/flatpak/exports/share/applications")
	for _, location := range locations {
		data, err := os.ReadFile(filepath.Join(location, desktopID))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "Exec=") {
				continue
			}
			fields := desktopCommandFields(strings.TrimSpace(strings.TrimPrefix(line, "Exec=")))
			if len(fields) == 0 {
				return ""
			}
			if filepath.Base(fields[0]) == "env" {
				for _, field := range fields[1:] {
					if !strings.HasPrefix(field, "-") && !strings.Contains(field, "=") {
						fields = []string{field}
						break
					}
				}
			}
			executable := fields[0]
			if resolved, err := exec.LookPath(executable); err == nil {
				return resolved
			}
			if executable := firstExistingFile([]string{executable}); executable != "" {
				return executable
			}
			return ""
		}
	}
	return ""
}

func desktopCommandFields(command string) []string {
	var fields []string
	var current strings.Builder
	var quote rune
	escaped := false
	flush := func() {
		if current.Len() > 0 {
			fields = append(fields, current.String())
			current.Reset()
		}
	}
	for _, character := range command {
		switch {
		case escaped:
			current.WriteRune(character)
			escaped = false
		case character == '\\':
			escaped = true
		case quote != 0:
			if character == quote {
				quote = 0
			} else {
				current.WriteRune(character)
			}
		case character == '\'' || character == '"':
			quote = character
		case character == ' ' || character == '\t':
			flush()
		default:
			current.WriteRune(character)
		}
	}
	flush()
	return fields
}

func executableMatchesBrowserKind(executable string, kind browserKind) bool {
	name := strings.ToLower(filepath.Base(executable))
	switch kind {
	case browserFirefox:
		return strings.Contains(name, "firefox")
	case browserChromium:
		return strings.Contains(name, "chrome") ||
			strings.Contains(name, "chromium") ||
			strings.Contains(name, "msedge") ||
			strings.Contains(name, "brave") ||
			strings.Contains(name, "vivaldi") ||
			strings.Contains(name, "opera")
	default:
		return false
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
