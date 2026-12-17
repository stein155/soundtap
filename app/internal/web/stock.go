// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

const (
	stockParallel     = 24
	stockPrefix       = 24
	stockReplyLimit   = 64 << 10
	stockRequestLimit = 1024
	stockQueryTimeout = 4 * time.Second
	stockCallTimeout  = 15 * time.Second
)

type stockRegistry struct {
	mu                   sync.Mutex
	found                map[string]stockSpeaker
	targets              map[string]installTarget
	scanned              time.Time
	scanning, installing bool
	feed                 func(context.Context) (string, error)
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
}

type stockSpeaker struct {
	ID     string `json:"deviceID" xml:"deviceID,attr"` //nolint:tagliatelle // matches the shared StockSpeaker type
	Name   string `json:"name"     xml:"name"`
	Model  string `json:"type"     xml:"type"`
	Module string `json:"-"        xml:"moduleType"`
	IP     string `json:"ip"       xml:"-"`
}

// Only the supported lane of docs/installer/versions.json, which
// TestStockSupportedFollowsVersions holds this to. Series III requires the
// separate preview confirmation and package.
func (peer *stockSpeaker) supported() bool {
	return peer.Model == "SoundTouch 10" ||
		(peer.Model == "SoundTouch 20" && !strings.EqualFold(peer.Module, "sm2")) ||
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
		found := stockScan(r.Context(), local)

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
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) stockStatus(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")

	s.stock.mu.Lock()
	s.stock.pruneTargets(time.Now())

	peer, ok := s.stock.found[deviceID]
	target, retained := s.stock.targets[deviceID]
	s.stock.mu.Unlock()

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
		var info struct {
			ID   string `json:"deviceId"`
			Name string `json:"name"`
		}

		addr := peer.IP
		if ip := s.deviceIP(peer.ID); ip != "" {
			addr = ip
		}

		data := stockCall(ctx, addr, "/api/info", "")
		done := json.Unmarshal([]byte(data), &info) == nil && strings.EqualFold(info.ID, peer.ID)

		if done && retained {
			s.stock.verified(&target)
		}

		// The name SoundTap kept for the speaker, which the page shows from now on rather
		// than Bose's default.
		reply := map[string]any{"done": done, "answered": data != ""}
		if done {
			reply["name"] = info.Name
		}

		writeJSON(w, http.StatusOK, reply)

		return
	}

	path := "/swUpdateQuery"
	if r.URL.Query().Has("clock") {
		path = "/clockTime"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"xml":      stockCall(ctx, peer.IP+":8090", path, ""),
		"retained": retained,
		"starting": retained && target.starting(),
	})
}

// Only a positive idle reply allows a fresh start on a previously accepted target.
var stockIdle = regexp.MustCompile(`(?i)(<state>\s*idle\s*</state>|\bstate\s*=\s*"idle"|<state\s+value\s*=\s*"idle")`)

func (s *Server) stockInstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}

	err := decodeJSONStrict(w, r, stockRequestLimit, &body)
	if err != nil || !body.Confirm {
		apiError(w, http.StatusBadRequest, "confirm the replacement of Bose software")

		return
	}

	reg := &s.stock
	reg.mu.Lock()

	peer, ok := reg.found[r.PathValue("id")]
	if !ok || reg.installing || time.Since(reg.scanned) > 5*time.Minute {
		reg.mu.Unlock()
		apiError(w, http.StatusConflict, "busy or stale discovery")

		return
	}

	reg.pruneTargets(time.Now())

	target, retained := reg.targets[peer.ID]
	if retained && target.starting() {
		reg.mu.Unlock()
		apiError(w, http.StatusConflict, "installation starting")

		return
	}

	reg.installing = true

	reg.mu.Unlock()
	defer func() { reg.mu.Lock(); reg.installing = false; reg.mu.Unlock() }()

	feed := reg.feed
	if feed == nil {
		feed = s.update.StockFeed
	}

	url, err := feed(r.Context())
	if err != nil {
		apiError(w, http.StatusBadGateway, "cannot verify published release")

		return
	}

	if stockProbe(r.Context(), peer.IP) != peer {
		apiError(w, http.StatusConflict, "speaker changed")

		return
	}

	if retained && !stockIdle.MatchString(stockCall(r.Context(), peer.IP+":8090", "/swUpdateQuery", "")) {
		apiError(w, http.StatusConflict, "installation already in progress")

		return
	}

	reply := stockCall(r.Context(), peer.IP+":8090", "/swUpdateStart", `<swUpdateStart indexUrl="`+url+`"/>`)
	if reply == "" || strings.Contains(reply, "<error") {
		apiError(w, http.StatusBadGateway, "speaker refused update")

		return
	}

	reg.remember(&peer)
	writeOK(w)
}
