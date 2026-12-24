// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"sync"
	"time"
)

// The API reference: a small page that hands openapi.json to Scalar (MIT), which draws it.
// Both come from the speaker, so it works on a LAN with no internet. The spec is kept
// indented in the repo so it can be edited and reviewed, and served compacted.
var (
	//go:embed openapi.json
	openapiSource []byte
	//go:embed docs.html
	docsPage []byte
)

// docsScriptPath is where docs.html gets Scalar, docsScriptFile where the frontend build puts
// it in the UI bundle, already gzipped (app/frontend/scripts/docs-bundle.mjs).
const (
	docsScriptPath = "/api/docs/scalar.js"
	docsScriptFile = "docs/scalar.js.gz"
)

func (*Server) openapi(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(compactJSON(openapiSource))
}

func (*Server) docs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(docsPage)
}

// docsShort sends the address a person types to the reference.
func (*Server) docsShort(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/api/docs", http.StatusFound)
}

// docsScript serves GET /api/docs/scalar.js.
func (s *Server) docsScript(w http.ResponseWriter, r *http.Request) { s.docsJS.ServeHTTP(w, r) }

// packedScript is the build's docsScriptFile.
type packedScript struct {
	fs   fs.FS
	once sync.Once
	etag string
}

// ServeHTTP sends the script as it lies in the binary. The browser keeps it and asks each
// time whether it changed: it is 1.4 MB, which the ST20's own Wi-Fi takes many seconds over.
func (d *packedScript) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	file, err := d.fs.Open(docsScriptFile)
	if err != nil {
		apiError(w, http.StatusNotFound, "this build has no API reference script")

		return
	}

	defer func() { _ = file.Close() }()

	d.once.Do(func() { d.etag = contentTag(d.fs, docsScriptFile) })

	header := w.Header()
	header.Set("Content-Type", "text/javascript; charset=utf-8")
	header.Set("Cache-Control", "no-cache")
	header.Set("Vary", "Accept-Encoding")

	seeker, ok := file.(io.ReadSeeker)
	if ok && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		header.Set("Content-Encoding", "gzip")
		header.Set("ETag", d.etag)
		http.ServeContent(w, r, "", time.Time{}, seeker)

		return
	}

	plain, err := gzip.NewReader(file)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "the API reference script is damaged")

		return
	}

	_, _ = io.Copy(w, plain) //nolint:gosec // G110: our own build's file, embedded in this binary
}

// contentTag is an ETag of name's bytes, "" when it cannot be read.
func contentTag(fsys fs.FS, name string) string {
	file, err := fsys.Open(name)
	if err != nil {
		return ""
	}

	defer func() { _ = file.Close() }()

	sum := sha256.New()

	_, err = io.Copy(sum, file)
	if err != nil {
		return ""
	}

	return `"` + hex.EncodeToString(sum.Sum(nil)[:8]) + `"`
}

func compactJSON(b []byte) []byte {
	var out bytes.Buffer

	err := json.Compact(&out, b)
	if err != nil {
		panic("openapi.json: " + err.Error())
	}

	return out.Bytes()
}
