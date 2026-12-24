#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Build the stand-in kernel, inside the Dockerfile one directory up:
#
#   build.sh <this directory> <out>    out/standin.bin, linked where Bose's kernel loads
set -eu
src=$1
out=$2
CROSS=arm-linux-gnueabihf-
mkdir -p "${out}"
"${CROSS}gcc" -mcpu=cortex-a8 -marm -mfloat-abi=soft -mno-unaligned-access -Os -Wall -Wextra -Werror \
	-ffreestanding -fno-pic -no-pie -fno-stack-protector -nostdlib -static -Wl,--build-id=none,-z,noexecstack \
	-Wl,-Ttext=0x80008000 -Wl,-e,_start -o /tmp/standin.elf \
	"${src}/start.S" "${src}/standin.c"
"${CROSS}objcopy" -O binary /tmp/standin.elf "${out}/standin.bin"
