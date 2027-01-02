// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

package soloist

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// maxEntries bounds the archive's entries: the build is a program and a few files.
const maxEntries = 1000

// entry is one member of the archive as it lands in BinDir: name relative to it, or
// skip when it lies outside the program's directory.
type entry struct {
	name string
	skip bool
}

// checkArchive reads the whole download before anything on flash changes: it must be a
// gzipped tar, every member a plain file, directory or in-tree link with a clean relative
// name, and a file named soloist among them. It returns the bytes the files unpack to.
func checkArchive(archive string) (int64, error) {
	var size int64

	found := false

	err := walk(archive, func(header *tar.Header, member entry, _ io.Reader) error {
		if member.skip {
			return nil
		}

		if header.Typeflag == tar.TypeReg {
			size += header.Size
			found = found || member.name == "soloist"
		}

		if size > maxUnpacked {
			return fmt.Errorf("%w: unpacks to more than %d bytes", errFailed, maxUnpacked)
		}

		return nil
	})
	if err != nil {
		return 0, err
	}

	if !found {
		return 0, fmt.Errorf("%w: no soloist in the archive", errFailed)
	}

	return size, nil
}

// unpack empties dir and unpacks the checked archive into it. The program itself goes in
// last, by rename, so a power cut halfway leaves no program, which the next start fetches
// again, rather than half of one.
func unpack(archive, dir string) error {
	err := os.RemoveAll(dir)
	if err == nil {
		err = os.MkdirAll(dir, binMode)
	}

	if err != nil {
		return fmt.Errorf("empty %s: %w", dir, err)
	}

	err = walk(archive, func(header *tar.Header, member entry, body io.Reader) error {
		if member.skip || member.name == "." {
			return nil
		}

		target := filepath.Join(dir, filepath.FromSlash(member.name))

		switch header.Typeflag {
		case tar.TypeDir:
			return os.MkdirAll(target, binMode)
		case tar.TypeSymlink:
			return os.Symlink(header.Linkname, target)
		default:
			if member.name == "soloist" {
				target += ".part"
			}

			return writeFile(target, body, header.Size)
		}
	})
	if err == nil {
		err = os.Rename(filepath.Join(dir, "soloist.part"), filepath.Join(dir, "soloist"))
	}

	if err != nil {
		_ = os.RemoveAll(dir)

		return fmt.Errorf("unpack soloist: %w", err)
	}

	return nil
}

// writeFile writes size bytes of body to a new file at target, executable by anyone.
func writeFile(target string, body io.Reader, size int64) error {
	err := os.MkdirAll(filepath.Dir(target), binMode)
	if err != nil {
		return err //nolint:wrapcheck // the path is in the error
	}

	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, binMode)
	if err != nil {
		return err //nolint:wrapcheck // the path is in the error
	}

	_, err = io.CopyN(file, body, size)

	return errors.Join(err, file.Sync(), file.Close())
}

// walk calls visit for each member of the gzipped tar at archive, after refusing the members
// that could write outside the program's directory or be anything but files.
func walk(archive string, visit func(*tar.Header, entry, io.Reader) error) error {
	file, err := os.Open(archive)
	if err != nil {
		return fmt.Errorf("open the download: %w", err)
	}
	defer file.Close()

	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("%w: not gzip: %w", errFailed, err)
	}

	reader := tar.NewReader(unzipped)
	prefix := ""

	for count := 0; ; count++ {
		header, nextErr := reader.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}

		if nextErr != nil {
			return fmt.Errorf("%w: not a tar: %w", errFailed, nextErr)
		}

		if count >= maxEntries {
			return fmt.Errorf("%w: more than %d members", errFailed, maxEntries)
		}

		name, nameErr := memberName(header)
		if nameErr != nil {
			return nameErr
		}

		if count == 0 {
			prefix = topDir(name, header)
		}

		member := strip(name, prefix)
		if header.Typeflag == tar.TypeSymlink && !member.skip && outside(member.name, header.Linkname) {
			return fmt.Errorf("%w: link %q points outside the program", errFailed, header.Name)
		}

		visitErr := visit(header, member, reader)
		if visitErr != nil {
			return visitErr
		}
	}

	// Reach the gzip trailer, whose checksum covers the whole download.
	_, err = io.Copy(io.Discard, io.LimitReader(unzipped, maxArchive))
	if err != nil {
		return fmt.Errorf("%w: %w", errFailed, err)
	}

	return nil
}

// memberName is header's name, cleaned, once it is safe to unpack.
func memberName(header *tar.Header) (string, error) {
	name := path.Clean(strings.TrimPrefix(header.Name, "./"))
	if name == "" || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
		return "", fmt.Errorf("%w: member %q outside the archive", errFailed, header.Name)
	}

	switch header.Typeflag {
	case tar.TypeReg, tar.TypeDir, tar.TypeSymlink:
	default:
		return "", fmt.Errorf("%w: member %q is not a file", errFailed, header.Name)
	}

	if header.Size < 0 || header.Size > maxUnpacked {
		return "", fmt.Errorf("%w: member %q is %d bytes", errFailed, header.Name, header.Size)
	}

	return name, nil
}

// outside reports whether a link at name to target leaves the program's directory.
func outside(name, target string) bool {
	joined := path.Join(path.Dir(name), target)

	return path.IsAbs(target) || joined == ".." || strings.HasPrefix(joined, "../")
}

// topDir is the directory the archive puts everything in when its first member is one,
// such as "soloist_release_arm32/"; "" when the files are at the top.
func topDir(name string, header *tar.Header) string {
	if header.Typeflag == tar.TypeDir && name != "." && !strings.Contains(name, "/") {
		return name + "/"
	}

	return ""
}

// strip names member relative to the program's directory.
func strip(name, prefix string) entry {
	switch {
	case prefix == "":
		return entry{name: name, skip: false}
	case name+"/" == prefix:
		return entry{name: ".", skip: false}
	case strings.HasPrefix(name, prefix):
		return entry{name: strings.TrimPrefix(name, prefix), skip: false}
	default:
		return entry{name: name, skip: true}
	}
}
