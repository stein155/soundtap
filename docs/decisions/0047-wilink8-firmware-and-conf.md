# 0047. WiLink8 firmware from linux-firmware, board configuration from wlconf

Status: accepted — 2026-10-21; the driver loads as modules after the region's file is linked, 2026-11-28

## Context

Every model's image needs the WiLink8 (WL1835MOD) radio firmware, the Bluetooth init script and the
radio's board configuration `wl18xx-conf.bin`. None of them is code SoundTap compiles, and a file lifted
from a Bose image may not ship ([ADR 0049](0049-no-stock-bytes.md)). A binary nobody here compiles
comes from upstream with its source recorded.

The board configuration is not code either: it is the module's board values (front-end types,
antennas, trace loss, interrupt coalescing) and the per-region TX power limits, in the binary layout
TI's `wlconf` reads and writes. Decoded with `wlconf -i <bin> -g` and compared with TI's
`wl18xx-conf-default.bin` from 18xx-ti-utils R8.8, the values the speakers run differ from TI's
default in 17 elements shared by all regions and 4 power-limit elements per region; KR and US are
identical.

## Decision

### Radio firmware and Bluetooth init script from upstream

`BR2_PACKAGE_LINUX_FIRMWARE_TI_WL18XX` supplies `wl18xx-fw-4.bin`. Post-build removes the older
revisions and the WiLink6/7 files that package brings, and fails unless `wl18xx-fw-4.bin` has the
upstream digest. The Bluetooth init script `TIInit_11.8.32.bts`, which linux-firmware does not
carry, comes from TI's own repository and is committed under `os/upstream/ti-connectivity/` with
its provenance.

### Board configuration regenerated from text

`os/package/soundtap-wl18xx-conf` commits the differences from TI's default as text: `board.conf`
(the 17 board elements, commented) and `DF.conf`, `JP.conf`, `KR.conf`, `US.conf` (the 4 region
elements). The build compiles `wlconf` from 18xx-ti-utils R8.8 for the host only (Buildroot's own
download of it, whose package stays disabled because it would put `calibrator` on the target),
applies each text file over TI's default with `wlconf -C`, and checks the output against pinned
digests: byte-identical to what the speakers ran, so the power limits stay exactly as they are. One
patch fixes `wlconf`'s exit status (an uninitialised return value after a successful write). The
package installs the four files and links `wl18xx-conf.bin` to DF.

### The driver loads after the region's file is linked

`wl18xx` reads `wl18xx-conf.bin` once, when it probes; a file that is not there leaves TI's
defaults compiled into the driver (`falling back to default config`), not the speaker's board
values. Built in, the driver probed before the root filesystem was mounted, so every boot ran TI's
defaults (`Direct firmware load for ti-connectivity/wl18xx-conf.bin failed with error -2`, seen on
a WLA, 2026-11-28), and the region link soundtapd made later was never read.

`wlcore`, `wlcore_sdio` and `wl18xx` are therefore modules (`mac80211` and `cfg80211` stay built
in). On a mainline boot with the WiLink's SDIO function (TI `0x0097:0x4076`: ST10, WLA, ST300), the
init script's `load_wifi_driver` runs `soundtap-root wifi-board`, which reads the speaker's region
(Manufacturing-Data, then `region_code` in the U-Boot environment, the same reading the Wi-Fi
manager does) and links `/run/soundtap-root/firmware/ti-connectivity/wl18xx-conf.bin` to the
image's file for it; the region is a decision, so Go makes it
([ADR 0115](0115-shell-only-for-boot.md)). The script then points the firmware loader there
(`firmware_class.path`) and loads `wl18xx` and `wlcore_sdio`, before it closes module loading
([ADR 0132](0132-modules-locked-after-boot.md)). The directory is root's, so soundtapd cannot put a
firmware file of its own in front of the image's. A region that does not read is DF, the image's
default link.

### No NVS file

The driver also asks for `ti-connectivity/wl1271-nvs.bin` at every probe, for every WiLink family.
The WL18xx never uploads one (only `wl12xx` calls `wlcore_boot_upload_nvs`), and takes its MAC
addresses from the chip's fuses. An NVS file would only change that: `wlcore` reads a MAC out of
any NVS of 12 bytes or more, and linux-firmware's generic `wl127x-nvs.bin` carries the placeholder
`deadbeef` one, for which the driver itself says the file "can be removed". So none ships, and the
one failed load of `wl1271-nvs.bin` in `dmesg` is expected; quieting it would take a kernel patch
for a log line.

Alternatives that lost:

- **TI's generic `official_inis/WL1835MOD_INI_C2PC.ini` with `wlconf -I`**: documented, but not the
  speakers' values; changing radio power limits and front-end settings would need its own hardware
  and regulatory check.
- **Committing the full 428-line decode**: complete, but it hides the 21 values that matter among
  TI defaults.

## Consequences

- The radio firmware has upstream provenance and a redistributable licence; the radio runs TI's
  upstream revision rather than the one in Bose's image.
- Changing a power limit or a board value is a reviewed one-line text change.
- The generated files match the bytes the speakers ran under Bose by design. `os/upstream/MANIFEST.json`
  records them as generated, with their digests, and the provenance check fails if one drifts.
- The build needs the host compiler for one small C tool.
- The WiLink driver is about as much kernel size freed as it is module files in the root
  filesystem. A speaker whose init script does not get to `load_wifi_driver` has no `wlan0`; the
  boot count then rolls the slot back ([ADR 0010](0010-ab-slots-boot-confirm-rollback.md)), as for a
  soundtapd that never starts.
- The region is read twice, by `soundtap-root wifi-board` at boot for the board configuration and
  by the Wi-Fi manager for the country, from the same code (`app/internal/wifi/regulatory.go`).
- No codec script is shipped or regenerated: the speaker keeps its own tuning
  ([ADR 0012](0012-single-dac-writer.md)).

## Code

- `os/configs/soundtap_defconfig`: `BR2_PACKAGE_LINUX_FIRMWARE_TI_WL18XX` and `BR2_PACKAGE_SOUNDTAP_WL18XX_CONF`.
- `os/board/image/linux.fragment`: `CONFIG_WLCORE`, `CONFIG_WLCORE_SDIO` and `CONFIG_WL18XX` as modules;
  `os/board/rootfs/post-build.sh` keeps them.
- `os/overlay/opt/soundtap/init/network.sh`: `load_wifi_driver`, before `lock_modules`.
- `app/cmd/soundtap-root`: `wifi-board`; `app/internal/wifi/regulatory.go`: `BoardConfig`.
- `os/board/image/post-build.sh`: removes the other firmware files and checks the `wl18xx-fw-4.bin` digest.
- `os/package/soundtap-wl18xx-conf/soundtap-wl18xx-conf.mk`, `os/package/soundtap-wl18xx-conf/board.conf`,
  `os/package/soundtap-wl18xx-conf/wl18xx-conf.sha256`: the board configuration, its build and its digests.
- `os/upstream/ti-connectivity/`, `os/upstream/MANIFEST.json`: the Bluetooth init script and the recorded provenance.
- `os/support/check_provenance.py`: fails a blob without recorded provenance or with a drifted digest.
