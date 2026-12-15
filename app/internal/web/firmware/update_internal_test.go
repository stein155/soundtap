// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build integration

package firmware

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/release"
	"github.com/stein155/soundtap/app/internal/update"
)

type releaseSource struct {
	files    map[string]string
	requests []string
	offline  bool
}

func (s *releaseSource) RoundTrip(req *http.Request) (*http.Response, error) {
	path := req.URL.Host + req.URL.Path

	s.requests = append(s.requests, path)
	if s.offline {
		return nil, errGitHubDown
	}

	body, ok := s.files[path]

	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}

	return &http.Response{
		StatusCode: status, Body: io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)), Request: req,
	}, nil
}

// Run with go test -tags integration ./internal/web/firmware.
func TestBuiltInUpdate(t *testing.T) {
	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	const (
		running = "0.1.0-alpha.32"
		newer   = "0.1.0-alpha.33"
		api     = "api.github.com/repos/" + update.Repo + "/releases"
	)

	keys, key := testKeys(t)
	_, stranger := testKeys(t)
	pkg := universalST10Package(t)
	digest := sha256.Sum256(pkg)

	//nolint:paralleltest // Firmware mode uses the process environment.
	for _, scenario := range []struct {
		name, version string
	}{
		{"alpha", newer},
		{"stable", "0.1.0"},
		{"equal", running},
		{"older", "0.1.0-alpha.31"},
		{"wrong key", newer},
		{"missing signature", newer},
		{"clock unset", newer},
		{"offline", newer},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			asset := "github.com/" + update.Repo + "/releases/download/v" + scenario.version +
				"/SoundTap-" + scenario.version + ".stu"
			feed := fmt.Sprintf(`[
				{"tag_name":"v0.3.0","draft":true},
				{"tag_name":"v0.2.0","body":"Notes\nWithdrawn: broken"},
				{"tag_name":"v%s","prerelease":%t}
			]`, scenario.version, strings.Contains(scenario.version, "-alpha."))
			source := &releaseSource{
				files:    map[string]string{api: feed, asset: string(pkg)},
				requests: nil, offline: scenario.name == "offline",
			}

			signer := key
			if scenario.name == "wrong key" {
				signer = stranger
			}

			if scenario.name != "missing signature" {
				source.files[asset+".sig"] = signed(t, signer, release.KindCore,
					release.ProfileProduction, scenario.version, digest[:])
			}

			mgr := update.New(running, slog.New(slog.DiscardHandler))
			mgr.SetTestSource(source, keys, scenario.name != "clock unset")

			nand := newFakeFlash()
			handler := wlaInstallServer(t, nand, "root=ubi0:rootfs ubi.mtd=9,2048")
			handler.firmwareModel = func() (string, error) { return "st10", nil }
			handler.releaseKeys, handler.osVersionFile = keys, runningVersionFile(t, running)
			rec := httptest.NewRecorder()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if scenario.name == "clock unset" {
				cancel()
			}

			err := handler.InstallStream(ctx, rec, func() (io.ReadCloser, int64, string, error) {
				download, openErr := mgr.OpenCore(ctx, running)

				if len(nand.cmds) != 0 {
					t.Fatal("flash commands before the download opened")
				}

				//nolint:wrapcheck // Preserve the download error.
				return download.Body, download.Size, download.Signature, openErr
			})
			want := make([]string, 1, 3)
			want[0] = api

			switch scenario.name {
			case "alpha", "stable":
				want = append(want, asset+".sig", asset)

				if err != nil || rec.Code != http.StatusOK ||
					!strings.Contains(rec.Body.String(), `"installed":true`) ||
					!strings.Contains(strings.Join(nand.cmds, "\n"), "fw_setenv -c") {
					t.Fatalf("install: %v, %d %s", err, rec.Code, rec.Body)
				}
			case "clock unset":
				want = want[:0]

				if !errors.Is(err, update.ErrClockNotSet) {
					t.Fatalf("clock: %v", err)
				}
			case "offline":
				if !errors.Is(err, errGitHubDown) || !strings.Contains(err.Error(), "api.github.com") {
					t.Fatalf("offline: %v", err)
				}
			case "older", "equal":
				if !errors.Is(err, update.ErrCoreCurrent) {
					t.Fatalf("current: %v", err)
				}
			default:
				want = append(want, asset+".sig")

				if err == nil {
					t.Fatal("accepted invalid signature")
				}
			}

			if !slices.Equal(source.requests, want) {
				t.Fatalf("requests %v, want %v", source.requests, want)
			}

			if err != nil && len(nand.cmds) != 0 {
				t.Fatal("flash commands after refusal")
			}
		})
	}
}
