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
  `_snapcast._tcp` itself as `Snapcast <name>` on port 1704 (IPv4), through the Avahi entry
  group it already holds, and withdraws it when the group ends. snapserver's own mDNS stays off.
  A speaker whose group holds a device the owner added (not a SoundTap speaker) that was seen
  within the hour *Other devices* lists it (`forgetAfter`) stays findable and reachable, with
  the firewall entry and the control port below, though it leads nobody: a TV that dozed or a
  phone whose app was closed finds it again when it comes back. A speaker that follows another
  is not kept findable this way: it is found through its leader. Before, the group ended with
  that device's last connection, and the speaker was gone from the app until an owner grouped
  two speakers again. Such a device does not count as a listener, so the speaker's own sound
  does not wait for it.
- **Only a speaker that leads lets the home network in.** The same tick puts 1704 into the
  firewall's `snap_open` set, from the home network's addresses only and never from the setup
  network; the entry runs out 10 minutes after the speaker stops leading, or stops being kept
  findable for an added device. The control port and
  Snapweb stay closed.
- **A read-only control port while it leads.** The Snapcast app on Android shows its play
  button only while it holds a connection to the control port, the stream port + 1, and asks
  `Server.GetStatus` there. snapserver's control port stays on 127.0.0.1, because it takes writes
  from anyone who reaches it. soundtapd listens on the speaker's own IPv4 address, port 1705,
  while it leads or is kept findable (also in `snap_open`), parses each line itself and answers only
  `Server.GetStatus` and `Server.GetRPCVersion`; every other method, batches and anything that
  is not JSON get an error, and nothing reaches snapserver. The status is built from the rows of
  `GET /api/multiroom`, with MAC, OS and architecture left empty, so it shows nothing the API
  does not. At most 4 connections, 2 from one address; 40 lines per 10 seconds from one
  address, empty lines too, and the count stays when it dials again; lines up to 4 KiB; and 5
  minutes idle. The app's player plays from the stream port on its own: it needs no
  notifications or writes on the control port.
- **A device plays only once it is added.** A connected client that is not a SoundTap speaker
  and is outside the leader's group is muted by soundtapd; adding it to the group unmutes it. A
  muted outsider does not count as a listener, so it alone never keeps a speaker leading. Nor
  does a device that has sent nothing for 10 seconds, such as one switched off at the wall,
  which snapserver still lists as connected for about 15 minutes (2026-12-26).
  snapserver starts a client it has not seen before at volume 0 (`initial_volume`), and
  soundtapd mutes it as soon as snapserver's control connection reports the connect, with the
  watch tick as the fallback: at snapserver's default of 100 a newcomer played the group at its
  own volume until the next tick. Once added it plays at 0
  until somebody raises its volume.
- **The page lists every row by kind.** `GET /api/multiroom` gives each row a `kind`: `soundtap`
  for a speaker, `snapcast` for another Snapcast device. The Group page shows every row whose kind
  is not `soundtap` under *Other devices*, with a speaker row's switch and volume, a mute, and
  *Forget* (`DELETE /api/multiroom/clients/{id}`) for one that is no longer connected. Later
  kinds of output add a kind and their own source of rows; the page and the calls stay.
- **No latency control.** The leader sets latency only for SoundTap speakers, whose audio chain
  it measures. Another device keeps the latency it has: the read-only control port takes no
  `Client.SetLatency`, so the Snapcast app's own latency setting does nothing here, and
  snapclient on a computer takes its own with `--latency`.

## Consequences

Any device on the home network can connect to a leading speaker and appear in its list, as any
device there can already open its web page. It stays silent and outside the group until someone
adds it. That silence is snapserver's: it sends no audio to a muted client (`send_to_muted` is
off), and before the mute a new client gets the stream at volume 0, which only a player that
obeys the volume keeps silent. So while the speaker leads, or is kept findable for an added
device (for an hour after that device dropped off, also on a speaker playing alone), any host
on the LAN can receive the
group's audio on 1704 from its connect until soundtapd mutes it (on snapserver's connect notice,
at the latest on the next 3 s tick), and again whenever the owner adds it. Naming itself
`soundtap-<id>` does not make a host a speaker: soundtapd takes a client for a SoundTap speaker
only when discovery sees speaker `<id>` at the address the client connects from, so an impostor
is muted, listed under *Other devices* and does not keep the speaker leading. A single speaker
that leads nothing is not findable: an owner groups two speakers first, or keeps a device added
earlier, which holds it findable for an hour after that device was last seen.
