# ST30 and Series III: stock's own values

Preview. Nothing on this page was seen on a SoundTouch 30 or on a Series III. It compares what
Bose's 27.0.6 packages give the SoundTouch 30 (`mojo`) and the SoundTouch 20 (`spotty`), on the
scm and the sm2 module ([source register](../../os/stock/PROVENANCE.md#reverse-engineering-source-register)).
The device trees differ in the codec script's name and in the [sync-out clock](st30-sync-out.md),
and in nothing else.

| Value | SoundTouch 20, scm and sm2 | SoundTouch 30, scm and sm2 | SoundTap |
| --- | --- | --- | --- |
| `ampstby` `delayEnable` and `delayDisable` (`APConfig`) | 3000 ms | 4000 ms | scm: stock's value (`AmpPowerDelay`). sm2: see below |
| `chimeVolume` (`APConfig`) | 40 | 28 | stock's value |
| `delayCompensation` (`APConfig`) | 0 | 5500 µs | not used, see below |
| `scmmond --usb-sleep` (`Shepherd`) | no | yes | not used, see below |
| Codec script | `spotty_*_normal.cfg` | `mojo_*_normal.cfg` | the speaker's own; the volume registers are at the same place in both |

## Amplifier standby on a Series III

Stock takes the amplifier of a Series III out of standby and back with `ampstby`, with the delays
above, as on the first series. On the SoundTouch 10, whose module this is, stock has no such rule
(`APConfig-rhino.xml` names the mute line alone). SoundTap treats a Series III as a SoundTouch 10
here: the line stays high and only the mute moves. In standby its amplifier is therefore muted but
powered, where Bose's is off.

## Open

- **`delayCompensation`.** APServer logs it in microseconds, next to the calibration gains. Whether
  it is added to or taken from the output latency was not found, so SoundTap does not apply it. In
  a group a SoundTouch 30 can be up to 5.5 ms off the others.
- **`--usb-sleep`.** `scmmond` takes the option and sets a flag. What reads the flag was not found.
- **Amplifier standby on a Series III.** Whether the line works there as on a SoundTouch 20, and what
  the powered amplifier draws in standby.
