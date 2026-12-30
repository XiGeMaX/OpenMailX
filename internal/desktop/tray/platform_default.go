//go:build !windows && !linux

package tray

import "context"

type inactiveController struct{}

// New keeps the standard desktop behavior unchanged outside Windows and Linux.
func New([]byte) Controller {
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
