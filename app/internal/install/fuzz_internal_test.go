// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package install

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

// sealUImage gives a legacy uImage the two CRCs its header carries, when it holds what the
// header says, so the fuzzer gets past them.
func sealUImage(image []byte) {
	if len(image) < uImageHeaderSize {
		return
	}

	size := uint64(binary.BigEndian.Uint32(image[uImageSizeOff:]))
	if uImageHeaderSize+size > uint64(len(image)) {
		return
	}

	binary.BigEndian.PutUint32(image[uImageDCRCOff:], crc32.ChecksumIEEE(image[uImageHeaderSize:uImageHeaderSize+size]))
	binary.BigEndian.PutUint32(image[uImageHCRCOff:], 0)
	binary.BigEndian.PutUint32(image[uImageHCRCOff:], crc32.ChecksumIEEE(image[:uImageHeaderSize]))
}

// FuzzBootloaderImages is the SPL and the U-Boot of a package an owner uploads, the two
// images a mistake in which bricks the speaker. A U-Boot that passes holds the image its
// header declares; an SPL that passes holds the bytes its header tells the ROM to load.
// `go test` runs the seeds; `go test -fuzz=FuzzBootloaderImages ./internal/install` searches further.
func FuzzBootloaderImages(f *testing.F) {
	uboot := make([]byte, uImageHeaderSize+32)
	binary.BigEndian.PutUint32(uboot, uImageMagic)
	binary.BigEndian.PutUint32(uboot[uImageSizeOff:], 32)

	spl := make([]byte, splMinSize+64)
	binary.LittleEndian.PutUint32(spl, splTOCFirstItem)
	binary.LittleEndian.PutUint32(spl[splGPHeader:], 64)
	binary.LittleEndian.PutUint32(spl[splLoadAddrOff:], am335xSRAMLoad)
	binary.LittleEndian.PutUint32(spl[splEntryOff:], 0xea00000f)

	long := bytes.Clone(spl)
	binary.LittleEndian.PutUint32(long[splGPHeader:], 0xffffffff)

	f.Add(uboot, true)
	f.Add(uboot, false)
	f.Add(uboot[:uImageHeaderSize], true)
	f.Add(spl, false)
	f.Add(long, false)
	f.Add(spl[:splMinSize-1], false)
	f.Add([]byte{}, true)

	f.Fuzz(func(t *testing.T, image []byte, seal bool) {
		if seal {
			image = bytes.Clone(image)
			sealUImage(image)
		}

		if validateLegacyUImage(image) == nil {
			size := uint64(binary.BigEndian.Uint32(image[uImageSizeOff:]))
			if binary.BigEndian.Uint32(image) != uImageMagic || uImageHeaderSize+size > uint64(len(image)) {
				t.Fatalf("passed a U-Boot of %d bytes in an image of %d", size, len(image))
			}
		}

		if ValidateAM335xSPL(image) == nil {
			declared := uint64(binary.LittleEndian.Uint32(image[splGPHeader:]))
			if len(image) < splMinSize || splGPHeader+declared > uint64(len(image)) {
				t.Fatalf("passed an SPL that declares %d bytes in an image of %d", declared, len(image))
			}
		}
	})
}
