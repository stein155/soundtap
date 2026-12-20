// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package readahead reads a live radio stream ahead of the decoder, in a bounded
// in-memory buffer, and reconnects on its own when the network stalls (ADR 0041).
//
// ffmpeg used to open the station itself. It is paced by the mixer, so only about
// 3 s of decoded audio sat between the Wi-Fi and the DAC, and a stall of 15 s made
// ffmpeg give up, reconnect, and receive the server's burst-on-connect again: silence
// first, then pieces repeated. Here the compressed stream is read into a queue of at
// most Limit bytes (about 30 s of audio) and ffmpeg is fed from it through stdin, so a
// stall shorter than the queue is inaudible and the burst fills the queue at once.
package readahead

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/safehttp"
)

// ErrNotDirect means the URL is not a plain, endless audio stream (HLS, a playlist, a
// file with a length, ICY's non-HTTP greeting...). The caller hands the URL to ffmpeg.
var ErrNotDirect = errors.New("readahead: not a plain audio stream")

// NotDirectError records the response the decoder must handle itself.
type NotDirectError struct {
	StatusCode    int
	ContentType   string
	ContentLength int64
}

func (e *NotDirectError) Error() string {
	return fmt.Sprintf("%s: status %d, type %q, length %d", ErrNotDirect, e.StatusCode, e.ContentType, e.ContentLength)
}

func (*NotDirectError) Unwrap() error { return ErrNotDirect }

// errIdle ends a session that received nothing for IdleTimeout.
var errIdle = errors.New("no data")

// errNoAnswer is a second connection that sent no response headers in probeTimeout.
var errNoAnswer = errors.New("no answer")

// Config holds the bounds. Zero values take the defaults below.
type Config struct {
	Client      *http.Client  // nil: the shared client, which keeps TLS sessions between stations
	Trace       *Timing       // when set, receives where the first connect spent its time
	Log         *slog.Logger  // the player's logger (comp=player)
	Limit       int           // queue bytes; default 1 MiB, ~30 s at 256 kbps
	IdleTimeout time.Duration // no byte for this long drops the connection; default 15 s
	MaxOutage   time.Duration // no byte for this long ends the stream (EOF); default 60 s
	BackoffMin  time.Duration // default 250 ms
	BackoffMax  time.Duration // default 5 s
	ScanWait    time.Duration // quiet time that ends a burst scan; default 500 ms
	ScanMax     time.Duration // longest a burst scan holds bytes back; default 2 s
	// DryAfter is how long the decoder waits on an empty queue before Dry is told;
	// default 2 s. Shorter gaps are a live stream's normal pace. The wait is longer
	// while the audio already handed out has not played yet (see lead).
	DryAfter time.Duration
	// Dry, when set, is called with true once the decoder has waited on an empty
	// queue past DryAfter and past the audio it still holds, and with false when audio
	// arrives again after that.
	Dry func(dry bool)
	// Target is how much audio the queue builds up before the decoder gets more after
	// a stall that ran dry, so the next stall is bridged; default 10 s. A live station
	// sends in real time after its connect burst, so the queue only gets ahead of the
	// decoder while the decoder waits.
	Target time.Duration
	// FillWait is how long the decoder waits for Target, at the start and after a stall
	// that ran dry; default 3 s. A station whose connect burst holds Target starts at
	// once; any other then waits on for MinLead.
	FillWait time.Duration
	// MinLead is how much audio the queue must hold once FillWait is out before the
	// decoder gets more, at the start and after a stall that ran dry; default 8 s, at
	// the station's icy-br, or at floorKbps without one. The whole wait ends MinLead
	// after it began, so a station that sends slower than that starts with less: the
	// floor is a wait, not a promise. A station's connect burst is sized in bytes, so at
	// 320 kbps it plus FillWait held about 3 s, and a 5 s stall ran dry (ST300,
	// 2026-12-06). Silence after a dry stall can last up to MinLead.
	MinLead time.Duration
	// MaxLead caps the audio counted as still playing downstream (see lead): what
	// ffmpeg's pipe and the Mixer's jitter buffer can hold; default 8 s. Without it, a
	// station sending more than its icy-br said would keep the count growing, and a
	// stall would never be reported dry.
	MaxLead time.Duration
	// StallAfter is how long a connection may send nothing before a second one is
	// opened beside it (see session); default 3 s.
	StallAfter time.Duration
}

const (
	chunkSize = 16 << 10
	// tailLen is the window that identifies where a reconnect's burst overlaps what was
	// already received. Compressed audio does not repeat 4 KiB by accident, except in
	// digital silence, where a wrong match is harmless.
	tailLen = 4 << 10
	// minScanTail is how much of the tail a reconnect needs before its burst is scanned.
	minScanTail = tailLen / 4
	// framesBuffered is how many chunks the socket reader may run ahead of the session.
	framesBuffered = 2
	// backoffFactor multiplies the wait between failed reconnects, up to BackoffMax.
	backoffFactor = 2
	// headerTimeout bounds the wait for a station's response headers.
	headerTimeout = 10 * time.Second
	// sessionCacheSize is how many stations' TLS sessions the shared client keeps.
	sessionCacheSize = 32
	// probeTimeout bounds a second connection's wait for response headers; a dropped
	// network makes a connect hang, and the next try should not wait behind it.
	probeTimeout = 3 * time.Second
	// probeEvery is how often a new second connection is tried while the first stays
	// silent, without waiting for the last try to end; at most maxTries are in flight.
	probeEvery = time.Second
	maxTries   = int(probeTimeout/probeEvery) + 1
	// queueCheck is how often a silent connection looks again for an empty queue.
	queueCheck = 500 * time.Millisecond
	// switchScanMax ends the tail scan of a connection that took over after a stall: a
	// burst that held the tail has shown it by then, and the queue is empty.
	switchScanMax = 500 * time.Millisecond
	// logGap is the silence on the connection worth a log line once data comes again.
	logGap = 2 * time.Second
)

// The defaults of Config.
const (
	defaultLimit       = 1 << 20
	defaultIdleTimeout = 15 * time.Second
	defaultMaxOutage   = 60 * time.Second
	defaultBackoffMin  = 250 * time.Millisecond
	defaultBackoffMax  = 5 * time.Second
	defaultScanWait    = 500 * time.Millisecond
	defaultScanMax     = 2 * time.Second
	defaultDryAfter    = 2 * time.Second
	defaultTarget      = 10 * time.Second
	defaultFillWait    = 3 * time.Second
	defaultMinLead     = 8 * time.Second
	defaultMaxLead     = 8 * time.Second
	defaultStallAfter  = 3 * time.Second
	// defaultKbps turns Target into bytes for a station that sends no icy-br header.
	defaultKbps = 128
	// floorKbps turns MinLead into bytes for such a station: the highest common radio
	// bit rate, so its floor holds at least MinLead whatever it sends.
	floorKbps = 320
	// minKbps and maxKbps bound an icy-br: a huge one overflowed the byte rate on the
	// 32-bit speakers. At 2000 kbps the 1 MiB queue still holds 4 s.
	minKbps = 8
	maxKbps = 2000
	// bytesPerKbit is a kilobit in bytes.
	bytesPerKbit = 1000 / 8
)

func (c *Config) defaults() {
	if c.Client == nil {
		c.Client = sharedClient
	}

	if c.Log == nil {
		c.Log = slog.Default().With("comp", "player")
	}

	for _, field := range []struct {
		value    *time.Duration
		fallback time.Duration
	}{
		{&c.IdleTimeout, defaultIdleTimeout},
		{&c.MaxOutage, defaultMaxOutage},
		{&c.BackoffMin, defaultBackoffMin},
		{&c.BackoffMax, defaultBackoffMax},
		{&c.ScanWait, defaultScanWait},
		{&c.ScanMax, defaultScanMax},
		{&c.DryAfter, defaultDryAfter},
		{&c.Target, defaultTarget},
		{&c.FillWait, defaultFillWait},
		{&c.MinLead, defaultMinLead},
		{&c.MaxLead, defaultMaxLead},
		{&c.StallAfter, defaultStallAfter},
	} {
		if *field.value <= 0 {
			*field.value = field.fallback
		}
	}

	if c.Limit <= 0 {
		c.Limit = defaultLimit
	}
}

// clientWith is the station client: public addresses only (safehttp), a bound on the
// response headers, and no overall timeout, because the body is a stream that never ends.
func clientWith(tlsCfg *tls.Config) *http.Client {
	transport := safehttp.SafeTransport()
	transport.ResponseHeaderTimeout = headerTimeout
	transport.TLSClientConfig = tlsCfg

	return &http.Client{Transport: transport}
}

// sharedClient resumes TLS sessions across connects: the ARMv7 handshake is the costly part
// of opening an https station, and a station's connection never goes back to the pool
// because its body does not end, so only the session cache carries over.
//
//nolint:gochecknoglobals // process-wide state: one TLS session cache for every station connect
var sharedClient = clientWith(&tls.Config{ClientSessionCache: tls.NewLRUClientSessionCache(sessionCacheSize)})

// Warm opens and drops one https connection to url, so its TLS session is cached for the
// next Open. Anything else is left alone.
func Warm(ctx context.Context, url string) {
	if !strings.HasPrefix(url, "https://") {
		return
	}

	stream := &Stream{
		cfg: Config{
			Client: sharedClient, Trace: nil, Log: nil, Limit: 0, IdleTimeout: 0, MaxOutage: 0,
			BackoffMin: 0, BackoffMax: 0, ScanWait: 0, ScanMax: 0, DryAfter: 0, Dry: nil,
			Target: 0, FillWait: 0, MinLead: 0, MaxLead: 0, StallAfter: 0,
		},
		url: url, cancel: nil, q: nil, tail: nil, target: 0, floor: 0, rate: 0, started: false,
		ahead: 0, aheadAt: time.Time{}, lastByte: time.Time{},
	}

	resp, err := stream.connect(ctx)
	if err == nil {
		_ = resp.Body.Close()
	}
}

// Timing is where connect time went, summed over redirect hops, in milliseconds.
type Timing struct{ DNS, TCP, TLS, TTFB int64 }

func (t *Timing) trace() *httptrace.ClientTrace {
	var start, dnsAt, tcpAt, tlsAt time.Time

	span := func(from time.Time, to *int64) {
		if !from.IsZero() {
			*to += time.Since(from).Milliseconds()
		}
	}

	return &httptrace.ClientTrace{
		DNSStart:             func(httptrace.DNSStartInfo) { dnsAt = time.Now() },
		DNSDone:              func(httptrace.DNSDoneInfo) { span(dnsAt, &t.DNS) },
		ConnectStart:         func(_, _ string) { tcpAt = time.Now() },
		ConnectDone:          func(_, _ string, _ error) { span(tcpAt, &t.TCP) },
		TLSHandshakeStart:    func() { tlsAt = time.Now() },
		TLSHandshakeDone:     func(_ tls.ConnectionState, _ error) { span(tlsAt, &t.TLS) },
		WroteRequest:         func(httptrace.WroteRequestInfo) { start = time.Now() },
		GotFirstResponseByte: func() { span(start, &t.TTFB) },
	}
}

// Stream is one station being read ahead. Close it when the decoder is done.
type Stream struct {
	cfg    Config
	url    string
	cancel context.CancelFunc
	q      *queue
	tail   []byte // last bytes handed to the queue, only touched by the fetch goroutine
	target int    // Target in bytes, at the station's bitrate
	floor  int    // MinLead in bytes, at the station's icy-br or floorKbps
	rate   int    // the station's bytes per second, at its icy-br or defaultKbps
	// started is set once the decoder asked for its first chunk (WriteTo's goroutine only).
	started bool
	// ahead is the audio handed to the decoder that had not played yet at aheadAt, as
	// far as the wall clock tells (WriteTo's goroutine only).
	ahead   time.Duration
	aheadAt time.Time
	// lastByte is when the last byte came in, on any connection (the fetch goroutine only).
	lastByte time.Time
}

// Open connects to url and starts reading. It returns ErrNotDirect (or the connect
// error) without starting anything when the stream is not one to read ahead; the caller
// then gives the URL to ffmpeg unchanged. ctx ends the stream like Close; dial only
// aborts the first connect (the player cancels it when the selection moves on), and is
// ignored once Open has returned. cfg is copied: the caller's is left as it is.
func Open(ctx, dial context.Context, cfg *Config, url string) (*Stream, error) {
	conf := *cfg
	conf.defaults()

	streamCtx, cancel := context.WithCancel(ctx)
	stream := &Stream{
		cfg: conf, url: url, cancel: cancel, q: newQueue(conf.Limit), tail: nil, target: 0, floor: 0, rate: 0,
		started: false, ahead: 0, aheadAt: time.Time{}, lastByte: time.Time{},
	}
	stop := context.AfterFunc(dial, cancel)

	resp, err := stream.connect(streamCtx)
	if !stop() && err == nil { // dial ended first and took the stream down with it
		_ = resp.Body.Close()
		err = fmt.Errorf("readahead: connect: %w", dial.Err())
	}

	if err != nil {
		cancel()

		return nil, err
	}

	rate, known := byteRate(resp.Header.Get("Icy-Br"))
	stream.rate = rate
	// A chunk below Limit, which the queue could never hold.
	stream.target = min(int(conf.Target.Seconds()*float64(rate)), conf.Limit-chunkSize)
	// Without an icy-br the floor is sized at floorKbps: a 320 kbps station counted at
	// 128 kbps would start on 3 s of audio. A slower station then waits out MinLead.
	floorRate := rate
	if !known {
		floorRate = floorKbps * bytesPerKbit
	}

	stream.floor = min(int(conf.MinLead.Seconds()*float64(floorRate)), conf.Limit-chunkSize)

	safego.Go("readahead.run", func() { stream.run(streamCtx, resp) })

	return stream, nil
}

// byteRate is the station's bytes per second at its icy-br (kbps, "128" or "128,128"),
// held to minKbps..maxKbps, and true; or at defaultKbps and false without a usable one.
func byteRate(icyBr string) (int, bool) {
	first, _, _ := strings.Cut(icyBr, ",")

	kbps, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil || kbps <= 0 {
		return defaultKbps * bytesPerKbit, false
	}

	return min(max(kbps, minKbps), maxKbps) * bytesPerKbit, true
}

// Offline reports a connect error that says the network is away (a failed DNS lookup,
// a timeout, no route), not that the station is one for ffmpeg to open: ffmpeg could
// not open it either. The player retries such a station later instead of handing its
// URL to ffmpeg, which played it on without read-ahead once the network was back.
//
// Only a lookup that failed without an answer (a station name that does not exist is
// an answer) and a connect that timed out or found no route count. A timeout after the
// connection was made (TLS, response headers) is a slow station, not a missing network.
func Offline(err error) bool {
	if dnsErr, ok := errors.AsType[*net.DNSError](err); ok {
		return !dnsErr.IsNotFound
	}

	opErr, ok := errors.AsType[*net.OpError](err)
	if ok && opErr.Op == "dial" && opErr.Timeout() {
		return true
	}

	return errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH)
}

func directType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	// The content types read here. Everything else, HLS and playlist types above all
	// (audio/mpegurl, application/vnd.apple.mpegurl, audio/x-scpls), is ffmpeg's to open:
	// it follows the playlist, which this package does not.
	switch strings.ToLower(mediaType) {
	case "audio/mpeg", "audio/mp3", "audio/aac", "audio/aacp", "audio/ogg", "application/ogg":
		return true
	default:
		return false
	}
}

// WriteTo copies the buffered stream to dst (ffmpeg's stdin) until the stream ends, is
// closed, or a write fails. It returns nil at the end of the stream.
func (s *Stream) WriteTo(dst io.Writer) (int64, error) {
	var total int64

	for {
		chunk, err := s.waitChunk()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = nil
			}

			return total, err
		}

		written, err := dst.Write(chunk)

		total += int64(written)
		if err != nil {
			return total, fmt.Errorf("readahead: write: %w", err)
		}
	}
}

// Close stops the fetching, drops the buffered audio and unblocks WriteTo.
func (s *Stream) Close() {
	s.cancel()
	s.q.abort()
}

// waitChunk is the next chunk. When the queue stays empty for DryAfter, and for as
// long as the audio handed out before can still be playing, Dry hears it, and hears
// again when audio plays on: once fill lets go (the target, or the floor by MinLead).
// The first chunk waits for the target the same way.
func (s *Stream) waitChunk() ([]byte, error) {
	if !s.started {
		s.started = true
		s.fill()
		s.cfg.Log.Info("radio read-ahead: playing", "buffered", s.q.len(), "kbps", s.rate/bytesPerKbit)
	}

	chunk, err := s.nextChunk()
	if err == nil {
		s.handOut(len(chunk))
	}

	return chunk, err
}

// fill waits for the target for at most FillWait, then on while the queue holds less
// than the floor, until MinLead after it began.
func (s *Stream) fill() {
	began := time.Now()

	s.q.fill(s.target, s.cfg.FillWait)
	s.q.fill(s.floor, s.cfg.MinLead-time.Since(began))
}

// lead is the audio handed out that the decoder and the Mixer downstream still hold:
// what went out, less the wall-clock time since, at the station's bitrate. Audio plays
// no faster than the clock, so at the right bitrate this is never more than what is
// still there.
//
// The queue alone does not show how long a stall can last. ffmpeg's pipe and the
// Mixer's jitter buffer take what it holds as fast as they can: 3 s, or 7 s behind
// the ST20's 6 s prebuffer. A stall then emptied the queue at once; Dry showed
// buffering, and the refill below held audio back while that buffer played out,
// which turned a stall it would have bridged into silence (ST20, 2026-12-03).
func (s *Stream) lead() time.Duration {
	return max(s.ahead-time.Since(s.aheadAt), 0)
}

func (s *Stream) handOut(n int) {
	s.ahead = min(s.lead()+time.Duration(n)*time.Second/time.Duration(s.rate), s.cfg.MaxLead)
	s.aheadAt = time.Now()
}

func (s *Stream) nextChunk() ([]byte, error) {
	if s.cfg.Dry == nil || s.q.len() > 0 {
		return s.q.get()
	}

	told := make(chan struct{})
	timer := time.AfterFunc(max(s.cfg.DryAfter, s.lead()), func() {
		s.cfg.Dry(true)
		close(told)
	})

	chunk, err := s.q.get()

	if !timer.Stop() {
		<-told

		if err == nil {
			// The stall used up what was read ahead. Build it up again before playing on,
			// or the next stall runs dry just as fast (WLA, 2026-11-30).
			s.fill()
			s.cfg.Dry(false)
		}
	}

	return chunk, err
}

// connect issues the GET and accepts only a plain audio stream. No Icy-MetaData header
// is sent, so the body is pure audio; now-playing titles come from their own connection
// (internal/icy).
func (s *Stream) connect(ctx context.Context) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("readahead: build request: %w", err)
	}

	req.Header.Set("User-Agent", "SoundTap/1.0")

	if s.cfg.Trace != nil {
		req = req.WithContext(httptrace.WithClientTrace(ctx, s.cfg.Trace.trace()))
	}

	resp, err := safehttp.Do(ctx, s.cfg.Client, req)
	if err != nil {
		return nil, fmt.Errorf("readahead: connect: %w", err)
	}

	if resp.StatusCode != http.StatusOK || resp.ContentLength >= 0 || !directType(resp.Header.Get("Content-Type")) {
		_ = resp.Body.Close()

		return nil, &NotDirectError{
			StatusCode: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"),
			ContentLength: resp.ContentLength,
		}
	}

	return resp, nil
}

// run keeps one connection after the other until the stream is closed or has been silent
// for MaxOutage, then ends the queue so the decoder sees EOF, exits, and the player's
// own supervisor starts over (which also resolves the station URL again).
func (s *Stream) run(ctx context.Context, resp *http.Response) {
	defer s.cancel()

	backoff := s.cfg.BackoffMin
	lastData := time.Now()

	scanMax := s.cfg.ScanMax

	for {
		next, end := s.read(ctx, resp, scanMax, &lastData, &backoff) //nolint:bodyclose // read closes resp
		if end {
			return
		}

		scanMax = s.cfg.ScanMax
		if next != nil { // it took over after a stall: the queue is empty, the listener waits
			scanMax = min(scanMax, switchScanMax)
		} else {
			next = s.reconnect(ctx, lastData, &backoff) //nolint:bodyclose // the next read closes it
			if next == nil {
				return
			}
		}

		resp = next
	}
}

// read runs one connection's session and closes it. It returns the second connection
// to go on with, if one took over, and true once the stream has ended.
func (s *Stream) read(ctx context.Context, resp *http.Response, scanMax time.Duration, lastData *time.Time,
	backoff *time.Duration,
) (*http.Response, bool) {
	queued, next, err := s.session(ctx, resp, scanMax)
	_ = resp.Body.Close()

	if ctx.Err() != nil {
		if next != nil {
			_ = next.Body.Close()
		}

		s.q.finish(nil)

		return nil, true
	}

	if queued > 0 {
		*lastData = time.Now()
		*backoff = s.cfg.BackoffMin
	}

	if next != nil { // the second connection answered while this one stayed silent
		return next, false
	}

	s.cfg.Log.Warn("radio read-ahead: connection lost", "bytes", queued, "buffered", s.q.len(), "err", err)
	// Silent for IdleTimeout with nothing left to play: the listener already
	// hears silence, while the player still says PLAY_STATE. End the stream now
	// so the player shows buffering and starts over, instead of a minute later.
	if errors.Is(err, errIdle) && s.q.len() == 0 {
		s.cfg.Log.Warn("radio read-ahead: stalled with nothing buffered, ending the stream")
		s.q.finish(io.ErrUnexpectedEOF)

		return nil, true
	}

	return nil, false
}

// reconnect connects again, backing off between failures. It returns nil when the stream
// is closed or has been silent for MaxOutage, after it ended the queue.
func (s *Stream) reconnect(ctx context.Context, lastData time.Time, backoff *time.Duration) *http.Response {
	for {
		if time.Since(lastData) > s.cfg.MaxOutage {
			s.cfg.Log.Warn("radio read-ahead: giving up", "outage", s.cfg.MaxOutage)
			s.q.finish(io.ErrUnexpectedEOF)

			return nil
		}

		if !sleep(ctx, *backoff) {
			s.q.finish(nil)

			return nil
		}

		resp, err := s.connect(ctx)
		if err == nil {
			return resp
		}

		s.cfg.Log.Warn("radio read-ahead: reconnect failed", "err", err, "retry_in", *backoff)
		*backoff = min(*backoff*backoffFactor, s.cfg.BackoffMax)
	}
}

func sleep(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// frame is one read from the socket: bytes, or the error that ended it.
type frame struct {
	data []byte
	err  error
}

// readBody reads the socket into frames until it fails or ctx ends, then closes frames.
func readBody(ctx context.Context, body io.Reader, frames chan<- frame) {
	defer close(frames)

	buf := make([]byte, chunkSize)
	for {
		read, err := body.Read(buf)
		if read > 0 {
			select {
			case frames <- frame{data: bytes.Clone(buf[:read]), err: nil}:
			case <-ctx.Done():
				return
			}
		}

		if err != nil {
			select {
			case frames <- frame{data: nil, err: err}:
			case <-ctx.Done():
			}

			return
		}
	}
}

// burst holds back the first bytes of a reconnect until they show where the server's
// burst overlaps what was already received.
type burst struct {
	scan     []byte    // bytes held back so far
	tail     []byte    // the last bytes the previous connection delivered
	scanning bool      // still looking for tail
	end      time.Time // when the scan gives up: ScanMax after the connect
}

// take adds chunk to the scan. It returns what to queue and true once the scan is over,
// or false while the scan goes on.
func (b *burst) take(chunk []byte, limit int, log *slog.Logger) ([]byte, bool) {
	if !b.scanning {
		return chunk, true
	}

	from := max(len(b.scan)-len(b.tail)+1, 0)
	b.scan = append(b.scan, chunk...)

	index := bytes.Index(b.scan[from:], b.tail)
	switch {
	case index >= 0:
		skip := from + index + len(b.tail)
		log.Info("radio read-ahead: skipped the repeated burst", "bytes", skip)

		rest := bytes.Clone(b.scan[skip:])
		b.scanning, b.scan = false, nil

		return rest, true
	case len(b.scan) >= limit || time.Now().After(b.end):
		return b.stop(), true
	default:
		return nil, false
	}
}

// stop ends the scan and returns what it held back, to be queued unchanged.
func (b *burst) stop() []byte {
	held := b.scan
	b.scanning, b.scan = false, nil

	return held
}

// intake counts what a session queues.
type intake struct {
	stream *Stream
	queued int
}

// push records chunk as the stream's latest bytes and queues it; false once the queue
// takes no more.
func (in *intake) push(chunk []byte) bool {
	if len(chunk) == 0 {
		return true
	}

	in.queued += len(chunk)

	stream := in.stream

	stream.tail = append(stream.tail, chunk...)
	if len(stream.tail) > tailLen {
		stream.tail = bytes.Clone(stream.tail[len(stream.tail)-tailLen:])
	}

	return stream.q.put(chunk)
}

// session reads one connection into the queue and returns the bytes queued from it. A
// reader goroutine takes the socket, so this loop can enforce the idle timeout while the
// queue is empty and also wait on the queue when it is full (which stops reading and lets
// TCP push back on the server).
//
// After a reconnect (s.tail set) the server's burst starts with audio this stream already
// delivered. The first bytes are held back until the tail window turns up in them, and
// everything up to and including it is dropped, so playback continues byte-exact where it
// stopped. The scan ends without a match when the burst goes quiet for ScanWait, after
// ScanMax or after Limit bytes: then the server did not repeat anything (or the stall
// outlasted its burst) and what was read is queued unchanged. ScanMax matters for a station
// that never goes quiet: a burst comes at link speed, so it is in well within 2 s, while
// waiting for Limit at the stream's own rate held the audio back for a minute (WLA,
// 2026-11-15).
//
// A connection silent for StallAfter with an empty queue gets a second one beside it. The
// station sends to a listener that only receives, so after a network drop only the
// server's retransmit timer restarts the old connection, and that timer doubles: a 5 s
// drop read as 5 to 10 s without data (ST300, 2026-12-06). A new connection answers as
// soon as the network is back, but carries only the station's burst, so it is tried only
// once the queue has run empty: a stall the queue covers stays byte-exact on the first
// connection, which delivers all it missed when it resumes. ffmpeg's pipe and the Mixer
// still hold seconds of audio then. A new try starts every probeEvery, each with
// probeTimeout to answer, and the first that answers while the old one is still silent is
// returned, to be read next through the tail scan above (with scanMax at switchScanMax),
// and the old one is closed. A station that refuses the
// second connection with something other than a plain stream is not asked again in this
// session.
func (s *Stream) session(ctx context.Context, resp *http.Response, scanMax time.Duration,
) (int, *http.Response, error) {
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	frames := make(chan frame, framesBuffered)

	safego.Go("readahead.read", func() { readBody(readCtx, resp.Body, frames) })
	// cancel() above stops the goroutine at its next send; closing the body (the caller
	// does it right after) unblocks a Read that is waiting on the socket.

	fed := &intake{stream: s, queued: 0}
	scan := &burst{
		scan:     nil,
		tail:     bytes.Clone(s.tail),
		scanning: len(s.tail) >= minScanTail,
		end:      time.Now().Add(scanMax),
	}

	timer := time.NewTimer(s.cfg.IdleTimeout)
	defer timer.Stop()

	second := &standby{
		stream: s, stall: time.NewTimer(s.cfg.StallAfter), answers: make(chan probe, maxTries), pending: 0,
		refused: false,
	}
	defer second.stop()

	for {
		select {
		case <-readCtx.Done():
			return fed.queued, nil, fmt.Errorf("readahead: session: %w", readCtx.Err())
		case <-timer.C:
			err := fed.quiet(scan, s.cfg.IdleTimeout)
			if err != nil {
				return fed.queued, nil, err
			}

			timer.Reset(s.cfg.IdleTimeout)
		case <-second.stall.C:
			second.silent(ctx)
		case got := <-second.answers:
			if next := second.answered(got, scan, fed); next != nil {
				return fed.queued, next, nil
			}
		case got, open := <-frames:
			if !open {
				return fed.queued, nil, io.EOF
			}

			wait, err := s.take(got, scan, fed)
			if err != nil {
				return fed.queued, nil, err
			}

			timer.Reset(wait)
			second.stall.Reset(s.cfg.StallAfter)
		}
	}
}

// take queues one read from the socket through the scan, noting when bytes came.
func (s *Stream) take(got frame, scan *burst, fed *intake) (time.Duration, error) {
	if got.err == nil {
		s.heard()
	}

	wait, err := fed.receive(got, scan, &s.cfg)
	if err == nil && got.err == nil {
		s.lastByte = time.Now() // a full queue may have held the bytes back: not a gap
	}

	return wait, err
}

// standby is a session's second connection: the stall timer that tries it and the tries'
// outcomes.
type standby struct {
	stream  *Stream
	stall   *time.Timer
	answers chan probe // every try's outcome; room for maxTries, so no try waits
	pending int        // tries still out
	refused bool       // the station answered a try with something other than a stream
}

// silent tries a second connection once the first has sent nothing for StallAfter and
// the queue is empty, and again every probeEvery while that lasts.
func (b *standby) silent(ctx context.Context) {
	stream := b.stream

	switch quiet := time.Since(stream.lastByte); {
	case quiet < stream.cfg.StallAfter:
		b.stall.Reset(stream.cfg.StallAfter - quiet) // a full queue held the reader back
	case stream.q.len() > 0: // the queue still covers the stall
		b.stall.Reset(queueCheck)
	case b.refused:
	case b.pending < maxTries:
		b.pending++
		stream.probe(ctx, b.answers)
		b.stall.Reset(probeEvery)
	default:
		b.stall.Reset(probeEvery)
	}
}

// answered takes one try's outcome: the connection to read next when the first is still
// silent, or nil to keep the first. A queue that takes no more is closing, and the
// session ends on its context.
func (b *standby) answered(got probe, scan *burst, fed *intake) *http.Response {
	b.pending--
	stream := b.stream

	switch {
	case got.err != nil:
		b.refused = b.refused || errors.Is(got.err, ErrNotDirect)
		stream.cfg.Log.Warn("radio read-ahead: second connection failed, keeping the first", "err", got.err,
			"asking_again", !b.refused)

		return nil
	case time.Since(stream.lastByte) < stream.cfg.StallAfter, // the first one came back meanwhile
		scan.scanning && !fed.push(scan.stop()):
		got.drop()

		return nil
	default:
		stream.cfg.Log.Info("radio read-ahead: switching to a second connection",
			"silent_ms", time.Since(stream.lastByte).Milliseconds())

		return got.resp
	}
}

// stop ends the stall timer and closes the tries still on their way.
func (b *standby) stop() {
	b.stall.Stop()

	if pending, answers := b.pending, b.answers; pending > 0 {
		safego.Go("readahead.drop", func() {
			for range pending {
				(<-answers).drop()
			}
		})
	}
}

// heard logs a gap of more than logGap since the last byte, on any connection, so a
// hardware run shows when the data really came back.
func (s *Stream) heard() {
	if gap := time.Since(s.lastByte); !s.lastByte.IsZero() && gap > logGap {
		s.cfg.Log.Info("radio read-ahead: data again", "gap_ms", gap.Milliseconds(), "buffered", s.q.len())
	}
}

// probe is the second connection's outcome.
type probe struct {
	resp *http.Response
	err  error
}

func (p probe) drop() {
	if p.resp != nil {
		_ = p.resp.Body.Close()
	}
}

// probe opens a second connection to the station, giving up after probeTimeout without
// response headers. The result arrives on out, which must have room for it.
func (s *Stream) probe(ctx context.Context, out chan<- probe) {
	safego.Go("readahead.probe", func() {
		connCtx, cancel := context.WithCancel(ctx)
		timer := time.AfterFunc(probeTimeout, cancel)

		resp, err := s.connect(connCtx)
		if !timer.Stop() && err == nil {
			_ = resp.Body.Close()
			err = fmt.Errorf("readahead: second connection: %w in %s", errNoAnswer, probeTimeout)
		}

		if err != nil {
			cancel()

			out <- probe{resp: nil, err: err}

			return
		}

		resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
		out <- probe{resp: resp, err: nil}
	})
}

// cancelOnClose ends the second connection's context with its body.
type cancelOnClose struct {
	io.ReadCloser

	cancel context.CancelFunc
}

func (c *cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()

	return err //nolint:wrapcheck // the body's own error, passed through
}

// quiet handles a connection that sent nothing for the timer's wait. A scan still
// running ends there, without a match, and what it held back is queued as it is; a
// connection that is not scanning has been idle for idle and ends with errIdle.
func (in *intake) quiet(scan *burst, idle time.Duration) error {
	if !scan.scanning {
		return fmt.Errorf("%w for %s", errIdle, idle)
	}

	if !in.push(scan.stop()) {
		return context.Canceled
	}

	return nil
}

// receive handles one read from the socket. It returns how long the next read may take,
// or the error that ends the session.
func (in *intake) receive(got frame, scan *burst, cfg *Config) (time.Duration, error) {
	if got.err != nil {
		if scan.scanning {
			in.push(scan.stop())
		}

		return 0, got.err
	}

	chunk, ready := scan.take(got.data, cfg.Limit, cfg.Log)
	if !ready {
		return cfg.ScanWait, nil
	}

	if !in.push(chunk) {
		return 0, context.Canceled
	}

	return cfg.IdleTimeout, nil
}

// queue is a FIFO of chunks bounded in bytes. put blocks while it is full (an oversized
// chunk is admitted into an empty queue, so nothing deadlocks); get blocks while empty.
type queue struct {
	mu     sync.Mutex
	cv     *sync.Cond
	chunks [][]byte
	size   int
	limit  int
	done   bool  // no more puts: get drains what is left, then returns err (or EOF)
	err    error // why it ended
	dead   bool  // aborted: get returns at once
}

func newQueue(limit int) *queue {
	q := &queue{
		mu: sync.Mutex{}, cv: nil, chunks: nil, size: 0, limit: limit, done: false, err: nil, dead: false,
	}
	q.cv = sync.NewCond(&q.mu)

	return q
}

func (q *queue) put(chunk []byte) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	for !q.dead && !q.done && q.size > 0 && q.size+len(chunk) > q.limit {
		q.cv.Wait()
	}

	if q.dead || q.done {
		return false
	}

	q.chunks = append(q.chunks, chunk)
	q.size += len(chunk)
	q.cv.Broadcast()

	return true
}

func (q *queue) get() ([]byte, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	for !q.dead && !q.done && len(q.chunks) == 0 {
		q.cv.Wait()
	}

	if q.dead {
		return nil, context.Canceled
	}

	if len(q.chunks) == 0 {
		if q.err != nil {
			return nil, q.err
		}

		return nil, io.EOF
	}

	chunk := q.chunks[0]
	q.chunks[0] = nil
	q.chunks = q.chunks[1:]
	q.size -= len(chunk)
	q.cv.Broadcast()

	return chunk, nil
}

// fill waits until the queue holds want bytes, ends, or wait has passed.
func (q *queue) fill(want int, wait time.Duration) {
	if wait <= 0 {
		return
	}

	expired := false
	timer := time.AfterFunc(wait, func() {
		q.mu.Lock()
		expired = true
		q.mu.Unlock()
		q.cv.Broadcast()
	})

	defer timer.Stop()

	q.mu.Lock()
	defer q.mu.Unlock()

	for !expired && !q.dead && !q.done && q.size < want {
		q.cv.Wait()
	}
}

// finish ends the queue after what is queued has been read.
func (q *queue) finish(err error) {
	q.mu.Lock()
	q.done, q.err = true, err
	q.mu.Unlock()
	q.cv.Broadcast()
}

// abort drops everything queued and wakes both sides.
func (q *queue) abort() {
	q.mu.Lock()
	q.dead, q.chunks, q.size = true, nil, 0
	q.mu.Unlock()
	q.cv.Broadcast()
}

func (q *queue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()

	return q.size
}
