// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package firmware

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/stein155/soundtap/app/internal/stu"
)

// An install's report names its result with a code, so the page can say it in its own
// language.
func TestInstallReportNamesItsResult(t *testing.T) {
	t.Parallel()

	for _, scenario := range []struct {
		name          string
		home, restart bool
		want          string
	}{
		{"reboot to run it", true, false, "installed"},
		{"restarts on its own", true, true, "installed_restarting"},
		{"recovery state not saved", false, true, "installed_unsaved"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			handler := new(Handler)
			if scenario.home {
				handler.homeDir = t.TempDir()
			}

			job := new(installJob)
			job.req.restart = scenario.restart
			rec := httptest.NewRecorder()

			handler.reportInstalled(rec, job, new(stu.Package))

			var rep struct {
				ReasonCode   string `json:"reasonCode"`
				ReasonDetail string `json:"reasonDetail"`
			}

			err := json.Unmarshal(rec.Body.Bytes(), &rep)
			if err != nil {
				t.Fatal(err)
			}

			if rep.ReasonCode != scenario.want {
				t.Errorf("reasonCode = %q, want %q (%s)", rep.ReasonCode, scenario.want, rec.Body)
			}

			if (rep.ReasonDetail != "") != (scenario.want == "installed_unsaved") {
				t.Errorf("reasonDetail = %q for %s", rep.ReasonDetail, scenario.want)
			}
		})
	}
}
