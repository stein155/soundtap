// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/web/apierror"
)

// JSON keys and values several answers share.
const (
	keyVersion    = "version"
	keyActive     = "active"
	statusPlaying = "playing"
)

// unreadable stands in the debug text for a file that could not be read.
const unreadable = "<unreadable>\n"

// Body size limits. A route takes the smallest that holds its largest valid body, and an
// answer read from a peer is bounded the same way.
const (
	tinyBody   = 1 << 10 // a few short fields
	smallBody  = 4 << 10 // a short object
	mediumBody = 8 << 10 // an object with free text, such as a track's title
)

// backendCallTimeout bounds one quick call into the speaker backend (now playing, volume,
// source).
const backendCallTimeout = 4 * time.Second

// maxVolume is the top of the speaker's 0-100 volume scale.
const maxVolume = 100

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) //nolint:errchkjson // the client may be gone; nothing left to tell it
}

// writeOK answers a request that needs nothing back but its success.
func writeOK(w http.ResponseWriter) { writeJSON(w, http.StatusOK, map[string]string{"status": "ok"}) }

// apiError is the API's one error shape (ADR 0091): {"error": "<message>", "code": "<code>"}
// as JSON, with a status that says whose fault it was -- 4xx the caller's, 5xx the
// speaker's -- and the code its status implies.
func apiError(w http.ResponseWriter, status int, msg string) {
	apierror.Write(w, status, apierror.ForStatus(status), msg)
}

// apiErrorCode is apiError with a code more precise than the status implies.
func apiErrorCode(w http.ResponseWriter, status int, code apierror.Code, msg string) {
	apierror.Write(w, status, code, msg)
}

// fail reports a failure on the speaker's side. The backend runs in this process, so
// that is a 500, not the 502 it used to be; a deadline is a 504. A peer or
// upstream that failed says 502 itself at the call site.
func (s *Server) fail(w http.ResponseWriter, msg string, err error) {
	code := http.StatusInternalServerError

	if err != nil {
		if errors.Is(err, context.Canceled) && requestGone(w) {
			// Nobody waits for this answer (a page reloaded, a probe that gave up while
			// the speaker boots): not the speaker failing.
			s.log.Debug(msg+": the client went away", "err", err.Error())
		} else {
			s.log.Warn(msg, "err", err.Error())
		}

		if errors.Is(err, context.DeadlineExceeded) {
			code = http.StatusGatewayTimeout
		}
		// The one cause the caller can act on: free space, or the next try fails the same.
		if errors.Is(err, syscall.ENOSPC) {
			code = http.StatusInsufficientStorage
			msg += ": the speaker's storage is full"
		}
	}

	apiError(w, code, msg)
}

// requestGone reports whether w answers a request whose client went away. Only the API's
// own writer knows (jsonRouterErrors); any other writer counts as a client still waiting.
func requestGone(w http.ResponseWriter) bool {
	p, ok := w.(*plainErrorWriter)

	return ok && p.gone()
}

// badRequest reports a client error (malformed body, missing field) as a 400,
// so callers can tell their own mistakes apart from speaker/upstream failures.
// A body over the route's limit is a 413, not a 400 (refuseBody).
func (s *Server) badRequest(w http.ResponseWriter, msg string, err error) {
	if err != nil {
		s.log.Warn(msg, "err", err.Error())
	}

	refuseBody(w, msg, err)
}

// refuseBody answers a body the handler will not take: 413 when it ran past its limit,
// otherwise 400 with msg. err may be nil.
func refuseBody(w http.ResponseWriter, msg string, err error) { apierror.RefuseBody(w, msg, err) }

// decodeJSON reads r's JSON body into v, at most limit bytes of it. A longer body fails
// with an *http.MaxBytesError, which badRequest and refuseBody answer with 413. Every
// handler that takes a JSON body reads it here, so none turns "too large" into a 400.
func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))

	return dec.Decode(v) //nolint:wrapcheck // callers test it with errors.As
}

// decodeJSONStrict is decodeJSON that refuses a field v does not have: a mistyped key is an
// error, not a silent no-op.
func decodeJSONStrict(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()

	return dec.Decode(v) //nolint:wrapcheck // callers test it with errors.As
}

// peerRoute is the route on the speaker itself that /api/devices/{id}/<rest> names. The API
// reference writes it short, "volume" for /api/volume; "api/volume", the only form before
// that, stays: the UI sends it, because the phone app also talks to speakers on older builds.
// Everything that judges a proxied request (the press, the CSRF check, the body limits) and
// the proxy itself read the route here, so the two forms cannot differ in what they allow.
func peerRoute(rest string) string {
	rest = strings.TrimLeft(rest, "/")
	if rest == "update" {
		return coreUpdatePath // a peer on an older build knows only this name; goes with it at 1.0
	}

	if strings.HasPrefix(rest, "api/") {
		return "/" + rest
	}

	return "/api/" + rest
}

// routePath is the route a request is for: its own path, or for /api/devices/{id}/<rest>
// the peerRoute it is proxied to.
func routePath(path string) string {
	rest, ok := strings.CutPrefix(path, "/api/devices/")
	if !ok {
		return path
	}

	if i := strings.IndexByte(rest, '/'); i >= 0 {
		return peerRoute(rest[i:])
	}

	return path
}
