//go:build windows

package shelltext

import (
	"syscall"
	"unsafe"
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultLocaleName = kernel32.NewProc("GetUserDefaultLocaleName")
)

// System returns the desktop-shell locale of the host from the Windows user
// default locale (for example "zh-CN").
func System() Locale {
	buffer := make([]uint16, 85) // LOCALE_NAME_MAX_LENGTH
	length, _, _ := procGetUserDefaultLocaleName.Call(
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
	)
	if length == 0 {
		return English
	}
	return Resolve(syscall.UTF16ToString(buffer[:length-1]))
}
