package media

import (
	"bytes"
	"encoding/binary"
	"errors"
)

const (
	pngMagic       = "\x89PNG\r\n\x1a\n"
	exifMagic      = "Exif\x00\x00"
	tagOrientation = 0x0112
)

var errMalformed = errors.New("malformed image")

// stripJPEG removes EXIF, XMP, comments and anything after the image without recompressing it.
func stripJPEG(src []byte) (out []byte, orientation int, err error) {
	if len(src) < 4 {
		return nil, 0, errMalformed
	}
	orientation = 1
	// Reserve space for orientation so large images need only one copy.
	const prefix = 2 + 36
	out = make([]byte, prefix, prefix+len(src))
	for i := 2; ; {
		if i+2 > len(src) || src[i] != 0xff {
			return nil, 0, errMalformed
		}
		marker := src[i+1]
		if marker == 0xff {
			i++
			continue
		}
		if marker == 0xd9 {
			out = append(out, 0xff, 0xd9)
			break
		}
		if i+4 > len(src) {
			return nil, 0, errMalformed
		}
		end := i + 2 + int(binary.BigEndian.Uint16(src[i+2:]))
		if end < i+4 || end > len(src) {
			return nil, 0, errMalformed
		}
		payload := src[i+4 : end]
		if marker == 0xe1 && bytes.HasPrefix(payload, []byte(exifMagic)) {
			orientation = exifOrientation(payload[len(exifMagic):])
		}
		if marker == 0xda {
			end = scanEnd(src, end)
		}
		if keepJPEGSegment(marker, payload) {
			out = append(out, src[i:end]...)
		}
		i = end
	}
	start := prefix
	if orientation != 1 {
		segment := orientationSegment(orientation)
		start -= len(segment)
		copy(out[start:], segment)
	}
	out[start-2], out[start-1] = 0xff, 0xd8
	return out[start-2:], orientation, nil
}

// APP markers can also contain thumbnails and private extensions.
func keepJPEGSegment(marker byte, payload []byte) bool {
	switch marker {
	case 0xe0:
		return len(payload) == 14 && bytes.HasPrefix(payload, []byte("JFIF\x00")) && payload[12] == 0 && payload[13] == 0
	case 0xe2:
		return bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00"))
	case 0xee:
		return len(payload) == 12 && bytes.HasPrefix(payload, []byte("Adobe"))
	case 0xfe:
		return false
	}
	return marker < 0xe0 || marker > 0xef
}

// scanEnd finds the first marker after compressed data, skipping escaped 0xff and restart markers.
func scanEnd(src []byte, i int) int {
	for ; i+1 < len(src); i++ {
		if src[i] != 0xff {
			continue
		}
		if next := src[i+1]; next != 0 && next != 0xff && (next < 0xd0 || next > 0xd7) {
			return i
		}
	}
	return len(src)
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if tiff[0] == 'M' {
		order = binary.BigEndian
	}
	at := int64(order.Uint32(tiff[4:]))
	if at+2 > int64(len(tiff)) {
		return 1
	}
	count := int64(order.Uint16(tiff[at:]))
	for n := range count {
		entry := at + 2 + n*12
		if entry+12 > int64(len(tiff)) {
			return 1
		}
		if order.Uint16(tiff[entry:]) != tagOrientation {
			continue
		}
		if v := int(order.Uint16(tiff[entry+8:])); v >= 1 && v <= 8 {
			return v
		}
	}
	return 1
}

// orientationSegment is an EXIF block with the rotation and nothing else.
func orientationSegment(orientation int) []byte {
	return append([]byte{0xff, 0xe1, 0, 34}, exifMagic+
		"MM\x00\x2a\x00\x00\x00\x08"+
		"\x00\x01"+"\x01\x12\x00\x03\x00\x00\x00\x01\x00"+string(rune(orientation))+"\x00\x00"+
		"\x00\x00\x00\x00"...)
}

var pngChunks = map[string]bool{
	"IHDR": true, "PLTE": true, "IDAT": true, "IEND": true, "tRNS": true, "gAMA": true, "cHRM": true, "sRGB": true,
	"iCCP": true, "cICP": true, "sBIT": true, "bKGD": true, "pHYs": true, "acTL": true, "fcTL": true, "fdAT": true,
}

// stripPNG keeps only the chunks needed to draw the picture and drops data after IEND.
func stripPNG(src []byte) ([]byte, error) {
	out := append(make([]byte, 0, len(src)), pngMagic...)
	for i := len(pngMagic); i+12 <= len(src); {
		size := int64(binary.BigEndian.Uint32(src[i:])) + 12
		if int64(i)+size > int64(len(src)) {
			return nil, errMalformed
		}
		name, chunk := string(src[i+4:i+8]), src[i:i+int(size)]
		if pngChunks[name] {
			out = append(out, chunk...)
		}
		if name == "IEND" {
			return out, nil
		}
		i += int(size)
	}
	return nil, errMalformed
}

// stripWebP drops EXIF and XMP chunks and clears their flags in the header.
func stripWebP(src []byte) ([]byte, error) {
	const exifFlag, xmpFlag = 0x08, 0x04
	if len(src) < 12 {
		return nil, errMalformed
	}
	end := int64(binary.LittleEndian.Uint32(src[4:])) + 8
	if end > int64(len(src)) {
		return nil, errMalformed
	}
	out := append(make([]byte, 0, len(src)), src[:12]...)
	for i := int64(12); i+8 <= end; {
		size := int64(binary.LittleEndian.Uint32(src[i+4:])) + 8
		size += size & 1
		if i+size > end {
			return nil, errMalformed
		}
		name := string(src[i : i+4])
		switch name {
		case "VP8X", "VP8 ", "VP8L", "ALPH", "ICCP":
			out = append(out, src[i:i+size]...)
		}
		if name == "VP8X" && size > 8 {
			out[int64(len(out))-size+8] &^= exifFlag | xmpFlag
		}
		i += size
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, nil
}

// Copy compressed frames so stripping metadata never requires decoding an entire animation.
func stripGIF(src []byte) ([]byte, error) {
	palette := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (1 + (flags & 7))
	}
	if len(src) < 13 {
		return nil, errMalformed
	}
	i := 13 + palette(src[10])
	if i > len(src) {
		return nil, errMalformed
	}
	out := append(make([]byte, 0, len(src)), src[:i]...)
	for i < len(src) {
		start := i
		keep := true
		switch src[i] {
		case 0x3b:
			return append(out, 0x3b), nil
		case 0x2c:
			if i+10 > len(src) {
				return nil, errMalformed
			}
			i += 10 + palette(src[i+9]) + 1
		case 0x21:
			if i+2 > len(src) {
				return nil, errMalformed
			}
			label := src[i+1]
			i += 2
			keep = label == 0xf9 && i+6 <= len(src) && src[i] == 4 && src[i+5] == 0
			if label == 0xff && i+17 <= len(src) {
				app := string(src[i : i+12])
				keep = (app == "\x0bNETSCAPE2.0" || app == "\x0bANIMEXTS1.0") &&
					src[i+12] == 3 && src[i+13] == 1 && src[i+16] == 0
			}
		default:
			return nil, errMalformed
		}
		for {
			if i >= len(src) {
				return nil, errMalformed
			}
			n := int(src[i])
			i += 1 + n
			if n == 0 {
				break
			}
		}
		if keep {
			out = append(out, src[start:i]...)
		}
	}
	return nil, errMalformed
}
