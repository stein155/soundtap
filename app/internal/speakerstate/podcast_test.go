// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

const (
	podFeed = "https://feeds.example.org/a.xml"
	podArt  = "https://img.example.org/a.jpg"
)

func podTrack(start time.Duration) *podcasts.Track {
	return &podcasts.Track{
		Feed: podFeed, Episode: "1", URL: "https://media.example.org/1.mp3", Title: "One", Show: "Broncode",
		Art: "", Start: start, Duration: 30 * time.Minute,
	}
}

// podSpeaker has a podcast on preset 4, and tells asked what the preset asks for.
func podSpeaker(t *testing.T) (*speakerstate.Speaker, chan uint64) {
	t.Helper()

	spk, asked := speakerstate.New(), make(chan uint64, 4)
	spk.SetPodcasts(podcasts.Hooks{
		Ask: func(claim uint64, location string) {
			if location != "new:"+podFeed {
				t.Errorf("asked for %q", location)
			}

			asked <- claim
		},
		Resume: nil,
		Left:   nil,
	})

	err := spk.StorePreset(t.Context(), 4, podcasts.Source, "", "new:"+podFeed, "Broncode", podArt)
	if err != nil {
		t.Fatal(err)
	}

	return spk, asked
}

func now(t *testing.T, spk *speakerstate.Speaker) *speaker.NowPlaying {
	t.Helper()

	playing, err := spk.NowPlaying(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	return playing
}

func TestAPodcastPresetClaimsThenPlays(t *testing.T) {
	t.Parallel()

	spk, asked := podSpeaker(t)
	spk.ApplyKey("PRESET_4")

	claim := <-asked

	if got := now(t, spk); got.Source != "UPNP" || got.PlayStatus != "BUFFERING_STATE" || got.Station != "Broncode" ||
		got.Location != "" || got.Podcast != (speaker.Podcast{Feed: podFeed}) {
		t.Fatalf("while its episode is looked up: %+v", got)
	}

	if !spk.StartPodcast(claim, podTrack(5*time.Minute)) {
		t.Fatal("the claim was gone")
	}

	got := now(t, spk)
	if got.Track != "One" || got.Location != "https://media.example.org/1.mp3" || got.Art != podArt ||
		got.Podcast != (speaker.Podcast{Feed: podFeed, Episode: "1"}) || spk.SelectedSlot() != 4 {
		t.Errorf("playing %+v on slot %d", got, spk.SelectedSlot())
	}

	if spk.StartAt() != 5*time.Minute {
		t.Errorf("starts at %v", spk.StartAt())
	}

	if spk.StartPodcast(claim, podTrack(0)) {
		t.Error("a claim was used twice")
	}
}

func TestAPodcastFoundTooLateStaysOut(t *testing.T) {
	t.Parallel()

	spk, asked := podSpeaker(t)
	spk.ApplyKey("PRESET_4")

	claim := <-asked

	spk.ApplyKey("AUX_INPUT")

	if spk.StartPodcast(claim, podTrack(0)) || now(t, spk).Source != "AUX" {
		t.Errorf("took over from %s", now(t, spk).Source)
	}

	spk.FailPodcast(claim, "cannot connect")

	if now(t, spk).Failed {
		t.Error("AUX shown as failed")
	}
}

func TestPlayAsksAgainAfterAFailedPodcast(t *testing.T) {
	t.Parallel()

	spk, asked := podSpeaker(t)
	spk.ApplyKey("PRESET_4")
	spk.FailPodcast(<-asked, "cannot connect")

	if got := now(t, spk); !got.Failed || got.FailReason != "cannot connect" || got.Podcast.Feed != podFeed {
		t.Fatalf("shown as %+v", got)
	}

	spk.ApplyKey("PLAY")

	if !spk.StartPodcast(<-asked, podTrack(0)) {
		t.Error("play did not ask again")
	}
}

// How far a podcast got is told when it pauses, stops or makes way, and only then.
func TestAPodcastTellsHowFarItGot(t *testing.T) {
	t.Parallel()

	for name, leave := range map[string]func(*speakerstate.Speaker){
		"pause":         func(spk *speakerstate.Speaker) { spk.ApplyKey("PAUSE") },
		"another input": func(spk *speakerstate.Speaker) { spk.ApplyKey("AUX_INPUT") },
		"off":           func(spk *speakerstate.Speaker) { spk.ApplyKey("POWER") },
		"stream drops":  func(spk *speakerstate.Speaker) { spk.BeginBuffering("UPNP"); spk.ApplyKey("POWER") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				spk := playingPodcast(t, 5*time.Minute)
				time.Sleep(2 * time.Minute)
				spk.ApplyKey("VOLUME_UP")

				if left := spk.TakePodcasts(); len(left) != 0 {
					t.Fatalf("told while it plays: %+v", left)
				}

				leave(spk)

				left := spk.TakePodcasts()
				if len(left) != 1 || left[0].Position != 7*time.Minute || left[0].Ended {
					t.Fatalf("told %+v", left)
				}

				if name == "pause" {
					spk.ApplyKey("POWER")

					if again := spk.TakePodcasts(); len(again) != 0 {
						t.Errorf("told twice: %+v", again)
					}
				}
			})
		})
	}
}

// A paused episode is moved to where another speaker left it, and plays on from there; one
// that plays again is not moved, nor is another episode.
func TestMovePodcastWhilePaused(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		spk := playingPodcast(t, 5*time.Minute)
		track := spk.Podcast().Track

		time.Sleep(2 * time.Minute)
		spk.ApplyKey("PAUSE")
		_ = spk.TakePodcasts()

		spk.MovePodcast(podTrack(0), 30*time.Second)
		spk.MovePodcast(track, 19*time.Minute)

		// Played on and paused again, its stop not taken yet: it stays.
		spk.ApplyKey("PLAY")
		spk.ConfirmPlaying(spk.BeginBuffering("UPNP"))
		time.Sleep(time.Minute)
		spk.ApplyKey("PAUSE")
		spk.MovePodcast(track, 3*time.Minute)

		if left := spk.TakePodcasts(); len(left) != 1 || spk.Podcast().Position != 20*time.Minute {
			t.Fatalf("with its stop on its way: at %v, told %+v", spk.Podcast().Position, left)
		}

		spk.MovePodcast(track, 19*time.Minute)

		if played := spk.Podcast(); played.Position != 19*time.Minute || played.Running {
			t.Fatalf("paused: %+v", played)
		}

		spk.ApplyKey("POWER")

		if left := spk.TakePodcasts(); len(left) != 0 {
			t.Errorf("kept again at standby: %+v", left)
		}

		spk = playingPodcast(t, 5*time.Minute)
		spk.MovePodcast(spk.Podcast().Track, 19*time.Minute)

		if spk.StartAt() != 5*time.Minute {
			t.Errorf("moved while it plays: %v", spk.StartAt())
		}
	})
}

// playingPodcast is a speaker on which a podcast plays from start.
func playingPodcast(t *testing.T, start time.Duration) *speakerstate.Speaker {
	t.Helper()

	spk := speakerstate.New()

	err := spk.PlayPodcast(t.Context(), podTrack(start), "resume:"+podFeed)
	if err != nil {
		t.Fatal(err)
	}

	spk.ConfirmPlaying(spk.BeginBuffering("UPNP"))

	return spk
}

func TestAPodcastEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		spk := speakerstate.New()

		err := spk.PlayPodcast(t.Context(), podTrack(0), "resume:"+podFeed)
		if err != nil {
			t.Fatal(err)
		}

		gen := spk.BeginBuffering("UPNP")

		spk.ConfirmPlaying(gen)
		// With the advertisements it is longer than its feed says.
		time.Sleep(31 * time.Minute)

		if _, position, length := spk.Position(); position != length || length != int((31*time.Minute).Milliseconds()) {
			t.Errorf("at %d of %d", position, length)
		}

		spk.EndPlayback(gen, false)

		left := spk.TakePodcasts()
		if len(left) != 1 || !left[0].Ended || left[0].Position != 31*time.Minute {
			t.Errorf("told %+v", left)
		}
	})
}

// A stall is not lost time: the stream goes on from where the listener was.
func TestAPodcastGoesOnAfterADrop(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		spk := playingPodcast(t, 0)

		time.Sleep(time.Minute)

		gen := spk.BeginBuffering("UPNP")

		time.Sleep(20 * time.Second)

		if spk.StartAt() != time.Minute {
			t.Errorf("starts again at %v", spk.StartAt())
		}

		spk.ConfirmPlaying(gen)
		time.Sleep(time.Minute)

		if _, position, _ := spk.Position(); position != 120000 {
			t.Errorf("at %d", position)
		}
	})
}

func TestSkipPodcast(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		spk := playingPodcast(t, 20*time.Second)

		for _, step := range []struct{ by, want time.Duration }{
			{30 * time.Second, 50 * time.Second}, {-15 * time.Second, 35 * time.Second}, {-time.Minute, 0},
		} {
			podcast, err := spk.SkipPodcast(t.Context(), step.by)
			if !podcast || err != nil || spk.StartAt() != step.want {
				t.Errorf("%v: at %v, %v %v", step.by, spk.StartAt(), podcast, err)
			}
		}

		skipNearTheEnd(t, spk)
		spk.ApplyKey("AUX_INPUT")

		if podcast, _ := spk.SkipPodcast(t.Context(), time.Second); podcast {
			t.Error("skipped in AUX")
		}
	})
}

// skipNearTheEnd: ahead stops just before the end of the 30 minutes, and does nothing there.
func skipNearTheEnd(t *testing.T, spk *speakerstate.Speaker) {
	t.Helper()

	end := 30*time.Minute - 2*time.Second

	for range 2 {
		_, err := spk.SkipPodcast(t.Context(), 40*time.Minute)
		if err != nil || spk.StartAt() != end {
			t.Errorf("ahead at the end: at %v, %v", spk.StartAt(), err)
		}
	}

	// With its advertisements the episode is longer than its feed says.
	spk.ConfirmPlaying(spk.BeginBuffering("UPNP"))
	time.Sleep(time.Minute)

	_, err := spk.SkipPodcast(t.Context(), 30*time.Second)
	if _, position, _ := spk.Position(); err != nil || position != int((end+time.Minute).Milliseconds()) {
		t.Errorf("ahead past the length: at %d, %v", position, err)
	}

	_, err = spk.SkipPodcast(t.Context(), -15*time.Second)
	if err != nil || spk.StartAt() != end+45*time.Second {
		t.Errorf("back past the length: at %v, %v", spk.StartAt(), err)
	}
}

// Holding a preset key keeps the show, not the file of today's episode.
func TestStoreAPodcastFromTheKeys(t *testing.T) {
	t.Parallel()

	spk := playingPodcast(t, 0)

	stored, err := spk.StoreCurrentAsPreset("PRESET_2")
	if !stored || err != nil {
		t.Fatalf("%v %v", stored, err)
	}

	presets, _ := spk.Presets(t.Context())
	if len(presets) != 1 || presets[0].Source != podcasts.Source || presets[0].Location != "resume:"+podFeed ||
		presets[0].Name != "Broncode" {
		t.Errorf("stored %+v", presets)
	}
}

// resumedPodcast is what the Resume hook was asked for.
type resumedPodcast struct {
	claim         uint64
	feed, episode string
	from          time.Duration
}

// askedAgain is what the show that plays starts with when it is asked for again: what a key
// that stores it now holds.
func askedAgain(t *testing.T, spk *speakerstate.Speaker) string {
	t.Helper()

	stored, err := spk.StoreCurrentAsPreset("PRESET_6")
	if !stored || err != nil {
		t.Fatalf("stored %v, %v", stored, err)
	}

	presets, err := spk.Presets(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	for _, preset := range presets {
		if preset.Slot == 6 {
			return preset.Location
		}
	}

	return ""
}

// A podcast that played goes on through ResumeIf as a podcast, from where it was: the episode
// is looked up again, not selected as the plain file it is. Its key stays selected, and
// stays what the show starts with when asked for again, only while it holds the show; an
// episode that was still looked up is asked for as before.
func TestResumeIfGoesOnWithAPodcast(t *testing.T) {
	t.Parallel()

	const (
		leftAt    = 20 * time.Minute
		otherFeed = "https://feeds.example.org/b.xml"
	)

	for _, test := range []struct {
		name           string
		slot, wantSlot int
		episode        string
		wantAsk        string
	}{
		{"from its key", 4, 4, "1", "new:" + podFeed},
		{"without a key", 0, 0, "1", "resume:" + podFeed},
		{"its key holds a station now", 1, 0, "1", "resume:" + podFeed},
		{"its key holds another show now", 2, 0, "1", "resume:" + podFeed},
		{"still looked up", 4, 4, "", "new:" + podFeed},
		{"still looked up, its key gone", 1, 0, "", "resume:" + podFeed},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			spk, _ := podSpeaker(t)
			asked, resumes := make(chan resumedPodcast, 1), make(chan resumedPodcast, 1)

			spk.SetPodcasts(podcasts.Hooks{
				Ask: func(claim uint64, location string) { asked <- resumedPodcast{claim: claim, feed: location} },
				Resume: func(claim uint64, feed, episode string, from time.Duration) {
					resumes <- resumedPodcast{claim: claim, feed: feed, episode: episode, from: from}
				},
				Left: nil,
			})

			err := errors.Join(
				spk.StorePreset(t.Context(), 1, "TUNEIN", "stationurl", "http://radio.example/538", "Radio 538", ""),
				spk.StorePreset(t.Context(), 2, podcasts.Source, "", "new:"+otherFeed, "Other", ""),
			)
			if err != nil {
				t.Fatal(err)
			}

			what := &speakerstate.Resume{
				Slot: test.slot, Source: "UPNP", Location: "https://media.example.org/1.mp3",
				Name: "Broncode", Art: podArt,
				Podcast: speaker.Podcast{Feed: podFeed, Episode: test.episode}, Position: leftAt,
			}

			played, err := spk.ResumeIf(t.Context(), what, func(*speakerstate.StatusSnapshot) bool { return false })
			if played || err != nil || !spk.IsStandby() {
				t.Fatalf("refused, yet played %v, %v, standby %v", played, err, spk.IsStandby())
			}

			played, err = spk.ResumeIf(t.Context(), what,
				func(status *speakerstate.StatusSnapshot) bool { return status.Standby })
			if !played || err != nil {
				t.Fatalf("played %v, %v", played, err)
			}

			var got resumedPodcast

			select {
			case got = <-asked:
				if test.episode != "" || got.feed != test.wantAsk {
					t.Fatalf("asked for %q as a preset does; episode %q, want %q", got.feed, test.episode, test.wantAsk)
				}
			case got = <-resumes:
				if got.feed != podFeed || got.episode != test.episode || got.episode == "" || got.from != leftAt {
					t.Fatalf("looked up %+v", got)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no episode was looked up")
			}

			if waiting := now(t, spk); waiting.Source != "UPNP" || waiting.Location != "" ||
				waiting.Station != "Broncode" || waiting.Podcast != (speaker.Podcast{Feed: podFeed}) {
				t.Errorf("while its episode is looked up: %+v", waiting)
			}

			if !spk.StartPodcast(got.claim, podTrack(leftAt)) {
				t.Fatal("the claim was gone")
			}

			if on := spk.Podcast(); on.Track == nil || on.Position != leftAt || spk.SelectedSlot() != test.wantSlot {
				t.Errorf("plays %+v on slot %d", on, spk.SelectedSlot())
			}

			if again := askedAgain(t, spk); again != test.wantAsk {
				t.Errorf("goes on as %q, want %q", again, test.wantAsk)
			}
		})
	}
}

// Without the podcasts' hooks nothing can look the episode up, and nothing changes.
func TestResumeIfLeavesAPodcastWithoutHooks(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()

	played, err := spk.ResumeIf(t.Context(), &speakerstate.Resume{
		Source: "UPNP", Location: "https://media.example.org/1.mp3",
		Podcast: speaker.Podcast{Feed: podFeed, Episode: "1"},
	}, func(*speakerstate.StatusSnapshot) bool { return true })
	if played || err != nil || !spk.IsStandby() {
		t.Fatalf("played %v, %v, standby %v", played, err, spk.IsStandby())
	}
}
