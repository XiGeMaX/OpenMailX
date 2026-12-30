package tray

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

// This file holds platform-neutral presentation helpers for the new-mail
// reminder. Platform adapters (platform_windows.go, platform_linux.go and the
// macOS menubar package) decide when these helpers apply; nothing here reads
// the host operating system.

// unreadSummary describes an unread count in the wording shared by every
// tray tooltip and notification-area hint.
func unreadSummary(unread int) string {
	switch {
	case unread <= 0:
		return ""
	case unread == 1:
		return "1 unread message"
	default:
		return fmt.Sprintf("%d unread messages", unread)
	}
}

func unreadTooltip(unread int) string {
	if summary := unreadSummary(unread); summary != "" {
		return "OpenMailX — " + summary
	}
	return "OpenMailX"
}

// drawUnreadBadge paints the new-mail dot in the top-right corner of img. The
// dot and its contrast ring scale with the icon size and are alpha composited
// so small tray icons stay legible.
func drawUnreadBadge(img *image.RGBA) {
	bounds := img.Bounds()
	side := bounds.Dx()
	if bounds.Dy() < side {
		side = bounds.Dy()
	}
	if side <= 0 {
		return
	}
	radius := float64(side) * 0.18
	ring := math.Max(1, float64(side)*0.05)
	centerX := float64(bounds.Max.X) - radius - ring
	centerY := float64(bounds.Min.Y) + radius + ring
	red := color.RGBA{R: 0xE5, G: 0x3E, B: 0x3E, A: 0xFF}
	ringColor := color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			distance := math.Hypot(float64(x)+0.5-centerX, float64(y)+0.5-centerY)
			blendBadgePixel(img, x, y, ringColor, badgeCoverage(distance, radius+ring))
			blendBadgePixel(img, x, y, red, badgeCoverage(distance, radius))
		}
	}
}

func badgeCoverage(distance, radius float64) float64 {
	value := radius + 0.5 - distance
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func blendBadgePixel(img *image.RGBA, x, y int, src color.RGBA, alpha float64) {
	if alpha <= 0 {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	dst := img.RGBAAt(x, y)
	srcAlpha := float64(src.A) / 255 * alpha
	dstAlpha := float64(dst.A) / 255
	outAlpha := srcAlpha + dstAlpha*(1-srcAlpha)
	if outAlpha <= 0 {
		return
	}
	mix := func(over, under uint8) uint8 {
		value := (float64(over)*srcAlpha + float64(under)*dstAlpha*(1-srcAlpha)) / outAlpha
		return uint8(math.Round(value))
	}
	img.SetRGBA(x, y, color.RGBA{
		R: mix(src.R, dst.R),
		G: mix(src.G, dst.G),
		B: mix(src.B, dst.B),
		A: uint8(math.Round(outAlpha * 255)),
	})
}

type icoFrame struct {
	width      int
	height     int
	colorCount uint8
	planes     uint16
	bitCount   uint16
	data       []byte
}

// badgedICO returns a copy of a Windows icon resource where the unread badge
// has been painted onto every PNG-encoded frame. Frames stored as raw bitmaps
// are preserved as-is; the desktop favicon only ships PNG frames.
func badgedICO(icon []byte) ([]byte, error) {
	frames, err := decodeICO(icon)
	if err != nil {
		return nil, err
	}
	badged := 0
	for index := range frames {
		frame := &frames[index]
		if !bytes.HasPrefix(frame.data, []byte("\x89PNG\r\n\x1a\n")) {
			continue
		}
		decoded, decodeErr := png.Decode(bytes.NewReader(frame.data))
		if decodeErr != nil {
			return nil, fmt.Errorf("decode Windows icon frame %d: %w", index, decodeErr)
		}
		rgba := image.NewRGBA(decoded.Bounds())
		draw.Draw(rgba, rgba.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
		drawUnreadBadge(rgba)
		var encoded bytes.Buffer
		if encodeErr := png.Encode(&encoded, rgba); encodeErr != nil {
			return nil, fmt.Errorf("encode Windows icon frame %d: %w", index, encodeErr)
		}
		frame.data = encoded.Bytes()
		badged++
	}
	if badged == 0 {
		return nil, errors.New("Windows icon has no PNG frames to badge")
	}
	return encodeICO(frames), nil
}

func decodeICO(icon []byte) ([]icoFrame, error) {
	if len(icon) < 6 ||
		binary.LittleEndian.Uint16(icon[0:2]) != 0 ||
		binary.LittleEndian.Uint16(icon[2:4]) != 1 {
		return nil, errors.New("not a Windows icon resource")
	}
	count := int(binary.LittleEndian.Uint16(icon[4:6]))
	directoryEnd := 6 + count*16
	if count == 0 || len(icon) < directoryEnd {
		return nil, errors.New("Windows icon directory is truncated")
	}
	frames := make([]icoFrame, 0, count)
	for index := 0; index < count; index++ {
		entry := icon[6+index*16 : 6+(index+1)*16]
		size := int(binary.LittleEndian.Uint32(entry[8:12]))
		offset := int(binary.LittleEndian.Uint32(entry[12:16]))
		if size <= 0 || offset < directoryEnd || offset+size > len(icon) {
			return nil, errors.New("Windows icon frame is out of bounds")
		}
		frames = append(frames, icoFrame{
			width:      icoDimension(entry[0]),
			height:     icoDimension(entry[1]),
			colorCount: entry[2],
			planes:     binary.LittleEndian.Uint16(entry[4:6]),
			bitCount:   binary.LittleEndian.Uint16(entry[6:8]),
			data:       append([]byte(nil), icon[offset:offset+size]...),
		})
	}
	return frames, nil
}

func encodeICO(frames []icoFrame) []byte {
	header := make([]byte, 6+len(frames)*16)
	binary.LittleEndian.PutUint16(header[2:4], 1)
	binary.LittleEndian.PutUint16(header[4:6], uint16(len(frames)))
	total := len(header)
	for index, frame := range frames {
		entry := header[6+index*16 : 6+(index+1)*16]
		entry[0] = icoDimensionByte(frame.width)
		entry[1] = icoDimensionByte(frame.height)
		entry[2] = frame.colorCount
		binary.LittleEndian.PutUint16(entry[4:6], frame.planes)
		binary.LittleEndian.PutUint16(entry[6:8], frame.bitCount)
		binary.LittleEndian.PutUint32(entry[8:12], uint32(len(frame.data)))
		binary.LittleEndian.PutUint32(entry[12:16], uint32(total))
		total += len(frame.data)
	}
	icon := make([]byte, total)
	copy(icon, header)
	offset := len(header)
	for _, frame := range frames {
		copy(icon[offset:], frame.data)
		offset += len(frame.data)
	}
	return icon
}

func icoDimension(raw byte) int {
	if raw == 0 {
		return 256
	}
	return int(raw)
}

func icoDimensionByte(size int) byte {
	if size >= 256 {
		return 0
	}
	return byte(size)
}
