// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package update

import (
	"context"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"io"

	"github.com/stein155/soundtap/app/internal/release"
)

// StockFeed uses install.sh's release feed, never a URL supplied by the browser.
// Bose downloads its own copy over HTTPS. Check the production signature and
// hash the release here first, without keeping a second image in RAM.
// progress gets the share hashed so far in percent when the size is known.
func (m *Manager) StockFeed(ctx context.Context, progress func(percent int)) (string, error) {
	rel, err := m.LatestCore(ctx, "0.0.0")
	if err == nil && rel == nil {
		rel, err = m.LatestCore(ctx, "0.0.0-alpha.1")
	}

	if err != nil {
		return "", err
	}

	if rel == nil {
		return "", ErrCoreCurrent
	}

	pkg, err := m.openTag(ctx, rel.TagName)
	if err != nil {
		return "", err
	}
	defer func() { _ = pkg.Body.Close() }()

	statement, err := release.Verify(m.keys, pkg.Signature, release.KindCore)
	if err != nil {
		return "", fmt.Errorf("stock signature: %w", err)
	}

	digest := sha256.New()

	size, err := io.Copy(digest, io.TeeReader(pkg.Body, &hashed{done: 0, total: pkg.Size, progress: progress}))
	if err != nil {
		return "", fmt.Errorf("stock package: %w", err)
	}

	err = statement.Matches(digest.Sum(nil))
	if err != nil {
		return "", fmt.Errorf("stock digest: %w", err)
	}

	return m.checkedFeed(ctx, pkg.Tag, size)
}

type hashed struct {
	done, total int64
	progress    func(int)
}

func (h *hashed) Write(data []byte) (int, error) {
	const whole = 100

	h.done += int64(len(data))
	if h.total > 0 && h.progress != nil {
		h.progress(int(min(whole, h.done*whole/h.total)))
	}

	return len(data), nil
}

var errStockFeed = errors.New("stock feed does not match the signed release")

type stockImage struct {
	Name string `xml:"FILENAME,attr"`
	Size int64  `xml:"LENGTH,attr"`
}

type stockRelease struct {
	Host   string       `xml:"HTTPHOST,attr"`
	Path   string       `xml:"URLPATH,attr"`
	Images []stockImage `xml:"IMAGE"`
}

// Require every device in the normal feed to name just the package we hashed.
func (m *Manager) checkedFeed(ctx context.Context, tag string, size int64) (string, error) {
	const limit = 64 << 10

	path := Repo + "/releases/download/" + tag
	url := "https://github.com/" + path + "/soundtouch"

	body, _, err := m.get(ctx, m.client, url)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()

	var index struct {
		XMLName xml.Name       `xml:"INDEX"`
		Entries []stockRelease `xml:"DEVICE>HARDWARE>RELEASE"`
	}

	data, err := io.ReadAll(io.LimitReader(body, limit))
	if err != nil || xml.Unmarshal(data, &index) != nil || len(index.Entries) == 0 {
		return "", errStockFeed
	}

	name, _ := coreAsset(tag)

	expected := stockImage{Name: name, Size: size}
	for _, entry := range index.Entries {
		if entry.Host != "https://github.com" || entry.Path != path ||
			len(entry.Images) != 1 || entry.Images[0] != expected {
			return "", errStockFeed
		}
	}

	return url, nil
}
