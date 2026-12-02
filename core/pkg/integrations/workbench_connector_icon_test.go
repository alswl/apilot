package integrations

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"
)

func TestDisplayConnectorPNG(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA64(image.Rect(0, 0, 128, 128))); err != nil {
		t.Fatal(err)
	}
	original := buf.Bytes()
	iend := len(original) - 12
	withChunk := func(kind, payload string) []byte {
		var chunk bytes.Buffer
		var word [4]byte
		binary.BigEndian.PutUint32(word[:], uint32(len(payload)))
		chunk.Write(word[:])
		chunk.WriteString(kind + payload)
		binary.BigEndian.PutUint32(word[:], crc32.ChecksumIEEE([]byte(kind+payload)))
		chunk.Write(word[:])
		data := append(bytes.Clone(original[:iend]), chunk.Bytes()...)
		return append(data, original[iend:]...)
	}
	for _, tc := range []struct {
		name string
		data []byte
		ok   bool
	}{
		{"dimensions at limit", original, true},
		{"metadata removed", withChunk("tEXt", "Comment\x00synthetic"), true},
		{"animated", withChunk("acTL", "\x00\x00\x00\x01\x00\x00\x00\x00"), false},
		{"surplus image data", withChunk("IDAT", "extra bytes"), false},
		{"truncated", original[:len(original)-1], false},
		{"trailing bytes", append(bytes.Clone(original), 0), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			display, err := displayConnectorPNG(tc.data)
			if !tc.ok {
				if err == nil || display != "" {
					t.Fatal("invalid image passed verification")
				}
				return
			}
			if err != nil || display != base64.StdEncoding.EncodeToString(original) {
				t.Fatalf("valid image lost pixel data or retained metadata: %v", err)
			}
		})
	}
}
