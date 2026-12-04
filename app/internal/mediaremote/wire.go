// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mediaremote

import (
	"encoding/binary"
	"errors"
	"math"
)

// The protobuf wire format, just the part MediaRemote needs: proto2 scalars, strings, bytes
// and nested messages. Field numbers come from Apple's MediaRemote definitions as published
// by pyatv.

const (
	wireVarint  = 0
	wireFixed64 = 1
	wireBytes   = 2
	wireFixed32 = 5
)

var (
	errTruncated = errors.New("mediaremote: truncated message")
	errWireType  = errors.New("mediaremote: unsupported wire type")
)

// msg builds one protobuf message.
type msg []byte

func (m *msg) tag(field, wire int) { *m = binary.AppendUvarint(*m, uint64(field)<<3|uint64(wire)) }

func (m *msg) varint(field int, v uint64) {
	m.tag(field, wireVarint)
	*m = binary.AppendUvarint(*m, v)
}

// flag sets a bool field to true; false is the default and never written.
func (m *msg) flag(field int) { m.varint(field, 1) }

func (m *msg) bytes(field int, b []byte) {
	m.tag(field, wireBytes)
	*m = binary.AppendUvarint(*m, uint64(len(b)))
	*m = append(*m, b...)
}

func (m *msg) str(field int, s string) { m.bytes(field, []byte(s)) }

func (m *msg) sub(field int, s msg) { m.bytes(field, s) }

func (m *msg) double(field int, v float64) {
	m.tag(field, wireFixed64)
	*m = binary.LittleEndian.AppendUint64(*m, math.Float64bits(v))
}

func (m *msg) float(field int, v float32) {
	m.tag(field, wireFixed32)
	*m = binary.LittleEndian.AppendUint32(*m, math.Float32bits(v))
}

// field is one decoded field: num and wire type, with the value in v (varint and fixed)
// or b (bytes).
type field struct {
	num, wire int
	v         uint64
	b         []byte
}

// fields decodes the top level of a protobuf message.
func fields(data []byte) ([]field, error) {
	var out []field

	for len(data) > 0 {
		key, size := binary.Uvarint(data)
		if size <= 0 {
			return nil, errTruncated
		}

		data = data[size:]
		got := field{num: int(key >> 3), wire: int(key & 7), v: 0, b: nil}

		switch got.wire {
		case wireVarint:
			got.v, size = binary.Uvarint(data)
			if size <= 0 {
				return nil, errTruncated
			}

			data = data[size:]
		case wireFixed64:
			if len(data) < 8 {
				return nil, errTruncated
			}

			got.v, data = binary.LittleEndian.Uint64(data), data[8:]
		case wireFixed32:
			if len(data) < 4 {
				return nil, errTruncated
			}

			got.v, data = uint64(binary.LittleEndian.Uint32(data)), data[4:]
		case wireBytes:
			length, size := binary.Uvarint(data)
			if size <= 0 || uint64(len(data)-size) < length {
				return nil, errTruncated
			}

			got.b, data = data[size:size+int(length)], data[size+int(length):]
		default:
			return nil, errWireType
		}

		out = append(out, got)
	}

	return out, nil
}
