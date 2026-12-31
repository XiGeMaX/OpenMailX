//go:build !darwin || !cgo

package menubar

import "github.com/openmailx/openmailx/internal/desktop/shelltext"

func start(Actions, shelltext.Text) (func(), error) {
	return func() {}, nil
}

func setUnread(int) {}
