// Package menubar manages the native macOS menu bar entry for the desktop app.
package menubar

import (
	"errors"

	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

// Actions are the application callbacks exposed by the menu bar item.
type Actions struct {
	Show func()
	Hide func()
	Quit func()
}

// Start installs the menu bar item with the given shell wording and returns an
// idempotent cleanup function.
func Start(actions Actions, text shelltext.Text) (func(), error) {
	if err := validateActions(actions); err != nil {
		return nil, err
	}
	return start(actions, text)
}

// SetUnread shows the new-mail reminder on the menu bar item. count is the
// number of unread messages; zero clears the reminder. It is safe to call
// before the item is installed or on platforms without a menu bar.
func SetUnread(count int) {
	if count < 0 {
		count = 0
	}
	setUnread(count)
}

func validateActions(actions Actions) error {
	switch {
	case actions.Show == nil:
		return errors.New("menu bar show action is required")
	case actions.Hide == nil:
		return errors.New("menu bar hide action is required")
	case actions.Quit == nil:
		return errors.New("menu bar quit action is required")
	default:
		return nil
	}
}
