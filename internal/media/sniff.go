package media

import (
	"bytes"
	"slices"

	"github.com/rawizhere/kpmchan/internal/board"
)

// format describes an accepted container. demuxer and muxer are ffmpeg names, empty for images.
type format struct {
	ext     string
	kind    board.FileKind
	demuxer string
	muxer   string
	codecs  []string
	convert bool
}

var (
	jpegFormat = format{ext: "jpg", kind: board.KindImage}
	pngFormat  = format{ext: "png", kind: board.KindImage}
	gifFormat  = format{ext: "gif", kind: board.KindImage}
	webpFormat = format{ext: "webp", kind: board.KindImage}
	mp4Format  = format{ext: "mp4", kind: board.KindVideo, demuxer: "mov", muxer: "mp4", codecs: []string{"h264", "hevc", "av1", "vp9", "aac", "mp3", "opus"}}
	webmFormat = format{ext: "webm", kind: board.KindVideo, demuxer: "matroska", muxer: "webm", codecs: []string{"vp8", "vp9", "av1", "opus", "vorbis"}}
	oggFormat  = format{ext: "ogg", kind: board.KindAudio, demuxer: "ogg", muxer: "ogg", codecs: []string{"opus", "vorbis"}}
	mp3Format  = format{ext: "mp3", kind: board.KindAudio, demuxer: "mp3", muxer: "mp3", codecs: []string{"mp3"}}
	mkvFormat  = format{ext: "mp4", kind: board.KindVideo, demuxer: "matroska", muxer: "mp4", convert: true}
	wmvFormat  = format{ext: "mp4", kind: board.KindVideo, demuxer: "asf", muxer: "mp4", convert: true}
	flvFormat  = format{ext: "mp4", kind: board.KindVideo, demuxer: "flv", muxer: "mp4", convert: true}
	aviFormat  = format{ext: "mp4", kind: board.KindVideo, demuxer: "avi", muxer: "mp4", convert: true}
)

var asfMagic = []byte{0x30, 0x26, 0xb2, 0x75, 0x8e, 0x66, 0xcf, 0x11, 0xa6, 0xd9, 0x00, 0xaa, 0x00, 0x62, 0xce, 0x6c}

// sniff trusts the content, never the file name.
func sniff(head []byte) (format, bool) {
	switch {
	case bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return jpegFormat, true
	case bytes.HasPrefix(head, []byte(pngMagic)):
		return pngFormat, true
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return gifFormat, true
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return webpFormat, true
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "AVI ":
		return aviFormat, true
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		still := []string{"avif", "avis", "heic", "heix", "hevc", "mif1", "msf1"}
		return mp4Format, !slices.Contains(still, string(head[8:12]))
	case bytes.HasPrefix(head, []byte("\x1a\x45\xdf\xa3")):
		if bytes.Contains(head, []byte("webm")) {
			return webmFormat, true
		}
		return mkvFormat, true
	case bytes.HasPrefix(head, asfMagic):
		return wmvFormat, true
	case bytes.HasPrefix(head, []byte("FLV\x01")):
		return flvFormat, true
	case bytes.HasPrefix(head, []byte("OggS")):
		return oggFormat, true
	case bytes.HasPrefix(head, []byte("ID3")), len(head) > 1 && head[0] == 0xff && head[1]&0xe6 == 0xe2:
		return mp3Format, true
	}
	return format{}, false
}
