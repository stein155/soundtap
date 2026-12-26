// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

// What a receiver says no with.
var (
	// ErrRefused is a receiver that wants a password or pairing, which this sender has not.
	ErrRefused = errors.New("the receiver wants a password or pairing")
	// ErrBusy is a receiver that plays for another sender and does not give way.
	ErrBusy = errors.New("the receiver is in use")
	// ErrAnswer is any other answer than OK.
	ErrAnswer = errors.New("unexpected answer")
	// ErrClosed is a session that has ended.
	ErrClosed = errors.New("the session has ended")
	// errStatus is an ErrAnswer that is a status, not an answer that does not hold.
	errStatus = errors.New("status")
)

// Limits on what a receiver may make the speaker hold or wait for.
const (
	maxAnswer   = 64 << 10
	callTimeout = 5 * time.Second
)

// The status codes that have a meaning here.
const (
	statusOK          = 200
	statusPassword    = 401
	statusForbidden   = 403
	statusBusy        = 453
	statusNeedPairing = 470
)

// answer is one RTSP response.
type answer struct {
	status int
	header textproto.MIMEHeader
	body   []byte
}

// rtsp is the control connection to a receiver: one request at a time, each answered in
// order. A reader of its own takes the answers, so a receiver that hangs up, as it does when
// another sender takes it, is noticed at once and not at the next request.
type rtsp struct {
	conn net.Conn
	// common are the header lines every request carries.
	common string

	mu      sync.Mutex // one request and its answer at a time
	seq     int
	session string

	answers chan answer
	done    chan struct{}
	// err is why done closed; read only after done.
	err error
}

func newRTSP(conn net.Conn, common string) *rtsp {
	c := &rtsp{conn: conn, common: common, answers: make(chan answer, 1), done: make(chan struct{})}

	safego.Go("raop answers", c.read)

	return c
}

// read takes the receiver's answers until the connection ends.
func (c *rtsp) read() {
	limited := &io.LimitedReader{R: c.conn, N: maxAnswer}
	reader := bufio.NewReader(limited)

	for {
		limited.N = maxAnswer

		got, err := readAnswer(reader)
		if err != nil {
			c.err = err
			close(c.done)

			return
		}

		select {
		case c.answers <- got:
		default:
			// The answer waiting there is older: a request given up on, or one nobody
			// asked for. The newest is the one a caller may wait for. Only this loop
			// fills answers, so there is room after the drain.
			select {
			case <-c.answers:
			default:
			}

			c.answers <- got
		}
	}
}

// readAnswer reads one response: its status line, headers and body.
func readAnswer(reader *bufio.Reader) (answer, error) {
	text := textproto.NewReader(reader)

	line, err := text.ReadLine()
	if err != nil {
		return answer{}, fmt.Errorf("read answer: %w", err)
	}

	fields := strings.Fields(line)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "RTSP/") {
		return answer{}, fmt.Errorf("%w: %.40q", ErrAnswer, line)
	}

	status, err := strconv.Atoi(fields[1])
	if err != nil {
		return answer{}, fmt.Errorf("%w: %.40q", ErrAnswer, line)
	}

	header, err := text.ReadMIMEHeader()
	if err != nil {
		return answer{}, fmt.Errorf("read answer: %w", err)
	}

	size, _ := strconv.Atoi(header.Get("Content-Length"))
	if size < 0 || size > maxAnswer {
		return answer{}, fmt.Errorf("%w: a body of %d bytes", ErrAnswer, size)
	}

	body := make([]byte, size)

	_, err = io.ReadFull(reader, body)
	if err != nil {
		return answer{}, fmt.Errorf("read answer: %w", err)
	}

	return answer{status: status, header: header, body: body}, nil
}

// call sends one request and waits for its answer. header holds the request's own header
// lines, each ending in CRLF.
func (c *rtsp) call(ctx context.Context, method, target, header string, body []byte) (answer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	c.seq++

	header = c.common + header
	if c.session != "" {
		header += "Session: " + c.session + "\r\n"
	}

	_ = c.conn.SetWriteDeadline(time.Now().Add(callTimeout))

	_, err := c.conn.Write(request(method, target, c.seq, header, body))
	if err != nil {
		return answer{}, fmt.Errorf("%s: %w", method, err)
	}

	for {
		select {
		case got := <-c.answers:
			// The answer to a request that was given up on is not this one's.
			if got.header.Get("Cseq") != strconv.Itoa(c.seq) {
				continue
			}

			return got, check(method, got.status)
		case <-c.done:
			return answer{}, fmt.Errorf("%s: %w: %w", method, ErrClosed, c.err)
		case <-ctx.Done():
			return answer{}, fmt.Errorf("%s: %w", method, ctx.Err())
		}
	}
}

// request is one request as it is sent: header holds its header lines, each ending in CRLF.
func request(method, target string, seq int, header string, body []byte) []byte {
	var req strings.Builder

	fmt.Fprintf(&req, "%s %s RTSP/1.0\r\nCSeq: %d\r\n%s", method, target, seq, header)

	if len(body) > 0 {
		fmt.Fprintf(&req, "Content-Length: %d\r\n", len(body))
	}

	req.WriteString("\r\n")

	return append([]byte(req.String()), body...)
}

// check is the error status stands for, nil for OK.
func check(method string, status int) error {
	switch status {
	case statusOK:
		return nil
	case statusBusy:
		return fmt.Errorf("%s: %w", method, ErrBusy)
	case statusPassword, statusForbidden, statusNeedPairing:
		return fmt.Errorf("%s: status %d: %w", method, status, ErrRefused)
	default:
		return fmt.Errorf("%s: %w %d: %w", method, errStatus, status, ErrAnswer)
	}
}

// port is the value of key in a Transport header, such as server_port=6000.
func port(transport, key string) (uint16, bool) {
	for part := range strings.SplitSeq(transport, ";") {
		value, ok := strings.CutPrefix(strings.TrimSpace(part), key+"=")
		if !ok {
			continue
		}

		n, err := strconv.ParseUint(value, 10, 16)
		if err != nil || n == 0 {
			return 0, false
		}

		return uint16(n), true
	}

	return 0, false
}
