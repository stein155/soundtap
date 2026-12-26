# 0153. Cast devices play along as outputs, late by their own buffer

Status: accepted — 2026-12-25

## Context

[ADR 0152](0152-outputs-of-another-kind.md) made AirPlay speakers of other makers outputs of the
speaker that leads, and named Cast devices as the next kind. Many households have a speaker or
display with Cast built in. The sender's side of Cast needs no SDK and no key: a TLS connection
to the device's port 8009 that carries length-prefixed protobuf frames, each one JSON message on
a namespace, launches the device's default media receiver and has it load a URL. The device
fetches that URL itself. Unlike AirPlay, the protocol carries no timing: the device's player
decides how much of a stream it keeps before it plays, seconds, and differently per model and
per session.

## Decision

- **Cast devices are outputs of kind `cast`.** They live in the same list as AirPlay speakers
  (`outputs.json`, at most 4 outputs on at once, rows with a switch, volume, mute, a delay and
  a state), and follow every rule of ADR 0152 that is not about AirPlay: released when idle,
  switched off with "stopped by the device" when somebody else takes the device, or stops or
  pauses it from a phone or the maker's app (a live stream does not go on from a pause, and a
  paused media receiver is stopped so it does not hold the device), tried again when the
  network drops it.
- **Found while somebody looks.** The same search as for AirPlay looks for `_googlecast._tcp`
  too, each search on its own: a failed Cast search leaves the AirPlay rows and the Cast rows
  of the last list. A device is known by the `id` of its TXT record, dashes left out, and
  named by `fn`. Only private and link-local IPv4 addresses are dialled, a SoundTap speaker's
  address never; a device that is an AirPlay receiver as well is listed once, as the AirPlay
  receiver, which plays in time, unless it is already kept as a Cast device; then its AirPlay
  receiver is not listed. A speaker group made in the device maker's app announces itself as
  one more device and is one more row.
- **A kept output stays at the address it was switched on at.** Anybody on the network can
  announce a device's id, Cast or AirPlay, so a search does not move a kept output: of two
  announcements of one id the one at its address counts, and one found only at another
  address is switched off and says `moved` ("At a new address: switch on to play there").
  Switching it on again takes the new address. A new port at its own address is followed:
  a speaker group takes one when the device that leads it restarts or hosts the group again, and
  the sound still goes to no other address. A group whose leading passes to another of its
  speakers announces another address, and is switched on there once more. This replaces ADR 0152's "a search corrects
  the address" for AirPlay rows too; a device that only got a new address from the router
  costs one tap. The address is checked as well: a router that restarted may have handed it
  to another device, which would play (a TV turns itself on). After 5 minutes without a
  search, a search runs before an output is called; one that fails lets the call go. An
  output whose address a search finds another device at, and not the output, is not called:
  it says unreachable until a search finds nothing else there, finds it there again, or finds
  it elsewhere (`moved`). Every device found there counts, also one the list leaves out, such
  as a TV that is an AirPlay receiver and a Cast device at once. One that plays stops after
  two such searches in a row: one search may miss a record, such as that of a Cast speaker
  group at the address of the device that leads it.
- **Cast in Go, in soundtapd** (`internal/cast`). A session connects, asks the device's status
  and gives up with "in use" when anything but its idle screen runs (SoundTap does not take a
  device from whoever uses it; tried again after 30 s, then less often, as ADR 0152 says). A
  default media receiver that plays nothing is stopped instead: that is what a soundtapd that
  died leaves behind, and the device keeps it for minutes; one that plays or is paused counts
  as in use. It then sets the volume, launches the default media receiver
  (`CC1AD845`), and loads the stream as a live `audio/wav`. It answers the device's pings and
  pings it every 5 s, asking how far it has played; 15 s without a word is a dropped
  connection. The device certificate is not checked: its maker's authority is not a public
  one, and nothing secret goes over the connection. Closing a session stops the media
  receiver, which frees the device, and so does a start that fails after the launch; a
  device that stopped the session itself is left alone. A device that will not load a stream
  it never fetched is unreachable and tried again, not "stopped by the device".
  No package is added to the image.
- **The stream: WAV of the mix, for the device alone.** The mix as the Mixer hands it over,
  48000 Hz 16-bit stereo with no conversion, behind a WAV header that never ends: 1.5 Mbit/s
  and no encoder. Each session serves it on its own TCP port, picked by the kernel from the
  range the firewall already opens to the speaker's own subnets (32768-60999), bound to the
  address the device reaches the speaker at, under a 128-bit random path. The listener closes
  every connection that does not come from the device's address before it reads a byte, and
  closes itself with the session. No rule is added to the firewall. What the device does not
  take within a second is dropped, never queued without bound.
- **Late, and honest about it.** The device sounds a block when it has played what it keeps
  before it. A session measures that from the device's status: what it was sent less how far
  it says it has played, each measure moving the last an eighth of the way so the network's
  jitter does not move the hold. The delay line of ADR 0152 holds a block back here for whatever is
  left of the leader's delay and the row's own delay after that buffer, nothing when the
  buffer is longer, which it is on most devices (they keep from about a second to several, against the
  leader's 1 s). The row
  then says `late` ("Plays later than the speakers"); it says `playing` only when the device
  has said it keeps little enough to sound with the group. Until it says, it is taken to keep
  2 s. The delay slider works as on an AirPlay row, within what the buffer leaves.
- **The volume is the device's own** (`SET_VOLUME` level; 0 mutes), as an AirPlay receiver's
  is, set at the start of each session to the row's volume, 20 % for a new one, before the
  stream is loaded, so the device never sounds at the volume it had.
- **A mute on the device is followed** (owner, 2026-12-26). The device's own controls (its
  maker's app, a phone's cast notification, a voice) may mute or unmute it, and its
  `RECEIVER_STATUS` says so (`volume.muted`). A session that starts on a muted device sets the
  level and leaves the mute. While a session runs, each change the device reports of itself
  (`requestId` 0; the answer to a volume the session set is not taken for one) becomes the
  row's mute, which the Group page shows within a second and the outputs file keeps. The
  row's slider unmutes such a device and sends the level, as its mute button does and as
  the device maker's app does: a row that snapped back muted after a drag would look broken.
  A volume asked before the row showed the device's change, such as a step of the sleep
  timer's fade, leaves the device's mute standing, and the fade then leaves the device
  alone as it does any muted row. A mute or unmute asked
  on the row while a session connects is the owner's and comes after what the device said
  at its start. A row whose mute last came from the device leaves the device's mute as it
  is at the next session, so an unmute there while nothing played is followed then; after
  a restart of soundtapd a muted row mutes the device again, the side that makes no sound.
  A mute or unmute on the device while no session runs shows only at the next session. The
  level is not read back.

## Consequences

A Cast device plays the same music as the group in another room; in the same room it is an echo
of seconds, which the row says. It costs the leader 1.5 Mbit/s per device and no CPU for
encoding. The device's own volume is changed while it plays along, as a phone that casts to it
would. CI proves the sender against a
stand-in device in Go (`internal/cast`), the stream sample for sample; real devices are proven
by hand. FLAC, which would halve the bandwidth, is a later step if the hand tests ask for it.
