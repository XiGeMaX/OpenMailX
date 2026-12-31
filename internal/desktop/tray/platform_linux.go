//go:build linux

package tray

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
	"github.com/openmailx/openmailx/internal/desktop/shelltext"
)

const (
	statusNotifierWatcher = "org.kde.StatusNotifierWatcher"
	statusNotifierItem    = "org.kde.StatusNotifierItem"
	statusNotifierPath    = dbus.ObjectPath("/StatusNotifierItem")
	dbusMenuInterface     = "com.canonical.dbusmenu"
	dbusMenuPath          = dbus.ObjectPath("/StatusNotifierMenu")
)

//go:embed trayicon_linux.png
var trayIconLinux []byte

type linuxController struct {
	mu            sync.Mutex
	actions       Actions
	text          shelltext.Text
	active        bool
	closing       bool
	started       bool
	stop          chan struct{}
	conn          *dbus.Conn
	props         *prop.Properties
	base          linuxIconPixmap
	attn          linuxIconPixmap
	overlay       linuxIconPixmap
	unread        int
	applied       bool
	appliedUnread int
}

// New creates a StatusNotifierItem tray controller for Linux desktops.
func New(_ []byte, text shelltext.Text) Controller {
	return &linuxController{text: text}
}

// wording returns the localized menu and tooltip text. A controller that was
// built without wording keeps the original English labels.
func (c *linuxController) wording() shelltext.Text {
	if c == nil || c.text.ShowWindow == "" {
		return shelltext.For(shelltext.English)
	}
	return c.text
}

func (c *linuxController) Start(ctx context.Context, actions Actions) error {
	if ctx == nil {
		return errors.New("system tray requires a desktop context")
	}
	if actions.Show == nil || actions.Hide == nil || actions.Quit == nil {
		return errors.New("system tray requires window and exit actions")
	}

	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return errors.New("system tray has already started")
	}
	if c.closing {
		c.mu.Unlock()
		return errors.New("system tray has already closed")
	}
	c.started = true
	c.actions = actions
	c.mu.Unlock()
	started := false
	defer func() {
		if started {
			return
		}
		c.mu.Lock()
		c.started = false
		c.actions = Actions{}
		c.mu.Unlock()
	}()

	pixmap, err := linuxPixmap(trayIconLinux)
	if err != nil {
		return fmt.Errorf("decode system tray icon: %w", err)
	}
	attention, err := linuxAttentionPixmap(trayIconLinux)
	if err != nil {
		return fmt.Errorf("decode system tray reminder icon: %w", err)
	}
	overlay, err := linuxOverlayPixmap(trayIconLinux)
	if err != nil {
		return fmt.Errorf("decode system tray overlay icon: %w", err)
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("connect to the Linux desktop session bus: %w", err)
	}
	cleanup := func() {
		_ = conn.Close()
	}

	notifier := &linuxNotifier{controller: c}
	menu := &linuxMenu{controller: c}
	if err := conn.ExportSubtreeMethodTable(map[string]interface{}{
		"ContextMenu":       notifier.ContextMenu,
		"Activate":          notifier.Activate,
		"SecondaryActivate": notifier.SecondaryActivate,
		"Scroll":            notifier.Scroll,
	}, statusNotifierPath, statusNotifierItem); err != nil {
		cleanup()
		return fmt.Errorf("export StatusNotifierItem methods: %w", err)
	}
	if err := conn.ExportSubtreeMethodTable(map[string]interface{}{
		"GetLayout":          menu.GetLayout,
		"GetGroupProperties": menu.GetGroupProperties,
		"GetProperty":        menu.GetProperty,
		"Event":              menu.Event,
		"EventGroup":         menu.EventGroup,
		"AboutToShow":        menu.AboutToShow,
		"AboutToShowGroup":   menu.AboutToShowGroup,
	}, dbusMenuPath, dbusMenuInterface); err != nil {
		cleanup()
		return fmt.Errorf("export tray menu methods: %w", err)
	}

	itemProps, err := prop.Export(conn, statusNotifierPath, notifierProperties(c.wording(), pixmap, attention, overlay))
	if err != nil {
		cleanup()
		return fmt.Errorf("export StatusNotifierItem properties: %w", err)
	}
	if _, err := prop.Export(conn, dbusMenuPath, map[string]map[string]*prop.Prop{
		dbusMenuInterface: {
			"Version":       {Value: uint32(1), Emit: prop.EmitConst},
			"TextDirection": {Value: "ltr", Emit: prop.EmitConst},
			"Status":        {Value: "normal", Emit: prop.EmitConst},
			"IconThemePath": {Value: []string{}, Emit: prop.EmitConst},
		},
	}); err != nil {
		cleanup()
		return fmt.Errorf("export tray menu properties: %w", err)
	}
	if err := exportLinuxTrayIntrospection(conn, itemProps); err != nil {
		cleanup()
		return err
	}

	serviceName := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	reply, err := conn.RequestName(serviceName, dbus.NameFlagDoNotQueue)
	if err != nil {
		cleanup()
		return fmt.Errorf("claim StatusNotifierItem bus name: %w", err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		cleanup()
		return errors.New("StatusNotifierItem bus name is already owned")
	}

	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, statusNotifierWatcher),
	); err != nil {
		cleanup()
		return fmt.Errorf("watch the desktop tray service: %w", err)
	}
	if err := registerLinuxTray(ctx, conn); err != nil {
		cleanup()
		return err
	}

	stop := make(chan struct{})
	c.mu.Lock()
	if c.closing || ctx.Err() != nil {
		c.mu.Unlock()
		cleanup()
		return errors.New("system tray closed while starting")
	}
	c.active = true
	c.stop = stop
	c.conn = conn
	c.props = itemProps
	c.base = pixmap
	c.attn = attention
	c.overlay = overlay
	// The exported properties already carry the idle (unread 0) reminder.
	c.applied = true
	c.appliedUnread = 0
	if c.unread > 0 {
		c.applyReminderLocked()
	}
	started = true
	c.mu.Unlock()
	go c.watchTrayWatcher(signals, stop)
	return nil
}

func (c *linuxController) watchTrayWatcher(signals <-chan *dbus.Signal, stop <-chan struct{}) {
	for {
		select {
		case signal, ok := <-signals:
			if !ok {
				return
			}
			if signal.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(signal.Body) < 3 {
				continue
			}
			name, nameOK := signal.Body[0].(string)
			owner, ownerOK := signal.Body[2].(string)
			if nameOK && ownerOK && name == statusNotifierWatcher && owner != "" {
				c.mu.Lock()
				conn := c.conn
				c.mu.Unlock()
				if conn != nil {
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					_ = registerLinuxTray(ctx, conn)
					cancel()
				}
			}
		case <-stop:
			return
		}
	}
}

func registerLinuxTray(ctx context.Context, conn *dbus.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	call := conn.Object(statusNotifierWatcher, "/StatusNotifierWatcher").CallWithContext(
		ctx,
		statusNotifierWatcher+".RegisterStatusNotifierItem",
		0,
		statusNotifierPath,
	)
	if call.Err != nil {
		return fmt.Errorf("desktop system tray is unavailable: %w", call.Err)
	}
	return nil
}

func (c *linuxController) show() {
	c.mu.Lock()
	available := c.active && !c.closing
	action := c.actions.Show
	c.mu.Unlock()
	if available && action != nil {
		action()
	}
}

func (c *linuxController) hide() {
	c.mu.Lock()
	available := c.active && !c.closing
	action := c.actions.Hide
	c.mu.Unlock()
	if available && action != nil {
		action()
	}
}

func (c *linuxController) requestQuit() {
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

func (c *linuxController) Close() {
	c.mu.Lock()
	c.closing = true
	c.active = false
	stop := c.stop
	c.stop = nil
	conn := c.conn
	c.conn = nil
	c.props = nil
	c.applied = false
	c.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	if conn != nil {
		_ = conn.Close()
	}
}

func (c *linuxController) ShouldHideOnClose() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active && !c.closing
}

// SetUnread mirrors the unread mail count onto the StatusNotifierItem. Hosts
// that understand attention state switch to the badged attention icon; hosts
// that ignore it still see the badged IconPixmap and the updated tooltip.
func (c *linuxController) SetUnread(count int) {
	if count < 0 {
		count = 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unread = count
	c.applyReminderLocked()
}

func (c *linuxController) applyReminderLocked() {
	if !c.active || c.closing || c.conn == nil || c.props == nil {
		return
	}
	if c.applied && c.appliedUnread == c.unread {
		return
	}
	state := linuxReminderState(c.wording(), c.unread, c.base, c.attn, c.overlay)
	c.props.SetMust(statusNotifierItem, "Status", state.status)
	c.props.SetMust(statusNotifierItem, "IconPixmap", state.icons)
	c.props.SetMust(statusNotifierItem, "AttentionIconPixmap", state.attentionIcons)
	c.props.SetMust(statusNotifierItem, "OverlayIconPixmap", state.overlayIcons)
	c.props.SetMust(statusNotifierItem, "ToolTip", state.tooltip)
	_ = c.conn.Emit(statusNotifierPath, statusNotifierItem+".NewIcon")
	_ = c.conn.Emit(statusNotifierPath, statusNotifierItem+".NewAttentionIcon")
	_ = c.conn.Emit(statusNotifierPath, statusNotifierItem+".NewOverlayIcon")
	_ = c.conn.Emit(statusNotifierPath, statusNotifierItem+".NewStatus", state.status)
	_ = c.conn.Emit(statusNotifierPath, statusNotifierItem+".NewToolTip")
	c.applied = true
	c.appliedUnread = c.unread
}

type linuxNotifier struct {
	controller *linuxController
}

func (n *linuxNotifier) Activate(int32, int32) *dbus.Error {
	go n.controller.show()
	return nil
}

func (n *linuxNotifier) SecondaryActivate(int32, int32) *dbus.Error {
	go n.controller.show()
	return nil
}

func (*linuxNotifier) ContextMenu(int32, int32) *dbus.Error {
	return nil
}

func (*linuxNotifier) Scroll(int32, string) *dbus.Error {
	return nil
}

type linuxIconPixmap struct {
	Width  int32
	Height int32
	Data   []byte
}

type linuxTooltip struct {
	IconName    string
	IconPixmap  []linuxIconPixmap
	Title       string
	Description string
}

func linuxPixmap(data []byte) (linuxIconPixmap, error) {
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return linuxIconPixmap{}, err
	}
	return linuxPixmapFromImage(decoded)
}

// linuxAttentionPixmap returns the icon used while new mail needs attention:
// the regular tray icon with the shared unread badge painted on top.
func linuxAttentionPixmap(data []byte) (linuxIconPixmap, error) {
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return linuxIconPixmap{}, err
	}
	bounds := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), decoded, bounds.Min, draw.Src)
	drawUnreadBadge(rgba)
	return linuxPixmapFromImage(rgba)
}

// linuxOverlayPixmap returns a transparent pixmap that only carries the unread
// badge. Hosts that render StatusNotifierItem overlay icons (for example KDE
// Plasma) draw it on top of the regular icon.
func linuxOverlayPixmap(data []byte) (linuxIconPixmap, error) {
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return linuxIconPixmap{}, err
	}
	bounds := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	drawUnreadBadge(rgba)
	return linuxPixmapFromImage(rgba)
}

func linuxPixmapFromImage(decoded image.Image) (linuxIconPixmap, error) {
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || width > 64 || height > 64 {
		return linuxIconPixmap{}, errors.New("tray icon must be no larger than 64 pixels")
	}
	rgba := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(rgba, rgba.Bounds(), decoded, bounds.Min, draw.Src)
	pixels := make([]byte, 0, width*height*4)
	for offset := 0; offset < len(rgba.Pix); offset += 4 {
		red, green, blue, alpha := rgba.Pix[offset], rgba.Pix[offset+1], rgba.Pix[offset+2], rgba.Pix[offset+3]
		pixels = append(pixels, alpha, red, green, blue)
	}
	return linuxIconPixmap{Width: int32(width), Height: int32(height), Data: pixels}, nil
}

type linuxReminder struct {
	status         string
	icons          []linuxIconPixmap
	attentionIcons []linuxIconPixmap
	overlayIcons   []linuxIconPixmap
	tooltip        linuxTooltip
}

// linuxReminderState maps an unread count to the StatusNotifierItem fields.
// Desktop hosts differ in which fields they render: KDE Plasma honours Status,
// the attention icon and overlay icons; GNOME's AppIndicator extension and the
// Xfce/Cinnamon status notifier plugins mostly follow Status plus the icon
// pixmaps; simpler hosts only repaint IconPixmap. The state therefore updates
// every field at once and carries the numeric count in the tooltip.
func linuxReminderState(text shelltext.Text, unread int, base, attention, overlay linuxIconPixmap) linuxReminder {
	state := linuxReminder{
		status:         "Active",
		icons:          []linuxIconPixmap{base},
		attentionIcons: []linuxIconPixmap{},
		overlayIcons:   []linuxIconPixmap{},
		tooltip: linuxTooltip{
			IconPixmap:  []linuxIconPixmap{base},
			Title:       "OpenMailX",
			Description: text.Description,
		},
	}
	if unread > 0 {
		state.status = "NeedsAttention"
		state.icons = []linuxIconPixmap{attention}
		state.attentionIcons = []linuxIconPixmap{attention}
		state.overlayIcons = []linuxIconPixmap{overlay}
		state.tooltip = linuxTooltip{
			IconPixmap:  state.icons,
			Title:       "OpenMailX",
			Description: text.UnreadSummary(unread),
		}
	}
	return state
}

func notifierProperties(text shelltext.Text, pixmap, attention, overlay linuxIconPixmap) map[string]map[string]*prop.Prop {
	readOnly := func(value interface{}) *prop.Prop {
		return &prop.Prop{Value: value, Emit: prop.EmitConst}
	}
	// changed marks properties that SetUnread rewrites; EmitTrue makes
	// org.freedesktop.DBus.Properties.PropertiesChanged carry the new value.
	changed := func(value interface{}) *prop.Prop {
		return &prop.Prop{Value: value, Emit: prop.EmitTrue}
	}
	initial := linuxReminderState(text, 0, pixmap, attention, overlay)
	return map[string]map[string]*prop.Prop{
		statusNotifierItem: {
			"Category":            readOnly("ApplicationStatus"),
			"Id":                  readOnly("openmailx"),
			"Title":               readOnly("OpenMailX"),
			"Status":              changed(initial.status),
			"WindowId":            readOnly(int32(0)),
			"IconThemePath":       readOnly(""),
			"Menu":                readOnly(dbusMenuPath),
			"ItemIsMenu":          readOnly(false),
			"IconName":            readOnly(""),
			"IconPixmap":          changed(initial.icons),
			"OverlayIconName":     readOnly(""),
			"OverlayIconPixmap":   changed(initial.overlayIcons),
			"AttentionIconName":   readOnly(""),
			"AttentionIconPixmap": changed(initial.attentionIcons),
			"AttentionMovieName":  readOnly(""),
			"ToolTip":             changed(initial.tooltip),
		},
	}
}

type linuxMenu struct {
	controller *linuxController
}

type linuxMenuLayout struct {
	ID         int32
	Properties map[string]dbus.Variant
	Children   []dbus.Variant
}

type linuxMenuPropertyGroup struct {
	ID         int32
	Properties map[string]dbus.Variant
}

type linuxMenuEvent struct {
	ID        int32
	Event     string
	Data      dbus.Variant
	Timestamp uint32
}

// wording returns the localized tray wording; a menu without a controller
// keeps the original English labels.
func (m *linuxMenu) wording() shelltext.Text {
	if m == nil || m.controller == nil {
		return shelltext.For(shelltext.English)
	}
	return m.controller.wording()
}

func (m *linuxMenu) GetLayout(parentID, _ int32, _ []string) (uint32, linuxMenuLayout, *dbus.Error) {
	text := m.wording()
	if parentID != 0 {
		return 1, linuxMenuLayout{ID: parentID, Properties: linuxMenuProperties(text, parentID)}, nil
	}
	children := make([]dbus.Variant, 0, 4)
	for _, id := range []int32{1, 2, 3, 4} {
		children = append(children, dbus.MakeVariant(linuxMenuLayout{
			ID:         id,
			Properties: linuxMenuProperties(text, id),
		}))
	}
	return 1, linuxMenuLayout{
		ID:         0,
		Properties: map[string]dbus.Variant{},
		Children:   children,
	}, nil
}

func linuxMenuProperties(text shelltext.Text, id int32) map[string]dbus.Variant {
	switch id {
	case 1:
		return map[string]dbus.Variant{
			"label":   dbus.MakeVariant(text.ShowWindow),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		}
	case 2:
		return map[string]dbus.Variant{
			"label":   dbus.MakeVariant(text.HideToTray),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		}
	case 3:
		return map[string]dbus.Variant{
			"type":    dbus.MakeVariant("separator"),
			"enabled": dbus.MakeVariant(false),
			"visible": dbus.MakeVariant(true),
		}
	case 4:
		return map[string]dbus.Variant{
			"label":   dbus.MakeVariant(text.Quit),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		}
	default:
		return map[string]dbus.Variant{}
	}
}

func (m *linuxMenu) GetGroupProperties(ids []int32, _ []string) ([]linuxMenuPropertyGroup, *dbus.Error) {
	if len(ids) == 0 {
		ids = []int32{0, 1, 2, 3, 4}
	}
	text := m.wording()
	groups := make([]linuxMenuPropertyGroup, 0, len(ids))
	for _, id := range ids {
		groups = append(groups, linuxMenuPropertyGroup{ID: id, Properties: linuxMenuProperties(text, id)})
	}
	return groups, nil
}

func (m *linuxMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	return linuxMenuProperties(m.wording(), id)[name], nil
}

func (m *linuxMenu) Event(id int32, event string, _ dbus.Variant, _ uint32) *dbus.Error {
	m.handleEvent(id, event)
	return nil
}

func (m *linuxMenu) EventGroup(events []linuxMenuEvent) ([]int32, *dbus.Error) {
	for _, event := range events {
		m.handleEvent(event.ID, event.Event)
	}
	return nil, nil
}

func (m *linuxMenu) handleEvent(id int32, event string) {
	if event != "clicked" {
		return
	}
	switch id {
	case 1:
		go m.controller.show()
	case 2:
		go m.controller.hide()
	case 4:
		go m.controller.requestQuit()
	}
}

func (*linuxMenu) AboutToShow(int32) (bool, *dbus.Error) {
	return false, nil
}

func (*linuxMenu) AboutToShowGroup([]int32) ([]int32, []int32, *dbus.Error) {
	return nil, nil, nil
}

func exportLinuxTrayIntrospection(conn *dbus.Conn, itemProps *prop.Properties) error {
	itemMethods := []introspect.Method{
		dbusMethod("ContextMenu", []introspect.Arg{inArg("x", "i"), inArg("y", "i")}, nil),
		dbusMethod("Activate", []introspect.Arg{inArg("x", "i"), inArg("y", "i")}, nil),
		dbusMethod("SecondaryActivate", []introspect.Arg{inArg("x", "i"), inArg("y", "i")}, nil),
		dbusMethod("Scroll", []introspect.Arg{inArg("delta", "i"), inArg("orientation", "s")}, nil),
	}
	menuMethods := []introspect.Method{
		dbusMethod("GetLayout", []introspect.Arg{inArg("parentId", "i"), inArg("recursionDepth", "i"), inArg("propertyNames", "as")}, []introspect.Arg{outArg("revision", "u"), outArg("layout", "(ia{sv}av)")}),
		dbusMethod("GetGroupProperties", []introspect.Arg{inArg("ids", "ai"), inArg("propertyNames", "as")}, []introspect.Arg{outArg("properties", "a(ia{sv})")}),
		dbusMethod("GetProperty", []introspect.Arg{inArg("id", "i"), inArg("name", "s")}, []introspect.Arg{outArg("value", "v")}),
		dbusMethod("Event", []introspect.Arg{inArg("id", "i"), inArg("eventId", "s"), inArg("data", "v"), inArg("timestamp", "u")}, nil),
		dbusMethod("EventGroup", []introspect.Arg{inArg("events", "a(isvu)")}, []introspect.Arg{outArg("idErrors", "ai")}),
		dbusMethod("AboutToShow", []introspect.Arg{inArg("id", "i")}, []introspect.Arg{outArg("needUpdate", "b")}),
		dbusMethod("AboutToShowGroup", []introspect.Arg{inArg("ids", "ai")}, []introspect.Arg{outArg("updatesNeeded", "ai"), outArg("idErrors", "ai")}),
	}
	itemNode := introspect.Node{
		Name: string(statusNotifierPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{Name: statusNotifierItem, Methods: itemMethods, Properties: itemProps.Introspection(statusNotifierItem)},
		},
	}
	if err := conn.Export(introspect.NewIntrospectable(&itemNode), statusNotifierPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		return fmt.Errorf("export StatusNotifierItem introspection: %w", err)
	}
	menuNode := introspect.Node{
		Name: string(dbusMenuPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{
				Name:    dbusMenuInterface,
				Methods: menuMethods,
				Properties: []introspect.Property{
					{Name: "Version", Type: "u", Access: "read"},
					{Name: "TextDirection", Type: "s", Access: "read"},
					{Name: "Status", Type: "s", Access: "read"},
					{Name: "IconThemePath", Type: "as", Access: "read"},
				},
			},
		},
	}
	if err := conn.Export(introspect.NewIntrospectable(&menuNode), dbusMenuPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		return fmt.Errorf("export tray menu introspection: %w", err)
	}
	return nil
}

func dbusMethod(name string, inputs, outputs []introspect.Arg) introspect.Method {
	args := make([]introspect.Arg, 0, len(inputs)+len(outputs))
	args = append(args, inputs...)
	args = append(args, outputs...)
	return introspect.Method{Name: name, Args: args}
}

func inArg(name, signature string) introspect.Arg {
	return introspect.Arg{Name: name, Type: signature, Direction: "in"}
}

func outArg(name, signature string) introspect.Arg {
	return introspect.Arg{Name: name, Type: signature, Direction: "out"}
}
