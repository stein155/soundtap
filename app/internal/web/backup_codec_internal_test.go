// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The backup carries the speaker's codec script, and a restore puts it back only
// on a speaker that lost it, and only the one this board loads.
func TestCodecScriptRoundTrip(t *testing.T) {
	t.Parallel()

	script := []byte("w 30 00 00\n")
	dir := t.TempDir()
	srv := testServer()
	srv.homeDir, srv.sysRoot = dir, dir
	codecDir := srv.codecDir()

	err := os.MkdirAll(filepath.Join(dir, "proc"), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	cmdline := []byte("root=ubi0:rootfs variant=spotty3 module_type=sm2\n")

	err = os.WriteFile(filepath.Join(dir, kernelCmdline), cmdline, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if exportCodec(codecDir) != nil {
		t.Fatal("exported a script the speaker does not have")
	}

	err = os.MkdirAll(codecDir, 0o755)
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(codecDir, "spotty_sm2_normal.cfg")

	err = os.WriteFile(path, script, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	codec := exportCodec(codecDir)
	if codec == nil || codec.Name != "spotty_sm2_normal.cfg" || !bytes.Equal(codec.Data, script) {
		t.Fatalf("export = %+v", codec)
	}

	kept, err := restoreCodec(codecDir, codec, srv.wantedCodec)
	if kept || err != nil {
		t.Fatalf("overwrote a script the speaker has: %v %v", kept, err)
	}

	err = os.Remove(path)
	if err != nil {
		t.Fatal(err)
	}

	empty, err := restoreCodec(codecDir, &backupCodec{Name: codec.Name, Data: nil}, srv.wantedCodec)
	if empty || err == nil {
		t.Fatalf("restored an empty script: %v %v", empty, err)
	}

	if ok, _ := restoreCodec(codecDir, &backupCodec{Name: "rhino_sm2_normal.cfg", Data: script}, srv.wantedCodec); ok {
		t.Fatal("restored another board's script")
	}

	restored, err := restoreCodec(codecDir, codec, srv.wantedCodec)
	if !restored || err != nil {
		t.Fatalf("restore = %v %v", restored, err)
	}

	if b, _ := os.ReadFile(path); !bytes.Equal(b, script) {
		t.Fatalf("restored %q", b)
	}
}
