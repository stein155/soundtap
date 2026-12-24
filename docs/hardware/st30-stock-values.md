# ST30 and Series III: stock's own values

Untested. Nothing on this page was seen on a SoundTouch 30 or on a Series III. It compares what
Bose's 27.0.6 packages give the SoundTouch 30 (`mojo`) and the SoundTouch 20 (`spotty`), on the
scm and the sm2 module ([source register](../../os/stock/PROVENANCE.md#reverse-engineering-source-register)).
The device trees differ in the codec script's name and in the [sync-out clock](st30-sync-out.md),
and in nothing else.

| Value | SoundTouch 20, scm and sm2 | SoundTouch 30, scm and sm2 | SoundTap |
| --- | --- | --- | --- |
| `ampstby` `delayEnable` and `delayDisable` (`APConfig`) | 3000 ms | 4000 ms | stock's value on both (`AmpPowerDelay`), see below |
| `chimeVolume` (`APConfig`) | 40 | 28 | stock's value |
| `delayCompensation` (`APConfig`) | 0 | 5500 µs | not needed, see below |
| `scmmond --usb-sleep` (`Shepherd`) | no | yes | not needed, see below |
| Codec script | `spotty_*_normal.cfg` | `mojo_*_normal.cfg` | the speaker's own; the volume registers are at the same place in both |

## Amplifier standby on a Series III

Stock takes the amplifier of a Series III out of standby and back with `ampstby` (gpio2_11, Bose's
gpio75), with the delays above, as on the first series. On the SoundTouch 10, whose module this is,
stock has no such rule: `APConfig-rhino.xml` names the mute line alone. There the
codec loader raises the line once and it stays high, muted in standby but powered. On a Series III
init puts the line low before the codec's setup (`series3_amp_start`), the loader leaves it alone,
and soundtapd raises it to play and lowers it after, as on the first series.

## Stock values SoundTap has no use for

- **`delayCompensation`** (also 5500 µs on the SoundTouch 10). APServer hands it, in milliseconds
  and with the two calibration gains, to its own signal-processing element (`0x128a60`) and to
  nothing else. It is not part of the output latency, so it does not move a speaker in a group.
- **`--usb-sleep`.** `scmmond` sets a flag for it (`0x23240`) that nothing in 27.0.6 reads.

## Open on hardware

- That the amplifier of a Series III starts and stops with the line, and what it draws in standby.
