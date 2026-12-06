# ST20 standby clock: how stock keeps the OLED from burning in

Source identity and missing provenance are listed in the
[RE source register](../../../os/stock/PROVENANCE.md#reverse-engineering-source-register).
Static analysis only; nothing here was measured on a speaker.

The stock clock in standby is drawn by BoseApp (`CClockScreenTO`, moved by
`CWalkingClockItem`). Its one measure against burn-in is that it walks:

- **Path.** The clock group (four digits and the colon, plus the PM marker or the music cue
  when shown) moves one pixel in x and one in y together, diagonally, and turns back on the
  axis that reaches an edge. The first direction is one of the four diagonals at random.
- **Area.** y runs over 0 to 71 and x over 0 to 122 minus the group's width, with the group
  drawn 3 pixels right and 7 down of that place: over time it covers columns 3 to 124 and
  rows 7 to 99. A one-digit hour on a 12-hour clock shifts x to keep the group in place.
- **Speed.** One step about every 4.9 s (a 5000 ms interval counted on a 120 ms animation
  tick): a vertical round trip takes about 12 minutes.
- **No dimming.** The clock's brightness setting (0 to 100, default 70) only switches the
  clock off at 0; any other value draws the same full-white digits. Nothing in userspace
  changes the panel's contrast, precharge or grey-scale table, and there is no night
  dimming.
- **Digits.** Bitmaps, not a font: `/opt/Bose/OLED_Clock_0.png` to `OLED_Clock_9.png`, 19×22 px
  each with a digit 20 px tall and 14 px wide (the 1 is 8), and `OLED_Clock_Colon.png`, 6×22 px
  with two dots of 3×3. Their strokes are white with grey edges (the brightest pixel is 255
  in 0, 2, 8, 9 and the colon and 251 in the other six digits, level 15 on the panel either
  way): a stem is two white pixels and one half-lit, about 2.5 px. BoseApp draws them
  unscaled. A 12-hour clock has `OLED_Clock_PM.png`, 17×7 px and white, for the afternoon;
  there is no bitmap for AM, in the rootfs or among BoseApp's file names, so the morning has
  no marker.
- **Panel.** The kernel's `ssd_spi` driver (`drivers/video/fbdev/ssd_spi.c`) sets the panel up
  once, when it starts, from one of two tables: the first for `oled_type` 0 on the kernel's
  command line, the second for `oled_type=1`. The ST20 measured here has `oled_type=0`; its
  table is the 48 bytes at `0x5f2eac` of the unpacked kernel: contrast `0x81 0x85`, phase
  lengths `0xb1 0x16`, clock `0xb3 0x90`, second precharge `0xb6 0x0f`, VCOMH `0xbe 0x00`,
  `0xd5 0x63` and the grey table `0xb8` 3, 6, 8, 11, 14, 18, 22, 27, 31, 36, 41, 46, 51, 57,
  63. (The other table has contrast `0x9c` and another grey table.) The framebuffer is 8 bits a
  pixel and the driver sends each pixel's high four bits (`nibble_select` `h`), so white is
  level 15, a pulse of 63. The driver has sysfs files for the contrast, phase length, second
  precharge and grey table, and nothing in the rootfs writes them: only `scmmond` writes the
  driver's `dpower`, to switch the panel off. So the clock is lit at contrast `0x85`, level 15,
  for all of standby.
- **Light.** Over the 1440 minutes of a 24-hour day the clock lights 522 pixels on average,
  the light of 376 white ones when each grey level counts by its pulse. A 12-hour clock with
  its PM lights 445, the light of 325.
- **No timeout.** The clock stays up for as long as the speaker is in standby. The panel
  goes dark only with the clock switched off, or when the low-power standby cuts the
  display's power.

## Where stock keeps the clock's settings

BoseApp keeps them in `/mnt/nv/BoseApp-Persistence/1/ClockDisplay.xml` (its persistable
`ClockDisplay`), one `clockConfig` element inside `clockDisplay` with every field an attribute
(seen on the owner's ST20, 2026-11-24):

| Attribute | Default (`ClockConfiguration.proto` in `libCore.so`) | Meaning |
| --- | --- | --- |
| `timezoneInfo` | empty | IANA zone, as `Europe/Amsterdam` |
| `userEnable` | `true` | the clock on or off |
| `timeFormat` | `TIME_FORMAT_12HOUR_ID` | or `TIME_FORMAT_24HOUR_ID` |
| `brightnessLevel` | 70 | 0 switches the clock off; other values draw the same |
| `userOffsetMinute`, `userUtcTime` | 0 | a hand-set time |

It also links `/mnt/nv/localtime` to `/usr/share/zoneinfo/<zone>`. On the first start after an
install from stock soundtapd takes these over once
([ADR 0129](../../decisions/0129-first-install-keeps-settings.md)).

## SoundTap

SoundTap's clock (`app/internal/panel/clock.go`) is as bright as stock's. The panel gets the
same set-up, byte for byte (`oledInit` in `app/oled/spidev.go`), and standby is drawn unfaded,
at contrast `0x85`. The digits are full white, level 15, in Montserrat 400 at 30 px: 21 px
tall with a stem of about 2.2 px, against stock's 20 px and 2.5 px. Over a day the 24-hour clock
lights 556 pixels on average, the light of 370 white ones against stock's 376: the same
brightness for each pixel and no more light from the whole clock. On a 12-hour clock the
afternoon has PM under the time, full white in Montserrat 400 at 11 px (the light of 34 white
pixels against 37 for stock's bitmap), and the morning has no marker, as on stock: 478 pixels,
the light of 317 against stock's 325. Tests hold both clocks there (`TestInitIsStocks` in
`app/oled`, `TestStandbyIsAsBrightAsStock` in `app/oled/screen`). The level is one constant,
`standbyLevel` in `app/oled/screen/screens.go` (`CLOCK_LEVEL` in the design).

It does not walk the panel as stock's does: every minute it moves to the next of nine places no
more than 4 px from the middle (`driftPath` in `app/internal/panel/panel.go`). That costs wear.
Stock spreads its wear over most of the panel, and over a day the most-used pixel of its 24-hour
clock gets 0.07 to 0.08 of the drive of a pixel that is white all day. SoundTap's gets 0.34 to
0.36 on a 24-hour clock (it depends on which of the nine places a minute of the day falls on),
about four and a half times as much, and 0.28 to 0.30 on a 12-hour clock, about four times.
An AM marker would make that worse: AM in the morning and PM in the afternoon keep the M they
share lit all day, 0.59 for its worst pixel, which is one more reason to mark the afternoon
alone. From 2026-12-06 the clock was grey 4 of 15 in Montserrat 600 for the wear's sake (0.09
on a 24-hour clock, about level with stock), which lit each pixel with a pulse of 11 against
stock's 63 and looked far darker than stock's clock. A clock that is both as bright as stock's
and wears as little needs stock's walk.

Like stock it shows the time alone, with PM under it in the afternoon on a 12-hour clock: no
date and no weather, which would light more pixels for the whole of standby
([ADR 0111](../../decisions/0111-st20-standby-clock.md)).

Nothing in this comparison was measured on a panel: it rests on the bytes both systems send and
on the pixels both draw.

While music plays the panel has no status bar: no clock, source or room is drawn, as those
would stay lit in one place for as long as something plays. A pause or stop icon, a preset's
number, the radio's badge, a stereo pair's L or R and the Portable's battery are drawn only
when they apply. The playing screen orbits: every minute it moves one pixel around its place
and back (`orbitFrame`). Thirty seconds after the last key it keeps only its title, at grey 8,
drifting as the clock does.
