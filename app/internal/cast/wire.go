// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package cast

import (
	"encoding/binary"
	"fmt"
	"io"
)

// frame is one CastMessage: a JSON message from source to destination on namespace. On
// the wire it is a protobuf message after its length, four bytes big-endian.
type frame struct {
	source      string
	destination string
	namespace   string
	payload     string
}

// The CastMessage fields, by number: protocol_version (always 0, CASTV2_1_0), source_id,
// destination_id, namespace, payload_type (0, a string) and payload_utf8. All but the
// payload are required, so the zeros are written out too.
const (
	fieldVersion     = 1
	fieldSource      = 2
	fieldDestination = 3
	fieldNamespace   = 4
	fieldPayloadType = 5
	fieldPayload     = 6
	wireVarint       = 0
	wireBytes        = 2
	lengthBytes      = 4
	// fieldsBytes is room for the tags and lengths of a frame's fields.
	fieldsBytes  = 64
	wireTypeBits = 3
	wireTypeMask = 1<<wireTypeBits - 1
)

// encodeFrame is msg as it goes on the wire, its length first.
func encodeFrame(msg frame) []byte {
	out := make([]byte, lengthBytes, lengthBytes+len(msg.payload)+len(msg.namespace)+fieldsBytes)
	out = appendVarint(out, fieldVersion, 0)
	out = appendBytes(out, fieldSource, msg.source)
	out = appendBytes(out, fieldDestination, msg.destination)
	out = appendBytes(out, fieldNamespace, msg.namespace)
	out = appendVarint(out, fieldPayloadType, 0)
	out = appendBytes(out, fieldPayload, msg.payload)
	binary.BigEndian.PutUint32(out, uint32(len(out)-lengthBytes)) //nolint:gosec // G115: a frame is far below 4 GiB

	return out
}

func appendVarint(out []byte, field, value uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(out, field<<wireTypeBits|wireVarint), value)
}

func appendBytes(out []byte, field uint64, value string) []byte {
	out = binary.AppendUvarint(binary.AppendUvarint(out, field<<wireTypeBits|wireBytes), uint64(len(value)))

	return append(out, value...)
}

// readFrame reads one frame from from. Fields it does not use, a binary payload among them,
// are skipped.
func readFrame(from io.Reader) (frame, error) {
	var size [lengthBytes]byte

	_, err := io.ReadFull(from, size[:])
	if err != nil {
		return frame{}, fmt.Errorf("cast: %w", err)
	}

	n := binary.BigEndian.Uint32(size[:])
	if n > maxMessage {
		return frame{}, fmt.Errorf("%w: a frame of %d bytes", ErrAnswer, n)
	}

	body := make([]byte, n)

	_, err = io.ReadFull(from, body)
	if err != nil {
		return frame{}, fmt.Errorf("cast: %w", err)
	}

	return decodeFrame(body)
}

// decodeFrame reads the fields of one CastMessage.
func decodeFrame(body []byte) (frame, error) {
	var got frame

	for len(body) > 0 {
		tag, read := binary.Uvarint(body)
		if read <= 0 {
			return frame{}, fmt.Errorf("%w: a broken field", ErrAnswer)
		}

		body = body[read:]

		value, read := binary.Uvarint(body)
		if read <= 0 {
			return frame{}, fmt.Errorf("%w: a broken field", ErrAnswer)
		}

		body = body[read:]

		switch tag & wireTypeMask {
		case wireVarint:
			continue
		case wireBytes:
		default:
			return frame{}, fmt.Errorf("%w: wire type %d", ErrAnswer, tag&wireTypeMask)
		}

		if value > uint64(len(body)) {
			return frame{}, fmt.Errorf("%w: a field past the frame", ErrAnswer)
		}

		text := string(body[:value])
		body = body[value:]

		switch tag >> wireTypeBits {
		case fieldSource:
			got.source = text
		case fieldDestination:
			got.destination = text
		case fieldNamespace:
			got.namespace = text
		case fieldPayload:
			got.payload = text
		default:
		}
	}

	return got, nil
}
