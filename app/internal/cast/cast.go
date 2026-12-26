// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package cast sends what the speaker plays to a Cast device (a speaker or display with
// Cast built in), so it can play along with a group. See ADR 0153.
//
// The sender's side of the protocol needs no SDK: a TLS connection to the device's port
// 8009 that carries length-prefixed protobuf frames, each one JSON message on a namespace.
// A session launches the device's default media receiver and has it load an HTTP URL on
// this speaker: an endless WAV of the mix at 48000 Hz. That stream is served on a port the
// kernel picks, under a path nobody else is told, and only to the device's own address;
// it closes with the session. The device decides itself how much it keeps before it plays,
// seconds; a session measures that from the device's status (Buffered).
package cast

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/safego"
)

// What a device says no with.
var (
	// ErrBusy is a device that runs something else: it is not taken from whoever uses it.
	ErrBusy = errors.New("the device is in use")
	// ErrRefused is a device that does not start the media receiver.
	ErrRefused = errors.New("the device does not start the media receiver")
	// ErrAnswer is a message that cannot be read.
	ErrAnswer = errors.New("unexpected message")
	// errDeviceEnded is a session the device ended, with what it said.
	errDeviceEnded = errors.New("the device ended the session")
)

// The protocol's names: the default media receiver every device has, the namespaces this
// sender speaks on, and the ids of both ends.
const (
	mediaReceiver = "CC1AD845"
	nsConnection  = "urn:x-cast:com.google.cast.tp.connection"
	nsHeartbeat   = "urn:x-cast:com.google.cast.tp.heartbeat"
	nsReceiver    = "urn:x-cast:com.google.cast.receiver"
	nsMedia       = "urn:x-cast:com.google.cast.media"
	senderID      = "sender-0"
	platformID    = "receiver-0"
)

const (
	// callTimeout bounds the connect and each message sent; the dial's context bounds the
	// whole start.
	callTimeout = 5 * time.Second
	// pingEvery is how often the device is asked whether it is there and how far it has
	// played; silentAfter without a word from it, it is gone.
	pingEvery   = 5 * time.Second
	silentAfter = 3 * pingEvery
	// maxMessage bounds a frame from the device, as the protocol does.
	maxMessage = 64 << 10
	// queueBlocks is how much of the mix waits for the device to take it: a second. More
	// means the device does not read, and what does not fit is dropped.
	queueBlocks = 50
	// writeTimeout is how long one block may take to the device.
	writeTimeout = 5 * time.Second
	// maxBuffered is past what a measure of the device's buffer is taken for nonsense.
	maxBuffered = 30 * time.Second
	// smoothing is how much of each new measure of the buffer counts: 1/smoothing. A
	// measure is off by the network's delay and the Mixer's period, so one alone would move
	// the hold back and forth.
	smoothing = 8
	// startTimeout bounds a start whose context has no deadline.
	startTimeout = 3 * callTimeout
	// maxHeader bounds the device's request for the stream.
	maxHeader   = 4 << 10
	secretBytes = 16
	percentMax  = 100
	setVolume   = "SET_VOLUME"
	connect     = "CONNECT"
	getStatus   = "GET_STATUS"
)

// Session is one session with a Cast device. Dial makes one; Close ends it.
type Session struct {
	conn   *tls.Conn
	device netip.Addr
	// app and transport name the media receiver the session launched.
	app       string
	transport string
	requests  atomic.Int64
	writeMu   sync.Mutex // one frame at a time on conn

	// The stream: the path the device is given, the server behind it, and the blocks
	// waiting for it.
	path   string
	server *http.Server
	queue  chan []byte
	// streams counts the device's requests for the stream; Write keeps nothing before the
	// first. written is the PCM the current one took.
	streams  atomic.Int64
	written  atomic.Int64
	buffered atomic.Int64
	// One request takes blocks at a time. carry is a block a request took after a newer one
	// came, which the newer one sends first; newer is closed when a newer one comes.
	takeMu  sync.Mutex
	carry   []byte
	newerMu sync.Mutex
	newer   chan struct{}
	// played is set once the device has said it plays the stream; paused while its last
	// status said it was paused. Only readLoop touches paused.
	played atomic.Bool
	paused bool
	// muted is whether the device is muted, as it last said; mutedNews is set when that
	// changed since Muted was last asked.
	muted     atomic.Bool
	mutedNews atomic.Bool

	done   chan struct{}
	ending sync.Once
	hungUp atomic.Bool
	err    error // why it ended: set once, before done closes
}

// Dial starts the media receiver on the Cast device at addr and has it play this
// session's stream, at percent of the device's volume from the first sound. It refuses a
// device that runs anything but its idle screen (ErrBusy), and stops a media receiver that
// plays nothing, as one a soundtapd that died leaves behind.
func Dial(ctx context.Context, addr netip.AddrPort, percent int) (*Session, error) {
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: callTimeout}, Config: &tls.Config{
		// A Cast device's certificate is signed by its maker's own authority, not a public
		// one, so there is nothing to check it against. Nothing secret goes over this
		// connection: a URL the device's address alone may fetch, and a volume.
		InsecureSkipVerify: true, //nolint:gosec // G402: see above
		MinVersion:         tls.VersionTLS12,
	}}

	raw, err := dialer.DialContext(ctx, "tcp4", addr.String())
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}

	conn, _ := raw.(*tls.Conn)
	session := &Session{
		conn: conn, device: addr.Addr().Unmap(), queue: make(chan []byte, queueBlocks), done: make(chan struct{}),
	}

	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(startTimeout)
	}

	_ = conn.SetDeadline(deadline)

	// A cancelled dial stops waiting for the device: a deadline in the past ends any read.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })

	err = session.start(percent)
	if !stop() && err == nil {
		err = fmt.Errorf("start: %w", context.Cause(ctx))
	}

	if err != nil {
		if session.app != "" {
			// Launched and then failed: the media receiver is not left to hold the device.
			session.stop()
		}

		session.release()

		return nil, err
	}

	safego.Go("cast messages", session.readLoop)
	safego.Go("cast ping", session.ping)

	return session, nil
}

// ServeHTTP serves the stream to the device. A new request takes the stream over from the
// one before, as a player that opens the URL again expects.
func (s *Session) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != s.path {
		http.NotFound(w, r)

		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)

		return
	}

	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")

	if r.Method == http.MethodHead {
		return
	}

	// written goes on counting: the device counts how far it has played from the start of
	// the media session, not of the request.
	stream, newer := s.takeOver()

	control := http.NewResponseController(w)
	data, pcm := wavHeader(), false

	for {
		_ = control.SetWriteDeadline(time.Now().Add(writeTimeout))

		_, err := w.Write(data)
		if err == nil {
			err = control.Flush()
		}

		if err != nil {
			return
		}

		if pcm {
			s.written.Add(int64(len(data)))
		}

		var more bool

		data, more = s.next(r.Context(), stream, newer)
		if !more {
			return
		}

		pcm = true
	}
}

// Write takes the next block of the mix, 48000 Hz 16-bit stereo, for the device. It does
// not wait: what the device does not take in time is dropped. The device sounds it when
// it has played what it keeps before it (Buffered); lead is not used.
func (s *Session) Write(pcm []byte, _ time.Duration) {
	if s.streams.Load() == 0 {
		return // nothing fetches the stream yet: the device starts with what comes next
	}

	select {
	case s.queue <- slices.Clone(pcm):
	default:
	}
}

// Buffered is how much the device keeps before it sounds what it is sent, as it last said,
// and whether it has said so yet.
func (s *Session) Buffered() (time.Duration, bool) {
	buffered := time.Duration(s.buffered.Load())

	return buffered, buffered > 0
}

// SetVolume sets the device's own volume; 0 mutes it, and any other unmutes it.
func (s *Session) SetVolume(_ context.Context, percent int) error {
	return s.applyVolume(percent, percent <= 0)
}

// Muted is whether the device is muted, as it last said, and whether that changed since the
// last call; the first call after Dial counts as a change. Its own controls may mute or
// unmute it: its maker's app, a phone's cast notification, a voice.
func (s *Session) Muted() (bool, bool) {
	news := s.mutedNews.Swap(false)

	return s.muted.Load(), news
}

// Done is closed when the session has ended: by Close, by the device, or by the network.
func (s *Session) Done() <-chan struct{} { return s.done }

// HungUp reports whether the session ended because the device stopped it: somebody cast
// something else to it or stopped it from their phone, or it would not play the stream.
func (s *Session) HungUp() bool { return s.hungUp.Load() }

// Close stops the media receiver, which frees the device, and ends the session. It may be
// called more than once.
func (s *Session) Close() { s.end(false, nil) }

// Err is, after Done, why the session ended, in the device's words where it said; nil after
// Close.
func (s *Session) Err() error {
	select {
	case <-s.done:
		return s.err
	default:
		return nil
	}
}

// takeOver gives the stream to a new request: its number, and what tells it a newer one
// came.
func (s *Session) takeOver() (int64, <-chan struct{}) {
	s.newerMu.Lock()
	defer s.newerMu.Unlock()

	if s.newer != nil {
		close(s.newer)
	}

	s.newer = make(chan struct{})

	return s.streams.Add(1), s.newer
}

// next is the next block for request stream, and false once the stream is not its own or
// the session is over. No block is lost when the device fetches the stream again.
func (s *Session) next(ctx context.Context, stream int64, newer <-chan struct{}) ([]byte, bool) {
	s.takeMu.Lock()
	defer s.takeMu.Unlock()

	if s.streams.Load() != stream {
		return nil, false
	}

	if data := s.carry; data != nil {
		s.carry = nil

		return data, true
	}

	select {
	case data := <-s.queue:
		if s.streams.Load() != stream {
			s.carry = data // a newer request came meanwhile: it is the newer one's

			return nil, false
		}

		return data, true
	case <-newer:
	case <-s.done:
	case <-ctx.Done():
	}

	return nil, false
}

// applyVolume sets the device's level, from 1 percent on, and then its mute.
func (s *Session) applyVolume(percent int, muted bool) error {
	if percent > 0 {
		level := float64(min(percent, percentMax)) / percentMax

		err := s.changeVolume(&volume{Level: &level, Muted: nil})
		if err != nil {
			return err
		}
	}

	return s.changeVolume(&volume{Level: nil, Muted: &muted})
}

// changeVolume sends one change of the device's volume: a level or a mute, never both.
func (s *Session) changeVolume(change *volume) error {
	return s.send(nsReceiver, platformID, &message{Type: setVolume, RequestID: s.requests.Add(1), Volume: change})
}

// start is the dialogue up to a media receiver that fetches the stream, within the
// connection's deadline.
func (s *Session) start(percent int) error {
	err := s.send(nsConnection, platformID, &message{Type: connect})
	if err != nil {
		return err
	}

	status, err := s.receiverCall(&message{Type: getStatus})
	if err != nil {
		return err
	}

	err = s.clear(status)
	if err != nil {
		return err
	}

	// The volume before anything plays: the device keeps its own from whatever played last.
	// A device muted on its own controls stays muted (owner, 2026-12-26).
	muted := percent <= 0 || status.Volume.mutedOr(false)

	err = s.applyVolume(percent, muted)
	if err != nil {
		return err
	}

	status, err = s.receiverCall(&message{Type: "LAUNCH", AppID: mediaReceiver})
	if err != nil {
		return err
	}

	s.muted.Store(status.Volume.mutedOr(muted)) // its own controls may have moved since
	s.mutedNews.Store(true)

	for _, app := range status.Applications {
		if app.AppID == mediaReceiver {
			s.app, s.transport = app.SessionID, app.TransportID
		}
	}

	if s.app == "" || s.transport == "" {
		return fmt.Errorf("%w: launched, and not running", ErrRefused)
	}

	err = s.send(nsConnection, s.transport, &message{Type: connect})
	if err != nil {
		return err
	}

	url, err := s.serve()
	if err != nil {
		return err
	}

	autoplay := true

	err = s.send(nsMedia, s.transport, &message{
		Type: "LOAD", RequestID: s.requests.Add(1), Autoplay: &autoplay,
		Media: &media{
			ContentID: url, ContentURL: url, StreamType: "LIVE", ContentType: "audio/wav",
			Metadata: &metadata{MetadataType: 0, Title: "SoundTap"},
		},
	})
	if err != nil {
		return err
	}

	_ = s.conn.SetDeadline(time.Time{})

	return nil
}

// clear checks that the device is free: nothing but its idle screen, or a media receiver
// that plays nothing, which it stops. A soundtapd that died leaves its media receiver
// running, and the device keeps it for minutes; one that only shows the idle screen is
// taken from nobody.
func (s *Session) clear(status receiverStatus) error {
	for _, app := range status.Applications {
		if app.IsIdleScreen {
			continue
		}

		if app.AppID != mediaReceiver {
			return fmt.Errorf("%w: %s", ErrBusy, app.AppID)
		}

		err := s.send(nsConnection, app.TransportID, &message{Type: connect})
		if err != nil {
			return err
		}

		said, err := s.call(nsMedia, app.TransportID, &message{Type: getStatus})
		if err != nil {
			return err
		}

		var players []mediaStatus
		if json.Unmarshal(said.Status, &players) != nil ||
			slices.ContainsFunc(players, func(player mediaStatus) bool { return player.PlayerState != "IDLE" }) {
			return fmt.Errorf("%w: %s plays", ErrBusy, app.AppID)
		}

		_, err = s.receiverCall(&message{Type: "STOP", SessionID: app.SessionID})
		if err != nil {
			return err
		}
	}

	return nil
}

// call sends msg on namespace to destination and returns the message that answers it.
func (s *Session) call(namespace, destination string, msg *message) (incoming, error) {
	msg.RequestID = s.requests.Add(1)

	err := s.send(namespace, destination, msg)
	if err != nil {
		return incoming{}, err
	}

	for {
		got, err := readFrame(s.conn)
		if err != nil {
			return incoming{}, err
		}

		said, ok := s.answerPing(got)
		if ok && got.namespace == namespace && said.RequestID == msg.RequestID {
			return said, nil
		}
	}
}

// receiverCall sends msg to the device's platform and returns the status it answers with.
func (s *Session) receiverCall(msg *message) (receiverStatus, error) {
	said, err := s.call(nsReceiver, platformID, msg)
	if err != nil {
		return receiverStatus{}, err
	}

	var status receiverStatus

	switch said.Type {
	case "RECEIVER_STATUS":
		err = json.Unmarshal(said.Status, &status)
		if err != nil {
			return receiverStatus{}, fmt.Errorf("%w: %w", ErrAnswer, err)
		}

		return status, nil
	case "LAUNCH_ERROR", "INVALID_REQUEST":
		return receiverStatus{}, fmt.Errorf("%w: %s %s", ErrRefused, said.Type, said.Reason)
	default:
		return receiverStatus{}, fmt.Errorf("%w: %s", ErrAnswer, said.Type)
	}
}

// answerPing reads frame's message, answers it if it is a ping, and reports whether it
// is a message to look at.
func (s *Session) answerPing(got frame) (incoming, bool) {
	var said incoming

	if json.Unmarshal([]byte(got.payload), &said) != nil {
		return said, false
	}

	if got.namespace == nsHeartbeat {
		if said.Type == "PING" {
			_ = s.send(nsHeartbeat, got.source, &message{Type: "PONG"})
		}

		return said, false
	}

	return said, true
}

// serve opens the stream's port on the address the device reaches this speaker at, and
// returns the stream's URL.
func (s *Session) serve() (string, error) {
	local, _ := s.conn.LocalAddr().(*net.TCPAddr)
	if local == nil {
		return "", fmt.Errorf("%w: no local address", ErrAnswer)
	}

	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: local.IP})
	if err != nil {
		return "", fmt.Errorf("stream port: %w", err)
	}

	var secret [secretBytes]byte

	_, _ = rand.Read(secret[:])
	s.path = "/" + hex.EncodeToString(secret[:]) + ".wav"
	s.server = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: callTimeout,
		IdleTimeout:       callTimeout,
		MaxHeaderBytes:    maxHeader,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	only := onlyFrom{TCPListener: listener, addr: s.device}

	safego.Go("cast stream", func() { _ = s.server.Serve(only) })

	port := listener.Addr().(*net.TCPAddr).Port //nolint:forcetypeassert // ListenTCP's

	return "http://" + net.JoinHostPort(local.IP.String(), strconv.Itoa(port)) + s.path, nil
}

// end ends the session once. A device that stopped it itself is left as it is; any other
// is told to stop the media receiver this session started.
//
//nolint:revive // flag-parameter: who ended it decides whether the device is told
func (s *Session) end(hungUp bool, err error) {
	s.ending.Do(func() {
		s.hungUp.Store(hungUp)
		s.err = err

		if !hungUp {
			s.stop()
		}

		close(s.done)
		s.release()
	})
}

// stop tells the device to stop the media receiver this session started.
func (s *Session) stop() {
	_ = s.send(nsReceiver, platformID, &message{Type: "STOP", RequestID: s.requests.Add(1), SessionID: s.app})
}

// release closes the connection and the stream.
func (s *Session) release() {
	_ = s.conn.Close()

	if s.server != nil {
		_ = s.server.Close()
	}
}

// readLoop takes the device's messages until the session ends.
func (s *Session) readLoop() {
	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(silentAfter))

		got, err := readFrame(s.conn)
		if err != nil {
			s.end(false, fmt.Errorf("cast read: %w", err))

			return
		}

		said, ok := s.answerPing(got)
		if !ok {
			continue
		}

		if over, hungUp, why := s.over(got, &said); over {
			s.end(hungUp, fmt.Errorf("%w: %s", errDeviceEnded, why))

			return
		}
	}
}

// over looks at one message from the device, and reports whether it ends the session,
// and whether that is the device's doing: another app runs, another sender loaded
// something, somebody stopped or paused it, or the media receiver will not play the
// stream. A stream that broke after it played, or that the device never fetched, is the
// network's doing, or this speaker's. The third result is what the device said, for the log.
func (s *Session) over(got frame, said *incoming) (bool, bool, string) {
	switch {
	case got.namespace == nsConnection:
		return said.Type == "CLOSE", true, "CLOSE"
	case got.namespace == nsReceiver && said.Type == "RECEIVER_STATUS":
		var status receiverStatus

		read := json.Unmarshal(said.Status, &status) == nil
		// News only when the device says it of itself: the answer to a volume this session
		// set may come after it set a newer one.
		if muted := status.Volume.Muted; read && muted != nil && s.muted.Swap(*muted) != *muted && said.RequestID == 0 {
			s.mutedNews.Store(true)
		}

		gone := read &&
			!slices.ContainsFunc(status.Applications, func(app application) bool { return app.SessionID == s.app })

		return gone, true, "RECEIVER_STATUS without this session's app"
	case got.namespace != nsMedia:
		return false, false, ""
	case said.Type == "LOAD_CANCELLED":
		return true, true, said.Type
	case said.Type == "LOAD_FAILED":
		return true, s.streams.Load() > 0, said.Type
	case said.Type != "MEDIA_STATUS":
		return false, false, ""
	default:
		return s.mediaOver(said)
	}
}

// mediaOver is over for the media receiver's status.
func (s *Session) mediaOver(said *incoming) (bool, bool, string) {
	var status []mediaStatus
	if json.Unmarshal(said.Status, &status) != nil {
		return false, false, ""
	}

	for _, media := range status {
		why := "MEDIA_STATUS IDLE " + media.IdleReason
		pausedBefore := s.paused
		s.paused = media.PlayerState == "PAUSED"

		switch {
		case media.PlayerState == "PLAYING":
			s.played.Store(true)
			s.measure(media.CurrentTime)
		case s.paused && pausedBefore:
			// This sender never pauses: somebody did, from a phone's controls or the
			// maker's app. A live stream does not go on from where it paused, so that is a
			// stop; the paused media receiver is stopped too, or it would hold the device.
			// Only a pause the next status (pingEvery) still reports counts: a speaker with
			// a voice assistant may pause for a question and go on after the answer.
			s.stop()

			return true, true, "MEDIA_STATUS PAUSED"
		case media.PlayerState != "IDLE":
		case media.IdleReason == "INTERRUPTED" || media.IdleReason == "CANCELLED":
			return true, true, why
		case media.IdleReason == "ERROR" || media.IdleReason == "FINISHED":
			return true, !s.played.Load() && s.streams.Load() > 0, why
		default:
		}
	}

	return false, false, ""
}

// measure takes how far the device has played, in seconds of the stream, as it says it
// has: what it got and has not played yet is its buffer, smoothed over the measures
// before.
func (s *Session) measure(played float64) {
	seconds := float64(s.written.Load())/audio.BytesPerSecond - played
	if seconds <= 0 || seconds >= maxBuffered.Seconds() {
		return
	}

	buffered := time.Duration(seconds * float64(time.Second))
	if before := time.Duration(s.buffered.Load()); before > 0 {
		buffered = before + (buffered-before)/smoothing
	}

	s.buffered.Store(int64(buffered))
}

// ping asks the device whether it is there and how far it has played, until the session
// ends.
func (s *Session) ping() {
	ticker := time.NewTicker(pingEvery)
	defer ticker.Stop()

	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			_ = s.send(nsHeartbeat, platformID, &message{Type: "PING"})
			_ = s.send(nsMedia, s.transport, &message{Type: getStatus, RequestID: s.requests.Add(1)})
		}
	}
}

// send writes msg to the device on namespace, for destination.
func (s *Session) send(namespace, destination string, msg *message) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("cast: %w", err)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_ = s.conn.SetWriteDeadline(time.Now().Add(callTimeout))

	_, err = s.conn.Write(encodeFrame(frame{
		source: senderID, destination: destination, namespace: namespace, payload: string(payload),
	}))
	if err != nil {
		return fmt.Errorf("cast: %w", err)
	}

	return nil
}

// onlyFrom is a listener that takes connections from addr alone and closes every other.
type onlyFrom struct {
	*net.TCPListener

	addr netip.Addr
}

func (l onlyFrom) Accept() (net.Conn, error) {
	for {
		conn, err := l.AcceptTCP()
		if err != nil {
			return nil, err //nolint:wrapcheck // http.Server tells a closed listener by it
		}

		if remote, ok := conn.RemoteAddr().(*net.TCPAddr); ok && remote.AddrPort().Addr().Unmap() == l.addr {
			return conn, nil
		}

		_ = conn.Close()
	}
}

// wavHeader starts an endless WAV of 16-bit stereo at the mix's rate: both sizes are the
// largest there is, which a player takes for "until the stream ends".
func wavHeader() []byte {
	const (
		fmtBytes    = 16
		pcmFormat   = 1
		sampleBits  = 16
		endless     = 0xFFFFFFFF
		headerBytes = 44
	)

	header := make([]byte, 0, headerBytes)
	header = append(header, "RIFF"...)
	header = binary.LittleEndian.AppendUint32(header, endless)
	header = append(header, "WAVEfmt "...)
	header = binary.LittleEndian.AppendUint32(header, fmtBytes)
	header = binary.LittleEndian.AppendUint16(header, pcmFormat)
	header = binary.LittleEndian.AppendUint16(header, audio.Channels)
	header = binary.LittleEndian.AppendUint32(header, audio.SampleRate)
	header = binary.LittleEndian.AppendUint32(header, audio.BytesPerSecond)
	header = binary.LittleEndian.AppendUint16(header, audio.BytesPerSecond/audio.SampleRate)
	header = binary.LittleEndian.AppendUint16(header, sampleBits)
	header = append(header, "data"...)

	return binary.LittleEndian.AppendUint32(header, endless)
}

// message is what this sender says; each type uses some of the fields.
type message struct {
	Type      string  `json:"type"`
	RequestID int64   `json:"requestId,omitempty"`
	AppID     string  `json:"appId,omitempty"`
	SessionID string  `json:"sessionId,omitempty"`
	Volume    *volume `json:"volume,omitempty"`
	Media     *media  `json:"media,omitempty"`
	Autoplay  *bool   `json:"autoplay,omitempty"`
}

type volume struct {
	Level *float64 `json:"level,omitempty"`
	Muted *bool    `json:"muted,omitempty"`
}

// mutedOr is whether a device's volume is muted, or otherwise when it does not say.
func (v volume) mutedOr(otherwise bool) bool {
	if v.Muted == nil {
		return otherwise
	}

	return *v.Muted
}

type media struct {
	ContentID   string    `json:"contentId"`
	ContentURL  string    `json:"contentUrl"`
	StreamType  string    `json:"streamType"`
	ContentType string    `json:"contentType"`
	Metadata    *metadata `json:"metadata,omitempty"`
}

type metadata struct {
	MetadataType int    `json:"metadataType"`
	Title        string `json:"title"`
}

// incoming is what the device says: the media namespace's status is a list, the
// platform's an object, so it is read once the type is known.
type incoming struct {
	Type      string          `json:"type"`
	RequestID int64           `json:"requestId"`
	Reason    string          `json:"reason"`
	Status    json.RawMessage `json:"status"`
}

type receiverStatus struct {
	Applications []application `json:"applications"`
	Volume       volume        `json:"volume"`
}

type application struct {
	AppID        string `json:"appId"`
	SessionID    string `json:"sessionId"`
	TransportID  string `json:"transportId"`
	IsIdleScreen bool   `json:"isIdleScreen"`
}

type mediaStatus struct {
	PlayerState string  `json:"playerState"`
	IdleReason  string  `json:"idleReason"`
	CurrentTime float64 `json:"currentTime"`
}
