// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/supervise"
)

// spawn is one decoder runPlayer started: the URL it was given and the pid file the
// stand-in writes.
type spawn struct {
	url string
	pid string
}

// fakeDecoder makes the player run with cfg start `sh -c script` instead of ffmpeg, and
// play addresses that do not answer as they are, and reports each start on the returned
// channel. The script runs with $PIDFILE set.
func fakeDecoder(t *testing.T, cfg *Config, script string) <-chan spawn {
	t.Helper()
	dir := t.TempDir()
	spawns := make(chan spawn, 16)
	n := 0
	cfg.decoder = func(ctx context.Context, _, _ string, args ...string) (*exec.Cmd, error) {
		n++
		pid := filepath.Join(dir, strconv.Itoa(n))

		url := ""
		if i := slices.Index(args, "-i"); i >= 0 && i+1 < len(args) {
			url = args[i+1]
		}

		cmd := exec.CommandContext(ctx, "sh", "-c", script)

		cmd.Env = append(os.Environ(), "PIDFILE="+pid)
		spawns <- spawn{url, pid}

		return cmd, nil
	}
	cfg.resolve = func(_ context.Context, url string) string { return url }

	return spawns
}

// The names and statuses the tests select and wait for, as in the API.
const (
	sourceAirPlay = "AIRPLAY"
	playPlaying   = "PLAY_STATE"
	playBuffering = "BUFFERING_STATE"
	playStopped   = "STOP_STATE"
)

// testConfig is the player's config in a test: its own receivers and stream cache.
func testConfig() *Config {
	return &Config{
		Sink: "", Health: nil, Flush: nil, StreamEnded: nil, MarkStreamEnd: nil,
		Receivers: supervise.NewProcesses(), Handoff: nil, Streams: newCache(), DecoderUser: "",
		decoder: nil, resolve: nil, playlist: nil, readAhead: nil, episode: nil, outageBuffering: 0, outageGiveUp: 0,
	}
}

func startPlayer(t *testing.T, resolver Resolver) *speakerstate.Speaker {
	t.Helper()

	return startPlayerWith(t, resolver, testConfig())
}

func startPlayerWith(t *testing.T, resolver Resolver, cfg *Config) *speakerstate.Speaker {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	speakerState := speakerstate.New()

	done := make(chan struct{})
	go func() {
		defer close(done)

		Run(ctx, speakerState, resolver, *cfg, slog.New(slog.DiscardHandler))
	}()

	t.Cleanup(func() { cancel(); <-done })

	return speakerState
}

func selectUPnP(t *testing.T, speakerState *speakerstate.Speaker, url string) {
	t.Helper()

	err := speakerState.Select(t.Context(), sourceUPnP, "", url, "track", "", "")
	if err != nil {
		t.Fatal(err)
	}
}

func nextSpawn(t *testing.T, spawns <-chan spawn, within time.Duration) spawn {
	t.Helper()

	select {
	case s := <-spawns:
		return s
	case <-time.After(within):
		t.Fatalf("no decoder started within %v", within)

		return spawn{url: "", pid: ""}
	}
}

func noSpawn(t *testing.T, spawns <-chan spawn, within time.Duration) {
	t.Helper()

	select {
	case s := <-spawns:
		t.Fatalf("decoder started again for %s", s.url)
	case <-time.After(within):
	}
}

// running waits until the stand-in has written pidFile and returns its pid.
func running(t *testing.T, pidFile string) int {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(pidFile)
		if pid, _ := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
			return pid
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("decoder %s never ran", pidFile)

	return 0
}

// gone waits until process pid has exited.
func gone(t *testing.T, pid int) {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("decoder %d still running", pid)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func waitStatus(t *testing.T, speakerState *speakerstate.Speaker, want string) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for speakerState.StatusSnapshot().PlayStatus != want {
		if time.Now().After(deadline) {
			t.Fatalf("play status %s, want %s", speakerState.StatusSnapshot().PlayStatus, want)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

const (
	trackA = "http://192.168.1.10/a.flac"
	trackB = "http://192.168.1.10/b.flac"
)

// A decoder that dies at once is started again after the backoff, not left dead.
func TestRunPlayerRetriesADecoderThatDies(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, "exit 1")
	speakerState := startPlayerWith(t, nil, cfg)
	selectUPnP(t, speakerState, trackA)
	first := nextSpawn(t, spawns, 2*time.Second)
	firstAt := time.Now()

	again := nextSpawn(t, spawns, retryBackoffMin+3*time.Second)
	if first.url != trackA || again.url != trackA {
		t.Fatalf("started %s then %s, want %s twice", first.url, again.url, trackA)
	}

	if waited := time.Since(firstAt); waited < retryBackoffMin/2 {
		t.Fatalf("retried after %v, want the %v backoff", waited, retryBackoffMin)
	}
}

// A UPnP file that plays to its end reports STOP and is not started again.
func TestRunPlayerUPnPTrackEndIsNotADrop(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, "exit 0")
	speakerState := startPlayerWith(t, nil, cfg)
	selectUPnP(t, speakerState, trackA)
	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, speakerState, playStopped)
	noSpawn(t, spawns, retryBackoffMin+time.Second)
}

// An episode whose decoder exits 0 is told as ended either way; as broken off when ffmpeg's
// last words were those of ffmpeg 9.1 on a connection closed mid-file (a stand-in server
// that cut it at a third, playbackInput's options), not when the file itself ran out, also
// after a reconnect that got the rest. The end is told once the Mixer has played it out.
func TestRunPlayerTellsAnEpisodeThatBrokeOff(t *testing.T) {
	t.Parallel()

	for script, brokeOff := range map[string]bool{
		"exit 0": false,
		`echo '[http @ 0x1] Stream ends prematurely at 640328, should be 1920984' >&2
		 echo '[http @ 0x1] Will reconnect at 640328 in 0 second(s), error=I/O error.' >&2
		 exit 0`: false,
		`echo '[http @ 0x1] Stream ends prematurely at 640328, should be 1920984' >&2
		 echo '[in#0/mp3 @ 0x2] Error during demuxing: I/O error' >&2
		 exit 0`: true,
	} {
		cfg := testConfig()
		spawns := fakeDecoder(t, cfg, script)
		playedOut := make(chan struct{})
		cfg.MarkStreamEnd = func() <-chan struct{} { return playedOut }
		speakerState := startPlayerWith(t, nil, cfg)

		err := speakerState.PlayPodcast(t.Context(), &podcasts.Track{
			Feed: "https://feeds.example.org/a.xml", Episode: "1", URL: trackA, Title: "One", Show: "Broncode",
			Art: "", Start: 0, Duration: time.Hour,
		}, "new:https://feeds.example.org/a.xml")
		if err != nil {
			t.Fatal(err)
		}

		nextSpawn(t, spawns, 2*time.Second)
		time.Sleep(100 * time.Millisecond)

		if left := speakerState.TakePodcasts(); len(left) != 0 {
			t.Errorf("%q: told %+v before it played out", script, left)
		}

		close(playedOut)
		waitStatus(t, speakerState, playStopped)

		left := speakerState.TakePodcasts()
		if len(left) != 1 || !left[0].Ended || left[0].BrokeOff != brokeOff {
			t.Errorf("%q: told %+v", script, left)
		}
	}
}

// A UPnP file that plays to its end tells the Mixer its stream ended, so the tail running
// out is no underrun; the next track tells it a stream plays again.
func TestRunPlayerUPnPTrackEndEndsTheStream(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, "exit 0")
	ended := make(chan bool, 16)
	cfg.StreamEnded = func(e bool) { ended <- e }
	speakerState := startPlayerWith(t, nil, cfg)

	selectUPnP(t, speakerState, trackA)
	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, speakerState, playStopped)
	selectUPnP(t, speakerState, trackB)
	nextSpawn(t, spawns, 2*time.Second)

	// Initial idle setup may report false before track A starts. Check the transition
	// through ended back to playing, allowing those extra initial false reports.
	var got []bool

	deadline := time.After(2 * time.Second)

	for {
		select {
		case e := <-ended:
			got = append(got, e)
			if len(got) >= 3 && !e && got[len(got)-2] && !got[len(got)-3] {
				return
			}
		case <-deadline:
			t.Fatalf("stream ended reports %v, want false, true, false in order", got)
		}
	}
}

// A new selection kills the running decoder and starts one for the new location.
func TestRunPlayerNewSelectionReplacesTheDecoder(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	speakerState := startPlayerWith(t, nil, cfg)
	selectUPnP(t, speakerState, trackA)
	pid := running(t, nextSpawn(t, spawns, 2*time.Second).pid)
	selectUPnP(t, speakerState, trackB)

	if second := nextSpawn(t, spawns, 2*time.Second); second.url != trackB {
		t.Fatalf("started %s, want %s", second.url, trackB)
	}

	gone(t, pid)
}

// Pause stops the decoder; play starts it again.
func TestRunPlayerPauseStopsAndPlayResumes(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	speakerState := startPlayerWith(t, nil, cfg)
	selectUPnP(t, speakerState, trackA)
	pid := running(t, nextSpawn(t, spawns, 2*time.Second).pid)
	waitStatus(t, speakerState, playPlaying)
	speakerState.ApplyKey("PAUSE")
	waitStatus(t, speakerState, statusPaused)
	gone(t, pid)
	speakerState.ApplyKey("PLAY")

	if again := nextSpawn(t, spawns, 2*time.Second); again.url != trackA {
		t.Fatalf("resumed %s, want %s", again.url, trackA)
	}
}

// A stream selected over a receiver stops that receiver before its decoder starts, so
// the two never write the bus together; the receiver taking over again stops the decoder.
func TestRunPlayerPreemptsTheOtherSource(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	stopped := make(chan struct{}, 4)

	// The loop flushes on every pass that changes the stream, after preempting: the
	// signal that it has seen a state, so AirPlay is the previous source, not skipped.
	flushed := make(chan struct{}, 4)
	cfg.Flush = func() { flushed <- struct{}{} }
	t.Cleanup(cfg.Receivers.Register(sourceAirPlay, func() { stopped <- struct{}{} }, nil))
	speakerState := startPlayerWith(t, nil, cfg)
	passed := func() {
		t.Helper()

		select {
		case <-flushed:
		case <-time.After(2 * time.Second):
			t.Fatal("the player did not pick up the state")
		}
	}
	passed() // the first pass, on the state at start

	err := speakerState.SetSource(t.Context(), sourceAirPlay)
	if err != nil {
		t.Fatal(err)
	}

	passed()
	selectUPnP(t, speakerState, trackA)
	pid := running(t, nextSpawn(t, spawns, 2*time.Second).pid)

	select {
	case <-stopped:
	default:
		t.Fatal("decoder started without stopping AirPlay first")
	}

	err = speakerState.SetSource(t.Context(), sourceAirPlay)
	if err != nil {
		t.Fatal(err)
	}

	gone(t, pid)
	noSpawn(t, spawns, 500*time.Millisecond)
}

// A station whose stream dies is retried on the next stream the station lists, not the
// same dead one.
func TestRunPlayerRetriesTheNextStreamCandidate(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, "exit 1")
	// Port 1 refuses at once, so the read-ahead declines and ffmpeg gets the URL itself.
	streams := []string{"http://127.0.0.1:1/a.mp3", "http://127.0.0.1:1/b.mp3"}
	// The player reads the stream cache it was given, and a cached list is re-resolved
	// (back to its first URL) after one failure. The test's own cache starts empty, so
	// no other test decides which URL comes second.
	const loc = "/v1/playback/station/s12345"

	speakerState := startPlayerWith(t, answering(streams...), cfg)

	err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl", loc, "Radio", "", "")
	if err != nil {
		t.Fatal(err)
	}

	first := nextSpawn(t, spawns, 5*time.Second)

	second := nextSpawn(t, spawns, retryBackoffMin+5*time.Second)
	if first.url != streams[0] || second.url != streams[1] {
		t.Fatalf("started %s then %s, want %v", first.url, second.url, streams)
	}
}

// roundTripFunc serves a test's HTTP without a network.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A DLNA controller that hands over a .pls gets its first stream played, not the
// playlist file, which ffmpeg cannot open.
func TestRunPlayerUPnPPlaylistPlaysItsStream(t *testing.T) {
	t.Parallel()

	const stream = "http://192.168.1.10:8000/live.mp3"

	cfg := testConfig()
	cfg.playlist = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		body := "[playlist]\nNumberOfEntries=1\nFile1=" + stream + "\n"

		return &http.Response{
			StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{},
		}, nil
	})}

	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	speakerState := startPlayerWith(t, nil, cfg)
	selectUPnP(t, speakerState, "http://192.168.1.10/radio.pls")

	if got := nextSpawn(t, spawns, 2*time.Second); got.url != stream {
		t.Fatalf("started %s, want %s", got.url, stream)
	}
}

// A stream that played and then drops shows buffering, not stopped, while it retries; after
// outageGiveUp the player stops trying, and PLAY tunes in again.
func TestRunPlayerDropBuffersThenGivesUp(t *testing.T) {
	t.Parallel()

	once := filepath.Join(t.TempDir(), "played")
	cfg := testConfig()
	cfg.outageBuffering, cfg.outageGiveUp = time.Minute, 4*time.Second
	spawns := fakeDecoder(t, cfg, `if [ ! -e `+once+` ]; then touch `+once+`; sleep 3; fi; exit 1`)
	speakerState := startPlayerWith(t, nil, cfg)
	selectUPnP(t, speakerState, trackA)
	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, speakerState, playPlaying)
	nextSpawn(t, spawns, 5*time.Second) // the first retry, 2 s after the drop

	if st := speakerState.StatusSnapshot().PlayStatus; st != playBuffering {
		t.Fatalf("play status %s during the outage, want %s", st, playBuffering)
	}

	nextSpawn(t, spawns, 6*time.Second) // the second, 4 s later; it fails past outageGiveUp
	waitStatus(t, speakerState, playStopped)
	noSpawn(t, spawns, 10*time.Second)
	speakerState.ApplyKey("PLAY")
	nextSpawn(t, spawns, 2*time.Second)
}

// A decoder can finish before its audio has played; the next track must retain its tail.
func TestUPnPNextTrackKeepsFinishedDecoderTail(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, "exit 0")
	flushed := make(chan struct{}, 16)
	cfg.Flush = func() { flushed <- struct{}{} }
	spk := startPlayerWith(t, nil, cfg)
	selectUPnP(t, spk, trackA)
	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, spk, playStopped)

	for len(flushed) > 0 {
		<-flushed
	}

	selectUPnP(t, spk, trackB)
	nextSpawn(t, spawns, 2*time.Second)

	select {
	case <-flushed:
		t.Fatal("next track flushed the previous decoder's remaining audio")
	default:
	}
}

func TestUPnPWaitsForMixerBeforeStopping(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, "exit 0")
	drained := make(chan struct{})
	marked := make(chan struct{}, 1)
	cfg.MarkStreamEnd = func() <-chan struct{} {
		marked <- struct{}{}

		return drained
	}
	spk := startPlayerWith(t, nil, cfg)
	selectUPnP(t, spk, trackA)
	nextSpawn(t, spawns, 2*time.Second)

	select {
	case <-marked:
	case <-time.After(2 * time.Second):
		t.Fatal("decoder exit did not request mixer marker")
	}

	got := spk.StatusSnapshot().PlayStatus
	if got == playStopped {
		t.Fatal("stopped before the mixer drained")
	}

	close(drained)
	waitStatus(t, spk, playStopped)
}

// Another source's claim stops the decoder before it returns, ahead of the state change:
// left to the loop, the decoder wrote the bus next to the new source until the loop woke.
func TestRunPlayerYieldsTheBusBeforeTheStateChanges(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	speakerState := startPlayerWith(t, nil, cfg)
	selectUPnP(t, speakerState, trackA)
	pid := running(t, nextSpawn(t, spawns, 2*time.Second).pid)

	cfg.Receivers.Preempt(sourceUPnP, sourceAirPlay)

	if syscall.Kill(pid, 0) == nil {
		t.Fatal("the decoder still runs after the preempt returned")
	}

	err := speakerState.SetSource(t.Context(), sourceAirPlay)
	if err != nil {
		t.Fatal(err)
	}

	noSpawn(t, spawns, retryBackoffMin+time.Second)
}

// A yield whose source change never comes does not leave the stream silent for good.
func TestRunPlayerComesBackWhenTheSourceStays(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	speakerState := startPlayerWith(t, nil, cfg)
	selectUPnP(t, speakerState, trackA)
	running(t, nextSpawn(t, spawns, 2*time.Second).pid)

	cfg.Receivers.Preempt(sourceUPnP, sourceAirPlay)

	if again := nextSpawn(t, spawns, retryBackoffMin+3*time.Second); again.url != trackA {
		t.Fatalf("started %s, want %s again", again.url, trackA)
	}
}

// A station that is opened while the network is away (its DNS lookup times out) is
// tried again later and keeps its read-ahead. Handed to ffmpeg, it played on without
// read-ahead once the network was back, and the next stall was heard (ST20, 2026-12-03).
func TestRunPlayerKeepsReadAheadWhenTheNetworkIsAway(t *testing.T) {
	t.Parallel()

	const station = "http://radio.example/live"

	var mu sync.Mutex

	calls := 0
	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		calls++
		first := calls == 1
		mu.Unlock()

		if first {
			return nil, &net.DNSError{Err: "i/o timeout", Name: r.URL.Hostname(), IsTimeout: true}
		}

		body, _ := io.Pipe() // a live stream: no length, no end

		return &http.Response{
			StatusCode: http.StatusOK, Body: body, ContentLength: -1,
			Header: http.Header{"Content-Type": {"audio/mpeg"}}, Request: r,
		}, nil
	})}

	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	speakerState := startPlayerWith(t, answering(station), cfg)

	err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl", "/v1/playback/station/s12345", "Radio", "", "")
	if err != nil {
		t.Fatal(err)
	}

	if got := nextSpawn(t, spawns, retryBackoffMin+5*time.Second); got.url != pipeInput {
		t.Fatalf("decoder opened %s itself, want the read-ahead on %s", got.url, pipeInput)
	}
}

// A station that answers too slowly for the read-ahead (a timeout after the connection
// was made, such as waiting for its response headers) is not a network that is away:
// it is tried once more, then handed to ffmpeg. Counted as offline, it was retried
// for as long as it stayed slow and never played.
func TestRunPlayerHandsASlowStationToFFmpeg(t *testing.T) {
	t.Parallel()

	const station = "http://radio.example/live"

	var mu sync.Mutex

	calls := 0
	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		mu.Lock()
		calls++
		mu.Unlock()

		return nil, os.ErrDeadlineExceeded // a timeout, not on the dial
	})}

	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	speakerState := startPlayerWith(t, answering(station), cfg)

	err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl", "/v1/playback/station/s12345", "Radio", "", "")
	if err != nil {
		t.Fatal(err)
	}

	if got := nextSpawn(t, spawns, retryBackoffMin+5*time.Second); got.url != station {
		t.Fatalf("decoder opened %s, want ffmpeg on %s", got.url, station)
	}

	mu.Lock()
	defer mu.Unlock()

	if calls != 2 {
		t.Fatalf("read-ahead tried %d times, want 2", calls)
	}
}

// A station listed at a loopback address must not reach ffmpeg when the read-ahead gives
// it up: ffmpeg would open it itself and GET the speaker's own loopback services.
func TestRunPlayerRefusesALoopbackStation(t *testing.T) {
	t.Parallel()

	const station = "http://127.0.0.1:1/live"

	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, os.ErrDeadlineExceeded // handed on to ffmpeg, as a slow station is
	})}

	spawns := fakeDecoder(t, cfg, `echo $$ > "$PIDFILE"; exec sleep 30`)
	cfg.resolve = nil // the real check, not the test's pass-through

	speakerState := startPlayerWith(t, answering(station), cfg)

	err := speakerState.Select(t.Context(), sourceTuneIn, "stationurl", "/v1/playback/station/s12345", "Radio", "", "")
	if err != nil {
		t.Fatal(err)
	}

	noSpawn(t, spawns, retryBackoffMin+5*time.Second)
}
