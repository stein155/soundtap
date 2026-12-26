// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/podcasts"
)

const (
	podFeed = "https://feeds.example.org/a.xml"
	podShow = `{"feed":"` + podFeed + `","name":"Broncode","art":"https://img.example.org/a.jpg"}`
)

func getPodcasts(t *testing.T, handler http.Handler) podcasts.State {
	t.Helper()

	var got podcasts.State

	rec := do(t, handler, "GET", "/api/podcasts", "")

	err := json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || err != nil {
		t.Fatalf("podcasts: %d %s", rec.Code, rec.Body)
	}

	return got
}

func TestFollowAndUnfollowAPodcast(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	if body := do(t, handler, "GET", "/api/podcasts", "").Body.String(); !strings.Contains(body, `"shows":[]`) ||
		!strings.Contains(body, `"progress":[]`) {
		t.Errorf("nothing followed yet: %s", body)
	}

	if rec := do(t, handler, "POST", "/api/podcasts", podShow); rec.Code != http.StatusNoContent {
		t.Fatalf("follow: %d %s", rec.Code, rec.Body)
	}

	if got := getPodcasts(t, handler).Shows; len(got) != 1 || got[0].Name != "Broncode" || got[0].Updated == 0 {
		t.Errorf("followed %+v", got)
	}

	if rec := do(t, handler, "DELETE", "/api/podcasts", `{"feed":"`+podFeed+`"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("unfollow: %d %s", rec.Code, rec.Body)
	}

	if got := getPodcasts(t, handler).Shows; len(got) != 0 {
		t.Errorf("still followed %+v", got)
	}
}

func TestPodcastsRefuseWhatIsNoPublicFeed(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	for _, feed := range []string{"", "file:///etc/passwd", "http://192.168.1.1/feed"} {
		for _, req := range [][3]string{
			{"POST", "/api/podcasts", `{"feed":"` + feed + `","name":"x"}`},
			{"POST", "/api/podcasts/play", `{"feed":"` + feed + `"}`},
			{"POST", "/api/podcasts/merge", `{"shows":[{"feed":"` + feed + `","name":"x","updated":1}]}`},
			{"GET", "/api/podcasts/episodes?feed=" + feed, ""},
			{"PUT", "/api/presets/4", `{"source":"PODCAST","location":"new:` + feed + `","name":"x"}`},
			{"POST", "/api/alarms", `{"enabled":true,"time":"07:00","volume":16,` +
				`"item":{"source":"PODCAST","name":"x","location":"new:` + feed + `"}}`},
		} {
			rec := do(t, handler, req[0], req[1], req[2])
			if rec.Code != http.StatusBadRequest {
				t.Errorf("%s %s with feed %q: %d %s", req[0], req[1], feed, rec.Code, rec.Body)
			}
		}
	}
}

func TestPodcastOnAPresetAndAnAlarm(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	body := `{"source":"PODCAST","location":"new:` + podFeed + `","name":"Broncode","logo":""}`
	if rec := do(t, handler, "PUT", "/api/presets/4", body); rec.Code != http.StatusOK {
		t.Fatalf("preset: %d %s", rec.Code, rec.Body)
	}

	if got := do(t, handler, "GET", "/api/presets", "").Body.String(); !strings.Contains(got, "new:"+podFeed) {
		t.Errorf("presets %s", got)
	}

	alarm := `{"enabled":true,"time":"07:00","volume":16,` +
		`"item":{"source":"PODCAST","name":"Broncode","location":"new:` + podFeed + `"}}`
	if rec := do(t, handler, "POST", "/api/alarms", alarm); rec.Code != http.StatusOK {
		t.Errorf("alarm: %d %s", rec.Code, rec.Body)
	}
	// A favorite stays a station or a stream.
	favorite := `{"source":"PODCAST","name":"Broncode","location":"new:` + podFeed + `","art":""}`
	if rec := do(t, handler, "POST", "/api/favorites", favorite); rec.Code != http.StatusBadRequest {
		t.Errorf("favorite: %d %s", rec.Code, rec.Body)
	}
}

// A show's name comes from its feed or the podcast search, and some run past the 64
// characters a preset name may have. Such a show still goes on a preset, an alarm and a
// scene, under its name cut to fit: refused, it could not be put on any of them.
func TestAShowWithALongNameGoesOnAPresetAnAlarmAndAScene(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	long := strings.Repeat("Slaapverhalen voor kinderen ", 4) // 112 characters
	cut := strings.TrimSpace(string([]rune(long)[:64]))

	preset := `{"source":"PODCAST","location":"new:` + podFeed + `","name":"` + long + `","logo":""}`
	if rec := do(t, handler, "PUT", "/api/presets/4", preset); rec.Code != http.StatusOK {
		t.Errorf("preset: %d %s", rec.Code, rec.Body)
	}

	if got := do(t, handler, "GET", "/api/presets", "").Body.String(); !strings.Contains(got, `"`+cut+`"`) {
		t.Errorf("preset not under the cut name %q: %s", cut, got)
	}

	alarm := `{"enabled":true,"time":"07:00","volume":16,` +
		`"item":{"source":"PODCAST","name":"` + long + `","location":"new:` + podFeed + `"}}`
	if rec := do(t, handler, "POST", "/api/alarms", alarm); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"`+cut+`"`) {
		t.Errorf("alarm: %d %s", rec.Code, rec.Body)
	}

	if got := do(t, handler, "GET", "/api/alarms", "").Body.String(); !strings.Contains(got, `"`+cut+`"`) {
		t.Errorf("alarm not kept under the cut name: %s", got)
	}

	scene := strings.Replace(podcastScene("new:"+podFeed, selfID), `"Radio 538"`, `"`+long+`"`, 1)
	if rec := do(t, handler, "POST", "/api/scenes", scene); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"`+cut+`"`) {
		t.Errorf("scene: %d %s", rec.Code, rec.Body)
	}
}

func TestMergePodcastsAnswersWithAllOfThem(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	if rec := do(t, handler, "POST", "/api/podcasts", podShow); rec.Code != http.StatusNoContent {
		t.Fatalf("follow: %d %s", rec.Code, rec.Body)
	}

	theirs := `{"shows":[{"feed":"https://feeds.example.org/b.xml","name":"B","updated":1766563200000}],` +
		`"progress":[{"feed":"` + podFeed + `","id":"1","positionMs":60000,"updated":1766563200000}]}`

	rec := do(t, handler, "POST", "/api/podcasts/merge", theirs)
	for _, want := range []string{podFeed, "/b.xml", `"positionMs":60000`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("answer without %s: %d %s", want, rec.Code, rec.Body)
		}
	}

	if got := getPodcasts(t, handler); len(got.Shows) != 2 || len(got.Progress) != 1 {
		t.Errorf("after the merge %+v", got)
	}
}

// A restore adds the file's podcasts and preset, and takes away none followed since.
func TestBackupCarriesPodcasts(t *testing.T) {
	t.Parallel()

	from, _ := newServer(t)
	for _, req := range [][3]string{
		{"POST", "/api/podcasts", podShow},
		{"PUT", "/api/presets/4", `{"source":"PODCAST","location":"latest:` + podFeed + `","name":"Broncode"}`},
		{
			"POST", "/api/podcasts/merge",
			`{"progress":[{"feed":"` + podFeed + `","id":"1","done":true,"updated":1766563200000}]}`,
		},
	} {
		if rec := do(t, from, req[0], req[1], req[2]); rec.Code >= 300 {
			t.Fatalf("%s: %d %s", req[1], rec.Code, rec.Body)
		}
	}

	file := do(t, from, "GET", "/api/backup", "").Body.String()

	onto, _ := newServer(t)
	other := strings.ReplaceAll(podShow, "a.xml", "b.xml")

	if rec := do(t, onto, "POST", "/api/podcasts", other); rec.Code != http.StatusNoContent {
		t.Fatalf("follow: %d %s", rec.Code, rec.Body)
	}

	if rec := do(t, onto, "POST", "/api/restore", file); rec.Code >= 300 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	if got := getPodcasts(t, onto); len(got.Shows) != 2 || len(got.Progress) != 1 || !got.Progress[0].Done {
		t.Errorf("after the restore %+v", got)
	}

	if got := do(t, onto, "GET", "/api/presets", "").Body.String(); !strings.Contains(got, "latest:"+podFeed) {
		t.Errorf("presets %s", got)
	}

	bad := strings.Replace(file, `"feed": "https://`, `"feed": "file://`, 1)
	if bad == file {
		bad = strings.Replace(file, `"feed":"https://`, `"feed":"file://`, 1)
	}

	if rec := do(t, onto, "POST", "/api/restore", bad); rec.Code != http.StatusBadRequest {
		t.Errorf("a file with a local feed: %d", rec.Code)
	}
}
