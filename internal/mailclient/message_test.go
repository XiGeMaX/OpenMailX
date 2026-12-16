package mailclient

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestBuildAndParseMessageWithAttachment(t *testing.T) {
	date := time.Date(2026, time.December, 16, 8, 0, 0, 0, time.UTC)
	attachment := []byte("quarterly report bytes")
	raw, err := BuildMessage(OutgoingMessage{
		From:       Address{Name: "Aster Studio", Address: "hello@example.test"},
		To:         []Address{{Name: "Maya Lin", Address: "maya@example.test"}},
		Cc:         []Address{{Name: "Ops", Address: "ops@example.test"}},
		Subject:    "十二月计划 / Q4",
		Body:       "第一段\n\n第二段",
		MessageID:  "send_123@example.test",
		InReplyTo:  "parent@example.test",
		References: []string{"root@example.test", "parent@example.test"},
		Date:       date,
		Attachments: []RawAttachment{{
			Filename: "../报告.pdf", MimeType: "application/pdf", Content: attachment,
		}},
	})
	if err != nil {
		t.Fatalf("build message: %v", err)
	}
	parsed, err := ParseMessage(raw, time.Time{})
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	if parsed.MessageID != "send_123@example.test" || parsed.InReplyTo != "parent@example.test" {
		t.Fatalf("message identity = (%q, %q)", parsed.MessageID, parsed.InReplyTo)
	}
	if len(parsed.References) != 2 || parsed.References[0] != "root@example.test" {
		t.Fatalf("references = %#v", parsed.References)
	}
	if parsed.Subject != "十二月计划 / Q4" || parsed.Body != "第一段\n\n第二段" {
		t.Fatalf("decoded content = (%q, %q)", parsed.Subject, parsed.Body)
	}
	if parsed.From.Address != "hello@example.test" || len(parsed.To) != 1 || len(parsed.Cc) != 1 {
		t.Fatalf("decoded addresses = %+v %+v %+v", parsed.From, parsed.To, parsed.Cc)
	}
	if len(parsed.Attachments) != 1 || parsed.Attachments[0].Filename != "报告.pdf" || !bytes.Equal(parsed.Attachments[0].Content, attachment) {
		t.Fatalf("decoded attachment = %+v", parsed.Attachments)
	}
}

func TestParseMessageFallsBackFromHTML(t *testing.T) {
	raw := strings.Join([]string{
		"From: Sender <sender@example.test>",
		"To: Receiver <receiver@example.test>",
		"Subject: HTML only",
		"Date: Wed, 16 Dec 2026 08:00:00 +0000",
		"Message-ID: <html@example.test>",
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=utf-8",
		"",
		"<p>Hello <strong>Maya</strong></p><p>Second line</p>",
	}, "\r\n")
	parsed, err := ParseMessage([]byte(raw), time.Time{})
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	if parsed.Body != "Hello Maya\n\nSecond line" {
		t.Fatalf("body = %q", parsed.Body)
	}
}

func TestSafeFilenameRemovesTraversalAndControlCharacters(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "windows traversal", raw: `..\secret/report.pdf`, want: "report.pdf"},
		{name: "control characters", raw: "report\x00\n.pdf", want: "report.pdf"},
		{name: "empty", raw: "..", want: "attachment"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := SafeFilename(test.raw); got != test.want {
				t.Fatalf("SafeFilename(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}
