# State on `/mnt/nv`

`/mnt/nv` is the speaker's persistent volume (`mtd10`, `ubi1:persistent_volume`). Updates and
the slot switch leave it alone, so every build reads what the one before it wrote. From 1.0.0
on, a format change to any file below that holds user state ships a migration and a test that
loads the previous release's file ([ADR 0120](../decisions/0120-on-box-state-migrates.md)).
A PR that adds a file here or changes a format updates this page.

**Kind** says what a lost or unread file costs. *User* state must survive every update: it has
a fixture in `app/testdata/nv-<release>/` that the tests load. *Machine* state, logs and caches
may be dropped by a new build, which must still start with the old file in place. *Other*
files belong to another program, which reads its own format.

**Version** says whether the file carries a format version. JSON loaders generally ignore
unknown fields and give absent fields their zero value; this does not guarantee acceptance
of a different file shape or malformed data. The table records important failure behaviour.
The six JSON stores below (settings, presets, favorites, podcasts, scenes, recent) open by one rule
(`app/internal/atomicjson`): only a missing file starts from defaults. Any other read error
(EIO, EACCES, a directory in its place) leaves the store on defaults in memory and read-only,
logged once at error level, so no save replaces a file that may still be intact; malformed
JSON is moved aside before anything is written. The support bundle (`/api/debug`, "on-box
stores") has a line per store, `/api/health` warns of each store that did not read at this start, which
*What's wrong?* shows as a fault (settings from a newer build excepted), and a factory reset removes the `.corrupt` copies with the rest.
A file soundtapd replaces atomically (`atomicjson`) is first written as a temporary
`.<name>.tmp-<digits>` beside it and then renamed; a temporary file a power cut left behind is removed at the next start, before anything is
written, from soundtapd's home, the volume root, `soundtap/snapserver` and `soundtap/codec`.
Before 1.0.0, fixture files describe the current development format; the 1.0.0 tag freezes
them ([ADR 0120](../decisions/0120-on-box-state-migrates.md)).

**Ownership.** soundtapd runs as the user `soundtapd`
([ADR 0066](../decisions/0066-production-hardening.md)). `/mnt/nv` is root's, group `soundtapd`,
mode 1775: soundtapd creates and replaces its own files there (`wifi.conf`, `.good`, `.known`)
and cannot remove anyone else's. `/mnt/nv/soundtap` and everything in it is soundtapd's but
the boot logs, `spotify/` is librespot's user's (`spotify:audio`), `bluetooth/` and `bluealsa/`
stay root's, and so do the files only the init script writes (`soundtap-clock`, the boot and
network-failure traces, `current-boot.log` and `previous-boot*.log`). Every earlier build left
all of it root's: at every boot `migrate_nv_owner` in the init script hands soundtapd and
librespot what is not theirs yet, so the first boot after the update chowns the old files and
later boots change nothing. Ownership is no format: no file changes.

## `/mnt/nv/soundtap`: soundtapd's home

| File | Kind | Owner (writes / reads) | Format | Version |
| --- | --- | --- | --- | --- |
| `presets.json.settings` | User | `app/internal/settings` | JSON object: name, source names, language, MQTT, audio, display, the alarms (`alarms`, and the first one on a preset again as `alarm`, which older builds read; [ADR 0147](../decisions/0147-several-alarms-each-with-its-own-sound.md)), multiroom, integrations, channel, AUX name, and the crash report opt-in with the last 32 crashes reported or dismissed (`crashReports`, absent while it was never on; [ADR 0126](../decisions/0126-opt-in-crash-reports-without-a-server.md)). A corrupt file goes to `.corrupt` and `.corrupt.1`; a newer schema stays in place and is read-only until a reset; an unreadable file is read-only | `schemaVersion`, with a migrations list |
| `presets.json` | User | `app/internal/store` | JSON array of presets (slot 1..6, station or source/type/location, name, logo). Malformed JSON goes to `.corrupt` and `.corrupt.1`; an unreadable file stays in place and the store starts empty and read-only | none |
| `favorites.json` | User | `app/internal/favorites` | JSON array: source, name, location, art. The list offers one favorite, the first; adding one through the API makes the list that one alone, and removing it empties the list. A longer list (saved before, or hand-edited) loads whole and unchanged; the next add, or removal of the first, leaves it at one or none. Malformed JSON goes to `.corrupt` and `.corrupt.1`; an unreadable file is read-only | none |
| `podcasts.json` | User | `app/internal/podcasts` | JSON object. `shows`: feed, name, art, when it was followed or unfollowed (`updated`, ms) and `gone` for one no longer followed, with `moved`, the address it went to, when its feed moved (`itunes:new-feed-url`), at most 50 of each. `progress`: per episode feed and id, position and length, `done`, `updated`, and while unfinished its title, show, art and address, at most 200. Of an unfollowed show, the places left before the unfollow and every heard marker go, unless a preset, an alarm or a scene of the speaker starts the show. The whole household's: each speaker keeps a copy and the newest change wins ([ADR 0148](../decisions/0148-podcasts-by-feed-on-every-speaker.md)). Written on follow, pause, stop and every 10 minutes of playing. Malformed JSON goes to `.corrupt` and `.corrupt.1`; an unreadable file is read-only | none |
| `scenes.json` | User | `app/internal/scenes` | JSON array of records, oldest scene first: `id`, `rev` (the newest wins between speakers) and `scene` (name, what plays, and the speakers with a volume each), which is absent for a deleted one. At most 64 scenes and the last 100 deletions. Every speaker keeps the whole list, and gets what it lost back from another one ([ADR 0149](../decisions/0149-scenes-on-every-speaker.md)). Written only when a scene changes. Malformed JSON goes to `.corrupt` and `.corrupt.1`; an unreadable file is read-only | none |
| `recent.json` | User | `app/internal/recent` | JSON array, newest first: source, name, location, art, `stoppedAt` (RFC 3339); at most 50. Longer lists are truncated in memory. Malformed JSON goes to `.corrupt` and `.corrupt.1`; an unreadable file is read-only | none |
| `tunein-streams.json` | Machine | `app/internal/player/streams.go` | JSON object by station location: `urls` (the stream list TuneIn last gave) and `at` (RFC 3339). Written only when a list changes; stations not resolved for 60 days are dropped. Used when TuneIn does not answer. Unreadable files load as empty. A factory reset removes it | none: new in this version, older versions ignore it |
| `outputs.json` | User | `app/internal/outputs` | JSON object, `devices`: the AirPlay speakers of other makers and the Cast devices this speaker plays on ([ADR 0152](../decisions/0152-outputs-of-another-kind.md), [ADR 0153](../decisions/0153-cast-devices-as-outputs.md)), and the Bluetooth speakers ([ADR 0154](../decisions/0154-bluetooth-speakers-as-outputs.md)), each with `id`, `kind` (`airplay`, `cast` or `bluetooth`), `name`, `addr` (where it was switched on; a search that finds it elsewhere does not change it; none for `bluetooth`), `authSetup`, `airPlay2` (the receiver plays AirPlay 2, from its features; absent in an older file, which reads as false until a search; a search that finds it changed has a session opened the other way opened again, and after a failed search one is made every round while sound flows until one goes through, [ADR 0159](../decisions/0159-airplay-2-receivers-as-outputs.md)), `on` (not followed at start in 1.0, `OffAtStart`: every output starts off), `percent`, `muted` and `delayMs`. At most 32 are read back; an entry this code could not have written is left out. Written at most once a second, and only after a change. Malformed JSON goes to `.corrupt` and `.corrupt.1`; an unreadable file loads as empty and is not written over until a start reads it. A factory reset removes it | none: new in this version, older versions ignore it |
| `bt-outputs` | Machine | soundtapd (`app/cmd/soundtapd/outputs.go`) writes it; bt.sh and bt-ctl.sh read it | The device addresses of the kept Bluetooth outputs ([ADR 0154](../decisions/0154-bluetooth-speakers-as-outputs.md)), one a line, mode 0644; absent when there are none. soundtapd writes it again from `outputs.json` at every start. While it names a device, bt.sh runs bluez-alsa with the A2DP source role, and the phone code in both scripts leaves those devices alone. Lost: rewritten at the next start | none: new in this version, older versions ignore it |
| `multiroom-server` | User | `app/internal/multiroom` owns the follow state through `Group` (ADR 0122); `snapclientArgs` in `app/cmd/soundtapd` reads line 1 | Two lines: the leader's address, then its device id. Absent: this speaker serves itself | none |
| `multiroom-leading` | Machine | `app/internal/web` (`multiroom_leader.go`) writes it when a follower asks to listen or another speaker takes its invite to follow, and removes it when no follower is left or this speaker follows another | Presence; an empty file. A speaker that led before a restart counts as leading for 45 s, until its followers ask again, so it does not follow another speaker meanwhile. A factory reset removes it | none |
| `paired-clients.json` | User | `app/internal/web` (`pair.go`), `/api/pair` | JSON array of the paired API clients, at most 8: `id`, `name`, `sha256` (of the token; the token itself is never stored), `created` and `lastUsed` (RFC 3339, written back at most once a minute). Malformed JSON goes to `.corrupt` and `.corrupt.1` and the list starts empty; an unreadable file is read-only and no token passes. A factory reset removes it | none |
| `bar-source`, `bar-audio-mode`, `bar-cec-mode`, `bar-hdmi-input` | User (ST300) | soundtapd (`internal/lpm/state.go`) | One decimal number: the processor's source, audio mode, CEC mode, HDMI input button | none |
| `bar-lip-sync` | Machine (ST300) | soundtapd (`internal/lpm/state.go`) writes the lip-sync delay it sent or the processor last reported | One decimal number, in ms. The processor keeps the delay itself and reports it only when its source changes; the file shows the last one until then. Lost: no delay is shown until the next report | none |
| `lpm-reboot` | Machine (ST300) | soundtapd (`internal/lpm/recovery.go`) | JSON: when soundtapd last rebooted the bar (op `0x08`) and why (`why`: the processor gave the module up, or refused its source), how long the processor had been silent, whether it had talked, and whether it answered after. Written and synced before the frame goes out, never on the volatile fallback; another reboot waits an hour and an answer, so an unanswered mark blocks reboots until the owner power-cycles the bar. Malformed JSON is moved aside and that run sends none. Lost: the next silence may reboot the bar again | none: new in this version, older versions ignore it |
| `lpm-resume` | Machine (SoundTouch 300 only, not the Lifestyle 600/650) | soundtapd (`internal/lpm/recovery.go`) | JSON: what played (preset slot, or source, location and name; for a podcast also its feed, its episode and how far it was, in nanoseconds), its volume, the wall time, the processor's `0x51` answers and, while an alarm rings, that alarm's run (`alarm`, written and read by `internal/web/alarm_reboot.go` alone: its id, the minute it went off for and when, the owner's level to give back, the alarm's level and the speaker's, whether the speaker still played the source the alarm started, and the soft start still to go) and, while a sleep timer runs, its minutes and what is left of it (`sleepMinutes`, `sleepLeft` in nanoseconds), written and synced just before the refusal path's bar reboot (op `0x08`). When the processor is back after that reboot, the next run logs it and removes it (it does not play when the removal fails), and once NTP has set the clock plays it again if `lpm-reboot` is that refusal reboot's, it is under 3 minutes old, nothing plays and the volume is unchanged, holding the firmware operation lock while it starts. A sleep timer in it goes on with what was left once that plays; one that ran out since plays nothing, alarm included. The processor gets the level before the activation and the mixer stays silent for 6 s. With an alarm's run the volume is not compared, as the settings file's level is up to 10 s behind an alarm that turns itself up: the alarm sets its own level again, what it played starts again, and the run goes on (the soft start; the owner's level back on standby; the tone when nothing plays after 45 s, or at once when it could not be started, only if the speaker still played the alarm's own source and the alarm went off within the last hour). An alarm's run waits 1 minute for NTP, not 3, and then goes on without a clock, its age unchecked: a speaker without internet gets no clock, and that is when the tone has to wake. Once NTP has set the clock, and under the same 3 minutes, an alarm whose minute came since the intent was written goes off late; without a clock none does, as alarms never go off on a clock that is not set. Removed when the reboot does not go out, and at the processor's first answer of a run that is not after a reboot. A file that does not parse or has no time is removed. Lost: the bar comes back in standby, as before | none: new in this version, older versions ignore it |
| `selftest.json` | Machine | `app/internal/web` (`selftest.go`), `GET /api/selftest` | JSON object: `version` (the release it was run on), `at` (RFC 3339), `checks` (each `id` and `status`) and `seen` (true from the start: an older app showed an unseen one as a notice) ([ADR 0158](../decisions/0158-self-test-after-an-update.md)). Written once per version, a few minutes into its first confirmed boot; the next version replaces it. Unreadable or malformed reads as no self-test. A factory reset removes it | none: new in this version, older versions ignore it |
| `stock-wifi-key` | Machine, read once | the installer writes it on a first install from stock; soundtapd (`stock_wifi.go`) reads it at its first start and removes it either way | The AES-256 key and CBC IV taken from stock's network manager, to read stock's saved networks into `wifi.conf` | none |
| `firmware-pending.json` | Machine, read across the update | `app/internal/web/firmware` writes it before the reboot; `app/internal/install` reads it after | JSON: target slot, package size, kernel hash, models | none |
| `.stock-imported` | User | soundtapd (`stock_takeover.go`) writes it when it has taken stock's name, presets and clock over (the first start after an install from stock) or presets stock changed since; a factory reset rewrites it with `reset` as its first line (temp file, fsync, rename); the installer (`end_reset` in `installer.c`), which runs under Bose's software, removes one that starts with that line | One line `slot sum` for each preset of stock's `Presets.xml` that SoundTap takes over (the SHA-256 of its source, location and name), `none` for no such preset; an empty file, from earlier builds, only gets this content at the next start. After a factory reset the first line is `reset`, followed by those same lines as stock's `Presets.xml` reads at the reset: nothing of stock's is taken over at any start until the next install from stock removes the file, and the start after that takes everything over again. Presence keeps stock's name and presets out. At a later start the slots whose sum differs from stock's `Presets.xml` now (stock ran again after a return to Bose and the owner changed presets there) are replaced by stock's, the other slots, the name and the clock stay; nothing is deleted when stock holds no preset to take over. Lost: the next start takes stock's name and presets over again | An empty file still reads. Builds before the `reset` line (up to 0.1.0-alpha.19) skip that line and compare the lines after it: on a rollback or downgrade after a factory reset they take nothing over while stock's presets are as they were at the reset, and leave the file as it is, so the reset still counts at the next install from stock; such a build never took the reset for one, and after a return to Bose's software it takes over only the presets changed there |
| `stock-presets-pending.json` | Machine, read across starts | soundtapd (`stock_radiobrowser.go`) writes it on the first start after an install from stock and works it off in the background; a factory reset removes it | JSON object: `version` (1) and `presets`, each `slot`, `uuid` (a Radio Browser station), `name`, `logo` and `firstSeen` (RFC 3339, absent until NTP has set the clock): stock's Radio Browser presets waiting for their stream address ([ADR 0129](../decisions/0129-first-install-keeps-settings.md)). Entries go as they are stored, dropped or given up after 7 days, and the file with the last one. A file that does not parse, or has no or an older version, is logged and removed; a newer version is left alone. Lost: those presets are not taken over | `version` |
| `multiroom-enabled` | User | `app/internal/web`; the init script tests for it | Presence; content `enabled` is ignored | none |
| `trial-approved` | User | soundtapd (`owner_trial.go`), on a model nobody has tested ([ADR 0146](../decisions/0146-untested-models-in-the-ordinary-package.md)), when its owner approved SoundTap there. It is about this speaker: later updates confirm without asking, and a factory reset and a return to Bose leave it | Presence; content `approved` is ignored | none |
| `hostname` | Machine | soundtapd writes it from the name at every start; the init script reads it; a factory reset removes it | One line, a DNS label | none |
| `st20-eth0` | Machine (ST20) | Written by hand from stock's address; the init script and `app/internal/bco` read it | One line: `ADDR/PREFIX GATEWAY [DNS]` | none |
| `codec/` | Machine, must not be lost | The init script copies the speaker's own codec script out of the slot it was installed from ([ADR 0012](../decisions/0012-single-dac-writer.md)) | The speaker's own codec script, kept byte for byte | none |
| `soundtapd.override` (`.gz`, `.base`, `.trial`, `.fails`) | Machine | the init script | Left by the soundtapd upload, which SoundTap no longer has; the init script removes them at boot. | none: older versions ignore it |
| `bco-image` | Machine (ST20) | `app/internal/bco` (`autoinstall.go`) | One line: the BCO image's SHA-256, then the attempt count, ` dead` after the loader refused the app once (written once more), ` written` once the BCO bootloader confirmed the write but the app did not come up (not written again on a trial boot), or ` ok` once installed. A bare hash suppresses retries after an attempted install; ` ok` also checks that SoundTap's app still runs. Lost: the bundled image is attempted again, which may write BCO flash. Without persistent storage (`/mnt/nv` is the tmpfs) nothing is installed: the marker would be lost at every boot | none |
| `snapserver/` | Other | snapserver | snapserver's clients and groups; snapserver writes /run/soundtap/snapserver, soundtapd copies it here when more than lastSeen changes | — |
| `current-boot.log`, `previous-boot.log`, `previous-boot.1.log`, `previous-boot.2.log` | Log | The init script; the health page reads them; a factory reset removes them, and empties the RAM log (`/tmp/soundtap.log`, and syslogd's rotated `.0` before it) the init script copies the end of into `current-boot.log` | Text, 32 KiB each | — |
| `panic.log`, `last-boot/`, `last-boot.new/` | Log | soundtapd; a factory reset removes them | Text: the last crash, and how the last boot ended (`last-boot.new/` only while it is replaced) | — |

Names nothing writes any more: `api-token`, `.sessions`, `plugins` (a factory reset removes
them), `allow-unsigned` (it switched on unsigned uploads on an alpha image; every start removes
it, `removeRetiredFiles` in `app/cmd/soundtapd`, tested against the previous release's set in
`retired_test.go`; [ADR 0048](../decisions/0048-signed-updates.md)) and `.version`, `.attempts`,
`.gaveup` (the diagnostics page shows them if present).

Not on `/mnt/nv`: earlier builds left entries in the U-Boot environment that nothing reads
any more: an owner's signing key from before 0.1.0 (`soundtap_owner_key`), the ReTouch
development builds' boot diagnostics (`retouch_*`, `r_*`) and the development U-Boots'
network-console probe settings. Every environment write soundtapd makes anyway removes them
(`retiredEnvKeys` in `app/internal/flash`), and SoundTap's U-Boot drops them at every boot,
so its next save leaves them out too (`rt_env_retired`, the same list).

The [BCO install marker](../../app/internal/bco/autoinstall.go) is not a disposable cache: it
also decides whether a flash is attempted, so deleting it can cause another hardware write.

## `/mnt/nv`

| File | Kind | Owner (writes / reads) | Format | Version |
| --- | --- | --- | --- | --- |
| `wifi.conf` | User | soundtapd: the Wi-Fi manager (`app/internal/wifi`) reads it and rewrites it when another saved network joined; written on setup, on adopting stock's network and on a factory reset (empty, so no built-in network is used); the installer removes one that names no network when it ends a factory reset (`end_reset`, see `.stock-imported`), so the first boot takes stock's networks over | `SSID_B64=`, `PSK_B64=` (empty: open network), optional `PSK_HEX=` lines; optional `SECURITY=wep`, `PSK_B64` then holding the WEP key as typed, and `WEP_KEYIDX=` (1 to 3) for a WEP key at another index than 0 (ADR 0136; a file without them reads as before, its WEP key at index 0). A file that names no network has an empty `SSID_B64=` line. One that is damaged (empty, cut off, a network that does not decode, unreadable or gone) while `wifi.conf.good` or `wifi.conf.known` holds a network goes to `wifi.conf.corrupt` and `.corrupt.1`, and the network that worked last is written in its place; a factory reset removes those copies | none |
| `wifi.conf.good` | User | soundtapd's Wi-Fi manager | A copy of the last `wifi.conf` that joined | none |
| `wifi.conf.known` | User | soundtapd's Wi-Fi manager; the API lists and forgets entries; written with every network stock saved on adopting stock's networks | Up to 5 lines, newest first: `SSID_B64 PSK_B64\|- PSK_HEX\|-`, then `wep` for a WEP network and, for a WEP key at another index than 0, that index (ADR 0136) | none |
| `ir.map` | User, written by hand | soundtapd (`internal/hw/ir.go`) | `code = ACTION` lines, code decimal or `0x` hex, `#` comments | none |
| `buttons.map` | User, written by hand | soundtapd (`internal/hw/keymap.go`) | `index = ACTION` lines, `#` comments | none |
| `ntp-servers` | User, written by hand | `clock.sh` | NTP host names or addresses separated by white space, `#` comments. Asked after the DHCP lease's servers, instead of the default; a word that is not a name or an address is ignored. Absent or without a name: the default | none |
| `soundtap-clock` | Machine | The init script | Seconds since 1970, one line. Lost: the clock waits for NTP | none |
| `charger_active_level` | Other (Portable) | Stock's file; soundtapd reads it (`cmd/soundtapd/battery.go`) and never writes or removes it | One character, `1` or `0`: the charge enable's active level. Anything but `0`, or no file, means active high ([portable](../hardware/portable/README.md)) | none |
| `model` | Machine | Read by the init script, written by nothing in SoundTap | A model name; one that conflicts with the hardware is logged and ignored | none |
| `soundtap-boot.log` | Log | The init script, and soundtapd through its group: a Wi-Fi join and the reboot of an ST20 trial boot; a factory reset removes it (through soundtap-root, whose file it is; soundtapd's own when it made it again before the next boot, which gives it back to root) | Text, one line per mark; trimmed to its last 32 KiB at boot once past 64 KiB, and a Wi-Fi join adds nothing once it reaches 64 KiB | — |
| `soundtap-netfail.log` | Log | The init script; a factory reset removes it (through soundtap-root, whose file it is) | Text | — |
| `soundtap-installer.log` | Log | The installer module, during an install from Bose's software (`os/installer/module/swupdate.c`); read from a NAND backup or SoundTap's support archive; a factory reset removes it (through soundtap-root, whose file it is) | Text, the installer's lines appended and each synced, so a failed install that Bose's updater rebooted still says which phase stopped; it starts over once past 64 KiB | — |
| `bluetooth/`, `bluealsa/` | Other | BlueZ (pairings), bluealsa (volumes per device) | Theirs | — |
| `spotify/` | Other | librespot (`system/credentials.json`, `cache/`) | Theirs | — |
| `dropbear/` | Other, alpha only | `ssh.sh`, Dropbear | The host key | — |
| `BoseApp-Persistence/1/` | Other | Bose's software; soundtapd reads the name, presets, Wi-Fi and, on the ST20, the clock (`ClockDisplay.xml`, with `/mnt/nv/localtime`) once after an install from stock; a factory reset keeps it for the way back to Bose ([ADR 0129](../decisions/0129-first-install-keeps-settings.md)) | Stock's XML; never written | — |

The support bundle ([`redact.go`](../../app/internal/web/redact.go)) reads `wifi.conf`,
`wifi.conf.good`, `wifi.conf.known`, a `wifi.conf.corrupt` copy, `spotify/*/credentials.json` and `soundtap/api-token`
only to learn the values it must remove, and never copies them into the bundle.

## Fixtures and the update matrix

`app/testdata/nv-<release>/` is a copy of `/mnt/nv` as that release leaves it, with obviously
fake values (`example.com`, `home`/`homepass1`, no real address, serial or password).
[`nvstate_test.go`](../../app/cmd/soundtapd/nvstate_test.go) runs it through the loaders
soundtapd opens at boot:

- **N-1 to N.** Every set is copied to a temporary `/mnt/nv` and loaded; every value must come
  back, no loader may report an error or leave a `.corrupt` copy, and what this build then
  saves must load again (`TestNVFixturesLoadWithoutLoss`).
- **N to N-1.** A rollback runs the older build on newer files. The test gives the newest set
  a field only a later build knows and the settings a schema one past `SchemaVersion`: every
  known value still loads, opening changes no file, and the settings refuse writes
  (`TestNVRollbackLeavesNewerFilesInPlace`).
- **The list.** `nvFiles` in the test names every file the tables above list. User state
  needs a fixture in the newest set; any other name needs either a fixture or a reason
  (another program's format, a log, stock bytes, a test elsewhere). A name in the tables but
  not in `nvFiles`, a listed fixture that is missing, or an unlisted file in the set fails
  `TestNVEveryListedFileHasAFixture`.

To add a file: add its row here, its line to `nvFiles`, a fixture written by its own writer
(add the write to `writeNV` and run `go test ./cmd/soundtapd -run TestNVFormats -update-nv`
before 0.1.0; write a hand-written file such as `ir.map` yourself) and a check in `loadNV`.
`multiroom-server` is checked in `app/internal/web/nvstate_test.go` and the Wi-Fi files
through the Wi-Fi manager in `app/internal/wifi/manager_internal_test.go`.

For a release that changes a format: copy the newest set to `nv-<new release>/`, change
`nvCurrent` to it, regenerate it with `-update-nv`, and leave the older set as it is. Both
sets then load in every later build. A released set is never edited
([ADR 0120](../decisions/0120-on-box-state-migrates.md)).
