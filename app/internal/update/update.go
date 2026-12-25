// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package update discovers signed SoundTap releases for the release installer.
package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/clocksync"
	"github.com/stein155/soundtap/app/internal/release"
	"github.com/stein155/soundtap/app/internal/safehttp"
)

// Repo is the GitHub repository releases come from.
const Repo = "stein155/soundtap"

// apiTimeout bounds one GitHub API lookup.
const apiTimeout = 12 * time.Second

var (
	errNotCoreRelease    = errors.New("is not a SoundTap release")
	errSignedAs          = errors.New("is signed as")
	errSignatureTooLarge = errors.New("signature too large")
)

// coreDownloadTimeout bounds a release package's download and install together, as the
// install lane bounds an upload (uploadReadTimeout in internal/web).
const coreDownloadTimeout = 20 * time.Minute

// Release is one GitHub release, as much of it as the updater needs.
type Release struct {
	TagName     string  `json:"tag_name"`
	Name        string  `json:"name"`
	Body        string  `json:"body"` // release notes, shown before the user confirms
	PublishedAt string  `json:"published_at"`
	Prerelease  bool    `json:"prerelease"`
	Draft       bool    `json:"draft"`
	Assets      []Asset `json:"assets"`
}

// Asset is a file of a release as GitHub lists it. Digest is "sha256:<hex>", which GitHub
// computes on upload; empty for a file uploaded before GitHub kept digests.
type Asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

// ErrNotUpdatable means this instance can't install a release (not an installed speaker).
var ErrNotUpdatable = errors.New("updates are only available on an installed speaker")

// ErrClockNotSet means NTP has not set the speaker's clock since this boot, so it does not
// ask GitHub yet. TLS checks a certificate against the clock: one restored from flash after
// a power cut fails the check with an error that says nothing useful, or, worse, passes a
// certificate that is no longer valid. The caller says so and asks again later.
var ErrClockNotSet = errors.New("the speaker's clock is not set yet")

// How long a release check waits for the clock's first sync, and how often it looks. A
// check soon after boot gets the sync that is about to land; a speaker without NTP gets
// ErrClockNotSet, not a request that hangs.
const (
	clockWait = 3 * time.Second
	clockPoll = 250 * time.Millisecond
)

// Manager discovers SoundTap updates. Create with New; safe for
// concurrent use.
type Manager struct {
	version string
	log     *slog.Logger
	client  *http.Client // GitHub API lookups, over an SSRF-safe transport
	core    CoreInstaller

	// The release list, kept for releasesTTL. GitHub allows 60 unauthenticated calls an
	// hour per public address, which every speaker in a house shares, and each settings
	// page asked again.
	relMu  sync.Mutex
	rels   []Release // every non-draft release
	relsAt time.Time
	// Release downloads: the package streams straight into the install, which writes NAND as
	// it goes, so the client may take as long as the install lane gives an upload.
	coreDownload *http.Client
	// clockSynced reports whether NTP has set the clock since boot (clocksync.Synced); a
	// field so the tests can give the signal.
	clockSynced func() bool
	// clockWait and clockPoll bound that wait; tests shorten them.
	clockWait, clockPoll time.Duration
	// keys verify the release signature.
	keys []string
}

const releasesTTL = 10 * time.Minute

// releasesPerPage is GitHub's largest page; releasePages pages hold every release.
// ponytail: 500 releases at most, raise releasePages when the repo nears that.
const (
	releasesPerPage = 100
	releasePages    = 5
)

// CoreInstaller supplies the running image and installs the offered release.
type CoreInstaller interface {
	CoreVersion() string
	InstallCore(ctx context.Context) error
}

// New builds a Manager for the running version.
func New(version string, log *slog.Logger) *Manager {
	return &Manager{
		version: version, log: log, client: &http.Client{Timeout: apiTimeout, Transport: safehttp.SafeTransport()},
		coreDownload: &http.Client{Timeout: coreDownloadTimeout, Transport: safehttp.SafeTransport()},
		clockSynced:  clocksync.Synced, clockWait: clockWait, clockPoll: clockPoll, keys: release.PublicKeys(),
	}
}

// SetCoreInstaller enables release updates.
func (m *Manager) SetCoreInstaller(core CoreInstaller) { m.core = core }

// Version returns the running version the Manager was built with.
func (m *Manager) Version() string { return m.version }

// Update modes, reported to the UI so it can say why release updates are off.
const (
	// ModeFirmware: soundtapd runs from a flashed SoundTap image.
	ModeFirmware = "firmware"
	// ModeUnmanaged: not an installed instance at all (a dev run, a container).
	ModeUnmanaged = "unmanaged"
)

// Mode reports how this instance is deployed, and so how it can be updated.
func (*Manager) Mode() string {
	if os.Getenv("SOUNDTAP_FIRMWARE") == "1" {
		return ModeFirmware
	}

	return ModeUnmanaged
}

// Updatable reports whether this speaker can install a release.
func (m *Manager) Updatable() bool { return m.Mode() == ModeFirmware && m.core != nil }

// UpdateInfo reports the running version, the latest available stable release, its
// release URL, and whether updating is possible here (only on an installed speaker).
// It backs the MQTT `update` entity so hubs can show an update notification.
// Off-speaker (not updatable) it reports latest == installed and skips the GitHub
// call, so no false update is offered.
//
//nolint:revive // function-result-limit: implements mqttbridge.Updater, whose five results are fixed
func (m *Manager) UpdateInfo(ctx context.Context) (string, string, string, bool, error) {
	if m.Mode() != ModeFirmware || m.core == nil {
		return m.version, m.version, "", false, nil
	}

	installed := m.core.CoreVersion()

	rel, err := m.LatestCore(ctx, installed)
	if err != nil {
		return installed, "", "", true, err
	}

	if rel == nil {
		return installed, installed, "", true, nil
	}

	tag := strings.TrimSpace(rel.TagName)
	latest, _ := tagVersion(tag)

	return installed, latest, "https://github.com/" + Repo + "/releases/tag/" + tag, true, nil
}

// UpdateToLatest installs the offered release.
func (m *Manager) UpdateToLatest(ctx context.Context) error {
	if m.Mode() != ModeFirmware || m.core == nil {
		return ErrNotUpdatable
	}

	err := m.core.InstallCore(ctx)
	if err != nil {
		return fmt.Errorf("install release: %w", err)
	}

	return nil
}

// offered is the prerelease rule of ADR 0140: a release is offered to every speaker, a
// prerelease (an X.Y.Z-alpha.N version, or one GitHub marks as a prerelease) only to a
// speaker that runs an alpha itself. A speaker on a release never moves onto an alpha by
// itself; one on an alpha moves on to newer alphas and to the release.
func offered(rel *Release, v, running release.Version) bool {
	return !rel.Prerelease && !v.Prerelease() || running.Prerelease()
}

// Releases returns the published releases used by the Updates page.
func (m *Manager) Releases(ctx context.Context) ([]Release, error) { return m.allReleases(ctx) }

// WithdrawnMarker opens the line of release notes that withdraws a release (RELEASING.md,
// "Withdrawing a release"): "Withdrawn: <reason>" at the start of a line.
const WithdrawnMarker = "Withdrawn:"

// Withdrawn reports whether the maintainer withdrew this release: a line of its notes
// starts with WithdrawnMarker. Generated notes never start a line with it: their
// changes are list items.
func (r *Release) Withdrawn() bool {
	for line := range strings.SplitSeq(r.Body, "\n") {
		if strings.HasPrefix(line, WithdrawnMarker) {
			return true
		}
	}

	return false
}

// ErrReleaseList means the check failed before a package could be selected.
var ErrReleaseList = errors.New("could not fetch the SoundTap release list")

// ErrCoreCurrent means no published release is newer than the running one.
var ErrCoreCurrent = errors.New("no newer SoundTap release")

// tagVersion is the version in a release tag: v<version>, or os-v<version> up to the
// 0.1.0-alpha.22 bridge.
func tagVersion(tag string) (string, bool) {
	number, ok := strings.CutPrefix(tag, "os-v")
	if !ok {
		number, ok = strings.CutPrefix(tag, "v")
	}

	return number, ok
}

// coreVersion parses a release tag (release.yml tags it from os/VERSION).
func coreVersion(tag string) (release.Version, bool) {
	number, ok := tagVersion(tag)
	if !ok {
		var none release.Version

		return none, false
	}

	return release.ParseVersion(number)
}

// coreAsset names the package a release carries: v1.2.3 has SoundTap-1.2.3.stu, and an
// os-v tag keeps the old filename for compatibility through 0.1.0-alpha.22.
func coreAsset(tag string) (string, bool) {
	if _, ok := coreVersion(tag); !ok {
		return "", false
	}

	if number, ok := strings.CutPrefix(tag, "os-v"); ok {
		return "SoundTap-Core-" + number + ".stu", true
	}

	return "SoundTap-" + strings.TrimPrefix(tag, "v") + ".stu", true
}

// LatestCore returns the highest release this speaker is offered (offered) if it is
// newer than running, the version in /etc/soundtap/os-version, and nil otherwise. A running
// version that is not one (a development image) is offered nothing: it has no line to move
// along.
func (m *Manager) LatestCore(ctx context.Context, running string) (*Release, error) {
	have, ok := release.ParseVersion(strings.TrimSpace(running))
	if !ok {
		return nil, nil //nolint:nilnil // no release and no error is "nothing newer", the doc's contract
	}

	all, err := m.allReleases(ctx)
	if err != nil {
		return nil, err
	}

	return newestOffered(all, have), nil
}

// CachedLatestCore is LatestCore from the release list already fetched: it never waits for
// the network, nor for a fetch under way. false when there is no fresh list to read
// (GET /api/checks, ADR 0157).
func (m *Manager) CachedLatestCore(running string) (*Release, bool) {
	have, ok := release.ParseVersion(strings.TrimSpace(running))
	if !ok {
		return nil, true
	}

	if !m.relMu.TryLock() {
		return nil, false
	}

	all, at := m.rels, m.relsAt
	m.relMu.Unlock()

	if all == nil || time.Since(at) >= releasesTTL {
		return nil, false
	}

	return newestOffered(all, have), true
}

// newestOffered is the highest release in all this speaker is offered that is newer than
// have; nil when there is none.
func newestOffered(all []Release, have release.Version) *Release {
	var (
		best  *Release
		bestV release.Version
	)

	for idx, rel := range all {
		candidate, ok := coreVersion(strings.TrimSpace(rel.TagName))
		if !ok || !offered(&all[idx], candidate, have) || candidate.Compare(have) <= 0 ||
			(best != nil && candidate.Compare(bestV) <= 0) {
			continue
		}

		best, bestV = &all[idx], candidate
	}

	return best
}

// CorePackage is a release on its way to the install lane: the package as a
// stream, never stored (the speaker has no room for it), with its <asset>.sig.
type CorePackage struct {
	Tag       string
	Body      io.ReadCloser
	Size      int64 // -1 when the server does not say
	Signature string
}

// sigMax bounds a .sig: one signed statement (ADR 0048).
const sigMax = release.SigMax

// OpenCore fetches the signature of the newest release that is newer than running
// and opens its package for reading. Only that release: an older one or Bose's firmware
// goes in through an upload, with its own confirmation (ADR 0048). The signature is
// checked by the install lane before the first byte is written. The caller closes Body.
func (m *Manager) OpenCore(ctx context.Context, running string) (CorePackage, error) {
	if m.Mode() != ModeFirmware {
		return CorePackage{}, ErrNotUpdatable
	}

	rel, err := m.LatestCore(ctx, running)
	if err != nil {
		if errors.Is(err, ErrClockNotSet) {
			return CorePackage{}, err
		}

		return CorePackage{}, fmt.Errorf("%w: %w", ErrReleaseList, err)
	}

	if rel == nil {
		return CorePackage{}, ErrCoreCurrent
	}

	return m.openTag(ctx, strings.TrimSpace(rel.TagName))
}

func (m *Manager) openTag(ctx context.Context, tag string) (CorePackage, error) {
	base, err := coreURL(tag)
	if err != nil {
		return CorePackage{}, err
	}

	sig, _, err := m.coreSignature(ctx, base, tag)
	if err != nil {
		return CorePackage{}, err
	}

	body, size, err := m.get(ctx, m.coreDownload, base)
	if err != nil {
		return CorePackage{}, err
	}

	return CorePackage{Tag: tag, Body: body, Size: size, Signature: sig}, nil
}

// coreURL is where release tag keeps its package.
func coreURL(tag string) (string, error) {
	asset, ok := coreAsset(tag)
	if !ok {
		return "", fmt.Errorf("release %q %w", tag, errNotCoreRelease)
	}

	return "https://github.com/" + Repo + "/releases/download/" + tag + "/" + asset, nil
}

// coreSignature fetches the signature of tag's package at base and checks it is that
// release's: kind core, production, the tag's version (ADR 0048). It gives the signature and
// its statement.
func (m *Manager) coreSignature(ctx context.Context, base, tag string) (string, release.Statement, error) {
	var none release.Statement

	sig, err := m.fetchSignature(ctx, base+".sig")
	if err != nil {
		status, isHTTP := errors.AsType[safehttp.HTTPStatusError](err)

		if errors.Is(err, errSignatureTooLarge) || (isHTTP && status.Status == http.StatusNotFound) {
			return "", none, fmt.Errorf("%w: %w", release.ErrSignatureInvalid, err)
		}

		return "", none, err
	}
	// The install lane verifies again and holds the digest to the bytes; this refuses,
	// before the download, a .sig that is not this release: kind core, production, the tag's
	// version (ADR 0048).
	statement, err := release.Verify(m.keys, sig, release.KindCore)
	if err != nil {
		return "", none, fmt.Errorf("%w for %s: %w", release.ErrSignatureInvalid, tag, err)
	}

	version, _ := tagVersion(tag)
	if statement.Profile != release.ProfileProduction || statement.Version != version {
		return "", none, fmt.Errorf("%w: %s %w %s %s",
			release.ErrSignatureInvalid, tag, errSignedAs, statement.Profile, statement.Version)
	}

	return sig, statement, nil
}

// clockSet waits up to m.clockWait for the clock's first NTP sync since boot and returns
// ErrClockNotSet if it does not come, or ctx ends first. Only on a speaker: anywhere else
// the host keeps its own clock and clock.sh never runs.
func (m *Manager) clockSet(ctx context.Context) error {
	if m.Mode() != ModeFirmware || m.clockSynced() {
		return nil
	}

	deadline := time.NewTimer(m.clockWait)
	defer deadline.Stop()

	poll := time.NewTicker(m.clockPoll)
	defer poll.Stop()

	for {
		select {
		case <-ctx.Done():
			return ErrClockNotSet
		case <-deadline.C:
			return ErrClockNotSet
		case <-poll.C:
			if m.clockSynced() {
				return nil
			}
		}
	}
}

// allReleases is the repo's releases that are neither drafts nor withdrawn, one GitHub
// call per releasesTTL for the app and system updates together. A withdrawn release is
// handled as if it were not there: never latest, never installed by its tag, never
// offered as an update. A speaker that already runs it stays on it, since nothing
// here moves a speaker back.
// Every GitHub contact starts here, so none is made before the clock is set; the wait
// is outside the lock.
func (m *Manager) allReleases(ctx context.Context) ([]Release, error) {
	err := m.clockSet(ctx)
	if err != nil {
		return nil, err
	}

	m.relMu.Lock()
	defer m.relMu.Unlock()

	if m.rels != nil && time.Since(m.relsAt) < releasesTTL {
		return m.rels, nil
	}

	kept := []Release{}

	// Page through: a speaker that reads only the first page loses the release it must
	// move to once enough newer ones follow it (the os-v bridge, 0.1.0-alpha.22).
	for page := 1; page <= releasePages; page++ {
		var rels []Release

		err = m.getJSON(ctx, fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=%d&page=%d",
			Repo, releasesPerPage, page), &rels)
		if err != nil {
			return nil, err
		}

		for _, rel := range rels {
			if !rel.Draft && !rel.Withdrawn() {
				kept = append(kept, rel)
			}
		}

		if len(rels) < releasesPerPage {
			break
		}
	}

	m.rels, m.relsAt = kept, time.Now()

	return kept, nil
}

func (m *Manager) getJSON(ctx context.Context, target string, out any) error {
	err := safehttp.GetJSON(ctx, m.client, "SoundTap/"+m.version, target, out)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", target, err)
	}

	return nil
}

func (m *Manager) fetchSignature(ctx context.Context, target string) (string, error) {
	body, _, err := m.get(ctx, m.client, target)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()

	sig, err := io.ReadAll(io.LimitReader(body, sigMax+1))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", target, err)
	}

	if len(sig) > sigMax {
		return "", fmt.Errorf("%s: %w", target, errSignatureTooLarge)
	}

	return strings.TrimSpace(string(sig)), nil
}

// get starts a GET whose status is 200 and returns its body and length (-1 when the
// server does not say); the caller closes the body.
func (m *Manager) get(ctx context.Context, client *http.Client, target string) (io.ReadCloser, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return nil, 0, fmt.Errorf("build request for %s: %w", target, err)
	}

	req.Header.Set("User-Agent", "SoundTap/"+m.version)

	resp, err := safehttp.Do(ctx, client, req)
	if err != nil {
		return nil, 0, fmt.Errorf("get %s: %w", target, err)
	}

	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()

		return nil, 0, safehttp.HTTPStatusError{URL: target, Status: resp.StatusCode}
	}

	return resp.Body, resp.ContentLength, nil
}
