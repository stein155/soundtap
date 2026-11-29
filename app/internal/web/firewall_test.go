// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/web"
)

// A production speaker whose filter did not load says so in /api/health and in the
// support bundle (ADR 0113): the boot goes on unfiltered, and nothing else shows it.

// errNftFailed is what a failed nft run returns.
var errNftFailed = errors.New("exit status 1")

func TestHealthAndBundleReportMissingFirewall(t *testing.T) {
	t.Parallel()

	profile := filepath.Join(t.TempDir(), "profile")

	err := os.WriteFile(profile, []byte("production\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	failing := func(context.Context, string, ...string) ([]byte, error) {
		return nil, errNftFailed
	}
	srv, _, _ := newServerSrv(t)
	srv.ReconfigureForTest(func(o *web.Options) {
		o.Health.Firewall = web.NewFirewallCheck(profile, failing, slog.New(slog.DiscardHandler))
	})

	var got struct {
		Firewall string   `json:"firewall"`
		Warnings []string `json:"warnings"`
	}
	decodeBody(t, do(t, srv.Handler(), "GET", "/api/health", ""), &got)

	if got.Firewall != "missing" {
		t.Errorf("firewall = %q, want missing", got.Firewall)
	}

	if !slices.ContainsFunc(
		got.Warnings,
		func(w string) bool { return strings.Contains(w, "firewall is not loaded") },
	) {
		t.Errorf("no firewall warning in %q", got.Warnings)
	}

	body := do(t, srv.Handler(), "GET", "/api/debug", "").Body.String()
	if !strings.Contains(body, "firewall   : missing (nft: exit status 1)") {
		t.Errorf("the support bundle does not report the missing filter:\n%s", body)
	}
}

// Off-device nothing is wired: the field is there and says n/a, with no warning.
func TestHealthFirewallNotApplicableOffDevice(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	var got struct {
		Firewall string   `json:"firewall"`
		Warnings []string `json:"warnings"`
	}
	decodeBody(t, do(t, handler, "GET", "/api/health", ""), &got)

	if got.Firewall != "n/a" {
		t.Errorf("firewall = %q, want n/a", got.Firewall)
	}

	for _, w := range got.Warnings {
		if strings.Contains(w, "firewall") {
			t.Errorf("unexpected firewall warning %q", w)
		}
	}
}

// A production bundle lists the subnets the filter answers under its state, so the bench
// can compare them with the speaker's address on an image without a shell (ADR 0119).
func TestBundleListsTheFilterSubnets(t *testing.T) {
	t.Parallel()

	profile := filepath.Join(t.TempDir(), "profile")

	err := os.WriteFile(profile, []byte("production\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	nft := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if slices.Contains(args, "set") {
			return []byte("table inet filter {\n\tset lan_nets {\n\t\telements = { 192.168.1.0/24 }\n\t}\n}\n"), nil
		}

		return []byte("table inet filter {\n\tchain input {\n" +
			"\t\ttype filter hook input priority filter; policy drop;\n\t}\n}\n"), nil
	}
	srv, _, _ := newServerSrv(t)
	srv.ReconfigureForTest(func(o *web.Options) {
		o.Health.Firewall = web.NewFirewallCheck(profile, nft, slog.New(slog.DiscardHandler))
	})

	body := do(t, srv.Handler(), "GET", "/api/debug", "").Body.String()
	if !strings.Contains(body, "firewall   : loaded\nlan subnets: 192.168.1.0/24\n") {
		t.Errorf("the support bundle does not list the filter's subnets:\n%s", body)
	}
}

// Health exposes the loaded listing and LAN set for the production bench.
func TestHealthReportsFirewallDetails(t *testing.T) {
	t.Parallel()

	profile := filepath.Join(t.TempDir(), "profile")

	err := os.WriteFile(profile, []byte("production\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	nft := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if slices.Contains(args, "set") {
			return []byte("elements = { 192.168.1.0/24 }"), nil
		}

		// Stateless and terse: counters and set elements must not change the hash.
		if slices.Equal(args, []string{"-s", "-t", "list", "ruleset"}) {
			return []byte("ruleset"), nil
		}

		return []byte("policy drop;"), nil
	}
	srv, _, _ := newServerSrv(t)
	srv.ReconfigureForTest(func(o *web.Options) {
		o.Health.Firewall = web.NewFirewallCheck(profile, nft, slog.New(slog.DiscardHandler))
	})

	var got struct {
		Hash string   `json:"firewallRulesetSha256"`
		Nets []string `json:"firewallLanNets"`
	}
	decodeBody(t, do(t, srv.Handler(), "GET", "/api/health", ""), &got)

	sum := sha256.Sum256([]byte("ruleset"))
	if got.Hash != hex.EncodeToString(sum[:]) || !slices.Equal(got.Nets, []string{"192.168.1.0/24"}) {
		t.Fatalf("firewall details: %+v", got)
	}
}

// An empty set is observable; a failed read leaves the field absent.
func TestHealthDistinguishesEmptyFirewallSet(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		fail bool
		want string
	}{
		{"empty", false, `"firewallLanNets":[]`},
		{"failed", true, `"firewallLanNets"`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			profile := filepath.Join(t.TempDir(), "profile")

			err := os.WriteFile(profile, []byte("production\n"), 0o644)
			if err != nil {
				t.Fatal(err)
			}

			nft := func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if slices.Contains(args, "set") {
					if testCase.fail {
						return nil, os.ErrNotExist
					}

					return []byte("elements = { }"), nil
				}

				return []byte("policy drop;"), nil
			}
			srv, _, _ := newServerSrv(t)
			srv.ReconfigureForTest(func(o *web.Options) {
				o.Health.Firewall = web.NewFirewallCheck(profile, nft, slog.New(slog.DiscardHandler))
			})

			body := do(t, srv.Handler(), "GET", "/api/health", "").Body.String()
			if strings.Contains(body, testCase.want) == testCase.fail {
				t.Fatalf("unexpected response: %s", body)
			}
		})
	}
}
