// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package snapcontrol answers the Snapcast control protocol on the home network, read-only,
// while the speaker leads a group.
//
// The Snapcast app on Android shows its play button only while a TCP connection to the
// server's control port (the stream port + 1) is open, and asks Server.GetStatus over it to
// draw its list. snapserver's own control port stays on 127.0.0.1: it takes writes from
// anyone who reaches it. This stand-in on the speaker's LAN address parses every line
// itself and answers only Server.GetStatus and Server.GetRPCVersion. The status is built
// from the rows GET /api/multiroom gives, so it shows nothing that does not: no MAC, OS or
// architecture, and no client the API leaves out. Nothing a LAN client sends reaches
// snapserver. Playing does not need this port: the app's player connects to the stream port
// on its own, and needs no notifications or writes here.
package snapcontrol

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/safego"
)

// Port is snapserver's control port, the stream port + 1, where the app looks for it.
const Port = "1705"

// Limits on what one LAN client may cost the speaker.
const (
	maxConns    = 4
	maxPerHost  = 2
	maxHosts    = 64
	maxLine     = 4096
	maxRequests = 40 // lines per host; the app sends two for each request
	rateWindow  = 10 * time.Second
	idleTimeout = 5 * time.Minute
	writeWait   = 5 * time.Second
	rowsTimeout = 2 * time.Second
)

// streamID is the stream snapserver.conf names; every group plays it.
const streamID = "SoundTap"

// The protocol versions snapserver 0.35 gives: the stream's, the server's own, and the
// control protocol's (2.0.0).
const (
	streamProtocol  = 2
	serverProtocol  = 1
	controlProtocol = 1
	rpcMajor        = 2
)

// How long accept waits after a failed Accept before it tries again: acceptRetryFirst,
// then acceptRetryGrowth times the last wait, up to acceptRetryLast.
const (
	acceptRetryFirst  = 5 * time.Millisecond
	acceptRetryLast   = time.Second
	acceptRetryGrowth = 2
)

// JSON-RPC error codes.
const (
	codeParse    = -32700
	codeRequest  = -32600
	codeNoMethod = -32601
	codeInternal = -32603
)

// Rows gives what GET /api/multiroom gives.
type Rows func(ctx context.Context) ([]multiroom.Client, error)

// Server is the stand-in. Start and Stop follow whether the speaker leads.
type Server struct {
	rows Rows
	log  *slog.Logger

	mu      sync.Mutex
	ln      net.Listener
	conns   map[net.Conn]string // the host each open connection comes from
	budgets map[string]*budget  // requests per host, kept across reconnects
	hostOf  func(net.Addr) string
}

// budget counts one host's lines in its current rate window.
type budget struct {
	start time.Time
	spent int
}

// New returns a stand-in that answers from rows; it listens only after Start.
func New(rows Rows, log *slog.Logger) *Server {
	return &Server{
		rows: rows, log: log, conns: map[net.Conn]string{}, budgets: map[string]*budget{}, hostOf: remoteHost,
	}
}

// remoteHost is the address a connection comes from, without its port.
func remoteHost(addr net.Addr) string {
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}

	return host
}

// Listening reports whether the stand-in is up.
func (s *Server) Listening() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.ln != nil
}

// Start listens on addr (host:port) unless it already listens.
func (s *Server) Start(addr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.ln != nil {
		return nil
	}

	listener, err := new(net.ListenConfig).Listen(context.Background(), "tcp4", addr)
	if err != nil {
		return fmt.Errorf("snapcast control stand-in: %w", err)
	}

	s.ln = listener

	safego.Go("snapcontrol accept", func() { s.accept(listener) })

	return nil
}

// Stop closes the listener and every open connection.
func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.ln != nil {
		_ = s.ln.Close()
		s.ln = nil
	}

	for conn := range s.conns {
		_ = conn.Close()
	}
}

// Addr is where the stand-in listens, or nil.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.ln == nil {
		return nil
	}

	return s.ln.Addr()
}

// accept serves listener until Stop closes it. Any other Accept error (out of file
// descriptors, say) is waited out and tried again, as net/http does: returning would leave
// Listening true with nobody accepting until the speaker stops leading.
func (s *Server) accept(listener net.Listener) {
	var delay time.Duration

	for {
		conn, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}

		if err != nil {
			delay = min(max(acceptRetryGrowth*delay, acceptRetryFirst), acceptRetryLast)
			s.log.Warn("snapcast control stand-in: accept", "err", err, "retry", delay)
			time.Sleep(delay)

			continue
		}

		delay = 0

		host, ok := s.admit(conn)
		if !ok {
			_ = conn.Close()

			continue
		}

		safego.Go("snapcontrol serve", func() { s.serve(conn, host) })
	}
}

// admit counts conn in and returns its host, unless maxConns are open already or its
// host holds maxPerHost.
func (s *Server) admit(conn net.Conn) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	host := s.hostOf(conn.RemoteAddr())
	if len(s.conns) >= maxConns || s.ln == nil {
		return host, false
	}

	held := 0

	for _, other := range s.conns {
		if other == host {
			held++
		}
	}

	if held >= maxPerHost {
		return host, false
	}

	s.conns[conn] = host

	return host, true
}

// spend counts one line against host's budget and reports whether it is within it. The
// budget outlives the connection, so dialling again does not renew it.
func (s *Server) spend(host string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()

	if len(s.budgets) >= maxHosts {
		for name, old := range s.budgets {
			if now.Sub(old.start) > rateWindow {
				delete(s.budgets, name)
			}
		}
	}

	spent, ok := s.budgets[host]
	if !ok || now.Sub(spent.start) > rateWindow {
		spent = &budget{start: now, spent: 0}
		s.budgets[host] = spent
	}

	spent.spent++

	return spent.spent <= maxRequests
}

func (s *Server) serve(conn net.Conn, host string) {
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()

		_ = conn.Close()
	}()

	reader := bufio.NewReaderSize(conn, maxLine)

	for {
		_ = conn.SetReadDeadline(time.Now().Add(idleTimeout))

		line, err := reader.ReadSlice('\n')
		if err != nil {
			// A line longer than maxLine, the idle timeout, or the client gone.
			return
		}

		// Every line counts, empty ones too, or they would hold a connection open for free.
		if !s.spend(host) {
			s.log.Debug("snapcast control stand-in: too many requests", "remote", conn.RemoteAddr())

			return
		}

		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue // the app ends each request with "\r\n" and a line break of its own
		}

		reply := s.answer(line)
		if reply == nil {
			continue
		}

		_ = conn.SetWriteDeadline(time.Now().Add(writeWait))

		_, err = conn.Write(append(reply, '\r', '\n'))
		if err != nil {
			return
		}
	}
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	// The app logs data with every error it gets and fails to read one without it.
	Data string `json:"data"`
}

// answer is the reply to one request line, or nil for a notification (a request without
// an id), which gets none.
func (s *Server) answer(line []byte) []byte {
	if line[0] == '[' {
		return reply(nil, nil, &rpcError{codeRequest, "Invalid Request", "batches are not served"})
	}

	var req request

	err := json.Unmarshal(line, &req)
	if err != nil {
		return reply(nil, nil, &rpcError{codeParse, "Parse error", "not JSON"})
	}

	reqID, valid := plainID(req.ID)
	if !valid {
		return reply(nil, nil, &rpcError{codeRequest, "Invalid Request", "id must be a number or a string"})
	}

	if reqID == nil {
		return nil
	}

	switch req.Method {
	case "Server.GetStatus":
		ctx, cancel := context.WithTimeout(context.Background(), rowsTimeout)
		defer cancel()

		rows, err := s.rows(ctx)
		if err != nil {
			s.log.Debug("snapcast control stand-in: status", "err", err)

			return reply(reqID, nil, &rpcError{codeInternal, "Internal error", "status unavailable"})
		}

		return reply(reqID, map[string]any{"server": status(rows, time.Now())}, nil)
	case "Server.GetRPCVersion":
		return reply(reqID, map[string]int{"major": rpcMajor, "minor": 0, "patch": 0}, nil)
	default:
		return reply(reqID, nil, &rpcError{codeNoMethod, "Method not found", "read-only"})
	}
}

// plainID is a request's id if it is a number or a string, nil when absent, and false for
// anything else: only those are echoed back.
func plainID(raw json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 {
		return nil, true
	}

	var value any

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	if dec.Decode(&value) != nil {
		return nil, false
	}

	switch value.(type) {
	case json.Number, string:
		return raw, true
	default:
		return nil, false
	}
}

func reply(reqID json.RawMessage, result any, failed *rpcError) []byte {
	out := map[string]any{"jsonrpc": "2.0", "id": nil}
	if reqID != nil {
		out["id"] = reqID
	}

	if failed != nil {
		out["error"] = failed
	} else {
		out["result"] = result
	}

	b, err := json.Marshal(out)
	if err != nil {
		return nil
	}

	return b
}

type snapHost struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

type snapVolume struct {
	Percent int  `json:"percent"`
	Muted   bool `json:"muted"`
}

type snapConfig struct {
	Name     string     `json:"name"`
	Latency  int        `json:"latency"`
	Instance int        `json:"instance"`
	Volume   snapVolume `json:"volume"`
}

type snapSoftware struct {
	Name            string `json:"name"`
	Version         string `json:"version"`
	ProtocolVersion int    `json:"protocolVersion"`
}

type snapLastSeen struct {
	Sec  int64 `json:"sec"`
	Usec int64 `json:"usec"`
}

type snapClient struct {
	ID         string       `json:"id"`
	Connected  bool         `json:"connected"`
	Host       snapHost     `json:"host"`
	Snapclient snapSoftware `json:"snapclient"`
	Config     snapConfig   `json:"config"`
	LastSeen   snapLastSeen `json:"lastSeen"`
}

type snapGroup struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	StreamID string       `json:"stream_id"`
	Muted    bool         `json:"muted"`
	Clients  []snapClient `json:"clients"`
}

type snapServer struct {
	Host       snapHost       `json:"host"`
	Snapserver snapServerInfo `json:"snapserver"`
}

type snapServerInfo struct {
	snapSoftware

	ControlProtocolVersion int `json:"controlProtocolVersion"`
}

type snapURI struct {
	Raw      string            `json:"raw"`
	Scheme   string            `json:"scheme"`
	Host     string            `json:"host"`
	Path     string            `json:"path"`
	Fragment string            `json:"fragment"`
	Query    map[string]string `json:"query"`
}

type snapStream struct {
	ID     string  `json:"id"`
	Status string  `json:"status"`
	URI    snapURI `json:"uri"`
}

type snapStatus struct {
	Groups  []snapGroup  `json:"groups"`
	Server  snapServer   `json:"server"`
	Streams []snapStream `json:"streams"`
}

// status is Server.GetStatus's server object, built from the API's rows: every field the
// app reads, those the API does not give left empty.
func status(rows []multiroom.Client, now time.Time) snapStatus {
	var out snapStatus

	out.Groups = []snapGroup{}
	byID := map[string]int{}

	for i := range rows {
		row := &rows[i]

		index, seen := byID[row.GroupID]
		if !seen {
			index = len(out.Groups)
			byID[row.GroupID] = index
			out.Groups = append(out.Groups, snapGroup{
				ID: row.GroupID, Name: "", StreamID: streamID, Muted: false, Clients: []snapClient{},
			})
		}

		out.Groups[index].Clients = append(out.Groups[index].Clients, client(row, now))
	}

	out.Server.Snapserver.Name = "Snapserver"
	out.Server.Snapserver.ProtocolVersion = serverProtocol
	out.Server.Snapserver.ControlProtocolVersion = controlProtocol
	out.Streams = []snapStream{{
		ID: streamID, Status: "playing",
		// The app fails on an empty query.
		URI: snapURI{
			Raw: "", Scheme: "pipe", Host: "", Path: "", Fragment: "", Query: map[string]string{"name": streamID},
		},
	}}

	return out
}

func client(row *multiroom.Client, now time.Time) snapClient {
	seen := now.Unix()
	if !row.Connected {
		seen -= int64(row.LastSeenAgo)
	}

	return snapClient{
		ID:         row.ID,
		Connected:  row.Connected,
		Host:       snapHost{Name: row.Host, IP: row.IP, MAC: "", OS: "", Arch: ""},
		Snapclient: snapSoftware{Name: "", Version: "", ProtocolVersion: streamProtocol},
		Config: snapConfig{
			Name: row.Name, Latency: row.Latency, Instance: 1,
			Volume: snapVolume{Percent: row.Percent, Muted: row.Muted},
		},
		LastSeen: snapLastSeen{Sec: seen, Usec: 0},
	}
}
