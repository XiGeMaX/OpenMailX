//go:build windows

package windowconfig

import (
	"syscall"
	"unsafe"
)

const (
	monitorDefaultToPrimary = 1
	effectiveDPI            = 0
	spiGetWorkArea          = 0x0030
	logicalDPI              = 88
)

var (
	user32                    = syscall.NewLazyDLL("user32.dll")
	gdi32                     = syscall.NewLazyDLL("gdi32.dll")
	shcore                    = syscall.NewLazyDLL("shcore.dll")
	procSystemParametersInfoW = user32.NewProc("SystemParametersInfoW")
	procMonitorFromWindow     = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW       = user32.NewProc("GetMonitorInfoW")
	procGetDpiForSystem       = user32.NewProc("GetDpiForSystem")
	procGetDC                 = user32.NewProc("GetDC")
	procReleaseDC             = user32.NewProc("ReleaseDC")
	procGetDeviceCaps         = gdi32.NewProc("GetDeviceCaps")
	procGetDpiForMonitor      = shcore.NewProc("GetDpiForMonitor")
)

type rect struct {
	left   int32
	top    int32
	right  int32
	bottom int32
}

type monitorInfo struct {
	cbSize   uint32
	monitor  rect
	workArea rect
	flags    uint32
}

// Default returns a normal window size that fits the primary monitor. Wails
// scales desktop dimensions by the monitor DPI on Windows, so an unscaled
// 1440x920 default can exceed the work area on high-DPI displays.
func Default() Config {
	width, height, monitor, ok := primaryWorkArea()
	config := preferred()
	if !ok {
		return config
	}
	return fitToWorkArea(config, width, height, primaryDPI(monitor))
}

func primaryWorkArea() (int, int, uintptr, bool) {
	monitor, _, _ := procMonitorFromWindow.Call(0, monitorDefaultToPrimary)
	if monitor != 0 {
		info := monitorInfo{
			cbSize: uint32(unsafe.Sizeof(monitorInfo{})),
		}
		ok, _, _ := procGetMonitorInfoW.Call(
			monitor,
			uintptr(unsafe.Pointer(&info)),
		)
		if ok != 0 {
			width := int(info.workArea.right - info.workArea.left)
			height := int(info.workArea.bottom - info.workArea.top)
			if width > 0 && height > 0 {
				return width, height, monitor, true
			}
		}
	}

	var workArea rect
	ok, _, _ := procSystemParametersInfoW.Call(
		spiGetWorkArea,
		0,
		uintptr(unsafe.Pointer(&workArea)),
		0,
	)
	if ok == 0 {
		return 0, 0, monitor, false
	}
	width := int(workArea.right - workArea.left)
	height := int(workArea.bottom - workArea.top)
	return width, height, monitor, width > 0 && height > 0
}

func primaryDPI(monitor uintptr) uint {
	if monitor != 0 && procGetDpiForMonitor.Find() == nil {
		var dpiX, dpiY uint32
		result, _, _ := procGetDpiForMonitor.Call(
			monitor,
			effectiveDPI,
			uintptr(unsafe.Pointer(&dpiX)),
			uintptr(unsafe.Pointer(&dpiY)),
		)
		if uint32(result) == 0 && dpiX > 0 {
			return uint(dpiX)
		}
	}
	if procGetDpiForSystem.Find() == nil {
		if dpi, _, _ := procGetDpiForSystem.Call(); dpi > 0 {
			return uint(dpi)
		}
	}

	deviceContext, _, _ := procGetDC.Call(0)
	if deviceContext == 0 {
		return 96
	}
	defer procReleaseDC.Call(0, deviceContext)
	if dpi, _, _ := procGetDeviceCaps.Call(deviceContext, logicalDPI); dpi > 0 {
		return uint(dpi)
	}
	return 96
}
