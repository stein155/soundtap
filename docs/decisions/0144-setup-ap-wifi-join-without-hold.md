# 0144. A phone on the setup access point joins the speaker to Wi-Fi without the hold

Status: accepted — 2026-12-24

## Context

Changing Wi-Fi waits for a key held on the speaker, as every dangerous route does
([ADR 0055](0055-household-token-and-windows.md)): someone on the home network must not be able
to take the speaker off it. On the setup access point that hold buys little. Whoever sets up a
speaker stands next to it with a phone on the AP, picks the home network and then has to walk to
the speaker and hold a key as well. The owner finds that annoying (2026-12-24).

The setup AP is open, as on stock ([ADR 0063](0063-wifi-lease-and-setup-ap.md#the-setup-access-point-stays-open-as-on-stock)).
On stock, the SoundTouch app on a phone joined to that AP sends the home network to the speaker,
and the speaker takes it with no button pressed. Anyone in range can do the same while the AP is
up. The Wi-Fi manager opens the AP in three cases:

- **No network saved** (`apOnly`): after a reset, or before the first setup. A `wifi.conf` that
  cannot be read counts the same. The AP stays up until a network is saved. Stock opens its
  setup AP here too.
- **Someone asked for it** (`OpenSetup`): the setup chord on the speaker, or `POST /api/setup`,
  which waits for the hold itself. Someone was at the speaker a moment ago. Stock's setup chord
  does the same.
- **The saved network failed** (`apUntilRetry`): a router outage, a changed password, or a
  password mistyped during setup. The AP opens by itself every few minutes until the saved
  network is back, with nobody at the speaker.

The AP is not the speaker's only link in every case. An ST20 or ST300 with no Wi-Fi saved runs
the AP next to its Ethernet cable, and is on the LAN then too. A Wi-Fi station and the AP never
run together: opening the AP stops the station and clears its addresses.

## Decision

`POST /api/wifi` goes ahead without the hold when all of these hold, and only then:

- The connection arrived on the AP's own address, 192.168.42.1, from an address in its subnet,
  192.168.42.0/24. These are the TCP connection's own addresses, not a header the phone sends.
- The AP's marker (`/run/soundtap/setup-ap`) says `setup` (`wifi.SetupAPForSetup`). The Wi-Fi
  manager writes that when no network is saved or someone asked for the AP, and keeps writing
  it for the AP that follows a failed join until a join works: a password mistyped while
  setting up is corrected from the phone without the hold. It leaves the marker empty when
  the AP only waits for the next try of a network that worked since. A soundtapd that restarts
  forgets that state, so its next retry AP needs the hold. A setup AP that someone asked for
  and that closes with no network saved from it, idle or with the chord again, ends the state
  too: when the saved network fails later, the AP that opens by itself needs the hold.
- `wlan1` holds 192.168.42.1, and no other interface has an address in 192.168.42.0/24.
  Otherwise a network numbered like the AP could reach the AP's address with a source in its
  subnet.
- Neither `eth0` nor `wlan0` has an address beyond link-local, and the cable has no link
  (`/sys/class/net/eth0/carrier`). A speaker on the LAN by cable keeps the hold beside its AP,
  before its lease and while its router restarts too.

Every other route that waits for the hold still waits for it from the AP too: reset, backup
restore, reboot, `POST /api/setup`, forgetting Bluetooth devices, pairing apps, crash reports,
install uploads and debug data. A Wi-Fi change from the home network still waits as well. When
the AP goes down, the Wi-Fi manager removes its marker and its address, and the exemption ends
with them. The next pass removes the marker before it stops hostapd.

### Alternatives that lost

- **Every setup AP, the outage AP of a network that worked included.** Then whenever the
  router is down, anyone in range could join the AP that opens by itself and point the speaker
  at their own network, with nobody at the speaker. Whether stock opens its AP after a failed
  join at all was not measured; with the hold kept there, SoundTap allows no more than stock
  either way. Bringing a speaker back after a password change needs a hold, as before.
- **A header or token from the setup page.** The phone sets every header itself, and the setup
  page is served to everyone on the open AP.
- **The client's address alone.** Someone on a wired LAN numbered 192.168.42.0/24 could send
  from such an address.

## Consequences

- Setting up a new or reset speaker, or one put into setup mode with the chord, needs no hold:
  pick the network and the speaker joins it. A mistyped password is corrected the same way.
- **What a neighbour in range can do.** While the AP is up for setup, anyone in range can join it
  and save their own network on the speaker before the owner does. That is the same exposure
  stock has with its open setup AP, in the same two cases, and lasts until the speaker has
  joined a network after them. The owner sees it: the speaker does
  not show up on the home network and the setup page is gone. The setup chord or a reset on the
  speaker undoes it. They gain no more than a host on that network has: every other dangerous route
  still needs the hold, and only a signed release installs without one
  ([ADR 0048](0048-signed-updates.md)). On the AP that only waits for a retry, a cabled speaker,
  or from the home network, a Wi-Fi change waits for the hold as before, so the exposure is never
  larger than stock's.
- The page cannot tell which case it is in, so a Wi-Fi join's "hold a button" prompt shows only
  once the speaker says it waits for the hold (`/api/version`'s `confirm`), up to a second
  after the request; the other press routes show it at once, as before. Another client's
  request may wait for the hold meanwhile, a neighbour's app pairing on the AP, and a hold on
  the owner's prompt would confirm that one: so `/api/version` also names the waiting request
  (`confirmAction`), and a Wi-Fi join's prompt shows only while a Wi-Fi join waits. While the
  owner's join goes ahead without the hold, a neighbour's does too, so it is never the one
  waiting. A speaker that does not name it, older firmware behind the device proxy, has no
  join without the hold, so its wait counts as the join's. A pending join keeps the prompt of
  an earlier request on the page until the speaker waits for the join.
- The [threat model](0113-threat-model.md) entry for a stranger in Wi-Fi range now names this
  window.

## Code

- `app/internal/web/confirm.go`: `onDevice`, `setupAPJoin`, `fromSetupAPSubnet`,
  `setupAPOnlyLink`, `cablePlugged`.
- `app/internal/wifi/ap.go`: `SetupAPForSetup`, `openAP` and `startPortal`, which write the
  marker; `app/internal/wifi/manager.go`: the three `openAP` callers and `setupMarker`.
- `app/cmd/soundtapd/confirm.go`: `state`, which names the waiting request for
  `/api/version`'s `confirmAction`.
- `app/frontend/src/lib/base.ts`: `whilePress`, whose Wi-Fi join starts `pending`;
  `app/frontend/src/components/molecules/PressPrompt`: shows it once the speaker waits.
- Tests: `TestSetupAPWifiJoinNeedsNoHold` and `TestSetupAPWifiJoinHeldWhileTheCableHasALink` in
  `app/internal/web/confirm_internal_test.go`,
  `TestTheSetupAPStaysForSetupUntilAJoinWorks`, `TestAnUnusedSetupAPLeavesTheOutageAPHeld` and
  the marker checks in
  `app/internal/wifi/manager_internal_test.go`, and the Wi-Fi join cases in
  `PressPrompt.test.tsx`.
