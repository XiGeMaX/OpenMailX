//go:build !windows && !linux && (!darwin || !cgo)

package shelltext

// System falls back to English when the host exposes no preferred language.
func System() Locale {
	return English
}
