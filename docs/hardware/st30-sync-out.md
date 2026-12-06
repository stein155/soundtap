# ST30 sync-out clock

Preview. Nothing on this page was seen on a SoundTouch 30. It comes from the stock packages
([source register](../../os/stock/PROVENANCE.md#reverse-engineering-source-register)).

## What stock does

Bose's kernel has a small driver, `sync_out.ko`, that runs DM timer 7 as a clock on one pad.
It reads three values from the `/sync_out` node of the device tree and programs the timer
once, at boot. Nothing in Bose's software changes it afterwards.

| Tree | run | divider | match |
| --- | --- | --- | --- |
| `mojo_scm`, `mojo_sm2` (SoundTouch 30) | 1 | 8 | 5 |
| `spotty_scm`, `spotty_sm2` (SoundTouch 20) | 0 | 21 | 11 |
| `rhino_sm2` (SoundTouch 10) | 0 | 0 | 0 |

From the driver's disassembly: clock source 0, which is the system clock; load register
minus the divider; match register NOT the match value; the output toggles on overflow and on
match. With run 0 the timer is set up and left stopped. So only a SoundTouch 30 puts out a
clock: the system clock divided by 8, which is 3 MHz with the 24 MHz crystal of the boards
SoundTap has run on.

The pad is muxed to timer 7 in every one of those trees, also where the timer stands still:
`xdma_event_intr1` in mode 4 on the sm2 module (pad 0x1b4), `uart0_ctsn` in mode 5 on the scm
module (pad 0x168).

## What SoundTap does

- **SoundTouch 30 Series III (`mojo3`).** The Series III tree gives timer 7 and its pad to the
  kernel's PWM driver, with the system clock as its source and the same toggle mode as stock.
  The timer stays stopped, as on a stock SoundTouch 20 Series III. On `mojo3`, and on no other
  variant, init sets a period of 333 ns and a duty cycle of 125 ns and turns it on: at 24 MHz
  that is 8 ticks and 3 ticks, which gives the load and match registers stock writes. Init
  logs what it set; if the PWM is missing or refuses, it logs an error and the boot goes on.
- **SoundTouch 30, first and second series (`mojo`).** No clock. This board boots the
  SoundTouch 20's tree, which does not mux the pad, and the pad cannot be muxed from outside
  the kernel: the AM335x takes writes to its pad registers only in privileged mode. Giving
  the pad to the kernel means a change to the tree a tested SoundTouch 20 boots, which has
  not been decided.

  A `mojo` whose variant resistor could not be read is taken for a `spotty` by U-Boot, so
  nothing keyed on `mojo` would run on it either.

## Open on hardware

- What the clock feeds. Nothing in the stock software says.
- Which part of the cycle is high. The driver's toggle mode gives one part of 2 or 3 ticks
  and one of the rest of the 8; the code does not say which is the high one.
- Whether a SoundTouch 30 plays cleanly, or at all, without the clock, and whether SoundTap's
  clock on `mojo3` is the one the board expects. Nobody has run any of this on a SoundTouch 30.
