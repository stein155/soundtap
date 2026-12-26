// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/update"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

const (
	stockParallel     = 24
	stockPrefix       = 24
	stockReplyLimit   = 64 << 10
	stockRequestLimit = 1024
	stockQueryTimeout = 4 * time.Second
	stockCallTimeout  = 15 * time.Second
	// The whole start: checking the release (seconds by GitHub's digest; minutes when
	// the package has to be hashed here), probing the speaker again and Bose's reply.
	stockStartTimeout = 10 * time.Minute
	// The search of the speaker's /24 with one-second probes, within the page's wait.
	stockSearchDeadline = 15 * time.Second
)

// Stages of the start the last confirmation began. It runs on the speaker, not in the
// browser's request: a phone that sleeps or drops the request no longer cancels it.
const (
	stageVerifying = "verifying" // hashing the signed package, with a percent
	stageStarting  = "starting"  // asking Bose's software to install
	stageStarted   = "started"   // Bose took it; its own status shows the download
	stageFailed    = "failed"    // see reason
)

type stockJob struct {
	peer    stockSpeaker
	stage   string
	percent int
	// For stageFailed: release (could not verify the package), changed (the speaker
	// changed or stopped answering), busy (Bose already installs) or refused.
	reason string
}

func (job *stockJob) running() bool {
	return job.stage == stageVerifying || job.stage == stageStarting
}

type stockRegistry struct {
	mu       sync.Mutex
	found    map[string]stockSpeaker
	targets  map[string]installTarget
	scanned  time.Time
	scanning bool
	job      stockJob
	feed     func(ctx context.Context, device string, progress func(int)) (string, error)
}

func (reg *stockRegistry) set(peer *stockSpeaker, stage, reason string) {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	reg.job = stockJob{peer: *peer, stage: stage, reason: reason}
}

// addTo puts the job's stage into a status reply.
func (job *stockJob) addTo(reply map[string]any) {
	if job.stage == "" {
		return
	}

	reply["stage"], reply["percent"] = job.stage, job.percent
	if job.reason != "" {
		reply["reason"] = job.reason
	}
}

// A confirmed install can outlive discovery while Bose software shuts down.
// Only status reads may use a retained address.
type installTarget struct {
	peer     stockSpeaker
	accepted time.Time
	expires  time.Time
}

// Bose can still report idle for a minute after accepting the update.
// This matches IDLE_GRACE_MS in the install wizard.
func (target *installTarget) starting() bool {
	return time.Since(target.accepted) < time.Minute
}

// Caller holds mu.
func (reg *stockRegistry) pruneTargets(now time.Time) {
	for id := range reg.targets {
		if !now.Before(reg.targets[id].expires) {
			delete(reg.targets, id)
		}
	}
}

func (reg *stockRegistry) remember(peer *stockSpeaker) {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	now := time.Now()
	reg.pruneTargets(now)

	if reg.targets == nil {
		reg.targets = make(map[string]installTarget)
	}

	reg.targets[peer.ID] = installTarget{peer: *peer, accepted: now, expires: now.Add(time.Hour)}
}

func (reg *stockRegistry) verified(target *installTarget) {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	if reg.targets[target.peer.ID] == *target {
		delete(reg.targets, target.peer.ID)
	}

	if reg.job.peer.ID == target.peer.ID && !reg.job.running() {
		var none stockJob

		reg.job = none
	}
}

type stockSpeaker struct {
	ID     string `json:"deviceID" xml:"deviceID,attr"` //nolint:tagliatelle // matches the shared StockSpeaker type
	Name   string `json:"name"     xml:"name"`
	Model  string `json:"type"     xml:"type"`
	Module string `json:"-"        xml:"moduleType"`
	IP     string `json:"ip"       xml:"-"`
	// SoundTap has not run on this model yet (ADR 0146): the install wants untested too.
	Untested bool `json:"untested,omitempty" xml:"-"`
}

// stockST20 is what Bose calls every SoundTouch 20: only the module tells a Series III.
const stockST20 = "SoundTouch 20"

// The untested lane of docs/installer/versions.json: the Series III and the SoundTouch 30.
func (peer *stockSpeaker) untested() bool {
	return peer.Model == "SoundTouch 30" ||
		(peer.Model == stockST20 && strings.EqualFold(peer.Module, "sm2"))
}

// feedDevice is the id Bose's update index knows an untested speaker by: a release from before
// ADR 0146 does not list it. "" for every other model, which each release lists.
func (peer *stockSpeaker) feedDevice() string {
	switch {
	case !peer.untested():
		return ""
	case peer.Model == stockST20:
		return "0x093B"
	case strings.EqualFold(peer.Module, "sm2"):
		return "0x093C"
	default:
		return "0x0924"
	}
}

// The supported and untested lanes of docs/installer/versions.json, which
// TestStockSupportedFollowsVersions holds this to. The previews are not here: they need
// their own confirmation and package.
func (peer *stockSpeaker) supported() bool {
	return peer.untested() ||
		peer.Model == "SoundTouch 10" ||
		peer.Model == stockST20 ||
		peer.Model == "SoundTouch 300" ||
		strings.Contains(peer.Model, "Wireless Link")
}

var stockID = regexp.MustCompile("^[a-fA-F0-9]{12}$")

// No redirects, ambient proxy, browser-provided addresses or arbitrary paths.
func stockCall(ctx context.Context, host, path, body string) string {
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}

	req, err := http.NewRequestWithContext(ctx, method, "http://"+host+path, strings.NewReader(body))
	if err != nil {
		return ""
	}

	req.Header.Set("Content-Type", "text/plain")
	req.Close = true

	client := http.Client{
		Timeout:       stockCallTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DisableKeepAlives: true},
	}

	resp, err := client.Do(req)
	if err != nil {
		return ""
	}

	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, stockReplyLimit))
	if err != nil || resp.StatusCode != http.StatusOK {
		return ""
	}

	return string(data)
}

func stockProbe(ctx context.Context, host string) stockSpeaker {
	var peer stockSpeaker

	data := stockCall(ctx, host+":8090", "/info", "")
	if xml.Unmarshal([]byte(data), &peer) != nil || !stockID.MatchString(peer.ID) || !peer.supported() {
		var empty stockSpeaker

		return empty
	}

	peer.IP = host
	peer.Untested = peer.untested()

	return peer
}

// Like scanStock in the app, probe only the speaker's own private /24,
// narrowed to the connected prefix on smaller networks.
func stockScan(ctx context.Context, local net.Addr) map[string]stockSpeaker {
	found := make(map[string]stockSpeaker)

	tcp, ok := local.(*net.TCPAddr)
	if !ok {
		return found
	}

	own := tcp.AddrPort().Addr().Unmap()
	if !own.Is4() || !own.IsPrivate() {
		return found
	}

	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err != nil || prefix.Addr() != own {
			continue
		}

		network := netip.PrefixFrom(own, max(stockPrefix, prefix.Bits())).Masked()

		var (
			mu sync.Mutex
			wg sync.WaitGroup
		)

		slots := make(chan struct{}, stockParallel)

		for ip := network.Addr().Next(); network.Contains(ip.Next()) && ctx.Err() == nil; ip = ip.Next() {
			if ip == own {
				continue
			}

			host := ip.String()

			slots <- struct{}{}

			wg.Add(1)
			safego.Go("stock probe", func() {
				defer wg.Done()
				defer func() { <-slots }()

				probe, cancel := context.WithTimeout(ctx, time.Second)
				defer cancel()

				peer := stockProbe(probe, host)
				if peer.ID != "" {
					mu.Lock()
					found[peer.ID] = peer
					mu.Unlock()
				}
			})
		}

		wg.Wait()

		break
	}

	return found
}

func (s *Server) stockList(w http.ResponseWriter, r *http.Request) {
	reg := &s.stock
	reg.mu.Lock()
	if reg.scanning {
		reg.mu.Unlock()
		apiError(w, http.StatusConflict, "search in progress")

		return
	}

	if time.Since(reg.scanned) > 15*time.Second {
		reg.scanning = true
		reg.mu.Unlock()

		local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)

		ctx, cancel := context.WithTimeout(r.Context(), stockSearchDeadline)
		found := stockScan(ctx, local)

		cancel()

		reg.mu.Lock()
		reg.scanning = false
		reg.found = found
		reg.scanned = time.Now()
	}

	list := make([]stockSpeaker, 0, len(reg.found))
	for _, peer := range reg.found {
		list = append(list, peer)
	}
	reg.mu.Unlock()
	// The same order every time: found is a map.
	slices.SortFunc(list, func(a, b stockSpeaker) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	writeJSON(w, http.StatusOK, list)
}

// stockRestarted asks whether SoundTap answers on the speaker after the install: done once it
// does with the speaker's Bose id, which verifies target when the install was retained. Then
// the reply has the name SoundTap kept for the speaker, which the page shows from now on rather
// than Bose's default, and the id it goes by among the speakers: its serial where it reads
// one, not the MAC Bose's software told.
func (s *Server) stockRestarted(ctx context.Context, peer *stockSpeaker, target *installTarget) map[string]any {
	var info struct {
		ID        string `json:"deviceId"`
		Household string `json:"id"`
		Name      string `json:"name"`
	}

	addr := peer.IP
	if ip := s.deviceIP(peer.ID); ip != "" {
		addr = ip
	}

	data := stockCall(ctx, addr, "/api/info", "")
	done := json.Unmarshal([]byte(data), &info) == nil && strings.EqualFold(info.ID, peer.ID)

	if done && target != nil {
		s.stock.verified(target)
	}

	reply := map[string]any{"done": done, "answered": data != ""}
	if done {
		reply["name"] = info.Name
		if info.Household != "" {
			reply["id"] = info.Household
		}
	}

	return reply
}

func (s *Server) stockStatus(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")

	s.stock.mu.Lock()
	s.stock.pruneTargets(time.Now())

	peer, ok := s.stock.found[deviceID]
	target, retained := s.stock.targets[deviceID]

	var job stockJob
	if s.stock.job.peer.ID == deviceID {
		job = s.stock.job
	}
	s.stock.mu.Unlock()

	if job.stage != "" && !ok {
		peer, ok = job.peer, true // another search replaced the list
	}

	if retained && !r.URL.Query().Has("clock") {
		peer, ok = target.peer, true
	}

	if !ok {
		apiError(w, http.StatusNotFound, "unknown speaker")

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), stockQueryTimeout)
	defer cancel()

	if r.URL.Query().Has("restart") {
		var kept *installTarget
		if retained {
			kept = &target
		}

		writeJSON(w, http.StatusOK, s.stockRestarted(ctx, &peer, kept))

		return
	}

	path := "/swUpdateQuery"
	if r.URL.Query().Has("clock") {
		path = "/clockTime"
	}

	reply := map[string]any{
		"xml":      stockCall(ctx, peer.IP+":8090", path, ""),
		"retained": retained,
		"starting": retained && target.starting(),
	}
	job.addTo(reply)
	writeJSON(w, http.StatusOK, reply)
}

// Only a positive idle reply allows a fresh start on a previously accepted target.
var stockIdle = regexp.MustCompile(`(?i)(<state>\s*idle\s*</state>|\bstate\s*=\s*"idle"|<state\s+value\s*=\s*"idle")`)

func (s *Server) stockInstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm  bool `json:"confirm"`
		Untested bool `json:"untested"`
	}

	err := decodeJSONStrict(w, r, stockRequestLimit, &body)
	if err != nil || !body.Confirm {
		apiError(w, http.StatusBadRequest, "confirm the replacement of Bose software")

		return
	}

	reg := &s.stock
	reg.mu.Lock()

	peer, ok := reg.found[r.PathValue("id")]
	if !ok || reg.job.running() || time.Since(reg.scanned) > 5*time.Minute {
		reg.mu.Unlock()
		apiError(w, http.StatusConflict, "busy or stale discovery")

		return
	}

	if peer.Untested && !body.Untested {
		reg.mu.Unlock()
		apiErrorCode(w, http.StatusBadRequest, apierror.ConfirmRequired,
			"SoundTap has not been tested on this model yet: confirm that too")

		return
	}

	reg.pruneTargets(time.Now())

	target, retained := reg.targets[peer.ID]
	if retained && target.starting() {
		reg.mu.Unlock()
		apiError(w, http.StatusConflict, "installation starting")

		return
	}

	reg.job = stockJob{peer: peer, stage: stageVerifying}
	reg.mu.Unlock()

	s.log.Info("stock install requested", "device", peer.ID, "model", peer.Model, "ip", peer.IP)

	ctx := context.WithoutCancel(r.Context())

	safego.Go("stock install", func() { s.stockStart(ctx, &peer) })
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "stage": stageVerifying})
}

var errStockRefused = errors.New("bose replied")

// stockStart verifies the release and asks Bose's software to install it, whatever
// happens to the request that confirmed it.
func (s *Server) stockStart(ctx context.Context, peer *stockSpeaker) {
	reg := &s.stock

	ctx, cancel := context.WithTimeout(ctx, stockStartTimeout)
	defer cancel()

	fail := func(reason, msg string, err error) {
		s.log.Error("stock install failed", "device", peer.ID, "reason", reason, "msg", msg, "err", err)
		reg.set(peer, stageFailed, reason)
	}

	feed := reg.feed
	if feed == nil {
		feed = s.update.StockFeed
	}

	url, err := feed(ctx, peer.feedDevice(), func(percent int) {
		reg.mu.Lock()
		if reg.job.peer == *peer && reg.job.stage == stageVerifying {
			reg.job.percent = percent
		}
		reg.mu.Unlock()
	})
	if errors.Is(err, update.ErrStockDevice) {
		fail("model", "the newest release does not install on this model yet", err)

		return
	}

	if err != nil {
		fail("release", "cannot verify published release", err)

		return
	}

	s.log.Info("stock package verified", "device", peer.ID, "feed", url)
	reg.set(peer, stageStarting, "")

	if stockProbe(ctx, peer.IP) != *peer {
		fail("changed", "speaker changed", nil)

		return
	}

	reg.mu.Lock()
	_, retained := reg.targets[peer.ID]
	reg.mu.Unlock()

	if retained && !stockIdle.MatchString(stockCall(ctx, peer.IP+":8090", "/swUpdateQuery", "")) {
		fail("busy", "installation already in progress", nil)

		return
	}

	reply := stockCall(ctx, peer.IP+":8090", "/swUpdateStart", `<swUpdateStart indexUrl="`+url+`"/>`)
	if reply == "" || strings.Contains(reply, "<error") {
		fail("refused", "speaker refused update", fmt.Errorf("%w: %.200q", errStockRefused, reply))

		return
	}

	// Accepted before the stage changes, so a page that sees "started" finds the target.
	reg.remember(peer)
	reg.set(peer, stageStarted, "")
	s.log.Info("stock install started", "device", peer.ID)
}
