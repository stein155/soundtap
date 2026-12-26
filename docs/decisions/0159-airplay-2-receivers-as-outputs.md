# 0159. AirPlay 2 receivers play along through AirPlay 2, paired for the session and timed by NTP or the leader's PTP clock

Status: proposed — 2026-12-25; NTP timing first since 2026-12-26

## Context

[ADR 0152](0152-outputs-of-another-kind.md) sends classic AirPlay (RAOP) to AirPlay speakers of
other makers. Some receivers announce classic AirPlay and take a classic session without an
error, yet stay silent: they play only what comes by AirPlay 2. That means a pair-setup first,
an encrypted control connection, realtime audio sealed per packet, and timing by NTP or by a
PTP clock (IEEE 1588) that the sender is master of. Such a receiver says so in the features word (`ft`)
of its `_raop._tcp` TXT record.

The speaker runs its own AirPlay 2 receiver with nqptp, the PTP clock daemon, which holds UDP
ports 319 and 320. A receiver's clock daemon takes PTP only from the sender's address and only
when a message comes from the port it goes to, 319 or 320.

## Decision

- **Per receiver, from its features.** A receiver whose features word has transient pairing
  (bit 48) and PTP (bit 41) gets the AirPlay 2 sender; every other one plays classic AirPlay as
  before (`internal/outputs`). A later search that finds the word changed updates the output.
  Receivers that want a password or a code stay refused, as in ADR 0152.
- **NTP timing first, PTP where it is refused.** The first `SETUP` asks for NTP timing and gives
  the timing port the classic sender answers on; the sync packets are then the classic ones
  (type `0xd4`) with NTP times, as the open senders send them. A receiver that refuses that
  setup, as shairport-sync does with 501, is asked again for PTP on the same connection.
  On 2026-12-26 an AirPlay 2-only receiver of another maker played only a hiss with this
  speaker as its PTP master, and the music with NTP from an open sender.
- **Under NTP as the open senders do it.** A receiver timed by NTP is given each frame 1.5 s
  (66150 frames) before it sounds, and the sync packets name the frame that far back. The
  output asks the hub for that lead, so it is held that much less; when the leader sounds a
  block sooner than 1.5 s after the Mixer, the receiver plays late by the rest. After `RECORD`
  and a first `POST /feedback`, a `FLUSH` with `Range: npt=0-` and `RTP-Info` names the first
  packet. On 2026-12-26 the
  same receiver played nothing at all from this speaker under NTP with 0.75 s declared, 0.98 s
  sent ahead and no `FLUSH`. Under PTP, and in classic AirPlay, the latency stays ADR 0152's.
- **Transient pair-setup.** `POST /pair-setup` with TLV8 records, SRP-6a over the 3072-bit
  group of RFC 5054 with SHA-512, user `Pair-Setup` and the fixed code `3939`. The server's
  proof is checked. The SRP session key gives, by HKDF-SHA512 (`Control-Salt`), the keys of the
  control connection, whose frames from then on are a 2-byte length (at most 1024) and
  ChaCha20-Poly1305 (RFC 8439) with the length as additional data and a counting nonce.
- **The session.** `SETUP` with a binary property list asks for the timing: NTP with the timing
  port, or PTP with this speaker's address as the timing peer. Every AirPlay 2 session carries
  the open senders' `User-Agent`: `AirPlay/550.10`, and `AirPlay/320.20` on pair-setup. Under
  NTP it goes as they have it: their sender fields (OS, source version, no relay, no statistics)
  with this speaker's own name and model, and no `groupUUID`; the PTP retry has the group and
  not those fields, as before. The event connection it offers is opened and read, and what it
  brings is counted. A second `SETUP` asks for one realtime stream (type 96): ALAC 44100 Hz
  16-bit stereo, 352 frames a packet, a random 32-byte key, named by the session id of the URL.
  Under NTP, in the open senders' order, the volume, a first sync, `progress` and an empty
  `mlit` item follow before `RECORD`, then a first `POST /feedback` and the `FLUSH`. The first
  packet's timestamp is 66150, so the frame named as sounding first is 0, and a receiver that
  names no session is sent `Session: 0` where they send it (metadata, `FLUSH`, `TEARDOWN`). The
  device id is a random local unicast address. Then the volume as `SET_PARAMETER` and `POST
  /feedback` every 2 s as the keep-alive. The answers to the `SETUP`s and `RECORD`, the
  receiver's first time question and, at the end, the count of its time questions, resend asks
  and event bytes are logged. The rest is ADR 0152's: the ring, the lead, the release when idle,
  the states of the row.
- **Audio.** Each RTP packet is sealed with ChaCha20-Poly1305 under the stream key, with the
  RTP timestamp and SSRC as additional data and the last 8 bytes of the nonce at the end. Lost
  packets are sent again as the sealed packet behind a type `0xd6` header. Under PTP the sync
  packet (type `0xd7`, every second) ties a frame to PTP time and names the clock. It is a
  quarter second ahead, because the receiver anchors that frame 11025 frames earlier.
- **The leader is PTP master** of each AirPlay 2 session timed by PTP: soundtapd sends to the receiver an
  Announce four times a second, and every 125 ms a two-step Sync and its Follow_Up. The
  Follow_Up carries the information TLV of IEEE 802.1AS. The clock is the session's: its epoch
  on the monotonic clock, as the sync packets have it. The clock id is random per session.
  The messages go from ports 319 and 320 through a raw socket with a UDP header of their own,
  using the CAP_NET_RAW soundtapd already holds. nqptp is left as it is.
- **One dependency more.** `golang.org/x/crypto` (BSD-3-Clause, the Go project) is vendored
  for ChaCha20-Poly1305 only. It brings `golang.org/x/sys/cpu` into soundtapd. `x/sys/unix`
  was compiled for the speakers already (ALSA and the Bluetooth outputs), although ADR 0124
  says nothing of `x/sys` is. HKDF comes from the standard
  library. SRP, TLV8, binary property lists (`internal/bplist`) and the PTP messages are
  written here. The property list reader bounds what an answer may make it read and allocate,
  as the answers come from the network.

Lost: sending PTP from ports of our own. The receiver's clock daemon drops it. Lost: patching
nqptp to pass the receiver's Delay_Req on, which the receivers here do not need. Lost: stopping
nqptp while an AirPlay 2 output plays. That breaks AirPlay 2 into the leader itself, the case
where a phone plays to the leader and the leader to its outputs.

The protocol is taken from public descriptions and from reading open implementations. No code
is copied:
- the HomeKit Accessory Protocol specification (pair-setup, TLV8);
- RFC 5054 and RFC 3526 (SRP and its group), RFC 5869 (HKDF) and RFC 8439 (ChaCha20-Poly1305);
- IEEE 1588-2008 and IEEE 802.1AS;
- read only: shairport-sync (`rtsp.c`, `rtp.c`; the receiver side, MIT-style), nqptp
  (GPL-2.0), OwnTone's AirPlay output (GPL-2.0-or-later), pair_ap (MIT), and pyatv's AirPlay 2
  sender (MIT), whose NTP dialogue the first `SETUP` follows.

## Consequences

Receivers that play only AirPlay 2 play along like any other output, in time with the speakers
by the same lead. CI proves the sender twice. Against a stand-in receiver it checks the pairing,
the decrypted plists, the PCM, the sync and the resend, under NTP and, when the stand-in
refuses NTP, under PTP. Against an unpatched shairport-sync 5.6
with AirPlay 2 and nqptp 1.2.9, the versions the image carries (`make raop-check-airplay2`), it
checks the stream sample for sample, with that receiver refusing NTP and its clock daemon then
following our clock. The
sender runs in a second container, since the daemon takes no PTP from its own address.
Receivers of other makers are proven by hand.

Each AirPlay 2 output timed by PTP adds twenty small PTP packets a second to the leader's Wi-Fi. While one
plays, a socket filter that takes no packet keeps the kernel from handing the raw socket a
copy of every UDP packet the speaker gets. The event connection is read and never answered,
which shairport-sync does not mind; a receiver that asks there and waits is unproven. A receiver that wants HomeKit pairing with
a code, such as Apple's own boxes, is still refused.

## Code

- `app/internal/raop/pair.go`: `pairSetup`, SRP-6a and TLV8.
- `app/internal/raop/secure.go`: `secureConn`, the encrypted control connection.
- `app/internal/raop/airplay2.go`: `handshake2` with the second try for PTP, `setupStream`, `seal`.
- `app/internal/raop/ptp.go`: `startPTP`, `ptpMaster`; `ptp_linux.go`: `dropAll`, the socket filter.
- `app/internal/raop/wire.go`: `packSyncPTP`.
- `app/internal/bplist`: binary property lists.
- `app/internal/outputs/find.go`: `airPlay2`, the choice from the features word.
- `tools/dev/raop-receiver/`: `check.sh airplay2`, the unpatched receiver on CI.
