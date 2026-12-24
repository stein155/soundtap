// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package flash

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"testing"

	"github.com/stein155/soundtap/app/internal/flash/flashtest"
)

// sealKernel gives a uImage the two CRCs its header carries, when it holds what the header
// says, so the fuzzer gets past them to the checks behind.
func sealKernel(image []byte) {
	const headerSize = 64
	if len(image) < headerSize {
		return
	}

	size := uint64(binary.BigEndian.Uint32(image[12:]))
	if headerSize+size > uint64(len(image)) {
		return
	}

	binary.BigEndian.PutUint32(image[24:], crc32.ChecksumIEEE(image[headerSize:headerSize+size]))

	header := bytes.Clone(image[:headerSize])
	if KernelSignature(header) == "Linub" {
		copy(header[kernelSigOff:kernelSigEnd], "Linux")
	}

	binary.BigEndian.PutUint32(header[4:], 0)
	binary.BigEndian.PutUint32(image[4:], crc32.ChecksumIEEE(header))
}

// FuzzValidateKernel is the kernel module of a package an owner uploads. One that passes is
// a uImage U-Boot starts: its name is bootable and its data lies inside the module.
// `go test` runs the seeds; `go test -fuzz=FuzzValidateKernel ./internal/flash` searches further.
func FuzzValidateKernel(f *testing.F) {
	kernel := flashtest.BootFile("uImage")
	f.Add(kernel, false)
	f.Add(kernel[:len(kernel)/2], true)
	f.Add(bytes.Replace(kernel, []byte("Linux"), []byte("Linub"), 1), true)
	f.Add([]byte{0x27, 0x05, 0x19, 0x56}, true)
	f.Add([]byte{}, false)

	f.Fuzz(func(t *testing.T, image []byte, seal bool) {
		if seal {
			image = bytes.Clone(image)
			sealKernel(image)
		}

		err := ValidateKernel(image)
		if err != nil {
			return
		}

		const headerSize = 64

		size := uint64(binary.BigEndian.Uint32(image[12:]))
		if !Bootable(KernelSignature(image)) || size == 0 || headerSize+size > uint64(len(image)) {
			t.Fatalf("passed a kernel %q of %d bytes in a module of %d", KernelSignature(image), size, len(image))
		}
	})
}

// FuzzRootfsDigest is the root filesystem module of an uploaded package, streamed in pieces
// as an install writes it. Following it never fails the write, and what it could not follow
// is refused when the slot is verified, before anything is read back.
func FuzzRootfsDigest(f *testing.F) {
	const peb, partition = 0x2000, 64 * 0x2000

	volume := bytes.Repeat([]byte("soundtap rootfs "), 600)
	image := flashtest.UBIImage(peb, volume)
	f.Add(image, uint16(peb))
	f.Add(image[:len(image)-1], uint16(100))
	f.Add(append(bytes.Clone(image[:peb]), image[2*peb:]...), uint16(1))
	f.Add(bytes.Repeat([]byte{0xff}, 2*peb), uint16(0))
	f.Add([]byte("UBI#"), uint16(4))

	f.Fuzz(func(t *testing.T, stream []byte, piece uint16) {
		digest := newRootfsDigest(peb, partition)

		for rest := stream; len(rest) > 0; {
			take := min(max(int(piece), 1), len(rest))

			count, err := digest.Write(rest[:take])
			if err != nil || count != take {
				t.Fatalf("write of %d bytes: %d, %v", take, count, err)
			}

			rest = rest[take:]
		}

		opened := false

		err := digest.verify(func(string) (io.ReadCloser, error) {
			opened = true

			return io.NopCloser(bytes.NewReader(flashtest.UBIVolume(image, peb))), nil
		})
		if digest.err != nil && (err == nil || opened) {
			t.Fatalf("an image that was not followed (%v) verified with %v, read back: %v", digest.err, err, opened)
		}
	})
}
