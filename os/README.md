# SoundTap Core

Everything that boots: SPL and U-Boot, Linux 6.12, drivers and the root filesystem, for every
supported speaker in one image. This directory is a Buildroot external tree
(`BR2_EXTERNAL=os`); the Buildroot source is the `buildroot/` submodule at the repository root.

```sh
make os         # build it in Docker: output/os/images
make stu        # package it as the universal STU, with the install dry runs
```

`VERSION` is the SoundTap Core version (ADR 0035). The app the image carries comes from `../app`.

| Directory | What |
| --- | --- |
| `configs/soundtap_defconfig` | the one profile (ADR 0011) |
| `board/image` | the kernel fragment, every model's kernel and device tree in `/boot`, image checks |
| `board/rootfs` | busybox fragment, device table, kernel patches, UBI layout, kept modules |
| `board/common` | device trees and global patches |
| `package` | SoundTap's Buildroot packages: soundtapd, web UI, audio, bootloaders, firmware blobs |
| `overlay` | the root filesystem overlay: init script, Wi-Fi, Bluetooth, ALSA |
| `bootloader` | U-Boot 2026.07 patches, the WLA device tree, the reference builds and the ROM-USB loader |
| `drivers` | codec loaders and the McASP machine driver source |
| `installer` | the STU packager, the installer module that runs on the speaker, and their checks |
| `upstream` | upstream firmware blobs, with provenance |
| `stock` | reverse-engineering provenance: the register of analysed stock sources; original stock inputs stay outside git |
| `container` | the pinned builder image |

## Boot

U-Boot starts the model's kernel from the selected slot (`/boot/uImage-<variant>`), then
BusyBox runs `/etc/inittab` and `/etc/init.d/soundtap`. The init script mounts the persistent
partition at `/mnt/nv` (a tmpfs in degraded mode if it cannot), brings up codec, amplifier and
Wi-Fi or the setup AP, and starts the required system services and soundtapd. Bluetooth keeps
its own bounded boot-script lifecycle. What runs after that, supervision and audio included, is
in the [technical design](../docs/contributors/design.md#2-system-layers).

## Gates

What CI runs on this tree is in [CONTRIBUTING.md](../CONTRIBUTING.md#checks-before-you-open-a-pull-request)
and the [test map](../docs/contributors/testing/README.md). QEMU cannot prove module probing,
radio, audio, keys, LEDs or A/B activation: those are the hardware checks in [`docs/hardware/hardware-test.md`](../docs/hardware/hardware-test.md).
