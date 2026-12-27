package media

import (
	"encoding/binary"
	"image"
	"image/color"
)

// Read only the EXIF orientation tag. Re-encoding discards all other metadata.
func jpegOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return 1
	}
	for pos := 2; pos+4 <= len(b) && b[pos] == 0xff; {
		marker := b[pos+1]
		if marker == 0xda || marker == 0xd9 {
			return 1
		}
		n := int(binary.BigEndian.Uint16(b[pos+2 : pos+4]))
		if n < 2 || pos+2+n > len(b) {
			return 1
		}
		data := b[pos+4 : pos+2+n]
		pos += 2 + n
		if marker != 0xe1 || len(data) < 14 || string(data[:6]) != "Exif\x00\x00" {
			continue
		}
		t := data[6:]
		var order binary.ByteOrder
		switch string(t[:2]) {
		case "II":
			order = binary.LittleEndian
		case "MM":
			order = binary.BigEndian
		default:
			continue
		}
		if order.Uint16(t[2:4]) != 42 {
			continue
		}
		off := uint64(order.Uint32(t[4:8]))
		if off+2 > uint64(len(t)) {
			continue
		}
		count := int(order.Uint16(t[off : off+2]))
		start := int(off) + 2
		for i := 0; i < count && start+12 <= len(t); i, start = i+1, start+12 {
			if order.Uint16(t[start:start+2]) == 0x112 && order.Uint16(t[start+2:start+4]) == 3 && order.Uint32(t[start+4:start+8]) == 1 {
				v := int(order.Uint16(t[start+8 : start+10]))
				if v >= 1 && v <= 8 {
					return v
				}
			}
		}
	}
	return 1
}
func orient(src image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	ow, oh := w, h
	if orientation >= 5 {
		ow, oh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			var c color.Color = src.At(x+src.Bounds().Min.X, y+src.Bounds().Min.Y)
			dst.Set(dx, dy, c)
		}
	}
	return dst
}
