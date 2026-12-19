package mailclient

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/emersion/go-imap"
	"github.com/openmailx/openmailx/internal/buildinfo"
)

func TestIMAPIdentificationCommand(t *testing.T) {
	var wire bytes.Buffer
	if err := imapClientIDCommand().WriteTo(imap.NewWriter(&wire)); err != nil {
		t.Fatalf("write IMAP ID command: %v", err)
	}
	want := fmt.Sprintf("* ID (\"name\" \"OpenMailX\" \"version\" \"%s\" \"vendor\" \"OpenMailX\")\r\n", buildinfo.Version)
	if wire.String() != want {
		t.Fatalf("IMAP ID command = %q, want %q", wire.String(), want)
	}
}
