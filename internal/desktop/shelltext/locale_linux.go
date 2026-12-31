//go:build linux

package shelltext

import "os"

// System returns the desktop-shell locale of the host from the POSIX locale
// environment, the same variables desktop sessions use for native menus.
func System() Locale {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := os.Getenv(key); value != "" {
			return Resolve(value)
		}
	}
	return English
}
