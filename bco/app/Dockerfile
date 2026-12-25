# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

FROM debian:bookworm-slim@sha256:7b140f374b289a7c2befc338f42ebe6441b7ea838a042bbd5acbfca6ec875818
RUN apt-get -qq update && apt-get -qq install -y --no-install-recommends \
    gcc-arm-none-eabi binutils-arm-none-eabi libnewlib-arm-none-eabi python3 python3-pip libglib2.0-0 libpixman-1-0 libfdt1 \
    && pip3 install --quiet --break-system-packages unicorn==2.1.4 \
    && apt-get clean
WORKDIR /repo
