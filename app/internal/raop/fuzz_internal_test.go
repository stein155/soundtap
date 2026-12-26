// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bytes"
	"math/big"
	"testing"
)

// FuzzParseTLV is the body of a receiver's pair-setup answer. parseTLV reads it or refuses
// it, never past its end, and a value it read is the joined pieces of its record, as
// appendTLV writes them.
func FuzzParseTLV(f *testing.F) {
	f.Add(appendTLV(appendTLV(nil, tlvState, []byte{stateM2}), tlvSalt, bytes.Repeat([]byte{7}, 16)))
	f.Add(appendTLV(nil, tlvPublicKey, bytes.Repeat([]byte{9}, srpBytes)))
	f.Add([]byte{tlvError, 1, 2})
	f.Add([]byte{tlvState, 5})

	f.Fuzz(func(t *testing.T, data []byte) {
		records, err := parseTLV(data)
		if err != nil {
			return
		}

		total := 0
		for _, value := range records {
			total += len(value)
		}

		if total > len(data) {
			t.Fatalf("%d bytes of values out of %d", total, len(data))
		}

		for kind, value := range records {
			again, err := parseTLV(appendTLV(nil, kind, value))
			if err != nil || !bytes.Equal(again[kind], value) {
				t.Fatalf("record %d of %d bytes did not come back: %v", kind, len(value), err)
			}
		}
	})
}

// FuzzProve is the salt and public key a receiver answers pair-setup's first step with. A key
// outside the group is refused; any other gives a key and a proof of a fixed size.
func FuzzProve(f *testing.F) {
	f.Add(bytes.Repeat([]byte{7}, 16), bytes.Repeat([]byte{9}, srpBytes))
	f.Add([]byte{}, []byte{0})
	f.Add([]byte{1}, bytes.Repeat([]byte{0xff}, srpBytes))
	f.Add([]byte{1}, pad(srpN()))

	client, err := newSRPClient()
	if err != nil {
		f.Fatal(err)
	}

	f.Fuzz(func(t *testing.T, salt, serverKey []byte) {
		if len(serverKey) > 2*srpBytes || len(salt) > 1024 {
			return // the answer is bounded; a longer key is past the prime anyway
		}

		server := new(big.Int).SetBytes(serverKey)
		outside := server.Sign() == 0 || server.Cmp(srpN()) >= 0

		proved, err := client.prove(salt, serverKey)
		if (err != nil) != outside {
			t.Fatalf("key outside the group: %v, error: %v", outside, err)
		}

		if err != nil {
			return
		}

		if len(proved.key) != 64 || len(proved.proof) != 64 || len(proved.expect) != 64 {
			t.Fatalf("key %d, proof %d, expect %d bytes", len(proved.key), len(proved.proof), len(proved.expect))
		}
	})
}
