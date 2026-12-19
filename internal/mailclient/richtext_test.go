package mailclient

import (
	"strings"
	"testing"
	"time"
)

func TestSanitizeHTMLRemovesActiveContent(t *testing.T) {
	input := strings.Join([]string{
		`<p onclick="steal()">Hello <strong>Maya</strong></p>`,
		`<script>alert(1)<script>nested()</script>still()</script>`,
		`<img src="x" onerror="alert(2)">`,
		`<a href="javascript:alert(3)" onmouseover="steal()">bad</a>`,
		`<a href="https://example.test/docs" onclick="steal()">good</a>`,
		`<style>body{display:none}</style>`,
		`<iframe src="https://evil.test">frame</iframe>`,
		`<svg><script>vector()</script><text>hidden</text></svg>`,
	}, "")
	got := SanitizeHTML(input)
	for _, forbidden := range []string{
		"script", "alert(", "steal(", "onerror", "onclick", "onmouseover",
		"javascript:", "display:none", "iframe", "evil.test", "vector", "hidden",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("sanitized HTML still contains %q: %s", forbidden, got)
		}
	}
	for _, required := range []string{
		`<p>Hello <strong>Maya</strong></p>`,
		`<a>bad</a>`,
		`<a href="https://example.test/docs" rel="noopener noreferrer" target="_blank">good</a>`,
	} {
		if !strings.Contains(got, required) {
			t.Fatalf("sanitized HTML missing %q: %s", required, got)
		}
	}
}

func TestSanitizeHTMLAllowsMailLinksAndRejectsRelativeSchemes(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{`<a href="mailto:hello@example.test">mail</a>`, `<a href="mailto:hello@example.test" rel="noopener noreferrer" target="_blank">mail</a>`},
		{`<a href="tel:+15551234">call</a>`, `<a href="tel:+15551234" rel="noopener noreferrer" target="_blank">call</a>`},
		{`<a href="https://example.test/a?b=1&c=2">link</a>`, `<a href="https://example.test/a?b=1&amp;c=2" rel="noopener noreferrer" target="_blank">link</a>`},
		{`<a href="data:text/html,<script>alert(1)</script>">data</a>`, `<a>data</a>`},
		{`<a href="//evil.test">relative</a>`, `<a>relative</a>`},
	}
	for _, test := range cases {
		if got := SanitizeHTML(test.input); got != test.want {
			t.Errorf("SanitizeHTML(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestSanitizeRichTextDerivesPlainTextFallback(t *testing.T) {
	safeHTML, plain := SanitizeRichText(`<p>Hello <strong>Maya</strong></p><p>See <a href="https://example.test">docs</a></p>`)
	if !strings.Contains(safeHTML, `<strong>Maya</strong>`) || !strings.Contains(safeHTML, `href="https://example.test"`) {
		t.Fatalf("safe HTML = %q", safeHTML)
	}
	if plain != "Hello Maya\n\nSee docs" {
		t.Fatalf("plain text fallback = %q", plain)
	}
	if safe, text := SanitizeRichText("<script>alert(1)</script>"); safe != "" || text != "" {
		t.Fatalf("script-only content was not dropped: %q %q", safe, text)
	}
}

func TestBuildAndParseMessageWithRichTextAlternative(t *testing.T) {
	raw, err := BuildMessage(OutgoingMessage{
		From:    Address{Name: "Aster Studio", Address: "hello@example.test"},
		To:      []Address{{Name: "Maya Lin", Address: "maya@example.test"}},
		Subject: "Rich update",
		Body:    "Hello Maya\n\nSee docs",
		HTML:    `<p>Hello <strong>Maya</strong></p><p>See <a href="https://example.test">docs</a><script>alert(1)</script></p>`,
		Date:    time.Date(2026, time.December, 19, 8, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("build message: %v", err)
	}
	wire := string(raw)
	if !strings.Contains(wire, "multipart/alternative") || !strings.Contains(wire, "text/plain") || !strings.Contains(wire, "text/html") {
		t.Fatalf("wire message is not a plain/HTML alternative:\n%s", wire)
	}
	if strings.Contains(wire, "script") || strings.Contains(wire, "alert(1)") {
		t.Fatalf("outgoing MIME kept active content:\n%s", wire)
	}
	parsed, err := ParseMessage(raw, time.Time{})
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	if parsed.Body != "Hello Maya\n\nSee docs" {
		t.Fatalf("plain body = %q", parsed.Body)
	}
	if !strings.Contains(parsed.HTML, "<strong>Maya</strong>") || strings.Contains(parsed.HTML, "script") {
		t.Fatalf("parsed HTML = %q", parsed.HTML)
	}
}
