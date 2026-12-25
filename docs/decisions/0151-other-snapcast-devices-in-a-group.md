# 0151. Other Snapcast devices play along with a group the speaker leads

Status: accepted — 2026-12-25

## Context

A phone or TV with the Snapcast app, or a computer with snapclient, can play the same stream as
the speakers ([ADR 0013](0013-multiroom-through-snapcast.md)). Until now such a client needed the
leader's address and a `POST /api/multiroom/listen` from its own address first, which the
Snapcast app cannot send, and snapserver's own mDNS announcement stays off because its Avahi
client woke the CPU about 20 times a second. Owners want to pick these devices on the Group page,
next to the speakers, and later other kinds of device too.

## Decision

- **Only a speaker that leads is findable.** While it has a listener, soundtapd publishes
  `_snapcast._tcp` itself as `Snapcast <name>` on port 1704 (IPv4), through the Avahi entry group
  it already holds, and withdraws it when the group ends. snapserver's own mDNS stays off.
- **Only a speaker that leads lets the home network in.** The same tick puts 1704 into the
  firewall's `snap_open` set, from the home network's addresses only and never from the setup
  network; the entry runs out 10 minutes after the speaker stops leading. The control port and
  Snapweb stay closed.
- **A device plays only once it is added.** A connected client that is not a SoundTap speaker
  and is outside the leader's group is muted by soundtapd; adding it to the group unmutes it. A
  muted outsider does not count as a listener, so it alone never keeps a speaker leading.
  snapserver starts a client it has not seen before at volume 0 (`initial_volume`), and
  soundtapd mutes it as soon as snapserver's control connection reports the connect, with the
  watch tick as the fallback: at snapserver's default of 100 a newcomer played the group at its
  own volume until the next tick (seen on the Zolder, 2026-12-25). Once added it plays at 0
  until somebody raises its volume.
- **The page lists every row by kind.** `GET /api/multiroom` gives each row a `kind`: `soundtap`
  for a speaker, `snapcast` for another Snapcast device. The Group page shows every row whose kind
  is not `soundtap` under *Other devices*, with a speaker row's switch and volume, a mute, and
  *Forget* (`DELETE /api/multiroom/clients/{id}`) for one that is no longer connected. Later
  kinds of output add a kind and their own source of rows; the page and the calls stay.
- **No latency control.** The leader sets latency only for SoundTap speakers, whose audio chain
  it measures; another device sets its own in its app.

## Consequences

Any device on the home network can connect to a leading speaker and appear in its list, as any
device there can already open its web page. It stays silent and outside the group until someone
adds it. That silence is snapserver's: it sends no audio to a muted client (`send_to_muted` is
off), and before the mute a new client gets the stream at volume 0, which only a player that
obeys the volume keeps silent. So while the speaker leads, any host on the LAN can receive the
group's audio on 1704 from its connect until soundtapd mutes it (on snapserver's connect notice,
at the latest on the next 3 s tick), and again whenever the owner adds it. Naming itself
`soundtap-<id>` does not make a host a speaker: soundtapd takes a client for a SoundTap speaker
only when discovery sees speaker `<id>` at the address the client connects from, so an impostor
is muted, listed under *Other devices* and does not keep the speaker leading. A single speaker
that leads nothing is not findable: an owner groups two speakers first.
