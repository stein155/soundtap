// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build integration

package firmware

import (
	"crypto/ed25519"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

// UpdateFixture runs the real install lane against a spare PING slot in memory.
type UpdateFixture struct {
	Handler     *Handler
	VersionFile string
	Keys        []string
	Key         ed25519.PrivateKey
	Package     []byte
	flash       *fakeFlash
}

func NewUpdateFixture(t *testing.T, running string) *UpdateFixture {
	t.Helper()
	keys, key := testKeys(t)
	nand := newFakeFlash()
	handler := wlaInstallServer(t, nand, "root=ubi0:rootfs ubi.mtd=9,2048")
	handler.firmwareModel = func() (string, error) { return "st10", nil }
	handler.releaseKeys, handler.osVersionFile = keys, runningVersionFile(t, running)

	return &UpdateFixture{
		Handler: handler, VersionFile: handler.osVersionFile,
		Keys: keys, Key: key, Package: universalST10Package(t), flash: nand,
	}
}

// Commands returns the flash operations in execution order.
func (f *UpdateFixture) Commands() []string { return f.flash.cmds }

// Tamper changes a reserved byte and restores the STU checksums so only the signed digest fails.
func (f *UpdateFixture) Tamper() {
	data := f.Package
	data[0] ^= 1
	binary.BigEndian.PutUint32(data[stuPkgCRCOff:], crc32.ChecksumIEEE(data[:stuPkgCRCOff]))
	binary.BigEndian.PutUint32(data[stuHeaderCRCOff:], crc32.ChecksumIEEE(data[stuOverlap:stuHeaderCRCOff]))
}
