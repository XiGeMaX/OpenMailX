package mailclient

import (
	"bytes"
	"testing"

	"github.com/emersion/go-imap"
)

func TestIMAPIdentificationCommand(t *testing.T) {
	var wire bytes.Buffer
	if err := imapClientIDCommand().WriteTo(imap.NewWriter(&wire)); err != nil {
		t.Fatalf("write IMAP ID command: %v", err)
	}
	want := "* ID (\"name\" \"OpenMailX\" \"version\" \"0.2.0\" \"vendor\" \"OpenMailX\")\r\n"
	if wire.String() != want {
		t.Fatalf("IMAP ID command = %q, want %q", wire.String(), want)
	}
}
