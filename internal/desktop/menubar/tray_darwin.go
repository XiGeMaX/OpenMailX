//go:build darwin && cgo

package menubar

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
#include "tray_darwin.h"
*/
import "C"

import (
	_ "embed"
	"errors"
	"sync"
	"unsafe"
)

//go:embed trayicon.png
var trayIconPNG []byte

var menuBarState struct {
	sync.RWMutex
	active  bool
	actions Actions
}

func start(actions Actions) (func(), error) {
	menuBarState.Lock()
	if menuBarState.active {
		menuBarState.Unlock()
		return nil, errors.New("menu bar item is already installed")
	}
	menuBarState.active = true
	menuBarState.actions = actions
	menuBarState.Unlock()

	tooltip := C.CString("OpenMailX")
	defer C.free(unsafe.Pointer(tooltip))
	C.openmailx_menubar_install(
		unsafe.Pointer(&trayIconPNG[0]),
		C.size_t(len(trayIconPNG)),
		tooltip,
	)

	var once sync.Once
	return func() {
		once.Do(func() {
			menuBarState.Lock()
			menuBarState.active = false
			menuBarState.actions = Actions{}
			menuBarState.Unlock()
			C.openmailx_menubar_remove()
		})
	}, nil
}

func currentActions() Actions {
	menuBarState.RLock()
	defer menuBarState.RUnlock()
	return menuBarState.actions
}

func setUnread(count int) {
	C.openmailx_menubar_set_unread(C.int(count))
}

//export openmailxMenuBarShow
func openmailxMenuBarShow() {
	if action := currentActions().Show; action != nil {
		action()
	}
}

//export openmailxMenuBarHide
func openmailxMenuBarHide() {
	if action := currentActions().Hide; action != nil {
		action()
	}
}

//export openmailxMenuBarQuit
func openmailxMenuBarQuit() {
	if action := currentActions().Quit; action != nil {
		action()
	}
}
