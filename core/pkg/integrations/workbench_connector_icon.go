package integrations

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/alswl/apilot/connectors/protocol"
)

const (
	signedConnectorIconVersion = 2
	connectorIconName          = "icon.png"
	maxConnectorIconBytes      = 64 << 10
	maxConnectorIconDimension  = 128
)

var errConnectorIconFormat = errors.New("Connector icon must be a static PNG within the package limits")

func verifySignedConnectorIcon(dir string, manifest []byte, version int) (string, error) {
	if version != protocol.ManifestVersion && version != signedConnectorIconVersion {
		return "", errors.New("Unsupported signed Connector manifest version")
	}
	fields, err := connectorManifestFields(manifest, version == signedConnectorIconVersion)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	expectedEntries := 3
	if version == signedConnectorIconVersion {
		expectedEntries++
	}
	if err != nil || len(entries) != expectedEntries {
		return "", errors.New("Invalid Connector package layout for manifest version")
	}

	if version == protocol.ManifestVersion {
		for name := range fields {
			if strings.EqualFold(name, "icon") {
				return "", errors.New("Connector icon requires signed manifest version 2")
			}
		}
		for _, entry := range entries {
			switch entry.Name() {
			case "manifest.json", "manifest.sig", "connector":
			default:
				return "", errors.New("Invalid Connector package layout for manifest version")
			}
		}
		return "", nil
	}
	descriptor, err := connectorManifestFields(fields["icon"], true)
	var path, digest string
	if err != nil || len(descriptor) != 2 || json.Unmarshal(descriptor["path"], &path) != nil ||
		json.Unmarshal(descriptor["sha256"], &digest) != nil || path != connectorIconName {
		return "", errors.New("Invalid Connector icon descriptor")
	}
	hash, err := hex.DecodeString(digest)
	if err != nil || len(hash) != sha256.Size || hex.EncodeToString(hash) != digest {
		return "", errors.New("Invalid Connector icon descriptor digest")
	}
	data, err := readConnectorFile(filepath.Join(dir, connectorIconName), maxConnectorIconBytes)
	if err != nil {
		return "", errors.New("Connector icon is missing, unreadable or exceeds the size limit")
	}
	actual := sha256.Sum256(data)
	if !bytes.Equal(actual[:], hash) {
		return "", errors.New("Connector icon digest does not match")
	}
	return displayConnectorPNG(data)
}

// Inspect the object before decoding fields because encoding/json accepts
// duplicate keys and case-insensitive matches for struct fields.
func connectorManifestFields(data []byte, unique bool) (map[string]json.RawMessage, error) {
	invalid := errors.New("Invalid signed Connector manifest fields")
	if !json.Valid(data) || bytes.TrimSpace(data)[0] != '{' {
		return nil, invalid
	}
	reader := json.NewDecoder(bytes.NewReader(data))
	_, _ = reader.Token()
	fields := make(map[string]json.RawMessage)
	seen := make(map[string]bool)
	for reader.More() {
		token, err := reader.Token()
		if err != nil {
			return nil, invalid
		}
		key := token.(string)
		folded := strings.ToLower(key)
		if (unique && seen[folded]) || (strings.EqualFold(key, "icon") && key != "icon") {
			return nil, invalid
		}
		seen[folded] = true
		var value json.RawMessage
		if err := reader.Decode(&value); err != nil {
			return nil, invalid
		}
		fields[key] = value
	}
	return fields, nil
}

func displayConnectorPNG(data []byte) (string, error) {
	const signature = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(data, []byte(signature)) {
		return "", errConnectorIconFormat
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 ||
		config.Width > maxConnectorIconDimension || config.Height > maxConnectorIconDimension {
		return "", errConnectorIconFormat
	}
	// Retain only pixel-bearing chunks. Keeping their original encoding
	// preserves palette and 16-bit pixels and bounds the result by the input.
	var display bytes.Buffer
	var compressed bytes.Buffer
	imageDataEnded := false
	display.WriteString(signature)
	for chunks := data[len(signature):]; len(chunks) >= 12; {
		length := binary.BigEndian.Uint32(chunks)
		if uint64(length) > uint64(len(chunks)-12) {
			break
		}
		chunk, rest := chunks[:int(length)+12], chunks[int(length)+12:]
		kind := string(chunk[4:8])
		if kind != "IDAT" && compressed.Len() != 0 {
			imageDataEnded = true
		}
		switch kind {
		case "acTL", "fcTL", "fdAT":
			return "", errConnectorIconFormat
		case "IDAT":
			if imageDataEnded {
				return "", errConnectorIconFormat
			}
			compressed.Write(chunk[8 : len(chunk)-4])
			display.Write(chunk)
		case "IHDR", "PLTE", "tRNS", "IEND":
			display.Write(chunk)
		default:
			if chunk[4]&0x20 == 0 {
				return "", errConnectorIconFormat
			}
		}
		if kind == "IEND" {
			if len(rest) != 0 || length != 0 || !completePNGImageData(&compressed) {
				break
			}
			if _, err := png.Decode(bytes.NewReader(data)); err != nil {
				break
			}
			return base64.StdEncoding.EncodeToString(display.Bytes()), nil
		}
		chunks = rest
	}
	return "", errConnectorIconFormat
}

// The standard decoder tolerates surplus IDAT chunks after the zlib stream.
// Reject those bytes before passing the retained chunks to display clients.
func completePNGImageData(compressed *bytes.Buffer) bool {
	stream, err := zlib.NewReader(compressed)
	if err != nil {
		return false
	}
	defer stream.Close()
	// Allow up to eight bytes per pixel and the Adam7 scanline filter bytes.
	const maxInflated = 8*maxConnectorIconDimension*maxConnectorIconDimension + 7*maxConnectorIconDimension
	_, err = io.CopyN(io.Discard, stream, maxInflated+1)
	return err == io.EOF && compressed.Len() == 0
}
