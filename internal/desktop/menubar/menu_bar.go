// Package menubar manages the native macOS menu bar entry for the desktop app.
package menubar

import "errors"

// Actions are the application callbacks exposed by the menu bar item.
type Actions struct {
	Show func()
	Hide func()
	Quit func()
}

// Start installs the menu bar item and returns an idempotent cleanup function.
func Start(actions Actions) (func(), error) {
	if err := validateActions(actions); err != nil {
		return nil, err
	}
	return start(actions)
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
