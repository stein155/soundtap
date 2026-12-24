# ST30 sync-out clock

Untested. Nothing on this page was seen on a SoundTouch 30. It comes from the stock packages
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

Both trees an ST30 can boot give timer 7 and its pad to the kernel's PWM driver, with the
system clock as its source and the same toggle mode as stock. Nothing in either tree uses
that PWM, so the timer stays stopped, as it does on a stock SoundTouch 20. On the variants
`mojo` and `mojo3`, and on no other, init sets a period of 333 ns and a duty cycle of 125 ns
and turns it on: at 24 MHz that is 8 ticks and 3 ticks, which gives the load and match
registers stock writes. Init logs what it set; if the PWM is missing or refuses, it logs an
error and the boot goes on.

- **SoundTouch 30 Series III (`mojo3`).** The Series III tree, pad `xdma_event_intr1`.
- **SoundTouch 30, first and second series (`mojo`).** The SoundTouch 20's tree, pad
  `uart0_ctsn`. A `mojo` whose variant resistor could not be read is taken for a `spotty` by
  U-Boot, so it gets no clock.

### What this changes on a SoundTouch 20

The SoundTouch 20 boots the same tree as the first ST30, so one pad changes on it:
`uart0_ctsn` (pad 0x168) was not muxed by SoundTap at all, and is now the output of timer 7,
which stands still. That is what Bose's own software does on a SoundTouch 20. Nothing in
SoundTap used the pad before, and the keypad strobe is on another pad (`xdma_event_intr1`,
as a GPIO), which is untouched. The Portable (`taigan`, `am335x-soundtap-portable`) and the scm
adapter (`lisa`, `am335x-soundtap-lisa-scm`) boot trees built on the SoundTouch 20's and get
the same pad and the same stopped timer, as Bose has it on them too (run 0 in `taigan_scm`
and `lisa_scm`).

## Open on hardware

- What the clock feeds. Nothing in the stock software says.
- Which part of the cycle is high. The driver's toggle mode gives one part of 2 or 3 ticks
  and one of the rest of the 8; the code does not say which is the high one.
- Whether a SoundTouch 30 plays cleanly, or at all, without the clock, and whether SoundTap's
  clock is the one the board expects. Nobody has run any of this on a SoundTouch 30.
- On a SoundTouch 20: that the pad as a stopped timer output changes nothing. It is stock's
  state, and it has to be seen once on a SoundTouch 20 running SoundTap.
