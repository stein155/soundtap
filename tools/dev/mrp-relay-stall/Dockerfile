# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# shairport-sync 5.6 with SoundTap's patches (dummy audio instead of ALSA, tinysvcmdns instead
# of avahi) and a stand-in relay client, for check.sh.
FROM debian:bookworm@sha256:1d04200c2ece1d4d75a2a6f8e11ebce7d86a2ae28b34bb2c9cbb3ee9f4953e75
RUN apt-get update && apt-get install -y --no-install-recommends build-essential autoconf automake \
    libtool pkg-config xxd libpopt-dev libconfig-dev libssl-dev libsoxr-dev libplist-dev libsodium-dev \
    libgcrypt20-dev uuid-dev libavcodec-dev libavformat-dev libavutil-dev libswresample-dev \
    libplist-utils patch ca-certificates curl python3 python3-venv && rm -rf /var/lib/apt/lists/*
RUN python3 -m venv /venv && /venv/bin/pip install --no-cache-dir pyatv==0.18.0 srptools==0.2.0
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
WORKDIR /src
RUN curl -fsSL -o nqptp.tar.gz https://github.com/mikebrady/nqptp/archive/1.2.9.tar.gz && \
    curl -fsSL -o sps.tar.gz https://github.com/mikebrady/shairport-sync/archive/5.6.tar.gz && \
    echo "6aa1d73b8ee760bf19378c319db0d0537a867ff961764b150e19f87d96a02210  nqptp.tar.gz" | sha256sum -c && \
    echo "20271e220e859b8f60a707597187564d3bda7dbf69dd61aa1357ec1656285246  sps.tar.gz" | sha256sum -c && \
    tar xzf nqptp.tar.gz && tar xzf sps.tar.gz
WORKDIR /src/nqptp-1.2.9
RUN autoreconf -fi && ./configure && make -j4 && make install
COPY patches /src/patches
# SKIP names patches to leave out, such as 0009 to see the stall without the fix.
ARG SKIP=none
WORKDIR /src/shairport-sync-5.6
RUN for p in /src/patches/*.patch; do \
      case "$p" in *"/$SKIP"-*) echo "skip $p"; continue ;; esac; patch -p1 < "$p"; done && \
    autoreconf -fi && CFLAGS="-g -O1 -fsanitize=address -fno-omit-frame-pointer" \
      LDFLAGS=-fsanitize=address ./configure --sysconfdir=/etc --with-airplay-2 --with-dummy --with-tinysvcmdns \
      --with-metadata --with-metadata-pipe --with-soxr --with-ssl=openssl --without-convolution \
      --without-dbus-interface --without-libdaemon --without-mpris-interface --without-mqtt-client && \
    make -j4 && make install
COPY shairport-sync.conf /etc/shairport-sync.conf
COPY stall.py /stall.py
ENV ASAN_OPTIONS=detect_leaks=0
CMD ["sh", "-c", "nqptp & sleep 1; shairport-sync -c /etc/shairport-sync.conf -v > /tmp/sps.log 2>&1 & sleep 3; /venv/bin/python /stall.py; r=$?; grep -i 'mediaremote' /tmp/sps.log | tail -3; exit $r"]
