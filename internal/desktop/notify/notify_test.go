package notify

import (
	"errors"
	"testing"
)

func TestNotificationNormalizeTrimsAndValidates(t *testing.T) {
	normalized, err := Notification{
		ID:       "  mail:msg_1 ",
		Title:    " New mail from Maya ",
		Subtitle: " Studio inbox ",
		Body:     " Subject\nPreview ",
	}.normalize()
	if err != nil {
		t.Fatalf("normalize() error = %v", err)
	}
	if normalized.ID != "mail:msg_1" || normalized.Title != "New mail from Maya" ||
		normalized.Subtitle != "Studio inbox" || normalized.Body != "Subject\nPreview" {
		t.Fatalf("normalize() = %+v", normalized)
	}

	for _, invalid := range []Notification{
		{ID: "   ", Title: "New mail"},
		{ID: "mail:msg_1", Title: "   "},
	} {
		if _, err := invalid.normalize(); !errors.Is(err, errInvalidNotification) {
			t.Fatalf("normalize(%+v) error = %v, want errInvalidNotification", invalid, err)
		}
	}
}

func TestNotificationErrorValuesAreDistinct(t *testing.T) {
	for _, pair := range [][2]error{
		{ErrUnsupported, ErrUnavailable},
		{ErrUnsupported, ErrClosed},
		{ErrUnavailable, ErrClosed},
	} {
		if errors.Is(pair[0], pair[1]) || errors.Is(pair[1], pair[0]) {
			t.Fatalf("error values %v and %v must stay distinguishable", pair[0], pair[1])
		}
	}
}
