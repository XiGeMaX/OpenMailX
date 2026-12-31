package tray

import (
	"context"
	"encoding/binary"
	"errors"
	"sync"

	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

// Actions connects the host-independent tray lifecycle to the desktop window.
type Actions struct {
	Show func()
	Hide func()
	Quit func()
}

// Controller owns the desktop tray icon and its lifecycle.
type Controller interface {
	Start(context.Context, Actions) error
	Close()
	ShouldHideOnClose() bool
	// SetUnread mirrors the current unread mail count onto the tray icon.
	// Zero clears the new-mail reminder. It is safe to call in any lifecycle
	// state and from any goroutine.
	SetUnread(count int)
}

type menuItem interface {
	Click(func())
}

type backend interface {
	run(onReady, onExit func())
	setIcon([]byte)
	setTooltip(string)
	setReminder(unread int)
	setOnClick(func())
	addMenuItem(title, tooltip string) menuItem
	addSeparator()
	quit()
}

type controller struct {
	mu            sync.Mutex
	backend       backend
	icon          []byte
	text          shelltext.Text
	unread        int
	applied       bool
	appliedUnread int

	started bool
	ready   bool
	active  bool
	closing bool
	actions Actions
}

func newController(backend backend, icon []byte, text shelltext.Text) *controller {
	return &controller{
		backend: backend,
		icon:    append([]byte(nil), icon...),
		text:    text,
	}
}

func (c *controller) Start(ctx context.Context, actions Actions) error {
	if err := validateStart(ctx, c.icon, actions); err != nil {
		return err
	}

	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return errors.New("system tray has already started")
	}
	c.started = true
	c.actions = actions
	c.mu.Unlock()

	go c.backend.run(c.initialize, c.stopped)
	return nil
}

func (c *controller) initialize() {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		c.backend.quit()
		return
	}
	c.mu.Unlock()

	c.backend.setIcon(c.icon)
	c.backend.setOnClick(func() {
		c.show()
	})

	// Every word the tray shows comes from the shared shell wording, so the
	// Windows notification area and the Linux StatusNotifierItem menu use the
	// same language as the macOS menu bar.
	openWindow := c.backend.addMenuItem(c.text.ShowWindow, c.text.ShowWindowHint)
	openWindow.Click(func() {
		c.show()
	})
	hideWindow := c.backend.addMenuItem(c.text.HideToTray, c.text.HideToTrayHint)
	hideWindow.Click(func() {
		c.hide()
	})
	c.backend.addSeparator()
	exit := c.backend.addMenuItem(c.text.Quit, c.text.QuitHint)
	exit.Click(func() {
		c.requestQuit()
	})

	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		c.backend.quit()
		return
	}
	c.ready = true
	c.active = true
	// The reminder is applied while holding the lock so it cannot overtake a
	// concurrent SetUnread call.
	c.applyReminderLocked()
	c.mu.Unlock()
}

// SetUnread mirrors the unread mail count onto the tray icon. Zero clears the
// new-mail reminder.
func (c *controller) SetUnread(count int) {
	if count < 0 {
		count = 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unread = count
	c.applyReminderLocked()
}

func (c *controller) applyReminderLocked() {
	if !c.ready || c.closing {
		return
	}
	if c.applied && c.appliedUnread == c.unread {
		return
	}
	c.backend.setTooltip(c.text.UnreadTooltip(c.unread))
	c.backend.setReminder(c.unread)
	c.applied = true
	c.appliedUnread = c.unread
}

func (c *controller) show() {
	c.mu.Lock()
	available := c.active && !c.closing
	action := c.actions.Show
	c.mu.Unlock()
	if available && action != nil {
		action()
	}
}

func (c *controller) hide() {
	c.mu.Lock()
	available := c.active && !c.closing
	action := c.actions.Hide
	c.mu.Unlock()
	if available && action != nil {
		action()
	}
}

func (c *controller) requestQuit() {
	c.mu.Lock()
	if !c.active || c.closing {
		c.mu.Unlock()
		return
	}
	c.closing = true
	c.active = false
	action := c.actions.Quit
	c.mu.Unlock()
	if action != nil {
		action()
	}
}

func (c *controller) stopped() {
	c.mu.Lock()
	c.ready = false
	c.active = false
	c.mu.Unlock()
}

func (c *controller) Close() {
	c.mu.Lock()
	c.closing = true
	c.active = false
	shouldQuit := c.ready
	c.ready = false
	c.mu.Unlock()
	if shouldQuit {
		c.backend.quit()
	}
}

func (c *controller) ShouldHideOnClose() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active && !c.closing
}

func validateStart(ctx context.Context, icon []byte, actions Actions) error {
	if ctx == nil {
		return errors.New("system tray requires a desktop context")
	}
	if !validICO(icon) {
		return errors.New("system tray requires a valid Windows icon")
	}
	if actions.Show == nil || actions.Hide == nil || actions.Quit == nil {
		return errors.New("system tray requires window and exit actions")
	}
	return nil
}

func validICO(icon []byte) bool {
	if len(icon) < 6 || icon[0] != 0 || icon[1] != 0 || icon[2] != 1 || icon[3] != 0 {
		return false
	}
	count := int(binary.LittleEndian.Uint16(icon[4:6]))
	return count > 0 && len(icon) >= 6+count*16
}
