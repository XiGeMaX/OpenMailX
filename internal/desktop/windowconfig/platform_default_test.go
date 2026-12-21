//go:build !windows

package windowconfig

import "testing"

func TestDefaultKeepsStandardDesktopSizeOutsideWindows(t *testing.T) {
	got := Default()
	if got != preferred() {
		t.Fatalf("Default() = %+v, want %+v", got, preferred())
	}
}
