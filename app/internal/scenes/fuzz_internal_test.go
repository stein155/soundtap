// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package scenes

import (
	"encoding/json"
	"slices"
	"testing"
)

// FuzzMerged is the list of scenes another speaker sends over the sync route. Whatever it
// says, what is kept is within the limits and made of records a speaker of ours writes, the
// order the records came in does not matter, and taking the same list again changes nothing.
// `go test` runs the seeds; `go test -fuzz=FuzzMerged ./internal/scenes` searches further.
func FuzzMerged(f *testing.F) {
	room := `"rooms":[{"id":"KITCHEN","name":"Kitchen","volume":10}]`
	radio := `{"id":"a1","name":"Radio","item":{"source":"TUNEIN","name":"538","location":"s6712","art":""},` +
		room + `}`
	f.Add([]byte(`[{"id":"a1","rev":5,"scene":` + radio + `},{"id":"a1","rev":5},{"id":"b2","rev":7}]`))
	f.Add([]byte(`[{"id":"a1","rev":0,"scene":` + radio + `},{"id":"../x","rev":1},` +
		`{"id":"b","rev":1,"scene":` + radio + `}]`))
	f.Add([]byte(`[{"id":"a1","rev":4503599627370497},{"id":"a1","rev":-1,"scene":null}]`))
	f.Add([]byte(`[{"id":"a1","rev":5,"scene":{"id":"a1","name":"x",` +
		`"rooms":[{"id":"K","volume":101},{"id":"K","volume":1}]}}]`))
	f.Add([]byte(`[]`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var theirs []Record

		err := json.Unmarshal(data, &theirs)
		if err != nil {
			return
		}

		all, changed := merged(nil, slices.Clone(theirs))
		if len(changed) != len(all) {
			t.Fatalf("%d records kept, %d of them called new", len(all), len(changed))
		}

		live, deleted := 0, 0

		for index := range all {
			if !usable(&all[index]) || index > 0 && all[index-1].ID >= all[index].ID {
				t.Fatalf("record %d of %+v is no record of ours, or out of order", index, all)
			}

			if all[index].Scene == nil {
				deleted++
			} else {
				live++
			}
		}

		if live > MaxStored || deleted > maxDeleted {
			t.Fatalf("%d scenes and %d deletions kept", live, deleted)
		}

		backwards := slices.Clone(theirs)
		slices.Reverse(backwards)

		other, _ := merged(nil, backwards)
		if Digest(other) != Digest(all) {
			t.Fatalf("the order of the records decided what was kept:\n%+v\n%+v", all, other)
		}

		again, news := merged(all, slices.Clone(theirs))
		if len(news) != 0 || Digest(again) != Digest(all) {
			t.Fatalf("the same records were news a second time: %+v", news)
		}
	})
}
