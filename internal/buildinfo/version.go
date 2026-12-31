package buildinfo

import "strings"

// Version is the user-facing OpenMailX version. Release builds may override it
// with: -ldflags "-X github.com/openmailx/openmailx/internal/buildinfo.Version=x.y.z"
var Version = "0.6.51"

// IsBeta reports whether version is tagged as a beta prerelease.
func IsBeta(version string) bool {
	normalized := strings.TrimSpace(version)
	if len(normalized) > 1 && (normalized[0] == 'v' || normalized[0] == 'V') &&
		normalized[1] >= '0' && normalized[1] <= '9' {
		normalized = normalized[1:]
	}
	if buildMetadata := strings.IndexByte(normalized, '+'); buildMetadata >= 0 {
		normalized = normalized[:buildMetadata]
	}
	prerelease := strings.IndexByte(normalized, '-')
	if prerelease < 0 {
		return false
	}
	identifier := strings.ToLower(normalized[prerelease+1:])
	if !strings.HasPrefix(identifier, "beta") {
		return false
	}
	if len(identifier) == len("beta") {
		return true
	}
	next := identifier[len("beta")]
	return next == '.' || next == '-' || (next >= '0' && next <= '9')
}
