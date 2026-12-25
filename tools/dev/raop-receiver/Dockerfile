# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
#
# An unpatched shairport-sync 5.6 built without AirPlay 2 (classic RAOP only), writing what
# it plays to stdout, and the raop package's test binary, for check.sh.
FROM debian:bookworm@sha256:1d04200c2ece1d4d75a2a6f8e11ebce7d86a2ae28b34bb2c9cbb3ee9f4953e75
RUN apt-get update && apt-get install -y --no-install-recommends build-essential autoconf automake \
    libtool pkg-config libpopt-dev libconfig-dev libssl-dev libavcodec-dev libavformat-dev \
    libavutil-dev libswresample-dev ca-certificates curl && rm -rf /var/lib/apt/lists/*
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
WORKDIR /src
RUN curl -fsSL -o sps.tar.gz https://github.com/mikebrady/shairport-sync/archive/5.6.tar.gz && \
    echo "20271e220e859b8f60a707597187564d3bda7dbf69dd61aa1357ec1656285246  sps.tar.gz" | sha256sum -c && \
    tar xzf sps.tar.gz
WORKDIR /src/shairport-sync-5.6
RUN autoreconf -fi && ./configure --sysconfdir=/etc --with-stdout --with-tinysvcmdns --with-ssl=openssl \
      --without-convolution --without-dbus-interface --without-libdaemon --without-mpris-interface \
      --without-mqtt-client && \
    make -j4 && make install
COPY shairport-sync.conf /etc/shairport-sync.conf
COPY run.sh /run.sh
COPY raop.test /raop.test
CMD ["/run.sh"]
