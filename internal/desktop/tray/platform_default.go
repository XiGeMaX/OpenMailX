//go:build !windows && !linux

package tray

import (
	"context"

	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

type inactiveController struct{}

// New keeps the standard desktop behavior unchanged outside Windows and Linux.
func New([]byte, shelltext.Text) Controller {
	return inactiveController{}
}

func (inactiveController) Start(context.Context, Actions) error {
	return nil
}

func (inactiveController) Close() {}

func (inactiveController) ShouldHideOnClose() bool {
	return false
}

func (inactiveController) SetUnread(int) {}
