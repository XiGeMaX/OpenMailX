//go:build !windows && (!darwin || !cgo)

package windowconfig

import "testing"

func TestDefaultKeepsStandardDesktopSizeWithoutWorkAreaData(t *testing.T) {
	got := Default()
	if got != preferred() {
		t.Fatalf("Default() = %+v, want %+v", got, preferred())
	}
}
