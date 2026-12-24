// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/stein155/soundtap/app/internal/release"
)

// StockFeed uses install.sh's release feed, never a URL supplied by the browser.
// Bose downloads its own copy over HTTPS. The package must be the signed release: its
// digest, as GitHub computed it on upload, matches the production signature. A release
// GitHub keeps no digest for is downloaded and hashed here instead, without keeping a
// second image in RAM; that takes minutes on a busy speaker (an ST20 playing took 9.5).
// progress gets the share hashed so far in percent when the size is known. device is the id
// Bose's index knows the speaker by, for a model not every release installs on: a feed that
// does not list it is refused, since Bose's updater would find nothing there. "" asks nothing.
func (m *Manager) StockFeed(ctx context.Context, device string, progress func(percent int)) (string, error) {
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

	base, err := coreURL(rel.TagName)
	if err != nil {
		return "", err
	}

	_, statement, err := m.coreSignature(ctx, base, rel.TagName)
	if err != nil {
		return "", fmt.Errorf("stock signature: %w", err)
	}

	asset, listed, err := githubDigest(rel, &statement)
	if err != nil {
		return "", err
	}

	if listed {
		if progress != nil {
			progress(whole)
		}

		return m.checkedFeed(ctx, rel.TagName, asset.Size, device)
	}

	body, total, err := m.get(ctx, m.coreDownload, base)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()

	digest := sha256.New()

	size, err := io.Copy(digest, io.TeeReader(body, &hashed{total: total, progress: progress}))
	if err != nil {
		return "", fmt.Errorf("stock package: %w", err)
	}

	err = statement.Matches(digest.Sum(nil))
	if err != nil {
		return "", fmt.Errorf("%w: %w", errStockDigest, err)
	}

	return m.checkedFeed(ctx, rel.TagName, size, device)
}

// githubDigest holds the signed statement to the sha256 digest GitHub lists for the
// release's package. listed is false when GitHub lists none: the package is hashed here.
func githubDigest(rel *Release, statement *release.Statement) (Asset, bool, error) {
	name, _ := coreAsset(rel.TagName)
	for _, asset := range rel.Assets {
		hexDigest, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if asset.Name != name || !ok {
			continue
		}

		digest, err := hex.DecodeString(hexDigest)
		if err != nil {
			return asset, true, fmt.Errorf("%w: GitHub lists %q: %w", errStockDigest, asset.Digest, err)
		}

		err = statement.Matches(digest)
		if err != nil {
			return asset, true, fmt.Errorf("%w: %w", errStockDigest, err)
		}

		return asset, true, nil
	}

	var none Asset

	return none, false, nil
}

type hashed struct {
	done, total int64
	progress    func(int)
}

// whole is the percent of a package that is checked in full.
const whole = 100

func (h *hashed) Write(data []byte) (int, error) {
	h.done += int64(len(data))
	if h.total > 0 && h.progress != nil {
		h.progress(int(min(whole, h.done*whole/h.total)))
	}

	return len(data), nil
}

var errStockFeed = errors.New("stock feed does not match the signed release")

// errStockDigest: the package, by GitHub's digest or by its hash here, is not the signed
// release.
var errStockDigest = errors.New("stock package does not match the signed release")

type stockImage struct {
	Name string `xml:"FILENAME,attr"`
	Size int64  `xml:"LENGTH,attr"`
}

type stockRelease struct {
	Host   string       `xml:"HTTPHOST,attr"`
	Path   string       `xml:"URLPATH,attr"`
	Images []stockImage `xml:"IMAGE"`
}

// ErrStockDevice is a newest release that does not install on this model yet (ADR 0146).
var ErrStockDevice = errors.New("the newest release does not list this speaker's model")

type stockDevice struct {
	ID       string         `xml:"ID,attr"`
	Releases []stockRelease `xml:"HARDWARE>RELEASE"`
}

// Require every device in the normal feed to name just the package we hashed, and device,
// unless "", to be one of them.
func (m *Manager) checkedFeed(ctx context.Context, tag string, size int64, device string) (string, error) {
	const limit = 64 << 10

	path := Repo + "/releases/download/" + tag
	url := "https://github.com/" + path + "/soundtouch"

	body, _, err := m.get(ctx, m.client, url)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()

	var index struct {
		XMLName xml.Name      `xml:"INDEX"`
		Devices []stockDevice `xml:"DEVICE"`
	}

	data, err := io.ReadAll(io.LimitReader(body, limit))
	if err != nil || xml.Unmarshal(data, &index) != nil {
		return "", errStockFeed
	}

	name, _ := coreAsset(tag)

	expected := stockImage{Name: name, Size: size}
	entries, listed := 0, device == ""

	for _, dev := range index.Devices {
		listed = listed || strings.EqualFold(dev.ID, device)

		for _, entry := range dev.Releases {
			entries++

			if entry.Host != "https://github.com" || entry.Path != path ||
				len(entry.Images) != 1 || entry.Images[0] != expected {
				return "", errStockFeed
			}
		}
	}

	if entries == 0 {
		return "", errStockFeed
	}

	if !listed {
		return "", fmt.Errorf("%w (%s)", ErrStockDevice, device)
	}

	return url, nil
}
