# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# What the boot test runs in (os/tests/boot/slot-boot-test.sh): QEMU with the am335x machine of
# machine/am335x.c, its ARM user mode for the package's installer, the stand-in kernel for the
# other slot, and the UBI tools that make that slot. Test tooling: nothing of it ships.

FROM debian:bookworm-slim@sha256:7b140f374b289a7c2befc338f42ebe6441b7ea838a042bbd5acbfca6ec875818 AS build
RUN apt-get -qq update && apt-get -qq install -y --no-install-recommends \
    build-essential gcc-arm-linux-gnueabihf ninja-build pkg-config python3 python3-venv \
    libglib2.0-dev libpixman-1-dev curl ca-certificates xz-utils && \
    rm -rf /var/lib/apt/lists/*
COPY build-qemu.sh /src/
COPY machine /src/machine
COPY patches /src/patches
RUN sh /src/build-qemu.sh /src /out
COPY standin /src/standin
RUN sh /src/standin/build.sh /src/standin /out

FROM debian:bookworm-slim@sha256:7b140f374b289a7c2befc338f42ebe6441b7ea838a042bbd5acbfca6ec875818
RUN apt-get -qq update && apt-get -qq install -y --no-install-recommends \
    python3 mtd-utils device-tree-compiler libglib2.0-0 libpixman-1-0 && \
    rm -rf /var/lib/apt/lists/*
COPY --from=build /out /opt/soundtap-boot
