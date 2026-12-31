//go:build darwin && cgo

package windowconfig

import "testing"

func TestDefaultFitsMacOSVisibleWorkArea(t *testing.T) {
	width, height := visibleWorkArea()
	if width <= 0 || height <= 0 {
		t.Fatal("visibleWorkArea() reported no screen area on macOS")
	}

	got := Default()
	want := fitToWorkArea(preferred(), width, height, 96)
	if got != want {
		t.Fatalf("Default() = %+v, want %+v", got, want)
	}
	if got.Width > width-outerMargin*2 {
		t.Fatalf("Default() width %d exceeds the %d point work area", got.Width, width)
	}
	if got.Height > height-outerMargin*2 {
		t.Fatalf("Default() height %d exceeds the %d point work area", got.Height, height)
	}
	if got.MinWidth > got.Width || got.MinHeight > got.Height {
		t.Fatalf("Default() minimum size exceeds the window: %+v", got)
	}
}
