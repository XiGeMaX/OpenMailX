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
	"h5": true, "h6": true, "hr": true, "i": true, "li": true, "ol": true,
	"p": true, "pre": true, "s": true, "strong": true, "u": true, "ul": true,
}

var richTextVoidTags = map[string]bool{"br": true, "hr": true}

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
			output.WriteByte('<')
			output.WriteString(name)
			if name == "a" && hasAttributes {
				if href := safeLinkHref(tokenizer); href != "" {
					output.WriteString(` href="`)
					output.WriteString(html.EscapeString(href))
					output.WriteString(`" rel="noopener noreferrer" target="_blank"`)
				}
			}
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
