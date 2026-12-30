package menubar

import (
	"strings"
	"testing"
)

func TestValidateActionsRejectsMissingCallbacks(t *testing.T) {
	noop := func() {}
	tests := []struct {
		name    string
		actions Actions
		want    string
	}{
		{
			name:    "missing show",
			actions: Actions{Hide: noop, Quit: noop},
			want:    "show action",
		},
		{
			name:    "missing hide",
			actions: Actions{Show: noop, Quit: noop},
			want:    "hide action",
		},
		{
			name:    "missing quit",
			actions: Actions{Show: noop, Hide: noop},
			want:    "quit action",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateActions(test.actions)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validateActions() error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestValidateActionsAcceptsCompleteCallbacks(t *testing.T) {
	noop := func() {}
	err := validateActions(Actions{Show: noop, Hide: noop, Quit: noop})
	if err != nil {
		t.Fatalf("validateActions() error = %v", err)
	}
}

func TestSetUnreadIsSafeWithoutAnInstalledItem(t *testing.T) {
	SetUnread(3)
	SetUnread(1)
	SetUnread(0)
	SetUnread(-2)
}
