// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package safehttp_test

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stein155/soundtap/app/internal/safehttp"
)

// loopbackTransport is SafeTransport as it is, except that it may dial the test server on
// loopback and trusts its certificate. Every request opens a new connection.
func loopbackTransport(server *httptest.Server) *http.Transport {
	transport := safehttp.SafeTransport()
	transport.DialContext = (&net.Dialer{}).DialContext
	transport.DisableKeepAlives = true

	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	transport.TLSClientConfig.RootCAs = roots

	return transport
}

// get fetches url on a new connection and returns that connection's TLS state.
func get(tb testing.TB, client *http.Client, url string) *tls.ConnectionState {
	tb.Helper()

	req, err := http.NewRequestWithContext(tb.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		tb.Fatal(err)
	}

	resp, err := client.Do(req)
	if err != nil {
		tb.Fatal(err)
	}

	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	return resp.TLS
}

// A second connection to a server resumes the TLS session of the first, so it does not
// verify the certificate chain again: the costly part of a handshake on the speaker, paid
// on every station title read and every lookup the pool had let go.
func TestSafeTransportResumesTLSSessions(t *testing.T) {
	t.Parallel()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	client := &http.Client{Transport: loopbackTransport(server)}

	if state := get(t, client, server.URL); state == nil || state.DidResume {
		t.Fatalf("first connection: TLS %+v, want a full handshake", state)
	}

	if state := get(t, client, server.URL); state == nil || !state.DidResume {
		t.Fatal("second connection did not resume the TLS session")
	}
}

// BenchmarkHandshake is one new https connection and a small GET, with a full handshake and
// with a resumed one. Client and server run in this process, so both sides' work is counted.
func BenchmarkHandshake(b *testing.B) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	full := loopbackTransport(server)
	full.TLSClientConfig.ClientSessionCache = nil

	for _, tc := range []struct {
		name      string
		transport *http.Transport
	}{{"full", full}, {"resumed", loopbackTransport(server)}} {
		b.Run(tc.name, func(b *testing.B) {
			client := &http.Client{Transport: tc.transport}
			get(b, client, server.URL)
			b.ReportAllocs()

			for b.Loop() {
				get(b, client, server.URL)
			}
		})
	}
}

// Each full handshake is logged with its host; a resumed one is not.
func TestNoteHandshakeNamesFullHandshakes(t *testing.T) {
	t.Parallel()

	var hosts []any

	note := safehttp.NoteHandshake(func(_ string, args ...any) { hosts = append(hosts, args[len(args)-1]) })

	for _, state := range []tls.ConnectionState{
		{ServerName: "i.scdn.co", DidResume: false},
		{ServerName: "i.scdn.co", DidResume: true},
		{ServerName: "api.github.com", DidResume: false},
	} {
		err := note(state)
		if err != nil {
			t.Fatal(err)
		}
	}

	if len(hosts) != 2 || hosts[0] != "i.scdn.co" || hosts[1] != "api.github.com" {
		t.Fatalf("logged %v, want the two full handshakes' hosts", hosts)
	}
}
