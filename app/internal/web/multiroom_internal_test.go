// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"testing"

	"github.com/stein155/soundtap/app/internal/speaker"
)

// A power answer for a leader the user has since left, or replaced, must do nothing.
func TestSyncLeaderPowerIgnoresStaleFollow(t *testing.T) {
	t.Parallel()

	for name, change := range map[string]func(*Server) error{
		"leaving":  func(s *Server) error { return s.setFollow("", "") },
		"changing": func(s *Server) error { return s.setFollow("10.0.1.11", "new-leader") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			srv, fakeSpeaker, _ := radioServer(t)
			srv.homeDir = t.TempDir()
			ctx := context.Background()

			err := srv.setFollow("10.0.1.10", "old-leader")
			if err != nil {
				t.Fatal(err)
			}

			err = fakeSpeaker.SetSource(ctx, "STANDBY")
			if err != nil {
				t.Fatal(err)
			}

			var sources []string

			srv.selectSource = func(ctx context.Context, source string) error {
				sources = append(sources, source)

				return fakeSpeaker.SetSource(ctx, source)
			}

			srv.peer.now = func(context.Context, string) (speaker.NowPlaying, bool) {
				err := change(srv)
				if err != nil {
					t.Fatal(err)
				}

				return speaker.NowPlaying{
					Source:     "TUNEIN",
					Track:      "",
					Artist:     "",
					Album:      "",
					Station:    "",
					StationID:  "",
					Location:   "",
					Art:        "",
					PlayStatus: "",
					CanSkip:    false,
					Failed:     false, FailReason: "",
					Unheard: false,
				}, true
			}

			srv.syncLeaderPower(ctx)

			if len(sources) > 0 {
				t.Fatalf("stale leader answer selected %v", sources)
			}
		})
	}
}

// A follower whose leader does not answer is not playing: it shows BUFFERING_STATE
// until the leader is back, instead of PLAY_STATE for the whole grace period.
func TestFollowerBuffersWhileLeaderIsGone(t *testing.T) {
	t.Parallel()

	srv, fakeSpeaker, _ := radioServer(t)
	srv.homeDir = t.TempDir()
	srv.leaderLive, srv.selectSource = fakeSpeaker.SetLeaderLive, fakeSpeaker.SetSource
	ctx := context.Background()

	err := srv.setFollow("10.0.1.10", "leader")
	if err != nil {
		t.Fatal(err)
	}

	err = fakeSpeaker.SetSource(ctx, "MULTIROOM")
	if err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		ok   bool
		want string
	}{{false, "BUFFERING_STATE"}, {true, "PLAY_STATE"}} {
		srv.peer.now = func(context.Context, string) (speaker.NowPlaying, bool) {
			return speaker.NowPlaying{
				Source:     "TUNEIN",
				Track:      "",
				Artist:     "",
				Album:      "",
				Station:    "",
				StationID:  "",
				Location:   "",
				Art:        "",
				PlayStatus: "",
				CanSkip:    false,
				Failed:     false, FailReason: "",
				Unheard: false,
			}, step.ok
		}

		srv.syncLeaderPower(ctx)

		if np, _ := fakeSpeaker.NowPlaying(ctx); np.Source != "MULTIROOM" || np.PlayStatus != step.want {
			t.Fatalf("leader answers=%v: %s %s, want %s", step.ok, np.Source, np.PlayStatus, step.want)
		}
	}
}

// A follower shows what its leader plays, on everything that reads its own state, and
// keeps MULTIROOM as the source and no location of its own.
func TestFollowerMirrorsLeaderNowPlaying(t *testing.T) {
	t.Parallel()

	srv, fakeSpeaker, _ := radioServer(t)
	srv.homeDir = t.TempDir()
	srv.leaderNow, srv.selectSource = fakeSpeaker.SetLeaderNow, fakeSpeaker.SetSource
	ctx := context.Background()

	err := srv.setFollow("10.0.1.10", "leader")
	if err != nil {
		t.Fatal(err)
	}

	err = fakeSpeaker.SetSource(ctx, "MULTIROOM")
	if err != nil {
		t.Fatal(err)
	}

	srv.peer.now = func(context.Context, string) (speaker.NowPlaying, bool) {
		return speaker.NowPlaying{
			Source: "TUNEIN", Track: "Song", Artist: "Band", Station: "Qmusic",
			Art: "http://logo", Location: "/v1/playback/station/s1",
			Album:      "",
			StationID:  "",
			PlayStatus: "",
			CanSkip:    false,
			Failed:     false, FailReason: "",
			Unheard: false,
		}, true
	}

	srv.syncLeaderPower(ctx)
	playing, _ := fakeSpeaker.NowPlaying(ctx)

	want := speaker.NowPlaying{
		Source: "MULTIROOM", Track: "Song", Artist: "Band", Station: "Qmusic",
		Art: "http://logo", PlayStatus: playing.PlayStatus,
		Album:     "",
		StationID: "",
		Location:  "",
		CanSkip:   false,
		Failed:    false, FailReason: "",
		Unheard: false,
	}
	if *playing != want {
		t.Fatalf("follower shows %+v, want %+v", *playing, want)
	}
}
