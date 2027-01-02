# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# snapclient 0.35 with SoundTap's patches and a stand-in for snapserver, for check.sh.
FROM debian:bookworm@sha256:1d04200c2ece1d4d75a2a6f8e11ebce7d86a2ae28b34bb2c9cbb3ee9f4953e75
RUN apt-get update && apt-get install -y --no-install-recommends build-essential cmake patch pkg-config \
    libboost-dev libsoxr-dev libasound2-dev ca-certificates curl python3 && rm -rf /var/lib/apt/lists/*
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
WORKDIR /src
RUN curl -fsSL -o snapcast.tar.gz https://github.com/badaix/snapcast/archive/v0.35.0.tar.gz && \
    echo "cb75a71479bf52910bf5f47ae8120ec41c89459b0d77d7cd560e674e437ef050  snapcast.tar.gz" | sha256sum -c && \
    tar xzf snapcast.tar.gz
COPY patches /src/patches
# SKIP names a patch to leave out, such as 0006 to see the reconnect without it.
ARG SKIP=none
WORKDIR /src/snapcast-0.35.0
RUN for p in /src/patches/*.patch; do \
      case "$p" in *"/$SKIP"-*) echo "skip $p"; continue ;; esac; patch -p1 < "$p"; done && \
    cmake -B build -DBUILD_CLIENT=ON -DBUILD_SERVER=OFF -DBUILD_TESTS=OFF -DBUILD_WITH_SSL=OFF \
      -DBUILD_WITH_FLAC=OFF -DBUILD_WITH_VORBIS=OFF -DBUILD_WITH_OPUS=OFF -DBUILD_WITH_AVAHI=OFF \
      -DBUILD_WITH_EXPAT=OFF -DBUILD_WITH_ALSA=ON -DBUILD_WITH_PULSE=OFF -DBUILD_WITH_PIPEWIRE=OFF \
      -DBUILD_WITH_JACK=OFF -DBUILD_WITH_SDL2=OFF -DBUILD_STATIC_LIBS=OFF && \
    cmake --build build -j4 && cmake --install build
COPY timesync.py /timesync.py
CMD ["python3", "/timesync.py"]
