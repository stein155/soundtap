# 0136. Every network security stock joined, on every model (no WPA3)

Status: accepted — 2026-12-02 (proposed 2026-11-27; amended 2026-12-01: no WPA3, by the owner's decision of 2026-12-01)

## Context

Stock joins open networks, WEP (64- and 128-bit keys, open-system and shared-key
authentication), WPA-PSK with TKIP, WPA2-PSK with AES or TKIP, and WPA/WPA2 mixed networks
whose broadcasts stay TKIP ([the ST20's saved security values](../hardware/st20/bco-recovery.md#6-the-stock-apps-saved-network)).
SoundTap's ST20 network card ([ADR 0031](0031-bco-network-card.md)) joined WPA2-PSK with
pairwise CCMP only, and dropped the broadcasts of a mixed network. On every model
`wpa_supplicant` 2.12 is built without WEP.

The ST20's WiLD core runs CCMP on its cipher engine. Stock's core drives the same engine for WEP
and TKIP too; the modes are read out of stock
([the engine modes](../hardware/st20/bco-network-card.md#wep-and-tkip-stocks-engine-modes-and-where-soundtap-runs-them)),
but SoundTap has run none of them.

Stock joined no WPA3 network and protected no management frame: its wpa_supplicant sets no
`ieee80211w` (the sample configuration in Bose's image has it commented out at the default 0).
Routers now ship WPA2/WPA3 transition networks, WPA3-only ones and networks that require
management frame protection (IEEE 802.11w, PMF). This ADR first offered WPA3 as well; on
2026-12-01 the owner decided to match stock: no WPA3 on any model.

## Decision

### The link asks for each security in SET_PROFILE

SET_PROFILE's security byte names what the speaker joins, behind the capability bit
`BCOLINK_CAP_SECURITY` ([the control messages](../hardware/st20/bco-network-card.md#control-messages)):
0 an open network, without a key; 1 a PSK network, with the PMK. The driver sends a connect
without a key as an open network only to an app that announces the bit. SCAN reports a WEP network
as such (3: the Privacy bit without an RSN or WPA IE), and with the bit set in its request each
entry carries its security detail (the RSN group, pairwise and AKM sets and capabilities, the WPA
IE's group and pairwise set), as STATUS does for the joined network, so the driver's scan cache
shows wpa_supplicant each network as it is: WPA only, TKIP, the capabilities. An open network
joins without a handshake and its frames go in the clear; the BCO joins only an access point
whose security matches the profile.

### A protected profile never joins a BSS without the Privacy bit

A WEP or WPA profile joins only a BSS whose capability field has the Privacy bit, an open
profile only one without it, on every model. On the WL1835 models (ST10, WLA, ST300)
wpa_supplicant's own selection skips a BSS whose Privacy bit does not match the network block
("privacy mismatch": a block with a WEP key or WPA key management needs it), mac80211 joins only
the BSS selected, and every data frame of a WEP link is enciphered, so an open access point never
carries one. On the ST20 the BCO joins on its own scan table, which keeps a BSS for five scans, so
it checks the bit itself:

- SET_PROFILE joins at once only from a BSS heard in a scan that ended at most 15 s ago; otherwise
  it scans first. An entry heard while the access point still ran WEP is not joined from.
- Every beacon and probe response heard from the target during the join updates its entry; the
  join ends on security before the authentication, and before the association request once
  authenticated (with a deauthentication), when the entry no longer matches the profile.
- The association response must agree: a protected profile needs the Privacy bit in it, an open
  profile needs it clear. An access point whose beacons and association response differ (a
  FullMAC access point builds the response from its firmware's key state) is left with a
  deauthentication.
- Joined, a beacon from the access point whose Privacy bit no longer matches ends the link: the
  BCO deauthenticates, fails on security and reports link event 7 (`MGMT_EV_SECURITY`), which
  the driver reports to wpa_supplicant as a local disconnection; it scans again.
- The driver refuses a connect whose BSS (cfg80211's entry for its BSSID or BSSID hint) has a
  Privacy bit other than the profile needs, before SET_PROFILE.

### A PSK profile joins WPA and WPA2 with CCMP or TKIP, as wpa_supplicant picks

With a PSK profile the BCO joins an access point whose RSN IE or, failing that, WPA IE (vendor
00-50-F2 type 1) offers PSK with a cipher pair it can use: pairwise CCMP with a CCMP or TKIP
group, or pairwise TKIP with a TKIP group. It prefers RSN over WPA and pairwise CCMP over TKIP, as
wpa_supplicant does, and sends that IE in its association request and Message 2. The handshake
follows what was negotiated: EAPOL-Key descriptor 2 for RSN, 254 for WPA; key descriptor version 2
(HMAC-SHA1 MIC, AES key wrap) under pairwise CCMP and version 1 (HMAC-MD5 MIC, RC4 key data with
the first 256 bytes of the stream dropped) under TKIP, with a 64-byte PTK. WPA's Message 3 has no
GTK; it comes in a group handshake, its key id in the key info.

### WEP joins as stock joined it, on every model

A WEP profile carries one static key (40 or 104 bits) and its index. The ST20's BCO joins an
access point with the Privacy bit and no RSN or WPA IE, with open system or shared key
authentication as the profile says, or open system first and shared key when the access point
refuses it (status 13). WEP has no handshake that proves the access point holds the key, so the
Privacy bit is checked at every step (below): an open network never takes a WEP profile. The
driver passes cfg80211's connect key, its index and its
authentication type down, and keeps the static keys wpa_supplicant sets (`add_key`,
`set_default_key`), which cfg80211 requires once a connect carries keys. soundtapd takes a
`wep` security with a 5- or 13-character or 10- or 26-hex-digit key, stores it with
`SECURITY=wep` in `wifi.conf` (an older file has no such line and reads as before, ADR 0120) and
hands wpa_supplicant `key_mgmt=NONE`, `wep_keyN`, `wep_tx_keyidx=N` and `auth_alg=OPEN SHARED`;
wpa_supplicant is built with WEP for that on every model. N is 0, except for a key taken over
from an ST20's BCO at another index: the access point holds the key at the same index and picks
it by the index each frame carries, so the index is kept, as `WEP_KEYIDX=N` in `wifi.conf` and a
fifth field in `wifi.conf.known`, both written only for an index other than 0 and skipped by an
older reader. The setup page offers WEP beside open
and WPA, and a surveyed network without a WPA or RSN IE asks for a WEP key. The first install
takes a WEP network stock saved, on the ST20 from its BCO's settings, elsewhere from stock's
network profiles.

### No WPA3; PMF stays optional

SoundTap offers no WPA3-Personal (SAE) on any model, by the owner's decision of 2026-12-01 (stock had none either). wpa_supplicant is built without
`CONFIG_SAE` (no Buildroot WPA3 option) and with `CONFIG_IEEE80211W`, and soundtapd writes
`key_mgmt=WPA-PSK WPA-PSK-SHA256` for a saved password and no `sae_password`, so the passphrase
never leaves soundtapd. A WPA2/WPA3 transition network is joined over its WPA2-PSK side. A WPA3-only
network is not joined; soundtapd finds it in the scan as SAE without PSK and fails the join with
its own reason, `wpa3_required` (not `pmf_required`: the ST20 does PMF, and an owner told the
network requires PMF would look for a PMF switch), which the setup page and the settings show as
"this network only accepts WPA3, which this speaker does not support", with the advice to set the
router to WPA2 or WPA2/WPA3.

Management frame protection stays optional, as far as the radio goes: wpa_supplicant's global
`pmf=1` (not each network's `ieee80211w=1`, since only the global default is dropped for a driver
without BIP, and mainline's `wlcore`, the WL1835, lists no BIP and no MFP capability). On the ST20
the BCO runs PSK-SHA256, the IGTK, robust unicast and group management frames and the SA Query
itself (`BCOLINK_CAP_PMF`), and joins with PMF wherever the access point offers it with pairwise
CCMP. A network that requires PMF joins only there; the WL1835 models give `pmf_required`.

The ST20's BCO app and its driver have no SAE: the messages `EXT_AUTH`, `AUTH_FRAME` and
`SET_PMK` and SET_PROFILE's security 3 are gone, and the driver offers no external authentication.
An app and driver of one build or newer are needed; a driver and app that disagree on the
capability bit only lose PMF.

These features are optional to the join. A wpa_supplicant that does not take one (one without
`CONFIG_IEEE80211W` answers FAIL to `WPA-PSK-SHA256` in `key_mgmt`, one without `CONFIG_WEP` to
`wep_key0`) costs only that feature: soundtapd logs once which setting was refused and offers
the network the next suite, `WPA-PSK`. A network the build cannot join at all, such as WEP
without `CONFIG_WEP`, is left out and the other saved networks still join. When wpa_supplicant
does not start with `pmf=1`, it starts without it; only a refusal whose output names it (its
configuration parser prints the line it turned down) is kept for the run. Any other failure, such
as an interface not up yet, costs PMF for that start alone, and the next start offers it again.
Only a control socket that stops answering fails the join.

Alternatives that lost:

- **WPA3 (SAE) on every model** (this ADR's first version: SAE in wpa_supplicant, over cfg80211's
  external authentication on the ST20). Stock has none; dropped to match it.
- **SAE on the BCO.** A big-number and elliptic-curve library on a 200 MHz ARM926 in an app that
  must stay small, for a few round trips per join that wpa_supplicant already does right.
- **PMF frames on the core's engine.** The engine takes its nonce and AAD from the header and has
  no Management flag; robust management frames are a few per hour, cheap in software.

### WEP and TKIP run in software in the BCO app

The BCO app enciphers and deciphers WEP and TKIP frames itself: RC4, the CRC-32 ICV, TKIP's key
mixing, the TSC replay check and the Michael MIC with its countermeasures (a report to the access
point, and on a second failure within a minute a deauthentication and a minute without TKIP).
CCMP data stays on the core's cipher engine. The keys stay on the BCO, as ADR 0031 requires: the
app holds the software keys, and the core learns only that a key slot is deciphered by the app, so
it passes such a frame up undeciphered and sends a frame the app marked as enciphered as it is
([how it runs](../hardware/st20/bco-network-card.md#wep-and-tkip-stocks-engine-modes-and-where-soundtap-runs-them)).
A WPA/WPA2 mixed network's TKIP group key is one of these, so its broadcasts arrive.

Alternatives that lost:

- **Stock's engine modes for WEP and TKIP, blind.** Never run by SoundTap; one wrong field (the
  TKIP key half, Michael's addresses, the fragment state) and the network fails outright. Kept
  as a later speed-up once each mode is measured against the software path.
- **WEP and TKIP in the core in software.** The core's CPU is about seven times slower than the
  app's, and the app already holds the keys.

## Consequences

- A WPA3-only network is out of reach on every model, like on stock; a transition network joins
  over WPA2-PSK.
- On the WL1835 models (WLA, ST10, ST300) PMF-required networks stay out of reach with mainline's
  `wlcore`.
- The passphrase never reaches wpa_supplicant: only the PSK derived from it does (ADR 0063).
- A WEP or TKIP network costs the app's CPU per frame; RC4 and Michael are far cheaper than the
  software AES that already moved data at nearly the engine's speed.
- The engine modes stay documented facts until they are measured
  ([the hardware checklist](../hardware/hardware-test.md)).

## Code

- `bco/app/src/mgmt.c` (SET_PROFILE, STATUS), `bco/app/src/wifi.c` (`match`, `send_assoc`) and
  `bco/app/src/wstation.h` (`wstation_assoc`, `wstation_data`): the profile's security.
- `os/board/rootfs/linux-patches/0007-net-usb-add-soundtap-bco-link-driver.patch`: `bco_connect`
  and `bco_status_sec` in the driver.
- `app/internal/bco/stockprofile.go`: `stockProfileFrom` takes stock's open profile.
- PMF: `bco/app/src/wpa.c` (`extract_igtk`), `bco/app/src/wpa_hash.c` (`wpa_kdf_sha256`),
  `bco/app/src/wpa_cipher.c` (`wpa_cmac`),
  `bco/app/src/wsec.c` (`wsec_ccmp_protect`, `wsec_bip_check`), `bco/app/src/wifi.c`
  (`send_protected`, `saq_start`, `mgmt_open`, `bip_open`), `app/internal/wifi/station.go`
  (`supplicantConf`, `setPSK`, `wpa3Only`) and `os/external.mk` (wpa_supplicant's
  `CONFIG_IEEE80211W`).
- `bco/app/src/wifi.c` (`send_challenge`, the `J_KEYS` step), `app/internal/wifi/conf.go`
  (`SecurityWEP`, `IsWEPKey`), `app/internal/wifi/station.go` (`configure`),
  `app/internal/speakerstate/backend_wifi.go` (`CheckWifi`), `app/cmd/soundtapd/stock_wifi.go`,
  `app/frontend/src/components/organisms/settings/NetworkSettings/useWifiJoin.ts` and
  `os/external.mk` (wpa_supplicant's `CONFIG_WEP`): WEP.
- `bco/app/src/wifi.c` (`fresh`, `target_ok`, `refuse_security`, `cur_beacon`, the `J_ASSOC`
  step) and the driver's `bco_connect`: the Privacy bit at every step of a join and of a link.
- `bco/app/src/wscan.h` (`rsn_parse`, `wpa_parse`), `bco/app/src/wifi.c` (`choose`, `match`) and
  `bco/app/src/wpa.c` (`wpa_sm_config`, `wpa_own_ie`, descriptor 254 and version 1): which security a
  PSK profile joins, and its handshake.
- `bco/app/src/wsec.c`: WEP, TKIP and their primitives; `bco/app/src/wifi.c` (`set_key`,
  `install_keys`, `sw_open`, `sw_data`, `mic_failure`) and `bco/app/src/wpa.c` (`wpa_mic_failure`).
- `bco/wild/fw/src/sta.c` (software key slots) and `bco/wild/fw/src/xport.c` (frames the app
  deciphers or enciphered).
