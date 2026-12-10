// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/upnp"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

const (
	// notificationTimeout bounds playing a notification.
	notificationTimeout = 10 * time.Second
	notifyFetchTimeout  = 5 * time.Second
	// notificationCeiling is the loudest notification on a model that clips above it.
	notificationCeiling = 70
	// defaultNotificationVolume is used when the request names none.
	defaultNotificationVolume = 50
	// minNotificationVolume keeps a notification audible.
	minNotificationVolume = 10
	// currentNotificationVolume asks for the clip at the speaker's own volume.
	currentNotificationVolume = -1
)

// notifyAudioMax caps an uploaded notification clip. SoundTap holds clips in RAM on a
// speaker whose soundtapd runs under a 40 MiB memory limit (cmd/soundtapd memLimit), so it
// is tight: 2 MiB is twelve seconds of CD-quality WAV, 47 s of the 22 kHz mono WAV a local
// TTS engine writes, or two minutes of 128 kbit/s MP3. A doorbell chime or a spoken
// announcement fits; anything longer belongs behind a URL the player fetches itself.
const notifyAudioMax = 2 << 20

// notifyClipBudget is the most uploaded clip bytes held at once, all clips together: the
// oldest go first to make room. Without it eight clips at the cap pinned 32 MiB of the
// daemon's 40 MiB until their TTL ran out.
const notifyClipBudget = 4 << 20

// notifyClipTTL is how long an uploaded clip stays fetchable after upload. The
// notification player fetches it right after the upload, with range requests a seeking
// decoder may repeat; a couple of minutes covers a slow fetch or a retry, after which the
// clip is swept.
const notifyClipTTL = 2 * time.Minute

// maxAudioClips bounds how many uploaded clips we hold at once (oldest evicted first),
// beside the byte budget and the TTL sweep.
const maxAudioClips = 8

// audioClip is one uploaded notification clip, served back to the player on loopback.
type audioClip struct {
	data        []byte
	contentType string
	created     time.Time
	expires     time.Time
}

// speakerNotifyBody is the JSON form of /api/speaker/notify: play a URL the player
// fetches itself (an already-hosted clip, or a Google TTS URL — no hosting needed).
type speakerNotifyBody struct {
	URL    string `json:"url"`
	Volume int    `json:"volume"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	Track  string `json:"track"`
	// An appKey or app_key that clients written for Bose's SoundTouch API still send is
	// accepted and ignored: the decoder skips fields it does not know.
}

// speakerNotify plays an audio notification over what is playing.
// LAN controllers may trigger it; the normal host and CSRF guard still applies.
//
// Two shapes, by Content-Type:
//   - application/json {url,...}: check that the URL can be read, then let the player
//     fetch the clip. Use this for remote clips and for Google TTS.
//   - anything else: the body IS the audio file. SoundTap caches it and serves it back
//     to the player on loopback, so a local caller can provide a chime without hosting it.
//     Metadata comes from the query string (?volume=&artist=&album=&track=); an
//     appKey or app_key parameter is accepted and ignored.
func (s *Server) speakerNotify(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		s.speakerNotifyURL(w, r)

		return
	}

	s.speakerNotifyUpload(w, r)
}

// notifyJSONMax bounds the JSON-URL path of /api/speaker/notify. The guard sets
// the body limit to notifyAudioMax so the upload path has room; for the
// JSON path (a URL + short metadata) a few kilobytes is more than enough.
const notifyJSONMax = 4 << 10

func (s *Server) speakerNotifyURL(w http.ResponseWriter, r *http.Request) {
	var body speakerNotifyBody

	err := decodeJSON(w, r, notifyJSONMax, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	if body.URL == "" {
		apiError(w, http.StatusBadRequest, "url required")

		return
	}

	if !upnp.MediaURL(r.Context(), body.URL) {
		apiError(w, http.StatusBadRequest, "url must be http(s) and not loopback or link-local")

		return
	}

	clipURL, problem := s.probeNotification(r.Context(), body.URL)
	if problem != "" {
		apiError(w, http.StatusBadGateway, problem)

		return
	}

	s.playNotification(w, r, speaker.Notification{
		URL: clipURL, Volume: body.Volume,
		Artist: body.Artist, Album: body.Album, Track: body.Track,
	})
}

// probeNotification follows vetted redirects and checks that the clip can be read before
// a notification can interrupt playback. The decoder uses the final URL directly.
func (s *Server) probeNotification(ctx context.Context, rawURL string) (string, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return "", "invalid clip request"
	}

	resp, err := s.notifyClient.Do(req)
	if err != nil {
		return "", "could not fetch the clip"
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", "clip server returned HTTP " + strconv.Itoa(resp.StatusCode)
	}

	var prefix [512]byte

	read, err := io.ReadFull(resp.Body, prefix[:])
	if read == 0 || (err != nil && !errors.Is(err, io.ErrUnexpectedEOF)) {
		return "", "could not read the clip"
	}

	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))

	detected := http.DetectContentType(prefix[:read])
	if contentType == "text/html" || contentType == "application/json" || strings.HasPrefix(detected, "text/html") {
		return "", "clip server returned a web response instead of audio"
	}

	return resp.Request.URL.String(), ""
}

func (s *Server) speakerNotifyUpload(w http.ResponseWriter, r *http.Request) {
	// Each upload is read whole into memory, and the route is open to the LAN: uploads
	// side by side could take the speaker's RAM. A doorbell sends one at a time.
	if !s.clipUpload.TryLock() {
		apiErrorCode(w, http.StatusServiceUnavailable, apierror.Busy, "another clip is uploading")

		return
	}
	data, err := readClip(r)
	s.clipUpload.Unlock()

	if err != nil {
		// The guard caps the body at notifyAudioMax; a MaxBytesError means too large.
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			apiError(w, http.StatusRequestEntityTooLarge, "audio too large")

			return
		}

		s.badRequest(w, "read audio", err)

		return
	}

	if len(data) == 0 {
		apiError(w, http.StatusBadRequest, "empty audio body")

		return
	}

	if s.notifyBase == "" {
		// Nothing told us where the player can fetch a clip back from.
		apiError(w, http.StatusServiceUnavailable, "notifications unavailable")

		return
	}

	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "audio/mpeg"
	}

	name := s.storeClip(data, ct)

	query := r.URL.Query()
	volume, _ := strconv.Atoi(query.Get("volume"))

	note := speaker.Notification{
		URL:    s.audioURL(name),
		Volume: volume,
		Artist: query.Get("artist"),
		Album:  query.Get("album"),
		Track:  query.Get("track"),
	}
	if !s.playNotification(w, r, note) {
		// The player never got a URL it could fetch, so drop the clip now instead
		// of holding the bytes for the full TTL.
		s.dropClip(name)
	}
}

// readClip reads an uploaded clip whole, into a slice no larger than the clip: a clip is
// held for minutes, and what io.ReadAll leaves over from growing its buffer would be held
// with it. With a Content-Length the clip is read straight into its own size.
func readClip(r *http.Request) ([]byte, error) {
	if n := r.ContentLength; n > notifyAudioMax {
		return nil, &http.MaxBytesError{Limit: notifyAudioMax}
	} else if n > 0 {
		data := make([]byte, n)

		_, err := io.ReadFull(r.Body, data)
		if err != nil {
			return nil, fmt.Errorf("read clip: %w", err)
		}

		return data, nil
	}

	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, fmt.Errorf("read clip: %w", err)
	}

	if cap(data) > len(data) {
		data = bytes.Clone(data)
	}

	return data, nil
}

// playNotification runs the /speaker call and writes the HTTP response. It reports
// whether the request succeeded so callers can clean up on failure.
func (s *Server) playNotification(w http.ResponseWriter, r *http.Request, note speaker.Notification) bool {
	// Notifications interrupt playback and can wake the speaker, so allow more room
	// than the default 4s speaker timeout.
	ctx, cancel := context.WithTimeout(r.Context(), notificationTimeout)
	defer cancel()

	if note.Volume == currentNotificationVolume {
		// A clip at the listening volume: a doorbell as loud as the music it interrupts.
		// The floor still holds, so a muted or nearly silent speaker is heard.
		current, err := s.backend.Volume(ctx)
		if err != nil {
			s.fail(w, "notification failed", err)

			return false
		}

		note.Volume = max(current, minNotificationVolume)
	}

	note.Volume = s.notificationVolume(note.Volume)

	err := s.backend.PlayNotification(ctx, note)
	if err != nil {
		s.fail(w, "notification failed", err)

		return false
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	return true
}

// notificationVolumeMax is the ceiling for this model. The Wireless Link drives its own
// amplifier and is quiet at 70, so it gets the full range; the others clip above it.
func (s *Server) notificationVolumeMax() int {
	model, err := s.fw.Model()
	if err == nil && model == "wla" {
		return maxVolume
	}

	return notificationCeiling
}

func (s *Server) notificationVolume(volume int) int {
	if volume == 0 {
		return defaultNotificationVolume
	}

	ceiling := s.notificationVolumeMax()

	if volume < minNotificationVolume {
		return minNotificationVolume
	}

	if volume > ceiling {
		return ceiling
	}

	return volume
}

// serveAudio hands an uploaded clip back to the player. Loopback-only: the only
// client is soundtapd's own notification player fetching over 127.0.0.1.
func (s *Server) serveAudio(w http.ResponseWriter, r *http.Request) {
	if !s.loopbackOnly(w, r) {
		return
	}

	name := r.PathValue("name")

	s.audioMu.Lock()

	clip := s.builtinClips[name] // permanent clips first
	if clip == nil {
		clip = s.audioClips[name]
		if clip != nil && time.Now().After(clip.expires) {
			clip = nil
		}
	}
	s.audioMu.Unlock()

	if clip == nil {
		http.NotFound(w, r)

		return
	}

	w.Header().Set("Content-Type", clip.contentType)
	// ServeContent handles range requests, which the player's fetcher may use.
	http.ServeContent(w, r, name, clip.created, bytes.NewReader(clip.data))
}

func (*Server) loopbackOnly(w http.ResponseWriter, r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
	}

	apiError(w, http.StatusForbidden, "loopback only")

	return false
}

// storeClip caches an uploaded clip and returns the URL name (id + extension) the
// player will fetch it under. Sweeps expired clips, then evicts the oldest until the new
// clip fits both maxAudioClips and notifyClipBudget.
func (s *Server) storeClip(data []byte, contentType string) string {
	now := time.Now()
	name := clipID() + extForContentType(contentType)

	s.audioMu.Lock()
	defer s.audioMu.Unlock()

	if s.audioClips == nil {
		s.audioClips = make(map[string]*audioClip)
	}

	for k, c := range s.audioClips {
		if now.After(c.expires) {
			delete(s.audioClips, k)
		}
	}

	for len(s.audioClips) > 0 &&
		(len(s.audioClips) >= maxAudioClips || heldClipBytes(s.audioClips)+len(data) > notifyClipBudget) {
		oldest := ""
		for k, c := range s.audioClips {
			if oldest == "" || c.created.Before(s.audioClips[oldest].created) {
				oldest = k
			}
		}

		delete(s.audioClips, oldest)
	}

	s.audioClips[name] = &audioClip{data: data, contentType: contentType, created: now, expires: now.Add(notifyClipTTL)}

	return name
}

// heldClipBytes is what the uploaded clips hold together.
func heldClipBytes(clips map[string]*audioClip) int {
	total := 0
	for _, c := range clips {
		total += len(c.data)
	}

	return total
}

func (s *Server) dropClip(name string) {
	s.audioMu.Lock()
	delete(s.audioClips, name)
	s.audioMu.Unlock()
}

// SetBuiltinClip registers a permanent notification clip served at
// /api/speaker/audio/{name}. Unlike uploaded clips, builtin clips have no TTL
// and are never evicted, so they remain fetchable for the lifetime of the process.
// Typical use: the preset-store confirmation tone generated at startup.
func (s *Server) SetBuiltinClip(name string, data []byte, contentType string) {
	s.audioMu.Lock()
	defer s.audioMu.Unlock()

	if s.builtinClips == nil {
		s.builtinClips = make(map[string]*audioClip)
	}

	s.builtinClips[name] = &audioClip{data: data, contentType: contentType, created: time.Now(), expires: time.Time{}}
}

// audioURL builds the URL the player fetches an uploaded clip from: SoundTap's own
// loopback address, as SpeakerOptions.NotifyBaseURL gave it.
func (s *Server) audioURL(name string) string {
	return s.notifyBase + "/api/speaker/audio/" + name
}

func clipID() string {
	var b [16]byte

	_, _ = rand.Read(b[:])

	return hex.EncodeToString(b[:])
}

// extForContentType maps the common audio types to a file extension, so the fetched
// URL carries one for the player to go by.
func extForContentType(contentType string) string {
	switch {
	case strings.Contains(contentType, "mpeg"), strings.Contains(contentType, "mp3"):
		return ".mp3"
	case strings.Contains(contentType, "aac"), strings.Contains(contentType, "mp4"):
		return ".aac"
	case strings.Contains(contentType, "wav"):
		return ".wav"
	case strings.Contains(contentType, "flac"):
		return ".flac"
	case strings.Contains(contentType, "ogg"), strings.Contains(contentType, "vorbis"):
		return ".ogg"
	default:
		return ".mp3"
	}
}
