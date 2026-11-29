// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stein155/soundtap/app/internal/web"
)

// pairedServer is a server whose press never comes, so a request passes only by a paired
// client's token. holds counts the requests that waited for the press.
func pairedServer(t *testing.T, dir string) (*web.Server, *atomic.Int32) {
	t.Helper()

	srv, _, _ := newServerAt(t, dir)

	holds := new(atomic.Int32)

	srv.ReconfigureForTest(func(o *web.Options) {
		o.Panel.Confirm = func(context.Context, string, string) error {
			holds.Add(1)

			return web.ErrNotConfirmed
		}
	})

	return srv, holds
}

// pair pairs a client through a server whose press always comes, over the same state dir,
// as the owner holding a key would.
func pair(t *testing.T, dir, name string) (string, string) {
	t.Helper()

	srv, _, _ := newServerAt(t, dir)

	var got struct{ ID, Token string }

	rec := do(t, srv.Handler(), "POST", "/api/pair", `{"name":"`+name+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}

	decodeBody(t, rec, &got)

	if len(got.ID) != 8 || len(got.Token) != 64 {
		t.Fatalf("pair answered %+v", got)
	}

	return got.ID, got.Token
}

func withToken(t *testing.T, handler http.Handler, method, target, token string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(`{"confirm":true}`))
	req.Host = "127.0.0.1:8000"
	req.Header.Set(web.ClientTokenHeader, token)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec
}

func TestAPairedClientSkipsThePress(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	clientID, token := pair(t, dir, "bench pi")
	srv, holds := pairedServer(t, dir) // a restart: the pairing comes back from the file
	handler := srv.Handler()

	if rec := withToken(t, handler, "POST", "/api/setup", token); rec.Code != http.StatusOK || holds.Load() != 0 {
		t.Fatalf("paired: %d %s, %d holds; want it through without one", rec.Code, rec.Body, holds.Load())
	}

	for _, wrong := range []string{"", strings.Repeat("0", 64), token[:63]} {
		if rec := withToken(t, handler, "POST", "/api/setup", wrong); rec.Code != http.StatusForbidden {
			t.Fatalf("token %q: %d, want the hold (403 when it never comes)", wrong, rec.Code)
		}
	}

	if holds.Load() != 3 {
		t.Fatalf("holds = %d; every unknown token waits for the press", holds.Load())
	}

	list := do(t, handler, "GET", "/api/pair", "").Body.String()
	if !strings.Contains(list, `"bench pi"`) || strings.Contains(list, token) || strings.Contains(list, "sha256") {
		t.Fatalf("list = %s; want the name and never the token or its hash", list)
	}

	// A client unpairs itself with its own token; after that the token waits again.
	if rec := withToken(t, handler, "DELETE", "/api/pair/"+clientID, token); rec.Code != http.StatusOK {
		t.Fatalf("unpair: %d %s", rec.Code, rec.Body)
	}

	if rec := withToken(t, handler, "POST", "/api/setup", token); rec.Code != http.StatusForbidden {
		t.Fatalf("after unpair: %d, want the hold", rec.Code)
	}
}

func TestPairingNeedsThePress(t *testing.T) {
	t.Parallel()

	srv, holds := pairedServer(t, t.TempDir())
	handler := srv.Handler()

	if rec := do(t, handler, "POST", "/api/pair", `{"name":"x"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("pair without a press: %d %s", rec.Code, rec.Body)
	}

	if rec := do(t, handler, "DELETE", "/api/pair/0a1b2c3d", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("unpair without a press: %d %s", rec.Code, rec.Body)
	}

	if holds.Load() != 2 {
		t.Fatalf("holds = %d", holds.Load())
	}
}

func TestFactoryResetUnpairsEveryClient(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	_, token := pair(t, dir, "bench pi")

	srv, _, _ := newServerAt(t, dir)
	if rec := do(t, srv.Handler(), "POST", "/api/factory-reset", `{"confirm":true}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}

	after, _ := pairedServer(t, dir)
	if rec := withToken(t, after.Handler(), "POST", "/api/setup", token); rec.Code != http.StatusForbidden {
		t.Fatalf("token after a factory reset: %d, want the hold", rec.Code)
	}
}

func TestAtMostEightClients(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()

	for i := range 9 {
		rec := do(t, handler, "POST", "/api/pair", `{"name":"c"}`)
		if want := map[bool]int{true: http.StatusConflict, false: http.StatusOK}[i == 8]; rec.Code != want {
			t.Fatalf("client %d: %d, want %d", i+1, rec.Code, want)
		}
	}
}
