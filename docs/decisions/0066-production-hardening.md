# 0066. Production hardening: read-only root, inbound filter, unprivileged daemons, bounded logs

Status: accepted — 2026-10-21, revised 2026-11-28 and 2026-12-24

## Context

A speaker sits on a home LAN next to phones, TVs and whatever else is there, and everything it
listens on is reachable by all of them. The daemons that parse what the LAN sends are the most
exposed code SoundTap ships, and none of them is SoundTap's own: shairport-sync, librespot, snapclient and
snapserver, nqptp, and ffmpeg (radio and announcement URLs anyone on the LAN can set). Running
them as root makes a bug in any of them root on the speaker, with write access to `/mnt/nv` and
the boot slots. The same holds for soundtapd, which parses every request on port 80. A writable
root filesystem lets any root process change the image that boots next time.

The speaker has little RAM and a small `/run` and `/tmp`, so a log that grows without a bound,
or a child that floods its output, pushes everything else out. Persistent NAND wears with every
write.

## Decision

### `/` stays read-only; boot-time files live under `/run`

Every kernel command line mounts the root UBIFS `ro`, and the init script never remounts it.
Files the boot generates go to `/run/soundtap`: the image ships `/etc/asound.conf` as a link to
`/run/soundtap/asound.conf`, and snapserver reads its configuration from there. `/var/lib/bluetooth`
is a link to `/mnt/nv/bluetooth` made at image build time. The regional wl18xx configuration is
picked by a link under `/run/soundtap-root/firmware`, root's, which the kernel's firmware loader
searches first ([ADR 0047](0047-wilink8-firmware-and-conf.md)); the image's own `wl18xx-conf.bin`
stays a valid default.

### A production image filters inbound traffic, default deny

A production image loads `os/board/rootfs/firewall.nft` with nftables as its first sysinit step,
before the USB gadget brings up the first interface. It is one `inet` table, so the same rules
hold for IPv4 and IPv6 ([ADR 0134](0134-ipv6-on-the-speaker.md)). Policy drop on input; accepted
are established and related traffic, loopback, basic ICMP and ICMPv6, IPv6 neighbour discovery
and router advertisements from the link itself (hop limit 255), multicast listener queries from a
link-local router, and, from hosts on the speaker's own subnets only, as on stock: TCP 80 (soundtapd), 7000 (shairport-sync), 1704 (snapserver, to
followers soundtapd lets in), UDP 5353 (avahi), 1900 (SSDP), 319 and 320 (nqptp), and the kernel's
ephemeral range 32768–60999, where AirPlay 2 and librespot's zeroconf pick their ports. On the
setup interface `wlan1` only, DHCP and DNS also answer. Outbound traffic is not filtered. An
output chain only marks the Snapcast stream (TCP source port 1704) DSCP AF41, as stock marks its
group audio, so Wi-Fi sends it in the video queue; it drops nothing. Alpha loads no ruleset, so
the filter is proven on the production candidate only, without a shell: its
state, a hash of its rules and the subnets below in `GET /api/health`, and the subnets also in the
support bundle.

The own subnets are the set `lan_nets`, kept by `/opt/soundtap/lan-allow.sh`: every way an
interface gets an address (the DHCP hook, the setup access point, the ST20's static `eth0`) adds
its subnet and removes it again, and refuses one wider than /8, which no LAN is. For IPv6 they are the set `lan_nets6`, interface and prefix
together (`fe80::/10` and each SLAAC prefix of `eth0`, `wlan0` and `wlan1`, none wider than /48),
which soundtapd keeps (`internal/lanfilter`), since the kernel configures those addresses without
a hook. Snapcast followers are `snap_followers` and `snap_followers6`, and port 1704 wants a
follower in both sets: soundtapd adds only a LAN address (private, link-local or on one of the
speaker's own prefixes), and for an invite only once the invited speaker has answered, at the
addresses its name resolved to when every one of them was a LAN peer's. The one fixed exception
is the ST20 BCO bootloader's TFTP replies from 192.168.1.100, accepted only on the link a BCO
flash names `bcoboot0` and addresses itself; when that rename fails the replies are dropped and
the flash goes on over XMODEM. The kernel
builds nf_tables, its inet family and connection tracking in, because the image loads no
modules; without a ruleset no hook is registered.

A failing `nft -f` does not stop the boot: the speaker comes up unfiltered rather than not at
all, and says so. soundtapd lists the input chain with a bounded, read-only `nft` run at start and
at most once a minute; on a production image without the chain or its default drop it logs an
error and `GET /api/health` says `"firewall": "missing"`. With the filter loaded the support bundle
(`GET /api/debug`, behind the key on the speaker) lists `lan_nets` under it, read with one more
bounded `nft list set`: the bench compares it with the speaker's address. `GET /api/health`, open
to the subnets it then names, carries the same list and a SHA-256 of
`nft -s -t list ruleset` (no counters, no set elements), cached for a minute. `lan_nets6` stays out
of the bundle, which is meant for a public issue and would carry the household's IPv6 prefix.

### Media daemons run as their own users

`os/board/rootfs/users.txt` creates `airplay`, `spotify`, `snapcast`, `radio` and `ptp`, with no
password and no shell. The first four have `audio` as their only group, the one group that may
write the source bus FIFO; `ptp` has no audio access. soundtapd starts shairport-sync as
`airplay`, librespot as `spotify`, snapclient and snapserver as `snapcast`, every ffmpeg as
`radio`, and nqptp as `ptp` with one ambient capability, `CAP_NET_BIND_SERVICE`, for UDP 319 and
320. None of them opens the sound card: they write the source bus, and soundtapd's Mixer is the
card's only writer ([ADR 0012](0012-single-dac-writer.md)); the card's nodes are group
`soundtapd`'s, not `audio`'s. soundtapd hands each daemon the state it must write before
starting it. When a user is missing the daemon does not
start: falling back to root would silently undo this decision.

bt.sh starts bluealsa and bluealsa-aplay as the user `bluealsa`, primary group `audio` (the source
bus), through BusyBox `setuidgid`, and gives it `/mnt/nv/bluealsa` (its per-phone volumes) before
each start; `os/overlay/etc/dbus-1/system.d/bluealsa-user.conf` lets that user own `org.bluealsa`
and call BlueZ, which bluez-alsa's own policy allows only root. They decode what a phone sends,
so they get no capability. bluealsa-aplay runs with `--volume=none`: the phone's volume reaches the
amplifier through `/api/volume`, and without it bluealsa-aplay looks for a `Master` control on
card 0 to set behind soundtapd's back ([ADR 0012](0012-single-dac-writer.md)). Two stay root. bluetoothd needs
`CAP_NET_ADMIN` and `CAP_NET_BIND_SERVICE` for the adapter's management socket and its L2CAP
ports (the two BlueZ's own service file keeps) and writes BlueZ's pairings, which soundtapd's pairing verbs read and clear as root through soundtap-root
(`bt-ctl.sh`); running it as a user would need ambient capabilities from a launcher the shell
does not have. avahi-daemon drops to its own `avahi` user after binding UDP 5353, as upstream
builds it.

bt.sh itself runs as root, started by init, and so do the two watchers it starts beside the
stack: `bluealsa-cli monitor`, for a phone's PCM and its Volume, and `dbus-monitor --system`,
for AVRCP's track and play status. Each only writes event lines into bt.sh's wake FIFO, and bt.sh
kills and restarts both with the stack. `dbus-monitor` stays root: on the system bus it becomes a
monitor through `BecomeMonitor`, which dbus-daemon allows only root and its own user. `bluealsa-cli` could run as
`bluealsa`, but its `volume` writes carry the phone's volume sync, so that move waits for a run
with a phone.

### soundtapd runs as its own user; what needs root goes through soundtap-root

`users.txt` creates `soundtapd` (group `soundtapd`, member of `audio` for the source bus).
`init.d/soundtap` starts `soundtap-root` (`app/cmd/soundtap-root`, in the same Go module) as root, then
soundtapd through `soundtap-root exec-soundtapd`: it drops every capability but six from the
bounding set, switches to the user, raises the six as ambient capabilities (the only kind a binary
without file capabilities keeps across exec as a user other than root) and execs soundtapd in
place, so `soundtapd_loop`'s pid is soundtapd's. soundtapd clears its ambient and inheritable sets on
every thread first thing, so no child inherits a capability, and gives one back per command where a
tool needs it: Go raises it from soundtapd's permitted set into the child's inheritable and ambient
sets between fork and exec.

`CAP_SETUID` and `CAP_SETGID` alone would let code running inside soundtapd call `setuid(0)`. That
gives no capability back (the bounding set holds the six), but user 0 owns `/dev/mtd*`,
`/proc/sys/kernel/core_pattern`, soundtap-root's socket and every file of root's, which is all the
NAND contract rests on. So `soundtap-root exec-soundtapd`, once it has dropped to soundtapd's user
and capabilities and before it execs soundtapd, sets `no_new_privs` and installs a seccomp filter
on all its threads (`childproc.DenyRoot` in `childproc.ExecAs`). soundtapd is born with it, every
child inherits it and nothing can take it off again. The filter answers `EPERM` to:

- `setuid`, `setreuid`, `setresuid`, `setfsuid`, `setgid`, `setregid`, `setresgid` and `setfsgid`
  when one of their ids is 0. It reads the 32 bits of an argument the kernel reads, so `-1` ("leave
  this id") and every other id pass: starting a daemon as its user is unchanged.
- `setgroups` with any list but the empty one. A filter sees the list's length, not its contents,
  and the empty list is all `childproc.RunAs` asks for; soundtapd's own groups were set by
  soundtap-root before the exec.
- the 16-bit forms of all nine on 32-bit ARM (`setuid` beside `setuid32`), whatever they ask: the
  kernel reads only 16 bits of their ids, and Go and musl call the `*32` forms.

A call made through another architecture's call table kills the process; the kernel has none
(`OABI_COMPAT` is off: on 32-bit ARM the kernel offers `SECCOMP_FILTER` only without it, so the
one line that requires the filter covers both). On amd64, where only tests and a development run
are, an x32 call number is answered `EPERM` whatever the call. The table of call numbers is per architecture (`arm` for the speaker,
`amd64` and `arm64` for the tests and a development run, `386` for the tests' 32-bit run), and a
test reads it against the kernel's own list. The kernel must have `CONFIG_SECCOMP_FILTER`, and no user namespaces
(`CONFIG_NAMESPACES` off), the other way to an id 0; `kernel_config_check.py` holds both.
soundtapd checks at its start that it runs under the filter and logs `seccomp filter on`. When it
does not, it installs the filter itself and logs a warning (`seccomp filter set late`); when that
fails too it logs `no seccomp filter: soundtapd could make itself root again` as an error and runs
on: a speaker that does not start is worse than this wall missing. Either fault is also a warning
in `GET /api/health`, so a boot check and a hardware row see it without a shell.
`soundtapd -deny-root-check`, started as root through `soundtap-root exec-soundtapd`, is the
hardware test's probe: it becomes what the daemon is (the user, the six capabilities, the filter),
says whether it was started with the filter (a soundtap-root older than soundtapd would leave it
to set the filter late, which refuses the same calls), asks for user and group 0 each way, the
16-bit calls on the speaker included, and prints what the kernel answered. It exits 0 only when
the filter was there from the start and every call was refused.
`no_new_privs` also means an exec from soundtapd honours no set-id bit and no file capability;
nothing soundtapd starts has either (BusyBox is built without `FEATURE_SUID`, and the image keeps
no xattrs).

What soundtapd did as root, and where it went:

| Class | What | How now |
| --- | --- | --- |
| (a) permissions, set by init every boot | `/dev/watchdog*`, keypad and buttons (`/dev/input/event*`, `/dev/shelby-keypad`), IR (`/dev/lirc0`, `/dev/ir`), SPI (`/dev/spidev*`: the ST20 panels, the codec loader), `/dev/i2c-*`, `/dev/ttyS0` (the ST20 BCO's and the ST300 processor's serial link), ALSA `/dev/snd/*`, the stock lamps and panel | group `soundtapd`, 0660 |
| | `/dev/mtd*` (readback, `fw_printenv`, the serial, the Wi-Fi calibration) | group `soundtapd`, 0640: read only |
| | the lamps' `brightness` and `trigger`, GPIO `export`/`unexport`, the attributes of every line init exported (amplifier, mute), pstore's records | group or owner `soundtapd` |
| | `/run`, `/run/soundtap`, `/mnt/nv` | root's, group `soundtapd`, 1775: soundtapd adds its own entries (pid files, wpa_supplicant's and hostapd's control directories, `wifi.conf*`) and cannot touch root's. `ntp-servers`, `lan-net.{eth0,wlan0,wlan1}`, `/tmp/resolv.conf` and libubootenv's lock are root's and group-writable, since root's and soundtapd's DHCP both write them; so is the boot trace `/mnt/nv/soundtap-boot.log`, where soundtapd adds a Wi-Fi join and the reboot of an ST20 trial boot; `lan-allow.sh` empties its state instead of removing it |
| | `/mnt/nv/soundtap` (except init's boot logs), and `/run/audio-bin/app`, where soundtapd runs, off root's PATH | soundtapd's |
| | `/mnt/nv/spotify`, `/run/soundtap/spotify` (librespot's), `/run/soundtap/snapserver` (snapcast:soundtapd 2770, so soundtapd seeds and keeps `server.json`) | made and handed over by init; soundtapd no longer chowns |
| | the firmware loader's search path and the WiLink's regional board configuration | init sets the path to `/run/soundtap-root/firmware`, where `soundtap-root wifi-board` links the region's file at boot ([ADR 0047](0047-wilink8-firmware-and-conf.md)); soundtapd writes neither |
| (b) capabilities soundtapd keeps | `CAP_NET_BIND_SERVICE` | :80 |
| | `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE` | raised for its network tools only (`childproc.NetTool`): ip, iw, ifconfig, wpa_supplicant, hostapd, udhcpc, udhcpd, dnsd, nft, ping, `lan-allow.sh`; nqptp keeps `CAP_NET_BIND_SERVICE` as before |
| | `CAP_SETUID`, `CAP_SETGID`, `CAP_KILL` | starting the media daemons and ffmpeg as their users (`childproc.RunAs`) and stopping them; a seccomp filter refuses user and group 0 and a group list (`childproc.DenyRoot`) |
| (c) root, through soundtap-root | NAND erase and writes, ubiformat, the written slot's attach and read-only mount, `fw_setenv`, reboot, U-Boot's boot count in RTC SCRATCH2 (`/dev/mem`), the BCO's supply switch (`/dev/mem`), `sethostname`, exporting a GPIO line, `init.d/soundtap sync-clock` (the clock and `/mnt/nv/soundtap-clock`), `bt-ctl.sh` (BlueZ's pairing files), removing Spotify's stored login (Disconnect Spotify), removing and recreating Spotify's and BlueZ's state in a factory reset, and removing the init script's logs there | the requests below |

Not kept: `CAP_SYS_TIME`, `CAP_SYS_BOOT`, `CAP_SYS_ADMIN`, `CAP_SYS_RAWIO`, `CAP_CHOWN`, `CAP_FOWNER`
and `CAP_DAC_*`: each lets a process write what the NAND contract protects or become root again.
Nothing in soundtapd opens `/dev/mem` any more; init's own `devmem` reads (the boot count at boot,
the SoC MAC) stay in init, as root. The BCO flash keeps its serial link and TFTP in soundtapd and
asks the helper only for the supply switch; nothing of it needs root beyond that.

**soundtap-root** listens on `/run/soundtap-root/sock` (directory root:soundtapd 0750, socket
root:soundtapd 0660) and answers only soundtapd's uid and root (`SO_PEERCRED`). One connection
carries one request: a length-prefixed JSON object with an operation from a fixed list and its
numbers, unknown fields refused, at most 64 KiB, with up to two descriptors (`SCM_RIGHTS`): the
command's input and the operations lock, which the command holds as it did under soundtapd. The
helper never opens a path soundtapd names and runs no shell. Each request is logged.

| Request | Runs | Refused when |
| --- | --- | --- |
| `nand.erase` | `flash_erase /dev/mtdN OFF BLOCKS` | the partition is not an SPL copy, U-Boot, the environment, or the kernel or rootfs of a slot that is not running; the range is not whole erase blocks inside it |
| `nand.write` | `nandwrite [-p] [-s OFF] /dev/mtdN` from the passed file | the partition is not an SPL copy, U-Boot, the environment or the kernel of a slot that is not running; the input is not a regular file or does not fit |
| `nand.block` | `dd` of one erase block of the passed file into a bootloader partition (U-Boot's own half) | not a bootloader partition, not its erase block, not in the input |
| `ubi.format` | `ubiformat /dev/mtdN -f - -S SIZE -s 2048 -y` from the passed stream | not the rootfs of a slot that is not running, or larger than it |
| `ubi.attach`, `ubi.detach` | `ubiattach -m N -d 7 -O 2048`, then its volumes group-readable; `ubidetach -d 7` | as for `ubi.format` |
| `slot.mount`, `slot.umount` | `ubi7:rootfs` read-only on `/run/soundtap-root/verify-rootfs` | — (a fixed place only root writes) |
| `env.set` | `fw_setenv` over a `fw_env.config` the helper writes from the checked copies, with the passed script | a copy is not `NAND.U-Boot-Env` at 0 or `NAND.U-Boot` at the redundant offset, or not an environment size; the script names an entry `flash.EnvKeys` does not |
| `reboot`, `bootcount.read`, `bootcount.clear`, `bco.power` | reboot; read SCRATCH2; clear it; the BCO's supply on or off | — |
| `mcasp.read` | read McASP0's `GBLCTLX` through `/dev/mem`, or answer `idle` when its module is not clocked (an unclocked read faults); read only, so soundtapd can check the codec's clocks keep running (kernel patch 0012) | — |
| `hostname.set` | `sethostname` | not one lowercase DNS label |
| `gpio.export` | export the line and hand its attributes to soundtapd | not one of the keypad, ST20 amplifier and panel lines soundtapd drives |
| `spotify.forget` | `/mnt/nv/spotify/system/credentials.json` removed, without leaving `/mnt/nv`; none there is a success | — |
| `clock.sync`, `bt.ctl`, `nv.reset` | `init.d/soundtap sync-clock`; `bt-ctl.sh VERB`; `/mnt/nv/{spotify,bluetooth,bluealsa}` removed and made again, Spotify's and bluealsa's for their users; `/mnt/nv/soundtap-boot.log`, `/mnt/nv/soundtap-netfail.log` and `/tmp/soundtap.log.0` removed, `/tmp/soundtap.log` emptied (only a regular file with one link, opened without following a link) | a verb bt-ctl.sh does not have |

On a NAND boot whose running slot cannot be told from the command line no slot is writable; a RAM
boot runs neither slot and may write either, as the recovery plan does. The running slot,
`mtd10`-`mtd12` and every partition not named above are never written. soundtapd keeps every
decision of an install (signature, plan, order, readback); the helper holds each step to the NAND
contract. Without the socket in its environment (a development run, the tests, an OS that starts
it as root) soundtapd does every step itself, as before.

Every boot init hands soundtapd what on `/mnt/nv` is not its own yet (`migrate_nv_owner`): the first
boot after the update chowns the state every earlier build left root's
([ADR 0120](0120-on-box-state-migrates.md)); later boots find nothing and write nothing there. The boot trace stays init's and is made
`root:soundtapd` 0664 every boot. No format changes. What soundtapd can make, its own `/mnt/nv/soundtap`
and a path missing from `/mnt/nv` (the boot trace, the saved clock), init reads only as a regular
file, not a link (`nv_file`), and makes a directory there only in place of whatever else is there
(`nv_dir`): a FIFO would hold the boot, and a link would have root read or append to its target.
A file init writes there at boot, such as a write probe or the trimmed trace, is removed first.

### Logs are bounded in RAM, and children are rate-capped

BusyBox `syslogd` owns `/tmp/soundtap.log` and rotates it by rename at 256 KiB with one old copy,
so no line is lost to a trim. Shell writers append to `$LOG`, a FIFO that one supervised
`logger -t soundtap` drains into syslogd. soundtapd logs through `slog` as the default logger,
`http.Server` errors included, at the level in `SOUNDTAP_LOG_LEVEL`. Child output (ffmpeg, aplay,
the supervised players) passes a writer capped at 16 KiB per child per minute that reports what it
dropped; the ST20's BCO LAN log stops at 256 KiB. Nothing routine is logged to `/mnt/nv`: only the
boot trace and the crash trace of [ADR 0052](0052-soundtapd-lifecycle.md) survive a reboot.

Alternatives that lost: iptables (legacy; nftables is what the kernel and Buildroot treat as
current); filtering in alpha too (a test listener that silently does not answer costs more on the
bench than it protects); loading the filter as modules (the image loads none); one shared `media`
user (a hole in one daemon would reach the others' state, Spotify's credentials included);
dropping capabilities as root (uid 0 still owns most files); routine logs on `/mnt/nv` (NAND wear
outweighs keeping them across a reboot). For soundtapd's own user: dropping to it inside soundtapd
(it would parse its arguments and environment as root first); file capabilities on the binary (an
uploaded app would carry none, and the image keeps no xattrs); one capability set wide enough for
NAND and `/dev/mem` (`CAP_SYS_RAWIO` and `CAP_DAC_OVERRIDE` are root in all but name); a generic
run-this-command helper (a hole as wide as root); util-linux `setpriv` (a new package for what
`childproc.ExecAs` does in Go). For the way back to root: securebits (`SECBIT_NOROOT` takes root's
capabilities away, which soundtapd never gets back anyway; it does not stop `setuid(0)`, and it is
the uid that owns the files); starting each daemon through soundtap-root from a fixed list of
(user, program), so that soundtapd holds neither `CAP_SETUID` nor `CAP_SETGID` (closes more, see
the consequences, but moves every daemon start, its pipes and its supervision across the socket;
it is the route to take if the filter ever cannot hold).

## Consequences

- Anything that writes under `/` at boot fails and shows in the log instead of changing the image.
  Any firmware file placed under `/run/soundtap-root/firmware` wins over the image's; only root
  writes there: `soundtap-root wifi-board` links the region's wl18xx configuration at boot, and
  init points the loader at it before it loads the WiLink driver
  ([ADR 0047](0047-wilink8-firmware-and-conf.md)).
- Anything new that listens on a fixed port needs a line in `firewall.nft`, or it works in alpha
  and not in production. Anything that gives an interface an address another way must call
  `lan-allow.sh`; a new interface that serves the LAN over IPv6 goes into `lanfilter`'s list.
  A rule that names an address family (`ip saddr`) needs its IPv6 twin, or IPv6 is refused
  where IPv4 is let in.
- A port forward, routed VLAN or VPN into the home network reaches nothing on the speaker, as on
  stock.
- The ephemeral range stays open to the LAN, so whatever binds there on 0.0.0.0 is reachable;
  pinning it would need fixed ports in shairport-sync's AirPlay 2 channels, which have no such
  option.
- A soundtapd under an attacker's control is no longer root: it cannot write the running slot,
  `mtd10`-`mtd12`, `/mnt/nv` outside its own state, any file of root's, or environment entries it
  does not write itself. It can still write the inactive slot, the bootloaders and the slot
  selection through the helper, as an install does: the helper holds the NAND contract, not the
  package's provenance, which soundtapd checks. Moving the signature check into the helper is the
  next step if that boundary has to hold too.
- That soundtapd, and whatever it starts, cannot become user 0 or group 0 again: the kernel refuses
  the call. Still open to it, by design of the two capabilities: it can become any other user or
  group on the speaker, so a media daemon's state (Spotify's stored login among it) and whatever a
  non-root user or group owns are within its reach; only starting the daemons through soundtap-root
  would close that. `CAP_KILL` lets it signal root's processes. soundtapd is born with the
  filter, so a process of its user that outlived an earlier soundtapd finds no moment at which a
  fresh one can still be made to ask for root. A filter sees calls, not messages: with
  `CAP_SETUID` and `CAP_SETGID` soundtapd may still name user or group 0 as the sender in
  `SCM_CREDENTIALS` on a Unix socket. Nothing on the speaker trusts that (soundtap-root and D-Bus
  read `SO_PEERCRED`, which the kernel fills in); a later service of root's must not either. Root's own processes (init, bt.sh, soundtap-root, bluetoothd) are not
  filtered. And a kernel that refuses the filter leaves a speaker running without it, with an
  error in the log (`/api/debug`) and a warning in `GET /api/health`. A refusal itself leaves no
  line anywhere: the kernel has no audit, so a program gets `EPERM` and says so or not, and a
  call through another architecture's table shows only as a child that ended with
  `signal: bad system call` in soundtapd's log. The two refusals a well-behaved program can meet
  are a 16-bit id call and a group list that is not empty.
- A program soundtapd starts cannot gain anything from a set-id bit or a file capability
  (`no_new_privs`). A new tool that needs a privilege gets a capability from soundtapd
  (`childproc.NetTool`, `KeepCaps`) or a soundtap-root request.
- Root still writes into directories soundtapd may write (`/run/soundtap`, `/mnt/nv`,
  `/mnt/nv/soundtap`, `/run/audio-bin/app`). Where both write they are sticky, and init removes a
  temporary name before it writes one, so a link soundtapd leaves there is not followed.
  `fs.protected_symlinks` covers only world-writable sticky directories; this is the remaining gap.
- A device or root-owned file soundtapd needs is a line in `grant_soundtapd`; a new root step is a
  new helper request with its check and a row in the table above, never a generic one. A new
  environment entry is a new entry in `flash.EnvKeys`.
- A compromised media daemon can write the source bus and its own state, and read what is
  world-readable, but not `/mnt/nv/soundtap`, the boot environment or another daemon's files. A new
  media daemon needs its own user and the same treatment.
- Daemons that log to syslog themselves keep their tag; the shell writers share `soundtap`.

## Code

- `os/board/rootfs/firewall.nft`, `os/overlay/opt/soundtap/lan-allow.sh`,
  `os/board/rootfs/rootfs-overlay/etc/inittab`, `os/board/image/linux.fragment`.
- `app/internal/lanfilter`: `lanfilter.Sync`, which keeps `lan_nets6`.
- `app/internal/multiroom/firewall.go`: `AllowFollower` and its LAN check; `app/internal/web/multiroom_invite.go`:
  `inviteAddrs`; `app/internal/bco/netlink.go`: `nameLevel2`, the BCO flash's `bcoboot0`.
- `app/internal/rootd/server.go`: `ClearLogs`, the factory reset's part of the init script's logs.
- `app/internal/web/firewall.go`: `web.NewFirewallCheck`, `FirewallCheck.Status`,
  `FirewallCheck.LANNets` (the support bundle's `lan subnets` line, `app/internal/web/debug.go`).
- `os/board/rootfs/users.txt`, `os/board/rootfs/post-build.sh` (the `/etc/asound.conf` and
  Bluetooth links, the production ruleset).
- `app/cmd/soundtapd/procs.go`: `procUsers`, `procCaps`, `decoderUser`, `snapclientArgs`;
  `childproc.RunAs`; `app/internal/supervise/supervise.go` (`supervise.Spec`).
- `os/overlay/opt/soundtap/init/early.sh`: syslogd and the log FIFO (`start_logging`); `os/overlay/opt/soundtap/init/user.sh`:
  the log FIFO's group; `os/overlay/opt/soundtap/init/audio-bus.sh`: the bus FIFO's group (`bus_writers`).
- `supervise.ChildLog` (`app/internal/supervise/capwriter.go`); `app/cmd/soundtapd/main.go`
  sets the default logger and level.
- `app/cmd/soundtap-root`; `app/internal/rootd` (`Server`, `Client`, `NewLayout`,
  `CheckEnvScript`); `app/internal/childproc/caps_linux.go` (`ExecAs`, `ClearAmbient`,
  `ClearInheritable`, `NetTool`,
  `SoundtapdCaps`); `app/internal/childproc/seccomp_linux.go` (`DenyRoot`, `idTables`);
  `app/cmd/soundtapd/roothelper.go` (`useRootHelper`, `denyRoot`, `denyRootCheck`); `os/support/kernel_config_check.py`; `flash.EnvKeys`, `flash.ConfirmBootCountVia`,
  `flash.VerifyDir`.
- `os/overlay/opt/soundtap/init/user.sh`: `grant_soundtapd`, `migrate_nv_owner`, `start_root_helper`,
  `mark_network_ready`; `os/overlay/etc/dbus-1/system.d/soundtapd.conf`;
  `os/overlay/opt/soundtap/bt.sh` (`as_bluealsa`) and `os/overlay/etc/dbus-1/system.d/bluealsa-user.conf`;
  `os/package/soundtapd/soundtapd.mk` builds soundtap-root.
- `os/support/rootfs_check.py`: fails a rootfs whose init remounts `/` read-write or starts
  soundtapd other than as its own user through soundtap-root, and a production rootfs without
  `nft`, a default-deny ruleset in one `inet` table or an inittab that loads it first.
