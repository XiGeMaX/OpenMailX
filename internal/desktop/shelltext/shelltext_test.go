package shelltext

import (
	"strings"
	"testing"
)

func TestResolveNormalisesHostLanguageTags(t *testing.T) {
	tests := []struct {
		tag  string
		want Locale
	}{
		{tag: "zh-Hans-CN", want: SimplifiedChinese},
		{tag: "zh-Hans", want: SimplifiedChinese},
		{tag: "zh_CN.UTF-8", want: SimplifiedChinese},
		{tag: "zh-CN", want: SimplifiedChinese},
		{tag: "zh", want: SimplifiedChinese},
		{tag: "zh-Hant-TW", want: TraditionalChinese},
		{tag: "zh_TW.UTF-8", want: TraditionalChinese},
		{tag: "zh-HK", want: TraditionalChinese},
		{tag: "en-US", want: English},
		{tag: "en_GB.UTF-8", want: English},
		{tag: "de-DE", want: English},
		{tag: "C.UTF-8", want: English},
		{tag: "", want: English},
		{tag: "   ", want: English},
	}
	for _, test := range tests {
		if got := Resolve(test.tag); got != test.want {
			t.Fatalf("Resolve(%q) = %q, want %q", test.tag, got, test.want)
		}
	}
}

func TestForReturnsChineseWording(t *testing.T) {
	text := For(SimplifiedChinese)
	if text.ShowWindow != "显示 OpenMailX" || text.HideWindow != "隐藏 OpenMailX" || text.Quit != "退出 OpenMailX" {
		t.Fatalf("simplified Chinese menu wording = %+v", text)
	}
	if text.HideToTray != "隐藏到托盘" {
		t.Fatalf("simplified Chinese tray wording = %q", text.HideToTray)
	}
	if got := text.UnreadSummary(1); got != "1 封未读邮件" {
		t.Fatalf("UnreadSummary(1) = %q", got)
	}
	if got := text.UnreadSummary(3); got != "3 封未读邮件" {
		t.Fatalf("UnreadSummary(3) = %q", got)
	}
	if got := text.UnreadTooltip(3); got != "OpenMailX — 3 封未读邮件" {
		t.Fatalf("UnreadTooltip(3) = %q", got)
	}
	if got := text.UnreadTooltip(0); got != "OpenMailX" {
		t.Fatalf("UnreadTooltip(0) = %q", got)
	}
}

func TestTraditionalChineseWordingDiffersFromSimplified(t *testing.T) {
	simplified := For(SimplifiedChinese)
	traditional := For(TraditionalChinese)
	if traditional.ShowWindow == simplified.ShowWindow || traditional.Quit == simplified.Quit {
		t.Fatalf("traditional Chinese wording reused the simplified text: %+v", traditional)
	}
	if !strings.Contains(traditional.UnreadMany, "%d") {
		t.Fatalf("UnreadMany = %q, want a %%d verb", traditional.UnreadMany)
	}
}

func TestForFallsBackToEnglishForUnknownLocales(t *testing.T) {
	english := For(English)
	if got := For(Locale("de-DE")); got != english {
		t.Fatalf("For(de-DE) = %+v, want the English fallback", got)
	}
	if english.ShowWindow != "Show OpenMailX" || english.Quit != "Quit OpenMailX" {
		t.Fatalf("English menu wording = %+v", english)
	}
	if got := english.UnreadTooltip(2); got != "OpenMailX — 2 unread messages" {
		t.Fatalf("UnreadTooltip(2) = %q", got)
	}
}

func TestEveryLocaleTextIsComplete(t *testing.T) {
	for locale, text := range texts {
		fields := map[string]string{
			"ShowWindow":     text.ShowWindow,
			"ShowWindowHint": text.ShowWindowHint,
			"HideWindow":     text.HideWindow,
			"HideWindowHint": text.HideWindowHint,
			"HideToTray":     text.HideToTray,
			"HideToTrayHint": text.HideToTrayHint,
			"Quit":           text.Quit,
			"QuitHint":       text.QuitHint,
			"UnreadOne":      text.UnreadOne,
			"UnreadMany":     text.UnreadMany,
			"Description":    text.Description,
		}
		for name, value := range fields {
			if strings.TrimSpace(value) == "" {
				t.Fatalf("%s.%s is empty", locale, name)
			}
		}
		if !strings.Contains(text.UnreadMany, "%d") {
			t.Fatalf("%s.UnreadMany = %q, want a %%d verb", locale, text.UnreadMany)
		}
		if !strings.Contains(text.ShowWindow, appName) || !strings.Contains(text.Quit, appName) {
			t.Fatalf("%s menu wording lost the product name: %+v", locale, text)
		}
		if got := text.UnreadSummary(0); got != "" {
			t.Fatalf("%s.UnreadSummary(0) = %q, want no summary", locale, got)
		}
	}
}
