// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/modeltable"
)

// Modes of the restored codec script and its directory.
const (
	codecDirMode  = 0o755
	codecFileMode = 0o644
)

// kernelCmdline is read for the variant and module type, which name the script init loads.
//
// codecSizeError is a restored codec script whose size is out of bounds.
type codecSizeError struct {
	name string
	size int
}

func (e *codecSizeError) Error() string {
	return fmt.Sprintf("codec script %q has %d bytes", e.name, e.size)
}

// kernelCmdline is the kernel's command line, a system path (sysPath).
const kernelCmdline = "/proc/cmdline"

// wantedCodec reports whether name is the script init loads on this board:
// the model table's codec script, which carries Bose's name for the board (spotty_sm2 on a
// SoundTouch 20 Series III, whose variant is spotty3).
func (s *Server) wantedCodec(name string) bool {
	cmdline, err := os.ReadFile(sysPath(s.sysRoot, kernelCmdline))
	if err != nil {
		return false
	}

	var variant, module string

	for f := range strings.FieldsSeq(string(cmdline)) {
		if v, ok := strings.CutPrefix(f, "variant="); ok {
			variant = v
		} else if v, ok := strings.CutPrefix(f, "module_type="); ok {
			module = v
		}
	}

	board, ok := modeltable.VariantNamed(variant)

	return ok && board.ModuleType == module && board.CodecScript != "" && name == board.CodecScript
}

// codecMaxBytes bounds a restored script; the ST20's is 344605 bytes. codecMaxBase64 is that
// in the backup file, where the script is base64: 4 bytes for every 3, the last 3 padded.
const (
	codecMaxBytes  = 1 << 20
	codecMaxBase64 = (codecMaxBytes + base64Group - 1) / base64Group * base64Out
	base64Group    = 3
	base64Out      = 4
)

// codecDir is where init keeps this speaker's codec script (ADR 0012): codec under home.
func (s *Server) codecDir() string { return filepath.Join(s.homeDir, "codec") }

// backupCodec carries the speaker's own codec script, so a speaker that lost it gets its
// sound back from a restore. It is the owner's copy of what their speaker had.
type backupCodec struct {
	Name string `json:"name"`
	Data []byte `json:"data"` // base64 in the file
}

// exportCodec is this speaker's codec script, or nil when it has none it knows.
func exportCodec(codecDir string) *backupCodec {
	names, _ := filepath.Glob(filepath.Join(codecDir, "*_normal.cfg"))
	for _, path := range names {
		b, err := os.ReadFile(path)
		if err == nil && len(b) > 0 {
			return &backupCodec{Name: filepath.Base(path), Data: b}
		}
	}

	return nil
}

// restoreCodec puts a backed-up script back when this speaker has none, and only the one
// init would load here: another model's script never lands. It takes effect at the next
// boot, which loads the codec. restored is false when there was nothing to do.
// It reports whether a script was restored.
func restoreCodec(codecDir string, codec *backupCodec, wanted func(string) bool) (bool, error) {
	if codec == nil || !wanted(codec.Name) {
		return false, nil
	}

	if len(codec.Data) == 0 || len(codec.Data) > codecMaxBytes {
		return false, &codecSizeError{name: codec.Name, size: len(codec.Data)}
	}

	path := filepath.Join(codecDir, codec.Name)

	_, err := os.Stat(path)
	if !errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	err = os.MkdirAll(codecDir, codecDirMode)
	if err != nil {
		return false, fmt.Errorf("codec directory: %w", err)
	}

	err = atomicjson.WriteFile(path, codec.Data, codecFileMode)
	if err != nil {
		return true, fmt.Errorf("codec script %s: %w", codec.Name, err)
	}

	return true, nil
}
