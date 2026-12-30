package tray

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestUnreadTooltipWording(t *testing.T) {
	tests := []struct {
		unread int
		want   string
	}{
		{unread: -2, want: "OpenMailX"},
		{unread: 0, want: "OpenMailX"},
		{unread: 1, want: "OpenMailX — 1 unread message"},
		{unread: 5, want: "OpenMailX — 5 unread messages"},
	}
	for _, test := range tests {
		if got := unreadTooltip(test.unread); got != test.want {
			t.Fatalf("unreadTooltip(%d) = %q, want %q", test.unread, got, test.want)
		}
	}
}

func TestDrawUnreadBadgePaintsTopRightCorner(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	drawUnreadBadge(img)

	// The dot centre sits in the top-right quadrant and is painted red.
	dot := img.RGBAAt(24, 7)
	if dot.R < 200 || dot.G > 120 || dot.B > 120 || dot.A != 0xFF {
		t.Fatalf("badge dot pixel = %+v, want opaque red", dot)
	}
	// The bottom-left corner of the icon must stay untouched.
	if corner := img.RGBAAt(1, 30); corner.A != 0 {
		t.Fatalf("badge leaked into the untouched corner: %+v", corner)
	}
}

func TestBadgedICOBadgesEveryPNGEntry(t *testing.T) {
	icon := testICO(t)
	badged, err := badgedICO(icon)
	if err != nil {
		t.Fatalf("badgedICO() error = %v", err)
	}
	if len(badged) <= len(icon) {
		t.Fatalf("badged icon length %d, want larger than the %d byte source", len(badged), len(icon))
	}
	frames, err := decodeICO(badged)
	if err != nil {
		t.Fatalf("decodeICO() error = %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("badged icon frames = %d, want 2", len(frames))
	}
	for index, frame := range frames {
		decoded, decodeErr := png.Decode(bytes.NewReader(frame.data))
		if decodeErr != nil {
			t.Fatalf("decode frame %d: %v", index, decodeErr)
		}
		if !hasRedPixel(decoded) {
			t.Fatalf("frame %d has no unread badge", index)
		}
	}
	// The source icon is preserved as the source of truth.
	original, err := decodeICO(icon)
	if err != nil {
		t.Fatalf("decode source icon: %v", err)
	}
	if bytes.Equal(original[0].data, frames[0].data) {
		t.Fatal("badged icon frame was not redrawn")
	}
}

func TestBadgedICORejectsNonIcons(t *testing.T) {
	if _, err := badgedICO([]byte("not an icon")); err == nil {
		t.Fatal("badgedICO() accepted invalid icon data")
	}
}

func testICO(t *testing.T) []byte {
	t.Helper()
	frames := make([]icoFrame, 0, 2)
	for _, size := range []int{16, 32} {
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, img); err != nil {
			t.Fatalf("encode frame %d: %v", size, err)
		}
		frames = append(frames, icoFrame{
			width: size, height: size, planes: 1, bitCount: 32, data: encoded.Bytes(),
		})
	}
	return encodeICO(frames)
}

func hasRedPixel(img image.Image) bool {
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			red, green, blue, alpha := img.At(x, y).RGBA()
			if alpha > 0 && red > green && red > blue {
				return true
			}
		}
	}
	return false
}
