//go:build windows

package tray

import "github.com/energye/systray"

type windowsBackend struct{}

// New creates the native Windows notification-area controller.
func New(icon []byte) Controller {
	return newController(windowsBackend{}, icon)
}

func (windowsBackend) run(onReady, onExit func()) {
	systray.Run(onReady, onExit)
}

func (windowsBackend) setIcon(icon []byte) {
	systray.SetIcon(icon)
}

func (windowsBackend) setTooltip(tooltip string) {
	systray.SetTooltip(tooltip)
}

func (windowsBackend) setOnClick(fn func()) {
	systray.SetOnClick(func(systray.IMenu) {
		fn()
	})
}

func (windowsBackend) addMenuItem(title, tooltip string) menuItem {
	return systray.AddMenuItem(title, tooltip)
}

func (windowsBackend) addSeparator() {
	systray.AddSeparator()
}

func (windowsBackend) quit() {
	systray.Quit()
}
