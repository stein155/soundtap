// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

//go:build integration

package firmware_test

import (
	"crypto/ed25519"
	"crypto/sha256"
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
	"github.com/stein155/soundtap/app/internal/web"
	"github.com/stein155/soundtap/app/internal/web/firmware"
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
		return nil, io.ErrUnexpectedEOF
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

const (
	running = "0.1.0-alpha.32"
	newer   = "0.1.0-alpha.33"
	stable  = "0.1.0"
	api     = "api.github.com/repos/" + update.Repo + "/releases"
)

type updateCase struct {
	name, installed, version string
	status                   int
	message                  string
}

func (scenario updateCase) source(t *testing.T, fixture *firmware.UpdateFixture, asset string) *releaseSource {
	t.Helper()

	version, profile := scenario.version, release.ProfileProduction

	feed := fmt.Sprintf(`[
 {"tag_name":"v0.3.0","draft":true},
 {"tag_name":"v0.2.0","body":"Notes\nWithdrawn: broken"},
 {"tag_name":"v%s","prerelease":%t}`, version, strings.Contains(version, "-alpha."))
	if scenario.name == "both" || scenario.name == "stable speaker" {
		feed += `,{"tag_name":"v0.1.0-alpha.33","prerelease":true}`
	}

	digest := sha256.Sum256(fixture.Package)
	signer := fixture.Key

	switch scenario.name {
	case "wrong key":
		_, other, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}

		signer = other
	case "wrong version":
		version = stable
	case "wrong profile":
		profile = release.ProfileAlpha
	case "tampered":
		fixture.Tamper()
	default:
		// Use the matching production statement.
	}

	files := map[string]string{api: feed + "]", asset: string(fixture.Package)}

	if scenario.name == "missing package" {
		delete(files, asset)
	}

	if scenario.name != "missing signature" {
		sig, err := release.Sign(signer, release.Statement{
			Kind:    release.KindCore,
			Profile: profile, Version: version, Digest: digest[:],
		})
		if err != nil {
			t.Fatal(err)
		}

		files[asset+".sig"] = sig
	}

	return &releaseSource{files: files, requests: nil, offline: scenario.name == "offline"}
}

func TestBuiltInUpdate(t *testing.T) {
	t.Setenv("SOUNDTAP_FIRMWARE", "1")

	const (
		invalid   = "the SoundTap package signature could not be verified"
		installed = `"installed":true`
		current   = `"status":"current"`
	)
	//nolint:paralleltest // Firmware mode uses the process environment.
	for _, scenario := range []updateCase{
		{"alpha", running, newer, 200, installed},
		{"stable", running, stable, 200, installed},
		{"both", running, stable, 200, installed},
		{"stable speaker", "0.0.9", "0.0.9", 200, current},
		{"equal", running, running, 200, current},
		{"older", running, "0.1.0-alpha.31", 200, current},
		{"wrong key", running, newer, 403, invalid},
		{"wrong version", running, newer, 403, invalid},
		{"wrong profile", running, newer, 403, invalid},
		{"missing signature", running, newer, 403, invalid},
		{"tampered", running, newer, 403, invalid},
		{"clock unset", running, newer, 503, "clock_not_set"},
		{"missing package", running, newer, 502, "the SoundTap release could not be downloaded"},
		{"offline", running, newer, 502, "the SoundTap release list could not be fetched"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			asset := "github.com/" + update.Repo + "/releases/download/v" + scenario.version +
				"/SoundTap-" + scenario.version + ".stu"
			fixture := firmware.NewUpdateFixture(t, scenario.installed)
			source := scenario.source(t, fixture, asset)
			logger := slog.New(slog.DiscardHandler)
			mgr := update.New(scenario.installed, logger)
			mgr.SetTestSource(source, fixture.Keys, scenario.name != "clock unset")

			var opts web.Options

			opts.Log, opts.Home, opts.Update = logger, t.TempDir(), mgr
			server := web.New(opts)
			t.Cleanup(server.SetTestFirmware(fixture.Handler, fixture.VersionFile))
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/core-update",
				strings.NewReader(`{"confirm":true}`))
			req.Host = "localhost"
			rec := httptest.NewRecorder()
			server.Handler().ServeHTTP(rec, req)

			if rec.Code != scenario.status || !strings.Contains(rec.Body.String(), scenario.message) {
				t.Fatalf("got %d %s, want %d %q", rec.Code, rec.Body, scenario.status, scenario.message)
			}

			if scenario.status == http.StatusForbidden && !strings.Contains(rec.Body.String(), "signature_invalid") {
				t.Fatalf("missing signature error code: %s", rec.Body)
			}

			commands := strings.Join(fixture.Commands(), "\n")
			want := make([]string, 1, 3)
			want[0] = api

			switch scenario.name {
			case "alpha", "stable", "both":
				want = append(want, asset+".sig", asset)

				if !strings.Contains(commands, "fw_setenv -c") {
					t.Fatal("no slot selection")
				}
			case "wrong key", "wrong profile", "wrong version", "missing signature":
				want = append(want, asset+".sig")
			case "missing package":
				want = append(want, asset+".sig", asset)
			case "clock unset":
				want = want[:0]
			case "tampered":
				want = append(want, asset+".sig", asset)
				written := strings.Index(commands, "ubiformat /dev/mtd8")

				erased := strings.LastIndex(commands, "flash_erase /dev/mtd8 0 0")
				if written < 0 || erased < written || strings.Contains(commands, "fw_setenv") {
					t.Fatalf("expected spare slot cleanup: %s", commands)
				}
			default:
				// Current and offline responses only need the release list.
			}

			if scenario.message != installed && scenario.name != "tampered" && commands != "" {
				t.Fatalf("unexpected flash commands: %s", commands)
			}

			if !slices.Equal(source.requests, want) {
				t.Fatalf("requests %v, want %v", source.requests, want)
			}
		})
	}
}
