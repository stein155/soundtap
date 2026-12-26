// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/scenes"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/web"
)

// selfID is the id of the speaker newServer makes.
const selfID = "000000000000"

// sceneOn is a scene as a client sends it, on speakers at volume 10, 11, ...
func sceneOn(name string, ids ...string) string {
	rooms := make([]string, 0, len(ids))
	for i, id := range ids {
		rooms = append(rooms, fmt.Sprintf(`{"id":%q,"name":%q,"volume":%d}`, id, "Room "+id, 10+i))
	}

	return fmt.Sprintf(`{"name":%q,"item":{"source":"TUNEIN","name":"Radio 538","location":"s6712",`+
		`"art":"http://x.example/538.png"},"rooms":[%s]}`, name, strings.Join(rooms, ","))
}

// podcastScene is a scene that plays a podcast.
func podcastScene(location string, ids ...string) string {
	scene := strings.Replace(sceneOn("Show", ids...), "TUNEIN", "PODCAST", 1)

	return strings.Replace(scene, "s6712", location, 1)
}

// made adds a scene and returns its id.
func made(t *testing.T, handler http.Handler, scene string) string {
	t.Helper()

	rec := do(t, handler, "POST", "/api/scenes", scene)

	var kept scenes.Scene

	err := json.Unmarshal(rec.Body.Bytes(), &kept)
	if rec.Code != http.StatusOK || err != nil || kept.ID == "" {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}

	return kept.ID
}

func sceneNames(t *testing.T, handler http.Handler) []string {
	t.Helper()

	var body struct {
		Scenes []scenes.Scene `json:"scenes"`
	}

	err := json.Unmarshal(do(t, handler, "GET", "/api/scenes", "").Body.Bytes(), &body)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(body.Scenes))
	for _, scene := range body.Scenes {
		names = append(names, scene.Name)
	}

	return names
}

// peerRoom is another speaker, which writes down what it is asked to do.
type peerRoom struct {
	mu    sync.Mutex
	asked []string
	// answers are a GET's, by path; refuse are the writes it turns down, and how often.
	answers map[string]string
	refuse  map[string]int
	// never is part of a write it always turns down, "" for none. A write to the path held
	// waits until release is closed.
	never, held string
	release     chan struct{}
	// host is where it listens, host:port.
	host string
}

func (p *peerRoom) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	p.mu.Lock()
	defer p.mu.Unlock()

	if r.Method == http.MethodGet {
		answer, known := p.answers[r.URL.Path]
		if !known {
			http.Error(w, "{}", http.StatusNotFound)

			return
		}

		_, _ = io.WriteString(w, answer)

		return
	}

	asked := strings.TrimPrefix(r.URL.Path, "/api/") + " " + string(body)
	p.asked = append(p.asked, asked)

	if p.held == r.URL.Path {
		p.mu.Unlock()

		select {
		case <-p.release:
		case <-r.Context().Done():
		}

		p.mu.Lock()
	}

	if p.refuse[r.URL.Path] > 0 || p.never != "" && strings.Contains(asked, p.never) {
		p.refuse[r.URL.Path]--

		http.Error(w, "{}", http.StatusConflict)

		return
	}

	if r.URL.Path == "/api/multiroom/follow" {
		p.answers["/api/multiroom/leader"] = string(body)
	}

	_, _ = io.WriteString(w, "{}")
}

func (p *peerRoom) was(part string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return slices.ContainsFunc(p.asked, func(asked string) bool { return strings.Contains(asked, part) })
}

// refusing changes what it always turns down.
func (p *peerRoom) refusing(part string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.never = part
}

// joinPeer puts a speaker with this id on the network srv sees, and returns where it listens.
func joinPeer(t *testing.T, srv *web.Server, peerID string, handler http.Handler) string {
	t.Helper()

	peer := httptest.NewServer(handler)
	t.Cleanup(peer.Close)

	host, port, err := net.SplitHostPort(peer.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		t.Fatal(err)
	}

	srv.SetDevice(web.Device{ID: peerID, Name: "Speaker " + peerID, IP: host, Port: uint16(number)})

	return peer.Listener.Addr().String()
}

// room adds a speaker that plays now, and says so with source and what it follows.
func room(t *testing.T, srv *web.Server, peerID, source, follows string) *peerRoom {
	t.Helper()

	peer := &peerRoom{
		mu: sync.Mutex{}, asked: nil, refuse: map[string]int{},
		never: "", held: "", release: make(chan struct{}), host: "",
		answers: map[string]string{
			"/api/info":             fmt.Sprintf(`{"id":%q}`, peerID),
			"/api/now":              fmt.Sprintf(`{"source":%q,"playStatus":"PLAY_STATE"}`, source),
			"/api/multiroom/leader": fmt.Sprintf(`{"host":%q}`, follows),
			"/api/channel":          `{"channel":"stereo"}`,
			"/api/volume":           `{"volume":33}`,
		},
	}
	host := joinPeer(t, srv, peerID, peer)

	peer.mu.Lock()
	defer peer.mu.Unlock()

	peer.host = host

	return peer
}

// startedRoom is what the answer to a start says of one speaker.
type startedRoom struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// started starts the scene and returns "id state" for each of its speakers, and the reason
// after it when there is one.
func started(t *testing.T, handler http.Handler, id string) []string {
	t.Helper()

	rec := do(t, handler, "POST", "/api/scenes/"+id+"/start", "")

	var body struct {
		Rooms []startedRoom `json:"rooms"`
	}

	err := json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusOK || err != nil {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}

	out := make([]string, 0, len(body.Rooms))
	for _, one := range body.Rooms {
		out = append(out, strings.TrimSpace(one.ID+" "+one.State+" "+one.Reason))
	}

	return out
}

// homeServer is a speaker that knows its own address, as one on a network does.
func homeServer(t *testing.T) (*web.Server, *speakerstate.Speaker) {
	t.Helper()

	srv, spk, _ := newServerSrv(t)
	srv.AttachForTest(func(hooks *web.Attached) {
		hooks.Audio.SelfAddress = func(context.Context) string { return "192.168.1.42" }
	})
	spk.OnScenePreset(func(id string) { srv.PlayScene(context.Background(), id) })

	return srv, spk
}

func TestScenesAreKeptChangedAndDeleted(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	sceneID := made(t, handler, sceneOn("  Radio ", "A"))

	if got := sceneNames(t, handler); !slices.Equal(got, []string{"Radio"}) {
		t.Fatalf("got %v", got)
	}

	if rec := do(t, handler, "PUT", "/api/scenes/"+sceneID, sceneOn("Party", "A")); rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}

	if got := sceneNames(t, handler); !slices.Equal(got, []string{"Party"}) {
		t.Fatalf("got %v", got)
	}

	for want, request := range map[int]string{
		http.StatusNoContent: "DELETE /api/scenes/" + sceneID,
		http.StatusNotFound:  "POST /api/scenes/" + sceneID + "/start",
	} {
		if want == http.StatusNotFound {
			do(t, handler, "DELETE", "/api/scenes/"+sceneID, "")
		}

		method, path, _ := strings.Cut(request, " ")
		if rec := do(t, handler, method, path, ""); rec.Code != want && want == http.StatusNotFound {
			t.Errorf("%s: %d", request, rec.Code)
		}
	}

	if got := sceneNames(t, handler); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestASceneNoSpeakerCanPlayIsRefused(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	for name, scene := range map[string]string{
		"no speaker": sceneOn("Radio"),
		"no name":    sceneOn(" ", "A"),
		"bluetooth":  strings.Replace(sceneOn("Radio", "A"), "TUNEIN", "BLUETOOTH", 1),
		"no JSON":    "{",
		"no feed":    podcastScene("new:", "A"),
		"no pick":    podcastScene("https://pod.example/feed", "A"),
		"a typo":     strings.Replace(sceneOn("Radio", "A"), "rooms", "roms", 1),
	} {
		if rec := do(t, handler, "POST", "/api/scenes", scene); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

// The scene plays here, at its volume, and brings the others in at theirs; one that is not
// there is named and holds nobody up.
func TestStartingASceneBringsItsSpeakersTogether(t *testing.T) {
	t.Parallel()

	srv, spk := homeServer(t)
	kitchen, attic := room(t, srv, "KITCHEN", "STANDBY", ""), room(t, srv, "ATTIC", "TUNEIN", "")
	kitchen.refuse["/api/multiroom/follow"] = 1 // it still has a listener that leaves
	handler := srv.Handler()

	got := started(t, handler, made(t, handler, sceneOn("Radio", selfID, "KITCHEN", "GONE")))
	if want := []string{selfID + " playing", "KITCHEN playing", "GONE offline"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	now, _ := spk.NowPlaying(t.Context())
	level, _ := spk.Volume(t.Context())

	if now.Source != "TUNEIN" || now.StationID != "s6712" || level != 10 {
		t.Errorf("here plays %+v at %d", now, level)
	}

	if !kitchen.was(`multiroom/follow {"host":"192.168.1.42"`) || !kitchen.was(`volume {"volume":11}`) ||
		!kitchen.was(`mute {"muted":false}`) {
		t.Errorf("the kitchen was asked %q", kitchen.asked)
	}

	if len(attic.asked) != 0 {
		t.Errorf("the attic takes no part and was asked %q", attic.asked)
	}
}

// A podcast starts with the request a page makes for it, on the speaker that leads.
func TestASceneStartsAPodcast(t *testing.T) {
	t.Parallel()

	srv, _ := homeServer(t)
	kitchen := room(t, srv, "KITCHEN", "STANDBY", "")
	handler := srv.Handler()

	got := started(t, handler, made(t, handler, podcastScene("new:https://pod.example/feed", "KITCHEN")))
	if want := []string{"KITCHEN playing"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if !kitchen.was(`podcasts/play {"feed":"https://pod.example/feed","pick":"new"}`) {
		t.Errorf("the kitchen was asked %q", kitchen.asked)
	}
}

// A speaker that starts a scene it takes no part in keeps doing what it did.
func TestASceneForOtherSpeakersLeavesThisOneAlone(t *testing.T) {
	t.Parallel()

	srv, spk := homeServer(t)
	kitchen := room(t, srv, "KITCHEN", "STANDBY", "10.0.0.9")
	handler := srv.Handler()
	sceneID := made(t, handler, sceneOn("Radio", "KITCHEN"))
	rec := do(t, handler, "PUT", "/api/presets/2", `{"source":"SCENE","location":"`+sceneID+`","name":"x"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("preset: %d %s", rec.Code, rec.Body)
	}

	spk.ApplyKey("PRESET_2")

	for deadline := time.Now().Add(10 * time.Second); !kitchen.was("play {"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the key did not start the scene: %q", kitchen.asked)
		}
	}

	if !kitchen.was(`multiroom/follow {"host":""}`) {
		t.Errorf("the kitchen did not leave its group first: %q", kitchen.asked)
	}

	if now, _ := spk.NowPlaying(t.Context()); now.Source != "STANDBY" {
		t.Errorf("this speaker plays %q", now.Source)
	}
}

// Whoever listened along with a speaker of the scene and takes no part plays the station on.
func TestListenersOutsideTheScenePlayOn(t *testing.T) {
	t.Parallel()

	srv, spk := homeServer(t)

	err := spk.Select(t.Context(), "TUNEIN", "stationurl", speaker.StationLocation("s24896"), "Jazz", "", "")
	if err != nil {
		t.Fatal(err)
	}

	attic := room(t, srv, "ATTIC", "MULTIROOM", "192.168.1.42")
	handler := srv.Handler()

	got := started(t, handler, made(t, handler, sceneOn("Radio", selfID)))
	if !slices.Equal(got, []string{selfID + " playing"}) {
		t.Fatalf("got %v", got)
	}

	want := []string{
		`multiroom/follow {"host":""}`, `play {"name":"Jazz","stationId":"s24896"}`, `volume {"volume":33}`,
	}
	if !slices.Equal(attic.asked, want) {
		t.Fatalf("the attic was asked %q, want %q", attic.asked, want)
	}
}

func TestASceneThatCannotPlayFails(t *testing.T) {
	t.Parallel()

	srv, _ := homeServer(t)
	kitchen := room(t, srv, "KITCHEN", "STANDBY", "")
	kitchen.refuse["/api/play"] = 1
	handler := srv.Handler()

	got := started(t, handler, made(t, handler, sceneOn("Radio", "KITCHEN")))
	if !slices.Equal(got, []string{"KITCHEN failed"}) {
		t.Fatalf("got %v", got)
	}
}

// A Spotify scene plays on the speaker linked to Spotify; when none of its speakers is, each
// says that is why it does not play.
func TestASpotifySceneNeedsALinkedSpeaker(t *testing.T) {
	t.Parallel()

	srv, _ := homeServer(t)
	kitchen, attic := room(t, srv, "KITCHEN", "STANDBY", ""), room(t, srv, "ATTIC", "STANDBY", "")
	handler := srv.Handler()
	jazz := func(ids ...string) string {
		return strings.Replace(sceneOn("Jazz", ids...), `"source":"TUNEIN","name":"Radio 538","location":"s6712"`,
			`"source":"SPOTIFY","name":"Jazz","location":"spotify:playlist:37i9dQZF1DXbITWG1ZJKYt"`, 1)
	}

	want := []string{selfID + " failed spotifyNotLinked", "KITCHEN failed spotifyNotLinked"}

	got := started(t, handler, made(t, handler, jazz(selfID, "KITCHEN")))
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	attic.mu.Lock()
	attic.answers["/api/spotify/status"] = `{"authenticated":true}`
	attic.mu.Unlock()

	got = started(t, handler, made(t, handler, jazz("KITCHEN", "ATTIC")))
	if want = []string{"KITCHEN playing", "ATTIC playing"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if !attic.was("spotify/play") || kitchen.was("spotify/play") {
		t.Errorf("the attic was asked %q, the kitchen %q", attic.asked, kitchen.asked)
	}
}

// The preset takes the scene's name and picture, follows a change, and goes with the scene.
func TestAPresetFollowsItsScene(t *testing.T) {
	t.Parallel()

	handler, spk := newServer(t)
	sceneID := made(t, handler, sceneOn("Radio", "A"))

	rec := do(t, handler, "PUT", "/api/presets/1", `{"source":"SCENE","location":"nope","name":"x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown scene: %d", rec.Code)
	}

	do(t, handler, "PUT", "/api/presets/3", `{"source":"SCENE","location":"`+sceneID+`","name":"x"}`)

	preset := func() speaker.Preset {
		presets, err := spk.Presets(t.Context())
		if err != nil || len(presets) > 1 {
			t.Fatalf("presets %+v %v", presets, err)
		}

		return append(presets, speaker.Preset{})[0]
	}

	want := speaker.Preset{
		Slot: 3, Name: "Radio", StationID: "", Source: "SCENE", Type: "scene", Location: sceneID,
		Logo: "http://x.example/538.png",
	}
	if got := preset(); got != want {
		t.Fatalf("got %+v", got)
	}

	do(t, handler, "PUT", "/api/scenes/"+sceneID, sceneOn("Party", "A"))

	if got := preset(); got.Name != "Party" {
		t.Fatalf("got %+v", got)
	}

	do(t, handler, "DELETE", "/api/scenes/"+sceneID, "")

	if got := preset(); got.Slot != 0 {
		t.Fatalf("still there: %+v", got)
	}
}

// Two speakers exchange what they have once, and a deletion reaches the one that was away.
func TestSpeakersExchangeTheirScenes(t *testing.T) {
	t.Parallel()

	here, _, _ := newServerSrv(t)
	there, _, _ := newServerSrv(t)
	requests := 0
	counted := there.Handler()

	joinPeer(t, here, "THERE", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/info" {
			_, _ = io.WriteString(w, `{"id":"THERE"}`)

			return
		}

		requests++

		counted.ServeHTTP(w, r)
	}))

	told, handler := map[string]uint64{}, here.Handler()
	mine := made(t, handler, sceneOn("Mine", "A"))
	made(t, counted, sceneOn("Theirs", "A"))

	for range 3 {
		here.SyncScenesForTest(t.Context(), told)
	}
	// One to exchange, one to pass on what came of it, and none after that.
	if requests != 2 {
		t.Errorf("%d requests", requests)
	}

	// Made in the same millisecond, the two sort by the random end of their ids.
	for _, each := range []http.Handler{handler, counted} {
		if got := slices.Sorted(slices.Values(sceneNames(t, each))); !slices.Equal(got, []string{"Mine", "Theirs"}) {
			t.Errorf("got %v", got)
		}
	}

	do(t, handler, "DELETE", "/api/scenes/"+mine, "")
	here.SyncScenesForTest(t.Context(), told)

	if got := sceneNames(t, counted); !slices.Equal(got, []string{"Theirs"}) {
		t.Errorf("got %v", got)
	}
}

// A speaker on an older SoundTap has no such route: it is asked once, not every round.
func TestAnOlderSpeakerIsNotAskedAgain(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	old := room(t, srv, "OLD", "STANDBY", "")
	old.refuse["/api/scenes/sync"] = 5

	told := map[string]uint64{}
	for range 3 {
		srv.SyncScenesForTest(t.Context(), told)
	}

	if len(old.asked) != 1 {
		t.Fatalf("asked %q", old.asked)
	}
}

func TestABackupBringsScenesBack(t *testing.T) {
	t.Parallel()

	handler, spk := newServer(t)
	sceneID := made(t, handler, sceneOn("Radio", "A"))
	do(t, handler, "PUT", "/api/presets/3", `{"source":"SCENE","location":"`+sceneID+`","name":"x"}`)

	backup := do(t, handler, "GET", "/api/backup", "").Body.String()

	do(t, handler, "DELETE", "/api/scenes/"+sceneID, "")
	made(t, handler, sceneOn("Newer", "A"))

	if rec := do(t, handler, "POST", "/api/restore", backup); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	if got := sceneNames(t, handler); !slices.Equal(got, []string{"Radio", "Newer"}) {
		t.Fatalf("got %v", got)
	}

	presets, _ := spk.Presets(t.Context())
	if len(presets) != 1 || presets[0].Location != sceneID || presets[0].Source != "SCENE" {
		t.Fatalf("presets %+v", presets)
	}
}

// Of two speakers linked to two Spotify accounts, the one whose account opens the scene's
// playlist plays it, such as a private one only that account keeps.
func TestASpotifySceneGoesToTheAccountWithThePlaylist(t *testing.T) {
	t.Parallel()

	srv, _ := homeServer(t)
	kitchen, attic := room(t, srv, "KITCHEN", "STANDBY", ""), room(t, srv, "ATTIC", "STANDBY", "")

	for _, linked := range []*peerRoom{kitchen, attic} {
		linked.mu.Lock()
		linked.answers["/api/spotify/status"] = `{"authenticated":true}`
		linked.mu.Unlock()
	}

	attic.mu.Lock()
	attic.answers["/api/spotify/playlists/37i9dQZF1DXbITWG1ZJKYt"] = `{"name":"Jazz"}`
	attic.mu.Unlock()

	handler := srv.Handler()
	scene := strings.Replace(sceneOn("Jazz", "KITCHEN", "ATTIC"),
		`"source":"TUNEIN","name":"Radio 538","location":"s6712"`,
		`"source":"SPOTIFY","name":"Jazz","location":"spotify:playlist:37i9dQZF1DXbITWG1ZJKYt"`, 1)

	got := started(t, handler, made(t, handler, scene))
	if want := []string{"KITCHEN playing", "ATTIC playing"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if !attic.was("spotify/play") || kitchen.was("spotify/play") {
		t.Errorf("the attic was asked %q, the kitchen %q", attic.asked, kitchen.asked)
	}
}
