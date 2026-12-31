# 0055. Who may change things: the home network, the Bluetooth window, a key held on the speaker

Status: accepted — 2026-11-20 (amended 2026-12-25: a Bluetooth speaker the owner adds on the Group page pairs without the window, [ADR 0154](0154-bluetooth-speakers-as-outputs.md))

## Context

SoundTap speakers are local speakers, like stock SoundTouch, and are not meant to be
reachable from outside the home network. A household token on every write, with each browser
paired to each speaker, kept locking the owner out: Safari empties a page's localStorage after
seven days without a visit, and every other name or address the UI is opened on is a new origin
with its own storage. Nobody in the house should have to pair a browser.

Without a token, anyone on the LAN or on the open setup hotspot could factory-reset a speaker,
move it to another network, install firmware or read its diagnostics. Dangerous things need a
confirmation on the device, not a password. Bluetooth is reachable by anyone in range, and every
speaker has a settings page to start pairing from, so pairing needs no always-open radio.

A production image has no shell ([ADR 0119](0119-no-ssh-in-production.md)), so HTTP on :80 is
the only way to see inside a speaker.

## Decision

### The home network is trusted

Writes need no token, and speakers call each other without one. What stays is protection
against web pages, not against LAN hosts: the Host check (DNS rebinding) and the
Origin/Sec-Fetch-Site check (CSRF) in `guard.go`, and `{"confirm":true}` on destructive routes.
The CSRF check covers every write and every GET that waits for the press, by the route path,
so through the device proxy too: a cross-site image would otherwise take the press lane. A
client without those headers (curl, a script) and the speaker's own page pass.
Before the device proxy forwards to a peer, it checks that the announced address answers as
that speaker (`peerVerified`): the registry is filled from mDNS, which any LAN host can answer.
That check prevents misrouting; it is not authentication. Signed updates are
[ADR 0048](0048-signed-updates.md).

### Dangerous actions need a key held on the speaker

- **Which requests.** `needsPress` names them: `POST /api/factory-reset`, `/api/reboot`,
  `/api/trial/back` ([ADR 0146](0146-untested-models-in-the-ordinary-package.md)), `/api/wifi`, `/api/setup`, `/api/bluetooth/clear`, `/api/bluetooth/forget`,
  `POST /api/firmware?install=1`, `POST /api/crash-report/enable` (once on, the home network reads crash traces;
  [ADR 0126](0126-opt-in-crash-reports-without-a-server.md)), `POST /api/pair` and
  `DELETE /api/pair/{id}` (below), and `GET /api/debug`. The install uploads wait for every package, signed or not: a release's
  `.sig` can be sent with another body, and the press is also what lets an unsigned one install
  ([ADR 0048](0048-signed-updates.md)). `POST /api/update`, where the speaker fetches a
  signed release itself, never waits
  ([ADR 0118](0118-update-button-without-press.md)). Uploading a firmware file without
  installing it does not wait. `POST /api/bluetooth/forget` and `POST /api/trial/back` check
  their body and whether there is anything to do before they wait, so a bad or stale request is
  refused at once rather than after the walk to the speaker; every other route waits before it
  reads its body.
  `POST /api/wifi` from a phone on the setup AP, while that AP is up for setup and is the
  speaker's only link, does not wait ([ADR 0144](0144-setup-ap-wifi-join-without-hold.md)).
- **The gesture.** One key on the speaker's own panel, other than volume, held for two seconds
  (`confirmHold`), confirms the request that was waiting when the key went down. A shorter press
  confirms nothing. While a request waits that key belongs to the confirmation: it does not
  play, store or switch anything. Volume keys never confirm and keep working, so the speaker can
  still be turned down.
- **A key already down counts.** A key that went down less than `confirmLead` (1.75 s, the
  preset store hold) before the request began is taken as its hold: the preset store, Bluetooth
  or AUX hold it armed is dropped, its release goes to the confirmation, and it confirms once
  held two seconds from the start of the wait, not from its press, so the two seconds run while
  the speaker and the page ask for them. Hands are quicker than the speaker: on the ST300 the
  owner's remote key went down about 0.6 s before the request began, took the ordinary path and
  stored nothing, and the request timed out under a key held all along. A key down longer than
  that has run its own hold and stays what it was, and a release the polled keypad lost cannot
  confirm a request with nobody at the speaker. A key that is part of a counting recovery chord
  stays the chord's.
- **Which keys.** The ST10's and ST20's keypad and the Wireless Link's two buttons confirm. Their
  IR remote never does: a confirmation stands for someone at the speaker, and a remote works from
  the next room. The SoundTouch 300 has no buttons of its own, so its remote confirms through the
  soundbar processor; refusing it would leave a production ST300 unable to install an upload,
  reset or go back to Bose. The processor sends one key frame (op `0x05`) per key, when it is let
  go, and never a press or a hold, also for a key held three seconds. Stock's A4VServer only
  counts those frames for its usage data: with the bar on, the processor times taps and holds
  itself and sends what a key does as a request of its own, to play or store a preset or act as a
  transport key (op `0x85`), or to switch power or the input (op `0x50`). The only sign of a hold
  is its preset store, which came 0.6 s before the release of a hold of about three seconds. So
  with a request waiting, that store confirms it and stores nothing, and every other request does
  nothing, also in the five seconds after a request ended, when a hold under way must not store a
  preset. In standby the processor sends no `0x85` at all, so soundtapd plays a preset whose key
  comes then, which wakes the speaker, and drops a request for that key, or any store, that comes
  in the five seconds after; with a request waiting a key in standby does nothing, as nothing
  there tells a tap from a hold.
- **One waits, the newest wins.** A newer dangerous request replaces the waiting one, which fails
  with 409 `confirm_superseded`. A host that repeats a request then only replaces itself, and the
  owner's newest request still gets the lane, so no rate limit is needed. After 60 s a request
  fails with 403 `not_confirmed`.
- **The speaker shows what waits.** ST10 lamps blink white, the WLA blinks amber fast, the ST20
  display asks under CONFIRM what it confirms ("Reset?", "Install?", "Change Wi-Fi?") over "Hold a
  button". The ST300 shows nothing: its lamps belong to the soundbar processor, and no frame the
  link uses or has documented drives them for this. The UI says "Hold a button on the speaker,
  not volume, for two seconds to confirm", for an ST300 "Switch the soundbar on, then hold a preset
  key on its remote for about three seconds", and tells a browser whose request was replaced.
- **Root skips the hold.** A one-shot token in `/run/soundtap/confirm-token` (mode 0600), sent as
  `X-SoundTap-Device-Token`, confirms at once and rotates on every use. It needs root on the
  speaker, so on a production image the hold is the only way.
- Speaker-to-speaker routes (proxy, multiroom invite and follow) are not gated: a peer that is
  asked to do something dangerous waits for its own hold.
- The gate applies only under `SOUNDTAP_FIRMWARE=1`, so tests and desktop runs are unchanged.

### Paired API clients

A production image has no shell, so without something more every reboot, Wi-Fi change,
install and support bundle in a release test needs the owner at the speaker. A client that
asks to be paired, such as the bench rig or a home hub, gets a token of its own, and the press
that pairs it is the last one it needs. This is a departure from stock, which had no
confirmation at all, and it does not bring the household token back for browsers: the web UI
keeps the press, and the page has no pairing button.

- **Pair.** `POST /api/pair {"name":"bench pi"}` waits for the hold. When the owner holds a
  key, it answers `{"id","token"}` once: 32 bytes from crypto/rand as 64 hex characters, and an
  8-hex id. The speaker stores only the token's SHA-256, with the name, the time it was paired
  and when it was last used, in `paired-clients.json` in the state directory (mode 0600). It
  holds at most 8 clients; a ninth gets 409 until one is removed.
- **Use.** `X-SoundTap-Client-Token` on any press route confirms at once and logs
  `confirmed by paired client`. Unlike the device token it does not rotate or expire. A wrong
  or unknown token is treated like no token: the request waits for the hold, and the client
  learns nothing until the window closes. There is no 401 to probe for valid tokens with.
  `lastUsed` is written back at most once a minute, to spare the NAND.
- **Scope.** A paired client may do whatever a press may do. Scopes per route would add
  nothing: the press that pairs it already granted that.
- **List and remove.** `GET /api/pair` lists the id, name, creation time and `lastUsed`,
  never a token or its hash. `DELETE /api/pair/{id}` needs the hold or a paired client's
  token, so a client can unpair itself. Settings, For developers, Paired apps lists the
  clients with a Remove that leads to the hold. A factory reset unpairs every
  client. The support bundle lists their names and ids.
- **Risk.** The token goes over plain HTTP on the home network, like every other request, and
  anyone who can sniff the LAN can take it. A client that reaches a speaker through another
  speaker (`/api/devices/{id}/`) hands its token to that speaker too. Two things limit the
  risk: only a client the owner chose to pair holds one, and one press removes it. A file that
  cannot be read pairs nothing and lets no token through.

### Bluetooth pairs only inside a five-minute window

soundtapd's agent ([ADR 0114](0114-bluetooth-agent-in-soundtapd.md)) owns the window. `Pair`,
called by `POST /api/bluetooth/pair` and by the Bluetooth key's hold, opens a five-minute window
(`bluez.PairWindow`) and makes the adapter pairable and discoverable; selecting Bluetooth with
nothing paired opens it too. Inside the window the agent accepts just-works pairing and
authorizes only the A2DP/AVRCP UUIDs (0x110a–0x110e); outside it, new authorization requests are
refused. A successful pairing is trusted and shortens the rest of the window to 15 seconds.
Paired, trusted devices reconnect outside the window. soundtapd closes the window itself
(Discoverable, then Pairable off, then Connectable back on, retried until it works), and BlueZ's
own discoverable timeout stays 0, because that timeout leaves the controller answering inquiries
([WLA Bluetooth notes](../hardware/wla/bluetooth-and-analog-output.md#bluetooth)). Pairings are cleared
on the web page only, behind the hold.

### The support bundle is redacted text behind the hold

`GET /api/debug` is a plain-text bundle (version, network, resources, CPU, discovery, installer
and slot state, filtered kernel messages, 32 KiB log tails); `?download=1` is the support archive
behind the same route and hold: the text, `/api/version`, `/api/health`, the whole kernel ring
buffer, every log in full (at most 512 KiB each), `<home>/last-boot`, and the kernel's views of
the mounts, interfaces, IPv4 addresses and link quality with the WiLink's board configuration and
its digests (`system/`, the mounts, network and RF evidence of a release's hardware report,
RELEASING.md). `/proc/net/route` and `/proc/net/if_inet6` stay out: they write addresses in hex,
which the redactor does not read as addresses. Nothing on the debug
route changes state. Every line of the text and of every file in the archive passes one
function, `redactor.scrub`: it replaces by value what the speaker holds (Wi-Fi names and keys,
the network it is on, the MQTT password, librespot's credentials, the press token, a household
token older firmware left), then by pattern (credential assignments, URL userinfo, network names
given as a key, MAC addresses, public IP addresses). Every MAC, the router's BSSID (which public
Wi-Fi location databases map to a street), the speaker's own and its paired devices', becomes
a label such as `<mac-1>` in the order the bundle meets it. The same label covers the address
with any separator and the speaker's device ID without separators. Private, loopback and
link-local addresses stay.

Alternatives that lost: a household token, also kept in a server-set cookie (survives Safari's
seven-day cap, not a second name or address, and still asks for pairing); exempting only private
addresses (the same result at home with more code); any key as confirmation, the IR remote
included (a volume key or a remote in the next room would confirm); refusing a second request
while one waits (a host that repeats a request keeps the owner's out for good); always
discoverable Bluetooth with restricted profiles (anyone in range can still pair and stream);
leaving the close to BlueZ's `DiscoverableTimeout` (the controller keeps answering inquiries).

## Consequences

- Anyone on the home network or the setup hotspot can play and change settings, with curl or the
  UI. Reset, Wi-Fi changes, unsigned installs and diagnostics need a hold; a signed
  release installs without one, older ones included ([ADR 0048](0048-signed-updates.md)).
- A speaker must not be exposed beyond the LAN (no port forward); there is no second line.
- Someone on the LAN can replace the owner's waiting request with their own. The ST20 panel names
  the action and the owner's page says its request was replaced; on the ST10 and the Wireless
  Link the page is the only sign.
- The proxy and the UI allow 75 s for a gated request instead of the usual timeout. Scripted
  manual installs on a production image need a person at the speaker.
- A stranger in Bluetooth range can pair only in the minutes after someone asked for it.
- Anything added to the support bundle goes through the redactor. A new kind of secret on the
  speaker needs its source in `newRedactor`, and `TestSupportBundleCarriesNoSecrets` must still
  pass. A network called by a common word replaces that word wherever it stands alone: a mangled
  line beats a leaked name.
- Debugging over HTTP opens no way around signing; test builds still go through the signed
  upload routes.
- The "Confirmation on the speaker" rows of
  [the hardware checklist](../hardware/hardware-test.md#release-checklist-per-model) prove the hold per
  model.

## Code

- `app/internal/web/guard.go`: `Server.guard`, the Host and Origin checks; `pressRoute` puts
  the press GETs under the Origin check.
- `app/internal/web/deviceproxy.go:peerVerified`: the peer identity check.
- `app/internal/web/confirm.go`: `needsPress`, `Server.onDevice`, `web.DeviceConfirm`,
  `web.ErrConfirmSuperseded`, `web.DeviceTokenHeader`.
- `app/internal/web/pair.go`: `pairedClients`, `web.ClientTokenHeader`, the `/api/pair` routes;
  `Server.pressed` checks a paired token before it waits.
- `app/cmd/soundtapd/confirm.go`: `deviceConfirm` (the lane, the token, the panel text) and
  `confirmHold`; `app/cmd/soundtapd/buttons.go:buttonHandler.confirmPressed` times the hold and
  `app/cmd/soundtapd/buttons.go:buttonHandler.adopt` takes a key already down;
  `app/cmd/soundtapd/soundbar.go:soundbarKeys` confirms for the ST300, and
  `app/internal/lpm/remote.go:Remote.content` takes the processor's preset store as the hold.
- `app/internal/bluez/agent.go`: `Agent.Pair`, `Agent.tick` (the close), `bluez.PairWindow`;
  `os/overlay/etc/bluetooth/main.conf` keeps BlueZ's timeouts at 0.
- `app/internal/web/debug.go:debugBundle`, `app/internal/web/support.go:supportArchive`,
  `app/internal/web/redact.go` (`Server.newRedactor`, `redactor.scrub`).
- `app/internal/web/route_access_test.go` gives every route its class;
  `app/internal/web/support_bundle_test.go:TestSupportBundleCarriesNoSecrets`.
