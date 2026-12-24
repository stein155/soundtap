#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# SoundTap installer for Linux and macOS.
#
#   curl -fsSL <site>/installer/install.sh | sh
#
# Finds SoundTouch speakers that still run Bose's software on this computer's networks,
# lets you pick which ones get SoundTap, and asks each to download and install it from
# SoundTap's update feed. Nothing is installed on this computer; it needs curl. The speaker
# downloads SoundTap from GitHub itself, once its own clock is right: this waits for that first.
set -u
FEED='https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch'
# A preview model installs only from the preview package (ADR 0133), which this feed names; a
# speaker is sent here only after its owner picked it and typed "preview".
PREVIEW_FEED='https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch-preview'

# Keep case patterns outside command substitutions. macOS sh (Bash 3.2)
# mistakes a pattern's closing parenthesis for the end of the substitution.
release_candidates() {
	while read -r _rel; do
		case ${_rel} in '"tag_name"'*) ;; *) continue ;; esac
		_tag=$(printf '%s' "${_rel}" | sed -n 's/^"tag_name": *"\(os-\)\{0,1\}v\([0-9]*\.[0-9]*\.[0-9]*\(-alpha\.[0-9]*\)\{0,1\}\)".*/\2/p')
		[ -n "${_tag}" ] || continue
		printf '%s' "${_rel}" | grep -Eq '"draft": *true|("body": *"|\\n)Withdrawn:' && continue
		_url=$(printf '%s' "${_rel}" | sed -n 's|.*"browser_download_url": *"\([^"]*/releases/download/\(os-\)\{0,1\}v'"${_tag}"'/soundtouch\)".*|\1|p')
		printf '%s' "${_rel}" | grep -Eq "/releases/download/(os-)?v${_tag}/soundtouch-preview\"" || _url=
		case ${_tag} in *-alpha.*) _kind=A ;; *) _kind=S ;; esac
		case ${_kind}${_url} in A) continue ;; *) ;; esac # an alpha without the feeds is no candidate
		printf '%s %s %s\n' "${_kind}" "$(printf '%s' "${_tag}" | sed 's/-alpha\././' || true)" "${_url:--}"
	done
}

# The feeds belong to their release: every OS release carries its own two as assets (RELEASING.md).
# The newest published stable OS release decides, found by paging GitHub's release list (it mixes
# app and OS releases, newest first): its feeds replace the two files on main above, which stay
# when it has none (made before the feeds were assets) and when a lookup fails. Only while no
# stable OS release exists at all does the newest alpha that has them decide. A draft or a
# withdrawn release never counts.
release_feeds() {
	_found=
	_page=1
	while [ "${_page}" -le 20 ]; do
		_raw=$(curl -fsS -m 15 -H 'Accept: application/vnd.github+json' \
			"https://api.github.com/repos/stein155/soundtap/releases?per_page=100&page=${_page}" 2>/dev/null) || return 0
		_list=$(printf '%s' "${_raw}" | tr -d '\n' | sed 's/"tag_name"/\
&/g')
		case ${_list} in *'"tag_name"'*) ;; *) break ;; esac
		# One line per release: S (stable) or A (alpha), its version as a sort key, its feed or -.
		_found="${_found}
$(printf '%s\n' "${_list}" | release_candidates)"
		# GitHub lists newest first, so the first page with a stable release has the newest one.
		printf '%s\n' "${_found}" | grep -q '^S ' && break
		_page=$((_page + 1))
	done
	for _kind in S A; do
		_best=$(printf '%s\n' "${_found}" | grep "^${_kind} " |
			sed 's/^. //' | sort -t. -k1,1n -k2,2n -k3,3n -k4,4n | tail -n 1)
		[ -n "${_best}" ] || continue
		[ "${_best##* }" != - ] || return 0
		FEED=${_best##* }
		PREVIEW_FEED="${FEED}-preview"
		return 0
	done
}
# This script's own site: its versions.json names the models SoundTap installs on, for this
# script and install.ps1 alike.
SITE='https://stein155.github.io/soundtap/installer'
WAIT_MINUTES=10
# A SoundTouch 20 also rewrites its network chip and restarts again, and one install took
# almost nine minutes: it gets twice as long, and so do the models with that chip.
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

# tag <name> <xml>: the text of the first <name> element, with any | as /: | separates the fields
# of the speaker list, and an owner may put one in a speaker's name.
tag() { printf '%s' "$2" | sed -n "s#.*<$1>\([^<]*\)</$1>.*#\1#p" | head -n 1 | tr '|' '/'; }

# rule_field <name> <rule>: a string field of one versions.json rule (one rule per line).
rule_field() { printf '%s' "$2" | sed -n "s/.*\"$1\": *\"\([^\"]*\)\".*/\1/p"; }

# rule_matches <rule> <type> <moduleType>: the speaker's /info type and module type fit the rule.
rule_matches() {
	_t=$(rule_field type "$1" || true) _c=$(rule_field typeContains "$1" || true) _m=$(rule_field moduleType "$1")
	[ -z "${_t}" ] || [ "$2" = "${_t}" ] || return 1
	[ -z "${_c}" ] || case "$2" in *"${_c}"*) ;; *) return 1 ;; esac
	[ -z "${_m}" ] || [ "$3" = "${_m}" ]
}

# classify <versions.json> <type> <moduleType>: sets status to ok, preview or untested (both
# installable after the extra confirmation) or no (not supported), note to what the list says
# about the speaker, and device to an untested model's id in the feed. The Bose software version
# does not count. Unsupported rules count first, then preview rules, then untested ones, then
# supported ones: a SoundTouch 20 that reports the Series III's module is the untested Series III.
classify() {
	status=no note='  (not supported; skipped)' device=''
	for _pass in unsupported preview untested supported; do
		while IFS= read -r _rule; do
			case "${_rule}" in
			*'"preview": true'*) _kind=preview ;;
			*'"untested": true'*) _kind=untested ;;
			*'"supported": true'*) _kind=supported ;;
			*) _kind=unsupported ;;
			esac
			{ [ "${_kind}" = "${_pass}" ] && rule_matches "${_rule}" "$2" "$3"; } || continue
			_name=$(rule_field model "${_rule}")
			[ "${_kind}" != unsupported ] || { note="  (${_name}: not supported; skipped)"; return 0; }
			case "${_kind}" in
			preview) status=preview note="  (${_name}: preview, not validated)" ;;
			untested)
				status=untested note="  (${_name}: SoundTap has not been tested on this model yet)"
				device=$(rule_field device "${_rule}")
				;;
			*) status=ok note='' ;;
			esac
			return 0
		done <<EOF
$(printf '%s\n' "$1" | grep '{"model"' || true)
EOF
	done
}

# check_release <feed>: an untested model installs only from a release that takes it, and this
# site may be ahead of the newest one: its feed has to list the model's device. Where it does not,
# or cannot be read, status becomes no and note says why, so the speaker is not offered and
# nothing is asked of it. The feed is fetched once.
check_release() {
	[ "${status}" = untested ] || return 0
	[ -n "${feed_xml:-}" ] || feed_xml=$(curl -fsSL -m 15 "$1" 2>/dev/null | tr -d '\r\n')
	case "${feed_xml}" in
	*"<DEVICE ID=\"${device}\""*) ;;
	*'<DEVICE ID='*)
		status=no note="  (${_name}: the newest SoundTap release does not install on this model yet, a later one will; skipped)"
		;;
	*)
		status=no note="  (${_name}: could not read SoundTap's update feed to see whether it has this model; skipped, try again later)"
		;;
	esac
}

# status_of <ip> <list>: what the list (n|ip|name|type|status) says of that speaker.
status_of() { awk -F'|' -v ip="$1" '$2 == ip { print $5; exit }' "$2" 2>/dev/null; }

# feed_for <ip> <list>: the feed to send that speaker to. The preview feed only for a speaker
# the list marks preview, which the owner picked and confirmed; every other speaker, an untested
# one too, gets the ordinary feed.
feed_for() {
	if [ "$(status_of "$1" "$2" || true)" = preview ]; then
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

# say_trial: what the owner of an untested model does once it runs SoundTap (ADR 0146). The
# answer is the owner's, so nothing here waits for it.
say_trial() {
	say "    SoundTap has not been tested on this model yet, so it asks you one thing: open the speaker's page"
	say "    or the SoundTap app and answer whether its sound and network work. Without an answer within 24 hours,"
	say "    or without a network in the first hour after switching on, the speaker goes back to"
	say "    Bose's software by itself."
}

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


# clock_now <ip>: the speaker's own UTC time in seconds, from Bose's :8090/clockTime, or nothing
# when it does not answer with one.
clock_now() {
	_c=$(curl -s -m 4 "$(stock "$1" /clockTime || true)" 2>/dev/null | tr -d '\r\n' | sed -n 's/.*utcTime="\([0-9][0-9]*\)".*/\1/p' | head -n 1)
	printf '%s' "${_c}"
}

# wait_clock <ip>: stock fetches SoundTap from GitHub over https, which fails while the speaker's
# clock is wrong (every certificate of today is then not yet valid). A speaker that lost power
# starts at 6 July 2015 (the ST10 has no clock battery) and sets its clock itself once it has
# internet, usually within a minute; one night it stayed at 2015 for at least 27 minutes. This waits until its clock is within 5 minutes of this computer's, and gives
# up after CLOCK_WAIT seconds (10 minutes). Returns 1 then, with advice.
wait_clock() {
	_end=$(($(date +%s) + ${SOUNDTAP_CLOCK_WAIT:-600}))
	_shown=''
	while :; do
		_t=$(clock_now "$1")
		_d=$(($(date +%s) - ${_t:-0}))
		[ "${_d}" -ge 0 ] || _d=$((-_d))
		[ -z "${_t}" ] || [ "${_d}" -gt 300 ] || return 0
		[ "$(date +%s || true)" -lt "${_end}" ] || break
		if [ -z "${_shown}" ] || [ "$(date +%s || true)" -ge "${_shown}" ]; then
			if [ -n "${_t}" ]; then
				say "$1: the speaker's clock is not set yet (it needs the internet for that); waiting for it, up to $((${SOUNDTAP_CLOCK_WAIT:-600} / 60)) minutes…"
			else
				say "$1: the speaker does not report its clock yet; waiting for it, up to $((${SOUNDTAP_CLOCK_WAIT:-600} / 60)) minutes…"
			fi
			_shown=$(($(date +%s) + 60))
		fi
		sleep "${SOUNDTAP_TICK:-5}"
	done
	say "$1: the speaker's clock is still not set after $((${SOUNDTAP_CLOCK_WAIT:-600} / 60)) minutes, so it cannot download SoundTap from GitHub."
	say "    Nothing was changed on the speaker. Check that it has internet access (the router, and that the speaker"
	say "    is on the network), unplug it for 10 seconds and plug it in again, wait two minutes, and run this again."
	return 1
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
				[ "$(status_of "${ip}" "${tmp}/list" || true)" != untested ] || say_trial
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
				_feed=$(feed_for "${ip}" "${tmp}/list")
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
				say "    The speaker downloads SoundTap from GitHub over https, which fails when it has no internet access or its clock is wrong."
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

cleanup() { rm -rf "${tmp}"; }

# Tests load the functions above without running the installer.
[ -z "${SOUNDTAP_INSTALLER_FUNCTIONS:-}" ] || return 0
release_feeds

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
	check_release "${FEED}"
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
untested=$(grep -c '|untested$' "${tmp}/list")
[ $((ok + previews + untested)) -gt 0 ] || { say "None of these speakers can get SoundTap (see above)."; exit 1; }
say ""
# A preview or untested speaker is never in "all of them": it is picked by its number, then confirmed.
picked='' picked_preview=0 picked_untested=0
if [ "${ok}" -eq 1 ] && [ $((previews + untested)) -eq 0 ]; then
	picked=$(grep '|ok$' "${tmp}/list" | cut -d'|' -f2)
	ask "Install SoundTap on $(grep '|ok$' "${tmp}/list" | cut -d'|' -f3 || true)? (y/n) "
	case "${reply}" in [yYjJ]*) ;; *) say "Stopped; nothing was changed."; exit 1 ;; esac
else
	if [ "${ok}" -gt 0 ]; then
		ask "Which speakers? Press Enter for all tested models, or type their numbers (like: 1 3): "
	else
		ask "No tested models here. Type the numbers of the speakers to install (like: 1 3), or press Enter to stop: "
	fi
	choice=${reply}
	[ -n "${choice}" ] || choice=$(grep '|ok$' "${tmp}/list" | cut -d'|' -f1)
	for k in ${choice}; do
		line=$(grep "^${k}|" "${tmp}/list") || { say "There is no speaker ${k}."; exit 1; }
		case "$(printf '%s' "${line}" | cut -d'|' -f5)" in
		ok) ;;
		preview) picked_preview=1 ;;
		untested) picked_untested=1 ;;
		*) say "Speaker ${k} cannot get SoundTap (see above); skipped."; continue ;;
		esac
		picked="${picked} $(printf '%s' "${line}" | cut -d'|' -f2)"
	done
	[ -n "${picked}" ] || { say "Nothing to install."; exit 1; }
fi
if [ "${picked_preview}" = 1 ]; then
	say ""
	say "Preview, not validated: SoundTap on this model may not play,"
	say "its buttons or lamps may be wrong, and it may have no way back to Bose. Read first:"
	say "  https://stein155.github.io/soundtap/owners/compatibility/"
	ask "Type preview to install on it anyway: "
	[ "${reply}" = preview ] || { say "Stopped; nothing was changed."; exit 1; }
fi
if [ "${picked_untested}" = 1 ]; then
	say ""
	say "SoundTap has not been tested on this model yet. Its sound, buttons, lamps or display may be wrong."
	say "After installing, open the speaker's page or the SoundTap app and answer whether sound and network"
	say "work. Without an answer within 24 hours, or without a network in the first hour after switching on,"
	say "the speaker goes back to Bose's software by itself. Read first:"
	say "  https://stein155.github.io/soundtap/owners/compatibility/"
	ask "Type untested to install on it anyway: "
	[ "${reply}" = untested ] || { say "Stopped; nothing was changed."; exit 1; }
fi

say ""
say "SoundTap replaces Bose's software on the speaker. You can go back to Bose later:"
say "  https://stein155.github.io/soundtap/owners/install/#going-back-to-bose"
ask "Continue? (y/n) "
case "${reply}" in [yYjJ]*) ;; *) say "Stopped; nothing was changed."; exit 1 ;; esac

# The speaker fetches SoundTap from GitHub over https, which needs its clock to be right.
ready='' notready=''
for ip in ${picked}; do
	if wait_clock "${ip}"; then ready="${ready} ${ip}"; else notready="${notready} ${ip}"; fi
done
[ -n "${ready}" ] || exit 1
picked=${ready}
for ip in ${picked}; do
	feed=$(feed_for "${ip}" "${tmp}/list")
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
	case "$(awk -F'|' -v ip="${ip}" '$2 == ip { print $4; exit }' "${tmp}/list" || true)" in
		"SoundTouch 20"|"SoundTouch 30"|"SoundTouch Portable") st20=1 ;;
		*) ;;
	esac
done
[ -z "${st20}" ] || WAIT_MINUTES=${WAIT_MINUTES_ST20}

say ""
say "Following the install through the speaker's own status. Leave the speakers alone and keep them"
say "plugged in; once it starts, this takes about five minutes."
[ -z "${st20}" ] || say "A SoundTouch 20, 30 or Portable takes longer, and often comes back at another address: this waits up to ${WAIT_MINUTES} minutes."
follow_install "${picked}" || exit 1
[ -z "${notready}" ]
