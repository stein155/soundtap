// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
)

// UncachedHealthForTest makes every GET /api/health sample afresh, for a test that changes
// what it reports and reads it again at once.
func (s *Server) UncachedHealthForTest() {
	s.health.mu.Lock()
	s.health.off = true
	s.health.mu.Unlock()
}

// SetUIForTest serves fsys as the UI bundle in place of the embedded one, which a test
// build holds empty. Its assets are compressed before it returns, as the server does in the
// background when it starts: compressing a big script at the best level takes seconds under
// the race detector on a loaded host, and that is not what a test of serving measures.
func (s *Server) SetUIForTest(fsys fs.FS) {
	assets := newGzipAssets(fsys, http.FileServer(http.FS(fsys)))
	assets.warm()

	s.ui = assets
	s.docsJS = &packedScript{fs: fsys}
}

// Test hook. The support bundle tails absolute paths under /tmp, so the redaction test
// has to redirect them: pointing it at the real /tmp/soundtap.log made it skip whenever
// that file existed, which is always on a device and often when suites run in parallel.
func (s *Server) SetLogFilesForTest(name, path string) {
	s.logFiles = []logSource{{name, path}}
}

// SetSystemRootForTest roots the system paths the support bundle reads (/tmp, /run,
// /mnt/nv) in a fake tree.
func (s *Server) SetSystemRootForTest(root string) {
	s.sysRoot = root
}

// SetBluetoothPresentForTest fakes whether the kernel has a Bluetooth adapter.
func (s *Server) SetBluetoothPresentForTest(present bool) {
	s.btPresent = func() bool { return present }
}

// SetOSVersionFileForTest points /api/version at another os-version file.
func (s *Server) SetOSVersionFileForTest(path string) {
	s.osVersionFile = path
}

// RoutesForTest lists the patterns the server's Handler registers.
func (s *Server) RoutesForTest() []string {
	s.Handler()

	return append([]string(nil), s.routes...)
}

// LogFilePathsForTest lists the logs the support bundle of a speaker with home tails.
func LogFilePathsForTest(home string) []string {
	srv := testServer()
	srv.homeDir = home
	logs := srv.logPaths()
	paths := make([]string, 0, len(logs))

	for _, lg := range logs {
		paths = append(paths, lg.path)
	}

	return paths
}

// WifiJoinFailedFile and WifiFallbackFile are where the Wi-Fi manager leaves its reasons,
// under the system root.
const (
	WifiJoinFailedFile = wifiJoinFailedFile
	WifiFallbackFile   = wifiFallbackFile
)

// NeedsPressForTest reports whether a request to method and path waits for a press on the speaker.
func NeedsPressForTest(method, target string) bool {
	return needsPress(httptest.NewRequestWithContext(context.Background(), method, target, nil))
}

// setFollow writes the follow file the way the multiroom Group does, for tests that
// start from a speaker already in a group.
func (s *Server) setFollow(host, id string) error {
	err := multiroom.WriteFollow(s.multiroomServerPath(), host, id)
	if err != nil {
		return fmt.Errorf("write follow: %w", err)
	}

	return nil
}

// ReconfigureForTest changes the Options the server was built from: fn edits them and the
// server takes them over again, as New would have. Tests use it to give a server built by
// a shared helper the hooks one test needs.
func (s *Server) ReconfigureForTest(fn func(*Options)) {
	o := s.opts
	fn(&o)
	s.configure(&o)
}

// SyncScenesForTest is one round of the exchange of scenes; told is what it remembers.
func (s *Server) SyncScenesForTest(ctx context.Context, told map[string]uint64) {
	s.syncScenes(ctx, told)
}

// Attached is every group of hooks handed over after New.
type Attached = attached

// AttachForTest changes the groups attached after New: fn edits them and the server takes
// every group over again, as the Attach calls would have.
func (s *Server) AttachForTest(fn func(*Attached)) {
	a := s.attached
	fn(&a)
	s.AttachAudio(a.Audio)
	s.AttachSpotify(a.Spotify)
	s.AttachSoundbar(a.Soundbar)
	s.AttachUPnP(a.UPnP)
}

// SetNotificationClientForTest supplies the clip transport without contacting an external server.
func (s *Server) SetNotificationClientForTest(client *http.Client) {
	s.notifyClient = client
}

// SetAirPlayPauseHoldForTest shortens how long a paused AirPlay session keeps the amp.
func (s *Server) SetAirPlayPauseHoldForTest(d time.Duration) {
	s.airplayHold.mu.Lock()
	s.airplayHold.pauseWait = d
	s.airplayHold.mu.Unlock()
}

// SetAirPlayStopHoldForTest sets how long a playing AirPlay session keeps the amp after a stop.
func (s *Server) SetAirPlayStopHoldForTest(d time.Duration) {
	s.airplayHold.mu.Lock()
	s.airplayHold.stopWait = d
	s.airplayHold.mu.Unlock()
}

// UseTestPeers gives s the peer asks every test server starts with (testPeers), lets it
// reach peers on loopback, where the tests' fake peers listen, and gives it a Bluetooth
// adapter and a clock NTP has set: tests run on hosts without either, and most describe
// a speaker that has them.
func (s *Server) UseTestPeers() {
	s.peer = testPeers()

	if s.peerNet == nil {
		s.peerNet = newPeerNet()
	}

	s.peerNet.allowed = func(ip net.IP) bool { return ip.IsLoopback() || privatePeerIP(ip) }
	s.btPresent = func() bool { return true }
	s.clockSync = func() bool { return true }
}
