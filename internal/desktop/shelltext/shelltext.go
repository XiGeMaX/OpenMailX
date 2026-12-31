// Package shelltext owns the user-visible wording of the native desktop shell:
// the macOS menu bar item and the Windows and Linux notification-area trays.
//
// The shell is drawn by the host (Cocoa, Win32, StatusNotifierItem) outside the
// Vue interface, so it cannot read the web locale bundles. It resolves its
// language from the host instead, and every adapter renders the same shared
// Text so the wording cannot drift between platforms.
package shelltext

import (
	"fmt"
	"strings"
)

// Locale names one desktop-shell language. Values reuse the BCP 47 tags of the
// web interface so both surfaces describe the same language.
type Locale string

const (
	English            Locale = "en-US"
	SimplifiedChinese  Locale = "zh-CN"
	TraditionalChinese Locale = "zh-TW"
)

const appName = "OpenMailX"

// Text is the complete wording of one desktop-shell language.
type Text struct {
	// ShowWindow brings the hidden window back from the menu bar or tray.
	ShowWindow     string
	ShowWindowHint string
	// HideWindow hides the macOS window while the menu bar item stays available.
	HideWindow     string
	HideWindowHint string
	// HideToTray hides the window to the Windows or Linux notification area.
	HideToTray     string
	HideToTrayHint string
	// Quit ends the desktop process completely.
	Quit     string
	QuitHint string
	// UnreadOne and UnreadMany describe the unread count in tray tooltips.
	// UnreadMany carries exactly one %d verb for counts above one.
	UnreadOne  string
	UnreadMany string
	// Description is the idle tray tooltip line.
	Description string
}

// UnreadSummary describes an unread count in the wording shared by every tray
// tooltip and menu bar hint. Zero and negative counts have no summary.
func (t Text) UnreadSummary(unread int) string {
	switch {
	case unread <= 0:
		return ""
	case unread == 1:
		return t.UnreadOne
	default:
		return fmt.Sprintf(t.UnreadMany, unread)
	}
}

// UnreadTooltip is the full hover text of the tray icon or menu bar item.
func (t Text) UnreadTooltip(unread int) string {
	if summary := t.UnreadSummary(unread); summary != "" {
		return appName + " — " + summary
	}
	return appName
}

var texts = map[Locale]Text{
	English: {
		ShowWindow:     "Show OpenMailX",
		ShowWindowHint: "Show the OpenMailX window",
		HideWindow:     "Hide OpenMailX",
		HideWindowHint: "Hide the OpenMailX window",
		HideToTray:     "Hide to tray",
		HideToTrayHint: "Keep OpenMailX running in the system tray",
		Quit:           "Quit OpenMailX",
		QuitHint:       "Quit OpenMailX completely",
		UnreadOne:      "1 unread message",
		UnreadMany:     "%d unread messages",
		Description:    "Local-first encrypted mail workspace",
	},
	SimplifiedChinese: {
		ShowWindow:     "显示 OpenMailX",
		ShowWindowHint: "显示 OpenMailX 窗口",
		HideWindow:     "隐藏 OpenMailX",
		HideWindowHint: "隐藏 OpenMailX 窗口",
		HideToTray:     "隐藏到托盘",
		HideToTrayHint: "隐藏窗口并继续在系统托盘运行 OpenMailX",
		Quit:           "退出 OpenMailX",
		QuitHint:       "彻底退出 OpenMailX",
		UnreadOne:      "1 封未读邮件",
		UnreadMany:     "%d 封未读邮件",
		Description:    "本地优先的加密邮件工作区",
	},
	TraditionalChinese: {
		ShowWindow:     "顯示 OpenMailX",
		ShowWindowHint: "顯示 OpenMailX 視窗",
		HideWindow:     "隱藏 OpenMailX",
		HideWindowHint: "隱藏 OpenMailX 視窗",
		HideToTray:     "隱藏到系統匣",
		HideToTrayHint: "隱藏視窗並繼續在系統匣執行 OpenMailX",
		Quit:           "結束 OpenMailX",
		QuitHint:       "徹底結束 OpenMailX",
		UnreadOne:      "1 封未讀郵件",
		UnreadMany:     "%d 封未讀郵件",
		Description:    "本機優先的加密郵件工作區",
	},
}

// For returns the wording of a desktop-shell locale. Unknown locales fall back
// to English, the same fallback the web interface uses.
func For(locale Locale) Text {
	if text, ok := texts[locale]; ok {
		return text
	}
	return texts[English]
}

// Resolve normalises a host language tag to a desktop-shell locale. Host tags
// arrive in several shapes: macOS reports "zh-Hans-CN", POSIX environments
// report "zh_CN.UTF-8", Windows reports "zh-CN". Anything that is not Chinese
// or English falls back to English.
func Resolve(tag string) Locale {
	normalized := strings.ToLower(strings.TrimSpace(tag))
	if index := strings.IndexAny(normalized, ".@"); index >= 0 {
		normalized = normalized[:index]
	}
	normalized = strings.ReplaceAll(normalized, "_", "-")
	parts := strings.FieldsFunc(normalized, func(r rune) bool { return r == '-' })
	if len(parts) == 0 {
		return English
	}
	switch parts[0] {
	case "zh":
		for _, part := range parts[1:] {
			switch part {
			case "hant", "tw", "hk", "mo":
				return TraditionalChinese
			}
		}
		return SimplifiedChinese
	case "en":
		return English
	default:
		return English
	}
}
