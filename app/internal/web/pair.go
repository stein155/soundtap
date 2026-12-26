// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

// ClientTokenHeader carries a paired API client's token. A request that holds one passes
// the hold on the speaker: the owner granted that once, with a press, when the client was
// paired (POST /api/pair). Browsers never get one (ADR 0055).
const ClientTokenHeader = "X-SoundTap-Client-Token" //nolint:gosec // a header name, not a credential

// pairPath pairs a new API client; pairPath+"/{id}" removes one.
const pairPath = "/api/pair"

// pairedClientsFile is where the paired clients live, in the state directory.
const pairedClientsFile = "paired-clients.json"

// Pairing limits: a client's token and id sizes, how many clients may be paired, how long
// a name may be, and how often lastUsed is written back (the NAND is spared the rest).
const (
	pairTokenBytes  = 32
	pairIDBytes     = 4
	pairMaxClients  = 8
	pairMaxName     = 64
	pairUsedEvery   = time.Minute
	pairedFileMode  = 0o600
	pairRequestBody = 1 << 10
)

// pairedClient is one stored entry. The token itself is never stored, only its SHA-256.
type pairedClient struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	SHA256   string    `json:"sha256"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"lastUsed"`
}

// pairedClientView is what GET /api/pair and the support bundle show of one: never the hash.
type pairedClientView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"lastUsed"`
}

// pairedClients is the store behind /api/pair. A file that cannot be read keeps it
// read-only: pairing is refused and no token passes, so a damaged file never lets a
// request skip the press.
type pairedClients struct {
	mu      sync.Mutex
	path    string
	clients []pairedClient
	loadErr error
	closed  bool // by a factory reset: the file is not written again
}

func openPairedClients(path string) *pairedClients {
	store := &pairedClients{path: path}
	store.loadErr = atomicjson.Load(path, &store.clients)

	if errors.Is(store.loadErr, atomicjson.ErrCorrupt) {
		store.clients = nil // a moved-aside file starts the list empty, and writes may follow
	}

	return store
}

// LoadErr is what opening the file found, for the support bundle.
func (pc *pairedClients) LoadErr() error {
	if pc == nil {
		return nil
	}

	pc.mu.Lock()
	defer pc.mu.Unlock()

	return pc.loadErr
}

func (pc *pairedClients) writable() error {
	if errors.Is(pc.loadErr, atomicjson.ErrUnreadable) {
		return pc.loadErr
	}

	return nil
}

func (pc *pairedClients) save() error {
	if pc.closed {
		return errPairsClosed
	}

	err := atomicjson.Write(pc.path, pc.clients, pairedFileMode)
	if err != nil {
		return fmt.Errorf("save paired clients: %w", err)
	}

	return nil
}

// errPairsClosed is a write after close.
var errPairsClosed = errors.New("paired clients closed for a factory reset")

// close stops every later write of the file, so a factory reset that removes it cannot have
// it written back (a lastUsed) before the restart, and no token passes any more.
func (pc *pairedClients) close() error {
	if pc == nil {
		return nil
	}

	pc.mu.Lock()
	defer pc.mu.Unlock()

	pc.clients, pc.closed = nil, true

	return nil
}

var errTooManyClients = errors.New("too many paired clients; remove one first")

// add pairs a client called name and returns its id and its token, which is never
// available again.
func (pc *pairedClients) add(name string, now time.Time) (string, string, error) {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	err := pc.writable()
	if err != nil {
		return "", "", err
	}

	if len(pc.clients) >= pairMaxClients {
		return "", "", errTooManyClients
	}

	token := make([]byte, pairTokenBytes)
	_, _ = rand.Read(token) // crypto/rand.Read never returns an error; it aborts the process instead

	var clientID string

	for clientID == "" || pc.index(clientID) >= 0 {
		raw := make([]byte, pairIDBytes)
		_, _ = rand.Read(raw)
		clientID = hex.EncodeToString(raw)
	}

	tokenHex := hex.EncodeToString(token)
	sum := sha256.Sum256([]byte(tokenHex))
	pc.clients = append(pc.clients, pairedClient{
		ID: clientID, Name: name, SHA256: hex.EncodeToString(sum[:]), Created: now,
	})

	err = pc.save()
	if err != nil {
		pc.clients = pc.clients[:len(pc.clients)-1]

		return "", "", err
	}

	return clientID, tokenHex, nil
}

func (pc *pairedClients) index(id string) int {
	return slices.IndexFunc(pc.clients, func(c pairedClient) bool { return c.ID == id })
}

// match returns the id of the client whose token this is, or "" for none. It compares
// every entry in constant time, and writes lastUsed back at most once a minute.
func (pc *pairedClients) match(token string, now time.Time) string {
	if pc == nil || token == "" {
		return ""
	}

	sum := sha256.Sum256([]byte(token))
	want := hex.EncodeToString(sum[:])

	pc.mu.Lock()
	defer pc.mu.Unlock()

	if pc.writable() != nil {
		return ""
	}

	found := -1

	for i := range pc.clients {
		if subtle.ConstantTimeCompare([]byte(pc.clients[i].SHA256), []byte(want)) == 1 {
			found = i
		}
	}

	if found < 0 {
		return ""
	}

	client := &pc.clients[found]
	if now.Sub(client.LastUsed) >= pairUsedEvery {
		client.LastUsed = now
		_ = pc.save() // lastUsed is a hint; a failed write must not refuse the request
	}

	return client.ID
}

// remove unpairs id and reports whether it was paired.
func (pc *pairedClients) remove(clientID string) (bool, error) {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	err := pc.writable()
	if err != nil {
		return false, err
	}

	index := pc.index(clientID)
	if index < 0 {
		return false, nil
	}

	gone := pc.clients[index]
	pc.clients = slices.Delete(pc.clients, index, index+1)

	err = pc.save()
	if err != nil {
		pc.clients = slices.Insert(pc.clients, index, gone)

		return false, err
	}

	return true, nil
}

// clear unpairs every client: a factory reset and a restore hand the speaker on.
func (pc *pairedClients) clear() error {
	if pc == nil {
		return nil
	}

	pc.mu.Lock()
	defer pc.mu.Unlock()

	pc.clients, pc.loadErr = nil, nil

	err := os.Remove(pc.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove paired clients: %w", err)
	}

	_ = atomicjson.RemoveQuarantine(pc.path)

	return nil
}

func (pc *pairedClients) list() []pairedClientView {
	views := []pairedClientView{}
	if pc == nil {
		return views
	}

	pc.mu.Lock()
	defer pc.mu.Unlock()

	for _, c := range pc.clients {
		views = append(views, pairedClientView{ID: c.ID, Name: c.Name, Created: c.Created, LastUsed: c.LastUsed})
	}

	return views
}

// pairClient serves POST /api/pair. The press in front of it (needsPress) is what grants
// the client its token.
func (s *Server) pairClient(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}

	err := decodeJSON(w, r, pairRequestBody, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > pairMaxName || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		s.badRequest(w, fmt.Sprintf("name must be 1 to %d characters", pairMaxName), nil)

		return
	}

	if s.pairs == nil {
		apiErrorCode(w, http.StatusServiceUnavailable, apierror.Unavailable, "pairing is not available")

		return
	}

	clientID, token, err := s.pairs.add(name, time.Now().UTC())
	if errors.Is(err, errTooManyClients) {
		apiErrorCode(w, http.StatusConflict, apierror.Conflict, err.Error())

		return
	}

	if err != nil {
		s.fail(w, "pairing failed", err)

		return
	}

	s.log.Info("client paired", "id", clientID, "name", name)
	writeJSON(w, http.StatusOK, map[string]string{"id": clientID, "token": token})
}

// listPairedClients serves GET /api/pair: never a token or its hash.
func (s *Server) listPairedClients(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"clients": s.pairs.list()})
}

// unpairClient serves DELETE /api/pair/{id}, behind a press or a paired client's token, so
// a client can unpair itself.
func (s *Server) unpairClient(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")

	if s.pairs == nil {
		apiErrorCode(w, http.StatusNotFound, apierror.NotFound, "no such paired client")

		return
	}

	removed, err := s.pairs.remove(clientID)
	if err != nil {
		s.fail(w, "unpairing failed", err)

		return
	}

	if !removed {
		apiErrorCode(w, http.StatusNotFound, apierror.NotFound, "no such paired client")

		return
	}

	s.log.Info("client unpaired", "id", clientID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// writeDebugPairedClients lists the paired clients by id and label, for the support
// bundle: a name is left out, as it often names its owner.
func (s *Server) writeDebugPairedClients(out *strings.Builder) {
	out.WriteString("\n== paired API clients ==\n")

	clients := s.pairs.list()
	if len(clients) == 0 {
		out.WriteString("none\n")
	}

	for index, client := range clients {
		used := "never"
		if !client.LastUsed.IsZero() {
			used = client.LastUsed.Format(time.RFC3339)
		}

		fmt.Fprintf(out, "%s %s paired %s, last used %s\n",
			client.ID, clientLabel(index), client.Created.Format(time.RFC3339), used)
	}
}
