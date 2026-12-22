//go:build darwin

package oauthwindow

import (
	"bytes"
	"encoding/json"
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
	return startBrowserCommand(exec.Command("open", authorizationURL), browserLaunchGrace)
}

func findDefaultBrowser() preferredBrowser {
	exported, err := exec.Command(
		"defaults",
		"export",
		"com.apple.LaunchServices/com.apple.launchservices.secure",
		"-",
	).Output()
	if err != nil {
		return preferredBrowser{}
	}
	convert := exec.Command("plutil", "-convert", "json", "-o", "-", "--", "-")
	convert.Stdin = bytes.NewReader(exported)
	raw, err := convert.Output()
	if err != nil {
		return preferredBrowser{}
	}
	var settings struct {
		Handlers []struct {
			ContentType string `json:"LSHandlerContentType"`
			Role        string `json:"LSHandlerRoleAll"`
		} `json:"LSHandlers"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return preferredBrowser{}
	}
	for _, handler := range settings.Handlers {
		if handler.ContentType == "com.apple.default-app.web-browser" {
			return preferredBrowserForBundleID(handler.Role)
		}
	}
	return preferredBrowser{}
}

func preferredBrowserForBundleID(bundleID string) preferredBrowser {
	bundleID = strings.ToLower(strings.TrimSpace(bundleID))
	kind, applications := browserApplicationsForBundleID(bundleID)
	if kind == browserUnknown {
		return preferredBrowser{}
	}
	return preferredBrowser{kind: kind, executable: installedApplication(applications)}
}

func browserApplicationsForBundleID(bundleID string) (browserKind, []string) {
	switch bundleID {
	case "org.mozilla.firefox":
		return browserFirefox, []string{"Firefox.app/Contents/MacOS/firefox"}
	case "org.mozilla.firefoxdeveloperedition":
		return browserFirefox, []string{
			"Firefox Developer Edition.app/Contents/MacOS/firefox",
		}
	case "org.mozilla.nightly":
		return browserFirefox, []string{"Firefox Nightly.app/Contents/MacOS/firefox"}
	case "com.google.chrome":
		return browserChromium, []string{"Google Chrome.app/Contents/MacOS/Google Chrome"}
	case "com.google.chrome.beta":
		return browserChromium, []string{
			"Google Chrome Beta.app/Contents/MacOS/Google Chrome Beta",
		}
	case "com.google.chrome.canary":
		return browserChromium, []string{
			"Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
		}
	case "com.google.chrome.dev":
		return browserChromium, []string{
			"Google Chrome Dev.app/Contents/MacOS/Google Chrome Dev",
		}
	case "com.microsoft.edgemac":
		return browserChromium, []string{
			"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "com.microsoft.edgemac.beta":
		return browserChromium, []string{
			"Microsoft Edge Beta.app/Contents/MacOS/Microsoft Edge Beta",
		}
	case "com.microsoft.edgemac.dev":
		return browserChromium, []string{
			"Microsoft Edge Dev.app/Contents/MacOS/Microsoft Edge Dev",
		}
	case "com.microsoft.edgemac.canary":
		return browserChromium, []string{
			"Microsoft Edge Canary.app/Contents/MacOS/Microsoft Edge Canary",
		}
	case "com.brave.browser":
		return browserChromium, []string{
			"Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	case "com.brave.browser.beta":
		return browserChromium, []string{
			"Brave Browser Beta.app/Contents/MacOS/Brave Browser Beta",
		}
	case "com.brave.browser.nightly":
		return browserChromium, []string{
			"Brave Browser Nightly.app/Contents/MacOS/Brave Browser Nightly",
		}
	case "com.brave.browser.dev":
		return browserChromium, []string{
			"Brave Browser Dev.app/Contents/MacOS/Brave Browser Dev",
		}
	case "org.chromium.chromium":
		return browserChromium, []string{"Chromium.app/Contents/MacOS/Chromium"}
	case "com.vivaldi.vivaldi":
		return browserChromium, []string{"Vivaldi.app/Contents/MacOS/Vivaldi"}
	case "com.operasoftware.opera":
		return browserChromium, []string{"Opera.app/Contents/MacOS/Opera"}
	case "company.thebrowser.browser":
		return browserChromium, []string{"Arc.app/Contents/MacOS/Arc"}
	default:
		return browserUnknown, nil
	}
}

func installedApplication(applications []string) string {
	roots := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		roots = append(roots, filepath.Join(home, "Applications"))
	}
	candidates := make([]string, 0, len(roots)*len(applications))
	for _, application := range applications {
		for _, root := range roots {
			candidates = append(candidates, filepath.Join(root, application))
		}
	}
	return firstExistingFile(candidates)
}

func findChromiumBrowser() string {
	applications := []string{
		"Google Chrome.app/Contents/MacOS/Google Chrome",
		"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"Brave Browser.app/Contents/MacOS/Brave Browser",
		"Chromium.app/Contents/MacOS/Chromium",
	}
	if executable := installedApplication(applications); executable != "" {
		return executable
	}
	return ""
}
