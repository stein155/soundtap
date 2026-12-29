// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/release"
)

// testManager runs on a clock NTP has set; TestReleaseCheckWaitsForTheClock takes it away.
func testManager(t *testing.T) *Manager {
	t.Helper()

	return syncedManager("app-v0.1.0")
}

func syncedManager(version string) *Manager {
	mgr := New(version, slog.New(slog.DiscardHandler))
	mgr.clockSynced = func() bool { return true }

	return mgr
}

// github serves a release list and the files under releases/download.
type github map[string]string

func (g github) RoundTrip(r *http.Request) (*http.Response, error) {
	key := r.URL.Path
	if strings.HasSuffix(key, "/releases") {
		key = "releases"
	}

	body, ok := g[key]

	code := 200
	if !ok {
		code = 404
	}

	return &http.Response{
		StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r,
	}, nil
}

func TestLatestCore(t *testing.T) {
	t.Parallel()

	rels := `[{"tag_name":"os-v0.1.9"},{"tag_name":"os-v0.3.0","prerelease":true},` +
		`{"tag_name":"os-v0.4.0","draft":true},` +
		`{"tag_name":"app-v9.0.0"},{"tag_name":"os-v0.2.0"},{"tag_name":"os-vbeta"},{"tag_name":"os-v0.1.10"}]`
	calls := 0
	hub := github{"releases": rels}
	mgr := testManager(t)

	mgr.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++

		return hub.RoundTrip(r)
	})}
	for _, tcase := range []struct{ running, want string }{
		{"0.1.0", "os-v0.2.0"},
		{"0.1.10", "os-v0.2.0"},
		{"0.2.0", ""}, // current
		{"0.2.1", ""}, // a newer image than any release
		{"dev", ""},   // a development image has no line to follow
		{" 0.1.9\n", "os-v0.2.0"},
	} {
		rel, err := mgr.LatestCore(context.Background(), tcase.running)

		got := ""
		if rel != nil {
			got = rel.TagName
		}

		if err != nil || got != tcase.want {
			t.Fatalf("running %q: LatestCore = %q, %v; want %q", tcase.running, got, err, tcase.want)
		}
	}

	_, err := mgr.Releases(context.Background())
	if err != nil || calls != 1 {
		t.Fatalf("the app and Core lanes asked GitHub %d times (%v), want once", calls, err)
	}
}

// errNoNetwork is what a test client answers where nothing may go out.
var errNoNetwork = errors.New("no network here")

// CachedLatestCore answers from the fetched list only: nothing before the first fetch, nothing
// while a fetch holds the list, nothing once it is stale, and never a call to GitHub.
func TestCachedLatestCore(t *testing.T) {
	t.Parallel()

	mgr := testManager(t)
	mgr.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("CachedLatestCore asked GitHub")

		return nil, errNoNetwork
	})}

	if rel, known := mgr.CachedLatestCore("0.1.0"); known || rel != nil {
		t.Fatalf("before any fetch: %v, %v", rel, known)
	}

	mgr.rels, mgr.relsAt = []Release{{TagName: "v0.1.0"}, {TagName: "v0.2.0"}}, time.Now()

	if rel, known := mgr.CachedLatestCore("0.1.0"); !known || rel == nil || rel.TagName != "v0.2.0" {
		t.Fatalf("fresh list: %v, %v", rel, known)
	}

	if rel, known := mgr.CachedLatestCore("0.2.0"); !known || rel != nil {
		t.Fatalf("up to date: %v, %v", rel, known)
	}

	mgr.relMu.Lock()
	rel, known := mgr.CachedLatestCore("0.1.0")
	mgr.relMu.Unlock()

	if known || rel != nil {
		t.Fatalf("while a fetch runs: %v, %v", rel, known)
	}

	mgr.relsAt = time.Now().Add(-releasesTTL)

	if rel, known := mgr.CachedLatestCore("0.1.0"); known || rel != nil {
		t.Fatalf("stale list: %v, %v", rel, known)
	}
}

// The 0.1.0-alpha.22 bridge: tags were os-v<version> with SoundTap-Core-<version>.stu up to
// it and are v<version> with SoundTap-<version>.stu after it; both lines are one line.
func TestTagsAcrossTheBridge(t *testing.T) {
	t.Parallel()

	for tag, want := range map[string]string{
		"os-v0.1.0-alpha.22": "SoundTap-Core-0.1.0-alpha.22.stu",
		"v0.1.0-alpha.23":    "SoundTap-0.1.0-alpha.23.stu",
		"v1.0.0":             "SoundTap-1.0.0.stu",
		"app-v1.0.0":         "",
		"vbeta":              "",
	} {
		if got, _ := coreAsset(tag); got != want {
			t.Errorf("coreAsset(%q) = %q, want %q", tag, got, want)
		}
	}

	mgr := syncedManager("dev")
	mgr.client = &http.Client{Transport: github{"releases": `[{"tag_name":"os-v0.1.0-alpha.22","prerelease":true},` +
		`{"tag_name":"v0.1.0-alpha.23","prerelease":true}]`}}

	rel, err := mgr.LatestCore(context.Background(), "0.1.0-alpha.22")
	if err != nil || rel == nil || rel.TagName != "v0.1.0-alpha.23" {
		t.Fatalf("LatestCore from the bridge = %+v, %v; want v0.1.0-alpha.23", rel, err)
	}
}

// The first stable release, with the tags as GitHub has them: an alpha speaker is offered
// 1.0.0, and a 1.0.0 speaker is never offered the alphas that follow it.
func TestFirstStableReleaseFromTheAlphas(t *testing.T) {
	t.Parallel()

	for _, tcase := range []struct{ running, releases, want string }{
		{"0.1.0-alpha.56", `[{"tag_name":"v1.0.0"},{"tag_name":"v0.1.0-alpha.56","prerelease":true},` +
			`{"tag_name":"os-v0.1.0-alpha.22","prerelease":true}]`, "v1.0.0"},
		{"0.1.0-alpha.22", `[{"tag_name":"v1.0.0"},{"tag_name":"os-v0.1.0-alpha.22","prerelease":true}]`, "v1.0.0"},
		{"1.0.0", `[{"tag_name":"v1.1.0-alpha.1","prerelease":true},{"tag_name":"v1.0.0"}]`, ""},
	} {
		mgr := syncedManager("dev")
		mgr.client = &http.Client{Transport: github{"releases": tcase.releases}}

		rel, err := mgr.LatestCore(context.Background(), tcase.running)

		got := ""
		if rel != nil {
			got = rel.TagName
		}

		if err != nil || got != tcase.want {
			t.Errorf("LatestCore(%s) = %q, %v; want %q", tcase.running, got, err, tcase.want)
		}
	}
}

// The release list is read page by page: the bridge stays in reach however many releases
// follow it.
func TestReleasesArePaged(t *testing.T) {
	t.Parallel()

	page := func(from, to int) string {
		rels := []string{}
		for n := from; n >= to; n-- {
			rels = append(rels, fmt.Sprintf(`{"tag_name":"v0.1.0-alpha.%d","draft":true}`, n))
		}

		return "[" + strings.Join(rels, ",") + "]"
	}
	pages := map[string]string{
		"1": page(200, 101),
		"2": `[{"tag_name":"os-v0.1.0-alpha.22","prerelease":true}]`,
	}
	mgr := syncedManager("dev")
	mgr.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := pages[r.URL.Query().Get("page")]

		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r,
		}, nil
	})}

	rel, err := mgr.LatestCore(context.Background(), "0.1.0-alpha.21")
	if err != nil || rel == nil || rel.TagName != "os-v0.1.0-alpha.22" {
		t.Fatalf("LatestCore past page 1 = %+v, %v; want os-v0.1.0-alpha.22", rel, err)
	}
}

// ADR 0140: a speaker on a release is never offered a prerelease; a speaker
// on an alpha is offered newer alphas and releases, the highest first. A prerelease is an
// X.Y.Z-alpha.N tag or one GitHub marks as a prerelease.
func TestPrereleasesOnlyForAlphaSpeakers(t *testing.T) {
	// The app: what the Updates page and Home Assistant offer, the running app when
	// nothing newer is.
	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	list := func(lane string, tags ...string) string {
		out := make([]string, 0, len(tags))

		for _, tag := range tags {
			pre, _ := strings.CutSuffix(tag, "*") // * marks GitHub's prerelease flag
			out = append(out, fmt.Sprintf(`{"tag_name":"%s-v%s","prerelease":%v}`, lane, pre, pre != tag))
		}

		return "[" + strings.Join(out, ",") + "]"
	}
	for _, tcase := range []struct {
		name, running string
		tags          []string
		want          string // the newer version offered, "" for none
	}{
		{"release: no alpha", "0.1.0", []string{"0.2.0-alpha.1*", "0.1.0", "0.1.0-alpha.2*"}, ""},
		{"release: the next release", "0.1.0", []string{"0.2.0-alpha.1*", "0.1.1", "0.1.0"}, "0.1.1"},
		{"release: an alpha GitHub does not flag", "0.1.0", []string{"0.2.0-alpha.1", "0.1.0"}, ""},
		{"release: a flagged release number", "0.1.0", []string{"0.2.0*", "0.1.0"}, ""},
		{"older release: no alpha", "0.0.9", []string{"0.1.0-alpha.2*", "0.1.0-alpha.1*"}, ""},
		{"alpha: the next alpha", "0.1.0-alpha.1", []string{"0.1.0-alpha.2*", "0.1.0-alpha.1*"}, "0.1.0-alpha.2"},
		{
			"alpha: the release after it", "0.1.0-alpha.2",
			[]string{"0.1.0", "0.1.0-alpha.2*", "0.1.0-alpha.1*"},
			"0.1.0",
		},
		{
			"alpha: the highest, alpha or release", "0.1.0-alpha.1",
			[]string{"0.2.0-alpha.1*", "0.1.0", "0.1.0-alpha.2*"},
			"0.2.0-alpha.1",
		},
		{
			"alpha: the release over its alphas", "0.1.0-alpha.1",
			[]string{"0.1.0-alpha.3*", "0.1.0", "0.1.0-alpha.2*"},
			"0.1.0",
		},
		{"alpha: nothing newer", "0.1.0-alpha.2", []string{"0.1.0-alpha.2*", "0.1.0-alpha.1*"}, ""},
	} {
		mgr := syncedManager("dev")
		mgr.client = &http.Client{Transport: github{"releases": list("os", tcase.tags...)}}
		rel, err := mgr.LatestCore(context.Background(), tcase.running)

		got := ""
		if rel != nil {
			got = strings.TrimPrefix(rel.TagName, "os-v")
		}

		if err != nil || got != tcase.want {
			t.Errorf("%s: LatestCore = %q, %v; want %q", tcase.name, got, err, tcase.want)
		}
	}
}

// A release whose notes carry a "Withdrawn:" line is handled as if it were not there, on
// both lanes: not latest, not installable by its tag, not offered as a Core update. A
// speaker that already runs it is not moved back (RELEASING.md, "Withdrawing a release").
func TestWithdrawnReleasesAreNotOffered(t *testing.T) {
	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	rels := `[{"tag_name":"app-v0.3.0","body":"Withdrawn: Spotify does not start\n\n## SoundTap app 0.3.0"},` +
		`{"tag_name":"os-v0.3.0","body":"## SoundTap 0.3.0\r\nWithdrawn: the ST20 loses Wi-Fi\r\n"},` +
		`{"tag_name":"app-v0.2.0","body":"## SoundTap app 0.2.0\n\n- docs: say what Withdrawn: means` +
		`\n Withdrawn: indented"},` +
		`{"tag_name":"os-v0.2.0","body":"## SoundTap 0.2.0"}]`

	mgr := testManager(t)

	mgr.client = &http.Client{Transport: github{"releases": rels}}
	for running, want := range map[string]string{"0.1.0": "os-v0.2.0", "0.2.0": "", "0.3.0": ""} {
		rel, err := mgr.LatestCore(context.Background(), running)

		got := ""
		if rel != nil {
			got = rel.TagName
		}

		if err != nil || got != want {
			t.Errorf("running Core %s: LatestCore = %q, %v; want %q", running, got, err, want)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenCore(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)

	keys := []string{base64.StdEncoding.EncodeToString(pub)}
	core := func(profile, version string) string {
		digest := sha256.Sum256([]byte("package bytes"))

		sig, err := release.Sign(priv, release.Statement{
			Kind: release.KindCore, Profile: profile, Version: version, Digest: digest[:],
		})
		if err != nil {
			t.Fatal(err)
		}

		return sig
	}
	// Keep the old asset name for compatibility with os-v feeds.
	asset := "/" + Repo + "/releases/download/os-v0.2.0/SoundTap-Core-0.2.0.stu"
	sig := core(release.ProfileProduction, "0.2.0")
	hub := github{
		"releases":     `[{"tag_name":"os-v0.2.0"},{"tag_name":"os-v0.1.0"}]`,
		asset:          "package bytes",
		asset + ".sig": sig + "\n",
	}
	mgr := testManager(t)
	mgr.keys = keys

	mgr.client, mgr.coreDownload = &http.Client{Transport: hub}, &http.Client{Transport: hub}

	_, err := mgr.OpenCore(context.Background(), "0.1.0")
	if !errors.Is(err, ErrNotUpdatable) {
		t.Fatalf("OpenCore off a speaker: %v, want ErrNotUpdatable", err)
	}

	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	const feedPath = "/" + Repo + "/releases/download/os-v0.2.0/soundtouch"

	const validFeed = `<INDEX><DEVICE><HARDWARE><RELEASE HTTPHOST="https://github.com"
 URLPATH="` + Repo + `/releases/download/os-v0.2.0"><IMAGE FILENAME="SoundTap-Core-0.2.0.stu" LENGTH="13"/>
 </RELEASE></HARDWARE></DEVICE></INDEX>`

	hub[feedPath] = validFeed

	feed, err := mgr.StockFeed(t.Context(), "", nil)
	if err != nil || feed != "https://github.com/"+Repo+"/releases/download/os-v0.2.0/soundtouch" {
		t.Fatalf("feed %q: %v", feed, err)
	}

	// A feed from before a model was in it: Bose's updater would find nothing there.
	_, err = mgr.StockFeed(t.Context(), "0x093B", nil)
	if !errors.Is(err, ErrStockDevice) {
		t.Fatalf("a feed without the speaker's device: %v, want ErrStockDevice", err)
	}

	hub[feedPath] = strings.Replace(validFeed, "<DEVICE>", `<DEVICE ID="0x093B">`, 1)

	_, err = mgr.StockFeed(t.Context(), "0x093B", nil)
	if err != nil {
		t.Fatalf("a feed with the speaker's device: %v", err)
	}

	hub[feedPath] = strings.ReplaceAll(validFeed, "https://github.com", "https://example.org")

	_, err = mgr.StockFeed(t.Context(), "", nil)
	if !errors.Is(err, errStockFeed) {
		t.Fatal("stock feed accepted a different origin")
	}

	hub[feedPath] = validFeed
	hub[asset] = "changed"

	_, err = mgr.StockFeed(t.Context(), "", nil)
	if err == nil {
		t.Fatal("stock feed accepted a different package")
	}

	hub[asset] = "package bytes"

	pkg, err := mgr.OpenCore(context.Background(), "0.1.0")
	if err != nil {
		t.Fatal(err)
	}

	body, _ := io.ReadAll(pkg.Body)

	_ = pkg.Body.Close()
	if pkg.Tag != "os-v0.2.0" || string(body) != "package bytes" || pkg.Signature != sig {
		t.Fatalf("OpenCore = %+v, body %q", pkg, body)
	}

	_, err = mgr.OpenCore(context.Background(), "0.2.0")
	if !errors.Is(err, ErrCoreCurrent) {
		t.Fatalf("OpenCore when current: %v, want ErrCoreCurrent", err)
	}

	// A .sig that is not this release's statement is not opened: the release lane is
	// production Core packages signed as the tag's version.
	appDigest := sha256.Sum256([]byte("package bytes"))

	app, _ := release.Sign(priv, release.Statement{
		Kind: release.KindApp, Profile: release.ProfileProduction, Version: "0.2.0", Digest: appDigest[:],
	})
	for name, bad := range map[string]string{
		"alpha":           core(release.ProfileAlpha, "0.2.0"),
		"another version": core(release.ProfileProduction, "0.3.0"),
		"stock":           core(release.ProfileProduction, "stock"),
		"an app":          app,
		"truncated":       sig[:strings.LastIndex(sig, " sig=")],
	} {
		hub[asset+".sig"] = bad

		_, err = mgr.OpenCore(context.Background(), "0.1.0")
		if err == nil {
			t.Errorf("%s: opened", name)
		}
	}

	// Without its signature a package is not opened at all.
	delete(hub, asset+".sig")

	_, err = mgr.OpenCore(context.Background(), "0.1.0")
	if err == nil {
		t.Fatal("a release without a .sig was opened")
	}

	hub[asset+".sig"] = strings.Repeat("x", sigMax+1)

	_, err = mgr.OpenCore(context.Background(), "0.1.0")
	if err == nil {
		t.Fatal("an oversized .sig was accepted")
	}

	// After the 0.1.0-alpha.22 bridge: a v tag with SoundTap-<version>.stu.
	next := "/" + Repo + "/releases/download/v0.3.0/SoundTap-0.3.0.stu"
	nextSig := core(release.ProfileProduction, "0.3.0")
	hub["releases"] = `[{"tag_name":"v0.3.0"},{"tag_name":"os-v0.2.0"}]`
	hub[next], hub[next+".sig"] = "package bytes", nextSig
	mgr.rels = nil

	pkg, err = mgr.OpenCore(context.Background(), "0.2.0")
	if err != nil {
		t.Fatal(err)
	}

	_ = pkg.Body.Close()
	if pkg.Tag != "v0.3.0" || pkg.Signature != nextSig {
		t.Fatalf("OpenCore of a v tag = %+v", pkg)
	}
}

// No release check asks GitHub before NTP has set the clock: TLS would check GitHub's
// certificate against a clock restored from flash. The wait is bounded, and a sync that
// lands during it lets the check go ahead.
func TestReleaseCheckWaitsForTheClock(t *testing.T) {
	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	var calls atomic.Int32

	hub := github{"releases": `[{"tag_name":"app-v0.2.0"},{"tag_name":"os-v0.2.0"}]`}
	mgr := testManager(t)
	mgr.clockWait, mgr.clockPoll = 100*time.Millisecond, time.Millisecond
	mgr.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)

		return hub.RoundTrip(r)
	})}
	// The fake signal: unset, until syncAfter asks have gone by.
	var asked, syncAfter atomic.Int32
	syncAfter.Store(1 << 30)

	mgr.clockSynced = func() bool { return asked.Add(1) > syncAfter.Load() }
	ctx := context.Background()

	start := time.Now()

	_, err := mgr.Releases(ctx)
	if !errors.Is(err, ErrClockNotSet) {
		t.Fatalf("Releases before the sync: %v, want ErrClockNotSet", err)
	}

	if waited := time.Since(start); waited < mgr.clockWait || waited > 5*time.Second {
		t.Fatalf("waited %v for the clock, want about %v", waited, mgr.clockWait)
	}

	_, err = mgr.OpenCore(ctx, "0.1.0")
	if !errors.Is(err, ErrClockNotSet) {
		t.Fatalf("OpenCore before the sync: %v, want ErrClockNotSet", err)
	}

	// A request that ends does not wait out the bound.
	mgr.clockWait = time.Hour
	gone, cancel := context.WithCancel(ctx)
	cancel()

	_, err = mgr.Releases(gone)
	if !errors.Is(err, ErrClockNotSet) {
		t.Fatalf("Latest for a request that ended: %v, want ErrClockNotSet", err)
	}

	if n := calls.Load(); n != 0 {
		t.Fatalf("asked GitHub %d times before the clock was set", n)
	}

	// The sync lands while the check waits: it goes ahead.
	syncAfter.Store(asked.Load() + 3)

	rels, err := mgr.Releases(ctx)
	if err != nil || len(rels) != 2 {
		t.Fatalf("releases after the sync = %v, %v", rels, err)
	}

	if n := calls.Load(); n != 1 {
		t.Fatalf("asked GitHub %d times after the sync, want once", n)
	}
}

// Off a speaker nothing writes the sync marker and the host keeps its own clock.
func TestClockGateOnlyOnASpeaker(t *testing.T) {
	t.Parallel()

	mgr := testManager(t)
	mgr.clockSynced = func() bool { return false }

	mgr.client = &http.Client{Transport: github{"releases": `[{"tag_name":"app-v0.2.0"}]`}}

	rels, err := mgr.Releases(context.Background())
	if err != nil || len(rels) != 1 {
		t.Fatalf("releases off a speaker = %v, %v", rels, err)
	}
}

type fakeCore struct {
	version   string
	installed bool
}

func (f *fakeCore) CoreVersion() string { return f.version }
func (f *fakeCore) InstallCore(context.Context) error {
	f.installed = true

	return nil
}

func TestHomeAssistantFollowsCore(t *testing.T) {
	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	mgr := syncedManager("app-v0.1.0-alpha.20")
	core := &fakeCore{version: "0.1.0-alpha.20", installed: false}
	mgr.SetCoreInstaller(core)
	mgr.client = &http.Client{Transport: github{"releases": `[{"tag_name":"app-v9.0.0"},{"tag_name":"os-v1.0.0"}]`}}
	installed, latest, url, updatable, err := mgr.UpdateInfo(context.Background())

	if err != nil || installed != core.version || latest != "1.0.0" || !updatable ||
		!strings.HasSuffix(url, "/os-v1.0.0") {
		t.Fatalf("UpdateInfo = %q, %q, %q, %v, %v", installed, latest, url, updatable, err)
	}

	err = mgr.UpdateToLatest(context.Background())
	if err != nil || !core.installed {
		t.Fatalf("UpdateToLatest: installed %v, error %v", core.installed, err)
	}
}

// Add speaker sat at "Checking SoundTap" for 9.5 minutes on an ST20 that hashed the whole
// package over a slow download. With GitHub's digest of the package the check takes no
// download at all: here the package never finishes, and the check still ends at once.
func TestStockFeedUsesGitHubDigest(t *testing.T) {
	t.Parallel()

	pub, priv, _ := ed25519.GenerateKey(nil)
	digest := sha256.Sum256([]byte("package bytes"))
	other := sha256.Sum256([]byte("other bytes"))

	sig, err := release.Sign(priv, release.Statement{
		Kind: release.KindCore, Profile: release.ProfileProduction, Version: "0.2.0", Digest: digest[:],
	})
	if err != nil {
		t.Fatal(err)
	}

	const dir = "/" + Repo + "/releases/download/v0.2.0/"

	releases := func(name, digest string) string {
		return `[{"tag_name":"v0.2.0","assets":[{"name":"` + name + `","size":13,"digest":"` + digest + `"}]}]`
	}
	hub := github{
		dir + "SoundTap-0.2.0.stu":     "package bytes",
		dir + "SoundTap-0.2.0.stu.sig": sig,
		dir + "soundtouch": `<INDEX><DEVICE><HARDWARE><RELEASE HTTPHOST="https://github.com" URLPATH="` +
			Repo + `/releases/download/v0.2.0"><IMAGE FILENAME="SoundTap-0.2.0.stu" LENGTH="13"/>` +
			`</RELEASE></HARDWARE></DEVICE></INDEX>`,
	}

	var stall atomic.Bool

	downloads := atomic.Int32{}
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, ".stu") {
			downloads.Add(1)

			if stall.Load() {
				<-r.Context().Done()

				return nil, r.Context().Err()
			}
		}

		return hub.RoundTrip(r)
	})
	mgr := testManager(t)
	mgr.keys = []string{base64.StdEncoding.EncodeToString(pub)}
	mgr.client, mgr.coreDownload = &http.Client{Transport: transport}, &http.Client{Transport: transport}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	feedURL := "https://github.com" + dir + "soundtouch"
	check := func(name, digest string, progress func(int)) (string, error) {
		hub["releases"] = releases(name, digest)
		mgr.rels = nil

		downloads.Store(0)

		return mgr.StockFeed(ctx, "", progress)
	}

	stall.Store(true)

	shown := 0

	feed, err := check("SoundTap-0.2.0.stu", fmt.Sprintf("sha256:%x", digest), func(percent int) { shown = percent })
	if err != nil || feed != feedURL || shown != 100 || downloads.Load() != 0 {
		t.Fatalf("StockFeed = %q, %v, progress %d; want the feed at once", feed, err, shown)
	}

	for what, listed := range map[string]string{
		"another digest":     fmt.Sprintf("sha256:%x", other),
		"a malformed digest": "sha256:not-hex",
		"a short digest":     "sha256:abcd",
	} {
		_, err = check("SoundTap-0.2.0.stu", listed, nil)
		if !errors.Is(err, errStockDigest) || downloads.Load() != 0 {
			t.Fatalf("StockFeed with %s: %v after %d downloads; want errStockDigest", what, err, downloads.Load())
		}
	}

	// Without a sha256 digest of this package the package is hashed here, as before.
	stall.Store(false)

	for what, asset := range map[string][2]string{
		"a sha512 digest":          {"SoundTap-0.2.0.stu", fmt.Sprintf("sha512:%x", other)},
		"a digest of another file": {"SoundTap-0.2.0.stu.sig", fmt.Sprintf("sha256:%x", other)},
	} {
		feed, err = check(asset[0], asset[1], nil)
		if err != nil || feed != feedURL || downloads.Load() != 1 {
			t.Fatalf("StockFeed with %s: %q, %v after %d downloads; want the hashed feed",
				what, feed, err, downloads.Load())
		}
	}

	hub[dir+"SoundTap-0.2.0.stu"] = "changed bytes"

	_, err = check("SoundTap-0.2.0.stu", "", nil)
	if !errors.Is(err, errStockDigest) {
		t.Fatalf("StockFeed hashed another package: %v; want errStockDigest", err)
	}
}
