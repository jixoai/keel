package fetchurl

import (
	"bytes"
	"mime"
	"strings"
)

// sniffMagic classifies the response head by magic bytes only. The upstream
// Content-Type header is never consulted here.
func sniffMagic(head []byte) (string, string, bool) {
	switch {
	case len(head) >= 8 && bytes.Equal(head[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		return "image/png", "png", true
	case len(head) >= 3 && head[0] == 0xff && head[1] == 0xd8 && head[2] == 0xff:
		return "image/jpeg", "jpeg", true
	case len(head) >= 6 && (bytes.Equal(head[:6], []byte("GIF87a")) || bytes.Equal(head[:6], []byte("GIF89a"))):
		return "image/gif", "gif", true
	case len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")):
		return "image/webp", "webp", true
	case len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")):
		size := uint32(head[0])<<24 | uint32(head[1])<<16 | uint32(head[2])<<8 | uint32(head[3])
		if size >= 8 {
			return "video/mp4", "mp4", true
		}
	}
	return "", "", false
}

// canonicalContentType normalizes the declared header for metadata only.
func canonicalContentType(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 128 || strings.ContainsAny(value, "\r\n") {
		return ""
	}
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil || mediaType == "" || len(mediaType) > 128 {
		return ""
	}
	return mediaType
}
