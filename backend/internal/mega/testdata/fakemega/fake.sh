#!/bin/sh
# Fake MEGAcmd for tests: replays ../observed and ../derived.
#   FAKE_MEGA_FIXTURES  the testdata directory (required)
#   FAKE_MEGA_STATE     a writable directory: "session" holds the signed-in
#                       email; "calls" gets one line per command; "argv-<cmd>"
#                       gets the last call's arguments, one per line
#   FAKE_MEGA_MODE      "server-down", "slow" (sleeps past any test timeout),
#                       or "flood" (version prints 20000 bytes and bad UTF-8)
set -u
cmd=$1
shift
fx=$FAKE_MEGA_FIXTURES
st=$FAKE_MEGA_STATE
echo "$cmd" >> "$st/calls"
: > "$st/argv-$cmd"
for a in "$@"; do printf '%s\n' "$a" >> "$st/argv-$cmd"; done

case "${FAKE_MEGA_MODE:-}" in
server-down) cat "$fx/derived/server-down.stderr" >&2; exit 255 ;;
slow) exec sleep 30 ;;
esac

out() { cat "$fx/$1"; }
err() { cat "$fx/$1" >&2; }

case $cmd in
version)
	if [ "${FAKE_MEGA_MODE:-}" = flood ]; then
		head -c 20000 /dev/zero | tr '\0' 'a'
		printf '\377\376 end\n'
		exit 0
	fi
	err observed/version.stderr
	out observed/version.stdout
	;;
whoami)
	if [ -f "$st/session" ]; then
		printf 'Account e-mail: %s\n' "$(cat "$st/session")"
	else
		err observed/whoami-signed-out.stderr
		exit 57
	fi
	;;
df)
	if [ -f "$st/session" ]; then out derived/df-signed-in.stdout; else err observed/df-signed-out.stderr; exit 57; fi
	;;
logout)
	rm -f "$st/session"
	out observed/logout.stdout
	;;
login)
	code=""
	while [ $# -gt 0 ]; do
		case $1 in
		--auth-code=*) code=${1#--auth-code=}; shift ;;
		--) shift; break ;;
		*) break ;;
		esac
	done
	email=$1 password=$2
	if [ -f "$st/session" ]; then err derived/login-already.stderr; exit 54; fi
	case $password in
	wrongpassword) err observed/login-invalid.stderr; exit 9 ;;
	unconfirmed*) err observed/login-unconfirmed.stderr; exit 13 ;;
	echo-secret*)
		printf '[2026-12-04_03-00-00.000000 cmd ERR  Login failed: rejected %s for %s]\n' "$password" "$email" >&2
		exit 1
		;;
	mfa-*)
		if [ -z "$code" ]; then
			out derived/login-mfa-prompt.stdout
			read -r answer || true
			err derived/login-mfa-empty.stderr
			exit 2
		fi
		if [ "$code" != 123456 ]; then err derived/login-bad-code.stderr; exit 7; fi
		;;
	esac
	printf '%s' "$email" > "$st/session"
	;;
get) exit 0 ;;
*) echo "fake mega: unknown command $cmd" >&2; exit 51 ;;
esac
