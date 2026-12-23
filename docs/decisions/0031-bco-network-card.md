# 0031. The BCO is the ST20's network card and runs SoundTap's own app

Status: accepted — 2026-10-21

## Context

On the ST20 the BCO (DM870) owns the Wi-Fi radio and the Ethernet MAC; the SCM, the main CPU that
runs SoundTap, has no network of its own. Stock BCO firmware NATs the LAN to the SCM and lets only
selected inbound ports through ([the ST20's hardware contract](../hardware/st20/hardware-contract.md#network-as-stock-left-it)).
The project needs every port to reach the SCM (SoundTap on :80, the stock install ports, Spotify,
mDNS, multiroom and whatever comes later), Wi-Fi configured from the SoundTap web interface, and
Wi-Fi on the SCM exactly as on the ST10: plain mainline Linux with `wlan0` and Ethernet as its own
interface, so SoundTap's network code does not branch per model. Stock's BCO app and its first
stage are Bose code and cannot ship ([ADR 0049](0049-no-stock-bytes.md)).

## Decision

The BCO runs SoundTap's own app as the SCM's network card. The SCM sees a real `wlan0` and `eth0`, as on
the ST10. The protocol, register and measurement detail is in
[the BCO network card in detail](../hardware/st20/bco-network-card.md).

### One USB function, one SCM driver

The BCO presents one vendor-specific USB function with a bulk IN and a bulk OUT endpoint. The SCM
driver `soundtap_bco`, a usbnet minidriver like `rndis_wlan`, owns it and creates the interfaces
itself, the way Linux attaches other Wi-Fi co-processors. Every message carries a two-byte header
that names its channel: 0 control, 1 Wi-Fi, 2 the wired port; data messages are whole Ethernet
frames.

- `wlan0` is a cfg80211 FullMAC station with the device's own Wi-Fi MAC. `wpa_supplicant` hands
  the driver a PMK (no key for an open network, or a WEP key for a WEP one,
  [ADR 0136](0136-every-network-stock-joined-and-wpa3.md)); the PSK
  never leaves the SCM. The BCO runs the 4-way and group handshakes,
  reports a lost link at once, roams within the SSID, keeps to the regulatory domain and probes
  for the scan's SSID ([ADR 0135](0135-bco-standard-firmware-features.md)).
- `eth0` is the wired port. Neither interface is a bridge of the other, and the SCM must not
  bridge them: that loops through the BCO.
- SoundTap is model-agnostic: the ST10's Wi-Fi code drives `wlan0`, and `eth0` gets DHCP when it
  has carrier. Wi-Fi and wired can be up together; route choice is ordinary Linux metrics.

### The BCO demultiplexes and filters nothing

Channel 1 goes to the Wi-Fi station, channel 2 to the wired MAC, channel 0 to the management
server. There is no port filter, no NAT and no IP service on the data path, so every port and
every multicast protocol passes.

### The setup access point runs on the BCO, driven by hostapd on wlan1

The BCO can run an open access point whose BSSID is the device's MAC, on one 2.4 GHz channel, for
up to six clients; there is no WPA2 access point. On the SCM it is standard cfg80211:
`soundtap_bco` advertises AP mode with the authentication and association done in the device, so
`iw … interface add wlan1 type __ap` and `hostapd` work as on the ST10, with the ST10's Wi-Fi
script and `hostapd.conf` unchanged. SoundTap's WiLD core has no beacon timer: SoundTap's app
sends hostapd's beacon every beacon interval, answers probe requests from it, and answers
authentication and association; the core tunes the channel and, in `ap_mode`, passes it the probe
requests. The driver offers AP mode only when HELLO's capabilities say the app runs an access
point.

In `ap_mode` the core takes a unicast frame to the BCO's own address as passing its address
filter, which is set up for a station, and keeps and ACKs a client's data, null-data, QoS data
(passed up without its QoS control) and PS-Poll; it keeps no other network's group data. Group
frames go out at the basic rate, unicast data at the data rate, but no faster than the fastest
rate the client shares with the access point. The core waits after a group frame until it can
have left the air (its airtime, DIFS and backoff, plus a margin), since no ACK ends it. Beacons go at the BSS's target
beacon transmission times, stamped with its TSF. The app follows each client's
power-management bit: unicast frames for a dozing client are held (four at most) and named in the
beacon's TIM, a PS-Poll fetches one and waking fetches the rest; while any client dozes, group
frames follow the next beacon, which is always a DTIM beacon. `AP_STATUS` carries, behind
`BCOLINK_CAP_APDIAG`, the time to the first beacon, the core's receive counters and per-client
counters (a client silent for 90 s is no longer listed); `AP_BEACON` (behind
`BCOLINK_CAP_APBEACON`) carries hostapd's beacon updates, which the app sends from its next beacon
on; `AP_STOP` ends the core's `ap_mode`. The
ST20's `hostapd.conf` offers a phone rates up to 24 Mb/s. The driver lists the clients for
`iw dev wlan1 station dump` and shows the rest in
`/sys/class/net/bcolink0/bco/ap`, which soundtapd logs while the setup access point runs.

### The link carries a protocol level, and a resent request is answered, not re-run

HELLO reports a protocol level and capability bits. The driver refuses a BCO app of a different
level, with a log line saying to flash a matching one, and accepts one that reports no level with
a warning, because refusing it would take the ST20 off the LAN through which a new app arrives.
The app answers a resent state-changing request (same type and seq) with the reply it kept,
instead of running it again, and keeps only the reply, never the request, because SET_PROFILE
carries the PMK. The level goes up in the commit that changes a message's layout or meaning, and
a contract test holds the app and the driver to the same framing values. An addition the other
side may ignore keeps the level and gets a capability bit instead: the driver uses it only when
HELLO announces it, and the app sends nothing new until the driver asks, so an older app with a
newer driver and the other way round keep working as before. Flow control and the counters below,
and the features of [ADR 0135](0135-bco-standard-firmware-features.md), came that way.

### Wi-Fi frames wait on the SCM, not on the BCO

The BCO has seven Wi-Fi transmit buffers; the radio empties them far slower than USB fills them.
An app with the flow capability (`BCOLINK_CAP_FLOW`) reports, once the driver switches it on with
FLOW, how many buffers the SCM may fill (one stays for the app's own authentication, association
and EAPOL frames) and how many channel-1 messages it has taken off the link. The driver counts its
own channel-1 frames against that and stops `wlan0`'s (or `wlan1`'s) queue while none is free, so
frames wait in the qdisc, where TCP sees them, instead of being dropped on the BCO and lost to a
retransmission. The app reports when buffers came free that the driver cannot know of yet and every
100 ms. A queue held for a second without credit (a lost report or frame), and `bcolink0` coming
back up, make the driver ask again and count from the answer; a BCO that does not answer leaves
Wi-Fi without flow control, as with an older app. The wired port has no flow control.

The app's transmit and link counters (`BCOLINK_CAP_STATS`, LINK_STATS) and the driver's
flow-control state are read-only files in `/sys/class/net/bcolink0/bco/`; the driver asks the BCO
at most once a second. soundtapd reads them without privileges into `bco` in `/api/health`. The
core gives up on a unicast frame after seven attempts, 802.11's default retry limit.

### Wi-Fi runs in SoundTap's own WiLD core, and the keys stay on the BCO

The WLAN core firmware is SoundTap's own (`bco/wild/fw`), linked into the app. CCMP runs on the core's
cipher engine, as stock does it: the core enciphers every protected frame it sends and deciphers
every protected frame it receives, drops a frame it cannot encipher rather than sending it in
clear, and checks the PN. The temporal keys never leave the BCO; the SCM driver never sees a key.
The core contends for the medium with an 802.11 DCF backoff on the queue it transmits on and
adapts the data rate between 54 and 24 Mb/s. An OFDM frame is ACKed at the highest basic
rate at or below its own, or else the highest mandatory one (6, 12, 24 Mb/s), and answers an RTS to
its own address with a CTS on the ACK's queue (the setup AP, or the station once joined). The frames it
sends carry sequence numbers from one counter (it sends no QoS data) and a Duration that covers
their ACK. Stock's transmit code stays unread. It ACKs every
unicast data frame to the station once joined, null-data and QoS frames included (QoS only with the
Normal Ack policy), also those it does not keep: an access point disassociates a station that does
not answer its idle check. QoS data from the joined BSS that comes in the clear goes up as plain
data, without its QoS control. Protected QoS data to the station goes up as it came and the app
deciphers it in software, since its CCMP nonce and AAD take the TID (an AP may send it although
the station announces no WMM: a UniFi U6+ sent the ST20 all unicast so, 2026-12-13). A-MSDUs are
not kept, and the station announces neither WMM nor HT. It never ACKs a frame addressed to a group, and it passes a
deauthentication or disassociation to every station from the joined BSS to the app.

### The image ships with SoundTap, and soundtapd installs it

The ST20 part of SoundTap carries one BCO image, built by `bco/tools/bco-pack` from SoundTap's code
alone: SoundTap's first stage, which the stock loader BFL starts and which does the PLL and SDRAM init,
and SoundTap's app with its WiLD core. The register values the first stage writes are hardware facts read
from stock; the code is SoundTap's. The rootfs carries it as `/usr/share/soundtap/bco-app.bcd`. BFL and
BSL stay stock ([the contract](../../CONTRIBUTING.md#the-contract) forbids writing them).

On an ST20, 30 s after boot, soundtapd flashes the image when its sha256 differs from the marker
`/mnt/nv/soundtap/bco-image`, which it writes with the attempt count before flashing and replaces
with ` ok` on success. Each attempt holds the operations lock and is cut off after 15 minutes.
A failed attempt is not retried while the BCO still runs SoundTap's app, because the LAN runs through
it. While it runs no SoundTap app (a flash cut off after the erase, or stock firmware), the
speaker has no network at all, so the install is retried without a limit, 5 minutes after a
failure and doubling up to an hour, on this boot and later ones. A marker that says ` ok` while
the BCO no longer runs SoundTap's app, or a deleted marker, asks for another install. The first install
over stock BCO firmware first adopts the Wi-Fi network stock had joined, retrying a read that
got no clear answer for up to 5 minutes before the flash
([ADR 0129](0129-first-install-keeps-settings.md)), and reboots afterwards to start the new
network path. The boot confirmation waits for this step and for `bcolink0`
([ADR 0010](0010-ab-slots-boot-confirm-rollback.md)). On a trial boot, a slot an install selected
and that has not confirmed yet, `bcolink0` still missing 30 minutes in (two flash attempts'
bound, never during an attempt) reboots the ST20 so that U-Boot counts the boot and in the end
falls back to the slot that booted before, whose soundtapd flashes its own image back. A confirmed
slot is never rebooted for it. An image the BCO bootloader confirmed as written whose app then does
not come up is marked ` written` and, on such a trial boot, not written again, on that boot or the
next: rewriting it only wears the BCO flash and delays the fallback (RC row 758, where it was
written about three times per trial boot). The trial guard decides. Without a trial boot U-Boot
counts, such an image is retried like a failed flash. An app the BCO loader refuses (a failed
checksum) is first marked ` dead` and written once more, so that a one-off bad flash cell gets a
second write; a written image whose app runs after all is marked ` ok`. The image is trusted because it came with
the signed SoundTap, not because it matches a stock size.

`/api/firmware` does not flash BCO payloads. Going back to stock means restoring the matching
stock BCO app separately with the `bcoflash` development tool before booting the stock SCM image;
because that removes SoundTap's LAN path, the restore plan first establishes independent SCM
access ([install records](../hardware/install-records.md#going-back-to-bose),
[BCO recovery](../hardware/st20/bco-recovery.md)).

### The BCO is power-cycled only on evidence that the radio is dead

The BCO app can wedge with its USB link alive and nothing on the air. soundtapd's LAN watch then
switches the BCO's supply off and on, which takes the ST20 off the network for about a minute and
stops playback, so a cycle needs evidence about the BCO itself:

- A check, every 20 s, passes when the gateway answers a ping or when the BCO link's netdev
  received frames since the previous check. A working radio on a live Wi-Fi always receives
  something (ARP, mDNS, broadcasts, the answer to the failed ping's own ARP request); the wedge
  receives nothing.
- Without a gateway (setup AP, no lease yet, a lease dropped) the check judges nothing unless
  frames arrived, and the Wi-Fi manager's verdicts count instead: a join whose scan found no
  network at all, or a setup AP that beaconed for 30 s and received neither a frame nor a probe
  after a setup scan that found no network either, fails; a join that found any network, or a
  setup AP that received one or whose scan found one, passes. The BCO counts its AP's frames and
  probes from its own power-on, so only what they grow by while the AP runs counts. A radio that
  is fine but has its saved network out of range still finds the neighbours' networks. Where
  there are none, with the router off, the watch cycles the BCO at the doubling threshold below,
  four times at most: the price of finding a deaf radio by what it hears. On 2026-12-23 an ST20's
  radio went deaf in standby; the lease was dropped a minute later, and while a missing gateway
  counted as a pass the watch never cycled it.
- Three failed checks in a row lead to a cycle. The threshold doubles after each cycle that did
  not help, or that failed; a failed cycle does not restart the Wi-Fi manager. Past 32 the BCO
  is not cycled again until its radio hears: four cycles that brought nothing mean no network in
  range or a radio a cycle does not mend, and more would only keep the BCO off the air.
- There is no cycle while a BCO flash holds the watch (`/run/soundtap/bco-flash`), or with stock
  BCO firmware.
- Before each cycle the watch logs the BCO's UART and the netdev counters. Once the link is back
  after it, the Wi-Fi manager starts over on the new `wlan0` and `wlan1`.

The same watch power-cycles the BCO when its link misses the boot, a bounded number of times. No
other watchdog reboots the SCM or restarts its networking because the gateway does not answer
([the contract](../../CONTRIBUTING.md#the-contract)). The trial-boot reboot above is not one: it
looks at `bcolink0`, the link to SoundTap's own BCO app, which exists with or without a router,
and only on a boot that U-Boot counts and that has a confirmed slot to fall back to; a confirmed
slot would come back to itself, so it is never rebooted.

Alternatives that lost:

- **One CDC-ECM link with the BCO as a transparent bridge and a control-only `wlan0`.** SoundTap
  would have to know that this model's Wi-Fi traffic lives on `eth0`, wired and Wi-Fi could not be
  told apart, and CDC-ECM treated one 512-byte USB packet as one frame.
- **CDC-ECM with tagged Wi-Fi frames, or two CDC-ECM functions.** Either rides on another driver's
  netdev and still needs a cfg80211 driver around it; not how any mainline driver attaches a
  co-processor.
- **An IP service or NAT on the BCO.** Needs an IP stack, breaks mDNS and multicast, and needs a
  port list, while every port must pass.
- **The handshake or CCMP on the SCM.** Ships the keys to the SCM and needs key installs, EAPOL
  forwarding or a third link channel over the link for the same result.
- **CCMP in software on the core or the app.** Too slow for the link
  ([measurements](../hardware/st20/bco-network-card.md#throughput-with-the-cipher-engine)).
- **Management over the BCO UART.** About 42 ms per character, and the UART is the debug console.
- **SoundTap's stage 2 inside the speaker's own stock container, packed on the speaker.** The release
  would stay Bose-free, but the BCO would still run Bose's first stage.
- **Keeping the BCO app out of SoundTap.** The driver and the app drift apart, and a
  converted speaker never gets the network card.
- **Leaving the buffers' state to the BCO alone.** Dropped frames cost a TCP retransmission
  each: about one segment in ten of a multiroom leader's upload (alpha.3, ST20), and the follower
  lost its stream in the bursts.
- **Back-pressure by not reading the bulk OUT endpoint.** No protocol change, but control
  messages and wired frames would wait behind a full Wi-Fi queue.
- **Judging the radio by a ping alone.** It tests the gateway, not the radio: a router that drops
  ICMP or has lost its uplink makes a working BCO look wedged.

## Consequences

- Normal setup uses the common `wlan0`/`eth0` userspace path; the ST20-specific parts are the
  kernel driver, the image install and the link recovery in `internal/bco`.
- SoundTap does not support stock BCO firmware: without SoundTap's BCO app the ST20 has no network.
- No port filter or IP service may be added on the BCO's data path.
- A newer or older protocol level stops the driver until the matching app is flashed; a newer or
  older capability does not.
- Flow control and the counters need the app and the driver of the same build or newer; with an
  older app the queue is never held and `/api/health` has no `bco`.
- The release stays free of Bose bytes, and so does the BCO above BFL/BSL.
- The BCO needs a USB vendor/product ID of its own. Development uses the pid.codes test ID
  `1209:0001`; allocating a real one is the maintainer's call.
- The setup access point holds only four frames per dozing client, and whether the core's
  address filter flags a client's toDS frames is unmeasured (the core no longer relies on it). A
  scan while it runs returns the scan made before it.
- An access point that is switched off looks like a dead radio; the doubling threshold keeps
  those cycles rare.
- Hardware proof is per candidate, on the ST20 itself: [the measurements](../hardware/st20/bco-network-card.md#measurements-on-the-bench-st20)
  are historical, and release evidence belongs in the [hardware checklist](../hardware/hardware-test.md).

## Code

- `os/board/rootfs/linux-patches/0007-net-usb-add-soundtap-bco-link-driver.patch`: the SCM driver
  `soundtap_bco` (`bcolink0`, `wlan0`, `wlan1`, `eth0`).
- `bco/app/src/bcolink.h`: the link framing, channels, protocol level and capability bits;
  `bco/app/src/netcard.c` demultiplexes, `bco/app/src/usblink.c` is the USB device side.
- `bco/app/src/mgmt.c`: the control messages, the kept reply for resent requests, FLOW's credit
  reports and LINK_STATS; `bco/app/src/netcard.c` counts the channel-1 messages and sends the
  reports.
- `app/internal/bco/linkstats.go`: `bco.ReadLinkStats`, read by `/api/health`
  (`app/internal/web/health.go`).
- `bco/app/src/wifi.c` (station and setup access point), `bco/app/src/wpa.c` (handshakes),
  `bco/app/src/wired.c` (the wired port).
- `bco/wild/fw`: SoundTap's WiLD core; `bco/wild/fw/src/xport.c` (cipher engine, backoff, rate
  adaptation) and `bco/wild/fw/src/sta.c` (keys per peer slot).
- `bco/app/src/first.c`, `bco/tools/bco-pack` and `os/package/soundtap-bco-app`: the first stage,
  the image and its build.
- `app/internal/bco/autoinstall.go`: `bco.AutoInstall`, `bco.RetryInstall`, `bco.RetryDelay`;
  `app/cmd/soundtapd/bco_install.go`: `wireBCOFlash`, `keepBCOInstalled`; `bco.Flash` flashes;
  `app/cmd/soundtapd/bco_trial.go`: `bcoTrialGuard`, the trial-boot reboot.
- `app/internal/bco/lanwatch.go`: `bco.LANWatch`, `bco.NewLANWatch`, `bco.FlashHold` and
  `radioCheck`.
- `os/tests/hardware/test_bcolink_contract.py`: holds the app and the driver to one protocol.
