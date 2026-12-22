//go:build darwin

package oauthwindow

import (
	"os"
	"testing"
)

func TestFindDefaultBrowserUsesLaunchServicesPreference(t *testing.T) {
	browser := findDefaultBrowser()
	if browser.kind == browserUnknown {
		t.Skip("the current default browser does not expose a managed OAuth protocol")
	}
	if browser.executable == "" {
		t.Fatalf("default browser = %+v", browser)
	}
	if info, err := os.Stat(browser.executable); err != nil || info.IsDir() {
		t.Fatalf("default browser executable %q = %v", browser.executable, err)
	}
}

func TestPreferredBrowserBundleMapsToExactInstalledChannel(t *testing.T) {
	tests := map[string]string{
		"com.google.chrome.beta":              "Google Chrome Beta.app/Contents/MacOS/Google Chrome Beta",
		"com.google.chrome.dev":               "Google Chrome Dev.app/Contents/MacOS/Google Chrome Dev",
		"com.microsoft.edgemac.dev":           "Microsoft Edge Dev.app/Contents/MacOS/Microsoft Edge Dev",
		"org.mozilla.firefoxdeveloperedition": "Firefox Developer Edition.app/Contents/MacOS/firefox",
		"com.brave.browser.dev":               "Brave Browser Dev.app/Contents/MacOS/Brave Browser Dev",
		"com.brave.browser.nightly":           "Brave Browser Nightly.app/Contents/MacOS/Brave Browser Nightly",
	}
	for bundleID, want := range tests {
		kind, applications := browserApplicationsForBundleID(bundleID)
		if kind == browserUnknown || len(applications) != 1 || applications[0] != want {
			t.Fatalf("browserApplicationsForBundleID(%q) = %v, %v; want %q", bundleID, kind, applications, want)
		}
	}
}
