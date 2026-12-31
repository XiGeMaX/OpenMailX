//go:build darwin && cgo

package windowconfig

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>

// openmailx_visible_work_area reports the visible frame of the screen the
// window opens on, in points: the area left between the menu bar and the Dock.
static void openmailx_visible_work_area(int *width, int *height) {
    // NSScreen reads AppKit state, so make sure the shared application exists.
    [NSApplication sharedApplication];
    NSScreen *screen = [NSScreen mainScreen];
    if (screen == nil) {
        screen = [[NSScreen screens] firstObject];
    }
    if (screen == nil) {
        *width = 0;
        *height = 0;
        return;
    }
    NSRect visible = screen.visibleFrame;
    *width = (int)visible.size.width;
    *height = (int)visible.size.height;
}
*/
import "C"

// visibleWorkArea reports the screen area left between the menu bar and the
// Dock, in points. macOS screens already report logical pixels, so the value
// needs no DPI correction.
func visibleWorkArea() (int, int) {
	var width, height C.int
	C.openmailx_visible_work_area(&width, &height)
	return int(width), int(height)
}

// Default returns a normal window size that fits the macOS screen's visible
// frame. A window larger than the visible frame is centred behind the menu bar
// and below the Dock, where neither the title bar nor the resize edges can be
// reached.
func Default() Config {
	width, height := visibleWorkArea()
	return fitToWorkArea(preferred(), width, height, 96)
}
