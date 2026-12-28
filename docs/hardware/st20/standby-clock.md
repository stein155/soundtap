# ST20 standby clock: how stock keeps the OLED from burning in

Source identity and missing provenance are listed in the
[RE source register](../../../os/stock/PROVENANCE.md#reverse-engineering-source-register).
Static analysis only; nothing here was measured on a speaker.

The stock clock in standby is drawn by BoseApp (`CClockScreenTO`, moved by
`CWalkingClockItem`). Its one measure against burn-in is that it walks:

- **Path.** The clock group (four digits and the colon, plus the PM marker or the music cue
  when shown) moves one pixel in x and one in y together, diagonally, and turns back on the
  axis that reaches an edge: at once at the left, right and top, and after a second step on
  the bottom row (the step routine at `0x481edc` of BoseApp 27.0.6 tests `x >= right` but
  `y > bottom`). The first direction is one of the four diagonals at random: `srand(time())`,
  then `rand() & 3` indexes the table at `0x5cc228`, (-1,-1), (-1,1), (1,1), (1,-1)
  (`0x481e90` to `0x481ebe`). The walk starts from the place the clock screen hands over,
  which a CLI command can set (`HandleCliClockSetCoordinates`).
- **Area.** y runs over 0 to 71 (`0x481ec6`) and x over 0 to 122 minus the group's width
  (`0x481f76`): 82 for the time alone, 99 with the PM or the cue. The draw routine
  (`0x482098`) puts the digits at x+3, +22, +47 and +66 and the colon at x+41, all at y+7, the
  cue (17×15) at x+85, y+7 and the PM (17×7) at x+85, y+22: right of the minutes, its foot on
  the digits' foot, moving with them. Over time the group covers columns 3 to 124 and rows 7
  to 99. A one-digit hour on a 12-hour clock drops the first digit and narrows the group by
  19; x moves 19 the other way, so the other digits stay where they were.
- **Speed.** One step about every 4.9 s: the 5000 ms interval (set at `0x466122`) is counted
  as `interval / 120` ticks (`0x4820da`) of the 120 ms animation tick, 41 ticks. A vertical
  round trip takes about 12 minutes.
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
(seen on the bench ST20, 2026-11-24):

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
at contrast `0x85` on type 0 or `0x9c` on type 1. The digits are full white, level 15, in Montserrat 400 at 30 px: 21 px
tall with a stem of about 2.2 px, against stock's 20 px and 2.5 px. Over a day the 24-hour clock
lights 556 pixels on average, the light of 370 white ones against stock's 376: the same
brightness for each pixel and no more light from the whole clock. On a 12-hour clock the
afternoon has PM under the time, full white in Montserrat 400 at 11 px (the light of 34 white
pixels against 37 for stock's bitmap), and the morning has no marker, as on stock: 478 pixels,
the light of 317 against stock's 325. Tests hold both clocks there (`TestInitIsStocks` in
`app/oled`, `TestStandbyIsAsBrightAsStock` in `app/oled/screen`). The level is one constant,
`standbyLevel` in `app/oled/screen/screens.go` (`CLOCK_LEVEL` in the design).

It walks the panel as stock's does (`walkFor` in `clock.go`): one pixel in x and one in y
every 4.92 s (`walkStep`, stock's 41 ticks of 120 ms), back at once at the left, right and top,
a step longer on the bottom row, over the same area: no lit pixel leaves columns 3 to 124 and
rows 7 to 99, and the widest and tallest times reach each of those edges
(`TestStandbyWalkStaysInStocksArea`). The PM moves with the time. Where it differs, by choice:

- **The place follows from the time.** The step is the wall clock's milliseconds divided by
  4920, folded into the round trips, so a restart or a repaint lands on the same pixel. Stock
  starts from the place it was handed and picks its first diagonal at random; SoundTap starts
  nowhere in particular and goes the same way round. Over a day both cover the area alike.
- **One area for each clock.** The group is SoundTap's own and centred, so its width varies
  with the digits. The walk is sized once for the widest time of each clock (and its PM line)
  rather than for the time on show, as stock does: dx from -19 to 18 and dy from -26 to 46 on
  a 24-hour clock, dx from -22 to 23 and dy from -26 to 32 on a 12-hour one. So the clock does
  not jump when the width changes, and at noon it does not clamp as stock's does when its PM
  narrows the walk.
- **PM under the time, not beside it.** The time keeps its line with or without the PM, so a
  12-hour clock no longer drops 6 px in the morning and jumps back at noon; the morning simply
  leaves the PM line dark.

Wear, as a share of the drive a pixel gets when it is white all day, for the most-used pixel,
over 40 days from 2026-12-07 (the walk's phase in the day moves from day to day):

| Clock | SoundTap | Stock |
| --- | --- | --- |
| 24-hour | 0.072 to 0.077 | 0.071 to 0.080 |
| 12-hour | 0.096 to 0.101 | 0.068 |

The 24-hour clock wears as stock's does. The 12-hour clock wears about one and a half times as
fast as stock's: its walk is sized for "12:59" with its PM line under it, while stock's widens
by a digit for a one-digit hour and has its PM beside the time. That is still a third of what
the clock got when it stayed within 4 px of the middle (0.28 to 0.30; 0.34 to 0.36 on a 24-hour
clock). An AM marker would add wear: AM and PM share the M, which would be lit all day.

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
drifting a few pixels about its place (`driftAt`).

## Selecting the OLED controller settings

Bose 27.0.6 reads a hardware strap. A speaker's series and the presence of
Bluetooth do not establish which controller settings it needs. In the stock
U-Boot payload (offsets exclude the 64-byte image header), the package test
at `0x894` checks whether bits 17:16 of `0x44e107fc` equal 2. At
`0x1858–0x18d8` that selects GPIO1_8 on SM2 or GPIO3_15 on SCM. U-Boot
sets the pad to GPIO input with pull-down, waits 1 ms, reads the level and
returns the pad to the SPI function. It sets `oled_type` and sends the
corresponding table at `0x197c–0x19a0`. The stock kernel probe at
`0x2390b4` selects type 1 only for the string `1`. Its default is `0`.

The two stock tables agree between the bootloader and kernel. The second
starts at `0x5f2edc` in the decompressed kernel and is 49 bytes long.
Compared with type 0 it changes contrast to `0x9c`, phase lengths to
`0x31`, clock to `0x91`, adds `0xb9`, sets VCOMH to `0x07`, changes the
`0xd5` parameter to `0x62` and uses a different grey table. Both address
the same 128 by 100 pixels.

SoundTap samples before the SCM splash drives MOSI. On SM2 it waits for
board identification and samples only on spotty3 and mojo3, before Linux
takes over the bus. SM2 still starts its display in Linux. The sampler
restores the original pin mux and direction. The kernel command line
carries `soundtap.oled_type=0` or `soundtap.oled_type=1` to soundtapd.
A GPIO clock timeout, an older SoundTap bootloader without this marker or
an unrecognized value leaves type 0 in use. Updating only the app cannot
add strap detection to an older bootloader. Conversely, an older app ignores
the marker and can switch a type 1 splash back to type 0. Check both versions.
When a slot falls back to Bose under SoundTap U-Boot, the final command line
also fills the existing bare `oled_type=` argument with the strap value.
This works for recipes already saved on the speaker.

The saved spotty SCM environment records type 0. No type 1 panel was
tested on hardware. To check issue 27, compare the marker with the original
Bose boot log if available, then compare the splash, first-boot animation,
static text and dimming on each panel. The settings could affect banding.
The left-edge pattern and its cause remain unverified.
