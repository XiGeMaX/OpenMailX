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

	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

//go:embed trayicon.png
var trayIconPNG []byte

var menuBarState = struct {
	sync.RWMutex
	active  bool
	actions Actions
	text    shelltext.Text
}{text: shelltext.For(shelltext.English)}

func start(actions Actions, text shelltext.Text) (func(), error) {
	menuBarState.Lock()
	if menuBarState.active {
		menuBarState.Unlock()
		return nil, errors.New("menu bar item is already installed")
	}
	menuBarState.active = true
	menuBarState.actions = actions
	menuBarState.text = text
	menuBarState.Unlock()

	// The shell wording comes from the shared language table so the menu bar
	// and the Windows/Linux tray always describe the same actions in the same
	// language.
	tooltip := C.CString(text.UnreadTooltip(0))
	showLabel := C.CString(text.ShowWindow)
	hideLabel := C.CString(text.HideWindow)
	quitLabel := C.CString(text.Quit)
	defer func() {
		C.free(unsafe.Pointer(tooltip))
		C.free(unsafe.Pointer(showLabel))
		C.free(unsafe.Pointer(hideLabel))
		C.free(unsafe.Pointer(quitLabel))
	}()
	C.openmailx_menubar_install(
		unsafe.Pointer(&trayIconPNG[0]),
		C.size_t(len(trayIconPNG)),
		tooltip,
		showLabel,
		hideLabel,
		quitLabel,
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
	menuBarState.RLock()
	text := menuBarState.text
	menuBarState.RUnlock()

	tooltip := C.CString(text.UnreadTooltip(count))
	defer C.free(unsafe.Pointer(tooltip))
	C.openmailx_menubar_set_unread(C.int(count), tooltip)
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
