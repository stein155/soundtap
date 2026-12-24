#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Build QEMU with the am335x machine, inside the Dockerfile beside this script:
#
#   build-qemu.sh <this directory> <out>    out/qemu-system-arm, out/qemu-arm
set -eu
src=$1
out=$2
VERSION=8.2.0
SHA256=bf00d2fa12010df8b0ade93371def58e632cb32a6bfdc5f5a0ff8e6a1fb1bf32
work=$(mktemp -d)
cd "${work}"
curl -fsSL --retry 5 --retry-all-errors --connect-timeout 30 --max-time 900 \
	-o qemu.tar.xz "https://download.qemu.org/qemu-${VERSION}.tar.xz"
echo "${SHA256}  qemu.tar.xz" | sha256sum -c -
tar -xf qemu.tar.xz
cd "qemu-${VERSION}"
for p in "${src}"/patches/*.patch; do patch -p1 <"${p}"; done
cp "${src}/machine/am335x.c" hw/arm/am335x.c
echo "arm_ss.add(when: 'CONFIG_AM335X', if_true: files('am335x.c'))" >>hw/arm/meson.build
cat >>hw/arm/Kconfig <<'KCONFIG'

config AM335X
    bool
    default y
    depends on TCG && ARM
    select SERIAL
    select UNIMP
    select NAND
    select USB_MUSB
KCONFIG
echo CONFIG_AM335X=y >>configs/devices/arm-softmmu/default.mak
mkdir build
cd build
# --without-default-devices and no feature that is not asked for: a few minutes instead of
# half an hour, and nothing here opens a window, a sound card or a network.
../configure --target-list=arm-softmmu,arm-linux-user --without-default-features \
	--without-default-devices --enable-tcg --enable-system --enable-linux-user --enable-pixman \
	--disable-docs --disable-werror --disable-debug-info --disable-qom-cast-debug
ninja qemu-system-arm qemu-arm
mkdir -p "${out}"
strip -o "${out}/qemu-system-arm" qemu-system-arm
strip -o "${out}/qemu-arm" qemu-arm
"${out}/qemu-system-arm" -M help | grep '^am335x '
cp ../COPYING "${out}/COPYING.qemu"
rm -rf "${work}"
