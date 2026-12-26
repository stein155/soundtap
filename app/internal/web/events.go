// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/speaker"
)

const (
	// subscriberBuffer is how many frames a slow event subscriber may fall behind.
	subscriberBuffer = 4
	// statePollTimeout bounds one poll of the backend's state.
	statePollTimeout = 4 * time.Second
)

// Live state pushed to browsers over Server-Sent Events (/api/events) so the UI
// updates the instant playback or volume changes, instead of each tab polling
// /api/now + /api/volume every few seconds. One hub polls the speaker on behalf
// of every connected browser and broadcasts only when the state actually
// changes, so N open tabs cost one poll loop, not N.
const (
	// eventsActive is the poll cadence while playback is in flux (buffering /
	// switching), so "starten → bufferen → live" lands quickly on screen.
	eventsActive = 1500 * time.Millisecond
	// eventsIdle is the calm cadence otherwise — still catches volume changes
	// from the physical buttons or another app within a couple of seconds.
	eventsIdle = 3 * time.Second
	// eventsHeartbeat keeps the SSE connection warm through proxies that would
	// otherwise time out an idle stream. It is a real event, not a comment, so the
	// browser sees it too: a stream that goes quiet for a few beats belongs to a
	// speaker that is gone (a reboot black-holes the TCP connection rather than
	// closing it), and the page says so.
	eventsHeartbeat = 5 * time.Second
	// maxSubscribers caps concurrent SSE streams. This box has 64 MB of RAM and one
	// core; a browser that reconnects in a loop, or anything else holding /api/events
	// open, would otherwise add a goroutine and a buffer per connection until the
	// daemon is killed. A handful of tabs plus MQTT clients is the real load.
	maxSubscribers = 32
)

// sseWriteTimeout bounds each write to an event stream. A phone that drops off Wi-Fi
// stops acknowledging without closing TCP, and a write to it would block until TCP
// gives up, about 15 minutes, holding one of the maxSubscribers slots all that time.
// A live client takes every write within a heartbeat, so it never comes near this.
const sseWriteTimeout = 15 * time.Second

// sseStream writes one event stream, each write under a fresh write deadline. An error
// from write or flush means the client is gone: the handler ends and frees its slot.
type sseStream struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
}

// newSSEStream is the event stream of w under s's write timeout: sseWriteTimeout unless a
// test shortened it.
func (s *Server) newSSEStream(w http.ResponseWriter) *sseStream {
	return &sseStream{w: w, rc: http.NewResponseController(w), timeout: cmp.Or(s.waits.sseWrite, sseWriteTimeout)}
}

func (s *sseStream) write(format string, args ...any) error {
	err := s.rc.SetWriteDeadline(time.Now().Add(s.timeout))
	if err != nil {
		return fmt.Errorf("event stream deadline: %w", err)
	}

	_, err = fmt.Fprintf(s.w, format, args...)
	if err != nil {
		return fmt.Errorf("event stream write: %w", err)
	}

	return nil
}

func (s *sseStream) flush() error {
	err := s.rc.Flush()
	if err != nil {
		return fmt.Errorf("event stream flush: %w", err)
	}

	return nil
}

// send writes one event and flushes it to the client.
func (s *sseStream) send(format string, args ...any) error {
	err := s.write(format, args...)
	if err != nil {
		return err
	}

	return s.flush()
}

// snapshot is one push of live speaker state. Fields are omitted when a read
// failed so the browser keeps its last-known value instead of a zeroed one.
type snapshot struct {
	Now    *speaker.NowPlaying `json:"now,omitempty"`
	Volume *int                `json:"volume,omitempty"`
	Muted  bool                `json:"muted,omitempty"` // the speaker is silent; Volume is the level it returns to
	// Presets is a revision of the stored presets, not the presets themselves: it
	// changes when any slot does, so an open page re-reads them after a change made on
	// the speaker's buttons, another phone or an MQTT client.
	Presets string `json:"presets,omitempty"`
	// Podcasts is a revision of the household's podcasts, as Presets is of the presets: an
	// open podcasts page reads them again after a follow, an unfollow or a place that came
	// from another speaker.
	Podcasts string `json:"podcasts,omitempty"`
	// Followers is the device id of every speaker playing along with this one, and
	// Devices a revision of the device registry. Over the household stream they let the
	// home screen see groups and speakers change without asking each speaker.
	// Followers is omitted when this speaker's snapserver could not be read.
	Followers *[]string `json:"followers,omitempty"`
	Devices   string    `json:"devices,omitempty"`
	// Leader is the host of the speaker this one follows, as GET /api/multiroom/leader
	// gives it; omitted when it follows none. A client sees a follower join or leave a
	// group without asking.
	Leader string `json:"leader,omitempty"`
}

// noSnapshot is the snapshot of a poll that could not read the speaker.
func noSnapshot() snapshot {
	return snapshot{}
}

// hub fans one speaker poll loop out to every connected SSE client.
type hub struct {
	poll func(context.Context) (snapshot, bool) // reads the speaker; false on error
	log  *slog.Logger

	mu   sync.Mutex
	subs map[chan []byte]struct{}
	last []byte // most recent broadcast payload, replayed to new subscribers
	wake chan struct{}
}

func newHub(poll func(context.Context) (snapshot, bool), log *slog.Logger) *hub {
	return &hub{
		poll: poll,
		log:  log,
		subs: map[chan []byte]struct{}{},
		wake: make(chan struct{}, 1),
	}
}

// run drives the poll loop until ctx is cancelled. It idles (no speaker traffic)
// whenever no browser is connected, and polls promptly again on a nudge or when
// a new subscriber joins.
func (h *hub) run(ctx context.Context) {
	for {
		if h.subCount() == 0 {
			select {
			case <-ctx.Done():
				return
			case <-h.wake:
				continue
			}
		}

		interval := eventsIdle

		if snap, ok := h.poll(ctx); ok {
			b, err := json.Marshal(snap)
			if err == nil {
				h.broadcast(b)
			}

			if activeNow(snap.Now) {
				interval = eventsActive
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-h.wake: // a nudge (state just changed) or a new subscriber
		case <-time.After(interval):
		}
	}
}

// activeNow reports whether playback is mid-transition, so the loop polls faster
// until it settles.
func activeNow(np *speaker.NowPlaying) bool {
	return np != nil && np.PlayStatus == "BUFFERING_STATE"
}

func (h *hub) subCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	return len(h.subs)
}

// broadcast delivers a payload to every subscriber, remembering it for clients
// that connect later. A slow client never stalls the loop: when its queue is full the
// oldest queued snapshot makes room for this one. Skipping the newest instead left a
// client on stale state for as long as the state then stayed the same.
//
// With nobody listening nothing is remembered: the loop stops polling then, so the state
// would grow old, and a browser that comes back hours later was shown it as what plays
// now until the first fresh poll. A poll that was out when the last one left lands here.
func (h *hub) broadcast(frame []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.subs) == 0 {
		h.last = nil

		return
	}

	if bytes.Equal(frame, h.last) {
		return // nothing changed; don't wake idle clients
	}

	h.last = frame
	for sub := range h.subs {
		select {
		case sub <- frame:
		default:
			select { // full: every queued snapshot is older than this one
			case <-sub:
			default:
			}

			select { // only broadcast sends, under h.mu, so this slot stays free
			case sub <- frame:
			default:
			}
		}
	}
}

// subscribe registers a client. It replays the last known state immediately, if
// anyone has been listening to keep it fresh, and nudges the loop to fetch a fresh
// reading, then returns an unsubscribe func.
// The third result is false when maxSubscribers streams are already open.
func (h *hub) subscribe() (<-chan []byte, func(), bool) {
	frames := make(chan []byte, subscriberBuffer)

	h.mu.Lock()
	if len(h.subs) >= maxSubscribers {
		h.mu.Unlock()

		return nil, func() {}, false
	}
	// The replay is queued before the lock goes: a broadcast in between would otherwise
	// queue a newer state ahead of it, and the client would end on the older one.
	if h.last != nil {
		frames <- h.last // buffered and empty: cannot block
	}

	h.subs[frames] = struct{}{}
	h.mu.Unlock()
	h.nudge()

	return frames, func() {
		h.mu.Lock()
		if _, ok := h.subs[frames]; ok {
			delete(h.subs, frames)
			close(frames)
		}

		if len(h.subs) == 0 {
			h.last = nil // see broadcast
		}
		h.mu.Unlock()
	}, true
}

// nudge asks the loop to poll now instead of waiting for the next tick. Called
// after any action that changes playback or volume so the push is immediate.
func (h *hub) nudge() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// pollState reads the live speaker state the UI cares about. now-playing is
// required (its failure means the speaker is unreachable); volume is
// best-effort so a hiccup reading it doesn't blank the now-playing push.
func (s *Server) pollState(ctx context.Context) (snapshot, bool) {
	pollCtx, cancel := context.WithTimeout(ctx, statePollTimeout)
	defer cancel()

	playing, err := s.backend.NowPlaying(pollCtx)
	if err != nil {
		return noSnapshot(), false
	}

	s.enrichNow(playing) //nolint:contextcheck // the metadata refresh runs on its own, past this poll
	playing.Alarm = s.alarmSoundsFor(playing.Source)

	snap := snapshot{Now: playing}

	v, err := s.backend.Volume(pollCtx)
	if err == nil {
		snap.Volume = &v
		snap.Muted = muted(s.backend)
	}

	ps, err := s.backend.Presets(pollCtx)
	if err == nil {
		snap.Presets = presetsRevision(ps)
	}

	if s.podcasts != nil {
		snap.Podcasts = s.podcasts.Store().Revision()
	}

	s.addHouseholdState(pollCtx, &snap)
	snap.Leader = s.followedHost()

	return snap, true
}

// addHouseholdState fills in who follows this speaker, read from its snapserver as
// GET /api/multiroom reports it, and the device registry's revision.
func (s *Server) addHouseholdState(ctx context.Context, snap *snapshot) {
	if s.multiroom != nil {
		status, err := s.multiroom.GetStatus(ctx)
		if err == nil {
			ids := []string{}

			for _, group := range status.Groups {
				for _, c := range group.Clients {
					if id := multiroom.DeviceIDFor(c.ID); c.Connected && c.ID != s.snapclientID && id != "" {
						ids = append(ids, id)
					}
				}
			}

			slices.Sort(ids) // the order snapserver lists them in is no change
			snap.Followers = &ids
		}
	}

	hash := fnv.New64a()
	if s.settings != nil {
		fmt.Fprintf(hash, "%s\n", s.settings.Get().Name)
	}

	for _, d := range s.knownDevices(new(Device)) {
		fmt.Fprintf(hash, "%s\x00%s\x00%s\x00%s\x00%s\x00%d\x00%v\n",
			d.ID, d.Name, d.Model, d.Firmware, d.IP, d.Port, d.Departure)
	}

	snap.Devices = strconv.FormatUint(hash.Sum64(), 36)
}

// presetsRevision is a short hash of what the preset slots hold. It hashes the presets
// as they are served, every field included, so a change only to a logo or to a
// field added later still tells open pages to re-read them.
func presetsRevision(ps []speaker.Preset) string {
	hash := fnv.New64a()

	err := json.NewEncoder(hash).Encode(ps)
	if err != nil { // a hash.Hash never fails a write, and presets always encode
		return ""
	}

	return strconv.FormatUint(hash.Sum64(), 36)
}

// events streams live speaker state to one browser over Server-Sent Events.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if _, ok := w.(http.Flusher); !ok {
		apiError(w, http.StatusInternalServerError, "streaming unsupported")

		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // don't let a reverse proxy buffer the stream

	frames, unsubscribe, ok := s.hub.subscribe()
	if !ok {
		apiError(w, http.StatusServiceUnavailable, "too many event streams")

		return
	}
	defer unsubscribe()

	stream := s.newSSEStream(w)
	if stream.send("retry: 3000\n\n") != nil { // tell EventSource how fast to reconnect
		return
	}

	heartbeat := time.NewTicker(eventsHeartbeat)
	defer heartbeat.Stop()

	for {
		var err error

		select {
		case <-r.Context().Done():
			return
		case b, ok := <-frames:
			if !ok {
				return
			}

			err = stream.send("event: state\ndata: %s\n\n", b)
		case <-heartbeat.C:
			err = stream.send("event: ping\ndata:\n\n")
		}

		if err != nil {
			return // the client stopped reading: free its slot
		}
	}
}
