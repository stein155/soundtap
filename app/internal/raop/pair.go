// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"time"
)

// Transient pairing, the pair-setup an AirPlay 2 receiver takes from a sender that keeps no
// pairing: SRP-6a (RFC 5054, its 3072-bit group, SHA-512) with the user "Pair-Setup" and the
// PIN 3939 that such a receiver accepts from anybody, in the TLV8 records of the HomeKit
// Accessory Protocol. It proves nothing about either side; what it gives is a shared key, from
// which the control connection's keys are derived. See ADR 0159.
const (
	srpUser = "Pair-Setup"
	srpPIN  = "3939"
	// srpBytes is the size of the group's prime, to which the protocol pads numbers.
	srpBytes      = 384
	srpSecretBits = 256
	srpGenerator  = 5
)

// The TLV8 record types and values pair-setup uses.
const (
	tlvMethod    = 0x00
	tlvSalt      = 0x02
	tlvPublicKey = 0x03
	tlvProof     = 0x04
	tlvState     = 0x06
	tlvError     = 0x07
	tlvFlags     = 0x13
	tlvMaxValue  = 255
	tlvHead      = 2

	methodPairSetup = 0
	// pairTransient flags a pair-setup that stores no pairing.
	pairTransient = 0x10
	stateM1       = 1
	stateM2       = 2
	stateM3       = 3
	stateM4       = 4
	// pairSteps is how many requests pair-setup takes: the control connection's CSeq goes on
	// from there.
	pairSteps = 2
)

// srpPrimeHex is the group's prime: RFC 5054's 3072-bit prime, which is RFC 3526's 3072-bit MODP
// prime.
const srpPrimeHex = "FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74020BBEA63B139B22514A08798E3404DD" +
	"EF9519B3CD3A431B302B0A6DF25F14374FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7ED" +
	"EE386BFB5A899FA5AE9F24117C4B1FE649286651ECE45B3DC2007CB8A163BF0598DA48361C55D39A69163FA8FD24CF5F" +
	"83655D23DCA3AD961C62F356208552BB9ED529077096966D670C354E4ABC9804F1746C08CA18217C32905E462E36CE3B" +
	"E39E772C180E86039B2783A2EC07A28FB5C55DF06F4C52C9DE2BCBF6955817183995497CEA956AE515D2261898FA0510" +
	"15728E5A8AAAC42DAD33170D04507A33A85521ABDF1CBA64ECFB850458DBEF0A8AEA71575D060C7DB3970F85A6E1E4C7" +
	"ABF5AE8CDB0933D71E8C94E04A25619DCEE3D2261AD2EE6BF12FFA06D98A0864D87602733EC86A64521F2B18177B200C" +
	"BBE117577A615D6C770988C0BAD946E208E24FA074E5AB3143DB5BFCE0FD108E4B82D120A93AD2CAFFFFFFFFFFFFFFFF"

const hexBase = 16

// srpN is the group's prime and srpG its generator, new each time: the callers change them.
func srpN() *big.Int {
	prime, _ := new(big.Int).SetString(srpPrimeHex, hexBase)

	return prime
}

func srpG() *big.Int { return big.NewInt(srpGenerator) }

// errPairing is a pair-setup answer that breaks the protocol.
var errPairing = errors.New("pair-setup")

// srpClient is the sender's half of SRP-6a.
type srpClient struct {
	secret *big.Int
	public *big.Int
}

// srpProof is what the client proves and learns: its proof M1, the shared key K, and the
// proof M2 the receiver has to answer with.
type srpProof struct {
	proof  []byte
	key    []byte
	expect []byte
}

func newSRPClient() (*srpClient, error) {
	secret, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), srpSecretBits))
	if err != nil {
		return nil, fmt.Errorf("pair-setup: %w", err)
	}

	return &srpClient{secret: secret, public: new(big.Int).Exp(srpG(), secret, srpN())}, nil
}

// publicKey is A, as the receiver is sent it.
func (c *srpClient) publicKey() []byte { return c.public.Bytes() }

// prove takes the receiver's salt and public key B.
func (c *srpClient) prove(salt, serverKey []byte) (srpProof, error) {
	prime, generator := srpN(), srpG()

	server := new(big.Int).SetBytes(serverKey)
	if server.Sign() == 0 || server.Cmp(prime) >= 0 {
		return srpProof{}, fmt.Errorf("%w: a server key outside the group", errPairing)
	}

	scramble := new(big.Int).SetBytes(hash(pad(c.public), pad(server)))
	if scramble.Sign() == 0 {
		return srpProof{}, fmt.Errorf("%w: a server key that scrambles to 0", errPairing)
	}

	login := sha512.Sum512([]byte(srpUser + ":" + srpPIN))
	exponent := new(big.Int).SetBytes(hash(salt, login[:]))
	multiplier := new(big.Int).SetBytes(hash(pad(prime), pad(generator)))

	// S = (B - k·g^x) ^ (a + u·x) mod N
	base := new(big.Int).Exp(generator, exponent, prime)
	base.Mul(base, multiplier).Sub(server, base).Mod(base, prime)
	power := new(big.Int).Mul(scramble, exponent)
	power.Add(power, c.secret)

	key := hash(new(big.Int).Exp(base, power, prime).Bytes())

	group, generatorHash := sha512.Sum512(prime.Bytes()), sha512.Sum512(generator.Bytes())
	for i := range group {
		group[i] ^= generatorHash[i]
	}

	user := sha512.Sum512([]byte(srpUser))
	proof := hash(group[:], user[:], salt, c.public.Bytes(), server.Bytes(), key)

	return srpProof{proof: proof, key: key, expect: hash(c.public.Bytes(), proof, key)}, nil
}

// hash is SHA-512 over parts, one after the other.
func hash(parts ...[]byte) []byte {
	sum := sha512.New()
	for _, part := range parts {
		sum.Write(part)
	}

	return sum.Sum(nil)
}

// pad is num as many bytes as the group's prime.
func pad(num *big.Int) []byte { return num.FillBytes(make([]byte, srpBytes)) }

// appendTLV appends a TLV8 record, split into pieces of 255 bytes as the format has it.
func appendTLV(dst []byte, kind byte, value []byte) []byte {
	for {
		piece := value[:min(len(value), tlvMaxValue)]
		dst = append(append(dst, kind, byte(len(piece))), piece...) //nolint:gosec // G115: up to 255
		value = value[len(piece):]

		if len(value) == 0 {
			return dst
		}
	}
}

// parseTLV reads TLV8 records, joining the pieces of one value.
func parseTLV(data []byte) (map[byte][]byte, error) {
	records := map[byte][]byte{}
	last := -1

	for len(data) > 0 {
		if len(data) < tlvHead || len(data) < tlvHead+int(data[1]) {
			return nil, fmt.Errorf("%w: a record cut short", errPairing)
		}

		kind, value := data[0], data[tlvHead:tlvHead+int(data[1])]
		if int(kind) != last {
			records[kind] = nil
		}

		records[kind] = append(records[kind], value...)
		last, data = int(kind), data[tlvHead+len(value):]
	}

	return records, nil
}

// pairSetup runs transient pair-setup on conn, before anything else is sent on it, and
// returns the shared key. common are the header lines every request carries. A receiver
// that refuses, or whose proof does not hold, is ErrRefused.
func pairSetup(ctx context.Context, conn net.Conn, common string) ([]byte, error) {
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	_ = conn.SetDeadline(time.Now().Add(callTimeout))
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	client, err := newSRPClient()
	if err != nil {
		return nil, err
	}

	// The answers are read without a reader of their own: nothing else comes until the
	// next request, so nothing is read ahead that the encrypted reader would miss.
	reader := bufio.NewReader(&io.LimitedReader{R: conn, N: maxAnswer})

	salted, err := pairStep(conn, reader, 1, common, stateM2,
		appendTLV(appendTLV(appendTLV(nil, tlvMethod, []byte{methodPairSetup}), tlvState, []byte{stateM1}),
			tlvFlags, []byte{pairTransient}))
	if err != nil {
		return nil, err
	}

	proved, err := client.prove(salted[tlvSalt], salted[tlvPublicKey])
	if err != nil {
		return nil, err
	}

	verified, err := pairStep(conn, reader, pairSteps, common, stateM4, appendTLV(appendTLV(appendTLV(nil,
		tlvState, []byte{stateM3}), tlvPublicKey, client.publicKey()), tlvProof, proved.proof))
	if err != nil {
		return nil, err
	}

	if subtle.ConstantTimeCompare(verified[tlvProof], proved.expect) != 1 {
		return nil, fmt.Errorf("pair-setup: the receiver's proof does not hold: %w", ErrRefused)
	}

	return proved.key, nil
}

// pairStep sends one pair-setup request, as CSeq seq, and returns the records of its answer,
// which has to be of state want.
func pairStep(conn net.Conn, reader *bufio.Reader, seq int, common string, want byte,
	body []byte,
) (map[byte][]byte, error) {
	_, err := conn.Write(request("POST", "/pair-setup", seq,
		common+"Content-Type: application/octet-stream\r\nX-Apple-HKP: 4\r\n", body))
	if err != nil {
		return nil, fmt.Errorf("pair-setup: %w", err)
	}

	got, err := readAnswer(reader)
	if err != nil {
		return nil, err
	}

	err = check("pair-setup", got.status)
	if err != nil {
		return nil, err
	}

	records, err := parseTLV(got.body)
	if err != nil {
		return nil, err
	}

	if code, failed := records[tlvError]; failed {
		return nil, fmt.Errorf("pair-setup: error %x: %w", code, ErrRefused)
	}

	if len(records[tlvState]) != 1 || records[tlvState][0] != want {
		return nil, fmt.Errorf("%w: state %x, not %d", errPairing, records[tlvState], want)
	}

	return records, nil
}
