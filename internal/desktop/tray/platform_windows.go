//go:build windows

package tray

import (
	"github.com/energye/systray"
	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

type windowsBackend struct {
	baseIcon  []byte
	alertIcon []byte
}

// New creates the native Windows notification-area controller. Windows has no
// tray badge API, so the new-mail reminder swaps the notification-area icon
// for a badged copy of the base icon and updates the hover tooltip.
func New(icon []byte, text shelltext.Text) Controller {
	alertIcon, _ := badgedICO(icon)
	return newController(&windowsBackend{
		baseIcon:  append([]byte(nil), icon...),
		alertIcon: alertIcon,
	}, icon, text)
}

func (*windowsBackend) run(onReady, onExit func()) {
	systray.Run(onReady, onExit)
}

func (*windowsBackend) setIcon(icon []byte) {
	systray.SetIcon(icon)
}

func (*windowsBackend) setTooltip(tooltip string) {
	systray.SetTooltip(tooltip)
}

func (*windowsBackend) setOnClick(fn func()) {
	systray.SetOnClick(func(systray.IMenu) {
		fn()
	})
}

func (*windowsBackend) addMenuItem(title, tooltip string) menuItem {
	return systray.AddMenuItem(title, tooltip)
}

func (*windowsBackend) addSeparator() {
	systray.AddSeparator()
}

func (*windowsBackend) quit() {
	systray.Quit()
}

func (b *windowsBackend) setReminder(unread int) {
	systray.SetIcon(b.reminderIcon(unread))
}

func (b *windowsBackend) reminderIcon(unread int) []byte {
	if unread > 0 && len(b.alertIcon) > 0 {
		return b.alertIcon
	}
	return b.baseIcon
}
