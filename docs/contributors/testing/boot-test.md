# Boot test of the untested boards

The ordinary package installs on boards nobody has run SoundTap on: the ones marked `untested` in
[`os/models.json`](../../../os/models.json)
([ADR 0146](../../decisions/0146-untested-models-in-the-ordinary-package.md)). Their first owner depends on two
things the [install gate](install-gate.md) cannot see: that U-Boot starts what was installed, and
that it goes back to Bose's software by itself when nobody confirms it. This test runs both for each
of those boards, in every Build, on the package that Build made (the `boot-test` job of
[`build.yml`](../../../.github/workflows/build.yml)). A failure fails the Build, and a release takes
only a Build that is green ([RELEASING.md](../../../RELEASING.md)).

```sh
tools/ci/run-build.sh boot     # install the package in dist/ on the simulated boards, then boot them
os/tests/boot/slot-boot-test.sh dist/SoundTap-0.3.1.stu output/boot-nand                          # boot them again
os/tests/boot/slot-boot-test.sh dist/SoundTap-0.3.1.stu output/boot-nand --must-fail old-recipe   # test the test
```

## What it does

The install gate's own script installs the package on the simulated chips of each untested board:
into one slot on a clean chip, and into the other on a worn one after an install that a power cut
stopped. It checks everything it checks for a model, and keeps those chips in `output/boot-nand`.
[`slot-boot-test.sh`](../../../os/tests/boot/slot-boot-test.sh) starts each one in
QEMU, on a machine with the AM335x's GPMC, ECC, I2C, ADC and RTC registers
([`os/tests/boot/qemu/`](../../../os/tests/boot/qemu/machine/am335x.c)), with the U-Boot that is on the
chip. The boards come from the table: a board that gets the mark is tested with no edit here, and one
without a chip for both slots is a failure, not a skip.

| Case | What happens | What must follow |
| --- | --- | --- |
| `unconfirmed` | The speaker is switched on again and again, and each start ends in a power cut before anyone confirms it. | Four times the installed SoundTap kernel starts, the first time followed until Linux logs this board's device tree and `variant=`. The fifth and the sixth time the other slot's kernel starts. |
| `sent-back` | The environment as the install left it, plus `bootcount=4`, which is how soundtapd ends a trial. | One start, and it is the other slot's. |
| `dead-kernel` | The installed kernel is damaged, in `/boot` and in its kernel partition. | U-Boot resets itself four times, warm, and then starts the other slot's kernel. |

"The other slot's kernel starts" means that it got the device tree under Bose's name for the board
(`<stock_name>_<module>.dtb`), and `variant=` with Bose's name and `ubi.mtd=` of its own slot on its
command line. Until 2026-12-24 the recipe asked for our name alone, found nothing in a slot with
Bose's software and never came back.

Before that, the test runs the package's own installer (module 0) with `--print-env` under QEMU's ARM
user mode, as it runs on Bose's software: its boot entries must equal the ones soundtapd wrote in the
gate. If they differ that is a failure, and the installer's are the ones the test then boots.

`--must-fail old-recipe` puts the recipe of before 2026-12-24 back on every chip, `--must-fail kernel`
damages the kernel. Both exit 0 only when the test finds the fault on every chip. The Build runs the
first after the test itself, so a test that passes everything does not go unnoticed.

## What is not the speaker's own

- **The other slot.** No file of Bose's is in this repository or in CI
  ([ADR 0049](../../decisions/0049-no-stock-bytes.md)), so the slot that ran before gets a
  stand-in, made during the test: a UBIFS with one file, a device tree under Bose's name, and in the
  kernel partition a uImage of a few hundred bytes
  ([`standin.c`](../../../os/tests/boot/qemu/standin/standin.c)) that prints the tree and the command
  line it was given. That Bose's own kernel runs with them is not shown.
- **The product name** (SM2 boards) is written into the manufacturing partition, which the gate fills
  with random data. An SCM board has a resistor instead, which the machine's ADC gives the middle of
  the board's range for.
- **The spare area.** The gate's flash simulator writes Linux's software ECC; the speaker's controller
  writes BCH8. The gate exports the data alone, and the test computes the BCH8 code of every page over
  it. The bad blocks stay where the gate had them.
- **SPL and the mask ROM.** QEMU starts U-Boot itself, from the chip's copy of it. Whether the ROM
  takes the SPL is [layer 3](install-gate.md#layer-3-hardware-in-the-loop-by-hand).
- **After the first lines of Linux** nothing is judged. The machine is no speaker: it has no Wi-Fi and no
  amplifier, and its USB port is not exercised, so a pass says nothing about them. A board stays `untested` until someone runs
  the [hardware test](../../hardware/hardware-test.md) on it.

SoundTap's kernel has no serial console, so the test reads Linux's log out of the machine's memory.

## Time

The job runs beside the install gate and the CVE check, which it must not outlast by much. No wait has
a fixed length: a start ends at the line that proves it, or at once when U-Boot starts again without
having started a kernel. QEMU counts instructions for time (`-icount`), so U-Boot's own waits take none,
and maps the chip's file into memory. The boards' chips are booted side by side, one per processor.

QEMU is compiled once and kept in the Actions cache as a `docker save` tarball of about 50 MB
(`SLOT_BOOT_IMAGE_CACHE`), under the hash of everything in `os/tests/boot/qemu/`: the machine, the
patch, the version with its checksum, and the Dockerfile with its base image. A Build on `main` saves
it, so every later Build of `main` finds it. Only a change there compiles QEMU again.

Measured on 2026-12-24 on an Apple silicon Mac with other work running: the six chips with their
three cases each take 59 s in a container held to four processors, and compiling QEMU takes just
under five minutes. The installs before it take 10 to 12 minutes there, without KVM; with KVM they
take what the [install gate](install-gate.md) says.
