# 0130. A button chord at power-on installs Update.stu from USB, SoundTap's or Bose's, in SoundTap's U-Boot

Status: accepted — 2026-11-20, changed 2026-11-24 (no signature; Bose's file goes back to stock), 2026-12-11 (the runtime chord updates online)

## Context

Stock U-Boot on the ST10 and ST20 samples the keypad at power-on. With VOLUME DOWN + PRESET 4
held it reads `Update.stu` from a FAT USB stick and installs it with the settings kept. That
gesture is the recovery an owner knows, and it goes away when `NAND.U-Boot` becomes SoundTap's
([ADR 0009](0009-mainline-linux-own-bootloaders.md)). The product ships one recovery; every other
route (ROM USB loaders, NAND restore scripts) is development tooling.

At runtime, stock maps VOLUME DOWN + PRESET 1..5 to factory reset, setup mode, Wi-Fi toggle, a
cloud update check and a test screen. SoundTap keeps both meanings of PRESET 4: held at power-on
it is this recovery; held after boot it starts the online update of the Updates page
([ADR 0118](0118-update-button-without-press.md), [ADR 0140](0140-one-soundtap-release.md)), the
newest signed release when there is a newer one (changed 2026-12-11).

The Wireless Link has no preset keys. It has two buttons, Bluetooth and AUX
([`docs/hardware/wla/buttons.md`](../hardware/wla/buttons.md)), and its micro-B is usb0, the
same controller the ST10 turns into a host for the stick. Stock's WLA U-Boot has no USB emergency update.

A running speaker accepts only signed SoundTap updates ([ADR 0048](0048-signed-updates.md)): those
come automatically or from the web UI, which anyone on the network can reach. A stick is different:
someone stands at the speaker and holds its keys while it powers on, as with stock. Project decision
2026-11-24: that is the authorization, and the stick is also the way back to Bose for an owner who
has nothing but the speaker and a stick.

## Decision

SoundTap's U-Boot (`uboot`, shared by every model, the only build with USB storage and FAT) runs the
recovery at `EVT_LAST_STAGE_INIT`:

- **The gesture.** The model comes from the board (`rt_v`, from the chip package in `EFUSE_SMA` on
  the ST20 and the manufacturing partition on the others), never from the environment, which may be torn. On
  the ST10 and ST20 it scans the keypad as stock and soundtapd do and requires exactly
  VOLUME DOWN + PRESET 4. The U-Boot also answers the Wireless Link's gesture, both buttons
  held, and keeps it because the Wireless Link boots the same U-Boot as the ST10. That route is
  not supported: the Wireless Link goes back with `soundtap-recovery`.
  The gesture must hold on two sweeps 50 ms apart.
- **The port.** It rewrites usb0's `dr_mode` to `host` in the live control tree and binds the musb
  host driver by hand; the shared tree, the SPL and every other build keep `peripheral`. On the
  ST20, which routes the micro-B connector through `microbsel`, it tries low first, then high.
- **No signature.** The chord is the authorization; `Update.stu.sig` is not needed. What the stick
  checks is that the file arrived whole: a `BOSE` container whose every header and module CRC
  checks out, read twice to the same SHA-256.
- **A SoundTap package: the rootfs, into the slot that is not booting.** Pass one checks the CRCs
  and hashes the whole file; nothing is erased before that. Pass two writes the slot the way
  `ubiformat` does (bad blocks skipped, empty pages left erased, every block read back, the rest of
  the slot erased), marking failing blocks under [ADR 0128](0128-bad-block-marking.md), and hashes
  the file again from the very buffers it writes. `bootcmd` moves only when both passes agree, with
  the rollback state in the same save ([ADR 0010](0010-ab-slots-boot-confirm-rollback.md)). An
  environment that lacks a recipe `bootcmd` names gets the whole set for the board's model.
- **Bose's own file for this model: back to stock, bootloaders included, on every model.** A
  stock STU is taken when its module chain is one of Bose's known families (the ST10/WLA, ST20,
  ST300 and Preview packages, name for name; only the soundbars' host firmware, which carries
  Bose's build number in its name, is matched with any digits in that place:
  `ginger_1.16.7.4378403.bos` in the ST300's 27.0.1 package, `…5043495.bos` in its 27.0.6 one)
  and the version tag of its root filesystem (`…@sm2/burns`, `…@scm/lisa`) names this board's
  module and one of its stock variants. The ST10 takes both packages with the shared sm2 chain,
  as soundtapd decides for that chain: the one Bose ships it (`…@sm2/rhino`, 27.0.1 and 27.0.6)
  and the one it shares with the Wireless Link (`…@sm2/spotty+mojo+binky`); the Wireless Link
  takes only the shared one. Kernel and rootfs must
  fit their partitions, the kernel must be Bose's and the SPL and U-Boot valid. Only the kernel,
  rootfs, environment and bootloaders are written; the BCO, CC2540, STM32, host-product and
  soundbar-processor firmware in the package are left to Bose's own software. The SoundTouch 300
  starts it with the remote combo its processor passes on at power-on, as Bose's own USB update
  does (with the power off SoundTouch pressed once, then CC alone held while the power comes back); the Lifestyle 650 module has no gesture in SoundTap's U-Boot. Before anything is written the stick checks that SoundTap's U-Boot reads the SPL the ROM booted
  without an ECC error. Then, in order:
  1. Bose's kernel and root filesystem into the slot that is not booting, each read back.
  2. That slot selected with SoundTap's rollback state (`altbootcmd` the old slot, `bootlimit` 4) and
     saved twice; SoundTap's U-Boot boots it through its stock recipe.
  3. The environment moved to the 8 KiB copy Bose's U-Boot reads, only the entries it and the
     way back read, read back.
  4. Bose's boot chain, only the copies that differ from NAND (or read back worn), each read back,
     in the way-back order of [ADR 0009](0009-mainline-linux-own-bootloaders.md) and
     `install/bootloaders.go`: first U-Boot copy, SPL 1, 2, 3, 0, the spare last, so SoundTap's SPL never
     starts Bose's U-Boot and Bose's SPL never starts SoundTap's.
  5. Bose's own recipes in that environment, as `/api/firmware`'s way back writes them, then a
     reset into Bose's chain.

  `/api/firmware`'s way back writes in the same order
  ([ADR 0009](0009-mainline-linux-own-bootloaders.md#the-way-back-to-bose-through-apifirmware)),
  with one save of the selection and without the stick's rollback state: Bose's software confirms
  no boot, so a fallback armed under our U-Boot would return to SoundTap after four starts of
  Bose's.

  A power cut before step 2 boots the old slot; after it, every state boots the new one except a
  cut while step 5 rewrites the environment's one block, which leaves Bose's U-Boot on its
  built-in environment, as on `/api/firmware`. The ST20's BCO is left alone: stock's own software
  rewrites it on its first start.
- **Which slot.** The slot that boots is `altbootcmd`'s once the coming boot passes `bootlimit`,
  `bootcmd`'s otherwise; the stick writes the other one, and points both commands at the booting
  slot (saved) before it erases. A lost environment leaves U-Boot's built-in `bootcmd`, which names
  no slot recipe and tries Pong, then Ping: there the booting slot is Pong if Pong holds what that
  `bootcmd` boots (its UBI, rootfs volume, device tree and kernel loaded with its own steps, the
  uImage magic, header and data CRCs checking out), Ping otherwise, decided only once the package
  checked out. The stick writes the other slot, and before it erases saves the board's recipes
  with both commands on the booting slot, so a cut never leaves the built-in `bootcmd` trying the
  half-written one ([ADR 0010](0010-ab-slots-boot-confirm-rollback.md)). A board whose recipes
  cannot be set writes nothing. Both kinds of package take the slot this way. A final save that
  fails resets the board, so it boots what was saved.
- **The watchdog.** The SPL starts WDT1; the recovery reloads it between 1 MiB chunks, only while
  the module is clocked, so a hang anywhere else still resets the board.
- **The boot always continues.** On success the new slot boots, on failure the old one. Linux gets
  the result as `soundtap.recovery=<rc>` on its command line (a Bose system ignores it): 0
  installed, -19 no stick, -2 no `Update.stu`, -8 a file that is not an STU or not a package for
  this speaker (the lamps say refused), -74 a CRC that does not check out or a stick that read
  back otherwise, -5 a read or NAND error, a readback that differs, or a third failing block, -27
  an environment that would not fit the 8 KiB copy Bose's U-Boot reads, found before anything of
  Bose's package is written. That copy holds only the entries Bose's U-Boot and the way back
  read, one list shared by U-Boot and soundtapd, so entries a speaker's history left behind
  cannot fill it; the debug page's USB stick section says how much of it the environment takes
  and which entries stay out.
- **Feedback (2026-12-13).** An ST20 installed Bose's Update.stu but showed only
  the empty boot bar. After both gesture samples agree, show USB recovery before probing
  the port, then Reading while walking the headers. Checking and Installing each cover
  half a bar, by file offset in the two sequential passes. The bar stops short of full
  until the result replaces it. Show Installed, No USB stick (no readable filesystem),
  Wrong file (missing or refused package) or Update failed for two seconds, including
  before the stock reset. Reuse [the splash](0131-st20-boot-frame.md) and its panel
  generator. Send just the four bar rows between phase changes. Skip SPI if the splash
  never initialized the panel. Keep the SCM clock pad untouched.
- The ST10's existing Wi-Fi lamp goes dark for the gesture and toggles with each chunk.
  It stays dark two seconds for no stick, blinks slowly three times for a missing or
  refused file and quickly ten times for other errors. Success lights it steadily for
  two seconds after a short dark interval. No new LED controller or keypad mux is needed.

Alternatives that lost: a signed package only, Bose's file refused (the decision until
2026-11-24: it left an owner without a browser and a working network no way back to Bose, and a
signature guards against what can be triggered from the network, not against someone holding the
speaker's keys); Bose's kernel and rootfs without its bootloaders (Bose would boot on SoundTap's U-Boot,
half stock, until a later Bose update).

## Consequences

- One recovery on every model with buttons, one code path after the key test. The stick needs a
  micro-B OTG adapter on the ST10 and the ST20. The Wireless Link's stick route has no support
  (dropped 2026-12-01; the code stays in the U-Boot it shares with the ST10): it goes back with `soundtap-recovery` over ROM
  USB.
- Two ways back to Bose: the Updates page (`/api/firmware`, Bose's file and the press) and the
  stick. The stick is the only route that writes bootloaders without soundtapd, so it is the one
  whose order matters most: a failure in the bootloader phase leaves ROM USB below it.
- Anyone who can hold a speaker's keys at power-on can install anything shaped like an STU on it,
  as with stock. The threat model accepts that ([ADR 0113](0113-threat-model.md)).
- On the SoundTouch 300 the stick writes Bose's SPL and U-Boot although no ROM-USB route is known
  there: a failed bootloader write on a bar has no way back. Project decision 2026-11-24, at the
  owner's risk, and unproven until a bar has run it. Its trigger is the remote combo, as for Bose's
  own USB update: that is enough, because a stick still has to be in the bar's USB port, so
  nobody away from the speaker can start it.
- Update 2026-12-14: runs so far. ST20: the SoundTap file and Bose's file both passed
  (2026-12-14, on 0.1.0-alpha.32's U-Boot). ST10: the SoundTap file installed (2026-11-28,
  alpha.7) and Bose's file passed on 2026-12-04 (a development build of alpha.13 with the
  environment allow-list fix) and again on 2026-12-18 from 0.1.0-alpha.35, on the current
  U-Boot. ST300: no run yet; update 2026-12-31: the SoundTap file passed on 1.0.0, started from
  the remote with SoundTouch pressed once at power off and CC alone held while the power came
  back (SoundTouch and CC held together are not the gesture). Bose's file, which writes the
  bar's bootloaders, has no run on a bar.
  Wireless Link: the owner dropped its stick route on 2026-12-01; it recovers over ROM USB, whose
  tool ran on it on 2026-12-03 and 2026-12-04 and, by the owner's decision of 2026-12-02, counts
  for the ST10, ST20 and ST300 as well. This also answers "no ROM-USB route is known" for the bar
  above, to the extent that decision does.
- A refused stick writes nothing. A stick that serves other bytes the second time leaves the spare
  slot written and not selected, as an interrupted `/api/firmware` does; the slot that boots is
  untouched.
- Verifying costs two hashing passes on top of reading the stick twice; the
  watchdog reload per 1 MiB read means only a chunk, never the whole install, has to fit in its
  timeout.
- VOLUME DOWN + PRESET 1 at power-on (USB update plus factory reset) is not implemented; the
  runtime chord covers the reset. One WLA button alone, or both held after boot, does nothing new.
- Do not change the physical keypad mapping U-Boot uses. The remote counts as a recovery trigger
  only on the ST300, and only because it starts the stick at power-on
  ([the contract](../../CONTRIBUTING.md#recovery-invariant)). A change here changes `u-boot.img`, so the next install writes
  `NAND.U-Boot` on every speaker.
- Hardware proof is the USB-stick rows per model in
  [`docs/hardware/hardware-test.md`](../hardware/hardware-test.md#open-hardware-checks). The stick is proven on
  the ST10 and the ST20; on the ST300 the remote combo installed the SoundTap file
  (2026-12-31), and Bose's file has no run yet. The ST20's way back below the
  stick is ROM USB through the busy pad ([`docs/hardware/st20/rom-usb-recovery.md`](../hardware/st20/rom-usb-recovery.md)).

## Code

- `os/bootloader/uboot/uboot-2026.07-usb-recovery.patch`: the gesture, the host switch, the two
  passes, the SoundTap and the Bose install, the save and `soundtap.recovery`.
- `app/internal/hw/keypad.go`: the keypad scan the U-Boot one follows.
- `app/cmd/soundtapd/buttons.go:recoveryChords` and `wiring.go:updateChord`: the runtime chord.
- `os/tests/boot/test_uboot_usb_recovery.py`: the copied numbers match their sources, a stick that
  does not check out selects nothing, the slot written is never the one the coming boot runs (a
  saved environment's or the built-in `bootcmd`'s, every power cut walked), and the Bose install
  writes in its order.
