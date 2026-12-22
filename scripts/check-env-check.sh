#!/bin/sh
# check-env-check.sh — done-check for scripts/env-check.sh (D-121).
#
# HERMETIC: sh, git and the repo. The machine is never judged: every command
# env-check.sh reads (uname, sw_vers, go, df, mdutil, ps, tmutil, pmset, du,
# crontab, sysctl, buddy, claude, codex, and git's --version) is a STUB in a directory that is the whole PATH, beside
# symlinks to the real awk, sed, grep, dirname, basename, cat, id, git and
# cmp (/bin/sh is named absolutely). Each stub answers
# from a scenario directory and appends its argv to a log. HOME is a fixture;
# the checkout is a throwaway repo; the harness scratch root and the /tmp
# rule are pointed at the fixture by BUDDY_ENV_CHECK_TMP.
#
# WHAT MUST HOLD, each beside the control that proves the assertion could fire:
#   - READ-ONLY: after every run the log holds no mutating call (`go env -w`,
#     `mdutil -i`, `tmutil addexclusion`, `pmset -c`, `killall`, `sudo`, a
#     worktree move, ...) and the fixture tree lists the same files as before.
#     Control: a planted script that makes two such calls through the same
#     stubs, which the same detector MUST report.
#   - EVERY VERDICT ARM: a good machine is 22 PASS, exit 0, no fix line; a bad
#     one is FAIL (old Go, a full disk), WARN on every advice check, and exit
#     1; a non-macOS box is CANNOT-ASSESS wherever the tool is missing, never
#     PASS. A subfolder of an indexed volume is CANNOT-ASSESS, not PASS
#     (Spotlight's privacy list is unreadable without sudo).
#   - ONE fix line under every non-PASS line and none under a PASS; the count
#     line agrees with the lines above it.
#   - --list runs no command (an empty log); --help exits 0; an unknown flag
#     or a positional exits 2 with `refused:` last.
#   - THE SETTINGS AND SKILL-COPY ROWS (QA-9; D-188, D-187, D-190, D-186): each arm
#     beside its control. Settings are read through gate-hook.py's decode, and
#     a NaN file, which a plain json.loads would read, is CANNOT-ASSESS; a
#     Codex skill copy is WARN only when readable and different, and absence
#     under a directory that cannot be searched is not proof.
#   - THE GATE AND VERSION ROWS (QA-11; D-248, #163): gate-onfailure and
#     gate-matcher read the fixture settings through gate-hook.py, the matcher
#     judged against gate-hook.py's MATCHER (read here too, never spelled: a
#     copy of the scripts whose MATCHER gains a name WARNs on the same file);
#     claude-, git- and codex-version against scripts/measured-versions.tsv
#     (read here, never spelled; a copy whose table moves flips the verdict):
#     newer and older WARN, never FAIL, compared by number (2.1.40 is older
#     than 2.1.328); `claude`/`codex` are called with --version and nothing
#     else (a launch is logged and reported, with a planted one as control).
#   - THE MEMORY ROWS (QA-10; D-209, #144): ram-sessions at its 2048 MB a
#     session boundary, counted over the larger of 12 and the claude processes
#     ps shows, CANNOT-ASSESS with no RAM size; user-mcp WARN only on a
#     user-scope server that runs a command, never on a remote or local-scope
#     one, CANNOT-ASSESS on a file it cannot read.
set -eu
. "$(dirname -- "$0")/lib.sh"
ROOT=$(repo_root "$0")
CDPATH= cd -- "$ROOT"
LC_ALL=C; export LC_ALL

fail() { echo "check-env-check: FAIL — $*" >&2; exit 1; }

WORK=$(mktemp -d) || fail "mktemp failed"
# u+rwx first: a case that fails while a mode-000 directory is staged (QA-9)
# would otherwise leave the fixture behind.
trap 'chmod -R u+rwx "$WORK" 2>/dev/null; rm -rf "$WORK"' EXIT INT TERM
WORK=$(CDPATH= cd -- "$WORK" && pwd -P)

# The real tools env-check.sh may use that are not stubbed, by symlink, so
# the PATH can hold nothing else (that is how "python3 missing" is staged).
STD="$WORK/std"; mkdir -p "$STD"
for t in awk sed grep dirname basename cat id git cmp; do
	p=$(command -v "$t") || fail "no $t on this machine's PATH"
	ln -s "$p" "$STD/$t"
done
PY=$(command -v python3) || fail "no python3 (the hermetic tier needs one)"

# The table and the matcher the rows judge against, read from the repo, never
# spelled here (D-248): a re-measure that moves a row, or a tool added to
# gate-hook.py's MATCHER (#157), moves this check with it.
MVT="$ROOT/scripts/measured-versions.tsv"
mv_of() { awk -F'\t' -v n="$1" '$1 == n { print $2; exit }' "$MVT"; }
MV_CLAUDE=$(mv_of claude); MV_CODEX=$(mv_of codex); MV_GIT=$(mv_of git)
[ -n "$MV_CLAUDE" ] && [ -n "$MV_CODEX" ] && [ -n "$MV_GIT" ] || fail "no claude, codex and git rows in $MVT"
ENTRY=$("$PY" -I -B "$ROOT/scripts/gate-hook.py" entry) || fail "gate-hook.py entry failed"
GM=$("$PY" -I -c 'import json, sys; print(json.loads(sys.argv[1])["matcher"])' "$ENTRY")
GM_LAST=${GM##*|}; GM_HEAD=${GM%|*}
[ "$GM_HEAD" != "$GM" ] || fail "gate-hook.py's MATCHER $GM names one tool; QA-11's miss arm drops its last"
GM_SHOW=$(printf '%s' "$GM" | sed 's/|/, /g')
# gate_entry <matcher> <block|none> — README's entry under <matcher>, with or
# without its onFailure key.
gate_entry() {
	"$PY" -I -c 'import json, sys
e = json.loads(sys.argv[1])
e["matcher"] = sys.argv[2]
if sys.argv[3] != "block":
    del e["hooks"][0]["onFailure"]
print(json.dumps(e))' "$ENTRY" "$1" "$2"
}

HOMEFX="$WORK/home"; mkdir -p "$HOMEFX/Library/LaunchAgents" "$HOMEFX/.claude/projects" "$HOMEFX/bin"
TMPFX="$WORK/tmp"; mkdir -p "$TMPFX/claude-$(id -u)"
ETCFX="$WORK/etc"; mkdir -p "$ETCFX"
CO="$WORK/checkout"; mkrepo "$CO"
# core.hooksPath pinned to an empty directory: a global hooksPath would run the
# user's own hooks on this commit, outside the fixture (Codex code pass).
mkdir -p "$WORK/nohooks"; git -C "$CO" config core.hooksPath "$WORK/nohooks"
printf 'x\n' > "$CO/f"; git -C "$CO" add f; git -C "$CO" -c commit.gpgsign=false commit -qm init
LOG="$WORK/log"

# stub <bin dir> <name> <body> — a stub that logs its call, then runs <body>
# with the scenario directory in $SC.
stub() {
	{
		printf '#!/bin/sh\nprintf "%%s %%s\\n" "$(basename -- "$0")" "$*" >> "$STUBLOG"\nSC=$STUB_SCENARIO\n'
		printf '%s\n' "$3"
	} > "$1/$2"
	chmod +x "$1/$2"
}
# mkbin <dir> <tools...> — the stub set for a scenario; a tool left off the
# list is missing on that machine.
# Every set holds the git stub: it answers --version from the scenario
# (git_version, a whole line; default the table's version) and hands every
# other call to the real git, so git-version is the scenario's, not this
# machine's.
mkbin() {
	d=$1; shift; mkdir -p "$d"
	stub "$d" git 'if [ "$*" = --version ]; then if [ -f "$SC/git_version" ]; then cat "$SC/git_version"; else echo "git version '"$MV_GIT"'"; fi; exit 0; fi
exec "'"$STD/git"'" "$@"'
	for t in "$@"; do
		case $t in
		uname) stub "$d" uname 'cat "$SC/os"' ;;
		sw_vers) stub "$d" sw_vers 'echo 27.0.1' ;;
		go) stub "$d" go '[ "${GOTOOLCHAIN:-}" = local ] && [ "${GOTELEMETRY:-}" = off ] || { echo "stub go: not held to the installed toolchain (GOTOOLCHAIN=${GOTOOLCHAIN:-unset}, GOTELEMETRY=${GOTELEMETRY:-unset}); a bare go can download a toolchain" >&2; exit 1; }
case "$1 ${2:-}" in
"version ") echo "go version go$(cat "$SC/go_version") darwin/arm64" ;;
"env GOCACHE") cat "$SC/gocache" ;;
*) echo "stub go: unexpected $*" >&2; exit 1 ;;
esac' ;;
		python3) ln -s "$PY" "$d/python3" ;;
		# claude and codex answer --version only (a whole line from the
		# scenario, default the table's version); any other argv would start a
		# session, and the launch detector below reports it.
		claude) stub "$d" claude '[ "$*" = --version ] || { echo "stub claude: $* would start a session" >&2; exit 1; }
if [ -f "$SC/claude_version" ]; then cat "$SC/claude_version"; else echo "'"$MV_CLAUDE"' (Claude Code)"; fi' ;;
		codex) stub "$d" codex '[ "$*" = --version ] || { echo "stub codex: $* would start a session" >&2; exit 1; }
if [ -f "$SC/codex_version" ]; then cat "$SC/codex_version"; else echo "codex-cli '"$MV_CODEX"'"; fi' ;;
		# buddy answers `diagnose --codex-hooks` from the scenario when it
		# has an answer (QA-8), else nothing. The real diagnose's output is
		# check-install.sh QA-18's, over the binary install.sh built.
		buddy) stub "$d" buddy '[ -f "$SC/buddy_out" ] || exit 0
pwd > "$SC/buddy_cwd"
cat "$SC/buddy_out"; exit "$(cat "$SC/buddy_rc" 2>/dev/null || echo 0)"' ;;
		df) stub "$d" df 'p=$2; m=/System/Volumes/Data
[ -n "${STUB_CACHEVOL:-}" ] && case $p in "$STUB_CACHEVOL"|"$STUB_CACHEVOL"/*) m=$STUB_CACHEVOL ;; esac
[ -n "${STUB_OWNVOL:-}" ] && [ "$p" = "$STUB_OWNVOL" ] && m=$p
echo "Filesystem 1024-blocks Used Available Capacity Mounted on"
echo "/dev/disk3s5 1000 500 $(cat "$SC/df_avail") $(cat "$SC/df_used")% $m"' ;;
		mdutil) stub "$d" mdutil '[ "$1" = -s ] || { echo "stub mdutil: only -s is read-only" >&2; exit 1; }
f=$SC/mdutil; [ -n "${STUB_CACHEVOL:-}" ] && [ "$2" = "$STUB_CACHEVOL" ] && f=$SC/mdutil_cache
case $(cat "$f") in on) printf "%s:\n\tIndexing enabled. \n" "$2" ;; off) printf "%s:\n\tIndexing and searching disabled.\n" "$2" ;; *) printf "%s:\n\tError: unknown indexing state.\n" "$2" ;; esac' ;;
		ps) stub "$d" ps '[ -e "$SC/ps_empty" ] && exit 1
# One process table, printed as whichever of the two samples is asked for: the
# arguments (pid=,args=) or the names (rss=,pcpu=,pid=,comm=). The rows a
# scenario adds are lines of pid|argv[0]|arguments|name in ps_rows, the name
# given only where it is not argv[0] (Linux).
case "$*" in *args=*)
	case "$*" in *pid=,args=*) ;; *) echo "stub ps: the arguments need their pid" >&2; exit 1 ;; esac
	[ ! -e "$SC/ps_noargs" ] || exit 1
	i=0; while [ "$i" -lt "$(cat "$SC/claude_n" 2>/dev/null || echo 0)" ]; do echo " $((5000 + i)) /Users/u/.local/bin/claude --resume"; i=$((i + 1)); done
	[ ! -s "$SC/ps_rows" ] || awk -F"|" "{ print \" \" \$1, \$2 (\$3 == \"\" ? \"\" : \" \" \$3) }" "$SC/ps_rows"
	exit 0 ;;
esac
echo " 1000  0.1   11 /usr/libexec/other"
[ ! -s "$SC/ps_rows" ] || awk -F"|" "{ print \" 250000  1.0\", \$1, (\$4 == \"\" ? \$2 : \$4) }" "$SC/ps_rows"
[ -s "$SC/fseventsd" ] && echo " $(cat "$SC/fseventsd")   12 /System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/FSEvents.framework/Versions/A/Support/fseventsd"
i=0; while [ "$i" -lt "$(cat "$SC/claude_n" 2>/dev/null || echo 0)" ]; do echo " 250000  1.0 $((5000 + i)) /Users/u/.local/bin/claude"; i=$((i + 1)); done
echo " 3000  0.0   13 /usr/local/bin/claude-helper"
echo " 2000  0.0    1 /sbin/launchd"' ;;
		sysctl) stub "$d" sysctl '[ "$*" = "-n hw.memsize" ] || { echo "stub sysctl: $* is not the one read" >&2; exit 1; }
[ -s "$SC/memsize" ] || { echo "sysctl: unknown oid" >&2; exit 1; }
cat "$SC/memsize"' ;;
		tmutil) stub "$d" tmutil 'case $1 in
destinationinfo) if [ "$(cat "$SC/tm_dest")" = none ]; then echo "tmutil: No destinations configured."; exit 1; else echo "Name : Backup"; fi ;;
isexcluded) echo "[$(cat "$SC/tm_excluded")]  $2" ;;
*) echo "stub tmutil: $1 is not read-only" >&2; exit 1 ;;
esac' ;;
		pmset) stub "$d" pmset '[ "$1 $2" = "-g custom" ] || { echo "stub pmset: $* is not a read" >&2; exit 1; }
printf "Battery Power:\n sleep                1\nAC Power:\n displaysleep         0\n"
[ "$(cat "$SC/pm_sleep")" = absent ] || printf " sleep                %s\n" "$(cat "$SC/pm_sleep")"
printf " disksleep            10\n"' ;;
		du) stub "$d" du '[ -e "$SC/du_fail" ] && { echo "du: $3: Permission denied" >&2; exit 1; }
printf "%s\t%s\n" "$(cat "$SC/du_kb")" "$3"' ;;
		crontab) stub "$d" crontab 'if [ -s "$SC/crontab" ]; then cat "$SC/crontab"; else echo "crontab: no crontab" >&2; exit 1; fi' ;;
		# Mutators a careless edit might reach for: stubbed so the log, not the
		# machine, sees them.
		sudo|killall|caffeinate|launchctl) stub "$d" "$t" 'exit 0' ;;
		*) fail "mkbin: no stub for $t" ;;
		esac
	done
}

# scenario <dir> key=value... — the answers the stubs read.
scenario() {
	d=$1; shift; mkdir -p "$d"
	for kv in "$@"; do printf '%s\n' "${kv#*=}" > "$d/${kv%%=*}"; done
}

# run <bin> <scenario> [args...] — env-check (FX_SCRIPT, default this
# checkout's) under the fixture; output in
# $out, status in $rc, the log cleared first.
# Every run, not only the ones a case thinks of (Codex code pass: a write in
# one verdict arm escapes a case that checks another), is held to: nothing
# written or changed under the fixture (names AND contents), no mutating call
# in the log.
run() {
	bin=$1; sc=$2; shift 2
	: > "$LOG"
	_before=$(snapshot)
	# FX_HOME (default the fixture HOME; empty is staged as empty), FX_SUMMARIES
	# (the process value of the summaries knob), FX_CODEMODE (Code Mode's, D-190),
	# FX_SHELL (SHELL, QA-12), FX_BASH_ENV, FX_ZDOTDIR (QA-12) and FX_CODEX_HOME
	# are the per-case environment; unset, each is absent from the run.
	# FX_HOME_UNSET (any value) runs with no HOME at all; FX_SH names the
	# interpreter (default /bin/sh: dash on CI's Linux, which leaves SHELL
	# unset where macOS's bash fills it from the user database). A case sets
	# one, runs, and unsets it: `V=x run` would keep V after a function in sh.
	out=$(cd "$CO" && env -i HOME="${FX_HOME-$HOMEFX}" PATH="$bin:$STD" STUBLOG="$LOG" STUB_SCENARIO="$sc" \
		STUB_CACHEVOL="${STUB_CACHEVOL:-}" STUB_OWNVOL="${STUB_OWNVOL:-}" BUDDY_ENV_CHECK_TMP="$TMPFX" BUDDY_ENV_CHECK_ETC="$ETCFX" \
		${FX_SUMMARIES+"CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES=$FX_SUMMARIES"} \
		${FX_CODEMODE+"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=$FX_CODEMODE"} \
		${FX_CODEX_HOME+"CODEX_HOME=$FX_CODEX_HOME"} ${FX_SHELL+"SHELL=$FX_SHELL"} \
		${FX_BASH_ENV+"BASH_ENV=$FX_BASH_ENV"} ${FX_ZDOTDIR+"ZDOTDIR=$FX_ZDOTDIR"} \
		${FX_HOME_UNSET+/usr/bin/env -u HOME} "${FX_SH:-/bin/sh}" "${FX_SCRIPT:-$ROOT/scripts/env-check.sh}" "$@" 2>&1) && rc=0 || rc=$?
	[ "$_before" = "$(snapshot)" ] || fail "a run ($*) wrote into the fixture:
$out"
	[ -z "$(mutations "$LOG")" ] || fail "a run ($*) made a mutating call: $(mutations "$LOG")"
}

# mutations <log> — every logged call that would change the machine, and
# every claude or codex call but `--version` (one that would start a session).
mutations() {
	{
		grep -E '^(sysctl -w|sysctl [^ ]*=|go env -w|go env -u|mdutil -i|mdutil -E|mdutil -X|tmutil (add|remove)exclusion|pmset -c|pmset -a|pmset -b|killall|sudo|caffeinate|launchctl|crontab -[er]|git .*worktree (move|add|remove|prune))' "$1"
		grep -E '^(claude|codex) ' "$1" | grep -vxE '(claude|codex) --version'
	} || true
}
# The control: a planted pair of mutating calls, through the same stubs, that
# the detector MUST report, beside a read it must NOT.
CTL="$WORK/ctl"; mkbin "$CTL" go mdutil sudo claude codex
: > "$LOG"
env PATH="$CTL:$STD" STUBLOG="$LOG" STUB_SCENARIO="$WORK/none" /bin/sh -c 'go env -w GOCACHE=/x >/dev/null 2>&1; sudo mdutil -i off / >/dev/null 2>&1; mdutil -s / >/dev/null 2>&1; claude --version >/dev/null 2>&1; codex --version >/dev/null 2>&1; git --version >/dev/null 2>&1; claude -p hi >/dev/null 2>&1; codex exec x >/dev/null 2>&1' || true
got=$(mutations "$LOG" | sed 's/ .*//' | tr '\n' ' ')
[ "$got" = "go sudo claude codex " ] || fail "the mutation detector reported '$got' of its planted control, want 'go sudo claude codex ' — the gate is broken, not the script"

# snapshot — the fixture tree's names and every regular file's checksum, so an
# overwrite of an existing file shows as well as a new one (Codex code pass).
# find's complaint about a mode-000 directory (QA-9 stages two) is part of the
# snapshot, not noise on the terminal: the same before and after.
# scripts/__pycache__ is in it too: env-check imports gate-hook.py, and
# without -B Python writes bytecode beside it, outside the fixture (Codex
# code pass).
snapshot() {
	find "$HOMEFX" "$CO" "$TMPFX" "$ETCFX" "$ROOT/scripts" -path "$ROOT/scripts/*" ! -path "$ROOT/scripts/__pycache__*" -prune -o -print 2>&1 | sort
	find "$HOMEFX" "$CO" "$TMPFX" "$ETCFX" "$ROOT/scripts/__pycache__" -type f -print 2>/dev/null | sort | while IFS= read -r f; do if [ -r "$f" ]; then cksum < "$f"; else ls -l "$f"; fi; done
}
# The control: a changed byte in an existing file moves the snapshot.
_s0=$(snapshot); printf 'y\n' > "$CO/f"; _s1=$(snapshot); printf 'x\n' > "$CO/f"
[ "$_s0" != "$_s1" ] || fail "the snapshot did not see an overwrite of an existing file — the gate is broken, not the script"
[ "$_s0" = "$(snapshot)" ] || fail "the snapshot control did not restore"

# verdicts <out> — the verdict column of every check line, in order.
verdicts() { printf '%s\n' "$1" | sed -n 's/^\[\([A-Z-]*\)\] *\([a-z-]*\) .*/\1 \2/p'; }
# shape <out> — one fix line under every non-PASS, none under a PASS, and the
# count line equal to the lines.
shape() {
	printf '%s\n' "$1" | awk '
		/^\[/ { if (pending) { bad = bad " no-fix:" pname } v = $1; pname = $2; pending = (v != "[PASS]"); n[v]++; next }
		/^ *fix: / { if (!pending) bad = bad " fix-under-pass:" pname; pending = 0; next }
		/^env-check: [0-9]+ PASS/ {
			if (pending) bad = bad " no-fix:" pname
			pending = 0
			split($0, a, /[ ,]+/)
			if (a[2] != n["[PASS]"] + 0 || a[4] != n["[WARN]"] + 0 || a[6] != n["[FAIL]"] + 0 || a[8] != n["[CANNOT-ASSESS]"] + 0) bad = bad " count-line"
		}
		END { print bad }'
}

ALL="uname sw_vers go python3 buddy claude df mdutil ps tmutil pmset du crontab sysctl sudo killall caffeinate launchctl"

# QA-1: a good machine: every check PASS, exit 0, nothing written, no fix line.
BIN_A="$WORK/bin-a"; mkbin "$BIN_A" $ALL
SC_A="$WORK/sc-a"
scenario "$SC_A" os=Darwin go_version=1.27.1 gocache="$HOMEFX/Library/Caches/go-build" df_avail=104857600 df_used=50 \
	mdutil=off fseventsd="2048  0.3" tm_dest=none tm_excluded=Excluded pm_sleep=0 du_kb=1048576 \
	memsize=68719476736 claude_n=3
# user-mcp's good file: a remote user-scope server and a LOCAL-scope one that
# runs a command, neither of which starts a process in every session.
CJ="$HOMEFX/.claude.json"
GOODCJ='{"mcpServers": {"docs": {"type": "http", "url": "https://example.invalid/mcp"}}, "projects": {"/p": {"mcpServers": {"pw": {"command": "npx"}}}}}'
printf '%s\n' "$GOODCJ" > "$CJ"
printf '<plist><string>%s</string></plist>\n' 'go clean -cache' > "$HOMEFX/Library/LaunchAgents/com.example.trim.plist"
: > "$TMPFX/claude-$(id -u)/one"
SET="$HOMEFX/.claude/settings.json"
GOODSET='{"env": {"CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES": "1"}, "hooks": {"PreToolUse": ['"$ENTRY"']}}'
printf '%s\n' "$GOODSET" > "$SET"
before=$(snapshot)
run "$BIN_A" "$SC_A" --checkout "$CO"
[ "$rc" -eq 0 ] || fail "QA-1: a good machine must exit 0 (rc=$rc):
$out"
[ "$(printf '%s\n' "$out" | grep -c '^\[PASS\]')" -eq 22 ] || fail "QA-1: want 22 PASS lines:
$out"
printf '%s\n' "$out" | grep -q 'fix:' && fail "QA-1: a PASS has a fix line:
$out"
printf '%s\n' "$out" | grep -qx 'env-check: 22 PASS, 0 WARN, 0 FAIL, 0 CANNOT-ASSESS\. A WARN is advice; only a FAIL exits non-zero\.' || fail "QA-1: the count line:
$out"
printf '%s\n' "$out" | grep -q '^env-check: not repeated here: hooks, the gate entry.s command and timeout, chat and handoff size (sh scripts/install.sh reports them); language servers (buddy init); harness compatibility (buddy diagnose)\.$' || fail "QA-1: the footer must name what install.sh, buddy init and buddy diagnose report:
$out"
[ -z "$(mutations "$LOG")" ] || fail "QA-1: a mutating call was made: $(mutations "$LOG")"
[ "$before" = "$(snapshot)" ] || fail "QA-1: the run wrote into the fixture"
# The stubs were reached (the control that the scenario drove the verdicts):
# each read-only command appears in the log at least once.
for t in uname go df mdutil ps tmutil pmset du sysctl claude git; do
	grep -q "^$t " "$LOG" || fail "QA-1: $t was never called; the PASS lines came from somewhere else"
done

# QA-1b (#135): a buddy on PATH that is NOT the file install builds at
# $HOME/bin/buddy (the one the hooks name) is a WARN naming both: the commit
# gate and every typed verb run the PATH one, and a stale copy is refused on a
# newer ledger (D-037) while this row said PASS. Never a fix applied. The
# control: the same file reached through a link is the PASS of QA-1.
printf '#!/bin/sh\n' > "$HOMEFX/bin/buddy"; chmod +x "$HOMEFX/bin/buddy"
run "$BIN_A" "$SC_A" --checkout "$CO"
[ "$rc" -eq 0 ] || fail "QA-1b: a shadowing buddy is a WARN and must not fail the run (rc=$rc)"
verdicts "$out" | grep -qx 'WARN path-bin' || fail "QA-1b: a buddy on PATH other than \$HOME/bin/buddy must WARN:
$out"
printf '%s\n' "$out" | grep -qF "$BIN_A/buddy" || fail "QA-1b: the WARN names the PATH copy:
$out"
printf '%s\n' "$out" | grep -qF "$HOMEFX/bin/buddy" || fail "QA-1b: the WARN names the installed copy:
$out"
[ -z "$(shape "$out")" ] || fail "QA-1b: shape:$(shape "$out")
$out"
[ -z "$(mutations "$LOG")" ] || fail "QA-1b: a mutating call was made: $(mutations "$LOG")"
rm -f "$HOMEFX/bin/buddy"; ln -s "$BIN_A/buddy" "$HOMEFX/bin/buddy"
run "$BIN_A" "$SC_A" --checkout "$CO"
verdicts "$out" | grep -qx 'PASS path-bin' || fail "QA-1b: the same file through a link is a PASS (the control):
$out"
rm -f "$HOMEFX/bin/buddy"

# QA-2: a subfolder of an INDEXED volume is CANNOT-ASSESS, never PASS, and a
# .noindex cache is PASS on the same volume by its name; fseventsd busy on CPU
# alone is a WARN pointing at the spotlight lines.
SC_A2="$WORK/sc-a2"; cp -R "$SC_A" "$SC_A2"
scenario "$SC_A2" mdutil=on gocache="$HOMEFX/Library/Caches/go-build.noindex" fseventsd="1232 99.7"
run "$BIN_A" "$SC_A2" --checkout "$CO"
[ "$rc" -eq 0 ] || fail "QA-2: CANNOT-ASSESS and WARN must not fail the run (rc=$rc)"
verdicts "$out" | grep -qx 'CANNOT-ASSESS checkout-spotlight' || fail "QA-2: a subfolder of an indexed volume must be CANNOT-ASSESS:
$out"
printf '%s\n' "$out" | grep -q 'privacy list is unreadable without sudo' || fail "QA-2: the CANNOT-ASSESS must say why it could not tell"
verdicts "$out" | grep -qx 'PASS go-cache-spotlight' || fail "QA-2: a .noindex cache on an indexed volume is PASS by its name:
$out"
verdicts "$out" | grep -qx 'WARN fseventsd' || fail "QA-2: fseventsd at 99.7% CPU is a WARN:
$out"
printf '%s\n' "$out" | grep -q 'fix: the two spotlight lines above' || fail "QA-2: the CPU WARN's fix points at the spotlight lines"
[ -z "$(shape "$out")" ] || fail "QA-2: shape:$(shape "$out")
$out"

# QA-3: a bad machine. Old Go and a near-full disk FAIL; every advice check
# WARNs; the checkout is its own indexed volume (the sudo mdutil fix); exit
# 1; one fix line under each; still nothing written and nothing mutated.
BIN_B="$WORK/bin-b"; mkbin "$BIN_B" uname sw_vers go df mdutil ps tmutil pmset du crontab sudo killall caffeinate launchctl
BIN_B3="$WORK/bin-b3"; mkbin "$BIN_B3" uname sw_vers go python3 df mdutil ps tmutil pmset du crontab sysctl claude sudo killall caffeinate launchctl
SC_B="$WORK/sc-b"
scenario "$SC_B" os=Darwin go_version=1.25.3 gocache="$HOMEFX/Library/Caches/go-build" df_avail=1048576 df_used=99 \
	mdutil=on fseventsd="2097152  3.0" tm_dest=yes tm_excluded=Included pm_sleep=10 du_kb=6291456 \
	memsize=25769803776 claude_n=15 claude_version='99.0.0 (Claude Code)' git_version='git version 99.1.0'
printf '%s\n' '{"mcpServers": {"pw": {"command": "npx", "args": ["-y", "x"]}, "fs": {"type": "stdio", "command": "node"}, "docs": {"type": "http", "url": "https://example.invalid/mcp"}}}' > "$CJ"
rm -f "$HOMEFX/Library/LaunchAgents/com.example.trim.plist"
git -C "$CO" worktree add -q "$TMPFX/wt-under-tmp" HEAD
printf '{"sandbox": {"enabled": true}, "env": {"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE": "1"}, "hooks": {"PreToolUse": [%s]}}\n' "$(gate_entry "$GM_HEAD" none)" > "$SET"
mkdir -p "$HOMEFX/.agents/skills/buddy"
sed 's/Claude Code/Codex/g; s/CLAUDE\.md/AGENTS.md/g' "$ROOT/skills/buddy/SKILL.md" > "$HOMEFX/.agents/skills/buddy/SKILL.md"
before=$(snapshot)
STUB_OWNVOL="$CO" run "$BIN_B3" "$SC_B" --checkout "$CO"
[ "$rc" -eq 1 ] || fail "QA-3: a FAIL must exit 1 (rc=$rc):
$out"
want='PASS platform
FAIL toolchain
WARN path-bin
FAIL disk-free
WARN go-cache-spotlight
WARN checkout-spotlight
WARN fseventsd
WARN ram-sessions
WARN go-cache-trim
WARN time-machine
WARN ac-sleep
WARN worktrees-tmp
WARN scratch
WARN sandbox
WARN summaries
WARN code-mode
WARN user-mcp
WARN codex-skill-copy
WARN gate-onfailure
WARN gate-matcher
WARN claude-version
WARN git-version'
[ "$(verdicts "$out")" = "$want" ] || fail "QA-3: verdicts:
$(verdicts "$out")
want:
$want
$out"
[ -z "$(shape "$out")" ] || fail "QA-3: shape:$(shape "$out")
$out"
printf '%s\n' "$out" | grep -q 'fix: sudo mdutil -i off ' || fail "QA-3: the own-volume fix names sudo mdutil -i off"
printf '%s\n' "$out" | grep -q 'go env -w GOCACHE=.*\.noindex.*no sudo; reversible' || fail "QA-3: the cache fix is the no-sudo reversible one"
printf '%s\n' "$out" | grep -q 'fix: sudo tmutil addexclusion -p .*sudo; reversible' || fail "QA-3: the Time Machine fix says sudo and reversible"
printf '%s\n' "$out" | grep -q 'sudo killall fseventsd (sudo;' || fail "QA-3: the fseventsd fix says sudo"
printf '%s\n' "$out" | grep -q 'worktree(s) under '"$TMPFX"':.*wt-under-tmp' || fail "QA-3: the /tmp worktree is named:
$out"
printf '%s\n' "$out" | grep -q 'not installed yet' || fail "QA-3: no buddy anywhere reads as not installed"
printf '%s\n' "$out" | grep -q 'irreversible' || fail "QA-3: the scratch fix says irreversible"
printf '%s\n' "$out" | grep -q 'fix: "env": {"CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES": "1"} in .*(no sudo; reversible' || fail "QA-3: the summaries fix line:
$out"
printf '%s\n' "$out" | grep -q '^\[WARN\] *ram-sessions *24 GB RAM over 15 sessions (the larger of a 12-session fleet and the 15 Claude Code process(es) running now, every repository.s) is 1638 MB a session (advice under 2048' || fail "QA-3: ram-sessions prints RAM, sessions, per session and the threshold:
$out"
printf '%s\n' "$out" | grep -q '^\[WARN\] *user-mcp *2 user-scope MCP server(s) in .*\.claude\.json run a command (and 1 remote): each starts a process in EVERY Claude Code session' || fail "QA-3: user-mcp counts the two that run a command, typed or not:
$out"
printf '%s\n' "$out" | grep -q 'fix: claude mcp list names them; re-add one most sessions never use with claude mcp add --scope project .*(no sudo; reversible' || fail "QA-3: the user-mcp fix line:
$out"
[ -z "$(mutations "$LOG")" ] || fail "QA-3: a mutating call was made: $(mutations "$LOG")"
[ "$before" = "$(snapshot)" ] || fail "QA-3: the run wrote into the fixture"

# QA-4: a buddy built but not on PATH is the PATH advice, not "not installed";
# a missing python3 is a WARN on toolchain with go and git fine.
SC_B2="$WORK/sc-b2"; cp -R "$SC_B" "$SC_B2"; scenario "$SC_B2" go_version=1.26.8
printf '#!/bin/sh\n' > "$HOMEFX/bin/buddy"; chmod +x "$HOMEFX/bin/buddy"
STUB_OWNVOL="$CO" run "$BIN_B" "$SC_B2" --checkout "$CO"
printf '%s\n' "$out" | grep -q 'is built but \$HOME/bin is not on this shell'"'"'s PATH' || fail "QA-4: a built buddy off PATH:
$out"
verdicts "$out" | grep -qx 'WARN toolchain' || fail "QA-4: no python3 with go 1.26.8 is a WARN, not a FAIL:
$out"
printf '%s\n' "$out" | grep -q 'python3 MISSING' || fail "QA-4: the WARN names python3"
# ...and with no python3 to run gate-hook.py's decode, a settings file that
# exists is not read some other way: both settings rows CANNOT-ASSESS
# (QA-3, the same file with python3, is the control: WARN on both).
for r in sandbox summaries code-mode user-mcp gate-onfailure gate-matcher; do
	verdicts "$out" | grep -qx "CANNOT-ASSESS $r" || fail "QA-4: no python3 must leave $r CANNOT-ASSESS:
$out"
done
printf '%s\n' "$out" | grep -q 'no python3 to decode it' || fail "QA-4: the CANNOT-ASSESS names the missing python3"
rm -f "$HOMEFX/bin/buddy"

# QA-5: not macOS, the tools missing: CANNOT-ASSESS where a tool is missing,
# never PASS; a trim in crontab is found; exit 0.
BIN_C="$WORK/bin-c"; mkbin "$BIN_C" uname go python3 buddy df ps du crontab
SC_C="$WORK/sc-c"
scenario "$SC_C" os=Linux go_version=1.27.0 gocache="$HOMEFX/.cache/go-build" df_avail=104857600 df_used=40 \
	fseventsd= du_kb=1024 crontab='0 */3 * * * go clean -cache'
git -C "$CO" worktree remove --force "$TMPFX/wt-under-tmp"
printf '%s\n' "$GOODSET" > "$SET"; rm -rf "$HOMEFX/.agents"; printf '%s\n' "$GOODCJ" > "$CJ"
run "$BIN_C" "$SC_C" --checkout "$CO"
[ "$rc" -eq 0 ] || fail "QA-5: CANNOT-ASSESS must not fail the run (rc=$rc):
$out"
want='WARN platform
PASS toolchain
PASS path-bin
PASS disk-free
CANNOT-ASSESS go-cache-spotlight
CANNOT-ASSESS checkout-spotlight
CANNOT-ASSESS fseventsd
CANNOT-ASSESS ram-sessions
PASS go-cache-trim
CANNOT-ASSESS time-machine
CANNOT-ASSESS ac-sleep
PASS worktrees-tmp
PASS scratch
PASS sandbox
PASS summaries
PASS code-mode
PASS user-mcp
PASS codex-skill-copy
PASS gate-onfailure
PASS gate-matcher
CANNOT-ASSESS claude-version
PASS git-version'
[ "$(verdicts "$out")" = "$want" ] || fail "QA-5: verdicts:
$(verdicts "$out")
want:
$want
$out"
[ -z "$(shape "$out")" ] || fail "QA-5: shape:$(shape "$out")
$out"
printf '%s\n' "$out" | grep -q 'scheduled: crontab' || fail "QA-5: the crontab trim was not found"
[ -z "$(mutations "$LOG")" ] || fail "QA-5: a mutating call was made: $(mutations "$LOG")"

# QA-7: a read that failed is CANNOT-ASSESS, never PASS (Codex code pass): a
# checkout that is not a directory (no mount to judge, no worktrees to list),
# a du that fails on the transcripts, a crontab whose only trim line is a
# comment and a plist that only SETS GOCACHE (neither schedules anything).
# QA-1 is the control: the same checks PASS when the reads succeed.
SC_D="$WORK/sc-d"; cp -R "$SC_A" "$SC_D"
scenario "$SC_D" crontab='# 0 */3 * * * go clean -cache'
: > "$SC_D/du_fail"
printf '<plist><key>EnvironmentVariables</key><dict><key>GOCACHE</key><string>/x</string></dict></plist>\n' > "$HOMEFX/Library/LaunchAgents/com.example.env.plist"
printf '{"env": \n' > "$SET"
printf '{"mcpServers": \n' > "$CJ"
mkdir -p "$HOMEFX/.agents/skills/buddy/SKILL.md"
run "$BIN_A" "$SC_D" --checkout "$WORK/missing"
[ "$rc" -eq 0 ] || fail "QA-7: CANNOT-ASSESS must not fail the run (rc=$rc):
$out"
for v in 'CANNOT-ASSESS checkout-spotlight' 'CANNOT-ASSESS worktrees-tmp' 'CANNOT-ASSESS scratch' 'WARN go-cache-trim' \
	'CANNOT-ASSESS sandbox' 'CANNOT-ASSESS summaries' 'CANNOT-ASSESS code-mode' 'CANNOT-ASSESS user-mcp' 'CANNOT-ASSESS codex-skill-copy' \
	'CANNOT-ASSESS gate-onfailure' 'CANNOT-ASSESS gate-matcher'; do
	verdicts "$out" | grep -qx "$v" || fail "QA-7: want '$v' when the read fails:
$out"
done
printf '%s\n' "$out" | grep -q 'is not a directory' || fail "QA-7: the missing checkout is named as such"
printf '%s\n' "$out" | grep -q 'du failed or no permission' || fail "QA-7: the failed du is named"
[ -z "$(shape "$out")" ] || fail "QA-7: shape:$(shape "$out")
$out"
printf '%s\n' "$out" | grep -q 'is not JSON this check can read (JSONDecodeError)' || fail "QA-7: the malformed settings file is named as unreadable:
$out"
printf '%s\n' "$out" | grep -q "could not establish absence or equality for: $HOMEFX/.agents/skills/buddy/SKILL.md" || fail "QA-7: a SKILL.md that is a directory is named:
$out"
rm -f "$HOMEFX/Library/LaunchAgents/com.example.env.plist"; rm -rf "$HOMEFX/.agents"; printf '%s\n' "$GOODSET" > "$SET"; printf '%s\n' "$GOODCJ" > "$CJ"
# A go stub that sees the holding env is the control that the script sets it:
# QA-1's toolchain PASS came through this stub, which refuses without it.
grep -q '^go version' "$LOG" || fail "QA-7: go version was not reached"

# QA-6: --list runs nothing and names every check; --help exits 0; an
# unknown flag and a positional are refused, exit 2, `refused:` last.
run "$BIN_A" "$SC_A" --checkout "$CO" --list
[ "$rc" -eq 0 ] || fail "QA-6: --list rc=$rc"
[ ! -s "$LOG" ] || fail "QA-6: --list ran a command: $(cat "$LOG")"
[ "$(printf '%s\n' "$out" | wc -l | tr -d ' ')" -eq 25 ] || fail "QA-6: --list must name the 25 checks:
$out"
for c in platform toolchain path-bin disk-free go-cache-spotlight checkout-spotlight fseventsd ram-sessions go-cache-trim time-machine ac-sleep worktrees-tmp scratch sandbox summaries code-mode user-mcp codex-skill-copy gate-onfailure gate-matcher claude-version git-version codex-version codex-gate login-profile-cd; do
	printf '%s\n' "$out" | grep -q "^$c " || fail "QA-6: --list does not name $c"
done
run "$BIN_A" "$SC_A" --checkout "$CO" --help
[ "$rc" -eq 0 ] && printf '%s\n' "$out" | grep -q '^usage: sh scripts/env-check.sh' || fail "QA-6: --help (rc=$rc):
$out"
run "$BIN_A" "$SC_A" --checkout "$CO" --bogus
[ "$rc" -eq 2 ] || fail "QA-6: an unknown flag must exit 2 (rc=$rc)"
[ "$(printf '%s\n' "$out" | tail -1)" = "refused: unknown flag --bogus" ] || fail "QA-6: the refusal line:
$out"
run "$BIN_A" "$SC_A" --checkout "$CO" stray
[ "$rc" -eq 2 ] && printf '%s\n' "$out" | tail -1 | grep -q '^refused: ' || fail "QA-6: a positional must be refused (rc=$rc):
$out"
[ ! -s "$LOG" ] || fail "QA-6: a refused call ran a command"

# QA-8 (Codex report B1): the Codex row. No ~/.codex is no row (QA-1's 15
# PASS are the control: HOMEFX has none). With one: no hooks.json is WARN NOT
# WIRED; a gate diagnose lists clean is PASS (the positive control, and the
# one that proves diagnose was asked: its argv is in the log); a gate drawing
# findings is WARN; an unreadable file, a diagnose refusal, and a config.toml
# hooks table beside no hooks.json are CANNOT-ASSESS; config.toml's
# `[hooks.state]` (trust state) alone is not a hooks table. Each run is held to
# the same no-write rule, Codex's directory included.
# row <name> — that row's line of the last run, with its fix line.
row() { printf '%s\n' "$out" | awk -v n="$1" '$2 == n { p = 1; print; next } p && /^ *fix: / { print } { p = 0 }'; }
CX="$HOMEFX/.codex"; mkdir -p "$CX"
SC_X="$WORK/sc-x"; cp -R "$SC_A" "$SC_X"
codex_row() { printf '%s\n' "$1" | grep 'codex-gate'; }
printf '[hooks.state]\n[hooks.state."%s/hooks.json:pre_tool_use:0:0"]\ntrusted_hash = "x"\n' "$CX" > "$CX/config.toml"
run "$BIN_A" "$SC_X" --checkout "$CO"
codex_row "$out" | grep -q '^\[WARN\] *codex-gate *NOT WIRED: no .*/hooks.json: a Codex session here patches peer-held files unrefused' ||
	fail "QA-8: no hooks.json must be WARN NOT WIRED (hooks.state alone is no hooks table):
$out"
[ -z "$(shape "$out")" ] || fail "QA-8: shape:$(shape "$out")"
grep -q '^buddy diagnose' "$LOG" && fail "QA-8: diagnose was run with no hooks.json to read"
printf '[[hooks.PreToolUse]]\nmatcher = ".*"\n' >> "$CX/config.toml"
run "$BIN_A" "$SC_X" --checkout "$CO"
codex_row "$out" | grep -q '^\[CANNOT-ASSESS\] *codex-gate *no .*hooks.json; .*config.toml declares hooks too' ||
	fail "QA-8: a config.toml hooks table beside no hooks.json must be CANNOT-ASSESS:
$out"
printf '[["hooks".PreToolUse]]\nmatcher = ".*"\n' > "$CX/config.toml"
run "$BIN_A" "$SC_X" --checkout "$CO"
codex_row "$out" | grep -q '^\[CANNOT-ASSESS\] *codex-gate *no .*hooks.json; .*config.toml declares hooks too' ||
	fail "QA-8: a quoted hooks table key must still be CANNOT-ASSESS (Codex code pass):
$out"
printf '[hooks.state]\n' > "$CX/config.toml"
# A gate diagnose lists clean is read again for onFailure (#208), through
# gate-hook.py's decode and gate_hooks: diagnose is stubbed here, so the
# file's gate hooks are what decide. cxhooks <hook object>... writes them as
# one PreToolUse entry. With the key on every gate hook: PASS, the positive
# control for the WARN and CANNOT-ASSESS arms below.
cxhooks() { python3 -I -c 'import json, sys
print(json.dumps({"hooks": {"PreToolUse": [{"matcher": "^(apply_patch|Bash)$", "hooks": [json.loads(a) for a in sys.argv[1:]]}]}}))' "$@" > "$CX/hooks.json"; }
CXG='{"type": "command", "command": "{ BUDDY_HARNESS=codex /abs/buddy gate; } 2>/dev/null || { echo \"refusing\" >&2; exit 2; }"'
CXB=$CXG', "onFailure": "block"}'
cxhooks "$CXB" '{"type": "command", "command": "/usr/bin/true"}' '{"type": "prompt", "command": "/abs/buddy gate"}'
printf '%s\n' '{"schema":"x","codex_hooks":{"verdict":"marked","commands":[{"event":"PreToolUse","verb":"gate","marker":"codex"}]}}' > "$SC_X/buddy_out"
run "$BIN_A" "$SC_X" --checkout "$CO"
codex_row "$out" | grep -q '^\[PASS\] *codex-gate *gate wired fail-closed in .*/hooks.json, each of its 1 gate hook(s) with "onFailure": "block" (the file only' || fail "QA-8: a clean gate with onFailure must PASS (a hook that runs no gate, or is no command hook, needs no key):
$out"
grep -q "^buddy diagnose --codex-hooks $CX/hooks.json\$" "$LOG" || fail "QA-8: the PASS did not come from buddy diagnose --codex-hooks: $(cat "$LOG")"
# diagnose runs from /, so it judges no repository and reads no ledger.
[ "$(cat "$SC_X/buddy_cwd")" = / ] || fail "QA-8: diagnose ran from $(cat "$SC_X/buddy_cwd"), not /"
[ "$rc" -eq 0 ] && [ -z "$(shape "$out")" ] || fail "QA-8: a PASS row (rc=$rc) shape:$(shape "$out")"
# Without the key: WARN, counted N of M as gate-onfailure counts Claude
# Code's, and the fix names the re-trust the edit costs. A value other than
# "block" is no key.
cxhooks "$CXG}"
run "$BIN_A" "$SC_X" --checkout "$CO"
r=$(row codex-gate)
printf '%s\n' "$r" | grep -q '^\[WARN\] *codex-gate *1 of 1 PreToolUse gate hook(s) in .*/hooks.json lack "onFailure": "block": on Codex 0.173.0 or later a gate that times out or whose shell cannot start lets the patch through (read in Codex.s source, not measured here)$' || fail "QA-8: a gate without onFailure must WARN, counted:
$out"
printf '%s\n' "$r" | grep -q 'fix: add "onFailure": "block" to each such hook object by hand, as docs/USAGE.md "Opt-in wiring" shows; the edit changes the hook.s trust hash, so Codex skips the gate until you trust it again in /hooks (no sudo; reversible: remove the key)$' || fail "QA-8: the onFailure fix line:
$r"
[ "$rc" -eq 0 ] && [ -z "$(shape "$out")" ] || fail "QA-8: an onFailure WARN (rc=$rc) shape:$(shape "$out")"
cxhooks "$CXB" "$CXG"', "onFailure": "continue"}'
run "$BIN_A" "$SC_X" --checkout "$CO"
row codex-gate | grep -q '^\[WARN\] *codex-gate *1 of 2 PreToolUse gate hook(s) in .*/hooks.json lack' || fail "QA-8: one of two gate hooks without block is 1 of 2:
$(row codex-gate)"
# Unread is CANNOT-ASSESS, never PASS: no gate hook gate-hook.py's reading
# finds (diagnose's is stubbed clean), a decode refusal, no python3, no
# gate-hook.py beside the row.
printf '{"hooks":{}}\n' > "$CX/hooks.json"
run "$BIN_A" "$SC_X" --checkout "$CO"
r=$(row codex-gate)
printf '%s\n' "$r" | grep -q '^\[CANNOT-ASSESS\] *codex-gate *the gate in .*/hooks.json is wired fail-closed, but whether its hooks carry "onFailure": "block" is unknown: scripts/gate-hook.py.s reading finds no gate hook in it$' || fail "QA-8: no gate hook found must be CANNOT-ASSESS:
$out"
printf '%s\n' "$r" | grep -q 'fix: read each gate hook.s "onFailure" in Codex.s hooks.json by hand, as the user$' || fail "QA-8: the unread onFailure fix line:
$r"
printf '{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"/abs/buddy gate","onFailure":"block","timeout":NaN}]}]}}\n' > "$CX/hooks.json"
run "$BIN_A" "$SC_X" --checkout "$CO"
row codex-gate | grep -q '^\[CANNOT-ASSESS\] *codex-gate *the gate in .* is unknown: it holds a non-JSON constant NaN$' || fail "QA-8: a decode refusal must be CANNOT-ASSESS:
$out"
cxhooks "$CXB"
BIN_XNP="$WORK/bin-xnp"; mkbin "$BIN_XNP" $(printf '%s\n' $ALL | grep -vx python3)
run "$BIN_XNP" "$SC_X" --checkout "$CO"
row codex-gate | grep -q '^\[CANNOT-ASSESS\] *codex-gate *the gate in .* is unknown: no python3 to read it with$' || fail "QA-8: no python3 must be CANNOT-ASSESS:
$out"
NOGH="$WORK/nogh/scripts"; mkdir -p "$NOGH"
cp "$ROOT/scripts/env-check.sh" "$ROOT/scripts/codex-gate-row.sh" "$ROOT/scripts/measured-versions.tsv" "$NOGH/"
FX_SCRIPT="$NOGH/env-check.sh"; run "$BIN_A" "$SC_X" --checkout "$CO"; unset FX_SCRIPT
row codex-gate | grep -q '^\[CANNOT-ASSESS\] *codex-gate *the gate in .* is unknown: no scripts/gate-hook.py to read it with$' || fail "QA-8: no gate-hook.py must be CANNOT-ASSESS:
$out"
printf '%s\n' '{"codex_hooks":{"verdict":"marked","commands":[{"event":"PreToolUse","verb":"gate","marker":"codex","finding":"the gate is not wrapped fail-closed"}]}}' > "$SC_X/buddy_out"
run "$BIN_A" "$SC_X" --checkout "$CO"
codex_row "$out" | grep -q '^\[WARN\] *codex-gate *NOT WIRED: the gate in .* draws findings' || fail "QA-8: a gate with findings must be WARN:
$out"
printf '%s\n' '{"codex_hooks":{"verdict":"no_buddy_command_recognized","commands":[{"event":"PreToolUse","finding":"no PreToolUse buddy gate recognized in this layer"}]}}' > "$SC_X/buddy_out"
run "$BIN_A" "$SC_X" --checkout "$CO"
codex_row "$out" | grep -q '^\[WARN\] *codex-gate *NOT WIRED: .*runs no buddy gate on PreToolUse' || fail "QA-8: a layer with no gate must be WARN:
$out"
printf 'refused\n' > "$SC_X/buddy_out"; printf '1\n' > "$SC_X/buddy_rc"
run "$BIN_A" "$SC_X" --checkout "$CO"
codex_row "$out" | grep -q '^\[CANNOT-ASSESS\] *codex-gate *buddy diagnose --codex-hooks .* refused it' || fail "QA-8: a diagnose refusal must be CANNOT-ASSESS:
$out"
rm -f "$SC_X/buddy_rc"
chmod 000 "$CX/hooks.json"
if [ -r "$CX/hooks.json" ]; then
	echo "check-env-check: QA-8's unreadable case NOT RUN (running as a user who can read a mode-000 file)" >&2
else
	run "$BIN_A" "$SC_X" --checkout "$CO"
	codex_row "$out" | grep -q '^\[CANNOT-ASSESS\] *codex-gate *cannot read .*/hooks.json' || fail "QA-8: an unreadable hooks.json must be CANNOT-ASSESS:
$out"
fi
chmod 600 "$CX/hooks.json"
[ "$(printf '%s\n' "$out" | grep -c '^\[[A-Z-]*\] *codex-gate ')" -eq 1 ] || fail "QA-8: one Codex row, not $(printf '%s\n' "$out" | grep -c codex-gate):
$out"
rm -rf "$CX"

# QA-9 (D-188, D-187, D-190, D-186): the settings and skill-copy rows, arm by arm.
# set9 <json> — the fixture's user settings for the next run.
set9() { printf '%s\n' "$1" > "$SET"; }

# sandbox. Enabled with nothing else: WARN naming the worktree commands AND the
# unattended wait check. autoAllowBashIfSandboxed true, or an allow rule that
# covers `buddy wait check`, drops only the wait-check clause; a rule that
# does not cover it keeps it. {} and no file are PASS. The WARN is the
# positive control that the file was read at all.
set9 '{"sandbox": {"enabled": true}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
r=$(row sandbox)
printf '%s\n' "$r" | grep -q '^\[WARN\] *sandbox *sandbox.enabled is true in .*git worktree add/remove, the integration worktree.s cherry-pick -n and commit, and the restack call with the sandbox off' || fail "QA-9: sandbox enabled must WARN naming the worktree commands:
$r"
printf '%s\n' "$r" | grep -q 'an unattended buddy wait check asks for approval: neither sandbox.autoAllowBashIfSandboxed true nor an allow rule' || fail "QA-9: sandbox alone must name the unattended wait check:
$r"
printf '%s\n' "$r" | grep -q 'fix: .*dangerouslyDisableSandbox.*"autoAllowBashIfSandboxed": true.*(no sudo; reversible' || fail "QA-9: the sandbox fix line:
$r"
[ "$rc" -eq 0 ] && [ -z "$(shape "$out")" ] || fail "QA-9: a sandbox WARN (rc=$rc) shape:$(shape "$out")"
for s in '{"sandbox": {"enabled": true, "autoAllowBashIfSandboxed": true}}' \
	'{"sandbox": {"enabled": true}, "permissions": {"allow": ["Bash(buddy wait:*)"]}}' \
	'{"sandbox": {"enabled": true}, "permissions": {"allow": ["Bash(buddy wait check)"]}}' \
	'{"sandbox": {"enabled": true}, "permissions": {"allow": ["Bash"]}}'; do
	set9 "$s"; run "$BIN_A" "$SC_A" --checkout "$CO"; r=$(row sandbox)
	printf '%s\n' "$r" | grep -q '^\[WARN\] *sandbox .*restack call with the sandbox off' || fail "QA-9: $s must still WARN on the worktree commands:
$r"
	printf '%s\n' "$r" | grep -q 'unattended' && fail "QA-9: $s covers the wait check; the line must not say it asks:
$r"
	[ -z "$(shape "$out")" ] || fail "QA-9: $s shape:$(shape "$out")"
done
for s in '{"sandbox": {"enabled": true}, "permissions": {"allow": ["Bash(git:*)", "Bash(buddy waitress:*)", "Bash(buddy wait check --block)"]}}' \
	'{"sandbox": {"enabled": true, "autoAllowBashIfSandboxed": "true"}}'; do
	set9 "$s"; run "$BIN_A" "$SC_A" --checkout "$CO"
	row sandbox | grep -q 'an unattended buddy wait check asks for approval' || fail "QA-9: $s does not cover the wait check; the line must say it asks:
$(row sandbox)"
done
for s in '{}' '{"sandbox": {"enabled": false}}' '{"sandbox": true}'; do
	set9 "$s"; run "$BIN_A" "$SC_A" --checkout "$CO"
	row sandbox | grep -q '^\[PASS\] *sandbox *sandbox.enabled is not true' || fail "QA-9: $s must PASS sandbox:
$out"
done
# One decode, gate-hook.py's: NaN and a 65-deep nest are files Claude Code
# does not load, and a plain json.loads would read the first (D-183) and the
# interpreter would decide the second (D-182); both are CANNOT-ASSESS in the
# shared decode's words, never PASS. 64 deep reads (the cap's own control).
set9 '{"sandbox": {"enabled": true}, "x": NaN}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row sandbox | grep -q '^\[CANNOT-ASSESS\] *sandbox .*holds a non-JSON constant NaN' || fail "QA-9: a NaN settings file must be CANNOT-ASSESS through gate-hook.py's decode:
$(row sandbox)"
deep=$(awk 'BEGIN { for (i = 0; i < 64; i++) printf "{\"a\":"; printf "1"; for (i = 0; i < 64; i++) printf "}" }')
set9 "{\"sandbox\": {\"enabled\": true}, \"x\": $deep}"
run "$BIN_A" "$SC_A" --checkout "$CO"
row sandbox | grep -q '^\[CANNOT-ASSESS\] *sandbox .*is nested deeper than 64 levels' || fail "QA-9: a 65-deep settings file must be CANNOT-ASSESS:
$(row sandbox)"
deep=$(awk 'BEGIN { for (i = 0; i < 63; i++) printf "{\"a\":"; printf "1"; for (i = 0; i < 63; i++) printf "}" }')
set9 "{\"sandbox\": {\"enabled\": true}, \"x\": $deep}"
run "$BIN_A" "$SC_A" --checkout "$CO"
row sandbox | grep -q '^\[WARN\] *sandbox ' || fail "QA-9: a 64-deep settings file reads (the cap's control):
$(row sandbox)"
set9 '[1]'
run "$BIN_A" "$SC_A" --checkout "$CO"
row sandbox | grep -q '^\[CANNOT-ASSESS\] *sandbox .*is not a JSON object' || fail "QA-9: a settings file that is not an object must be CANNOT-ASSESS:
$(row sandbox)"
rm -f "$SET"
run "$BIN_A" "$SC_A" --checkout "$CO"
row sandbox | grep -q '^\[PASS\] *sandbox *no .*settings.json: the Bash sandbox is not enabled' || fail "QA-9: no settings file must PASS sandbox:
$(row sandbox)"

# summaries (D-187's fixture cases). No settings file and nothing in the
# environment: WARN with the estimate marked as one, and the fix line.
row summaries | grep -q '^\[WARN\] *summaries *subagent progress summaries on: about 20% on subagent spend, 4% of a fleet day.s (estimated, D-187); not set in this environment, and no ' || fail "QA-9: no file and no env must WARN with the estimate:
$(row summaries)"
row summaries | grep -q "fix: \"env\": {\"CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES\": \"1\"} in $SET, if you want it (no sudo; reversible: remove it; loses the background-task panel.s progress line" || fail "QA-9: the summaries fix line:
$(row summaries)"
FX_SUMMARIES=1; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_SUMMARIES
row summaries | grep -q '^\[PASS\] *summaries *CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES=1 in this environment' || fail "QA-9: the process env alone must PASS:
$(row summaries)"
set9 '{"env": {"CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES": "0"}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row summaries | grep -q '^\[WARN\] *summaries .*not set in this environment or in env of ' || fail "QA-9: a 0 in settings must WARN:
$(row summaries)"
set9 '{"env": {"CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES": "true"}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row summaries | grep -q '^\[PASS\] *summaries .*is 1 or true in env of ' || fail "QA-9: true in settings env must PASS:
$(row summaries)"
FX_SUMMARIES=TRUE; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_SUMMARIES
row summaries | grep -q '^\[PASS\] *summaries *CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES=TRUE in this environment' || fail "QA-9: TRUE in the env must PASS:
$(row summaries)"
set9 '{"env": '
FX_SUMMARIES=1; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_SUMMARIES
row summaries | grep -q '^\[PASS\] *summaries .*in this environment' || fail "QA-9: the process env beside a malformed file must PASS:
$(row summaries)"
FX_SUMMARIES=0; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_SUMMARIES
row summaries | grep -q '^\[CANNOT-ASSESS\] *summaries *not set in this environment, and .*is not JSON this check can read' || fail "QA-9: a malformed file and no process value must be CANNOT-ASSESS:
$(row summaries)"
rm -f "$SET"
chmod 000 "$HOMEFX/.claude"
if [ -x "$HOMEFX/.claude" ]; then
	echo "check-env-check: QA-9's unsearchable-settings case NOT RUN (running as a user who can search a mode-000 directory)" >&2
else
	run "$BIN_A" "$SC_A" --checkout "$CO"
	row summaries | grep -q '^\[CANNOT-ASSESS\] *summaries .*its directory cannot be searched' || fail "QA-9: settings under an unsearchable directory are not proven absent:
$(row summaries)"
fi
chmod 755 "$HOMEFX/.claude"
printf '%s\n' "$GOODSET" > "$SET"

# code-mode (D-190, D-195). Off is PASS; on, in the process environment or in
# env of the user settings, is WARN naming the measured gate and the measured
# mail loss buddy now skips (not re-measured live), with the fix line. The WARN cases are the positive control that
# the variable is read at all (QA-1's GOODSET, without it, is PASS); the
# environment alone is enough for WARN beside a malformed file, which alone is
# CANNOT-ASSESS. A value Code Mode would not take (0) is PASS.
rm -f "$SET"
run "$BIN_A" "$SC_A" --checkout "$CO"
row code-mode | grep -q '^\[PASS\] *code-mode *Code Mode is not on: not set in this environment, and no ' || fail "QA-9: no file and no env must PASS code-mode:
$(row code-mode)"
FX_CODEMODE=1; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_CODEMODE
r=$(row code-mode)
printf '%s\n' "$r" | grep -q '^\[WARN\] *code-mode *Code Mode is on (CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=1 in this environment): the gate was measured to refuse inner Edit and Bash calls there (Claude Code 2.1.325, D-190); mail queued after a Stop was measured marked delivered unread on late code output (2 of 2), and buddy now skips those drains (D-195), not re-measured live on an installed build' || fail "QA-9: Code Mode on in the env must WARN:
$r"
printf '%s\n' "$r" | grep -qF "fix: nothing to change for the gate; to rule out the mail loss until that skip is re-measured, start lanes without CLAUDE_CODE_EXPERIMENTAL_CODE_MODE and remove it from env of $SET (no sudo; reversible: set it again; a session started in Code Mode resumes only with it on)" || fail "QA-9: the code-mode fix line:
$r"
[ "$rc" -eq 0 ] && [ -z "$(shape "$out")" ] || fail "QA-9: a code-mode WARN (rc=$rc) shape:$(shape "$out")"
FX_CODEMODE=On; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_CODEMODE
row code-mode | grep -q '^\[WARN\] *code-mode .*=On in this environment' || fail "QA-9: On in the env must WARN:
$(row code-mode)"
FX_CODEMODE=0; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_CODEMODE
row code-mode | grep -q '^\[PASS\] *code-mode ' || fail "QA-9: 0 in the env must PASS:
$(row code-mode)"
set9 '{"env": {"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE": "true"}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row code-mode | grep -q '^\[WARN\] *code-mode *Code Mode is on (CLAUDE_CODE_EXPERIMENTAL_CODE_MODE in env of .*): the gate was measured' || fail "QA-9: Code Mode on in settings env must WARN:
$(row code-mode)"
set9 '{"env": {"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE": "0"}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row code-mode | grep -q '^\[PASS\] *code-mode *Code Mode is not on: not set in this environment or in env of ' || fail "QA-9: 0 in settings env must PASS:
$(row code-mode)"
set9 '{"env": '
run "$BIN_A" "$SC_A" --checkout "$CO"
row code-mode | grep -q '^\[CANNOT-ASSESS\] *code-mode *not on in this environment, and .*is not JSON this check can read' || fail "QA-9: a malformed file and no process value must be CANNOT-ASSESS:
$(row code-mode)"
FX_CODEMODE=yes; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_CODEMODE
row code-mode | grep -q '^\[WARN\] *code-mode .*=yes in this environment' || fail "QA-9: the env beside a malformed file must WARN:
$(row code-mode)"
# One value, two sources, one verdict: a padded " true " is judged the same
# in settings as in the environment (Codex code pass). Each run's other
# source is empty, and the settings WARN above is the control that the file
# is read.
set9 '{"env": {"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE": " true "}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
v1=$(verdicts "$out" | grep ' code-mode$')
rm -f "$SET"
FX_CODEMODE=' true '; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_CODEMODE
v2=$(verdicts "$out" | grep ' code-mode$')
[ -n "$v1" ] && [ "$v1" = "$v2" ] || fail "QA-9: \" true \" must get one verdict from settings and env, got '$v1' and '$v2'"
printf '%s\n' "$GOODSET" > "$SET"

# codex-skill-copy. A verbatim copy is PASS; the rewrite /import makes is
# WARN naming the path and the refresh with both knobs, never rm; a copy in
# CODEX_HOME's skills is found there and its own command printed; unreadable
# or under an unsearchable directory is CANNOT-ASSESS; HOME empty too. QA-1
# (none at all) is PASS.
AG="$HOMEFX/.agents/skills"
mkdir -p "$AG/buddy" "$AG/buddy-fleet"
cat "$ROOT/skills/buddy/SKILL.md" > "$AG/buddy/SKILL.md"; cat "$ROOT/skills/buddy-fleet/SKILL.md" > "$AG/buddy-fleet/SKILL.md"
run "$BIN_A" "$SC_A" --checkout "$CO"
row codex-skill-copy | grep -q "^\[PASS\] *codex-skill-copy *each shipped SKILL.md under $AG and $HOMEFX/.codex/skills is absent or byte-identical" || fail "QA-9: verbatim copies must PASS:
$(row codex-skill-copy)"
sed 's/Claude Code/Codex/g; s/CLAUDE\.md/AGENTS.md/g' "$ROOT/skills/buddy/SKILL.md" > "$AG/buddy/SKILL.md"
run "$BIN_A" "$SC_A" --checkout "$CO"
r=$(row codex-skill-copy)
printf '%s\n' "$r" | grep -q "^\[WARN\] *codex-skill-copy *differs from this checkout's skills: $AG/buddy/SKILL.md; a Codex session may load it, and a copy Codex's /import took is never refreshed (D-186)" || fail "QA-9: the rewritten copy must WARN naming it:
$r"
printf '%s\n' "$r" | grep -q "fix: BUDDY_SKILL_DIR=\"$AG/buddy\" BUDDY_FLEET_SKILL_DIR=\"$AG/buddy-fleet\" sh scripts/install-skill.sh, from the checkout (no sudo; reversible" || fail "QA-9: the refresh names both knobs:
$r"
printf '%s\n' "$r" | grep -Eq '(fix: |[;&|] *)rm ' && fail "QA-9: the fix must never be an rm:
$r"
[ -z "$(shape "$out")" ] || fail "QA-9: skill-copy WARN shape:$(shape "$out")"
cat "$ROOT/skills/buddy/SKILL.md" > "$AG/buddy/SKILL.md"
CXH="$WORK/codexhome"; mkdir -p "$CXH/skills/buddy-fleet"
printf 'stale\n' > "$CXH/skills/buddy-fleet/SKILL.md"
FX_CODEX_HOME=$CXH; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_CODEX_HOME
r=$(row codex-skill-copy)
printf '%s\n' "$r" | grep -q "differs from this checkout's skills: $CXH/skills/buddy-fleet/SKILL.md;" || fail "QA-9: a stale copy under CODEX_HOME must WARN:
$r"
printf '%s\n' "$r" | grep -q "fix: BUDDY_SKILL_DIR=\"$CXH/skills/buddy\" BUDDY_FLEET_SKILL_DIR=\"$CXH/skills/buddy-fleet\" sh scripts/install-skill.sh, from" || fail "QA-9: the CODEX_HOME refresh:
$r"
rm -rf "$CXH"
# A glob character in CODEX_HOME is a name, not a pattern: codex[1] beside an
# empty codex1 is judged as named (Codex code pass: an unquoted loop judged
# codex1 and said PASS).
mkdir -p "$WORK/codex[1]/skills/buddy" "$WORK/codex1/skills"; printf 'stale\n' > "$WORK/codex[1]/skills/buddy/SKILL.md"
FX_CODEX_HOME="$WORK/codex[1]"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_CODEX_HOME
row codex-skill-copy | grep -qF "differs from this checkout's skills: $WORK/codex[1]/skills/buddy/SKILL.md;" || fail "QA-9: CODEX_HOME with a glob character must be judged as named:
$(row codex-skill-copy)"
rm -rf "$WORK/codex[1]" "$WORK/codex1"
chmod 000 "$AG/buddy/SKILL.md"
if [ -r "$AG/buddy/SKILL.md" ]; then
	echo "check-env-check: QA-9's unreadable-copy case NOT RUN (running as a user who can read a mode-000 file)" >&2
else
	run "$BIN_A" "$SC_A" --checkout "$CO"
	row codex-skill-copy | grep -q "^\[CANNOT-ASSESS\] *codex-skill-copy *could not establish absence or equality for: $AG/buddy/SKILL.md" || fail "QA-9: an unreadable copy must be CANNOT-ASSESS:
$(row codex-skill-copy)"
fi
chmod 644 "$AG/buddy/SKILL.md"
rm -rf "$AG/buddy-fleet"; chmod 000 "$AG"
if [ -x "$AG" ]; then
	echo "check-env-check: QA-9's unsearchable-directory case NOT RUN (running as a user who can search a mode-000 directory)" >&2
else
	run "$BIN_A" "$SC_A" --checkout "$CO"
	r=$(row codex-skill-copy)
	printf '%s\n' "$r" | grep -q '^\[CANNOT-ASSESS\] *codex-skill-copy *could not establish absence or equality for: ' &&
		printf '%s\n' "$r" | grep -q " $AG/buddy/SKILL.md" && printf '%s\n' "$r" | grep -q " $AG/buddy-fleet/SKILL.md" ||
		fail "QA-9: under an unsearchable directory, absence is not proven:
$r"
fi
chmod 755 "$AG"; rm -rf "$HOMEFX/.agents"
FX_HOME=; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_HOME
for r in sandbox summaries code-mode user-mcp codex-skill-copy gate-onfailure gate-matcher; do
	verdicts "$out" | grep -qx "CANNOT-ASSESS $r" || fail "QA-9: an empty HOME must leave $r CANNOT-ASSESS:
$out"
done
row codex-skill-copy | grep -q 'HOME is unset' || fail "QA-9: the empty-HOME line says why:
$(row codex-skill-copy)"
# HOME not set at all: every row still prints (set -u aborted the script at
# the first $HOME before), the HOME-rooted ones CANNOT-ASSESS, scratch too.
FX_HOME_UNSET=1; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_HOME_UNSET
for r in sandbox summaries code-mode user-mcp codex-skill-copy gate-onfailure gate-matcher scratch; do
	verdicts "$out" | grep -qx "CANNOT-ASSESS $r" || fail "QA-9: an unset HOME must leave $r CANNOT-ASSESS:
$out"
done
printf '%s\n' "$out" | grep -q '^env-check: [0-9]* PASS' || fail "QA-9: an unset HOME must still reach the count line:
$out"
# A symlink that does not resolve (its target under a directory that cannot
# be searched) proves no absence: ~/.agents linked into a locked directory is
# CANNOT-ASSESS, not "absent" (Codex code pass). QA-1's PASS is the control.
mkdir -p "$WORK/locked/agents"; ln -s "$WORK/locked/agents" "$HOMEFX/.agents"; chmod 000 "$WORK/locked"
if [ -x "$WORK/locked" ]; then
	echo "check-env-check: QA-9's locked-symlink case NOT RUN (running as a user who can search a mode-000 directory)" >&2
else
	run "$BIN_A" "$SC_A" --checkout "$CO"
	row codex-skill-copy | grep -q '^\[CANNOT-ASSESS\] *codex-skill-copy *could not establish absence or equality for: ' ||
		fail "QA-9: a skills path through an unresolvable symlink must be CANNOT-ASSESS:
$(row codex-skill-copy)"
fi
chmod 755 "$WORK/locked"; rm -f "$HOMEFX/.agents"
# A newline in a path from the environment stays on its row: no fabricated
# `[PASS]` line, one codex-skill-copy row (Codex code pass).
FX_CODEX_HOME="$WORK/cx
[PASS]          forged"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_CODEX_HOME
printf '%s\n' "$out" | grep -q '^\[PASS\] *forged' && fail "QA-9: a newline in CODEX_HOME fabricated a row:
$out"
[ "$(printf '%s\n' "$out" | grep -c 'codex-skill-copy')" -eq 1 ] && row codex-skill-copy | grep -q "cx?\[PASS\] *forged/skills is absent" ||
	fail "QA-9: the CODEX_HOME path must print on its own row, its newline as ?:
$out"
# QA-10 (D-209, #144): the memory rows, arm by arm. ram-sessions divides RAM
# by the larger of a 12-session fleet and the processes ps names `claude` (a
# `claude-helper` the ps stub always prints is not one): 24 GiB over 12 is
# exactly 2048 MB a session, PASS at the boundary; a 13th running session
# tips it to WARN, so the live count is read (the positive control for the
# processes); 2 running on 16 GiB still divides by 12 (the floor's control);
# no RAM size is CANNOT-ASSESS, never PASS.
SC_M="$WORK/sc-m"; cp -R "$SC_A" "$SC_M"
scenario "$SC_M" memsize=25769803776 claude_n=0
run "$BIN_A" "$SC_M" --checkout "$CO"
row ram-sessions | grep -qx '\[PASS\] *ram-sessions *24 GB RAM over 12 sessions (the larger of a 12-session fleet and the 0 Claude Code process(es) running now, every repository.s) is 2048 MB a session' || fail "QA-10: 24 GiB over 12 sessions is 2048 MB, PASS at the boundary:
$(row ram-sessions)"
scenario "$SC_M" claude_n=13
run "$BIN_A" "$SC_M" --checkout "$CO"
row ram-sessions | grep -q '^\[WARN\] *ram-sessions *24 GB RAM over 13 sessions (.* the 13 Claude Code process(es) running now, .*) is 1890 MB a session (advice under 2048' || fail "QA-10: 13 running sessions must count over the 12 floor:
$(row ram-sessions)"
[ -z "$(shape "$out")" ] || fail "QA-10: ram-sessions WARN shape:$(shape "$out")"
scenario "$SC_M" memsize=17179869184 claude_n=2
run "$BIN_A" "$SC_M" --checkout "$CO"
row ram-sessions | grep -q '^\[WARN\] *ram-sessions *16 GB RAM over 12 sessions (.* the 2 Claude Code process(es) running now, .*) is 1365 MB a session' || fail "QA-10: 2 running sessions still divide by the 12-session fleet:
$(row ram-sessions)"
# A --bg lane retitles itself `claude bg-spare` and is a session; its pty host
# and the shared daemon are not (#223). The names are those measured on Claude
# Code 2.1.354 (#206); the daemon's argv[0] is one a session has too, so only
# its arguments tell it. Counted: 2 lanes and 4 other sessions, the positive
# controls, one quoting the daemon's command in its prompt and one whose prompt
# begins almost like it. Not counted: 3 pty hosts and 4 daemons, some under a
# home with a space, some with a short name as Linux may give (not measured
# there). The last-word count this replaced says 9.
cat > "$SC_M/ps_rows" <<'EOF'
21250|/Users/u/.local/bin/claude|daemon run --origin transient
21251|/Users/u v/.local/bin/claude|daemon run --origin transient
21252|/home/u/.local/bin/claude|daemon run|claude
21253|/home/u v/.local/bin/claude|daemon run --origin transient|claude
21272|claude bg-pty-host|--bg-pty-host /tmp/x.sock
21273|claude bg-pty-host|--bg-pty-host /tmp/y.sock|claude bg-pty-h
21274|claude bg-pty-host|--bg-pty-host /tmp/z.sock|claude
21283|claude bg-spare|--bg-spare /tmp/x.claim.sock
21284|/Users/u/.local/bin/claude bg-spare|--bg-spare /tmp/y.claim.sock
21290|claude|
21291|/Users/u/.local/bin/claude|--resume
21292|claude|-p why does claude daemon run --origin transient exit
21293|claude|daemon runner troubleshooting
EOF
scenario "$SC_M" claude_n=0
run "$BIN_A" "$SC_M" --checkout "$CO"
row ram-sessions | grep -q ' the 6 Claude Code process(es) running now' || fail "QA-10: 2 --bg lanes and 4 other sessions are 6, no daemon and no pty host among them (#223):
$(row ram-sessions)"
# With no arguments the names alone decide: the 4 daemons and the pty host
# named `claude` count too, the 2 pty hosts with a name of their own do not.
: > "$SC_M/ps_noargs"
run "$BIN_A" "$SC_M" --checkout "$CO"
row ram-sessions | grep -q ' the 11 Claude Code process(es) running now' || fail "QA-10: with no arguments sample the names alone count 11, no pty host by its own name (#223):
$(row ram-sessions)"
rm -f "$SC_M/ps_rows" "$SC_M/ps_noargs"; scenario "$SC_M" claude_n=2
# A process table ps could not read is a count nobody took: never "0 running".
: > "$SC_M/ps_empty"
run "$BIN_A" "$SC_M" --checkout "$CO"
row ram-sessions | grep -q '^\[WARN\] *ram-sessions *16 GB RAM over 12 sessions (the larger of a 12-session fleet and the Claude Code processes running now, uncounted: ps gave nothing) is 1365 MB' || fail "QA-10: an unreadable process table must say uncounted:
$(row ram-sessions)"
scenario "$SC_M" memsize=25769803776
run "$BIN_A" "$SC_M" --checkout "$CO"
row ram-sessions | grep -q '^\[CANNOT-ASSESS\] *ram-sessions *24 GB RAM over 12 sessions (.*uncounted: ps gave nothing) is 2048 MB a session, a floor: .* so no PASS' || fail "QA-10: 2048 MB on an uncounted floor must be CANNOT-ASSESS, never PASS (Codex code pass):
$(row ram-sessions)"
[ -z "$(shape "$out")" ] || fail "QA-10: ram-sessions floor CANNOT-ASSESS shape:$(shape "$out")"
rm -f "$SC_M/ps_empty" "$SC_M/memsize"
run "$BIN_A" "$SC_M" --checkout "$CO"
row ram-sessions | grep -q '^\[CANNOT-ASSESS\] *ram-sessions *sysctl -n hw.memsize gave no RAM size .*; 2 Claude Code process(es) running now' || fail "QA-10: no RAM size must be CANNOT-ASSESS:
$(row ram-sessions)"
[ -z "$(shape "$out")" ] || fail "QA-10: ram-sessions CANNOT-ASSESS shape:$(shape "$out")"
grep -q '^sysctl -n hw.memsize$' "$LOG" || fail "QA-10: the RAM size did not come from sysctl -n hw.memsize: $(cat "$LOG")"

# user-mcp: WARN only on a user-scope server that runs a command (QA-3: two,
# one typed stdio, one untyped, beside a remote one); here one is enough, and
# no file, {}, an empty table, remote servers (a url wins over a command) and
# a local-scope server that runs one are PASS. A table that is not an object,
# a file that is not one, and NaN (read only by the shared decode's refusal)
# are CANNOT-ASSESS, never PASS.
cj() { printf '%s\n' "$1" > "$CJ"; }
cj '{"mcpServers": {"pw": {"command": "npx"}}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row user-mcp | grep -q '^\[WARN\] *user-mcp *1 user-scope MCP server(s) in .* run a command (and 0 remote)' || fail "QA-10: one server that runs a command must WARN:
$(row user-mcp)"
[ "$rc" -eq 0 ] && [ -z "$(shape "$out")" ] || fail "QA-10: a user-mcp WARN (rc=$rc) shape:$(shape "$out")"
for c in '{}' '{"mcpServers": {}}' '{"mcpServers": {"r": {"type": "sse", "url": "http://127.0.0.1:1/sse"}, "s": {"command": "x", "url": "u"}}}' "$GOODCJ"; do
	cj "$c"; run "$BIN_A" "$SC_A" --checkout "$CO"
	row user-mcp | grep -q '^\[PASS\] *user-mcp *no user-scope MCP server in .* runs a command' || fail "QA-10: $c must PASS user-mcp:
$(row user-mcp)"
done
for c in '{"mcpServers": []}' '[1]' '{"mcpServers": {"pw": {"command": "npx"}}, "x": NaN}'; do
	cj "$c"; run "$BIN_A" "$SC_A" --checkout "$CO"
	row user-mcp | grep -q '^\[CANNOT-ASSESS\] *user-mcp *.*\.claude\.json: .*; how many user-scope MCP servers start in every session is unknown' || fail "QA-10: $c must be CANNOT-ASSESS:
$(row user-mcp)"
	[ -z "$(shape "$out")" ] || fail "QA-10: $c shape:$(shape "$out")"
done
# Its own reason, not a crash's: a table that is not an object is named so
# (a reader that crashed on it says "could not run", the same verdict).
cj '{"mcpServers": []}'; run "$BIN_A" "$SC_A" --checkout "$CO"
row user-mcp | grep -q 'json: its mcpServers is not a JSON object; how many' || fail "QA-10: a list for mcpServers must be named as such:
$(row user-mcp)"
rm -f "$CJ"
run "$BIN_A" "$SC_A" --checkout "$CO"
row user-mcp | grep -q '^\[PASS\] *user-mcp *no .*\.claude\.json: no user-scope MCP server' || fail "QA-10: no ~/.claude.json must PASS:
$(row user-mcp)"
cj "$GOODCJ"

# QA-11 (D-248, #163): the gate and version rows, arm by arm, each beside the
# control that proves it could fire. QA-1 (README's entry, the table's own
# versions: all four PASS) is the control for every WARN here.
qa11_ok() { [ "$rc" -eq 0 ] && [ -z "$(shape "$out")" ] || fail "QA-11: $1 (rc=$rc) shape:$(shape "$out")
$out"; }
# gate-onfailure. README's entry without its onFailure key WARNs naming the
# count and the hand fix; README's entry split in two, one half without the
# key, is 1 of 2 (and its matchers' union still covers MATCHER: PASS).
set9 '{"hooks": {"PreToolUse": ['"$(gate_entry "$GM" none)"']}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
r=$(row gate-onfailure)
printf '%s\n' "$r" | grep -q '^\[WARN\] *gate-onfailure *1 of 1 PreToolUse gate hook(s) in .*settings.json lack "onFailure": "block": a gate that times out or whose shell cannot start lets the tool call through (D-107)' || fail "QA-11: README's command without onFailure must WARN:
$r"
printf '%s\n' "$r" | grep -q 'fix: add "onFailure": "block" to each such hook object in .*by hand (no sudo; reversible: remove the key); --wire-hooks appends lines, never a key to one' || fail "QA-11: the onFailure fix line:
$r"
row gate-matcher | grep -q '^\[PASS\] *gate-matcher' || fail "QA-11: a missing onFailure is not a matcher fault:
$(row gate-matcher)"
qa11_ok "an onFailure WARN"
set9 '{"hooks": {"PreToolUse": ['"$(gate_entry "$GM_HEAD" block)"', '"$(gate_entry "$GM_LAST" none)"']}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row gate-onfailure | grep -q '^\[WARN\] *gate-onfailure *1 of 2 PreToolUse gate hook(s)' || fail "QA-11: one of two gate hooks without onFailure is 1 of 2:
$(row gate-onfailure)"
row gate-matcher | grep -qF "name every tool README's entry gates: $GM_SHOW (scripts/gate-hook.py's MATCHER)" || fail "QA-11: README's matcher split over two entries covers MATCHER:
$(row gate-matcher)"
# No gate hook at all, in a file or with no file: a WARN pointing at
# --wire-hooks, and the matcher CANNOT-ASSESS (nothing to judge), never PASS.
for s in '{"env": {}}' '{"hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "echo buddy-gate"}]}]}}' absent; do
	if [ "$s" = absent ]; then rm -f "$SET"; else set9 "$s"; fi
	run "$BIN_A" "$SC_A" --checkout "$CO"
	row gate-onfailure | grep -q '^\[WARN\] *gate-onfailure *no PreToolUse buddy gate hook in .*settings.json (user layer only; a project.s settings are not read)' || fail "QA-11: $s holds no gate hook, a WARN:
$(row gate-onfailure)"
	row gate-onfailure | grep -q 'fix: sh scripts/install.sh --wire-hooks appends README.s entry' || fail "QA-11: the no-gate fix names --wire-hooks:
$(row gate-onfailure)"
	row gate-matcher | grep -q '^\[CANNOT-ASSESS\] *gate-matcher *no gate hook in .*, so no matcher to judge' || fail "QA-11: with no gate hook the matcher is CANNOT-ASSESS:
$(row gate-matcher)"
	qa11_ok "no gate hook ($s)"
done
# gate-matcher. MATCHER less its last name WARNs naming exactly that name and
# the full MATCHER in the fix; `*` selects every tool (PASS); a regular
# expression is not judged (CANNOT-ASSESS, never PASS), unless exact lists
# beside it already cover MATCHER.
set9 '{"hooks": {"PreToolUse": ['"$(gate_entry "$GM_HEAD" block)"']}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
r=$(row gate-matcher)
printf '%s\n' "$r" | grep -qF "[WARN]          gate-matcher        the gate's matchers in $SET miss $GM_LAST, which README's entry gates ($GM_SHOW, scripts/gate-hook.py's MATCHER): a call of that tool never reaches buddy gate" || fail "QA-11: a matcher short of $GM_LAST must WARN naming it:
$r"
printf '%s\n' "$r" | grep -qF "fix: set the gate entry's matcher in $SET to \"$GM\" by hand" || fail "QA-11: the matcher fix names MATCHER:
$r"
row gate-onfailure | grep -q '^\[PASS\] *gate-onfailure' || fail "QA-11: the short matcher's hook carries onFailure (PASS):
$(row gate-onfailure)"
qa11_ok "a matcher WARN"
set9 '{"hooks": {"PreToolUse": ['"$(gate_entry '*' block)"']}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row gate-matcher | grep -q '^\[PASS\] *gate-matcher *a gate matcher in .* selects every tool' || fail "QA-11: * must PASS:
$(row gate-matcher)"
set9 '{"hooks": {"PreToolUse": ['"$(gate_entry '.*' block)"']}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row gate-matcher | grep -q '^\[CANNOT-ASSESS\] *gate-matcher *a gate matcher in .* is not an exact list' || fail "QA-11: a regex matcher must be CANNOT-ASSESS:
$(row gate-matcher)"
qa11_ok "a regex matcher"
# A matcher that is not a string (MATCHER's names as a JSON array) is no exact
# list either: CANNOT-ASSESS, worded as such, never PASS.
set9 "$("$PY" -I -c 'import json, sys
e = json.loads(sys.argv[1]); e["matcher"] = sys.argv[2].split("|")
print(json.dumps({"hooks": {"PreToolUse": [e]}}))' "$ENTRY" "$GM")"
run "$BIN_A" "$SC_A" --checkout "$CO"
row gate-matcher | grep -q '^\[CANNOT-ASSESS\] *gate-matcher *a gate matcher in .* is not an exact list (a regular expression, or not a string)' || fail "QA-11: an array matcher must be CANNOT-ASSESS:
$(row gate-matcher)"
# An explicit "matcher": null is not an absent matcher (Codex code pass: it
# read as every tool, PASS); the absent one, every tool, is its control.
for m in null absent; do
	set9 "$("$PY" -I -c 'import json, sys
e = json.loads(sys.argv[1])
if sys.argv[2] == "null":
    e["matcher"] = None
else:
    del e["matcher"]
print(json.dumps({"hooks": {"PreToolUse": [e]}}))' "$ENTRY" "$m")"
	run "$BIN_A" "$SC_A" --checkout "$CO"
	case $m in
	null) row gate-matcher | grep -q '^\[CANNOT-ASSESS\] *gate-matcher *a gate matcher in .* is not an exact list' || fail "QA-11: a null matcher must be CANNOT-ASSESS, never every tool:
$(row gate-matcher)" ;;
	*) row gate-matcher | grep -q '^\[PASS\] *gate-matcher *a gate matcher in .* selects every tool' || fail "QA-11: an absent matcher selects every tool (the control):
$(row gate-matcher)" ;;
	esac
done
set9 '{"hooks": {"PreToolUse": ['"$(gate_entry '.*' block)"', '"$(gate_entry "$GM" block)"']}}'
run "$BIN_A" "$SC_A" --checkout "$CO"
row gate-matcher | grep -q '^\[PASS\] *gate-matcher *the gate.s matchers in .* name every tool' || fail "QA-11: exact lists covering MATCHER beside a regex PASS:
$(row gate-matcher)"
# The row reads MATCHER, never a copy: a private copy of the scripts whose
# MATCHER gains one name WARNs on the file QA-1 PASSes, naming that name.
ALT="$WORK/alt/scripts"; mkdir -p "$ALT"
cp "$ROOT/scripts/env-check.sh" "$ROOT/scripts/codex-gate-row.sh" "$ROOT/scripts/measured-versions.tsv" "$ALT/"
sed 's/^MATCHER = "\(.*\)"$/MATCHER = "\1|Zzqtool"/' "$ROOT/scripts/gate-hook.py" > "$ALT/gate-hook.py"
grep -q '^MATCHER = ".*|Zzqtool"$' "$ALT/gate-hook.py" || fail "QA-11: could not plant a MATCHER name in the copy"
printf '%s\n' "$GOODSET" > "$SET"
FX_SCRIPT="$ALT/env-check.sh"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_SCRIPT
row gate-matcher | grep -q "^\[WARN\] *gate-matcher *the gate's matchers in .* miss Zzqtool, which" || fail "QA-11: a name added to MATCHER must WARN on the old matcher:
$(row gate-matcher)"
# claude-version and git-version: newer WARNs "not re-measured, not broken"
# and never FAILs (exit 0); older WARNs; compared by number, so 2.1.40 is
# older than 2.1.328 where a string compare says newer; an Apple git suffix
# and a fourth part parse; output with no version is CANNOT-ASSESS.
SC_V="$WORK/sc-v"; cp -R "$SC_A" "$SC_V"
mvbump() { printf '%s' "$1" | awk -F. '{ $NF = $NF + 1; print }' OFS=.; }
# By number, not by string: with the table's last part over 9, <prefix>.9
# sorts after it as a string and is older by number (2.1.9 against 2.1.328).
NUMCASE="|"
_last=${MV_CLAUDE##*.}
[ "$_last" -gt 9 ] && NUMCASE="${MV_CLAUDE%.*}.9 (Claude Code)|WARN|${MV_CLAUDE%.*}.9 is older than $MV_CLAUDE"
for c in "$(mvbump "$MV_CLAUDE") (Claude Code)|WARN|is newer than $MV_CLAUDE, the version the wiring was last measured on (D-[0-9]*): not re-measured, not broken" \
	"$MV_CLAUDE.1 (Claude Code)|WARN|is newer than $MV_CLAUDE" \
	"0.0.1 (Claude Code)|WARN|is older than $MV_CLAUDE, the version the wiring was last measured on" \
	"$NUMCASE" \
	"Claude Code (no version)|CANNOT-ASSESS|claude --version gave no version" \
	"Warning: settings migrated from $MV_CLAUDE
$(mvbump "$MV_CLAUDE") (Claude Code)|WARN|$(mvbump "$MV_CLAUDE") is newer than $MV_CLAUDE" \
	"$MV_CLAUDE (Claude Code)
$(mvbump "$MV_CLAUDE") (Claude Code)|CANNOT-ASSESS|claude --version gave no version of the shape N.N.N (Claude Code), on exactly one line" \
	"$MV_CLAUDE-beta.1 (Claude Code)|CANNOT-ASSESS|claude --version gave no version"; do
	line=${c%%|*}; rest=${c#*|}; want=${rest%%|*}; pat=${rest#*|}
	[ -n "$line" ] || continue
	printf '%s\n' "$line" > "$SC_V/claude_version"
	run "$BIN_A" "$SC_V" --checkout "$CO"
	row claude-version | grep -q "^\[$want\] *claude-version *.*$pat" || fail "QA-11: claude --version '$line' must be $want ($pat):
$(row claude-version)"
	qa11_ok "claude --version '$line'"
done
row claude-version | grep -q 'fix: claude --version by hand' || fail "QA-11: the no-version fix"
printf '%s (Claude Code)\n' "$(mvbump "$MV_CLAUDE")" > "$SC_V/claude_version"
run "$BIN_A" "$SC_V" --checkout "$CO"
row claude-version | grep -q "fix: nothing to apply on this machine: read claude.s release notes after $MV_CLAUDE for hook, tool and permission changes; a re-measure updates scripts/measured-versions.tsv" || fail "QA-11: the newer fix line:
$(row claude-version)"
rm -f "$SC_V/claude_version"
printf 'git version %s (Apple Git-157)\n' "$MV_GIT" > "$SC_V/git_version"
run "$BIN_A" "$SC_V" --checkout "$CO"
row git-version | grep -q "^\[PASS\] *git-version *git $MV_GIT, the version the wiring was last measured on" || fail "QA-11: an Apple git of the measured version must PASS:
$(row git-version)"
printf 'git version %s-rc1\n' "$MV_GIT" > "$SC_V/git_version"
run "$BIN_A" "$SC_V" --checkout "$CO"
row git-version | grep -q '^\[CANNOT-ASSESS\] *git-version *git --version gave no version of the shape' || fail "QA-11: a git release candidate of the measured version is no PASS:
$(row git-version)"
qa11_ok "a git rc"
printf 'git version %s\n' "$(mvbump "$MV_GIT")" > "$SC_V/git_version"
run "$BIN_A" "$SC_V" --checkout "$CO"
row git-version | grep -q "^\[WARN\] *git-version *git $(mvbump "$MV_GIT") is newer than $MV_GIT.*not re-measured, not broken" || fail "QA-11: a newer git must WARN:
$(row git-version)"
qa11_ok "a newer git"
grep -qx 'git --version' "$LOG" || fail "QA-11: git's version did not come from git --version: $(cat "$LOG")"
[ "$(grep -c '^git --version$' "$LOG")" -eq 1 ] || fail "QA-11: git --version must be read once (the toolchain row's read): $(grep -c '^git --version$' "$LOG")"
rm -f "$SC_V/git_version"
# The rows read the table, never a copy: in the private copy, the claude row
# moved to a newer version turns QA-1's PASS into an older WARN, and the row
# removed is CANNOT-ASSESS naming the table, never PASS.
awk -F'\t' -v OFS='\t' -v v="$(mvbump "$MV_CLAUDE")" '$1 == "claude" { $2 = v } { print }' "$MVT" > "$ALT/measured-versions.tsv"
FX_SCRIPT="$ALT/env-check.sh"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_SCRIPT
row claude-version | grep -q "^\[WARN\] *claude-version *claude $MV_CLAUDE is older than $(mvbump "$MV_CLAUDE")" || fail "QA-11: a moved table row must move the verdict:
$(row claude-version)"
# A row with no record is no row either (Codex code pass: it PASSed with "()").
awk -F'\t' -v OFS='\t' '$1 == "claude" { print $1, $2; next } { print }' "$MVT" > "$ALT/measured-versions.tsv"
FX_SCRIPT="$ALT/env-check.sh"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_SCRIPT
row claude-version | grep -q "^\[CANNOT-ASSESS\] *claude-version *claude $MV_CLAUDE: no measured version for claude in" || fail "QA-11: a table row with no record must be CANNOT-ASSESS:
$(row claude-version)"
grep -v '^claude	' "$MVT" > "$ALT/measured-versions.tsv"
FX_SCRIPT="$ALT/env-check.sh"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_SCRIPT
row claude-version | grep -q "^\[CANNOT-ASSESS\] *claude-version *claude $MV_CLAUDE: no measured version for claude in $ALT/measured-versions.tsv" || fail "QA-11: no table row must be CANNOT-ASSESS:
$(row claude-version)"
qa11_ok "no table row"
# codex-version: no row without codex on PATH and no Codex directory (QA-1);
# the table's version PASSes, a newer one WARNs; a Codex directory with no
# codex on PATH is CANNOT-ASSESS. claude and codex were asked --version and
# nothing else (run's launch detector holds every run to it).
printf '%s\n' "$(verdicts "$out")" | grep -q ' codex-version$' && fail "QA-11: no codex and no Codex directory must print no codex-version row:
$out"
BIN_X="$WORK/bin-x"; mkbin "$BIN_X" $ALL codex
run "$BIN_X" "$SC_A" --checkout "$CO"
row codex-version | grep -q "^\[PASS\] *codex-version *codex $MV_CODEX, the version the wiring was last measured on" || fail "QA-11: codex at the table's version must PASS:
$(row codex-version)"
grep -qx 'codex --version' "$LOG" || fail "QA-11: codex's version did not come from codex --version"
printf 'codex-cli %s\n' "$(mvbump "$MV_CODEX")" > "$SC_V/codex_version"
run "$BIN_X" "$SC_V" --checkout "$CO"
row codex-version | grep -q "^\[WARN\] *codex-version *codex $(mvbump "$MV_CODEX") is newer than $MV_CODEX.*not re-measured, not broken" || fail "QA-11: a newer codex must WARN:
$(row codex-version)"
qa11_ok "a newer codex"
printf 'codex-cli %s-alpha.2\n' "$MV_CODEX" > "$SC_V/codex_version"
run "$BIN_X" "$SC_V" --checkout "$CO"
row codex-version | grep -q '^\[CANNOT-ASSESS\] *codex-version *codex --version gave no version of the shape codex-cli N.N.N' || fail "QA-11: a prerelease of the measured codex is no PASS (Codex code pass):
$(row codex-version)"
qa11_ok "a codex prerelease"
rm -f "$SC_V/codex_version"
mkdir -p "$HOMEFX/.codex"
run "$BIN_A" "$SC_A" --checkout "$CO"
row codex-version | grep -q '^\[CANNOT-ASSESS\] *codex-version *.*\.codex exists but no codex is on this PATH' || fail "QA-11: a Codex directory without codex must be CANNOT-ASSESS:
$(row codex-version)"
rm -rf "$HOMEFX/.codex"

# QA-12 (D-268; the operator's ruling on Fable finding 3, 2026-12-08 16:59Z):
# login-profile-cd, which READS the login files `$SHELL -lc` would read and
# never runs them. Only where Codex is (QA-1's 22 PASS, no ~/.codex and no
# codex, are the control that no row prints). The system files are read under
# BUDDY_ENV_CHECK_ETC, a fixture directory in every run. Arms, each beside its
# control: sh's ~/.profile with `cd /` WARN naming file and line, a banner
# alone PASS; a cd after &&, after `if` or `elif`, before a redirection (`cd>/dev/null`)
# and in /etc/profile WARN; a whole-line comment holding `; cd`, a quoted
# "cd" and a subshell's cd (`$(cd ..)`, `(cd ..)`) PASS; bash reads only the
# first of .bash_profile/.bash_login/.profile (a cd in .profile behind a
# clean .bash_profile PASS, in .bash_profile WARN), then BASH_ENV (a cd there
# WARN, a clean one PASS, one that expands or is relative CANNOT-ASSESS);
# zsh's ZDOTDIR-or-HOME .zshenv WARN, a clean .zprofile PASS and the same
# beside a compiled .zwc CANNOT-ASSESS; then one row per file, shell name and
# start of a command (Fable cross-check, F7), a ZDOTDIR or BASH_ENV set in a
# scanned file, ksh with no ~/.profile, a relative HOME and no SHELL in the
# environment under the default sh (F1, F2, F4, F10, F11); an
# unknown shell, an unreadable file, a FIFO (which would hang a reader), a
# HOME it cannot search and an empty HOME CANNOT-ASSESS, never PASS; SHELL
# unset under dash (CI's /bin/sh) is Codex's /bin/sh, not an abort. Every
# case also holds rc 0 and the count line (Codex code pass on this design,
# P2: an abort right after the row printed it and passed). A profile that
# would write if run proves it is never run: the snapshot rule of every run.
mkdir -p "$HOMEFX/.codex"
lp_row() { printf '%s\n' "$out" | grep -A1 'login-profile-cd'; }
lp_done() { [ "$rc" -eq 0 ] && printf '%s\n' "$out" | grep -q '^env-check: [0-9]* PASS, [0-9]* WARN, [0-9]* FAIL, [0-9]* CANNOT-ASSESS\.'; }
lp_want() { # <verdict> <pattern> <case>
	lp_done || fail "QA-12: $3: rc=$rc or no count line (an abort):
$out"
	lp_row | grep -q "^\\[$1\\] *login-profile-cd *$2" || fail "QA-12: $3:
$(lp_row)"
	[ -z "$(shape "$out")" ] || fail "QA-12: $3: shape:$(shape "$out")"
}
lp_run() { printf '%s' "$1" > "$HOMEFX/$2"; run "$BIN_A" "$SC_A" --checkout "$CO"; rm -f "$HOMEFX/$2"; }
FX_SHELL=/bin/sh
lp_run 'echo welcome
cd /
: > "$HOME/ran"
' .profile
lp_want WARN "a cd at a command's start in a login file /bin/sh -lc reads ( $HOMEFX/.profile:2;" "a cd in ~/.profile must WARN with file and line"
[ ! -e "$HOMEFX/ran" ] || fail "QA-12: the profile was run"
# The abort control: the same output cut after the row, or with rc 2, is no run.
_lp_out=$out; out=$(printf '%s\n' "$_lp_out" | grep -v '^env-check: '); lp_done && fail "QA-12: the count-line check missed a truncated run"
out=$_lp_out; rc=2; lp_done && fail "QA-12: the count-line check missed rc 2"
rc=0
lp_run 'echo welcome
' .profile
lp_want PASS "no cd at a command's start in the 1 login file" "a profile with no cd must PASS (the control)"
lp_run '[ -t 0 ] && cd "$HOME/w"; x=1
' .profile
lp_want WARN ".*\\.profile:1;" "a cd after && must WARN"
lp_run 'x=1
if cd /w 2>/dev/null; then :; fi
' .profile
lp_want WARN ".*\\.profile:2;" "a cd after if must WARN"
lp_run 'if false; then :;elif cd /; then :; fi
' .profile
lp_want WARN ".*\\.profile:1;" "a cd after ;elif (no space: the keyword run, not the spaced start) must WARN"
lp_run '# cd /
# x; cd /
echo "cd /"; alias c="cd /"
x=$(cd "$HOME" && pwd); (cd / && ls)
' .profile
lp_want PASS "no cd" "a comment, a quoted cd and a subshell's cd must PASS"
printf 'cd /\n' > "$ETCFX/profile"; run "$BIN_A" "$SC_A" --checkout "$CO"; rm -f "$ETCFX/profile"
lp_want WARN ".*$ETCFX/profile:1;" "a cd in the system profile must WARN"
# A FIFO: a reader would block on open. The unblocker opens it for WRITING
# after 10 s, which waits for a reader however late it comes (a read-write
# open did not: Codex re-verify, P2), so a regressed row PASSes (and fails)
# instead of hanging the check; the fixed row never opens it, and the
# unblocker, still blocked, is killed.
mkfifo "$HOMEFX/.profile"
( sleep 10; : > "$HOMEFX/.profile" ) >/dev/null 2>&1 & lp_unblock=$!
run "$BIN_A" "$SC_A" --checkout "$CO"
kill "$lp_unblock" 2>/dev/null || :; wait "$lp_unblock" 2>/dev/null || :; rm -f "$HOMEFX/.profile"
lp_want CANNOT-ASSESS "could not read every login file /bin/sh -lc reads: $HOMEFX/.profile;" "a FIFO profile must be CANNOT-ASSESS"
FX_SHELL=/bin/bash
printf 'echo hi\n' > "$HOMEFX/.bash_profile"
lp_run 'cd /
' .profile
lp_want PASS "no cd" "bash reads only its first login dot-file: a cd in .profile behind .bash_profile must PASS"
lp_run 'pushd /tmp
' .bash_profile
lp_want WARN ".*\\.bash_profile:1;" "a pushd in .bash_profile must WARN"
lp_run 'cd>/dev/null /
' .bash_profile
lp_want WARN ".*\\.bash_profile:1;" "a cd before a redirection must WARN"
printf 'echo hi\n' > "$HOMEFX/.bash_profile"
printf 'cd /\n' > "$WORK/benv"
FX_BASH_ENV=$WORK/benv; run "$BIN_A" "$SC_A" --checkout "$CO"
lp_want WARN ".*$WORK/benv:1;" "a cd in BASH_ENV must WARN"
printf 'echo hi\n' > "$WORK/benv"; run "$BIN_A" "$SC_A" --checkout "$CO"
lp_want PASS "no cd at a command's start in the 2 login file" "a clean BASH_ENV must PASS, read beside .bash_profile"
FX_BASH_ENV='/x/$HOME/e'; run "$BIN_A" "$SC_A" --checkout "$CO"
lp_want CANNOT-ASSESS "could not read every login file /bin/bash -lc reads: BASH_ENV (expands);" "a BASH_ENV that expands must be CANNOT-ASSESS"
FX_BASH_ENV=benv; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_BASH_ENV
lp_want CANNOT-ASSESS "could not read every login file /bin/bash -lc reads: BASH_ENV (relative);" "a relative BASH_ENV must be CANNOT-ASSESS"
rm -f "$WORK/benv" "$HOMEFX/.bash_profile"
FX_SHELL=/bin/zsh
lp_run 'builtin cd /
' .zshenv
lp_want WARN ".*\\.zshenv:1;" "a cd in zsh's .zshenv must WARN"
lp_run 'echo hi
' .zprofile
lp_want PASS "no cd at a command's start in the 1 login file" "a clean .zprofile must PASS (the .zwc control)"
: > "$HOMEFX/.zprofile.zwc"
lp_run 'echo hi
' .zprofile
rm -f "$HOMEFX/.zprofile.zwc"
lp_want CANNOT-ASSESS "could not read every login file /bin/zsh -lc reads: $HOMEFX/.zprofile.zwc;" "a compiled .zprofile.zwc must be CANNOT-ASSESS"
# Fable cross-check of the row (F7: six mutants together stayed GREEN): each
# file, each shell name and each start of a command, one row apiece.
lp_run 'cd /
' .zlogin
lp_want WARN ".*\\.zlogin:1;" "a cd in zsh's .zlogin must WARN"
printf 'cd /\n' > "$ETCFX/zprofile"; run "$BIN_A" "$SC_A" --checkout "$CO"; rm -f "$ETCFX/zprofile"
lp_want WARN ".*$ETCFX/zprofile:1;" "a cd in zsh's /etc/zprofile must WARN"
mkdir -p "$ETCFX/zsh"; printf 'cd /\n' > "$ETCFX/zsh/zlogin"; run "$BIN_A" "$SC_A" --checkout "$CO"; rm -rf "$ETCFX/zsh"
lp_want WARN ".*$ETCFX/zsh/zlogin:1;" "a cd in zsh's /etc/zsh/zlogin (Linux builds, F5) must WARN"
ZD="$WORK/zd"; mkdir -p "$ZD"; printf 'echo hi\n' > "$ZD/.zprofile"
FX_ZDOTDIR=$ZD; lp_run 'cd /
' .zprofile
lp_want PASS "no cd" "with ZDOTDIR set, HOME's .zprofile is not zsh's: PASS"
printf 'cd /\n' > "$ZD/.zprofile"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_ZDOTDIR; rm -rf "$ZD"
lp_want WARN ".*$ZD/\\.zprofile:1;" "a cd in ZDOTDIR's .zprofile must WARN"
lp_run 'export ZDOTDIR="$HOME/.config/zsh"
' .zshenv
lp_want CANNOT-ASSESS "could not read every login file /bin/zsh -lc reads: $HOMEFX/.zshenv:1 sets ZDOTDIR;" "a ZDOTDIR set in ~/.zshenv (F1) must be CANNOT-ASSESS"
printf 'cd /\n' > "$ETCFX/zshenv"; run "$BIN_A" "$SC_A" --checkout "$CO"; rm -f "$ETCFX/zshenv"
lp_want WARN ".*$ETCFX/zshenv:1;" "a cd in zsh's /etc/zshenv must WARN"
lp_run 'ZDOTDIR=/x
cd /
' .zshenv
lp_want WARN ".*\\.zshenv:2;" "a cd beside a ZDOTDIR assignment is WARN: a cd found wins over the unknown"
FX_SHELL=/bin/bash
lp_run 'cd /
' .profile
lp_want WARN ".*\\.profile:1;" "bash's ~/.profile, with no .bash_profile or .bash_login, must WARN"
lp_run 'cd /
' .bash_login
lp_want WARN ".*\\.bash_login:1;" "a cd in .bash_login (no .bash_profile) must WARN"
lp_run 'BASH_ENV=/x/e
' .bash_profile
lp_want CANNOT-ASSESS "could not read every login file /bin/bash -lc reads: $HOMEFX/.bash_profile:1 sets BASH_ENV;" "a BASH_ENV set in .bash_profile (F10) must be CANNOT-ASSESS"
FX_SHELL=/bin/sh
lp_run 'x=1; cd /
x || cd /
{ cd /; }
command cd /
if [ -d / ]
then cd /
fi
for d in /; do cd $d; done
! cd /x
\cd /usr
CDPATH= cd /usr
chdir /usr
if true;then cd /usr;fi
until cd /; do :; done
else cd /
while cd /; do :; done
set -- x; for d do cd /; done
' .profile
lp_want WARN ".*\\.profile:1,2,3,4,6,8,9,10,11,12,13,14,15,16,17;" "each start of a command (; || { command then do ! \\ NAME= chdir ;then until else while, for-do) must WARN, the bare if line not"
FX_SHELL=/bin/dash
lp_run 'cd /
' .profile
lp_want WARN ".*/bin/dash -lc reads ( $HOMEFX/\\.profile:1;" "dash's ~/.profile must WARN"
FX_SHELL=/bin/ksh
lp_run 'cd /
' .profile
lp_want WARN ".*/bin/ksh -lc reads ( $HOMEFX/\\.profile:1;" "ksh's ~/.profile must WARN"
run "$BIN_A" "$SC_A" --checkout "$CO"
lp_want CANNOT-ASSESS "could not read every login file /bin/ksh -lc reads: \\./\\.profile (ksh" "ksh with no ~/.profile (F4: it reads the root's ./.profile) must be CANNOT-ASSESS"
FX_SHELL=/bin/sh
FX_HOME='a=b' FX_CODEX_HOME="$HOMEFX/.codex"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_HOME FX_CODEX_HOME
lp_want CANNOT-ASSESS "could not read every login file /bin/sh -lc reads: a=b/\\.profile;" "a relative HOME (F11) must be CANNOT-ASSESS"
unset FX_SHELL
lp_run 'cd /
' .profile
lp_want WARN ".*/bin/sh -lc reads ( $HOMEFX/\\.profile:1;" "no SHELL in the environment is Codex's /bin/sh, not the user database's (F2)"
FX_SHELL=$WORK/fish
run "$BIN_A" "$SC_A" --checkout "$CO"
lp_want CANNOT-ASSESS "SHELL is .*fish: this check knows" "an unknown shell must be CANNOT-ASSESS"
FX_SHELL=/bin/sh
printf 'echo hi\n' > "$HOMEFX/.profile"; chmod 000 "$HOMEFX/.profile"
if [ -r "$HOMEFX/.profile" ]; then
	echo "check-env-check: QA-12's unreadable-profile case NOT RUN (running as a user who can read a mode-000 file)" >&2
else
	run "$BIN_A" "$SC_A" --checkout "$CO"
	lp_want CANNOT-ASSESS "could not read every login file /bin/sh -lc reads: $HOMEFX/.profile;" "an unreadable profile must be CANNOT-ASSESS"
fi
chmod 644 "$HOMEFX/.profile"; rm -f "$HOMEFX/.profile"
# A HOME it cannot search hides its files as absent; its control, searchable, WARNs.
LH="$WORK/lockedhome"; mkdir -p "$LH"; printf 'cd /\n' > "$LH/.profile"
FX_HOME=$LH FX_CODEX_HOME="$HOMEFX/.codex"; run "$BIN_A" "$SC_A" --checkout "$CO"
lp_want WARN ".*$LH/\\.profile:1;" "a searchable HOME's cd must WARN (the control)"
chmod 000 "$LH"
if [ -x "$LH" ]; then
	echo "check-env-check: QA-12's unsearchable-HOME case NOT RUN (running as a user who can search a mode-000 directory)" >&2
else
	run "$BIN_A" "$SC_A" --checkout "$CO"
	lp_want CANNOT-ASSESS "could not read every login file /bin/sh -lc reads: $LH;" "a HOME it cannot search must be CANNOT-ASSESS"
fi
chmod 755 "$LH"; unset FX_HOME FX_CODEX_HOME
FX_HOME= FX_CODEX_HOME="$HOMEFX/.codex"; run "$BIN_A" "$SC_A" --checkout "$CO"; unset FX_HOME FX_CODEX_HOME
lp_want CANNOT-ASSESS "could not read every login file /bin/sh -lc reads: HOME is unset" "an empty HOME must be CANNOT-ASSESS"
unset FX_SHELL
# SHELL unset: dash leaves it so (macOS's bash-as-sh fills it in), and Codex
# then runs /bin/sh; a bare $SHELL under set -u aborted here (Codex code pass, P1).
lp_dash=$(command -v dash 2>/dev/null || true)
if [ -z "$lp_dash" ]; then
	echo "check-env-check: QA-12's unset-SHELL case NOT RUN (no dash on PATH)" >&2
else
	FX_SH=$lp_dash
	lp_run 'cd /
' .profile
	unset FX_SH
	lp_want WARN "a cd at a command's start in a login file /bin/sh -lc reads ( $HOMEFX/.profile:1;" "SHELL unset must read /bin/sh's files, not abort"
fi
rm -rf "$HOMEFX/.codex"

# Python is passed with -c, never a heredoc: macOS /bin/sh writes a heredoc to
# a temporary file (Codex code pass). Control: the same pattern finds one.
heredoc() { grep -n '<<' "$1" | grep -v '^[0-9]*:[[:space:]]*#' || true; }
printf 'x=$(python3 - <<%sPY%s\n' "'" "'" > "$WORK/heredoc-ctl"
[ -n "$(heredoc "$WORK/heredoc-ctl")" ] || fail "QA-9: the heredoc detector missed its planted control"
[ -z "$(heredoc "$ROOT/scripts/env-check.sh")" ] || fail "QA-9: env-check.sh holds a heredoc (a temporary file under macOS sh): $(heredoc "$ROOT/scripts/env-check.sh")"

# printf, not echo: the text names `\\cd`, and macOS sh's echo stops printing at
# a `\c`, so the line was cut there, its newline with it (#227; check.sh gates it).
printf '%s\n' "check-env-check: GREEN (QA-1 good machine 22 PASS + stubs reached, QA-1b a different buddy on PATH WARN naming both + a link to the installed one PASS, QA-2 indexed subfolder CANNOT-ASSESS + .noindex PASS + CPU WARN, QA-3 bad machine 2 FAIL 19 WARN exit 1 + fix shapes, QA-4 PATH advice + python3 WARN + settings rows CANNOT-ASSESS without it, QA-5 non-macOS CANNOT-ASSESS never PASS, QA-7 failed reads CANNOT-ASSESS + comment/env-only trim not scheduled + go held to the installed toolchain, QA-6 --list runs nothing + --help + refusals, QA-8 the Codex row: none without ~/.codex, NOT WIRED, wired via diagnose with onFailure PASS, without it WARN N of M with the re-trust fix, its onFailure unread CANNOT-ASSESS (no gate hook found, NaN, no python3, no gate-hook.py), findings, refusal, unreadable, config.toml hooks, QA-9 sandbox WARN with and without the wait-check clause + summaries and code-mode PASS/WARN/CANNOT-ASSESS by env and settings + codex-skill-copy PASS/WARN/CANNOT-ASSESS, through gate-hook.py's decode (NaN, depth) + glob in CODEX_HOME + unset HOME + unresolvable symlink + newline in a path + no heredoc, QA-10 ram-sessions at its 2048 MB boundary over max(12, running), a retitled --bg lane counted, its daemon and pty host not + CANNOT-ASSESS without a RAM size, user-mcp WARN only on a user-scope command, PASS on remote and local scope, CANNOT-ASSESS unread, QA-11 gate-onfailure WARN counted N of M + no gate WARN, gate-matcher against MATCHER (a short one WARN naming the name, *, regex CANNOT-ASSESS, a MATCHER grown in a copy), claude/git/codex newer and older WARN by number never FAIL, no version or no table row CANNOT-ASSESS, a moved table row; every run: no write (names + contents), no mutating call, claude and codex asked --version only, QA-12 login-profile-cd only where Codex is, files read never run, rc 0 and the count line each: a cd in ~/.profile at each start of a command (after && or if or elif, before a redirection, ;then, NAME=, \\cd, chdir, else, while, for d do), in /etc/profile, bash's first dot-file and .bash_login, BASH_ENV, zsh's .zshenv, .zlogin, /etc/zprofile, /etc/zsh/zlogin and ZDOTDIR's, dash's and ksh's .profile, with SHELL absent or unset under dash WARN, no cd, a comment, a quoted or subshell cd, bash's later dot-file, HOME's .zprofile beside ZDOTDIR, a clean BASH_ENV or .zprofile PASS, an unknown shell, an unreadable file, a FIFO, a .zwc, a ZDOTDIR or BASH_ENV set in a scanned file, an expanding or relative BASH_ENV, ksh with no .profile, an unsearchable, relative or empty HOME CANNOT-ASSESS; planted mutation, launch and overwrite controls)"
