// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha512"
	"errors"
	"io"
	"math/big"
	"net"
	"net/textproto"
	"strconv"
	"testing"
)

// srpServer is the receiver's half of SRP-6a as the AirPlay 2 receivers run it, written from
// RFC 5054 for the tests: it holds the verifier of a PIN and answers a client's public key.
type srpServer struct {
	salt     []byte
	secret   *big.Int
	public   *big.Int
	verifier *big.Int
}

func newSRPServer(t *testing.T, pin string) *srpServer {
	t.Helper()

	salt := make([]byte, 16)
	_, _ = rand.Read(salt)

	secret, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 256))
	if err != nil {
		t.Fatal(err)
	}

	inner := sha512.Sum512([]byte(srpUser + ":" + pin))
	exponent := new(big.Int).SetBytes(hash(salt, inner[:]))
	verifier := new(big.Int).Exp(srpG(), exponent, srpN())
	multiplier := new(big.Int).SetBytes(hash(pad(srpN()), pad(srpG())))
	public := new(big.Int).Exp(srpG(), secret, srpN())
	public.Add(public, new(big.Int).Mul(multiplier, verifier)).Mod(public, srpN())

	return &srpServer{salt: salt, secret: secret, public: public, verifier: verifier}
}

// answer checks the client's proof and returns the shared key and the server's proof.
func (s *srpServer) answer(clientPublic, proof []byte) ([]byte, []byte, bool) {
	a := new(big.Int).SetBytes(clientPublic)
	u := new(big.Int).SetBytes(hash(pad(a), pad(s.public)))
	base := new(big.Int).Mul(a, new(big.Int).Exp(s.verifier, u, srpN()))
	key := hash(new(big.Int).Exp(base.Mod(base, srpN()), s.secret, srpN()).Bytes())

	group, generator := sha512.Sum512(srpN().Bytes()), sha512.Sum512(srpG().Bytes())
	for i := range group {
		group[i] ^= generator[i]
	}

	user := sha512.Sum512([]byte(srpUser))
	want := hash(group[:], user[:], s.salt, clientPublic, s.public.Bytes(), key)

	if !bytes.Equal(want, proof) {
		return nil, nil, false
	}

	return key, hash(clientPublic, proof, key), true
}

// TestSRPAgrees runs the client against the server: both reach the same key, and each
// side's proof convinces the other only with the right PIN.
func TestSRPAgrees(t *testing.T) {
	t.Parallel()

	server := newSRPServer(t, srpPIN)

	client, err := newSRPClient()
	if err != nil {
		t.Fatal(err)
	}

	proved, err := client.prove(server.salt, server.public.Bytes())
	if err != nil {
		t.Fatal(err)
	}

	got, serverProof, accepted := server.answer(client.publicKey(), proved.proof)
	if !accepted {
		t.Fatal("the server refused the client's proof")
	}

	if !bytes.Equal(got, proved.key) || len(proved.key) != sha512.Size {
		t.Fatalf("keys differ: %x and %x", got, proved.key)
	}

	if !bytes.Equal(serverProof, proved.expect) {
		t.Fatal("the client expects another server proof")
	}

	wrong := newSRPServer(t, "1234")

	proved, err = client.prove(wrong.salt, wrong.public.Bytes())
	if err != nil {
		t.Fatal(err)
	}

	_, _, accepted = wrong.answer(client.publicKey(), proved.proof)
	if accepted {
		t.Fatal("a server with another PIN took the proof")
	}

	_, err = client.prove(server.salt, srpN().Bytes())
	if err == nil {
		t.Fatal("took a server key of N, which makes the secret known")
	}
}

// TestTLV round-trips the pairing records, one longer than a fragment.
func TestTLV(t *testing.T) {
	t.Parallel()

	long := bytes.Repeat([]byte{7}, 384)
	data := appendTLV(appendTLV(appendTLV(nil, tlvState, []byte{1}), tlvPublicKey, long), tlvSalt, []byte{1, 2})

	got, err := parseTLV(data)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got[tlvPublicKey], long) || !bytes.Equal(got[tlvState], []byte{1}) ||
		!bytes.Equal(got[tlvSalt], []byte{1, 2}) {
		t.Fatalf("got %v", got)
	}

	_, err = parseTLV(data[:len(data)-1])
	if err == nil {
		t.Fatal("took a record cut short")
	}
}

// pairServer answers the pair-setup of one connection as a receiver does and returns the key.
func pairServer(t *testing.T, conn net.Conn, pin string) []byte {
	t.Helper()

	reader := textproto.NewReader(bufio.NewReader(conn))
	server := newSRPServer(t, pin)

	var key []byte

	for step := range 2 {
		line, err := reader.ReadLine()
		if err != nil {
			t.Error(err)

			return nil
		}

		header, _ := reader.ReadMIMEHeader()
		body := make([]byte, mustAtoi(header.Get("Content-Length")))
		_, _ = io.ReadFull(reader.R, body)

		// As the open senders pair, whose sessions such a receiver plays.
		if line != "POST /pair-setup RTSP/1.0" || header.Get("X-Apple-Hkp") != "4" ||
			header.Get("User-Agent") != "AirPlay/320.20" {
			t.Errorf("request %q, %v", line, header)
		}

		tlv, _ := parseTLV(body)

		var out []byte

		if step == 0 {
			if !bytes.Equal(tlv[tlvFlags], []byte{pairTransient}) || !bytes.Equal(tlv[tlvMethod], []byte{0}) {
				t.Errorf("M1 %v", tlv)
			}

			out = appendTLV(appendTLV(appendTLV(nil, tlvState, []byte{2}), tlvSalt, server.salt),
				tlvPublicKey, server.public.Bytes())
		} else {
			var (
				proof    []byte
				accepted bool
			)

			key, proof, accepted = server.answer(tlv[tlvPublicKey], tlv[tlvProof])
			out = appendTLV(nil, tlvState, []byte{4})

			if accepted {
				out = appendTLV(out, tlvProof, proof)
			} else {
				out = appendTLV(out, tlvError, []byte{2})
			}
		}

		_, _ = conn.Write([]byte("RTSP/1.0 200 OK\r\nCSeq: " + header.Get("Cseq") +
			"\r\nContent-Length: " + strconv.Itoa(len(out)) + "\r\n\r\n"))
		_, _ = conn.Write(out)
	}

	return key
}

func mustAtoi(s string) int {
	n, _ := strconv.Atoi(s)

	return n
}

// TestPairTransient pairs with a stand-in receiver: the sender ends with the receiver's key,
// and a receiver with another PIN is refused.
func TestPairTransient(t *testing.T) {
	t.Parallel()

	for _, pin := range []string{srpPIN, "0000"} {
		near, far := net.Pipe()
		keys := make(chan []byte, 1)

		go func() { keys <- pairServer(t, far, pin) }()

		got, err := pairSetup(t.Context(), near, pairAgent)

		_ = near.Close()
		want := <-keys

		_ = far.Close()

		if pin != srpPIN {
			if !errors.Is(err, ErrRefused) {
				t.Fatalf("another PIN: %v", err)
			}

			continue
		}

		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(got, want) {
			t.Fatal("the sender holds another key than the receiver")
		}
	}
}

// TestSecureConn sends both ways through the encrypted framing, more than one frame at once,
// and passes a clean close through as io.EOF.
func TestSecureConn(t *testing.T) {
	t.Parallel()

	secret := bytes.Repeat([]byte{3}, sha512.Size)
	near, far := net.Pipe()

	client, err := newSecureConn(near, secret, controlKeys())
	if err != nil {
		t.Fatal(err)
	}

	// The receiver's side: what the sender writes with is what it reads with.
	keys := controlKeys()

	server, err := newSecureConn(far, secret, keyNames{salt: keys.salt, write: keys.read, read: keys.write})
	if err != nil {
		t.Fatal(err)
	}

	sent := make([]byte, 3000)
	_, _ = rand.Read(sent)

	go func() {
		_, _ = client.Write(sent)
		_, _ = client.Write([]byte("second"))
	}()

	got := make([]byte, len(sent)+len("second"))

	_, err = io.ReadFull(server, got)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got[:len(sent)], sent) || string(got[len(sent):]) != "second" {
		t.Fatal("the data changed on the way")
	}

	// An empty frame before the answer: Read waits for text rather than returning none.
	go func() {
		empty := server.seal.Seal([]byte{0, 0}, nonce(server.sent), nil, []byte{0, 0})
		server.sent++

		_, _ = far.Write(empty)
		_, _ = server.Write([]byte("answer"))
	}()

	answer := make([]byte, len("answer"))

	n, err := client.Read(answer)
	if err != nil || string(answer[:n]) != "answer" {
		t.Fatalf("answer %q: %v", answer[:n], err)
	}

	// A clean close reaches the reader as io.EOF, which HungUp looks for.
	_ = near.Close()

	_, err = server.Read(answer)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("after a close: %v", err)
	}

	// A frame changed on the way is refused, not read, and so is all after it.
	near, far = net.Pipe()
	defer func() { _ = far.Close() }()

	client, err = newSecureConn(near, secret, controlKeys())
	if err != nil {
		t.Fatal(err)
	}

	go func() { _, _ = far.Write(append([]byte{4, 0}, make([]byte, 4+16)...)) }()

	_, err = client.Read(answer)
	if err == nil || errors.Is(err, io.EOF) {
		t.Fatalf("read a forged frame: %v", err)
	}

	_, err = client.Read(answer)
	if err == nil {
		t.Fatal("read on after a forged frame")
	}
}
