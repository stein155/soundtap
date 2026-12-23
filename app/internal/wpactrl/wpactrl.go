// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package wpactrl speaks wpa_supplicant's control interface: datagrams on the Unix socket
// wpa_supplicant keeps for each interface under its ctrl_interface directory
// (/var/run/wpa_supplicant/wlan0 on the speaker). A client binds a socket of its own, sends
// one command per datagram and gets one reply. After ATTACH the same socket also carries
// unsolicited events, each starting with "<level>", such as
// "<3>CTRL-EVENT-CONNECTED - Connection to … completed [id=0 id_str=]".
//
// This is what wpa_cli does with wpa_ctrl.c, in Go: soundtapd needs a handful of commands
// (STATUS, ADD_NETWORK, SET_NETWORK, ENABLE_NETWORK, SCAN_RESULTS, SIGNAL_POLL) and the event
// stream, so it neither forks wpa_cli nor carries a library for it (ADR 0115).
package wpactrl

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

// Dir is where wpa_supplicant keeps its control sockets on the speaker: the
// ctrl_interface soundtapd writes into its configuration.
const Dir = "/var/run/wpa_supplicant"

// ClientDir is where a client binds its own socket on the speaker. wpa_ctrl.c uses /tmp;
// /run/soundtap is soundtapd's and not writable by the media daemons' users.
const ClientDir = "/run/soundtap"

// DefaultTimeout bounds a request without a deadline of its own, as wpa_ctrl.c's 10 s.
const DefaultTimeout = 10 * time.Second

// maxDatagram is the largest reply read. SCAN_RESULTS with many networks is the longest;
// wpa_cli reads 4 KiB, wpa_supplicant replies up to its own 4 KiB buffer per command, and
// a bigger buffer costs nothing here.
const maxDatagram = 64 << 10

// eventQueue is how many events wait for the consumer before the next is dropped.
const eventQueue = 64

// scanColumns is the columns of a SCAN_RESULTS row: bssid, frequency, signal level, flags
// and ssid.
const scanColumns = 5

// ErrClosed is a request on a connection that is closed, or whose reader stopped.
var ErrClosed = errors.New("wpactrl: connection closed")

// errMultiLine is a command with a line break or NUL in it, which would reach
// wpa_supplicant as more than the one command asked for.
var errMultiLine = errors.New("wpactrl: command must be one line")

// errBadVariable is a SET_NETWORK variable name with a space or line break in it.
var errBadVariable = errors.New("wpactrl SET_NETWORK: bad variable name")

// replyError is a reply other than the one a command expects: the command's verb and the
// first line of what wpa_supplicant answered.
type replyError struct {
	verb  string
	reply string
}

func (e *replyError) Error() string { return "wpactrl " + e.verb + ": " + e.reply }

// Refused reports whether err is wpa_supplicant answering FAIL: it heard the command and
// turned it down, as a SET_NETWORK with a value its build does not know (PSK-SHA256 without
// support for it, a WEP key without CONFIG_WEP). A socket error or a timeout is not a refusal.
func Refused(err error) bool {
	var re *replyError

	return errors.As(err, &re) && strings.HasPrefix(re.reply, "FAIL")
}

// Event is one unsolicited message after ATTACH.
type Event struct {
	Level int    // the priority in <N>, MSG_INFO = 3
	Name  string // the first word, such as CTRL-EVENT-CONNECTED
	Text  string // the message without the <N> prefix
}

// Field returns the value of key=value in the event's text, unquoted when quoted, and
// whether it was there: CTRL-EVENT-SSID-TEMP-DISABLED's reason=WRONG_KEY, or [id=0].
func (e Event) Field(key string) (string, bool) {
	for w := range strings.FieldsSeq(strings.Trim(e.Text, "[]")) {
		w = strings.Trim(w, "[]")
		if value, ok := strings.CutPrefix(w, key+"="); ok {
			unquoted, err := strconv.Unquote(value)
			if err == nil {
				value = unquoted
			}

			return value, true
		}
	}

	return "", false
}

// ParseEvent reads "<3>CTRL-EVENT-…": ok is false for anything without the <N> prefix.
func ParseEvent(msg string) (Event, bool) {
	rest, prefixed := strings.CutPrefix(msg, "<")
	if !prefixed {
		return Event{}, false
	}

	num, text, closed := strings.Cut(rest, ">")

	level, err := strconv.Atoi(num)
	if !closed || err != nil {
		return Event{}, false
	}

	text = strings.TrimRight(text, "\n")
	name, _, _ := strings.Cut(text, " ")

	return Event{Level: level, Name: name, Text: text}, true
}

// Conn is one control connection. Requests are serialised; events arrive on Events once
// Attach succeeded.
type Conn struct {
	sock    *net.UnixConn
	local   string
	reqMu   sync.Mutex
	replies chan string
	events  chan Event
	done    chan struct{}
	closing atomic.Bool
	once    sync.Once
	// late counts the replies still owed to requests that gave up (reqMu's): one of those can
	// arrive while a later request waits, and is not its answer.
	late int
}

// clientSeq numbers this process's client sockets, so two connections never bind the same
// name.
var clientSeq atomic.Uint64 //nolint:gochecknoglobals // one sequence for every connection of the process

// Dial connects to the control socket at path, such as Dir+"/wlan0", from a socket of its
// own in clientDir (ClientDir on the speaker).
func Dial(path, clientDir string) (*Conn, error) {
	local := filepath.Join(clientDir, fmt.Sprintf("wpa_ctrl_%d-%d", os.Getpid(), clientSeq.Add(1)))
	_ = os.Remove(local) // a leftover of an earlier process with this pid

	sock, err := net.DialUnix("unixgram",
		&net.UnixAddr{Name: local, Net: "unixgram"}, &net.UnixAddr{Name: path, Net: "unixgram"})
	if err != nil {
		_ = os.Remove(local)

		return nil, fmt.Errorf("wpactrl: %w", err)
	}

	conn := &Conn{
		sock:    sock,
		local:   local,
		replies: make(chan string, 1),
		events:  make(chan Event, eventQueue),
		done:    make(chan struct{}),
	}
	safego.Go("wpactrl-read", conn.read)

	return conn, nil
}

// Events delivers what wpa_supplicant reports after Attach. It is closed with the
// connection.
func (c *Conn) Events() <-chan Event { return c.events }

// Request sends cmd and returns the reply as wpa_supplicant wrote it. A request waits for
// its reply until ctx ends, or DefaultTimeout without a deadline.
func (c *Conn) Request(ctx context.Context, cmd string) (string, error) {
	if strings.ContainsAny(cmd, "\n\x00") {
		return "", errMultiLine
	}

	c.reqMu.Lock()
	defer c.reqMu.Unlock()

	select { // a late reply to a request that gave up is not this one's
	case <-c.replies:
		c.late = max(c.late-1, 0)
	default:
	}

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}

	_, err := c.sock.Write([]byte(cmd))
	if err != nil {
		if c.closing.Load() {
			return "", ErrClosed
		}

		return "", fmt.Errorf("wpactrl %s: %w", verb(cmd), err)
	}

	for {
		select {
		case reply := <-c.replies:
			// While a reply is still owed, one that cannot answer cmd is that one. A late OK
			// for a command that also answers OK cannot be told apart; the next request that
			// reads its own reply after it settles the count.
			if c.late > 0 && !fits(cmd, reply) {
				c.late--

				continue
			}

			return reply, nil
		case <-c.done:
			return "", ErrClosed
		case <-ctx.Done():
			c.late = min(c.late+1, maxLate)

			return "", fmt.Errorf("wpactrl %s: %w", verb(cmd), ctx.Err())
		}
	}
}

// maxLate bounds the replies counted as owed: a supplicant that went away owes them for good.
const maxLate = 4

// fits reports whether reply can be wpa_supplicant's answer to cmd.
func fits(cmd, reply string) bool {
	answer := strings.TrimSpace(reply)

	switch verb(cmd) {
	case "PING":
		return answer == "PONG"
	case "STATUS":
		return strings.Contains(answer, "wpa_state=")
	case "ADD_NETWORK":
		_, err := strconv.Atoi(answer)

		return err == nil || strings.HasPrefix(answer, "FAIL")
	case "SCAN_RESULTS":
		return strings.HasPrefix(answer, "bssid")
	case "SIGNAL_POLL":
		return strings.Contains(answer, "RSSI=") || strings.HasPrefix(answer, "FAIL")
	default: // the commands that answer OK or FAIL
		return strings.HasPrefix(answer, "OK") || strings.HasPrefix(answer, "FAIL")
	}
}

// verb is the command's first word, so a key in SET_NETWORK never reaches an error text.
func verb(cmd string) string {
	v, _, _ := strings.Cut(cmd, " ")

	return v
}

// OK sends cmd and fails unless wpa_supplicant answered OK.
func (c *Conn) OK(ctx context.Context, cmd string) error {
	reply, err := c.Request(ctx, cmd)
	if err != nil {
		return err
	}

	if strings.TrimSpace(reply) != "OK" {
		return &replyError{verb: verb(cmd), reply: firstLine(reply)}
	}

	return nil
}

// Attach subscribes this connection to events.
func (c *Conn) Attach(ctx context.Context) error { return c.OK(ctx, "ATTACH") }

// Ping reports whether wpa_supplicant still answers. A datagram socket has no end of
// stream: a supplicant that went away shows only as a request without a reply.
func (c *Conn) Ping(ctx context.Context) bool {
	r, err := c.Request(ctx, "PING")

	return err == nil && strings.TrimSpace(r) == "PONG"
}

// Status is STATUS as key=value pairs: wpa_state, ssid, id, ip_address and the rest. The
// ssid is the name's bytes (DecodeSSID).
func (c *Conn) Status(ctx context.Context) (map[string]string, error) {
	r, err := c.Request(ctx, "STATUS")
	if err != nil {
		return nil, err
	}

	status := ParseKV(r)
	if ssid, ok := status["ssid"]; ok {
		status["ssid"] = DecodeSSID(ssid)
	}

	return status, nil
}

// AddNetwork creates an empty, disabled network block and returns its id.
func (c *Conn) AddNetwork(ctx context.Context) (int, error) {
	reply, err := c.Request(ctx, "ADD_NETWORK")
	if err != nil {
		return 0, err
	}

	id, err := strconv.Atoi(strings.TrimSpace(reply))
	if err != nil {
		return 0, &replyError{verb: "ADD_NETWORK", reply: firstLine(reply)}
	}

	return id, nil
}

// SetNetwork sets one variable of a network block. value is passed as wpa_supplicant's
// configuration syntax: a quoted string, or hex and numbers bare.
func (c *Conn) SetNetwork(ctx context.Context, id int, key, value string) error {
	if strings.ContainsAny(key, " \n") {
		return errBadVariable
	}

	return c.OK(ctx, fmt.Sprintf("SET_NETWORK %d %s %s", id, key, value))
}

// EnableNetwork lets wpa_supplicant pick network id, by priority, among the enabled ones.
func (c *Conn) EnableNetwork(ctx context.Context, id int) error {
	return c.OK(ctx, fmt.Sprintf("ENABLE_NETWORK %d", id))
}

// RemoveNetwork forgets network id.
func (c *Conn) RemoveNetwork(ctx context.Context, id int) error {
	return c.OK(ctx, fmt.Sprintf("REMOVE_NETWORK %d", id))
}

// NetworkIDs lists the network blocks loaded now whose SSID is ssid. LIST_NETWORKS prints an
// SSID escaped, so each block's ssid is read back with GET_NETWORK, which gives it quoted or,
// when it is not printable, as hex.
func (c *Conn) NetworkIDs(ctx context.Context, ssid []byte) ([]int, error) {
	list, err := c.Request(ctx, "LIST_NETWORKS")
	if err != nil {
		return nil, err
	}

	var ids []int

	for i, line := range strings.Split(list, "\n") {
		idText, _, _ := strings.Cut(line, "\t")

		netID, err := strconv.Atoi(strings.TrimSpace(idText))
		if i == 0 || err != nil {
			continue
		}

		got, err := c.Request(ctx, fmt.Sprintf("GET_NETWORK %d ssid", netID))
		if err != nil {
			return nil, err
		}

		if bytes.Equal(configBytes(strings.TrimSpace(got)), ssid) {
			ids = append(ids, netID)
		}
	}

	return ids, nil
}

// configBytes reads a value in wpa_supplicant's configuration syntax: a quoted string, or hex.
// Anything else (FAIL) reads as nil.
func configBytes(v string) []byte {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		return []byte(v[1 : len(v)-1])
	}

	b, err := hex.DecodeString(v)
	if err != nil {
		return nil
	}

	return b
}

// RemoveAllNetworks forgets every network block.
func (c *Conn) RemoveAllNetworks(ctx context.Context) error {
	return c.OK(ctx, "REMOVE_NETWORK all")
}

// BSS is one row of SCAN_RESULTS.
type BSS struct {
	BSSID  string
	Freq   int // MHz
	Signal int // dBm
	Flags  string
	SSID   string // the name's bytes, unescaped (DecodeSSID)
}

// ScanResults is the last scan's table.
func (c *Conn) ScanResults(ctx context.Context) ([]BSS, error) {
	r, err := c.Request(ctx, "SCAN_RESULTS")
	if err != nil {
		return nil, err
	}

	return ParseScanResults(r), nil
}

// ParseScanResults reads SCAN_RESULTS: a header, then bssid, frequency, signal level, flags
// and ssid separated by tabs. Spaces are part of an SSID and stay; its escapes are undone.
func ParseScanResults(out string) []BSS {
	var res []BSS

	for i, line := range strings.Split(out, "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}

		fields := strings.SplitN(strings.TrimRight(line, "\r"), "\t", scanColumns)
		if len(fields) < scanColumns {
			continue
		}

		freq, _ := strconv.Atoi(strings.TrimSpace(fields[1]))

		sig, err := strconv.Atoi(strings.TrimSpace(fields[2]))
		if err != nil {
			continue
		}

		res = append(res, BSS{BSSID: fields[0], Freq: freq, Signal: sig, Flags: fields[3], SSID: DecodeSSID(fields[4])})
	}

	return res
}

// hexEscapeLen is the length of a \xNN escape.
const hexEscapeLen = 4

// DecodeSSID undoes wpa_supplicant's printf_encode, which SCAN_RESULTS and STATUS print an
// SSID with: \" and \\ for a quote and a backslash, \e \n \r \t, and \xNN for any other byte
// outside printable ASCII. Without it a name such as "Stein’s iPhone" (a UTF-8 apostrophe) read as
// "Stein\xe2\x80\x99s iPhone" and never matched the saved network. An escape it does not know
// stays as it is.
func DecodeSSID(text string) string {
	if !strings.Contains(text, `\`) {
		return text
	}

	var out strings.Builder

	for pos := 0; pos < len(text); pos++ {
		if text[pos] != '\\' || pos+1 == len(text) {
			out.WriteByte(text[pos])

			continue
		}

		switch next := text[pos+1]; next {
		case '"', '\\':
			out.WriteByte(next)
		case 'e':
			out.WriteByte('\x1b')
		case 'n':
			out.WriteByte('\n')
		case 'r':
			out.WriteByte('\r')
		case 't':
			out.WriteByte('\t')
		case 'x':
			octet, err := hex.DecodeString(text[pos+2 : min(pos+hexEscapeLen, len(text))])
			if err != nil || len(octet) != 1 {
				out.WriteByte(text[pos])

				continue
			}

			out.WriteByte(octet[0])

			pos += 2
		default:
			out.WriteByte(text[pos])

			continue
		}

		pos++
	}

	return out.String()
}

// ParseKV reads key=value lines. Values keep inner spaces; leading indentation goes.
func ParseKV(out string) map[string]string {
	pairs := map[string]string{}

	for line := range strings.SplitSeq(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimLeft(strings.TrimRight(line, "\r"), " \t"), "=")
		if ok && k != "" {
			pairs[k] = v
		}
	}

	return pairs
}

// Close detaches and closes the connection and removes its socket file.
func (c *Conn) Close() error {
	var err error

	c.once.Do(func() {
		c.closing.Store(true)
		err = c.sock.Close()
		<-c.done
		_ = os.Remove(c.local)
	})

	if err != nil {
		return fmt.Errorf("wpactrl: %w", err)
	}

	return nil
}

// read sorts every datagram into a reply or an event until the socket closes. An event
// that finds Events full is dropped, as wpa_cli drops what it cannot print: the reader
// never blocks requests behind a slow consumer.
func (c *Conn) read() {
	defer close(c.done)
	defer close(c.events)

	buf := make([]byte, maxDatagram)
	for {
		n, err := c.sock.Read(buf)
		if err != nil {
			return
		}

		msg := string(buf[:n])
		if ev, ok := ParseEvent(msg); ok {
			select {
			case c.events <- ev:
			default:
			}

			continue
		}

		select {
		case c.replies <- msg:
		default: // nobody asked: a reply to a request that already gave up
		}
	}
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")

	return l
}
