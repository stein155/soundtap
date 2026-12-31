// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The WiLink's board configuration (ADR 0047): the Wi-Fi manager links the region's file
// under /run/soundtap and points the kernel's firmware loader there (wifi.Paths); the image
// carries the four region files. Logical paths, read through sysPath.
const (
	wilinkConfLink     = "/run/soundtap-root/firmware/ti-connectivity/wl18xx-conf.bin"
	wilinkFirmwareDir  = "/lib/firmware/ti-connectivity"
	firmwareSearchPath = "/sys/module/firmware_class/parameters/path"
)

// systemFiles are the kernel's own views the archive carries, read as they are: what is
// mounted where, the network interfaces with their counters, the IPv4 addresses the kernel
// holds and the radio's link quality. A release's hardware report takes its mounts and
// network evidence from them (RELEASING.md, "Hardware approval"), on a production speaker
// that has no shell to ask (ADR 0119). /proc/net/if_inet6 and /proc/net/route stay out:
// they write addresses in hex, which the redactor does not read as addresses. The mounts are
// read at /proc/self/mounts: /proc/mounts is a link to it, and the archive opens no link.
func systemFiles() [][2]string {
	return [][2]string{
		{"system/mounts", "/proc/self/mounts"},
		{"system/net-dev", "/proc/net/dev"},
		{"system/net-fib_trie", "/proc/net/fib_trie"},
		{"system/net-wireless", "/proc/net/wireless"},
	}
}

// addSystemFiles adds systemFiles, each when the kernel has it, and the WiLink's board
// configuration on a model with one.
func (z *supportZip) addSystemFiles() {
	for _, f := range systemFiles() {
		z.addFile(f[0], sysPath(z.root, f[1]))
	}

	if conf := wilinkConfig(z.root); conf != "" {
		z.add("system/wl18xx-conf.txt", []byte(conf))
	}
}

// wilinkConfig says which board configuration the WiLink loads and the SHA-256 of every
// one the image carries, for the WLA report's RF configuration evidence; "" on a model
// without a WiLink (the ST20). The digests are compared against the package's pinned ones
// (os/package/soundtap-wl18xx-conf/wl18xx-conf.sha256) off the speaker.
func wilinkConfig(root string) string {
	files, _ := filepath.Glob(sysPath(root, filepath.Join(wilinkFirmwareDir, "wl18xx-conf.bin*")))
	target, linkErr := os.Readlink(sysPath(root, wilinkConfLink))

	if len(files) == 0 && linkErr != nil {
		return ""
	}

	var out strings.Builder

	if linkErr != nil {
		fmt.Fprintf(&out, "link        : %s: none\n", wilinkConfLink)
	} else {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(wilinkConfLink), target)
		}

		fmt.Fprintf(&out, "link        : %s -> %s\n", wilinkConfLink, target)
		fmt.Fprintf(&out, "loaded      : %s\n", fileDigest(sysPath(root, target)))
	}

	fmt.Fprintf(&out, "search path : %s\n", readFileLine(sysPath(root, firmwareSearchPath)))

	for _, f := range files {
		fmt.Fprintf(&out, "%s  %s\n", fileDigest(f), filepath.Base(f))
	}

	return out.String()
}

// fileDigest is the SHA-256 of a file in hex, following a link, or why it could not be read.
func fileDigest(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return "unreadable"
	}
	defer func() { _ = file.Close() }()

	sum := sha256.New()

	_, err = io.Copy(sum, file)
	if err != nil {
		return "unreadable"
	}

	return hex.EncodeToString(sum.Sum(nil))
}
