#!/bin/sh
# install.sh — install or UPGRADE everything buddy puts on this machine, from
# this checkout, and say what it did. Safe to re-run after every pull.
#
#   sh scripts/install.sh [--wire-hooks] [--refresh-hooks] [--set NAME=VALUE] [--global-commit-gate]
#   buddy update [--wire-hooks] [--refresh-hooks] [--set NAME=VALUE]   (once installed, from anywhere:
#                          runs this script in the checkout the installed buddy was built from)
# buddy-install-accepts: --wire-hooks
# buddy-install-accepts: --refresh-hooks
# buddy-install-accepts: --set
#   (each line is buddy update's test that this script takes that flag: an
#   older install.sh ignored its argv, so the flag would have done nothing
#   and said nothing; D-135, D-232, D-271)
#
# WHY ONE SCRIPT. An upgrade touched four places by hand, and the one that was
# forgotten was the one nobody could see. Measured 2026-09-26, right after a
# schema bump: the hooks' ~/bin/buddy and ~/bin/buddylist had been rebuilt, the
# skill had been copied — and the chat daemon was still running a buddylist
# built six days earlier, from a DIFFERENT path (the launchd plist names the
# checkout's bin/, not ~/bin). The skill copy had been a release behind the
# repo the day before. A schema bump makes the stale-binary case a denial, not
# a cosmetic lag: an older buddy REFUSES a newer ledger and the gate then
# denies every write (D-037). So every binary the machine actually runs is
# rebuilt here, found by where it is RUN from, not by where it ought to be.
#
# WHAT IT DOES, in order, each step verified before the next:
#   1. builds buddy and buddylist into $BUDDY_BIN_DIR (default ~/bin), and
#      rebuilds any OTHER copy the machine runs: the program the launchd
#      daemon agent names, and the checkout's own bin/ copies when present;
#      every buddy carries this checkout's path, which `buddy update` reads;
#   2. runs each built binary once (`buddy help`, bare `buddylist`, which
#      prints its usage) and checks it says what it is — one that exits 137 was
#      SIGKILLed for a broken ad-hoc signature, and a hook that ran it would
#      have been silent (every chat hook line ends in `exit 0`) or, through the
#      gate's line, refused every matching tool call (D-107); and buddy runs
#      `gate` once in a fresh temp directory, which must exit 0. Each is
#      built BESIDE its target and renamed over it only once it passed, so a
#      build that fails here leaves the old binary in place;
#   3. installs the user-level skills, buddy, buddy-fleet, buddy-lead and
#      model-router (scripts/install-skill.sh);
#   4. restarts the chat daemon under launchd (`kickstart -k`, never kill:
#      KeepAlive respawns a killed daemon and the loser of the socket race
#      dies — CLAUDE.md) and checks it is running again, waiting out the
#      launch constraint a NEW build meets first (below);
#   5. wires THIS checkout (scripts/setup-clone.sh: hooks path, ledger);
#      with --global-commit-gate (the operator's opt-in, D-246) it also
#      writes the commit gate as a USER-LEVEL git config hook on git 2.54+
#      (scripts/global-commit-gate.sh says what, and what it refuses); an
#      older git is reported and nothing is written; `buddy update` does
#      not forward this flag;
#   6. REPORTS which Claude Code hook entries ~/.claude/settings.json holds
#      (never whether Claude Code loads that file: D-184),
#      and whether the gate's is README's fail-closed entry or the old line
#      that let a crashed buddy's tool call through (D-107).
#      Without --wire-hooks or --set it never edits that file: which hooks a user runs
#      is theirs to choose, and a script that rewrote it would be a script
#      that could remove one. With it (the operator's opt-in, D-135), step 6
#      first APPENDS the entries this report names missing, each hook as README
#      or USAGE spells it, in an entry of its own, and nothing else (scripts/wire-hooks.py says how
#      and what it refuses); the report then reads the file as written.
#      With --set NAME=VALUE (the operator's opt-in, repeatable, D-271) it
#      writes that size into the file's env block the same way: a size buddy
#      reads (wire-hooks.py's SETTABLE), any other name or value refused
#      before step 1, an old value replaced and both said.
#      It also REPORTS whether the Agent-model and issue-author hooks' copies
#      in the bin dir are this checkout's scripts, and whether settings wire
#      them (D-120); it installs neither. With --refresh-hooks (D-232) it
#      REPLACES a copy that exists, differs and is wired, once this
#      checkout's bytes pass their --self-test beside it; and whatever copy
#      is still stale or missing-but-wired is named again in the LAST lines,
#      `install: ACTION NEEDED: ...`, after the done line, which says so.
#   A daemon that does not come back fails the install, but at the END: steps
#   5 and 6 do not depend on it, and dying at step 4 skipped them.
#   Before step 1 it takes the install lock it shares with uninstall.sh
#   ($BUDDY_BIN_DIR/.buddy-install.lock, D-126) and holds it to the end; one
#   held by a live uninstall or install stops it before anything changes.
#
# CLAIMS-ONLY (BUDDY_CHAT=off). The architecture promises that claims work with
# chat entirely absent (CLAUDE.md, invariant 1), but this script always built
# buddylist and its hook report nagged "NOT wired: buddylist alert buddylist
# presence" on every run of a deployment that allows no server of any kind. With
# chat off (BUDDY_CHAT trimmed and lower-cased, exactly `off`, or that posture
# kept; below) steps 1, 2 and 4 touch only the claims half: buddy is built and
# verified, no buddylist is built anywhere, the daemon step is skipped, and the
# hook report counts the seven buddy lines. It is CONFIGURATION, never a probe:
# a socket file, a buddylist beside buddy or an MCP registration each lie in
# both directions (a stale socket; a daemon mid-restart under launchd; a
# different HOME). And "off" describes THIS INSTALL, not the machine: a
# buddylist already in the bin dir, the daemon's plist and an MCP registration
# are REPORTED as left alone, and nothing is removed, stopped or unloaded. An
# install that uninstalled on a knob would be an install that could remove the
# chat half by a typo in a settings env block.
#
# THE POSTURE IS KEPT (D-124). Read from this invocation alone, off lasted one
# run: README puts BUDDY_CHAT=off in settings' env block, which reaches
# sessions and not a terminal, so the operator's `buddy update` from a
# terminal built buddylist again and fetched its modules (measured
# 2026-10-31, a claims-only laptop). So every buddy built here is stamped with
# the posture it was built under (-X …installedChat=on|off, like D-110's
# checkout), and a run whose BUDDY_CHAT is unset or empty keeps what
# $BUDDY_BIN_DIR/buddy records. BUDDY_CHAT=off or =on on a run is the switch,
# said as CHANGED when it flips the stamp; any other value is refused, since a
# typo that read as the default was the silent failure; no stamp (a fresh bin
# dir, a buddy built before D-124 or by hand) is on, said as the default. The
# stamp travels with the bytes it describes, so a bin dir carries its own and a
# hand `go build -o` over it inherits nothing it did not earn. Settings' env
# value is NOT read for the posture: it is hello's knob, and an operator who
# muted the hint there would lose the daemon's rebuild (6b' says when the two
# disagree).
#
# A NEW DAEMON BUILD IS REFUSED ITS FIRST SPAWN (measured 2026-10-03, macOS
# 27). The agent carries a launch constraint (`managed LWCR` in `launchctl
# print`), and a CHANGED binary at the program path fails it until macOS
# re-registers the item; what the constraint records was not read, only that
# a changed binary fails it and an unchanged one does not. This binary is
# ad-hoc signed (identifier a.out, no team), so its identity is its code hash,
# and go stamps every build with the commit (-buildvcs), so every install after
# a new commit is a new binary. launchd's first spawn of it fails, `xpcproxy exited
# due to OS_REASON_CODESIGNING | Launch Constraint Violation`; macOS's
# background task manager re-registers the item (`invalidateLaunchItem`) 10.0 s
# after that refusal (two samples: 10.016 s, 10.015 s) and the next spawn runs.
# It follows the SPAWN, not the file: a build left 15 s before the kickstart was
# refused the same way, and nothing was logged in between (Codex's
# discriminator, measured). So it cannot be waited out in advance, only polled
# past. The old ten-second wait lost that race (state "spawn scheduled") and the
# install died before steps 5 and 6. An unchanged binary comes back in 0.14 s
# with no violation (the control). So the wait is 30 s, and a slow return names
# the exit reason launchd recorded.
#
# BUILT WITH `go build -o` STRAIGHT OVER THE TARGET, never cp: on macOS, cp
# over an existing Mach-O invalidates its ad-hoc signature and the kernel
# SIGKILLs the next run (exit 137, measured). That bites hooks specifically.
#
# KNOBS (the done-check, check-install.sh, uses all of them to stay hermetic):
#   BUDDY_BIN_DIR       where the binaries go            (default ~/bin)
#   BUDDY_SKILL_DIR     passed to install-skill.sh       (default ~/.claude/skills/buddy)
#   BUDDY_FLEET_SKILL_DIR  likewise                       (default buddy-fleet beside it)
#   BUDDY_DAEMON=off    skip step 4 (and the daemon's program in step 1)
#   BUDDY_SETUP_CLONE=off  skip step 5
#   BUDDY_SETTINGS      the settings file step 6 reads, and the one --wire-hooks
#                       and --set WRITE, taken from this run's environment (default ~/.claude/settings.json)
#   BUDDY_REPO_BIN=off  skip the checkout's own bin/ copies in step 1
#   BUDDY_PLIST         the daemon agent's plist          (default ~/Library/LaunchAgents/<agent>.plist)
#   BUDDY_LAUNCHCTL     the launchctl step 4 runs         (default launchctl; the done-check's is a fake)
#   BUDDY_DAEMON_WAIT   seconds step 4 waits for running  (default 30)
#   BUDDY_CHAT=off|on   claims-only, or chat, from this run on (unset: keep
#                       what $BUDDY_BIN_DIR/buddy records; none: on)
#   BUDDY_CLAUDE_JSON   the user-level MCP registrations file the claims-only
#                       remnants report reads             (default ~/.claude.json)
#   BUDDY_MCP_JSON      the checkout's MCP registrations file it reads
#                                                         (default <checkout>/.mcp.json)
#   BUDDY_PYTHON        the python step 6a decodes settings with, and --wire-hooks
#                       and --set write them with (default python3)
set -eu
CDPATH= cd -- "$(dirname -- "$0")/.."
ROOT=$(pwd)

BIN_DIR=${BUDDY_BIN_DIR:-$HOME/bin}
SETTINGS=${BUDDY_SETTINGS:-$HOME/.claude/settings.json}
AGENT=com.buddy-system.buddylistd
PLIST=${BUDDY_PLIST:-$HOME/Library/LaunchAgents/$AGENT.plist}
LAUNCHCTL=${BUDDY_LAUNCHCTL:-launchctl}
DAEMON_WAIT=${BUDDY_DAEMON_WAIT:-30}
CLAUDE_JSON=${BUDDY_CLAUDE_JSON:-$HOME/.claude.json}
# A knob too, not only $ROOT/.mcp.json: the done-check runs from the real
# checkout, and a checkout that registers buddylist there would otherwise fail
# its "nothing left alone" assertion, so the check's hermetic contract is
# this variable's (the orchestrator's code pass).
MCP_JSON=${BUDDY_MCP_JSON:-$ROOT/.mcp.json}
# BUDDY_CHAT is a word, not a path: read as hello and `buddy update` read it
# (chatWord, D-222), ASCII whitespace trimmed and ASCII case folded, which
# tr and sed under LC_ALL=C are. They leave a non-ASCII byte as it is (tr
# still lowers the ASCII around it), so such a value is never off or on and
# is refused below; hello calls it neither. The repo's full fold (store.Fold)
# is NOT this read: it takes `oﬀ` (o+U+FB00) for off. Where the two part,
# this script refuses, which installs nothing: such a value, and "\noff",
# since sed trims each LINE and Go the whole value, so hello reads it as off
# (update.go's chatAsked). chat_off is set or empty.
chat=$(printf '%s' "${BUDDY_CHAT:-}" | LC_ALL=C tr '[:upper:]' '[:lower:]' | LC_ALL=C sed 's/^[[:space:]]*//; s/[[:space:]]*$//')

# deferred holds a failure that must not stop the steps after it (the daemon,
# step 4); it is reported, and fails the install, at the end.
deferred=""
say() { echo "install: $*"; }
die() { echo "install: FAILED — $*" >&2; exit 1; }
# The arguments (D-135). Anything else is refused before anything runs: an
# install that ignored a mistyped flag would run in full and wire nothing.
# sets is --set's pairs, one space before each: set_add takes only words of
# characters that no shell expansion splits or globs, so it expands unquoted.
# Which NAMEs and sizes are wire-hooks.py's to say, in the preflight below.
wire="" refresh="" gcg="" sets=""
set_add() {
	case $1 in
	*[!A-Za-z0-9_=]* | =* | *=) ;;
	?*=?*) sets="$sets $1"; return 0 ;;
	esac
	die "--set takes NAME=VALUE, a size buddy reads (BUDDY_HANDOFF_MAX=<size>), not '$(printf '%s' "$1" | LC_ALL=C tr -c '[:print:]' '?' | head -c 64)'; nothing installed"
}
while [ $# -gt 0 ]; do
	a=$1; shift
	case $a in
	--wire-hooks) wire=1 ;;
	--refresh-hooks) refresh=1 ;;
	--global-commit-gate) gcg=1 ;;
	--set)
		[ $# -gt 0 ] || die "--set needs NAME=VALUE; nothing installed"
		set_add "$1"; shift ;;
	--set=*) set_add "${a#--set=}" ;;
	*) die "unknown argument '$(printf '%s' "$a" | LC_ALL=C tr -c '[:print:]' '?' | head -c 64)' (usage: sh scripts/install.sh [--wire-hooks] [--refresh-hooks] [--set NAME=VALUE] [--global-commit-gate])" ;;
	esac
done
py=${BUDDY_PYTHON:-python3}
# shq: one word a shell reads back as the same path, for a remedy line meant
# to be pasted (bare when every byte is safe, else single-quoted).
shq() {
	case $1 in
	'' | *[!A-Za-z0-9._/:@%+=,-]*) printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")" ;;
	*) printf '%s' "$1" ;;
	esac
}

command -v go >/dev/null 2>&1 || die "no go toolchain on PATH"
case $DAEMON_WAIT in
'' | *[!0-9]*) die "BUDDY_DAEMON_WAIT must be a whole number of seconds, not '$DAEMON_WAIT'" ;;
esac
# Bounded too: a value past the shell's integer range breaks the comparison in
# the wait, which then reads as that long a wait having expired (Codex).
[ ${#DAEMON_WAIT} -le 4 ] || die "BUDDY_DAEMON_WAIT must be at most 9999 seconds, not '$DAEMON_WAIT'"

# THE INSTALL LOCK (D-126), shared with uninstall.sh and held for the whole
# run: an install started while an uninstall ran renamed buddy back in after
# the uninstall unlinked it (D-125's Open). Taken before the posture is read,
# since that read is of the buddy an uninstall removes. A held lock stops this
# run here, before anything is built, exit 1 (`buddy update` then says
# install.sh exited 1). scripts/install-lock.sh says where, what and why.
. "$ROOT/scripts/install-lock.sh"
lock_dir=$BIN_DIR
case $lock_dir in /*) ;; *) lock_dir=$ROOT/$lock_dir ;; esac
mkdir -p "$lock_dir" || die "could not create $lock_dir"
snap_tmp="" refresh_tmp="" refresh_bak=""
trap '[ -z "$snap_tmp" ] || rm -f "$snap_tmp"; [ -z "$refresh_tmp" ] || rm -f "$refresh_tmp"; [ -z "$refresh_bak" ] || rm -f "$refresh_bak"; ilock_release' EXIT
ilock_signals
ilock_take install.sh "$lock_dir/.buddy-install.lock"

rev=$(git rev-parse --short=8 HEAD 2>/dev/null || echo unknown)
dirty=""
if [ -n "$(git status --porcelain --untracked-files=no 2>/dev/null)" ]; then
	dirty=" + UNCOMMITTED changes (what is installed is this working tree, not $rev)"
fi
say "installing from $ROOT at $rev$dirty"

# The chat posture (D-124): this run's BUDDY_CHAT when it says off or on, else
# what the installed buddy records, else on. Read from the FILE's build info,
# never by running it: a buddy that is SIGKILLed or panics would otherwise read
# as "no posture" and put chat back. Its own -X is FIRST in the flags (build
# below), so the match is anchored at the start of the value and a checkout
# path spelling the same words further on cannot be read as it. go prints the
# value quoted (it always holds a space); escapes, if any, come after the
# prefix. A file that is no Go binary, or none at all, records nothing. The
# same reading as update.go's chatOf: the dots are literal there, so here too.
# Only a line that BEGINS with go's tab, "build", tab is a build setting: the
# first line go prints is the file's own path, and a bin dir spelled
# `build -ldflags="-X '…installedChat=on'` was read as the stamp (Codex). A
# path holding a line break and that tab is the one crafted form left open.
CHAT_X=github.com/JsizzleR/buddy-system/internal/cli.installedChat
chat_re=$(printf '%s' "$CHAT_X" | sed 's/[.]/[.]/g')
tab=$(printf '\t')
installed_chat=""
if [ -f "$BIN_DIR/buddy" ]; then
	installed_chat=$(go version -m "$BIN_DIR/buddy" 2>/dev/null |
		LC_ALL=C sed -n -E "s#^${tab}build${tab}-ldflags=\"-X '$chat_re=(on|off)'.*#\\1#p" | head -n 1)
fi
case $chat in
off | on) posture=$chat ;;
'') posture=${installed_chat:-on} ;;
*)
	# One line, bounded: a line break in the value would print a forged
	# `install:` line after the refusal (Codex; invariant 9's register).
	shown=$(printf '%s' "$BUDDY_CHAT" | LC_ALL=C tr -c '[:print:]' '?' | head -c 64)
	die "BUDDY_CHAT must be off or on, or unset to keep what $BIN_DIR/buddy records, not '$shown'" ;;
esac
chat_off=""
[ "$posture" != off ] || chat_off=1
# One line, said BEFORE anything is built: building buddylist fetches its
# modules, and a posture said at the end was said too late (D-124).
if [ -n "$chat" ] && [ -n "$installed_chat" ] && [ "$chat" != "$installed_chat" ]; then
	say "chat: CHANGED from $installed_chat to $posture by BUDDY_CHAT=$chat on this run; every later install keeps $posture until BUDDY_CHAT says otherwise"
elif [ -n "$chat" ]; then
	say "chat: $posture (BUDDY_CHAT=$chat on this run; kept by every later install until BUDDY_CHAT says otherwise)"
elif [ -n "$installed_chat" ]; then
	say "chat: $posture (kept: $BIN_DIR/buddy was installed with chat $installed_chat; BUDDY_CHAT=$([ "$posture" = on ] && echo off || echo on) on a run changes it)"
else
	say "chat: on (the default: no buddy at $BIN_DIR/buddy records a chat posture; BUDDY_CHAT=off on a run makes this install claims-only, and later installs keep it)"
	# Said, never acted on (orc-14's ask, D-124): a buddy with no readable
	# posture and no buddylist beside it is what a claims-only install from
	# before D-124 (or under -trimpath, or by hand) leaves. Deciding off from
	# it would be the probe the header rejects (a buddylist removed by hand
	# reads the same), so it is a NOTE before buddylist is built, and the
	# dry run of buddy update says it before anything runs.
	if [ -f "$BIN_DIR/buddy" ] && [ ! -e "$BIN_DIR/buddylist" ]; then
		say "chat: NOTE — $BIN_DIR/buddy records no chat posture (built before D-124, by hand, or under -trimpath) and has no buddylist beside it; if this install was claims-only, interrupt now and re-run with BUDDY_CHAT=off"
	fi
fi

# --wire-hooks' preflight, BEFORE step 1 (D-135): a wiring that is going to be
# refused (no python, a symlinked or unparseable settings file, ...) stops here,
# with nothing built, rather than after a full install.
if [ -n "$wire" ]; then
	command -v "$py" >/dev/null 2>&1 || die "--wire-hooks needs $py to decode $SETTINGS; nothing installed"
	# The lines it writes run "$HOME/bin/buddy": beside binaries elsewhere they
	# run nothing, the gate included, while the report says wired (Fable).
	# The x keeps a name's trailing newline from $( ) (a "bin<LF>" passed as
	# ~/bin), and CDPATH= keeps cd from printing (Codex re-verify).
	real_dir() { (CDPATH= cd -- "$1" 2>/dev/null && pwd -P) || printf '%s\n' "$1"; printf x; }
	[ "$(real_dir "$BIN_DIR")" = "$(real_dir "$HOME/bin")" ] ||
		die "--wire-hooks writes lines that run \$HOME/bin/buddy, and BUDDY_BIN_DIR is $BIN_DIR: they would run nothing; wire by hand; nothing installed"
	pre=$("$py" -I -B "$ROOT/scripts/wire-hooks.py" check "$SETTINGS" 2>&1) ||
		die "${pre:-$ROOT/scripts/wire-hooks.py check failed}; nothing installed"
	say "hooks: --wire-hooks: step 6 adds the entries the report names missing to $SETTINGS, and nothing else"
fi

# --set's preflight (D-271), before step 1 for the same reason: a name or a
# size it refuses, or a file it would not write, installs nothing. No bin-dir
# test: every buddy reads the env block, wherever it was built.
if [ -n "$sets" ]; then
	command -v "$py" >/dev/null 2>&1 || die "--set needs $py to decode $SETTINGS; nothing installed"
	pre=$("$py" -I -B "$ROOT/scripts/wire-hooks.py" set check "$SETTINGS" $sets 2>&1) ||
		die "${pre:-$ROOT/scripts/wire-hooks.py set check failed}; nothing installed"
	say "settings: --set: step 6 writes$sets to the env block of $SETTINGS"
fi

# build <cmd> <target>: go build -o a NEW file beside the target, run it once
# and check it names itself — output alone is not enough, since a binary that
# never ran and one that ran and said nothing look the same from a hook — and
# only then rename it over the target.
#
# BESIDE, NOT OVER (D-107). Built straight over the target, a build whose gate
# died was already in place when its probe found it, and README's gate line
# refuses every gated call while the installed buddy cannot run: every session
# on the machine, the Bash of an agent running this install included (the
# cross-check). Renamed in only after every probe passed, a failed build leaves
# the old binary where it was. A rename is one directory entry on one volume,
# never a cp over a running Mach-O (CLAUDE.md), and a process still running the
# old binary keeps it. The new file's path is absolute because the gate probe
# runs it from a temporary directory (a relative BUDDY_BIN_DIR is the
# checkout's, where this script cd'd first; the code pass's relative-path
# finding).
build() {
	cmd=$1 target=$2
	mkdir -p "$(dirname -- "$target")"
	[ ! -d "$target" ] || die "$target is a directory, not a binary"
	new=$target.new-$$
	case $new in /*) ;; *) new=$ROOT/$new ;; esac
	# buddy carries this checkout's path, which `buddy update` reinstalls
	# from (internal/cli/update.go: a stamp travels with the bytes built and
	# probed here; a record file beside them would not). go splits -ldflags
	# on spaces and honours ' and " quotes with no escapes, so a path holding
	# both cannot be passed: that build carries no stamp, and update refuses
	# it naming this script, never a guess. The chat posture is stamped on
	# every buddy, FIRST and always single-quoted (its value is a fixed word),
	# so the next install finds it at the start of the flags (D-124). Built
	# -trimpath=false on the command line, which wins over GOFLAGS: under
	# -trimpath go leaves -ldflags out of the build info (measured, go 1.26),
	# so a GOFLAGS=-trimpath shell would install a buddy whose posture the
	# next install cannot read, and chat would come back (the cross-check).
	ldflags="" trim=""
	if [ "$cmd" = buddy ]; then
		trim=-trimpath=false
		ldflags="-X '$CHAT_X=$posture'"
		x="github.com/JsizzleR/buddy-system/internal/cli.installedFrom=$ROOT"
		case $ROOT in
		*\'*\"* | *\"*\'*) say "NOTE — $ROOT holds both quote characters, so buddy cannot record it; buddy update will refuse and name this script" ;;
		*\'*) ldflags="$ldflags -X \"$x\"" ;;
		*) ldflags="$ldflags -X '$x'" ;;
		esac
	fi
	go build $trim -ldflags "$ldflags" -o "$new" "./cmd/$cmd" || { rm -f "$new"; die "go build ./cmd/$cmd -o $target"; }
	# buddy answers `help` with 0. buddylist has no help verb: run bare, it
	# prints its usage and exits 2 — a USAGE exit, which is fine here, and
	# distinct from 126/127 (cannot execute) and 137 (SIGKILL). (A first
	# probe of this read `buddylist | head` and saw 0: head's status.)
	if [ "$cmd" = buddy ]; then
		out=$("$new" help 2>&1) && rc=0 || rc=$?
	else
		out=$("$new" 2>&1) && rc=0 || rc=$?
		[ "$rc" -ne 2 ] || rc=0
	fi
	if [ "$rc" -ne 0 ]; then
		why=""
		[ "$rc" -ne 137 ] || why=" (SIGKILL: a broken ad-hoc signature)"
		rm -f "$new"
		die "$target: the new build exited $rc on its first run$why; not installed, $target left as it was"
	fi
	case $out in
	*"$cmd "*) ;;
	*) rm -f "$new"; die "$target: the new build ran but did not name itself: $(printf '%s' "$out" | head -n 1); not installed, $target left as it was" ;;
	esac
	# `help` proves the binary starts, not that the gate does: a gate path that
	# dies is a refusal of every gated call machine-wide once installed
	# (D-107), so it is run once here on a Write inside a fresh temp
	# directory and must exit 0. Its verdict is not read: a TMPDIR inside a
	# paused repository would deny, and that is a decision too. The payload
	# is a constant with no `cwd` and a relative path, which the gate
	# resolves against its own working directory: a temp path printed into
	# the JSON broke it when TMPDIR held a `"`, and the gate's parse-error
	# deny exits 0, so the probe passed without reaching the Write (the code
	# pass). The directory is named under $TMPDIR by an
	# explicit template: macOS's bare `mktemp -d` ignores TMPDIR (it takes the
	# per-user directory confstr names; measured), and the done-check moves
	# the probe through TMPDIR.
	if [ "$cmd" = buddy ]; then
		probe=$(mktemp -d "${TMPDIR:-/tmp}/buddy-gate-probe.XXXXXX") || { rm -f "$new"; die "mktemp failed"; }
		gout=$(cd "$probe" && printf '%s' '{"session_id":"install-probe","hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{"file_path":"probe"}}' |
			"$new" gate 2>&1) && grc=0 || grc=$?
		rm -rf "$probe"
		if [ "$grc" -ne 0 ]; then
			rm -f "$new"
			first=$(printf '%s' "$gout" | head -n 1)
			die "$target: the new build's gate exited $grc on its probe (a Write in a fresh temp directory)${first:+: $first}; not installed, $target left as it was"
		fi
	fi
	mv -f "$new" "$target" || { rm -f "$new"; die "could not rename the new build over $target"; }
	say "built $target"
}

# run_step <label> <cmd...>: a sub-script's output prefixed, its status KEPT.
# Piping into sed would report sed's status (sh has no pipefail), which is how
# a failed setup-clone would have read as a clean install.
run_step() {
	label=$1; shift
	out=$("$@" 2>&1) && rc=0 || rc=$?
	[ -z "$out" ] || printf '%s\n' "$out" | sed "s/^/install: /"
	[ "$rc" -eq 0 ] || die "$label exited $rc"
}

# 1-2. Binaries: the ones the hooks and MCP servers run, then every other copy.
# Claims-only builds buddy alone: bins lists what this invocation installs, and
# the daemon's program is a buddylist, so that arm is skipped with it.
bins="buddy buddylist"
[ -z "$chat_off" ] || bins=buddy
build buddy "$BIN_DIR/buddy"
[ -n "$chat_off" ] || build buddylist "$BIN_DIR/buddylist"
case $("$BIN_DIR/buddy" help 2>&1) in
*commit-gate*) ;;
*) die "$BIN_DIR/buddy does not know commit-gate; the build is not this checkout's" ;;
esac

daemon_prog=""
if [ -z "$chat_off" ] && [ "${BUDDY_DAEMON:-}" != off ] && [ -f "$PLIST" ]; then
	daemon_prog=$(/usr/libexec/PlistBuddy -c 'Print :ProgramArguments:0' "$PLIST" 2>/dev/null || true)
	case $daemon_prog in
	*/buddylist)
		if [ "$daemon_prog" != "$BIN_DIR/buddylist" ]; then
			build buddylist "$daemon_prog"
		fi
		;;
	"") say "NOTE — $PLIST names no program; the daemon is not rebuilt" ;;
	*) say "NOTE — the daemon agent runs $daemon_prog, which is not a buddylist; left alone" ;;
	esac
fi
if [ "${BUDDY_REPO_BIN:-}" != off ]; then
	for b in $bins; do
		t="$ROOT/bin/$b"
		if [ -f "$t" ] && [ "$t" != "$daemon_prog" ] && [ "$t" != "$BIN_DIR/$b" ]; then
			build "$b" "$t"
		fi
	done
fi
# 2'. A DIFFERENT buddy earlier on PATH (#135, D-217). Every copy above is
# found by where the hooks and the daemon run it, but the commit gate
# (.githooks/pre-commit) and setup-clone take `command -v buddy` first, and so
# does every typed verb: a stale copy there (one `go install` left) is refused
# on a newer ledger (D-037) while this script said every binary was rebuilt.
# Said loudly, never fixed: which copy goes, or how PATH is ordered, is the
# user's. -ef compares device and inode, so a link to a built copy is that copy.
# Any answer with a slash is a file: a RELATIVE PATH entry names it relatively,
# against this checkout, where install.sh runs (Codex code pass).
pb=$(command -v buddy 2>/dev/null || true)
case $pb in
*/*)
	if [ ! "$pb" -ef "$BIN_DIR/buddy" ] && { [ "${BUDDY_REPO_BIN:-}" = off ] || [ ! "$pb" -ef "$ROOT/bin/buddy" ]; }; then
		echo "install: WARN — buddy on PATH is $pb, not $BIN_DIR/buddy, which was just built: the commit gate and every typed verb run $pb, and a stale one is refused on a newer ledger (D-037); remove it or put $BIN_DIR ahead of its directory on PATH (not changed here)" >&2
	fi
	;;
esac

# 3. The skills.
run_step install-skill sh "$ROOT/scripts/install-skill.sh"

# 4. The daemon. LC_ALL=C in front of anything that reads process tables
# (CLAUDE.md: a non-ASCII argv elsewhere on the box aborts awk mid-scan).
# Claims-only is named first: it is the broader statement, and with no buddylist
# built there is nothing a restart could put into service.
if [ -n "$chat_off" ]; then
	say "daemon: skipped (chat off: claims-only install)"
elif [ "${BUDDY_DAEMON:-}" = off ]; then
	say "daemon: skipped (BUDDY_DAEMON=off)"
elif [ ! -f "$PLIST" ]; then
	say "daemon: no launchd agent ($PLIST); nothing to restart"
else
	uid=$(id -u)
	if ! LC_ALL=C "$LAUNCHCTL" print "gui/$uid/$AGENT" >/dev/null 2>&1; then
		say "NOTE — $AGENT is not loaded; load it with: launchctl bootstrap gui/$uid $PLIST"
	elif ! LC_ALL=C "$LAUNCHCTL" kickstart -k "gui/$uid/$AGENT"; then
		# Deferred like a daemon that does not come back: steps 5 and 6 do not
		# depend on it (Codex).
		deferred="launchctl kickstart -k gui/$uid/$AGENT failed; see: launchctl print gui/$uid/$AGENT"
		echo "install: daemon: kickstart FAILED — the install will fail after the remaining steps" >&2
	else
		# Up to DAEMON_WAIT seconds: a new build's first spawn is refused and
		# macOS re-registers it about ten seconds later (see the header). The
		# exit reason is read while waiting, so a slow return says why.
		i=0 state="" reason=""
		while :; do
			job=$(LC_ALL=C "$LAUNCHCTL" print "gui/$uid/$AGENT" 2>/dev/null || true)
			state=$(printf '%s\n' "$job" | LC_ALL=C awk -F' = ' '/^\tstate = /{print $2; exit}')
			r=$(printf '%s\n' "$job" | LC_ALL=C awk -F' = ' '/^\tlast exit reason = /{print $2; exit}')
			[ -z "$r" ] || reason=$r
			[ "$state" = running ] && break
			[ "$i" -lt "$DAEMON_WAIT" ] || break
			sleep 1
			i=$((i + 1))
		done
		# The reason is what launchd RECORDED, said as that: on 2026-10-03 a
		# CODESIGNING reason here was a new build's launch constraint, and the
		# line says so as a pointer, not as a finding about this run (Codex).
		why=""
		case $reason in
		*CODESIGNING*) why="; launchd's last exit reason: $reason (a new build meets a launch constraint until macOS re-registers it; see install.sh's header)" ;;
		?*) why="; launchd's last exit reason: $reason" ;;
		esac
		if [ "$state" != running ]; then
			deferred="the daemon did not come back within ${DAEMON_WAIT}s (state: ${state:-unknown}$why); see ~/.buddylist/buddylistd.log and: launchctl print gui/$uid/$AGENT"
			echo "install: daemon: NOT running — the install will fail after the remaining steps" >&2
		elif [ "$i" -eq 0 ]; then
			say "daemon: restarted on the new build ($daemon_prog)"
		else
			say "daemon: restarted on the new build ($daemon_prog) after ${i}s$why"
		fi
	fi
fi

# 5. This checkout's wiring (hooks path, ledger; it also installs the skill,
# which is then already current).
if [ "${BUDDY_SETUP_CLONE:-}" = off ]; then
	say "setup-clone: skipped (BUDDY_SETUP_CLONE=off)"
else
	# env, not a PATH= prefix: an assignment before a FUNCTION call is
	# unspecified in POSIX sh, and setup-clone must find the binary just built.
	run_step setup-clone env PATH="$BIN_DIR:$PATH" sh "$ROOT/scripts/setup-clone.sh"
fi

# 5b. --global-commit-gate (D-246): the gate as a user-level git config hook,
# for every clone with no per-clone step. Unflagged, git config is neither read
# nor written here. Not written (an older git, a foreign section, a failed
# write) fails the install at the end, as a refused --wire-hooks does, with
# everything else installed: the operator asked for a gate that is not there.
if [ -n "$gcg" ]; then
	gcg_out=$(sh "$ROOT/scripts/global-commit-gate.sh" install 2>&1) && gcg_rc=0 || gcg_rc=$?
	printf '%s\n' "$gcg_out" | while IFS= read -r l; do printf 'install: commit gate (git config): %s\n' "$l"; done
	[ "$gcg_rc" -eq 0 ] || deferred="${deferred:+$deferred; }binaries installed; --global-commit-gate wrote no git config hook (above)"
fi

# 6. What is wired, reported. Absent is not an error: busy is optional
# (D-016), so is tidy, which does nothing until `buddy tidy init` (D-300), and
# the chat lines are the visibility half. Claims-only counts the
# seven buddy lines: a report that nagged about two chat hooks a deployment
# forbids would be a report nobody read.
wanted="buddy hello buddy gate buddy beat buddy idle buddy bye buddy busy buddy tidy"
count=seven
if [ -z "$chat_off" ]; then
	wanted="$wanted buddylist alert buddylist presence"
	count=nine
fi
# hooks_missing <file>: the report's test, a token anywhere in the file's
# bytes. --wire-hooks runs it on a snapshot and the writer refuses unless the
# file still holds those bytes, so the report and the write read one version.
hooks_missing() {
	missing=""
	hm_file=$1
	set -- $wanted
	while [ $# -ge 2 ]; do
		bin=$1 verb=$2; shift 2
		if ! grep -q "$bin\\\\\"* $verb" "$hm_file" && ! grep -q "/$bin $verb" "$hm_file"; then
			missing="$missing $bin $verb"
		fi
	done
}
# 6 (--wire-hooks, D-135). The writer appends what the report names, and is all
# or nothing (one rename): a refusal leaves the file as it was, the gate's
# entry included, and fails the install at the end like the daemon's.
if [ -n "$wire" ]; then
	snap="-"
	if [ -e "$SETTINGS" ] || [ -L "$SETTINGS" ]; then
		# mktemp makes it 0600: the copy may hold the env block's secrets.
		snap=$(mktemp "${TMPDIR:-/tmp}/buddy-wire.XXXXXX") || snap=""
		snap_tmp=$snap
		if [ -n "$snap" ] && ! cat "$SETTINGS" > "$snap" 2>/dev/null; then
			rm -f "$snap"
			snap=""
		fi
		[ -z "$snap" ] || hooks_missing "$snap"
	else
		missing=" $wanted"
	fi
	if [ -z "$snap" ]; then
		wired_out="hooks: --wire-hooks REFUSED, nothing written: could not read $SETTINGS"
		wired_rc=1
	else
		set -- $missing
		n=$#
		while [ "$n" -gt 0 ]; do
			b=$1 v=$2; shift 2; n=$((n - 2))
			set -- "$@" "$b $v"
		done
		wired_out=$("$py" -I -B "$ROOT/scripts/wire-hooks.py" wire "$SETTINGS" "$snap" "$@" 2>&1) && wired_rc=0 || wired_rc=$?
		[ "$snap" = - ] || rm -f "$snap"
	fi
	[ -z "$wired_out" ] || printf '%s\n' "$wired_out" | while IFS= read -r l; do say "$l"; done
	[ "$wired_rc" = 0 ] || deferred="${deferred:+$deferred; }--wire-hooks did not complete (above)"
fi
# 6 (--set, D-271), after the wiring, so each reads the file as it is then;
# one refused does not stop the other, and either fails the install at the end.
if [ -n "$sets" ]; then
	set_out=$("$py" -I -B "$ROOT/scripts/wire-hooks.py" set write "$SETTINGS" $sets 2>&1) && set_rc=0 || set_rc=$?
	[ -z "$set_out" ] || printf '%s\n' "$set_out" | while IFS= read -r l; do printf 'install: %s\n' "$l"; done
	[ "$set_rc" = 0 ] || deferred="${deferred:+$deferred; }binaries installed; --set did not complete (above)"
fi
matcher_act="" # 6a's record (#157): set only where the settings file is read
if [ ! -f "$SETTINGS" ]; then
	say "hooks: no $SETTINGS — none are wired; README \"Hook wiring\" has the lines"
else
	hooks_missing "$SETTINGS"
	if [ -z "$missing" ]; then
		# A text search, so it says what it found and nothing more (D-184): the
		# tokens can sit in any string, and Claude Code unloads the whole file
		# for a schema error in a key nobody here reads. gate-hook.py's LOADS
		# is the tail, spelled again here because this line needs no python3.
		say "hooks: all $count tokens found in $SETTINGS by a text search; whether Claude Code loads the file is not checked here; the user's check is claude doctor"
	else
		say "hooks: NOT wired in $SETTINGS:$missing (README \"Hook wiring\"; busy and tidy are optional)"
	fi
	# 6a. The gate's own line, judged (D-107). The grep above finds `buddy\" gate`
	# in the old fail-open line and the new one alike, and anywhere in the file;
	# this decodes the JSON and reads each PreToolUse command that runs the gate
	# against README's entry (scripts/gate-hook.py holds it). Only a python3 can
	# decode it here, and install needs none for anything else, so without one
	# the line says it did not look. Advisory like the rest: settings unchanged.
	py=${BUDDY_PYTHON:-python3}
	if ! command -v "$py" >/dev/null 2>&1; then
		say "gate: not checked (no $py to decode $SETTINGS); README \"Hook wiring\" has the fail-closed entry (D-107)"
	elif gate=$("$py" -I "$ROOT/scripts/gate-hook.py" report "$SETTINGS" 2>/dev/null) && [ -n "$gate" ]; then
		say "$gate"
	else
		say "gate: not checked ($py could not run scripts/gate-hook.py); README \"Hook wiring\" has the fail-closed entry (D-107)"
	fi
	# README's command without "onFailure": "block" (#158): the key's fix,
	# recorded below as an ACTION NEEDED line (act is defined with the
	# closing lines' records), since nothing here adds a key to an entry.
	command -v "$py" >/dev/null 2>&1 && gate_act=$("$py" -I "$ROOT/scripts/gate-hook.py" action "$SETTINGS" 2>/dev/null) || gate_act=""
	# 6a'. What `who`'s browser clause needs (D-134): beat on a matcher that
	# selects a browser tool. The grep above reads `buddy beat` as wired on any
	# matcher, and one that excludes them records nothing and says nothing, so
	# decoded and said only then; and when no beat on PreToolUse or
	# PostToolUseFailure selects one, the optional #71 entries, in one line
	# until wired, never as a fault. The reading is gate-hook.py's
	# (browser_report), the one --wire-hooks acts on (D-135). Advisory. It
	# also names the memory slot's failure beat (PostToolUseFailure on Bash,
	# D-238) until wired: `buddy beat` is wired on any event to the grep above;
	# and a PostToolUse beat that can skip or delay a call (a matcher other
	# than "*", if, async, asyncRewake) as custom, not verified (#164, D-258).
	if command -v "$py" >/dev/null 2>&1; then
		beat=$("$py" -I -B "$ROOT/scripts/gate-hook.py" browser-report "$SETTINGS" 2>/dev/null || true)
		[ -z "$beat" ] || printf '%s\n' "$beat" | while IFS= read -r l; do say "$l"; done
		# A tool README's gate matcher names that no gate hook selects, Monitor
		# on a machine wired before #157 (D-245): recorded as ACTION NEEDED
		# with the closing lines, since nothing here edits an entry.
		matcher_act=$("$py" -I -B "$ROOT/scripts/gate-hook.py" matcher-action "$SETTINGS" 2>/dev/null || true)
	fi
fi

# 6a''. The Codex row (Codex report B1): plain Codex here is gated only by a
# hand-wired hooks.json, and an absent hook is a silent allow, so one line
# says which, when ${CODEX_HOME:-~/.codex} exists. The reading is
# scripts/codex-gate-row.sh's (env-check.sh prints the same row from it),
# over the buddy just installed, its gate hooks' onFailure read with the
# python step 6a uses (#208). Report only: nothing in Codex's directory is
# written, trusted or wired, --wire-hooks included (it is Claude Code's).
. "$ROOT/scripts/codex-gate-row.sh"
if codex_gate_row "$BIN_DIR/buddy" "$ROOT/scripts/gate-hook.py" "${BUDDY_PYTHON:-python3}"; then
	say "codex: $cgr_state: $cgr_detail"
fi

# 6b. Claims-only names what it found of the chat half and left alone (its
# posture line came first, before step 1). The posture describes this install,
# so a buddylist, a daemon plist or
# an MCP registration already on the machine is neither an error nor removed:
# a stale buddylist beside a NEW buddy is exactly the D-037 denial this script
# exists to prevent, and the operator should know it is there. The MCP check is
# a grep for the key, as step 7's is: a false "left alone" only says so.
if [ -n "$chat_off" ]; then
	left=""
	[ ! -e "$BIN_DIR/buddylist" ] || left="$left; buddylist at $BIN_DIR/buddylist"
	[ ! -e "$PLIST" ] || left="$left; the daemon agent's plist at $PLIST"
	for f in "$MCP_JSON" "$CLAUDE_JSON"; do
		if [ -f "$f" ] && grep -q '"buddylist"[[:space:]]*:' "$f"; then
			left="$left; a buddylist MCP server registered in $f"
		fi
	done
	[ -z "$left" ] || say "chat: left alone:${left#;} (chat off makes THIS install claims-only and says nothing about the rest of the machine; nothing was removed, stopped or unloaded)"
fi
# 6b'. Settings' BUDDY_CHAT is hello's knob (cli.go, EnvChat), never this
# script's: a chat machine whose operator wrote off there only to mute the hint
# would otherwise lose its daemon rebuild at the next schema bump, and the old
# buddylist then refuses the migrated ledger (D-037; the cross-check, D-124).
# A disagreement either way is said and acted on by neither. A grep, as step
# 7's is: a false note only says so. Since D-127 hello obeys the stamp when
# BUDDY_CHAT says neither off nor on, so a claims-only install needs no
# settings line; the one claims-only case left to say is settings declaring
# on, which outranks the stamp and keeps the hint (orc-15's ask, run45).
if [ -f "$SETTINGS" ]; then
	sc=$(sed -n 's/.*"BUDDY_CHAT"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$SETTINGS" | head -n 1 |
		LC_ALL=C tr '[:upper:]' '[:lower:]' | LC_ALL=C sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
	if [ "$sc" = off ] && [ -z "$chat_off" ]; then
		say "chat: NOTE — $SETTINGS declares BUDDY_CHAT=off to every session (hello prints no chat hint), but this install is chat on; to make it claims-only: BUDDY_CHAT=off on a run"
	elif [ "$sc" = on ] && [ -n "$chat_off" ]; then
		say "chat: NOTE — this install is claims-only, but $SETTINGS declares BUDDY_CHAT=on to every session, which outranks the install's stamp, so every session's hello still prints the chat hint; remove it from settings (D-127)"
	fi
fi

# 6c. The Agent-model hook (D-117), reported (D-120). scripts/hooks/
# agent-model-gate.py runs from a COPY the operator put in the bin dir and
# wired by hand, so a commit that changes the repo's script changed nothing any
# session runs, and nothing said so: the gap `buddy update` (D-110) closed for
# the binaries. Two lines: is the copy this checkout's bytes, and does settings
# wire a PreToolUse command naming it under a matcher that selects Agent.
# REPORT ONLY, never a copy and never an edit: the hook is the operator's opt-in
# (docs/CHEAPER-MODELS-PLAN.md 1.3), an operator who never took it is a valid
# state, and drift fails nothing. Byte-identical is the test (cmp), so a
# trailing-newline edit DIFFERS: the report cannot tell a harmless difference
# from a harmful one, and saying which file differs is all it promises.
#
# The wiring is decoded, not grepped: a matcher of `Bash` or `NotAgent` beside
# the command reads as wired to a grep. matcher_names is gate-hook.py's (D-107),
# loaded from its path, so one reading of a matcher serves both reports; -B,
# because importing it would otherwise write scripts/__pycache__ into the
# checkout, a file install.sh never wrote before. A command's script is known
# only in one shape, `python3 [flags] <script>` alone (CMD below); every other
# command is "not verified", never guessed. A wired path that does not exist is said loudly: python3 exits 2 on
# a missing script (measured, 2026-10-29), and exit 2 BLOCKS a PreToolUse call,
# so that wiring refuses every Agent call on the machine.
amg_wiring() { # amg_wiring <python> <settings> <copy> <checkout script> <gate-hook.py> <home> <name> <tools,...>
	amg_p=$1; shift
	"$amg_p" -I -B - "$@" 2>/dev/null <<'PY'
import importlib.util
import json
import os
import re
import sys

settings_path, dst, src, gate_hook, home, NAME, tools = sys.argv[1:]
# The tools the hook guards, in its matcher's words. A matcher selecting some
# of them is wired for those and says which it misses.
TOOLS = tools.split(",")


def said(ts, conj):
    return ts[0] if len(ts) == 1 else ", ".join(ts[:-1]) + " " + conj + " " + ts[-1]
spec = importlib.util.spec_from_file_location("gate_hook", gate_hook)
gh = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gh)


# Files that exist are compared by what the kernel resolves (samefile); a
# lexical normpath first collapsed `link/..` and called a different file the
# copy (Codex). Paths that do not both exist compare as spelled.
def same(a, b):
    try:
        return os.path.samefile(a, b)
    except OSError:
        return a == b


# The ONE command shape whose script is known: python3 (or an absolute
# python3), single-letter flags that take no argument, and the script's path,
# and nothing else. A token scan read `python3 -c pass <path>` and a
# single-quoted '$HOME/...' (a literal path) as running the copy, and a
# trailing `; exit 0` makes a missing script exit 0 (Codex): every other shape
# is "not verified", never guessed. $HOME may be bare or double-quoted, ~/
# only bare (the shell expands neither inside single quotes, nor ~ in double).
CMD = re.compile(
    r"\s*(?P<py>python3?|/[A-Za-z0-9._/+-]*/python3(?:\.[0-9]+)?)(?P<fl>(?:\s+-[IBEsSuOq]+)*)\s+"
    r"(?P<q>[\"']?)(?P<pre>\$HOME/|\$\{HOME\}/|~/|/)(?P<rest>[A-Za-z0-9._/+@%,:=-]*)(?P=q)\s*")


# The same DIRECTORY ENTRY, which is what a rename replaces: the parents
# resolved, the names equal. samefile matched a hard link elsewhere, whose
# entry a rename of the bin dir's leaves on the old bytes (Codex code pass).
def same_entry(a, b):
    try:
        return (os.path.basename(a) == os.path.basename(b) and
                os.path.realpath(os.path.dirname(a)) == os.path.realpath(os.path.dirname(b)))
    except (OSError, ValueError):
        return False


def script_path(command):
    m = CMD.fullmatch(command)
    if not m:
        return None
    q, pre, rest = m.group("q", "pre", "rest")
    if not (rest == NAME or rest.endswith("/" + NAME)):
        return None
    if pre == "/":
        return "/" + rest
    if not home or q == "'" or (pre == "~/" and q):
        return None
    return home + "/" + rest


def state(p, selected):
    if same(p, dst):
        what = "the copy above"
    elif same(p, src):
        what = "this checkout's own script: no copy to drift"
    elif not os.path.isfile(p):
        what = ""
    else:
        try:
            with open(p, "rb") as a, open(src, "rb") as b:
                what = "current" if a.read() == b.read() else "DIFFERS from this checkout's scripts/hooks/" + NAME
        except OSError:
            what = "not readable"
    if not os.path.isfile(p):
        what = (what + "; " if what else "") + (
            "MISSING: python3 exits 2 on a missing script, and exit 2 BLOCKS every %s call" % said(selected, "and"))
    return what


def verdict():
    # gate-hook.py's one decode: its depth cap on the text (D-182, #96), then
    # NaN and Infinity refused (D-183, #97), so either is not checked, in the
    # report's words, on every Python and stack.
    try:
        with open(settings_path, encoding="utf-8") as f:
            text = f.read()
        s = gh.decode(text)
    except gh.NotChecked as e:
        return "unread", "wiring not checked: %s %s" % (settings_path, e.said)
    except (OSError, ValueError, RecursionError) as e:
        return "unread", "wiring not checked: %s is not JSON this report can read (%s)" % (settings_path, type(e).__name__)
    hooks = s.get("hooks") if isinstance(s, dict) else None
    pre = hooks.get("PreToolUse") if isinstance(hooks, dict) else None
    found = []
    for entry in pre if isinstance(pre, list) else []:
        if not isinstance(entry, dict) or not isinstance(entry.get("hooks"), list):
            continue
        for h in entry["hooks"]:
            if isinstance(h, dict) and isinstance(h.get("command"), str) and NAME in h["command"]:
                found.append((entry.get("matcher"), h))
    if not found:
        return "none", "not wired in %s" % settings_path
    if s.get("disableAllHooks") is True:
        return "off", "NOT in effect in %s: disableAllHooks is true" % settings_path
    live, custom, missed = [], [], []
    # The wired entries that run the copy ITSELF, as "<interpreter> <flags>":
    # what --refresh-hooks runs the new bytes' --self-test under (D-232). The
    # wired command's own interpreter AND flags, since a self-test passed
    # under install's python proves nothing about the one the hook runs
    # under (fc4b03e: 3.9 and 3.12 parted on one escape; the Fable read: a
    # 3.11+ regex passes under 3.14 and exits 2 on every payload under 3.9).
    # Each word is CMD's charset, so no space, quote or glob in one.
    runs = []
    for m, h in found:
        names = gh.matcher_names(m)
        if names is None:
            custom.append("matcher %s not read as an exact list" % json.dumps(m))
            continue
        selected = list(TOOLS) if names == "*" else [t for t in TOOLS if t in names]
        if not selected:
            missed.append(json.dumps(m))
            continue
        why = [w for k, w in (("if", "an if rule narrows when it runs"), ("args", "exec form (args)"),
                              ("shell", "a shell is set")) if k in h]
        if h.get("type") != "command":
            why.append("type is not command")
        if h.get("async") is True or h.get("asyncRewake") is True:
            why.append("async")
        p = script_path(h["command"])
        if p is None:
            why.append("its command is not python3 [flags] <script> alone")
        if why:
            custom.extend(why)
        else:
            unsel = [t for t in TOOLS if t not in selected]
            if same_entry(p, dst):
                cm = CMD.fullmatch(h["command"])
                runs.append(" ".join([cm.group("py")] + cm.group("fl").split()))
            live.append("matcher %s runs %s (%s)%s" % (json.dumps(m), p, state(p, selected),
                        "; it does not select %s, so no %s call is judged" % (said(unsel, "or"), said(unsel, "or")) if unsel else ""))
    if live:
        # A custom entry beside a wired one is named too: it may also select
        # Agent and run something else (Codex). The entry is what was read,
        # never the file's loading (D-184): gate-hook.py's LOADS is the tail.
        also = "; and custom, not verified: %s" % "; ".join(custom) if custom else ""
        return "wired", "entry in %s: %s%s; %s" % (settings_path, "; ".join(live), also, gh.LOADS), runs
    if custom:
        return "custom", "custom PreToolUse entry naming %s in %s (%s); not verified" % (NAME, settings_path, "; ".join(custom)), []
    return "off", "NOT wired in %s: the PreToolUse entry naming %s has matcher %s, which does not select %s" % (
        settings_path, NAME, ", ".join(missed), said(TOOLS, "or")), []


v = verdict()
kind, text, runs = v if len(v) == 3 else v + ([],)
print(kind + " " + " ".join(text.split()))
# A line per distinct wired entry that runs the copy: the shell reads any as
# "the copy is wired", and each as an interpreter and flags to self-test under.
for r in sorted(set(runs)):
    print("runs-copy " + r)
PY
}
# fstate <src> <dst> <what>: what the bin dir holds at <dst>, against <src>
# (<what> names it in the line), as the report's line (fs_line, empty when
# nothing is there) and one word (fs_st): missing, dangling, notfile, current,
# linkdiffers or differs. cmp FOLLOWS a link, so a link to the checkout's own
# bytes is current before any symlink rule reads it (the Fable read: a refusal
# first would fail every flagged run over a linked copy).
fstate() {
	fs_src=$1 fs_dst=$2 fs_what=$3
	fs_cp="cp $(shq "$fs_src") $(shq "$fs_dst")"
	fs_line="" fs_st=missing
	if [ ! -e "$fs_dst" ] && [ ! -L "$fs_dst" ]; then
		:
	elif [ -L "$fs_dst" ] && [ ! -e "$fs_dst" ]; then
		# cp writes THROUGH a symlink into whatever it names, so every remedy for
		# a link replaces the link.
		fs_st=dangling
		fs_line="$fs_dst is a symlink to nothing ($(readlink "$fs_dst" || true)); replace the link: rm $(shq "$fs_dst") && $fs_cp"
	elif [ ! -f "$fs_dst" ]; then
		fs_st=notfile
		fs_line="$fs_dst is not a regular file; move it aside, then: $fs_cp"
	elif cmp -s "$fs_src" "$fs_dst"; then
		fs_st=current
		fs_line="$fs_dst is current (byte-identical to this checkout's $fs_what)"
		[ ! -L "$fs_dst" ] || fs_line="$fs_line, through a symlink to $(readlink "$fs_dst" || true)"
	elif [ -L "$fs_dst" ]; then
		fs_st=linkdiffers
		fs_line="$fs_dst DIFFERS from this checkout's $fs_what; it is a symlink to $(readlink "$fs_dst" || true), so replace the link, not what it names: rm $(shq "$fs_dst") && $fs_cp"
	else
		fs_st=differs
		fs_line="$fs_dst DIFFERS from this checkout's $fs_what, and a hook that runs it runs those bytes; update it: $fs_cp"
	fi
}
# fswap <src> <dst> (--refresh-hooks, D-232), for a copy fstate called
# differs, linkdiffers, dangling or notfile and a wired entry runs: sets fs_r
# to `refreshed ...`, `REFUSED (<why>)` or `FAILED (<why>)`.
#
# BESIDE, TESTED, THEN RENAMED, as step 2 does for the binaries (D-107): a
# wired PreToolUse copy that cannot run BLOCKS every call its matcher selects
# (python3 exits 2; the issue hook's matcher is Bash|WebFetch|Monitor), the
# Bash of the session running this install with it, so a cp over it that
# went wrong would be the outage. The new bytes go to a file mktemp creates
# (exclusively, a fresh name: a staging entry that already existed, a link to
# the copy, would have been written through and renamed in as a link to
# itself; the Codex advice pass) in the copy's own directory, so the rename is
# one directory entry; they take the old copy's mode (a direct-exec entry
# keeps its bit) and run their --self-test under each wired entry's
# interpreter and flags (amg_runs). Each script here has one and runs its own
# __file__, so it tests the temp's bytes. Only when every run passes: the old
# bytes are kept beside it under a fresh `.before-refresh.` name (cmp cannot
# tell newer from older, and a checkout behind the copy downgrades it; the
# Fable read), then the tested file is renamed over the copy. Any failure
# removes the temp and leaves the copy. A symlink is refused, never followed
# (the operator chose the link); so is anything not a regular file, and a copy
# another user owns (replacing it would change that user's file). Not
# covered: a change to the copy between these tests and the rename (one
# operator's bin dir; no lock to take), and a hung self-test (no portable
# timeout; each case's child has 30 s).
fswap() {
	fw_src=$1 fw_dst=$2
	case $fs_st in
	dangling | linkdiffers) fs_r="REFUSED ($fw_dst is a symlink: a refresh replaces only a regular file, never a link or what it names)"; return 0 ;;
	notfile) fs_r="REFUSED ($fw_dst is not a regular file)"; return 0 ;;
	esac
	if [ ! -O "$fw_dst" ]; then
		fs_r="REFUSED ($fw_dst is not owned by $(id -un 2>/dev/null || id -u))"
		return 0
	fi
	# Not $(dirname): $( ) drops a trailing newline from the directory's name
	# and sent the temp to another directory (Codex code pass).
	fw_dir=${fw_dst%/*}
	fw_base=${fw_dst##*/}
	if ! refresh_tmp=$(mktemp "$fw_dir/.$fw_base.refresh.XXXXXX" 2>/dev/null); then
		refresh_tmp=""
		fs_r="FAILED (could not make a temp file beside $fw_dst); the copy is unchanged"
		return 0
	fi
	if ! cat "$fw_src" > "$refresh_tmp" ||
		! "$amg_py" -I -B -c 'import os, sys; os.chmod(sys.argv[2], os.stat(sys.argv[1]).st_mode & 0o7777)' "$fw_dst" "$refresh_tmp"; then
		rm -f "$refresh_tmp"; refresh_tmp=""
		fs_r="FAILED (could not write the new bytes beside $fw_dst); the copy is unchanged"
		return 0
	fi
	fw_ifs=$IFS fw_ran=""
	IFS='
'
	set -f
	for fw_l in $amg_runs; do
		IFS=' '
		# shellcheck disable=SC2086 # the words are CMD's charset, split on purpose
		set -- $fw_l
		IFS='
'
		fw_o=$("$@" "$refresh_tmp" --self-test 2>&1 </dev/null) && fw_rc=0 || fw_rc=$?
		fw_ran="${fw_ran:+$fw_ran, }$fw_l"
		if [ "$fw_rc" != 0 ]; then
			IFS=$fw_ifs
			set +f
			rm -f "$refresh_tmp"; refresh_tmp=""
			# One line, bounded: the output is a script's, not ours.
			fw_o=$(printf '%s\n' "$fw_o" | tail -n 1)
			fw_o=$(printf '%s' "$fw_o" | LC_ALL=C tr -c '[:print:]' '?' | head -c 200)
			fs_r="FAILED (this checkout's bytes exited $fw_rc on --self-test under $fw_l${fw_o:+, last line: $fw_o}); the copy is unchanged"
			return 0
		fi
	done
	IFS=$fw_ifs
	set +f
	if ! refresh_bak=$(mktemp "$fw_dst.before-refresh.XXXXXX" 2>/dev/null) || ! cat "$fw_dst" > "$refresh_bak"; then
		[ -z "$refresh_bak" ] || rm -f "$refresh_bak"
		rm -f "$refresh_tmp"; refresh_tmp="" refresh_bak=""
		fs_r="FAILED (could not keep the old bytes beside $fw_dst); the copy is unchanged"
		return 0
	fi
	if ! mv -f "$refresh_tmp" "$fw_dst"; then
		rm -f "$refresh_tmp" "$refresh_bak"; refresh_tmp="" refresh_bak=""
		fs_r="FAILED (could not rename the tested bytes over $fw_dst); the copy is unchanged"
		return 0
	fi
	# Cleared at once: from here the trap must keep the backup, the copy's
	# only old bytes, and has no temp left to remove.
	fw_bak=$refresh_bak refresh_tmp="" refresh_bak=""
	fs_r="refreshed $fw_dst (its --self-test passed under $fw_ran; the old bytes are at $fw_bak)"
}
# fdone <label> <what's>: after fstate and (under the flag) the refresh of
# one file, says its refresh line, defers a REFUSED or FAILED one (a refresh
# the operator ASKED for that did not happen fails the install at the end,
# as a --wire-hooks refusal does; D-135, the operator's 19:06Z review of
# orc-9's advice), and adds an ACTION NEEDED record for what still differs.
# Unflagged, drift fails nothing (D-120).
fdone() {
	fd_label=$1 fd_of=$2
	[ -z "$fs_r" ] || say "$fd_label: refresh: $fs_r"
	case $fs_r in
	REFUSED* | FAILED*) deferred="${deferred:+$deferred; }binaries installed; --refresh-hooks did not complete: $fd_label $fd_of unchanged" ;;
	esac
	fd_a=""
	case $fs_st in
	differs)
		case $fs_r in
		FAILED*) fd_a="$fd_of differs from this checkout's, and its refresh FAILED (above); sessions still run those bytes" ;;
		*) if [ -n "$amg_runs" ] && [ -z "$refresh" ]; then
			fd_a="$fd_of differs from this checkout's: rerun with --refresh-hooks, or: $fs_cp"
		else
			fd_a="$fd_of differs from this checkout's: $fs_cp"
		fi ;;
		esac ;;
	linkdiffers) fd_a="$fd_of differs from this checkout's: rm $(shq "$fs_dst") && $fs_cp" ;;
	dangling) fd_a="$fd_of is a symlink to nothing: rm $(shq "$fs_dst") && $fs_cp" ;;
	notfile) fd_a="$fd_of is not a regular file: move it aside, then: $fs_cp" ;;
	esac
	[ -z "$fd_a" ] || act "$fd_label $fd_a"
}
# act <text> [<fallback>]: one ACTION NEEDED record, counted as a record (never by
# newlines). A path holding a control character would print a second line, a
# forged row and a wrong count (Codex code pass), so such a record names no
# pasteable remedy, only that it must be done by hand.
actions="" an=0
act() {
	ac_t=$1
	ac_c=$(printf '%sx' "$ac_t" | LC_ALL=C tr -d '\000-\037\177')
	if [ "$ac_c" != "${ac_t}x" ]; then
		ac_t=${2:-"${fd_label:-a hook} copy or reader differs from this checkout's, and its path holds a control character, so no command is printed to paste: copy it by hand"}
	fi
	actions="$actions${actions:+
}ACTION NEEDED: $ac_t"
	an=$((an + 1))
}
# 6a's gate record (#158), its own fallback: a settings path holding a
# control character is no hook copy.
[ -z "${gate_act:-}" ] || act "gate: $gate_act" "gate: README's gate command runs without \"onFailure\": \"block\" in a settings file whose path holds a control character: add the key to that hook object by hand"
# hook_report <label> <script name> <tools,...> <why> [<more to copy>
# [<reader>]]: the two lines above for one hand-installed hook, and under
# --refresh-hooks a `refresh:` line; <more to copy> is appended to the
# install remedy only; <reader> is a script of scripts/ that goes beside the
# copy (the issue hook's refusal names it there), reported when present and
# refreshed by the same rules while the hook's copy is wired (the Fable read:
# a new hook beside a stale reader routes reads to the stale one). The wiring
# is read FIRST, so a refresh can use it and the copy's line says what is
# there after it.
#
# What still differs afterwards is said again in the LAST lines (D-232):
# measured 2026-11-18, after fc4b03e landed, install.sh's DIFFERS line for
# issue-author-gate.py sat mid-report above `install: done`, and the run was
# caught only by a grep.
hook_report() {
	amg_label=$1 amg_name=$2 amg_tools=$3 amg_why=$4 amg_more=${5:-} amg_rd=${6:-}
	amg_src=$ROOT/scripts/hooks/$amg_name
	amg_dst=$BIN_DIR/$amg_name
	case $amg_dst in /*) ;; *) amg_dst=$ROOT/$amg_dst ;; esac
	amg_cp="cp $(shq "$amg_src") $(shq "$amg_dst")"
	amg_py=${BUDDY_PYTHON:-python3}
	amg_runs=""
	if [ ! -f "$SETTINGS" ]; then
		amg_kind=none amg_wire="not wired in $SETTINGS"
	elif ! command -v "$amg_py" >/dev/null 2>&1; then
		amg_kind=unread amg_wire="wiring not checked (no $amg_py to decode $SETTINGS)"
	elif amg_v=$(amg_wiring "$amg_py" "$SETTINGS" "$amg_dst" "$amg_src" "$ROOT/scripts/gate-hook.py" "${HOME:-}" "$amg_name" "$amg_tools") && [ -n "$amg_v" ]; then
		amg_runs=$(printf '%s\n' "$amg_v" | sed -n 's/^runs-copy //p')
		amg_v=$(printf '%s\n' "$amg_v" | head -n 1)
		amg_kind=${amg_v%% *} amg_wire=${amg_v#* }
	else
		amg_kind=unread amg_wire="wiring not checked ($amg_py could not read $SETTINGS)"
	fi
	fstate "$amg_src" "$amg_dst" "scripts/hooks/$amg_name"
	fs_r=""
	# What a refresh touches: a copy that is there, not current, and wired.
	# Missing is never installed and not wired is never touched (exit 0);
	# wiring that could not be read cannot say which, so a copy that differs
	# under it is REFUSED, as --wire-hooks refuses an unreadable file.
	if [ -n "$refresh" ]; then
		case $fs_st in
		current) fs_r=current ;;
		missing) fs_r="skipped (missing: a refresh never installs a copy; installing one is the operator's opt-in)" ;;
		*) if [ "$amg_kind" = unread ]; then
			fs_r="REFUSED ($amg_wire, so which copy runs is not known)"
		elif [ -z "$amg_runs" ]; then
			fs_r="skipped (not wired: no PreToolUse entry this report reads as wired runs $amg_dst; a refresh replaces only a copy settings runs)"
		else
			fswap "$amg_src" "$amg_dst"
			case $fs_r in refreshed*) fstate "$amg_src" "$amg_dst" "scripts/hooks/$amg_name" ;; esac
		fi ;;
		esac
	fi
	if [ -z "$fs_line" ] && [ "$amg_kind" = none ]; then
		say "$amg_label: not installed at $amg_dst and $amg_wire ($amg_why)"
	else
		say "$amg_label: ${fs_line:-not installed at $amg_dst ($amg_why; to install: $amg_cp${amg_more:+ && $amg_more})}"
		say "$amg_label: $amg_wire"
	fi
	fdone "$amg_label" copy
	# A missing copy a wired entry runs blocks every call its matcher selects.
	if [ "$fs_st" = missing ] && [ -n "$amg_runs" ]; then
		act "$amg_label copy is MISSING and wired, so every call its matcher selects is BLOCKED: $amg_cp${amg_more:+ && $amg_more}"
	fi
	[ -n "$amg_rd" ] || return 0
	rd_dst=$BIN_DIR/$amg_rd
	case $rd_dst in /*) ;; *) rd_dst=$ROOT/$rd_dst ;; esac
	fstate "$ROOT/scripts/$amg_rd" "$rd_dst" "scripts/$amg_rd"
	[ "$fs_st" != missing ] || return 0
	fs_r=""
	if [ -n "$refresh" ]; then
		case $fs_st in
		current) fs_r=current ;;
		*) if [ -z "$amg_runs" ]; then
			fs_r="skipped (the hook's copy is not wired, so its reader is left as it is)"
		else
			fswap "$ROOT/scripts/$amg_rd" "$rd_dst"
			case $fs_r in refreshed*) fstate "$ROOT/scripts/$amg_rd" "$rd_dst" "scripts/$amg_rd" ;; esac
		fi ;;
		esac
	fi
	say "$amg_label: reader $fs_line"
	fdone "$amg_label" reader
}
hook_report "agent-model hook" agent-model-gate.py Agent "optional, the operator's opt-in: docs/CHEAPER-MODELS-PLAN.md 1.3, D-117"

# 6d. The issue-author hook (D-215), reported the same way and for the same
# reason: a hand-installed copy drifts silently. Its matcher is
# Bash|WebFetch|Monitor (Monitor's command runs in Bash's shell), so a wired
# entry whose script is missing BLOCKS EVERY Bash, WebFetch and Monitor call
# on the machine (python3 exits 2; exit 2 blocks), the loudest failure any
# report here names. Its reader, issue-read.py, goes beside it: the refusal
# names the copy it finds there.
ir_dst=$BIN_DIR/issue-read.py
case $ir_dst in /*) ;; *) ir_dst=$ROOT/$ir_dst ;; esac
hook_report "issue-author hook" issue-author-gate.py Bash,WebFetch,Monitor \
	"optional, the operator's opt-in: D-215" "cp $(shq "$ROOT/scripts/issue-read.py") $(shq "$ir_dst")" issue-read.py

# 7. The handoff size, reported (D-064). BUDDY_HANDOFF_AT in the settings `env`
# block reaches every session's hooks, the operator-launched first
# orchestrator included (measured 2026-09-29: a settings env entry is in the
# UserPromptSubmit hook's environment). In the handoffs measured for D-055 the
# OPERATOR noticed the size in 3 of 4, and the next one measured (2026-09-29)
# was the same, so whether it is set is worth one line. Reported only: the
# size is the operator's to choose and this script edits that block only under
# their --set (D-271). A
# grep, not a JSON parse: it matches the key as a JSON key and nothing else,
# and a false "set" would only say so.
handoff=""
[ -f "$SETTINGS" ] && handoff=$(sed -n 's/.*"BUDDY_HANDOFF_AT"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$SETTINGS" | head -1)
if [ -z "$handoff" ]; then
	say "handoff: BUDDY_HANDOFF_AT not set in $SETTINGS; a session is told to hand off only if its own environment declares it (D-055; e.g. \"env\": {\"BUDDY_HANDOFF_AT\": \"400k\"})"
else
	case " ${missing:-} " in
	*" buddy busy "*) say "handoff: BUDDY_HANDOFF_AT=$handoff in $SETTINGS, but buddy busy is NOT wired, so no session is ever told" ;;
	*) say "handoff: BUDDY_HANDOFF_AT=$handoff in $SETTINGS; every session is told as a turn opens once its last prompt is at or past it" ;;
	esac
	# The maximum a coordinator may extend a lane to (#192). Unset is a legal
	# choice (no lane is extended), so it is said and never ACTION NEEDED; the
	# command leaves the size to the operator (D-055), and names install.sh,
	# which an installed buddy older than --set can still be told to run.
	grep -q '"BUDDY_HANDOFF_MAX"[[:space:]]*:[[:space:]]*"[^"]' "$SETTINGS" ||
		say "handoff: BUDDY_HANDOFF_MAX not set in $SETTINGS, so no lane can be given room past its handoff size (a valid choice); to set one: sh $(shq "$ROOT/scripts/install.sh") --set BUDDY_HANDOFF_MAX=<size>"
fi
# 6a's matcher record (#157, D-245), its own fallback: a settings path
# holding a control character is no hook copy.
[ -z "${matcher_act:-}" ] || act "gate: $matcher_act" "gate: no PreToolUse gate hook selects a tool README's gate matcher names, in a settings file whose path holds a control character: add it to the gate hook's matcher by hand"
# The closing lines (D-232). The ACTION NEEDED records come LAST, after a
# line that counts them: the reader who looks only at the end of the output,
# the one 2026-11-18's DIFFERS line missed, sees each, and a check for the
# bare `install: done` sees that it is not one. A failed run says FAILED
# first, then the same block (Codex code pass: printed before the FAILED
# line, the records were not last). Drift alone exits 0 (D-120). Each record
# goes out by printf, never say's echo: macOS sh and dash expand a literal
# `\n` in a settings path into a second, forged record (#158's Codex pass).
if [ -n "$deferred" ]; then
	echo "install: FAILED — $deferred" >&2
	if [ "$an" != 0 ]; then
		say "FAILED (above), and ACTION NEEDED ($an below)"
		printf '%s\n' "$actions" | while IFS= read -r l; do printf 'install: %s\n' "$l"; done
	fi
	exit 1
fi
if [ "$an" = 0 ]; then
	say "done"
else
	say "done, but ACTION NEEDED ($an below)"
	printf '%s\n' "$actions" | while IFS= read -r l; do printf 'install: %s\n' "$l"; done
fi
