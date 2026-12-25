// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"

	"golang.org/x/crypto/chacha20poly1305"
)

// keyNames are the HKDF salt and the two infos one channel's keys are derived with, named as
// the sender uses them.
type keyNames struct {
	salt  string
	write string
	read  string
}

// controlKeys are the control connection's, once pair-setup has given the shared key.
func controlKeys() keyNames {
	return keyNames{
		salt:  "Control-Salt",
		write: "Control-Write-Encryption-Key",
		read:  "Control-Read-Encryption-Key",
	}
}

// A frame on an encrypted connection: the length of its text, little-endian, then the text
// encrypted with ChaCha20-Poly1305 (the length is its additional data) and the tag.
const (
	frameLength  = 2
	frameMaxText = 1024
	nonceCounter = 4 // the counter is the nonce's last 8 bytes, little-endian
)

// errFrame is a frame that does not decrypt: the connection is not to be trusted after it.
var errFrame = errors.New("an encrypted frame that does not hold")

// secureConn is the control connection once pair-setup has run: every byte each way goes
// in encrypted frames. One goroutine reads it and one writes it at a time (rtsp sees to
// both); a clean close of the other end reads as io.EOF.
type secureConn struct {
	net.Conn

	seal cipher.AEAD
	open cipher.AEAD
	sent uint64
	got  uint64
	// text is what was decrypted and not yet read; err ends reading for good.
	text []byte
	err  error
}

func newSecureConn(conn net.Conn, secret []byte, names keyNames) (*secureConn, error) {
	seal, err := channelKey(secret, names.salt, names.write)
	if err != nil {
		return nil, err
	}

	open, err := channelKey(secret, names.salt, names.read)
	if err != nil {
		return nil, err
	}

	return &secureConn{Conn: conn, seal: seal, open: open}, nil
}

// channelKey derives one key with HKDF-SHA-512.
func channelKey(secret []byte, salt, info string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha512.New, secret, []byte(salt), info, chacha20poly1305.KeySize)
	if err != nil {
		return nil, fmt.Errorf("derive %s: %w", info, err)
	}

	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, fmt.Errorf("derive %s: %w", info, err)
	}

	return aead, nil
}

// nonce is the 12-byte nonce of frame count.
func nonce(count uint64) []byte {
	var out [chacha20poly1305.NonceSize]byte

	binary.LittleEndian.PutUint64(out[nonceCounter:], count)

	return out[:]
}

// Write sends text in frames, in one write.
func (c *secureConn) Write(text []byte) (int, error) {
	out := make([]byte, 0, len(text)+(len(text)/frameMaxText+1)*(frameLength+chacha20poly1305.Overhead))

	for rest := text; len(rest) > 0; {
		piece := rest[:min(len(rest), frameMaxText)]
		rest = rest[len(piece):]

		head := len(out)
		out = binary.LittleEndian.AppendUint16(out, uint16(len(piece))) //nolint:gosec // G115: up to 1024
		out = c.seal.Seal(out, nonce(c.sent), piece, out[head:])
		c.sent++
	}

	_, err := c.Conn.Write(out)
	if err != nil {
		return 0, err //nolint:wrapcheck // the connection's own error, as net.Conn returns it
	}

	return len(text), nil
}

// Read returns decrypted text, reading frames when none is left over: an empty one gives
// none.
func (c *secureConn) Read(dst []byte) (int, error) {
	for len(c.text) == 0 && c.err == nil {
		c.err = c.frame()
	}

	if len(c.text) == 0 {
		return 0, c.err
	}

	n := copy(dst, c.text)
	c.text = c.text[n:]

	return n, nil
}

// frame reads and decrypts one frame.
func (c *secureConn) frame() error {
	var head [frameLength]byte

	_, err := io.ReadFull(c.Conn, head[:])
	if err != nil {
		return err //nolint:wrapcheck // io.EOF at a frame's start is a clean close and must stay io.EOF
	}

	size := int(binary.LittleEndian.Uint16(head[:]))
	if size > frameMaxText {
		return fmt.Errorf("%w: %d bytes", errFrame, size)
	}

	body := make([]byte, size+chacha20poly1305.Overhead)

	_, err = io.ReadFull(c.Conn, body)
	if errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}

	if err != nil {
		return err
	}

	c.text, err = c.open.Open(body[:0], nonce(c.got), body, head[:])
	if err != nil {
		return fmt.Errorf("%w: %w", errFrame, err)
	}

	c.got++

	return nil
}
