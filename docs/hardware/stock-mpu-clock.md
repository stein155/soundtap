# Stock MPU clock and reboot

What Bose's own firmware does with the processor clock and on a reboot, read from the stock NAND
backups of the four bench speakers (Wireless Link `binky`, ST10 `rhino`, ST20 `spotty`, ST300
`ginger`). SoundTap's SPL follows it: the MPU runs at 600 MHz on every model
(`os/bootloader/uboot/wla-am335x-bringup.patch`, `s_init`).

## The same code on every model

- The stock SPL (`U-Boot SPL 2014.07-05722-g93f9891`, 0x7428 bytes after the 0x208-byte header in
  `mtd0`) is byte-identical on all four. The `mtd0` copies differ only in the 0x00 or 0xff padding
  after the image.
- The stock kernel (`mtd6`, uImage `Linux-3.14.43+`, 3188328 bytes) is identical on all four. So is
  the root filesystem's layout: it carries every product's device tree (`/boot/<variant>_<module>.dtb`),
  and U-Boot's `nand_boot` picks one by `variant` and `module_type`.
- All four chips are AM335x ES2.1 (`AM335X ES2.1 (neon)` in their kernel logs).

## Boot: the SPL

Addresses are in the SPL as loaded at `0x402f0400`.

- `setup_dplls` (`0x402f0b08`) locks the MPU first to `dpll_mpu_opp100`, `{550, 23, 1}` at
  `0x402f55d8` (returned by `0x402f07d8`). No voltage is set.
- `spl_board_init` (`0x402f06a8`, called from `board_init_r` at `0x402f1850`) then reads the package
  type from `EFUSE_SMA` (`0x44e107fc` bits 17:16, `0x402f12d8`):
  - **ZCE** (2): the MPU DPLL (`0x44e00488`/`420`/`42c`/`4a8`) is relocked to `{600, 23, 1}`
    (`0x402f577c`). No PMIC access.
  - **otherwise**: on I2C2 (`0x4819c000`, picked at `0x402f25e4`; ZCE would use I2C1) the TPS65910 at
    `0x2d` gets `DEVCTRL |= SR_CTL_I2C_SEL`, VDD1 `0x38` (1.325 V) and VDD2 `0x2e` (1.1375 V), then
    the MPU is relocked to `{720, 23, 1}` (`0x402f5750`). If a voltage write fails it stays at 550.
- The stock device trees match: the sm2 module (`binky_sm2`, `rhino_sm2`, `ginger_sm2`) has an
  `onsemi,ncp6922` on I2C1 at `0x18` whose `dcdc1` is the `cpu0-supply`; the scm module
  (`spotty_scm`) has a `ti,tps65910` on I2C2 at `0x2d` whose `vdd1` (`vdd_mpu`) is. So the Wireless
  Link, ST10 and ST300 boot at 600 MHz on the rail the board comes up with, and the ST20 at 720 MHz
  and 1.325 V.

## Run time: the kernel

- Its configuration (`IKCFG`) has `CPU_FREQ`, `CPU_FREQ_DEFAULT_GOV_ONDEMAND`, `PM_OPP`,
  `REGULATOR_NCP6922` and `REGULATOR_TPS65910`, with `cpufreq-cpu0`.
- Its OPP tables: ES1.0 275/500/600/720 MHz at 1.10/1.10/1.20/1.26 V; ES2.x 300/600/720/800/1000 MHz
  at 0.95/1.10/1.20/1.26/1.325 V. On ES2.1 its OPP init reads `EFUSE_SMA` and enables 300, 600, 720,
  800 and 1000 MHz by bits 4 to 9, so a 600 MHz part tops out at OPP100, 600 MHz at 1.10 V.
- `/etc/init.d/shelby_local`, the same on every model: `if has-bco` (module `scm`, the ST20) it
  sets `scaling_max_freq` to 600000 and the `performance` governor ("Temp workaround for ABL needing
  more CPU time"). The other models keep `ondemand`, which moves VDD_MPU through the NCP6922.

So every model runs at most 600 MHz in stock. 500 MHz is the ES1.0 OPP100 and is never used on these
chips.

## Reboot

The stock kernel's restart (`0xc00282a0` in the decompressed image, linked at `0xc0008000`) sets
`RST_GLOBAL_WARM_SW` in `PRM_RSTCTRL` and reads it back. It has no cold path and does nothing to the
clock or the PMIC first; the SPL then runs the sequence above again.
