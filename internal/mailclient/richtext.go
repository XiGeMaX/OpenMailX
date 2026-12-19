package mailclient

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

const maxRichTextBytes = 2 << 20

var richTextTags = map[string]bool{
	"a": true, "b": true, "blockquote": true, "br": true, "code": true,
	"div": true, "em": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "hr": true, "i": true, "img": true, "li": true,
	"ol": true, "p": true, "pre": true, "s": true, "strong": true, "u": true,
	"ul": true,
}

var richTextVoidTags = map[string]bool{"br": true, "hr": true, "img": true}

var richTextBlockedContent = map[string]bool{
	"applet": true, "audio": true, "canvas": true, "embed": true, "form": true,
	"iframe": true, "math": true, "noscript": true, "object": true, "script": true,
	"select": true, "style": true, "svg": true, "template": true, "textarea": true,
	"video": true,
}

// SanitizeHTML keeps only formatting produced by OpenMailX's composer and a
// small set of inert, semantic tags. Links are limited to explicit schemes so
// received HTML cannot execute script or smuggle active content into the app.
func SanitizeHTML(markup string) string {
	return sanitizeHTML(markup, false)
}

// SanitizeReceivedHTML keeps passive remote image references so the reader can
// apply the user's content policy without trusting scripts, styles, or frames.
func SanitizeReceivedHTML(markup string) string {
	return sanitizeHTML(markup, true)
}

func sanitizeHTML(markup string, allowRemoteImages bool) string {
	tokenizer := html.NewTokenizer(strings.NewReader(markup))
	var output strings.Builder
	var blockedTag string
	blockedDepth := 0
	for output.Len() < maxRichTextBytes {
		tokenType := tokenizer.Next()
		if tokenType == html.ErrorToken {
			break
		}
		switch tokenType {
		case html.TextToken:
			if blockedTag != "" {
				continue
			}
			output.WriteString(html.EscapeString(string(tokenizer.Text())))
		case html.StartTagToken, html.SelfClosingTagToken:
			nameBytes, hasAttributes := tokenizer.TagName()
			name := strings.ToLower(string(nameBytes))
			if blockedTag != "" {
				if name == blockedTag && tokenType == html.StartTagToken {
					blockedDepth++
				}
				continue
			}
			if richTextBlockedContent[name] {
				if tokenType == html.StartTagToken {
					blockedTag = name
					blockedDepth = 1
				}
				continue
			}
			if !richTextTags[name] {
				continue
			}
			if name == "img" && !allowRemoteImages {
				continue
			}
			var attributes string
			switch name {
			case "a":
				if hasAttributes {
					if href := safeLinkHref(tokenizer); href != "" {
						attributes = ` href="` + html.EscapeString(href) + `" rel="noopener noreferrer" target="_blank"`
					}
				}
			case "img":
				var ok bool
				attributes, ok = safeImageAttributes(tokenizer)
				if !ok {
					continue
				}
			}
			output.WriteByte('<')
			output.WriteString(name)
			output.WriteString(attributes)
			output.WriteByte('>')
		case html.EndTagToken:
			nameBytes, _ := tokenizer.TagName()
			name := strings.ToLower(string(nameBytes))
			if blockedTag != "" {
				if name == blockedTag {
					blockedDepth--
					if blockedDepth == 0 {
						blockedTag = ""
					}
				}
				continue
			}
			if richTextTags[name] && !richTextVoidTags[name] {
				output.WriteString("</")
				output.WriteString(name)
				output.WriteByte('>')
			}
		}
	}
	return strings.TrimSpace(output.String())
}

func safeImageAttributes(tokenizer *html.Tokenizer) (string, bool) {
	var source, alt, title, width, height string
	for {
		key, value, more := tokenizer.TagAttr()
		switch strings.ToLower(string(key)) {
		case "src":
			source = safeRemoteImageSource(string(value))
		case "alt":
			alt = clampRichTextAttribute(string(value), 500)
		case "title":
			title = clampRichTextAttribute(string(value), 500)
		case "width":
			width = safeImageDimension(string(value))
		case "height":
			height = safeImageDimension(string(value))
		}
		if !more {
			break
		}
	}
	if source == "" {
		return "", false
	}
	var attributes strings.Builder
	attributes.WriteString(` src="`)
	attributes.WriteString(html.EscapeString(source))
	attributes.WriteByte('"')
	for _, attribute := range []struct {
		name  string
		value string
	}{
		{"alt", alt},
		{"title", title},
		{"width", width},
		{"height", height},
	} {
		if attribute.value == "" {
			continue
		}
		attributes.WriteByte(' ')
		attributes.WriteString(attribute.name)
		attributes.WriteString(`="`)
		attributes.WriteString(html.EscapeString(attribute.value))
		attributes.WriteByte('"')
	}
	return attributes.String(), true
}

func safeRemoteImageSource(raw string) string {
	source := strings.TrimSpace(raw)
	if source == "" || len(source) > 4096 || strings.HasPrefix(source, "//") ||
		strings.ContainsAny(source, "\x00\r\n\t") {
		return ""
	}
	parsed, err := url.Parse(source)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return source
	default:
		return ""
	}
}

func clampRichTextAttribute(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return string(runes)
}

func safeImageDimension(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > 6 {
		return ""
	}
	suffix := ""
	lower := strings.ToLower(value)
	if strings.HasSuffix(lower, "%") {
		suffix = "%"
		value = value[:len(value)-1]
	} else if strings.HasSuffix(lower, "px") {
		value = value[:len(value)-2]
	}
	if value == "" {
		return ""
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return ""
		}
	}
	return value + suffix
}

func safeLinkHref(tokenizer *html.Tokenizer) string {
	for {
		key, value, more := tokenizer.TagAttr()
		if !strings.EqualFold(string(key), "href") {
			if !more {
				return ""
			}
			continue
		}
		href := strings.TrimSpace(string(value))
		if href == "" || strings.HasPrefix(href, "//") || strings.ContainsAny(href, "\x00\r\n") {
			return ""
		}
		parsed, err := url.Parse(href)
		if err != nil {
			return ""
		}
		switch strings.ToLower(parsed.Scheme) {
		case "http", "https", "mailto", "tel":
			return href
		default:
			return ""
		}
	}
}

// SanitizeRichText returns safe display HTML and a readable plain-text fallback.
func SanitizeRichText(markup string) (safeHTML, plainText string) {
	safeHTML = SanitizeHTML(markup)
	if safeHTML == "" {
		return "", ""
	}
	return safeHTML, normalizeBody(htmlToText(safeHTML))
}

func SanitizeReceivedRichText(markup string) (safeHTML, plainText string) {
	safeHTML = SanitizeReceivedHTML(markup)
	if safeHTML == "" {
		return "", ""
	}
	return safeHTML, normalizeBody(htmlToText(safeHTML))
}
