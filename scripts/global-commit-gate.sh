#!/bin/sh
# global-commit-gate.sh — the commit gate as a USER-LEVEL git config hook
# (D-246): `hook.buddy-commit-gate.command` and `hook.buddy-commit-gate.event
# pre-commit` in the file `git config --global` names, which git 2.54 and later
# run for every repository's commit, with no per-clone step and without taking
# anybody's core.hooksPath.
#
#   sh scripts/global-commit-gate.sh status            one line: absent | ours | partial | foreign <why> | unreadable <why>
#   sh scripts/global-commit-gate.sh install           install.sh --global-commit-gate's step; exit 1 when nothing could be written
#   sh scripts/global-commit-gate.sh uninstall plan|dry|write   uninstall.sh's; exit 1 when something is left
#   sh scripts/global-commit-gate.sh cmd               the command literal (check-install.sh holds the copies equal)
#
# WHY A HELPER. install.sh writes the two values, uninstall.sh removes them, and
# both must judge "ours" the same way; one judge is what keeps "removes only what
# install wrote" provable. .githooks/pre-commit cannot source this (it is linked
# into other repositories), so it carries the command literal too, and
# check-install.sh fails when the copies differ.
#
# MEASURED (git 2.54.0, a scratch HOME and GIT_CONFIG_GLOBAL, 2026-11-30), each a
# reason for a line below:
#   - an `event` with no `command` is FATAL for every commit in every
#     repository ("'hook.<n>.command' must be configured or 'hook.<n>.event'
#     must be removed; aborting", 128). So the command is written FIRST and
#     removed LAST: a stop between the two leaves a command alone, which runs
#     nothing, and a re-run completes or removes it (`partial`).
#   - a git older than 2.54 ignores the keys in silence, so writing them there
#     would report a gate that never runs. The version is read, never guessed:
#     older, or unparseable, writes nothing and says so.
#   - `--fixed-value --unset <key> <value>` removes the key only when its value
#     is exactly that (5 otherwise), and the emptied section goes with its last
#     key. So uninstall removes our two values by value, never the section:
#     anything else a user put there stays.
#
# WHAT "OURS" IS. The section's keys are exactly `command` (once, our literal)
# and `event` (once, `pre-commit`), or `command` alone (partial). Anything else
# (another command, a second value, `enabled`, another event) is foreign: never
# written over, never removed, named.
#
# Only the --global file is read or written: system and repository config are
# not ours, and a repository's `hook.buddy-commit-gate.enabled=false` (git's
# way to turn a user-level hook off there) is the machine user's (invariant 6).
set -eu
# No globbing: a key or value is never a pattern (Fable cross-check).
set -f

# THE COMMAND. The same lookup as .githooks/pre-commit and nothing more: PATH,
# then ~/bin, and an absent buddy exits 0 in silence, so a machine that lost
# buddy without uninstall.sh does not have every commit in every repository
# refused. No `exit 0` after the exec: the gate's status is the hook's (D-012).
# git runs the value through a shell (measured: `$(...)` and `exit N` work).
CMD='b=$(command -v buddy 2>/dev/null) || b="$HOME/bin/buddy"; [ -x "$b" ] || exit 0; exec "$b" commit-gate'
NAME=buddy-commit-gate
SEC=hook.$NAME
MIN_MAJOR=2 MIN_MINOR=54
GIT=git

# one: a value on one bounded line, for a report (invariant 9's register).
one() { printf '%s' "$1" | LC_ALL=C tr -c '[:print:]' '?' | head -c 200; }

# say: one report line, by printf, never echo: sh's echo expands a `\n` or
# `\c` in a config value into a forged line or a cut one (Fable; #158's class).
say() { printf '%s\n' "$*"; }

# judge: sets ST (absent|ours|partial|foreign|unreadable) and WHY. Only the
# file `git config --global` names is ours to judge, write or remove, and git
# reads more than it at global scope: XDG's git/config beside an existing
# ~/.gitconfig (which `--global` then never reads, measured) and every file
# either includes (a conditional one only where it matches). So the keys of
# the file itself are counted, and every global-scope key git reads here
# (--show-scope, includes followed) must be exactly those: a key anywhere else
# (an included `enabled = false`, a command an includeIf supplies, an event in
# XDG's file) makes the section foreign, never absent, partial or ours, so
# install never completes a command it did not write into an event alone,
# and uninstall never leaves another file's event without a command (the
# Codex code pass). The regexp is anchored to OUR subsection's own keys:
# `hook.buddy-commit-gate.x.*` is another hook's. stderr is kept apart, so a
# git warning is no key.
judge() {
	ST="" WHY=""
	jerr=$(mktemp "${TMPDIR:-/tmp}/gcg-err.XXXXXX") || { ST=unreadable WHY="mktemp failed"; return 0; }
	keys=$("$GIT" config --global --name-only --get-regexp "^hook\\.$NAME\\.[^.]*\$" 2>"$jerr") && rc=0 || rc=$?
	ej=$(head -n 1 "$jerr")
	if [ "$rc" -ne 0 ] && { [ "$rc" -ne 1 ] || [ -n "$keys" ]; }; then
		rm -f "$jerr"
		ST=unreadable WHY="git config --global exited $rc: $(one "$ej")"
		return 0
	fi
	all=$("$GIT" config --includes --show-scope --name-only --get-regexp "^hook\\.$NAME\\.[^.]*\$" 2>"$jerr") && rc=0 || rc=$?
	ej=$(head -n 1 "$jerr"); rm -f "$jerr"
	if [ "$rc" -ne 0 ] && { [ "$rc" -ne 1 ] || [ -n "$all" ]; }; then
		ST=unreadable WHY="git config --show-scope exited $rc: $(one "$ej")"
		return 0
	fi
	all=$(printf '%s\n' "$all" | sed -n 's/^global	//p' | LC_ALL=C sort)
	if [ "$all" != "$(printf '%s\n' "$keys" | sed '/^$/d' | LC_ALL=C sort)" ]; then
		ST=foreign WHY="git reads $SEC keys at global scope outside the --global file itself (XDG's git/config or an included file): $(one "$(printf '%s' "$all" | tr '\n' ' ')")"
		return 0
	fi
	if [ -z "$keys" ]; then
		ST=absent
		return 0
	fi
	nc=0 ne=0 other=""
	for k in $keys; do
		case $k in
		"$SEC.command") nc=$((nc + 1)) ;;
		"$SEC.event") ne=$((ne + 1)) ;;
		*) other="${other:+$other }$k" ;;
		esac
	done
	if [ -n "$other" ]; then
		ST=foreign WHY="it also holds $(one "$other")"
		return 0
	fi
	if [ "$nc" -ne 1 ]; then
		ST=foreign WHY="it holds $nc command values and $ne event values, not one of each"
		return 0
	fi
	if ! "$GIT" config --global --fixed-value --get "$SEC.command" "$CMD" >/dev/null 2>&1; then
		ST=foreign WHY="its command is $(one "$("$GIT" config --global --get "$SEC.command" 2>/dev/null || true)"), not this checkout's"
		return 0
	fi
	case $ne in
	0) ST=partial ;;
	1) if "$GIT" config --global --fixed-value --get "$SEC.event" pre-commit >/dev/null 2>&1; then
		ST=ours
	else
		ST=foreign WHY="its event is $(one "$("$GIT" config --global --get "$SEC.event" 2>/dev/null || true)"), not pre-commit"
	fi ;;
	*) ST=foreign WHY="it holds $ne event values" ;;
	esac
}

# where: the file `git config --global` names, for the report. --show-origin
# prints it only for a key that exists, so this is read after a write.
where() {
	w=$("$GIT" config --global --show-origin --get "$SEC.command" 2>/dev/null | sed -n '1s/^file:\([^	]*\)	.*/\1/p') || true
	[ -n "$w" ] || w="the file git config --global names"
	one "$w"
}

# gitok: 0 when `git --version` says 2.54 or later; sets GV to what it said.
gitok() {
	GV=$("$GIT" --version 2>/dev/null | head -n 1) || GV=""
	mm=$(printf '%s\n' "$GV" | sed -n 's/^git version \([0-9][0-9]*\)\.\([0-9][0-9]*\)\([^0-9].*\)*$/\1 \2/p' | head -n 1)
	[ -n "$mm" ] || return 2
	set -- $mm
	# Bounded before arithmetic: a value past the shell's range is no version.
	[ ${#1} -le 4 ] && [ ${#2} -le 4 ] || return 2
	[ "$1" -gt "$MIN_MAJOR" ] && return 0
	[ "$1" -eq "$MIN_MAJOR" ] && [ "$2" -ge "$MIN_MINOR" ] && return 0
	return 1
}

case ${1:-} in
cmd) printf '%s\n' "$CMD" ;;
status)
	judge
	printf '%s%s\n' "$ST" "${WHY:+ $WHY}"
	;;
install)
	gitok && grc=0 || grc=$?
	if [ "$grc" -eq 2 ]; then
		say "NOT WRITTEN: cannot read git's version from '$(one "$GV")', and a git older than $MIN_MAJOR.$MIN_MINOR ignores hook.$NAME in silence; nothing was written (scripts/setup-clone.sh's core.hooksPath stays each checkout's gate)"
		exit 1
	elif [ "$grc" -ne 0 ]; then
		say "NOT WRITTEN: $(one "$GV") is older than $MIN_MAJOR.$MIN_MINOR, which ignores hook.$NAME in silence; nothing was written (scripts/setup-clone.sh's core.hooksPath stays each checkout's gate)"
		exit 1
	fi
	judge
	already=""
	case $ST in
	ours)
		# Not done yet: written once is not enabled now. A retry after an
		# install the read-back below failed (an `enabled = false` elsewhere)
		# read `ours` and exited 0 here, a gate that never runs reported set
		# (the Codex code pass); so it takes the same read-back.
		already=1
		;;
	foreign | unreadable)
		say "REFUSED: $SEC in the global git config is not this checkout's ($WHY); nothing was written. To replace it: git config --global --remove-section $SEC, then rerun"
		exit 1
		;;
	absent)
		# The command FIRST (see the header): alone it runs nothing.
		"$GIT" config --global "$SEC.command" "$CMD" || {
			say "FAILED: git config --global could not write $SEC.command; nothing was written"
			exit 1
		}
		;;
	esac
	if [ -z "$already" ]; then
		"$GIT" config --global --add "$SEC.event" pre-commit || {
			say "FAILED: git config --global could not write $SEC.event; $SEC.command alone runs nothing, and a rerun completes it"
			exit 1
		}
		judge
		if [ "$ST" != ours ]; then
			say "FAILED: read back as $ST${WHY:+ ($WHY)} after the write"
			exit 1
		fi
	fi
	# WRITTEN IS NOT RUN: an `enabled = false` in the system file, or a git
	# that lists no config hooks, would leave a gate reported that never runs
	# (Fable). So git's own list, from / (no repository's config), must name
	# it bare; `disabled<TAB>name` or nothing is said, and the install fails.
	listed=$(cd / && "$GIT" hook list pre-commit 2>/dev/null) || listed=""
	case "
$listed
" in
	*"
$NAME
"*) ;;
	*)
		verb=wrote; [ -z "$already" ] || verb=found
		say "FAILED: $verb $SEC in $(where), but git hook list pre-commit outside any repository does not list it enabled ($(one "$(printf '%s' "$listed" | tr '\n' ' ')")): an enabled = false in another config file? See: git config --show-origin --get-regexp '^hook\\.$NAME\\.'"
		exit 1
		;;
	esac
	if [ -n "$already" ]; then
		say "already set: $SEC.command and $SEC.event pre-commit in $(where), unchanged"
		exit 0
	fi
	say "wrote $SEC.command and $SEC.event pre-commit in $(where): every repository's commit now runs the gate under $(one "$GV"); a repository turns it off with git config $SEC.enabled false"
	;;
uninstall)
	mode=${2:-}
	case $mode in plan | dry | write) ;; *)
		say "usage: global-commit-gate.sh uninstall plan|dry|write" >&2
		exit 2
		;;
	esac
	judge
	case $ST in
	absent) exit 0 ;;
	foreign | unreadable)
		say "left: $SEC in the global git config is not this checkout's ($WHY); if it is yours to remove: git config --global --remove-section $SEC"
		exit 1
		;;
	esac
	if [ "$mode" != write ]; then
		w="would remove"
		[ "$mode" = dry ] || w="will remove"
		say "$w: $SEC.event pre-commit and $SEC.command from $(where)"
		exit 0
	fi
	at=$(where)
	# The event FIRST (see the header): a command alone runs nothing.
	if [ "$ST" = ours ]; then
		"$GIT" config --global --fixed-value --unset "$SEC.event" pre-commit || {
			say "left: $SEC in $at: git config could not remove its event; remove it by hand: git config --global --unset $SEC.event"
			exit 1
		}
	fi
	"$GIT" config --global --fixed-value --unset "$SEC.command" "$CMD" || {
		say "left: $SEC.command in $at (its event is gone, so it runs nothing): git config could not remove it; remove it by hand: git config --global --unset $SEC.command"
		exit 1
	}
	judge
	if [ "$ST" != absent ]; then
		say "left: $SEC in $at reads back as $ST${WHY:+ ($WHY)} after the removal"
		exit 1
	fi
	say "removed: $SEC.event pre-commit and $SEC.command from $at"
	;;
*)
	say "usage: global-commit-gate.sh status|install|uninstall plan|dry|write|cmd" >&2
	exit 2
	;;
esac
