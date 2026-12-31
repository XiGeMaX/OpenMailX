//go:build !windows && (!darwin || !cgo)

package windowconfig

// Default returns the standard desktop window size.
func Default() Config {
	return preferred()
}
