# 0111. The ST20 standby screen shows the time alone

Status: accepted — 2026-11-19, revised 2026-11-24, 2026-11-28, 2026-12-06 (twice) and 2026-12-07

## Context

The ST20 has an OLED panel; the ST10, the Wireless Link and the ST300 have none. Owners asked
for a clock on it in standby, as stock's software shows.

A clock needs the time and a timezone, and the rootfs has no zoneinfo and no configured zone.
A speaker could guess its place from its public IP address, but a radio should not contact a
lookup service on its own, and the guess is often wrong.

An OLED wears where it is lit: what stays on the panel for the whole of standby, day after
day, ages those pixels first. Stock's clock is the time alone and walks over the panel
([standby clock](../hardware/st20/standby-clock.md)).

## Decision

The standby screen shows the time alone, in the zone of the browser that saved the settings.

- **What it shows.** The time in thin full-white digits, as bright as stock's
  ([standby clock](../hardware/st20/standby-clock.md)); on a 12-hour clock PM on a line
  under it in the afternoon and nothing in the morning, as on stock. No date, no weather.
  There is no setting for the clock's brightness.
- **How it moves.** It walks the panel as stock's does (owner's decision of 2026-12-07): one
  pixel diagonally every 4.92 s, back on the axis that reaches an edge, over stock's area,
  columns 3 to 124 and rows 7 to 99. Its place follows from the time, not from a random start,
  and its walk is sized once for each clock's widest time
  ([standby clock](../hardware/st20/standby-clock.md#soundtap)). The time keeps its line
  with or without PM, so a 12-hour clock no longer drops 6 px in the morning. The most-used
  pixel gets 0.072 to 0.077 of an always-white pixel's daily drive on a 24-hour clock
  (stock's: 0.071 to 0.080) and 0.096 to 0.101 on a 12-hour one (stock's: 0.068).
- **The zone.** Stock shows its clock without a place, so SoundTap's does too: the web UI stores the
  zone of the browser that opens the speaker's settings for a panel that has none yet, and
  again with every display save. A first install from stock takes stock's clock settings and
  zone instead ([ADR 0129](0129-first-install-keeps-settings.md)). Until a zone is known the
  standby screen stays dark.
- **The zone data** is built into `soundtapd` (`time/tzdata`), because the rootfs ships no
  zoneinfo. The time itself comes from NTP ([ADR 0125](0125-time-sources-and-clock-gating.md)).
- **Settings.** Clock on or off, 12 or 24 hours. Settings files from before 0.1.0 may still
  hold `city`, `lat`, `lon`, `weatherOn` and `brightness`; the loader ignores them, and
  `PUT /api/settings` accepts and drops a `display.brightness` an older page still sends.

Alternatives that lost:

- **A date and weather line under the clock** (with a town looked up at Open-Meteo), which
  alpha builds had. A second line keeps more pixels lit for the whole of standby; the weather
  also made the speaker contact a service, and the town search added a route and a page of
  settings. Removed before 0.1.0.
- **Locating the speaker by its IP address.** The speaker would call a lookup service by itself
  and often get the wrong town.
- **A drift of a few pixels about the middle**, nine places within 4 px, one a minute (until
  2026-12-07), so the clock stayed where the eye expects it. At full white its most-used pixel
  wore about four and a half times as fast as stock's on a 24-hour clock (0.34 to 0.36 of a
  white pixel's daily drive) and about four times on a 12-hour clock (0.28 to 0.30).
- **A dim clock** (grey 7 of 15, then grey 4, in a heavier face), so that its most-used pixel
  wore no faster than stock's while it stayed near the middle: it looked much darker than
  stock's clock.
- **AM as well as PM under a 12-hour clock.** The M the two share would be lit all day, and its
  worst pixel would get 0.59 of a white pixel's drive.
- **A timezone picker.** One more setting for the case of a browser in another zone than the
  speaker; saving the display settings from a browser at home puts it right.

## Consequences

- The clock shows once the speaker's settings were opened in a browser, or at once after an
  install from stock that had a zone; a speaker without either has no zone and no clock.
- The speaker never guesses where it is and contacts no service for the clock beyond NTP.
- Saving the display settings from a browser in another timezone moves the clock to that zone.
  An alarm keeps its own timezone field (`settings.WakeAlarm`), used only when the display has no
  zone.
- The built-in zone data adds about 450 KB to `soundtapd`.

## Code

- `app/internal/panel/clock.go`: `panel.RunClockScreen` (standby frame) and `clockZone`; it
  imports `time/tzdata`. The walk is `walkFor` and `walkStep` there.
- `app/oled/screen/screens.go`: `screen.Standby`.
- `app/internal/settings/settings.go`: `settings.Display` and `settings.Display.ClockOn`.
- `app/frontend/src/hooks/useSpeakerSettings.ts`: stores the browser's zone.
- `os/overlay/opt/soundtap/clock.sh`: sets the clock from NTP.
