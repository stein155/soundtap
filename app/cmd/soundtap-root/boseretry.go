// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

// boseRetryFile is where Bose's updater keeps the last update it was asked for
// (Persistence.SoftwareUpdateUrlRetry, written as XML: boseRetryURL). Bose retries that
// URL whenever its network comes up, so after an install from stock it points at SoundTap
// and Bose, once back, installs SoundTap again unasked (2026-12-17: the reinstall seen on the ST300, the file read
// on the ST10).
const boseRetryFile = "/mnt/nv/SoftwareUpdateUrlRetry.xml.dat"

// boseRetryMax bounds the read: the record is a URL and three numbers.
const boseRetryMax = 8 << 10

// boseRetryRepo is the repository every SoundTap feed and release lives in (update.Repo,
// install.sh's FEED), lower case.
const boseRetryRepo = "/stein155/soundtap/"

// boseRetryElement is the record's one element.
const boseRetryElement = "SoftwareUpdateUrlRetry"

var (
	errBoseRetry = errors.New("not a SoftwareUpdateUrlRetry record")
	errIrregular = errors.New("not a regular file")
)

// boseRetry is the subcommand: init.d/soundtap runs it as root on every boot, before
// soundtapd. Every way back to Bose (Updates page, USB stick, U-Boot) starts from a SoundTap
// that booted, so this one place covers them all.
func boseRetry() int {
	removed, err := forgetBoseRetry(boseRetryFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "soundtap-root: bose-retry:", err)

		return exitFailed
	}

	if removed != "" {
		fmt.Printf("soundtap-root: removed Bose's retry of %s\n", removed)
	}

	return 0
}

// forgetBoseRetry removes file when the URL it holds is SoundTap's and returns that URL.
// Anything else stays: no file, another URL, or a record that does not parse.
func forgetBoseRetry(file string) (string, error) {
	data, err := readBoseRetry(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", err
	}

	retryURL, err := boseRetryURL(data)
	if err != nil {
		return "", fmt.Errorf("%s kept: %w", file, err)
	}

	if !soundTapURL(retryURL) {
		return "", nil
	}

	err = os.Remove(file)
	if err != nil {
		return "", fmt.Errorf("removing %s: %w", file, err)
	}

	dir, err := os.Open(filepath.Dir(file))
	if err == nil {
		err = dir.Sync()
		_ = dir.Close()
	}

	if err != nil {
		return "", fmt.Errorf("syncing %s's directory: %w", file, err)
	}

	return retryURL, nil
}

// readBoseRetry reads file, a regular file and no link, up to boseRetryMax bytes.
func readBoseRetry(file string) ([]byte, error) {
	record, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", file, err)
	}
	defer func() { _ = record.Close() }()

	info, err := record.Stat()
	if err != nil {
		return nil, fmt.Errorf("checking %s: %w", file, err)
	}

	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", file, errIrregular)
	}

	data, err := io.ReadAll(io.LimitReader(record, boseRetryMax+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", file, err)
	}

	if len(data) > boseRetryMax {
		return nil, fmt.Errorf("%s: %w: over %d bytes", file, errBoseRetry, boseRetryMax)
	}

	return data, nil
}

// boseRetryURL is the url attribute of the record, an XML document of one empty
// SoftwareUpdateUrlRetry element (seen on the ST10, 2026-12-17):
//
//	<?xml version="1.0" encoding="UTF-8" ?>
//	<SoftwareUpdateUrlRetry url="..." size="70322384" force="false" currentCount="1" />
//
// Anything else (another element, a child, text, two url attributes) is not the record.
func boseRetryURL(data []byte) (string, error) {
	if !utf8.Valid(data) {
		return "", errBoseRetry
	}

	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true

	var record retryRecord

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return "", fmt.Errorf("%w: %w", errBoseRetry, err)
		}

		err = record.take(tok)
		if err != nil {
			return "", err
		}
	}

	if record.elements != 1 || record.depth != 0 {
		return "", errBoseRetry
	}

	return record.url, nil
}

// retryRecord is what boseRetryURL has read of the record so far.
type retryRecord struct {
	url      string
	elements int
	depth    int
}

// take is the record's next token.
func (r *retryRecord) take(tok xml.Token) error {
	var err error

	switch tok := tok.(type) {
	case xml.StartElement:
		r.elements++
		r.depth++

		if r.elements > 1 || tok.Name.Space != "" || tok.Name.Local != boseRetryElement {
			return errBoseRetry
		}

		r.url, err = urlAttr(tok.Attr)
	case xml.EndElement:
		r.depth--
	case xml.CharData:
		if len(bytes.TrimSpace(tok)) > 0 {
			err = errBoseRetry
		}
	case xml.ProcInst:
		if tok.Target != "xml" || r.elements > 0 {
			err = errBoseRetry
		}
	default: // comments and directives: not Bose's
		err = errBoseRetry
	}

	return err
}

// urlAttr is the one url attribute among attrs.
func urlAttr(attrs []xml.Attr) (string, error) {
	var (
		retryURL string
		found    bool
	)

	for _, attr := range attrs {
		if attr.Name.Space != "" || attr.Name.Local != "url" {
			continue
		}

		if found {
			return "", errBoseRetry
		}

		retryURL, found = attr.Value, true
	}

	if !found || retryURL == "" {
		return "", errBoseRetry
	}

	return retryURL, nil
}

// soundTapURL says whether Bose would fetch SoundTap from address: a feed or release in
// SoundTap's repository, or a SoundTap package by name from any host (a peer, a test server).
func soundTapURL(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}

	p := strings.ToLower(parsed.Path)
	name := path.Base(p)

	return strings.Contains(p, boseRetryRepo) ||
		(strings.HasPrefix(name, "soundtap-") && strings.HasSuffix(name, ".stu"))
}
