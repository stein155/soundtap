# 0129. A first install keeps the speaker's name, presets, Wi-Fi and clock

Status: accepted — 2026-11-11, revised 2026-11-28 and 2026-12-07

## Context

A first install from Bose's software leaves stock's files in `/mnt/nv/BoseApp-Persistence/1/`:
the speaker's name in `SystemConfigurationDB.xml`, its presets in `Presets.xml`, its networks
in `NetworkProfiles.xml` and, on the ST20, its standby clock in `ClockDisplay.xml` with the
zone also as the `/mnt/nv/localtime` link. Without them the speaker comes up unnamed, with empty presets, on its
setup network, and the owner sets it up again.

Stock's presets name a TuneIn station by its guide id, which SoundTap plays as it is, or a
Radio Browser station by its uuid (`source="RADIO_BROWSER"`, location
`/stations/byuuid/<uuid>`). The stream address of a Radio Browser station is not in stock's
file: only Radio Browser ([radio-browser.info](https://www.radio-browser.info/), an open,
community-run station directory without accounts or keys) knows it. The first start runs
before the network is up (on the bench ST20 the takeover ran half a minute before Wi-Fi
joined).

Stock keeps each Wi-Fi passphrase AES-256-CBC encrypted (base64, PKCS#7) and no plain copy. The
key and IV are not on `/mnt/nv`: they are two ASCII digit strings, 32 and 16 long, inside stock's
`/opt/Bose/NetManager`, the same binary on the ST10, ST20, ST300 and WLA. Neither the repository
nor the image may hold Bose bytes ([ADR 0049](0049-no-stock-bytes.md)).

## Decision

On its first boot after an install from stock, soundtapd takes the name stock knew the speaker
by, stock's TuneIn presets and its Radio Browser presets (stock's other sources need its
accounts or cloud, so those slots stay empty), once. On a speaker with a panel (the ST20) whose clock has no settings yet it also
takes stock's clock: off when stock had it off or at brightness 0, 12 or 24 hours, and the zone
(`timezoneInfo`, else the `localtime` link) when this build knows it; stock's other brightness
levels, which it never used to dim, change nothing
([standby clock](../hardware/st20/standby-clock.md#where-stock-keeps-the-clocks-settings)).
It records the takeover (`.stock-imported` in its home) only after the name, the presets and the
clock are stored, so a first start that stops half-way takes them over again on the next start.
It logs what each of stock's files gave: no file, a file it could not read or parse, how many
presets it took over, how many wait for a lookup, and each preset it left out with the reason.

A Radio Browser preset becomes a preset with its own stream address
([ADR 0041](0041-radio-one-ffmpeg-one-url-rule.md)): stock's name and logo, and the
station's `url_resolved` (else its `url`) from Radio Browser. Since that needs the network, the
takeover writes such presets down in `/mnt/nv/soundtap/stock-presets-pending.json` (slot, uuid,
name, logo, the time first seen once NTP has set the clock;
[nv-state](../contributors/nv-state.md)), and only when it takes stock's presets at all: a
speaker with presets of its own takes none. A background job in soundtapd then asks
`GET /json/stations/byuuid/<uuid>` of Radio Browser's servers `de1`, `de2` and `fi1`
`.api.radio-browser.info`, and the round-robin `all.api.radio-browser.info`, in turn, over
public addresses only, with the User-Agent `SoundTap/<version>`. The uuid is all a request
carries (for the name searches below, the station's name): no serial, address or anything else
about the speaker or its owner. The job
runs at every start while the file is there, and after a round that left presets waiting
again after 30 s, doubling to every 10 minutes; there is no signal for "the network is up",
and a round without network costs a failed name lookup. A preset is stored only while its
slot is empty (checked and written under one lock, so a preset the owner stored meanwhile is
never replaced) and only with a stream address an owner could enter themselves (http or
https, at most 512 bytes). It is dropped, with a log line saying why, when its slot holds a
preset or the address is not usable; after 7 days from the time first seen without an answer it
is given up.

Radio Browser drops a station's uuid when the station is added again (on the bench ST20 two
of five presets named such uuids; "NPO Radio 2" now has another one). When a server answers that
it knows no station by the uuid, and only then (a lookup no server answered waits for the next
round), the preset is looked for by its name, stock's `itemName`:

1. TuneIn's search (`Search.ashx` of `opml.radiotime.com`, as the radio page uses it, with
   the name as the query). A station whose name equals the preset's, ignoring case and
   spacing, is taken when it is the only one; it becomes a TuneIn preset like one the owner
   stores (`/v1/playback/station/<guide id>`), so it plays and finds its stream as those do.
   TuneIn's results name no country (only a bit rate and a reliability), so two stations of
   that name are none: ranking those could pick another country's station.
2. Else Radio Browser's `GET /json/stations/bynameexact/<name>`, on the same servers. Of the
   stations of that name with a usable stream address, those of the speaker's country (the
   country in its own Manufacturing-Data, read from NAND; none when it does not read) when
   there are any, then those Radio Browser last found playing (`lastcheckok`) when there are
   any. Before the country, stations whose `favicon` is exactly stock's logo for the preset
   (`containerArt`) are kept when there are any: stock's `Presets.xml` records no country or
   language, and its logo is the one hint it holds of which entry it stored. The one station
   left, or several that all play the same stream (the same station entered twice), becomes a
   preset with its own stream address as above. Several left with different streams are told
   apart only when they all name one country (`countrycode`), so entries of the same station
   such as its MP3 and AAC streams ("JOE" in the Netherlands): the one with the most `votes`,
   then `clickcount`, then `bitrate`. Stations of different or unknown countries, or tied on
   all three, are none.
3. Else the preset is dropped, with a log line naming the routes tried.

A name search that did not answer and found nothing keeps the preset for the next round, under
the same week. The log names the route each preset came by (`radio-browser-uuid`,
`tunein-name`, `radio-browser-name`). stock's own logo is kept, and the found station's taken
only when stock had none. That time is taken only after NTP has
set the clock this boot (`/run/soundtap/clock-synced`): on the first boot after an install from
stock init sets the clock to the build's time, and a preset dated by it would be given up at the
first failed lookup once NTP moved the clock on by more than a week. A time no later than an
hour after the running build's time is taken for such a date and taken again. The file goes with its last entry, and
with a factory reset, which ends the lookups first so a round still in flight cannot write it
back. `.stock-imported` still records only that the takeover ran: the lookups
carry on after it.

For the Wi-Fi, the installer runs under stock, so it reads the key and IV from the NetManager
that is running: of all its runs of 12 or more ASCII digits there must be exactly two, one of 32
and one of 16; any other pattern gives nothing. It leaves them in
`/mnt/nv/soundtap/stock-wifi-key` (0600) only when SoundTap has no `wifi.conf` yet and stock saved
a profile. On the first boot soundtapd decrypts every profile stock saved with Go's own AES,
writes them all to `wifi.conf.known` and the first to `wifi.conf`, deletes the key file and
restarts Wi-Fi through its Wi-Fi manager, so wpa_supplicant joins whichever network is in range.
Stock's `lastConnected` cannot pick the one network the speaker was on: stock stamps it from a
clock without a battery, so a join at boot, before NTP, is dated July 2015 and loses against an
older join with a real date. The order is therefore only the order of trying: profiles stamped
2016 or later newest first, then the rest in stock's order; a profile that cannot be decrypted
is left out and the others are still taken, up to the 5 networks `wifi.conf.known` keeps.
WPA, WEP and open networks are taken
([ADR 0136](0136-every-network-stock-joined-and-wpa3.md)): a WEP profile's `wepKey`, as stock's
own scripts write it, or decrypted when the profile is encrypted.

On the ST20, where Bose's software keeps the network in the BCO, soundtapd reads it from the
BCO while Bose's BCO app is still there, before it replaces that app: afterwards it can no longer
be read. Stock keeps its settings as an append-only log in a NOR sector
([the stock app's saved network](../hardware/st20/bco-recovery.md#6-the-stock-apps-saved-network)).
soundtapd reads the active sector through the sdsShell's `rd`, takes the last valid record of
each setting, and takes the active profile's network when it is WPA with a passphrase, open, or
WEP with the key its key index names ([ADR 0136](0136-every-network-stock-joined-and-wpa3.md));
stock's own setup profile is not taken. The record numbers are BCO app 9423's,
in one table. A read that gets no reply or a garbled dump is tried again, up to 5 times, 30 s
apart, within 5 minutes; a read that was whole but holds nothing to take is not. The BCO install
waits for that answer, and goes ahead once the tries run out.

A factory reset leaves `BoseApp-Persistence/` as it is. It is Bose's software's own state,
which the way back to Bose ([ADR 0048](0048-signed-updates.md), the USB stick of
[ADR 0130](0130-usb-stick-recovery.md)) boots with, and no read-only evidence shows how Bose's
software starts without it or with part of it gone. SoundTap does not take it over again after
a reset while it stays installed: the Wi-Fi, presets and name SoundTap took from it go with the
rest of SoundTap's state, and `.stock-imported` stays, now with `reset` as its first line, which
keeps stock's files out at every start, whatever they hold. The marker stays that way for as long
as SoundTap stays installed, also after the owner has set the speaker up again: nothing but the
installer ends it. Bose's own factory reset, once Bose's software is
back, is the route that clears them.

A reset does end the takeover's "once" (2026-12-07): an owner who resets SoundTap, goes back to
Bose's software and installs SoundTap again has nothing of SoundTap's left, so that install is a
first install again. Nothing on `/mnt/nv` tells soundtapd that Bose's software ran in between
(stock's files can be unchanged), so the installer does: it runs only under Bose's software, and
once the install is written it removes a `.stock-imported` that starts with `reset`, and with it
a `wifi.conf` that names no network (the empty one the reset wrote; one the owner saved after the
reset stays). The first boot then takes the name, presets, Wi-Fi and clock over as above; the
default name the starts after the reset stored counts as no name. So the networks Bose's software
saved, which the reset removed from SoundTap, are joined again after such an install: a reset
does not make the speaker forget them for good, since Bose's software still holds them.

After its first line the reset's marker records stock's presets as a takeover does. The builds
released before this (0.1.0-alpha.16 to alpha.19) know no `reset` line: one of them started after
a reset (a rollback, a downgrade) skips the line, finds stock's presets as recorded and takes
nothing over, where a bare `reset` would read to it as every slot changed and stock's old presets
would replace the owner's. The reset writes the marker through a temp file with fsync and rename,
since it does not reboot and a power cut must not leave the marker empty or missing. Without a reset the marker
reads otherwise and stays: SoundTap's own settings win on a reinstall, as before.

Alternatives that lost: shipping the key and IV in SoundTap's source (simpler, but it puts Bose-derived
bytes in git); the owner typing the password again after the install; removing `BoseApp-Persistence/` in a
factory reset (it holds the networks stock saved, but the way back to Bose would then boot on
files Bose's software was never seen to start without).

## Consequences

- A first boot that brings nothing over says why in its log, file by file and preset by preset.
- SoundTap contacts one more outside service, Radio Browser, and only for an install from
  stock with Radio Browser presets: once per such preset, with its uuid alone, for at most a
  week; for a uuid Radio Browser no longer knows, TuneIn and Radio Browser are also asked for
  the station's name. A speaker installed otherwise, or whose presets were all resolved, never
  contacts Radio Browser.
- A Radio Browser preset appears some seconds to minutes after the first start, once the
  network answers, not at once. A station Radio Browser has dropped comes back when TuneIn or
  Radio Browser has one station of its name that can be told apart as above; otherwise its slot
  stays empty. A station
  found by name is the station of that name today, which may be another than stock's when two
  stations share a name and only one is listed.
- A preset found on TuneIn is a TuneIn preset: it shows and plays as one, and needs TuneIn as
  every TuneIn preset does.
- The stream address is the one Radio Browser gives today; a station that later moves its
  stream needs its preset set again, as any preset with its own stream address does.
- No Bose byte enters the repository or the image, and no Bose code runs under SoundTap: the
  installer only reads stock's binary as a file, once, while stock is still the running system.
- On the ST20 the first boot from stock confirms up to 5 minutes later, while the read is tried
  again; another BCO app version with other record numbers reads as "nothing to take".
- A NetManager with any other digit pattern, a passphrase that does not decrypt to a valid WPA
  passphrase or a WEP key that is not one, or a missing file leaves the speaker on its setup
  network.
- An update between SoundTap versions finds `wifi.conf` and does none of this.
- A factory reset followed by a return to Bose's software and a new install brings stock's
  name, presets and Wi-Fi back, the networks the reset removed among them; a factory reset
  alone, or a reinstall without one, does not.
- After a factory reset the marker keeps reading `reset` while SoundTap stays installed, however
  long and whatever the owner sets up since. At the next install from stock only what SoundTap
  lacks is taken: stock's name over a default name, stock's presets when no preset was ever
  stored, stock's networks when `wifi.conf` names none.
- After a SoundTap factory reset stock's files, the networks stock saved among them, stay on
  `/mnt/nv` until Bose's own factory reset; no API serves them.
- An ST20 installed from stock shows its clock, in stock's zone, without the settings first being
  opened in a browser ([ADR 0111](0111-st20-standby-clock.md)).
- The take-over is a row of the release checklist in
  [`docs/hardware/hardware-test.md`](../hardware/hardware-test.md#release-checklist-per-model).

## Code

- `os/installer/module/installer.c`: `stock_wifi_key` and the `--stock-wifi-key` self-test.
  `end_reset` and the `--end-reset` self-test.
- `app/cmd/soundtapd/stock_wifi.go`: `adoptStockWifi`, `readStockNetworks`,
  `decryptStockPassphrase`, and `adoptStockBCOWifi` for the ST20 with its retry bounds.
- `app/internal/bco/stockprofile.go`: `ReadStockProfile`, the settings log walk and
  `stockLayout9423`; `ErrStockProfileNotImportable` marks the definitive answer.
- `app/cmd/soundtapd/stock_takeover.go`: `readStockDeviceName`, `readStockPresets`, `stockClock`,
  `takeStockClock` and `markStockTaken`; `stockResetMarker`, what a factory reset leaves.
- `app/cmd/soundtapd/stock_radiobrowser.go`: `recordPendingStockPresets` and `stockLookups`,
  the lookups of stock's Radio Browser presets; `app/cmd/soundtapd/stock_byname.go`:
  `takeOverByName`, `tuneInMatch` and `radioBrowserMatch`, the search by name;
  `app/internal/radiobrowser`: the client; `app/internal/tunein`: TuneIn's search;
  `app/internal/wifi/regulatory.go`: `ManufacturingCountry`.
- `app/internal/speakerstate/backend_presets.go`: `StorePresetIfEmpty`.
