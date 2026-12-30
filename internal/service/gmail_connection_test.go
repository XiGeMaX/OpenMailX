package service

import (
	"testing"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/mailclient"
)

func gmailIMAPInput(password string) IMAPConnectionInput {
	return IMAPConnectionInput{
		Name: "Gmail", Email: "person@gmail.com",
		ReceiveProtocol: "imap",
		IMAPHost:        "imap.gmail.com", IMAPPort: 993, IMAPSecurity: "tls",
		IMAPUsername: "person@gmail.com", IMAPPassword: password,
		SMTPHost: "smtp.gmail.com", SMTPPort: 465, SMTPSecurity: "tls",
		SMTPUsername: "person@gmail.com", SMTPPassword: password,
	}
}

func TestGmailIMAPConnectionAcceptsAppPassword(t *testing.T) {
	normalized, credentials, err := normalizeConnectionInput(
		gmailIMAPInput("abcd efgh ijkl mnop"), mailclient.Credentials{}, true,
	)
	if err != nil {
		t.Fatalf("normalize Gmail IMAP connection: %v", err)
	}
	if normalized.receiveProtocol != "imap" || normalized.config.IMAP.Host != "imap.gmail.com" ||
		normalized.config.IMAP.Port != 993 || normalized.config.IMAP.Security != "tls" {
		t.Fatalf("Gmail IMAP config = %+v", normalized.config.IMAP)
	}
	if credentials.IMAPPassword != "abcdefghijklmnop" || credentials.SMTPPassword != "abcdefghijklmnop" {
		t.Fatalf("Gmail app password was not normalized: %+v", credentials)
	}
}

func TestGmailIMAPConnectionRejectsNonSixteenCharacterPassword(t *testing.T) {
	_, _, err := normalizeConnectionInput(gmailIMAPInput("short-password"), mailclient.Credentials{}, true)
	appErr, ok := apperrors.As(err)
	if !ok || appErr.Code != "VALIDATION_ERROR" || appErr.Status != 422 {
		t.Fatalf("Gmail IMAP password error = %v", err)
	}
	details, ok := appErr.Details.(map[string]string)
	if !ok || details["field"] != "imapPassword" {
		t.Fatalf("Gmail IMAP password error details = %#v", appErr.Details)
	}
}

func TestGmailIMAPConnectionKeepsExistingPassword(t *testing.T) {
	existing := mailclient.Credentials{
		IMAPPassword: "abcdefghijklmnop",
		SMTPPassword: "abcdefghijklmnop",
	}
	_, credentials, err := normalizeConnectionInput(gmailIMAPInput(""), existing, false)
	if err != nil {
		t.Fatalf("normalize Gmail IMAP update: %v", err)
	}
	if credentials.IMAPPassword != "abcdefghijklmnop" || credentials.SMTPPassword != "abcdefghijklmnop" {
		t.Fatalf("Gmail IMAP update credentials = %+v", credentials)
	}
}

func TestGmailPOP3ConnectionStillAcceptsAppPassword(t *testing.T) {
	input := IMAPConnectionInput{
		Name: "Gmail", Email: "person@gmail.com",
		ReceiveProtocol: "pop3",
		POP3Host:        "pop.gmail.com", POP3Port: 995, POP3Security: "tls",
		POP3Username: "person@gmail.com", POP3Password: "abcd efgh ijkl mnop",
		SMTPHost: "smtp.gmail.com", SMTPPort: 465, SMTPSecurity: "tls",
		SMTPUsername: "person@gmail.com", SMTPPassword: "abcd efgh ijkl mnop",
	}
	normalized, credentials, err := normalizeConnectionInput(input, mailclient.Credentials{}, true)
	if err != nil {
		t.Fatalf("normalize Gmail POP3 connection: %v", err)
	}
	if normalized.receiveProtocol != "pop3" || normalized.config.POP3.Host != "pop.gmail.com" {
		t.Fatalf("Gmail POP3 config = %+v", normalized.config.POP3)
	}
	if credentials.POP3Password != "abcdefghijklmnop" || credentials.SMTPPassword != "abcdefghijklmnop" {
		t.Fatalf("Gmail POP3 app password was not normalized: %+v", credentials)
	}
}
