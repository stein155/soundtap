#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# SoundTap installer for Linux and macOS.
#
#   curl -fsSL <site>/installer/install.sh | sh
#
# Finds SoundTouch speakers that still run Bose's software on this computer's networks,
# lets you pick which ones get SoundTap, and asks each to download and install it from
# SoundTap's update feed, as the browser installer does. Nothing is installed on this
# computer; it needs curl, and python3 (3.7 or newer) to hand the package to the speaker.
set -u
FEED='https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch'
# A preview model installs only from the preview package (ADR 0133), which this feed names; a
# speaker is sent here only after its owner picked it and typed "preview".
PREVIEW_FEED='https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch-preview'
# This script's own site: its versions.json names the models SoundTap installs on, for this
# script, install.ps1 and the browser installer alike.
SITE='https://stein155.github.io/soundtap/installer'
WAIT_MINUTES=10
# A SoundTouch 20 also rewrites its network chip and restarts again, and one install took
# almost nine minutes: it gets twice as long.
WAIT_MINUTES_ST20=20

say() { printf '%s\n' "$*"; }
# Opens a page in the default browser, where there is one; the address is printed anyway.
# (On Linux, "open" can be openvt, so it is used on macOS only.)
open_page() {
	if [ "$(uname)" = Darwin ]; then open "$1"; else xdg-open "$1"; fi >/dev/null 2>&1 || true
}
ask() { printf '%s' "$1" >/dev/tty; read -r reply </dev/tty || reply=''; }

# The /24 networks of this computer's private IPv4 addresses, one prefix per line ("192.168.1").
# Container and VM bridges (Docker, libvirt) hold no speakers.
prefixes() {
	{
		ip -4 -o addr show 2>/dev/null | awk '$2 !~ /^(docker|br-|veth|virbr|cni|lxc)/ {print $4}'
		command -v ip >/dev/null 2>&1 || ifconfig 2>/dev/null | awk '$1 == "inet" {print $2}'
	} |
		sed 's#/.*##; s/^addr://' |
		awk -F. '($1 == 10) || ($1 == 172 && $2 >= 16 && $2 <= 31) || ($1 == 192 && $2 == 168) {print $1 "." $2 "." $3}' |
		sort -u
}

# tag <name> <xml>: the text of the first <name> element.
tag() { printf '%s' "$2" | sed -n "s#.*<$1>\([^<]*\)</$1>.*#\1#p" | head -n 1; }

# rule_field <name> <rule>: a string field of one versions.json rule (one rule per line).
rule_field() { printf '%s' "$2" | sed -n "s/.*\"$1\": *\"\([^\"]*\)\".*/\1/p"; }

# rule_matches <rule> <type> <moduleType>: the speaker's /info type and module type fit the rule.
rule_matches() {
	_t=$(rule_field type "$1" || true) _c=$(rule_field typeContains "$1" || true) _m=$(rule_field moduleType "$1")
	[ -z "${_t}" ] || [ "$2" = "${_t}" ] || return 1
	[ -z "${_c}" ] || case "$2" in *"${_c}"*) ;; *) return 1 ;; esac
	[ -z "${_m}" ] || [ "$3" = "${_m}" ]
}

# classify <versions.json> <type> <moduleType>: sets status to ok, preview (installable, but
# nobody has run SoundTap on the model) or no (not supported yet), and note to what the list
# says about the speaker. The Bose software version does not count. Unsupported rules count
# first, then preview rules, then supported ones: a SoundTouch 20 that reports the Series III's
# module is the Series III preview.
classify() {
	status=no note='  (not supported yet: SoundTap has not run on this model; skipped)'
	for _pass in unsupported preview supported; do
		while IFS= read -r _rule; do
			case "${_rule}" in *'"preview": true'*) _kind=preview ;; *'"supported": true'*) _kind=supported ;; *) _kind=unsupported ;; esac
			{ [ "${_kind}" = "${_pass}" ] && rule_matches "${_rule}" "$2" "$3"; } || continue
			_name=$(rule_field model "${_rule}")
			[ "${_kind}" != unsupported ] || { note="  (${_name}: not supported yet; skipped)"; return 0; }
			if [ "${_kind}" = preview ]; then
				status=preview note="  (${_name}: preview, worked out from Bose's software; nobody has run SoundTap on this model yet)"
			else
				status=ok note=''
			fi
			return 0
		done <<EOF
$(printf '%s\n' "$1" | grep '{"model"' || true)
EOF
	done
}

# feed_for <ip> <list>: the feed to send that speaker to. The preview feed only for a speaker
# the list (n|ip|name|type|status) marks preview, which the owner picked and confirmed; every
# other speaker gets the feed of the supported models.
feed_for() {
	if [ "$(awk -F'|' -v ip="$1" '$2 == ip { print $5; exit }' "$2" || true)" = preview ]; then
		printf '%s\n' "${PREVIEW_FEED}"
	else
		printf '%s\n' "${FEED}"
	fi
}

# is_soundtap <address>: the address answers with a SoundTap version.
# (Tests point SOUNDTAP_WEB_PORT and SOUNDTAP_STOCK_PORT at a fake speaker on this computer.)
is_soundtap() { curl -s -m 4 "http://$1${SOUNDTAP_WEB_PORT:+:${SOUNDTAP_WEB_PORT}}/api/version" 2>/dev/null | grep -q '"api"'; }

# stock <ip> <path>: the address of Bose's own web API on the speaker.
stock() { printf 'http://%s:%s%s' "$1" "${SOUNDTAP_STOCK_PORT:-8090}" "$2"; }

# start_install <ip> <feed>: asks Bose's software on the speaker to install from the feed. Sets
# start_ok to 1 when it answered with a 2xx status and no error, and start_why to what it
# said otherwise: the HTTP status and the start of the body, or why there was no answer.
start_install() {
	start_ok='' start_why=''
	_url=$(stock "$1" /swUpdateStart)
	_resp=$(curl -s -m 15 -w '\n%{http_code}' -X POST -H 'Content-Type: text/plain' \
		--data "<swUpdateStart indexUrl=\"$2\"/>" "${_url}" 2>/dev/null)
	_rc=$?
	_code=$(printf '%s\n' "${_resp}" | tail -n 1)
	_body=$(printf '%s\n' "${_resp}" | sed '$d' | tr -d '\r\n' | cut -c1-300)
	case "${_rc}:${_code}" in
	0:2??)
		case "${_body}" in
		*'<error'*) start_why="HTTP ${_code}, but it says: ${_body}" ;;
		*) start_ok=1 ;;
		esac
		;;
	28:*) start_why="no answer within 15 seconds" ;;
	0:*) start_why="HTTP ${_code}${_body:+: ${_body}}" ;;
	*) start_why="the connection failed (curl error ${_rc})" ;;
	esac
}

# swu_state <reply>: Bose's state of the update in a swUpdateQuery reply, in lower case, or
# nothing when the reply names none. The reply names it IDLE, DOWNLOADING, AUTHENTICATING,
# INSTALLING, COMPLETED or CHECKING (BoseApp's swUpdateQueryResponse.StateValue).
swu_state() {
	_s=$(printf '%s' "$1" | sed -n 's#.*<state>\([A-Za-z]*\)</state>.*#\1#p' | head -n 1)
	[ -n "${_s}" ] || _s=$(printf '%s' "$1" | grep -oEi 'idle|downloading|authenticating|installing|completed|checking' | head -n 1)
	printf '%s' "${_s}" | grep -Ei '^(idle|downloading|authenticating|installing|completed|checking)$' | tr '[:upper:]' '[:lower:]' || true
}

# swu_percent <reply>: percentComplete of a swUpdateQuery reply, 0 when it has none.
swu_percent() {
	_p=$(printf '%s' "$1" | sed -n 's/.*percentComplete[^0-9<]*\([0-9][0-9]*\).*/\1/p' | head -n 1)
	printf '%s\n' "${_p:-0}"
}

# swu_line <state> <percent>: what to tell the owner.
swu_line() {
	case "$1" in
	downloading) printf 'downloading %s%%' "$2" ;;
	installing) printf 'installing' ;;
	authenticating) printf 'checking the package' ;;
	checking) printf 'checking the update feed' ;;
	completed) printf 'install finished, restarting' ;;
	*) printf '%s' "$1" ;;
	esac
}

# find_moved <deviceID> <networks>: the address of the speaker with that deviceID on any of
# the networks, scanned as at the start. A SoundTouch 20 often comes back from the install
# with another address. SoundTap reports stock's deviceID (the board's MAC) as deviceId on
# /api/info. Prints nothing when it is not found.
find_moved() {
	_dir=$(mktemp -d) || return 0
	for _net in $2; do
		_i=1
		while [ "${_i}" -le 254 ]; do
			( curl -s -m 2 "http://${_net}.${_i}/api/info" >"${_dir}/${_net}.${_i}" 2>/dev/null || rm -f "${_dir}/${_net}.${_i}" ) &
			_i=$((_i + 1))
		done
		wait
	done
	for _f in "${_dir}"/*; do
		[ -s "${_f}" ] && grep -Eiq "\"deviceId\": *\"$1\"" "${_f}" && { printf '%s\n' "${_f##*/}"; break; }
	done
	rm -rf "${_dir}"
}


# serve_feed <feed> [speaker-ip]: stock firmware cannot fetch from GitHub over https once its clock is
# lost. A stock speaker that was unplugged starts at 6 July 2015 (/etc/timestamp; the ST10 has no RTC
# battery) and does not set its clock while its only time server, ntp.bose.com, does not resolve. Every https
# certificate of today is then not yet valid, so the install never starts and its status stays idle;
# the same package over http installs. This computer fetches the feed and the package and hands
# them to the speaker over the local network, from a small web server that serves only those two and
# stops when this script ends (or after a time limit if it is killed). Prints the address of that feed,
# or nothing, with the reason on stderr, when python3 (3.7 or newer) is missing or the package cannot
# be fetched.
serve_feed() {
	# On a Mac without the Command Line Tools python3 is a stub that only offers to install them.
	python3 -c 'import sys, zlib, http.server; sys.exit(sys.version_info < (3, 7))' >/dev/null 2>&1 || { say "  (python3 3.7 or newer is missing on this computer, so it cannot hand the package to the speaker)" >&2; return 0; }
	_key=$(printf '%s' "$1" | cksum | cut -d' ' -f1)
	_dir="${tmp}/serve.${_key}"
	mkdir -p "${_dir}/p" || return 0
	if [ ! -e "${_dir}/ok" ]; then
		curl -fsSL -m 30 -o "${_dir}/orig" "$1" 2>/dev/null || : >"${_dir}/orig"
		_index=$(tr -d '\r\n' <"${_dir}/orig")
		_img=$(printf '%s' "${_index}" | grep -o '<IMAGE [^>]*>' | head -n 1 || true)
		_name=$(printf '%s' "${_img}" | sed -n 's/.*FILENAME="\([^"]*\)".*/\1/p')
		_len=$(printf '%s' "${_img}" | sed -n 's/.*LENGTH="\([0-9]*\)".*/\1/p')
		_crc=$(printf '%s' "${_img}" | sed -n 's/.*CRC="0x\([0-9a-fA-F]*\)".*/\1/p')
		_host=$(printf '%s' "${_index}" | sed -n 's/.*HTTPHOST="\([^"]*\)".*/\1/p' | head -n 1)
		_path=$(printf '%s' "${_index}" | sed -n 's/.*URLPATH="\([^"]*\)".*/\1/p' | head -n 1)
		[ -n "${_name}" ] && [ -n "${_len}" ] && [ -n "${_crc}" ] && [ -n "${_host}" ] && [ -n "${_path}" ] || { say "  (could not read the feed $1)" >&2; return 0; }
		say "Downloading ${_name} ($((_len / 1048576)) MB) to this computer, to hand it to the speaker…" >&2
		curl -fL -m 1800 -o "${_dir}/p/${_name}" "${_host}/${_path}/${_name}" 2>/dev/null || { say "  (the download failed)" >&2; return 0; }
		_size=$(wc -c <"${_dir}/p/${_name}" | tr -d ' ')
		[ "${_size}" = "${_len}" ] || { say "  (the download has the wrong size)" >&2; return 0; }
		python3 - "${_dir}/p/${_name}" "${_crc}" <<'PY' || { say "  (the download is damaged: its CRC differs from the feed's)" >&2; return 0; }
import sys, zlib
crc = 0
with open(sys.argv[1], "rb") as f:
    for block in iter(lambda: f.read(1 << 20), b""):
        crc = zlib.crc32(block, crc)
sys.exit(0 if crc == int(sys.argv[2], 16) else 1)
PY
		printf '%s' "${_name}" >"${_dir}/name"
		: >"${_dir}/ok"
	fi
	_name=$(cat "${_dir}/name")
	# Served from this computer's address toward this speaker, on a port the system picks.
	_me=$(python3 -c 'import socket,sys; s=socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.connect((sys.argv[1], 80)); print(s.getsockname()[0])' "${2:-192.0.2.1}" 2>/dev/null) || _me=''
	[ -n "${_me}" ] || { say "  (could not find this computer's address on the speaker's network)" >&2; return 0; }
	if [ -s "${_dir}/url.${_me}" ]; then cat "${_dir}/url.${_me}"; return 0; fi
	# The web root holds the feed and the package, nothing else.
	_web="${_dir}/web.${_me}"
	mkdir -p "${_web}/p" || return 0
	ln -sf "${_dir}/p/${_name}" "${_web}/p/${_name}"
	python3 - "${_web}" "${_me}" "$$" $(((WAIT_MINUTES_ST20 + 5) * 60)) >"${_dir}/port.${_me}" 2>/dev/null <<'PY' &
import functools, http.server, os, sys, threading, time

class Handler(http.server.SimpleHTTPRequestHandler):
    def list_directory(self, path):
        self.send_error(404)

    def log_message(self, *args):
        pass

root, address, parent, limit = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4])
server = http.server.ThreadingHTTPServer((address, 0), functools.partial(Handler, directory=root))

def watch():
    # Stops with the script that started it, or at the latest after limit seconds.
    deadline = time.time() + limit
    while time.time() < deadline:
        time.sleep(1)
        try:
            os.kill(parent, 0)
        except OSError:
            break
    os._exit(0)

threading.Thread(target=watch, daemon=True).start()
print(server.server_address[1], flush=True)
server.serve_forever()
PY
	echo $! >>"${tmp}/serve.pids"
	_i=0
	while [ ! -s "${_dir}/port.${_me}" ] && [ "${_i}" -lt 50 ]; do sleep 0.1; _i=$((_i + 1)); done
	_port=$(cat "${_dir}/port.${_me}")
	[ -n "${_port}" ] || { say "  (the web server did not start)" >&2; return 0; }
	sed "s#HTTPHOST=\"[^\"]*\"#HTTPHOST=\"http://${_me}:${_port}\"#g; s#URLPATH=\"[^\"]*\"#URLPATH=\"p\"#g" "${_dir}/orig" >"${_web}/feed"
	printf 'http://%s:%s/feed\n' "${_me}" "${_port}" | tee "${_dir}/url.${_me}"
}

# install_feed <ip>: the feed to send that speaker to: the one this computer hands over when it
# can (see serve_feed), else the one on GitHub, which Bose's software may not be able to open.
install_feed() {
	_f=$(feed_for "$1" "${tmp}/list")
	_local=$(serve_feed "${_f}" "$1")
	if [ -n "${_local}" ]; then
		printf '%s\n' "${_local}"
	else
		: >"${tmp}/github.$1"
		printf '%s\n' "${_f}"
	fi
}

# follow_install <ips>: follows each speaker through Bose's own status, :8090/swUpdateQuery,
# until it runs SoundTap (printed done) or Bose's software shows the install did not start.
# Needs tmp (the scratch folder, with id.<ip> and list), nets and WAIT_MINUTES. Sets
# failed to the speakers that did not get SoundTap, and returns 1 for them.
follow_install() {
	_tick=${SOUNDTAP_TICK:-5}
	# A speaker that has not left idle by then did not start: 30 seconds after a start that was
	# not confirmed, 60 after one that was.
	_grace_unconfirmed=${SOUNDTAP_GRACE_UNCONFIRMED:-30} _grace=${SOUNDTAP_GRACE:-60}
	start=$(date +%s)
	end=$((start + WAIT_MINUTES * 60))
	scanned=${start}
	left=$1 failed=''
	for _ip in $1; do
		: >"${tmp}/idle.${_ip}"
		rm -f "${tmp}/shown.${_ip}" "${tmp}/active.${_ip}" "${tmp}/late.${_ip}" "${tmp}/gone.${_ip}" "${tmp}/retried.${_ip}"
	done
	while [ -n "${left}" ]; do
		now=$(date +%s)
		[ "${now}" -lt "${end}" ] || break
		sleep "${_tick}"
		now=$(date +%s)
		# Once a minute after the first two, look on the whole network for speakers that are not
		# back at their old address.
		rescan=''
		[ $((now - start)) -lt 120 ] || [ $((now - scanned)) -lt 60 ] || { rescan=1; scanned=${now}; }
		still=''
		for ip in ${left}; do
			id=$(cat "${tmp}/id.${ip}" 2>/dev/null || true)
			at=''
			if is_soundtap "${ip}"; then
				at=${ip}
			elif [ -n "${rescan}" ] && [ -n "${id}" ]; then
				at=$(find_moved "${id}" "${nets}")
			fi
			if [ -n "${at}" ]; then
				[ "${at}" = "${ip}" ] || say "${ip}: the speaker came back at a new address, ${at}."
				say "${at}: done, it runs SoundTap. Opening http://${at}/ to set it up."
				open_page "http://${at}${SOUNDTAP_WEB_PORT:+:${SOUNDTAP_WEB_PORT}}/"
				continue
			fi
			_url=$(stock "${ip}" /swUpdateQuery)
			reply=$(curl -s -m 4 "${_url}" 2>/dev/null | tr -d '\r\n' || true)
			st=$(swu_state "${reply}")
			if [ -z "${st}" ]; then
				# Bose's software is gone: the speaker restarts into SoundTap (or lost power).
				[ -e "${tmp}/gone.${ip}" ] || say "${ip}: Bose's software stopped answering; the speaker is restarting into SoundTap. Waiting for it…"
				: >"${tmp}/gone.${ip}"
				still="${still} ${ip}"
				continue
			fi
			rm -f "${tmp}/gone.${ip}"
			pct=$(swu_percent "${reply}")
			line=$(swu_line "${st}" "${pct}")
			if [ "${st}" != idle ] || [ "${pct}" -gt 0 ]; then
				: >"${tmp}/active.${ip}"
				: >"${tmp}/idle.${ip}"
				case "${st}" in installing | completed) : >"${tmp}/late.${ip}" ;; *) ;; esac
				[ "$(cat "${tmp}/shown.${ip}" 2>/dev/null || true)" = "${line}" ] || say "${ip}: ${line}"
				printf '%s' "${line}" >"${tmp}/shown.${ip}"
				still="${still} ${ip}"
				continue
			fi
			# Idle after installing or completed: Bose's software is about to die, the speaker restarts.
			if [ -e "${tmp}/late.${ip}" ]; then
				[ -e "${tmp}/gone.${ip}" ] || say "${ip}: Bose's software went idle after installing; the speaker is restarting into SoundTap. Waiting for it…"
				: >"${tmp}/gone.${ip}"
				still="${still} ${ip}"
				continue
			fi
			# Idle at 0 %. Before any progress it has not started; after progress it stopped.
			since=$(cat "${tmp}/idle.${ip}" 2>/dev/null || true)
			[ -n "${since}" ] || { since=${now}; printf '%s' "${now}" >"${tmp}/idle.${ip}"; }
			if [ -e "${tmp}/active.${ip}" ]; then
				wait_s=${_grace_unconfirmed}
			elif [ -e "${tmp}/confirmed.${ip}" ]; then
				wait_s=${_grace}
			else
				wait_s=${_grace_unconfirmed}
			fi
			if [ $((now - since)) -lt "${wait_s}" ]; then
				[ "$(cat "${tmp}/shown.${ip}" 2>/dev/null || true)" = waiting ] || say "${ip}: Bose's software is idle; waiting for the install to start…"
				printf '%s' waiting >"${tmp}/shown.${ip}"
				still="${still} ${ip}"
				continue
			fi
			if [ -e "${tmp}/active.${ip}" ]; then
				say "${ip}: Bose's software went back to idle: the install stopped. Its last answer: ${reply:-none}"
				say "    Nothing was changed on the speaker if it still plays as before. Power it off and on, then run this again."
				failed="${failed} ${ip}"
			elif [ ! -e "${tmp}/retried.${ip}" ]; then
				say "${ip}: the install did not start (Bose's software stays idle at 0%). Asking again…"
				: >"${tmp}/retried.${ip}"
				rm -f "${tmp}/confirmed.${ip}"
				_feed=$(cat "${tmp}/feed.${ip}" 2>/dev/null || feed_for "${ip}" "${tmp}/list")
				start_install "${ip}" "${_feed}"
				if [ -n "${start_ok}" ]; then
					: >"${tmp}/confirmed.${ip}"
					say "${ip}: install request sent again."
				else
					say "${ip}: the request was not confirmed again: ${start_why}"
				fi
				printf '%s' "${now}" >"${tmp}/idle.${ip}"
				rm -f "${tmp}/shown.${ip}"
				still="${still} ${ip}"
			else
				say "${ip}: the install did not start, also not after asking twice. Bose's software answers but stays idle at 0%."
				say "    Its last answer: ${reply}"
				[ ! -e "${tmp}/github.${ip}" ] || say "    The speaker was sent to GitHub's https address, which stock firmware cannot open while its clock is not set (it starts at 2015 after a power cut); run this on a computer with python3 3.7 or newer."
				say "    Nothing was changed on the speaker. Power it off and on (unplug it for 10 seconds), wait until it"
				say "    is ready, and run this again. If it still does not start, see 'When something goes wrong' in the install guide."
				failed="${failed} ${ip}"
			fi
		done
		left=${still}
	done
	for ip in ${left}; do
		say "${ip}: SoundTap not confirmed after ${WAIT_MINUTES} minutes. Keep it powered and look for it later:"
		say "    at http://${ip}/, under its name in your router's list of devices (its address may have"
		say "    changed), or at http://soundtap.local. Or see 'When something goes wrong' in the install guide."
		failed="${failed} ${ip}"
	done
	[ -z "${failed}" ]
}

# The web server that hands the package over (serve_feed) stops with this script.
cleanup() {
	if [ -r "${tmp}/serve.pids" ]; then
		while read -r _pid; do kill "${_pid}" 2>/dev/null; done <"${tmp}/serve.pids"
	fi
	rm -rf "${tmp}"
}

# Tests load the functions above without running the installer.
[ -z "${SOUNDTAP_INSTALLER_FUNCTIONS:-}" ] || return 0

command -v curl >/dev/null 2>&1 || { say "This installer needs curl."; exit 1; }
[ -r /dev/tty ] || { say "Run this in a terminal: it asks which speakers to install."; exit 1; }
tmp=$(mktemp -d) || exit 1
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

table=$(curl -fsSL -m 15 "${SITE}/versions.json" 2>/dev/null)
case "${table}" in *'"supported": true'*) ;; *)
	say "Could not load the list of supported speakers (${SITE}/versions.json). Is this computer online?"
	exit 1
	;;
esac

say "Looking for SoundTouch speakers with Bose's software…"
nets=$(prefixes)
[ -n "${nets}" ] || { say "This computer has no private IPv4 network address."; exit 1; }
for net in ${nets}; do
	i=1
	while [ "${i}" -le 254 ]; do
		ip="${net}.${i}"
		( curl -s -m 2 "http://${ip}:8090/info" >"${tmp}/${ip}" 2>/dev/null || rm -f "${tmp}/${ip}" ) &
		i=$((i + 1))
	done
	wait
done

n=0
for f in "${tmp}"/*; do
	[ -s "${f}" ] || continue
	xml=$(tr -d '\r\n' <"${f}")
	case "${xml}" in *"<info "*) ;; *) continue ;; esac
	ip=${f##*/}
	# One speaker answers on each of its addresses: list it once.
	id=$(printf '%s' "${xml}" | sed -n 's#.*<info deviceID="\([^"]*\)".*#\1#p')
	[ -n "${id}" ] && grep -q "^${id}\$" "${tmp}/ids" 2>/dev/null && continue
	echo "${id}" >>"${tmp}/ids"
	# Followed by it after the install, should the speaker come back at another address.
	printf '%s' "${id}" | tr -cd '0-9A-Za-z' >"${tmp}/id.${ip}"
	name=$(tag name "${xml}"); type=$(tag type "${xml}")
	classify "${table}" "${type}" "$(tag moduleType "${xml}" || true)"
	n=$((n + 1))
	printf '%s|%s|%s|%s|%s\n' "${n}" "${ip}" "${name}" "${type}" "${status}" >>"${tmp}/list"
	printf '  %d) %s — %s at %s%s\n' "${n}" "${name:-unnamed}" "${type:-unknown model}" "${ip}" "${note}"
done
[ "${n}" -gt 0 ] || {
	say "No speaker with Bose's software answered. Is it on, and on the same network as this computer?"
	say "Speakers that already run SoundTap are not listed: update those from their own web page."
	exit 1
}

ok=$(grep -c '|ok$' "${tmp}/list")
previews=$(grep -c '|preview$' "${tmp}/list")
[ $((ok + previews)) -gt 0 ] || { say "None of these speakers can get SoundTap (see above)."; exit 1; }
say ""
# A preview speaker is never in "all of them": it is picked by its number, then confirmed.
picked='' picked_preview=0
if [ "${ok}" -eq 1 ] && [ "${previews}" -eq 0 ]; then
	picked=$(grep '|ok$' "${tmp}/list" | cut -d'|' -f2)
	ask "Install SoundTap on $(grep '|ok$' "${tmp}/list" | cut -d'|' -f3 || true)? (y/n) "
	case "${reply}" in [yYjJ]*) ;; *) say "Stopped; nothing was changed."; exit 1 ;; esac
else
	if [ "${ok}" -gt 0 ]; then
		ask "Which speakers? Press Enter for all supported ones, or type their numbers (like: 1 3): "
	else
		ask "Only previews here. Type the numbers of the speakers to install (like: 1 3), or press Enter to stop: "
	fi
	choice=${reply}
	[ -n "${choice}" ] || choice=$(grep '|ok$' "${tmp}/list" | cut -d'|' -f1)
	for k in ${choice}; do
		line=$(grep "^${k}|" "${tmp}/list") || { say "There is no speaker ${k}."; exit 1; }
		case "$(printf '%s' "${line}" | cut -d'|' -f5)" in
		ok) ;;
		preview) picked_preview=1 ;;
		*) say "Speaker ${k} cannot get SoundTap (see above); skipped."; continue ;;
		esac
		picked="${picked} $(printf '%s' "${line}" | cut -d'|' -f2)"
	done
	[ -n "${picked}" ] || { say "Nothing to install."; exit 1; }
fi
if [ "${picked_preview}" = 1 ]; then
	say ""
	say "A preview model: SoundTap is worked out from Bose's own software and nobody has run it on"
	say "this model yet. It may not play, its buttons or lamps may be wrong, and its way back may be"
	say "unproven. Read first:"
	say "  https://stein155.github.io/soundtap/owners/compatibility/#previews"
	ask "Type preview to install on it anyway: "
	[ "${reply}" = preview ] || { say "Stopped; nothing was changed."; exit 1; }
fi

say ""
say "SoundTap replaces Bose's software on the speaker. You can go back to Bose later:"
say "  https://stein155.github.io/soundtap/owners/install/#going-back-to-bose"
ask "Continue? (y/n) "
case "${reply}" in [yYjJ]*) ;; *) say "Stopped; nothing was changed."; exit 1 ;; esac

for ip in ${picked}; do
	feed=$(install_feed "${ip}")
	printf '%s\n' "${feed}" >"${tmp}/feed.${ip}"
	start_install "${ip}" "${feed}"
	if [ -n "${start_ok}" ]; then
		: >"${tmp}/confirmed.${ip}"
		say "${ip}: install request sent."
	else
		say "${ip}: the install request was not confirmed: ${start_why}"
		say "    It may still have arrived; watching Bose's own status to see."
	fi
done

# Each speaker is followed by the address it had and by its deviceID, which stays the same
# when the address does not.
st20=''
for ip in ${picked}; do
	[ "$(awk -F'|' -v ip="${ip}" '$2 == ip { print $4; exit }' "${tmp}/list" || true)" != "SoundTouch 20" ] || st20=1
done
[ -z "${st20}" ] || WAIT_MINUTES=${WAIT_MINUTES_ST20}

say ""
say "Following the install through the speaker's own status. Leave the speakers alone and keep them"
say "plugged in; once it starts, this takes about five minutes."
[ -z "${st20}" ] || say "A SoundTouch 20 takes longer, and often comes back at another address: this waits up to ${WAIT_MINUTES} minutes."
follow_install "${picked}"
