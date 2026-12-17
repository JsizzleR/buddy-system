#!/bin/sh
# codex-review.sh — the ONE way to invoke Codex for a review pass. Use this, never a
# hand-rolled `codex exec`.
#
# WHY THIS IS A SCRIPT AND NOT A WRITTEN-DOWN RECIPE. A correct invocation has six
# independent requirements. Getting five right and one wrong costs hours, and the one
# that gets missed is always the one that lives in prose somebody has to remember to
# read. Writing it down a third time does not help; making it code means remembering
# one thing instead of six.
#
# Usage:
#   scripts/codex-review.sh <prompt-file> [out-file]
#   scripts/codex-review.sh - <<'EOF' ... EOF        # prompt on stdin
#
# THE OUT-FILE IS THE VERDICT, and it can say only what this pass did (Codex report
# A2, A6, A8). Before anything can refuse, it is overwritten with a `NO VERDICT` line,
# so a file left by an earlier pass at the same path can never be read as this one's:
# a lane that reran after "slots busy" used to read the previous verdict. It ends as
# exactly one of:
#   - the reply alone (codex's `-o` last message), then one `codex-review: status`
#     line: rc, elapsed, model, effort, header ok|MISMATCH, charter and prompt bytes,
#     codex's token count. The full transcript (header, echoed prompt, every command)
#     is beside it as <out-file>.transcript: it was 99% of an out-file (median 435 KB
#     against a 2.8 KB reply), and lanes read it back into their context;
#   - `NO VERDICT` and why (a refusal before the run, the watchdog, no reply), then the
#     status line when codex ran;
#   - `NOT RUN` when every slot was busy.
# Exit codes: codex's own, or 1 a refusal before the run (usage, a knob, the charter,
# the prompt, an out-file that cannot be written), 75 all slots busy (EX_TEMPFAIL: come
# back later, nothing ran), 124 the watchdog fired, 3 codex exited 0 but the result is
# not a pass at the pin (a header that does not name the pinned model, effort and
# approval policy, or no reply). A downgrade used to exit 0 with a stderr WARNING and an unmarked out-file.
# Without an out-file, stdout is the whole transcript then the status line; with one,
# stdout is what the out-file holds.
#
# What it enforces, each with the reason it is not optional:
#
#  1. FOREGROUND ONLY. `codex exec` WEDGES when it is backgrounded by an agent harness:
#     elapsed time climbs, CPU stays near zero, and nothing is ever emitted. A live run
#     and a wedged one look IDENTICAL from the output file, because codex renders stdout
#     only at the end — which is why a wedge keeps getting mistaken for "still thinking".
#     If you need a longer budget, cut the prompt's SCOPE (see 6). Never background it.
#     The CALLER's half, printed beside the budget line because no shipped text named it
#     (Codex report A7): under Claude Code, call this with a 600000 ms Bash tool timeout,
#     since a Bash call that outlives the tool's 120 s default is moved to the background,
#     and the pass then runs backgrounded. Last measured in D-157: on Codex
#     0.166.0 one real-size backgrounded pass completed; the foreground rule stands.
#     On that version codex's stdout is not empty while it
#     runs (header and echoed prompt within 1 s); only the reply comes at the end. This
#     script still writes the out-file (reply and status) and <out-file>.transcript
#     (codex's captured stdout and stderr) only after codex exits.
#  2. STDIN IS THE PROMPT FILE, never inherited, and the prompt is never an argv string.
#     codex appends a piped stdin to an argv prompt, so an inherited stdin nobody closes
#     can hang it; that is why this was `< /dev/null` with the prompt as ONE argv string.
#     That string broke on Linux: execve refuses any one argument over MAX_ARG_STRLEN
#     (131072 bytes) with E2BIG, the shell exits 126 and nothing runs (CI on 0bc858c,
#     #108: a 131,952-byte all-parts prompt; macOS has no per-argument cap, so the local
#     tier never saw it). Now `-` names stdin as the prompt and the folded prompt FILE is
#     redirected in: a regular file reaches EOF, so the hang's cause cannot occur, and no
#     argv string grows with the prompt (D-196, amends this item; D-157's foreground rule
#     is untouched).
#  3. MODEL AND EFFORT PINNED, and the run header VERIFIED rather than eyeballed.
#     A silent downgrade turns a cross-model review into a same-family one — that is not
#     a weaker gate, it is no gate at all, and it fails silently. The APPROVAL POLICY is
#     pinned to `never` and verified the same way (D-272, #204): `-s read-only` alone left
#     it to ~/.codex/config.toml, and with `approvals_reviewer = "auto_review"` there the
#     run was `approval: on-request` and an automatic reviewer approved a command's
#     request to leave the sandbox (measured on 0.178.0: a marker file written; a real
#     pass of 2026-12-01 ran python3 escalated and fetched over HTTPS). Under `never`
#     codex rejects any command that asks for escalation, so "a constrained reviewer
#     cannot build or test" is enforced, not hoped. The cost: a pass that needs an
#     outside source has it inlined in the prompt. The service TIER is
#     REQUESTED, not pinned: it is passed, and no run header and no `turn_context` line
#     records it (0 of 7,497, Codex report "stop doing" 4). The rollout's
#     `thread_settings_applied` event does: `thread_settings.service_tier`, `fast` written
#     `priority` (#209, D-269's note). The status line says `tier=<tier>(requested)
#     recorded=<tier|none>`, the record keeps it, and a difference is a stderr WARNING,
#     never a changed verdict. It is still "requested": that field is the saved
#     preference, which codex then filters against what the model and the account support
#     (`get_service_tier`), so it proves neither the tier sent nor how the server ran it.
#  4. ASCII-FOLDED prompt. macOS pgrep/pkill abort with "illegal byte sequence" on a
#     UTF-8 pattern, so a prompt containing an em dash cannot be killed by `pkill -f` —
#     you believe you cleaned up and you did not. Since D-196 the prompt is not in
#     codex's argv, so that pattern no longer carries it; the fold stays, and with it
#     check-charter.sh's check, through the same table, on what the reviewer reads (A5).
#  5. NO CONCURRENT RUNS above a cap. Stacking codex processes is how one wedged run
#     becomes four, and how "codex is too slow" gets recorded as an environment fact.
#  6. A WATCHDOG, and what to do when it fires: cut the prompt's scope (it prints that,
#     and the status line's elapsed). It does NOT say whether the killed run was wedged
#     or working. The busy refusal (5) prints one `ps` snapshot of each live run (PID,
#     elapsed, CPU time, %CPU) for inspection; one snapshot is not a diagnosis.
#  7. A STANDING CHARTER: docs/review-charter.md carries this repo's settled decisions
#     and environment facts, prepended to every prompt so the reviewer neither
#     re-litigates rulings nor explores to re-derive facts. Exploration is the dominant
#     cause of watchdog timeouts. CODEX_NO_CHARTER=1 opts out for a byte-tight pass, but
#     then you must restate the relevant GIVENs in the prompt yourself.
#     CODEX_CHARTER=adapter also appends docs/review-charter-adapter.md, the full text of
#     the GIVENs only adapter code rests on (internal/harness, cmd/buddy-adapter, the
#     qualify/check .py scripts, docs/admissions, USAGE's adapter sections); every other
#     pass gets each of them as a one-line stub naming its rule, D-numbers and fences
#     (D-128). CODEX_CHARTER=process appends docs/review-charter-process.md the same way:
#     the GIVENs only process text rests on (the skills, CLAUDE.md, AGENTS.md, a brief,
#     the review docs), which no code change can violate; their code-level fences ride in
#     the stubs (D-147, Codex report A4). `all` appends both, adapter first. Unset or
#     `core` asks for neither. Any other value REFUSES, set but empty included
#     (an unset shell variable spliced in for `adapter`), and so does any value but
#     `core` beside CODEX_NO_CHARTER=1: a caller who asked for more must never silently
#     get less. Two CODE-AREA parts are not the caller's to ask for: the install GIVENs
#     (docs/review-charter-install.md) and the test-watchdog ones
#     (docs/review-charter-testinfra.md) ride EVERY pass, after adapter and before
#     process, unless CODEX_DIFF=<rev>|<a>..<b> names the diff under review and no path
#     in it is in that part's area; a CODEX_DIFF git cannot read, or that names no path,
#     refuses, so a fault sends the part or stops, never omits it (D-158). The run header
#     says which parts went in (`charter=<bytes>B(core+install+testinfra)` for a pass
#     with no knobs, down to `(core)` when the named diff misses both areas, up to
#     `(core+adapter+install+testinfra+process)`), so a receipt can prove it.
#     A named CODEX_DIFF also SELECTS the core's own GIVENs (D-250, #171): each rides in
#     full only when the diff is in one of its areas (scripts/charter-areas.tsv, read by
#     scripts/charter-select.py), every other one as a one-line `(stub)` cut from its own
#     words (number, lead rule, bold rules, `Do not`/`Never` fences, D-numbers), with one
#     note line saying so; a changed charter line inside a GIVEN, or a changed line naming
#     one of its D-numbers, brings it whole. It fails open: a path, GIVEN or area the
#     table does not know, or any fault in the selection, sends that GIVEN or the whole
#     core in full; unnamed, nothing is selected. A stderr line counts what went whole;
#     the charter bytes in the header say how much rode.
#     Rejected: guessing the parts from the prompt text (the script sees a prompt file,
#     not the diff), and a separate file with no stubs (a reviewer not handed it would not
#     know the fences exist).
set -eu

MODEL=${CODEX_MODEL:-gpt-6.3-astra}
# Not a knob (3, D-272): a caller who could set it could hand the reviewer the sandbox's
# way out, and no review needs one.
APPROVAL=never
# EFFORT: run xhigh FIRST, always. This is about what a FAILURE COSTS, not about
# capability — both efforts find real defects. A timed-out `max` that was your only pass
# leaves you with no coverage at all; the same timeout after an xhigh pass costs time and
# nothing else. Reach for CODEX_EFFORT=max as a SECOND pass when a missed defect would be
# unrecoverable. The script does not try max and fall back automatically: two passes do
# not fit under one foreground tool cap.
EFFORT=${CODEX_EFFORT:-xhigh}
# TIER is passed EXPLICITLY rather than inherited from ~/.codex/config.toml, because an
# inherited setting is invisible here — the run header echoes model and effort but NOT
# the tier, so a config edit elsewhere would silently change what the gate runs on with
# nothing to notice it by. Passing it is a REQUEST, not a verified pin: the rollout
# records the tier codex SET (3, #209), not the one it sent or the server ran, so the
# status line prints that beside the request and warns, never fails, when they differ.
#
# FAST until the end of 2026, DEFAULT from 2027-01-01. The operator's call of 2026-09-07
# was default, not fast: the fast tier buys latency, which a foreground, budgeted,
# once-per-change review does not need, and was not worth paying for. On 2026-12-09
# (~05:38Z) the operator reversed it for the rest of the year: "turn fast mode on now,
# its free for the rest of the year". The switch is by today's UTC date, not a later
# commit: the revert is the operator's decision already made, so nobody has to
# remember to land it, and a lane on an old checkout reverts too. A date that is not
# eight digits reads as past the window (the standing default). CODEX_TIER set still
# wins on either side (D-269).
_today=$(date -u +%Y%m%d 2>/dev/null) || _today=
case $_today in
  [0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]) [ "$_today" -lt 20270101 ] && _dtier=fast || _dtier=default ;;
  *) _dtier=default ;;
esac
TIER=${CODEX_TIER:-$_dtier}
BUDGET=${CODEX_BUDGET:-540} # under the 600s foreground tool cap; scope the prompt to fit

# die: a refusal before the run. Once the out-file is armed (below) it says so there
# too, so the file a lane reads names the refusal instead of keeping an old verdict.
OUT=
die() {
  echo "codex-review: $*" >&2
  if [ -n "$OUT" ]; then
    { echo "codex-review: NO VERDICT -- refused before the run, nothing was reviewed:"; echo "  $*"; } > "$OUT" 2>/dev/null || true
  fi
  exit 1
}

[ $# -ge 1 ] && [ $# -le 2 ] || die "usage: codex-review.sh <prompt-file|-> [out-file]
  refused: wrong number of arguments"
SRC=$1

# Arm the out-file FIRST: every later exit, a refusal included, leaves this file saying
# what this pass did. Its directory is checked here, before any run: a missing one used
# to fail the final `cp` under set -e, after the run, and the trap then deleted the
# run's only copy. The transcript beside it is overwritten the same way.
if [ $# -eq 2 ]; then
  [ -n "$2" ] || die "the out-file argument is empty
  refused: empty out-file"
  _od=$(dirname -- "$2")
  [ -d "$_od" ] || die "the out-file's directory '$_od' does not exist; nothing was run
  refused: missing out-file directory"
  _nv="codex-review: NO VERDICT -- this pass has not finished (started $(date -u +%Y-%m-%dT%H:%M:%SZ)); a file still saying this was left by a run that never completed"
  { echo "$_nv" > "$2" && echo "$_nv" > "$2.transcript"; } 2>/dev/null || die "cannot write '$2' or '$2.transcript'; nothing was run
  refused: out-file not writable"
  OUT=$2
fi

# The numeric knobs, refused unless they are canonical whole numbers in range.
# `CODEX_BUDGET=abc` or `0` used to give `alarm 0`, i.e. NO watchdog; `9m` gave 9 s; a
# non-numeric CODEX_SLOTS turned the cap off (every `-ge` test failed). The ceilings
# close the same holes from above: 4294967296 passes a digits test and wraps to 0 in
# Darwin's 32-bit alarm(), and a SLOTS past the shell's integer range fails its
# comparison inside `if`, which lets the run through. A leading zero is refused rather
# than read as octal or decimal. CODEX_WAIT is held to the same rule: a typo there
# silently meant "do not wait".
knob() { # <name> <value> <min> <max>
  case $2 in ''|*[!0-9]*|0?*) die "$1='$2' is not a whole number from $3 to $4
  refused: $1 not an integer in range" ;; esac
  [ ${#2} -le ${#4} ] && [ "$2" -ge "$3" ] && [ "$2" -le "$4" ] || die "$1='$2' is not a whole number from $3 to $4
  refused: $1 not an integer in range"
}
knob CODEX_BUDGET "$BUDGET" 1 86400
SLOTS=${CODEX_SLOTS:-8}
knob CODEX_SLOTS "$SLOTS" 1 1000
WAIT=${CODEX_WAIT:-0}
knob CODEX_WAIT "$WAIT" 0 3600

# THE PASS RECORD (Codex report A3). One counts-only row per pass is appended to
# <git-common-dir>/codex-passes.tsv of the checkout this runs in, the ledger's
# directory, which git never sees and every worktree shares. Receipts name only the
# passes a commit kept: 119 `codex@` entries against 155 rollouts in 30 days, so 36
# passes (dead, rerun, never committed) were invisible, and which review layers earn
# their rounds had no data. A row is written for a pass this script saw finish (any
# rc) and for a busy refusal; never for a refusal of the request itself, nor for a
# pass whose wrapper was killed before codex returned. Columns, tab-separated,
# no header (cost-report.sh reads them by position):
#   time (the pass's start, UTC) rc (codex's; - when not run) exit elapsed_s model
#   effort header (ok|MISMATCH|-) charter (core|core+adapter|core+process|
#   core+adapter+process|off|-) charter_bytes prompt_bytes tokens commands (codex `exec` blocks) charter_reads (commands
#   naming CLAUDE.md, DESIGN.md or review-charter.md: A1's measure) session (codex's
#   session id), then the token split (#155): input cached_input output
#   reasoning_output, `-` each when not read (below), then the reviewed range (#191):
#   base (the commit CODEX_DIFF's diff starts from) and tree (its tip's tree id), the
#   ids as git resolved them before codex ran, `-` each when CODEX_DIFF is unset, does
#   not resolve to one base and tip, or names a dirty working tree (under CODEX_DIFF,
#   below), then (#209) the service tier the rollout recorded, in the request's names
#   (`priority` written `fast`), `-` when not read or not recorded. A 14-field row is an
#   older one: its split is missing, never zero; an 18-field row's range is missing too,
#   a 20-field row's recorded tier too. A busy row's range and tier are `-`: it reviewed
#   nothing.
# NEVER review text: every field is a number, a fixed word, or a value held to
# [A-Za-z0-9._+-]{1,64} (anything else is `other`), so no field carries a tab or a
# newline. A row that cannot be written is a stderr note, never a changed verdict.
START=$(date -u +%Y-%m-%dT%H:%M:%SZ)
# printf, not echo: `echo -n` prints nothing, and `-n` passes the character test.
word() { case $1 in ''|*[!A-Za-z0-9._+-]*) printf 'other\n' ;; *) if [ ${#1} -le 64 ]; then printf '%s\n' "$1"; else printf 'other\n'; fi ;; esac; }
record() { # <rc> <exit> <elapsed> <header> <charter> <charter_bytes> <prompt_bytes> <tokens> <commands> <reads> <session> <input> <cached> <output> <reasoning> <base> <tree> <recorded_tier>
  _c=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || { echo "codex-review: no pass record (not in a git checkout)" >&2; return 0; }
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$START" "$1" "$2" "$3" "$(word "$MODEL")" "$(word "$EFFORT")" \
    "$4" "$5" "$6" "$7" "$8" "$9" "${10}" "$(word "${11}")" "${12}" "${13}" "${14}" "${15}" "$(word "${16}")" "$(word "${17}")" "$(word "${18}")" >> "$_c/codex-passes.tsv" 2>/dev/null ||
    echo "codex-review: the pass record could not be written to $_c/codex-passes.tsv (the verdict stands)" >&2
}

# (7) Which charter parts, decided BEFORE anything runs or waits for a slot, so a typo
# costs nothing and is never a pass on the wrong charter (D-128, D-147, D-158). One word
# per caller-chosen part set, not a list to parse: four values are all there are.
P_ADAPTER=0 P_PROCESS=0
case ${CODEX_CHARTER-core} in
  core) ;;
  adapter) P_ADAPTER=1 ;;
  process) P_PROCESS=1 ;;
  all) P_ADAPTER=1 P_PROCESS=1 ;;
  *) die "CODEX_CHARTER='${CODEX_CHARTER}' is not core, adapter, process or all
  refused: unknown CODEX_CHARTER value" ;;
esac
if [ "${CODEX_NO_CHARTER:-0}" = "1" ] && [ "${CODEX_CHARTER-core}" != core ]; then
  die "CODEX_CHARTER=${CODEX_CHARTER} asks for charter GIVENs and CODEX_NO_CHARTER=1 for no charter
  refused: CODEX_CHARTER=${CODEX_CHARTER} with CODEX_NO_CHARTER=1"
fi
# The code-area parts (D-158, the rest of Codex report A4): the GIVENs only install code
# (53 111 119) or only the test watchdog (55 63) rests on. They are NOT caller-chosen: a
# caller who forgets a flag gets a review that misses a rule, so each rides EVERY pass by
# default, and only a diff the caller NAMES can drop one: CODEX_DIFF=<rev> (that rev
# against the working tree) or <a>..<b>, read with git, the part dropped when no path in
# it is in the part's area below. The script cannot read the diff unnamed: it is handed a
# prompt file, and any base it picked (main, a merge-base, HEAD) misses a diff that is not
# this checkout's tree, e.g. a review run from the main checkout of another lane's patch.
# So every failure here REFUSES or SENDS, never omits: unset sends both; set but empty, a
# leading `-` (git would read an option: `--output=<file>` writes one), a rev git cannot
# read, outside a git checkout, or a diff naming no path refuses (an empty diff is a range
# that is not the one under review); untracked files are added to the paths (a new file
# in an area must not hide), and only ever add. A part's AREA is every file its GIVENs'
# mechanism lives in and the part file itself, plus two rules by content: a changed line of
# docs/review-charter.md carrying the part's stub mark (a stub edited is judged against its
# full text). A path split by a newline in a name only adds a non-matching fragment.
# The prose that restates these GIVENs (README, USAGE, CLAUDE.md) is in an area by
# CONTENT, not path: a changed line naming the part's subject (the terms below). As
# paths they would carry the parts on most passes. Measured over main's last 100 commits
# (D-158): code paths alone keep the install part on 15 and the testinfra part on 2;
# with the prose terms, 25 and 6 (about 2.8 KB less a pass than before the split); with
# README and USAGE as paths, install on 44; with CLAUDE.md and the charter as paths too,
# 63 and 56, MORE bytes than before the split.
# Rejected: new CODEX_CHARTER values for these parts (a forgotten value omits them, the
# failure the default exists to prevent), and guessing the diff (above).
in_install() {
  case $1 in
    scripts/install.sh | scripts/uninstall.sh | scripts/install-lock.sh | scripts/wire-hooks.py | \
    scripts/gate-hook.py | scripts/install-skill.sh | scripts/skill-dest.sh | scripts/setup-clone.sh | scripts/codex-gate-row.sh | \
    scripts/check-install.sh | scripts/check-uninstall.sh | scripts/check-gate-line.sh | \
    scripts/check-setup-clone.sh | scripts/hooks | scripts/hooks/* | internal/cli/update.go | internal/cli/update_test.go | \
    internal/cli/uninstall.go | internal/cli/uninstall_test.go | internal/cli/browser_test.go | \
    docs/review-charter-install.md) return 0 ;;
  esac
  return 1
}
# The testinfra area names every file whose TestMain arms the watchdog (GIVEN 55: Arm()
# opens every TestMain, D-220) and the done-check that holds that, check-testguard.sh.
# It named cli_test.go alone, D-053's one caller, after D-220 armed four more, so a diff
# reordering store's or the adapter's TestMain reviewed against the stub only. By path,
# each, not `*_test.go` (that would send the part on nearly every code pass, D-158's
# reason for leaving 59 in the core) nor a basename (they differ: main, hook, ledger,
# migrate). check-codex-review.sh holds the list against the tree: a TestMain file
# added in a new package and missing here is red there.
in_testinfra() {
  case $1 in
    internal/testguard | internal/testguard/* | internal/cli/cli_test.go | internal/buddylist/main_test.go | \
    internal/harness/ledger_test.go | internal/store/migrate_test.go | cmd/buddy-adapter/hook_test.go | \
    scripts/check-testguard.sh | docs/review-charter-testinfra.md) return 0 ;;
  esac
  return 1
}
P_INSTALL=1 P_TESTINFRA=1 PASS_BASE=- PASS_TREE=-
if [ -n "${CODEX_DIFF+set}" ]; then
  [ "${CODEX_NO_CHARTER:-0}" != "1" ] || die "CODEX_DIFF picks charter parts and CODEX_NO_CHARTER=1 asks for no charter
  refused: CODEX_DIFF with CODEX_NO_CHARTER=1"
  case $CODEX_DIFF in
    '') die "CODEX_DIFF is set but empty (an unset variable spliced in?)
  refused: empty CODEX_DIFF" ;;
    -*) die "CODEX_DIFF='$CODEX_DIFF' starts with '-', which git would read as an option
  refused: CODEX_DIFF is not a revision" ;;
  esac
  git rev-parse --git-dir > /dev/null 2>&1 || die "CODEX_DIFF names a diff and this is not a git checkout
  refused: CODEX_DIFF outside a git checkout"
  DIFF_PATHS=$(mktemp "${TMPDIR:-/tmp}/codex-review-paths.XXXXXX")
  # Kept to the charter's assembly, where the core GIVENs are selected from it (D-250);
  # moved into $TMP once that exists, whose trap then replaces this one.
  trap 'rm -f "$DIFF_PATHS"' EXIT
  # --no-renames: a rename's old end is a path too; diff.relative off: paths from the top.
  if ! git -c diff.relative=false -c core.fsmonitor=false diff --name-only -z --no-renames "$CODEX_DIFF" -- > "$DIFF_PATHS" 2> /dev/null; then
    rm -f "$DIFF_PATHS"; die "git cannot read the diff CODEX_DIFF='$CODEX_DIFF' names
  refused: CODEX_DIFF is not a diff git can read"
  fi
  if [ ! -s "$DIFF_PATHS" ]; then
    rm -f "$DIFF_PATHS"; die "CODEX_DIFF='$CODEX_DIFF' names no changed path (a committed tip against itself?)
  refused: CODEX_DIFF names an empty diff"
  fi
  git -c core.fsmonitor=false ls-files -z --others --exclude-standard --full-name -- "$(git rev-parse --show-toplevel)" >> "$DIFF_PATHS" 2> /dev/null || true
  P_INSTALL=0 P_TESTINFRA=0 npaths=0 charter_hit=0
  while IFS= read -r _p; do
    [ -n "$_p" ] || continue
    npaths=$((npaths + 1))
    if in_install "$_p"; then P_INSTALL=1; fi
    if in_testinfra "$_p"; then P_TESTINFRA=1; fi
    case $_p in docs/review-charter.md | README.md | docs/USAGE.md | CLAUDE.md) charter_hit=1 ;; esac
  done <<EOF
$(tr '\000' '\n' < "$DIFF_PATHS")
EOF
  # By content, for the charter and the prose that restates these GIVENs (README, USAGE,
  # CLAUDE.md): a changed line (either side) carrying a part's stub mark is that stub
  # edited, and one naming the part's subject is a restatement a stub-only reviewer could
  # pass wrong (Codex code pass: "the install lock is a directory under HOME" in CLAUDE.md,
  # "the watchdog's deadline is -test.timeout"). The terms are words, so a restatement
  # in other words still escapes: the residual D-158 records. Unreadable here is a
  # refusal, not a miss: the paths above already read this diff. The pathspecs are
  # top-anchored (`:/`: from scripts/ a bare one names scripts/docs/...), color is off and
  # the text forced (color.diff=always or a `-diff` attribute hid every line; Codex), and a
  # change that yields no changed line at all sends both parts: it cannot say which did.
  if [ $charter_hit = 1 ]; then
    _cl=$(git -c diff.relative=false -c core.fsmonitor=false -c color.ui=false diff -U0 --no-color --text --no-renames --no-ext-diff --no-textconv "$CODEX_DIFF" -- \
      ':/docs/review-charter.md' ':/README.md' ':/docs/USAGE.md' ':/CLAUDE.md' 2> /dev/null) ||
      die "git cannot read the charter's or the prose's lines in CODEX_DIFF='$CODEX_DIFF'
  refused: CODEX_DIFF is not a diff git can read"
    _cl=$(printf '%s\n' "$_cl" | grep -E '^[-+]' | grep -Ev '^(\+\+\+|---) ' || true)
    if [ -z "$_cl" ]; then P_INSTALL=1 P_TESTINFRA=1; fi
    case $_cl in *'(full text: part `install`)'*) P_INSTALL=1 ;; esac
    case $_cl in *'(full text: part `testinfra`)'*) P_TESTINFRA=1 ;; esac
    if printf '%s\n' "$_cl" | grep -Eiq 'install|wire-hooks|buddy update|launchd|kickstart|BUDDY_BIN_DIR|gate-hook|agent-model|setup-clone'; then P_INSTALL=1; fi
    if printf '%s\n' "$_cl" | grep -Eiq 'testguard|watchdog|TestMain|forkexec|orphan|symboliz|test\.timeout|go test'; then P_TESTINFRA=1; fi
  fi
  _w() { if [ "$1" = 1 ]; then echo sent; else echo "stub only"; fi; }
  echo "codex-review: CODEX_DIFF=$CODEX_DIFF: $npaths path(s); install part $(_w $P_INSTALL), testinfra part $(_w $P_TESTINFRA) (D-158)" >&2
  # The reviewed range for the pass record (#191), resolved HERE, before codex runs: a
  # branch amended mid-pass (r1207a: a WIP commit amended 12 s into its pass) must not
  # name the tree it became. git's own range parse, the one `git diff` makes: rev-parse
  # prints the tip first, then `^<base>` (`<a>..<b>`, `<c>^!`), or for `<a>...<b>` both
  # ends and `^<merge-base>` per base. One positive and no negative is `<rev>` against
  # the working tree: its tip is a tree only when that tree is HEAD's (no tracked change,
  # no untracked file, the ones the paths above add, and no index entry marked
  # assume-unchanged or skip-worktree, whose edits that diff does not see: Codex code
  # pass), else `-`. A second merge base is
  # a `-` base (git warns and picks one; the record does not guess which), and any other
  # shape or a peel git refuses is `-` too: a missing field, never a guess.
  _sym=; case $CODEX_DIFF in *...*) _sym=1 ;; esac
  PASS_BASE=$(git rev-parse --revs-only "$CODEX_DIFF" 2> /dev/null | awk -v sym="$_sym" '
    /^\^/ { n[++nn] = substr($0, 2); next } { p[++np] = $0 }
    END { b = t = "-"
      if (sym) { if (np == 2) t = p[1]; if (np == 2 && nn == 1) b = n[1] }
      else if (np == 1 && nn == 1) { b = n[1]; t = p[1] } else if (np == 1 && nn == 0) { b = p[1]; t = "W" }
      print b, t }') || PASS_BASE='- -'
  PASS_TREE=${PASS_BASE#* } PASS_BASE=${PASS_BASE%% *}
  if [ "$PASS_TREE" = W ]; then
    PASS_TREE=-
    if git --no-optional-locks -c core.fsmonitor=false -c diff.relative=false diff --quiet --no-ext-diff HEAD -- 2> /dev/null &&
      [ -z "$(git -c core.fsmonitor=false ls-files --others --exclude-standard --full-name -- "$(git rev-parse --show-toplevel)" 2> /dev/null | head -1)" ] &&
      ! git -c core.fsmonitor=false ls-files -v --full-name -- "$(git rev-parse --show-toplevel)" 2> /dev/null | grep -q '^[a-zS]'; then PASS_TREE=HEAD; fi
  fi
  [ "$PASS_BASE" = - ] || PASS_BASE=$(git rev-parse -q --verify "$PASS_BASE^{commit}" 2> /dev/null) || PASS_BASE=-
  [ "$PASS_TREE" = - ] || PASS_TREE=$(git rev-parse -q --verify "$PASS_TREE^{tree}" 2> /dev/null) || PASS_TREE=-
fi
# The header word, in the order the parts are appended.
PARTS=core
[ $P_ADAPTER = 0 ] || PARTS=$PARTS+adapter
[ $P_INSTALL = 0 ] || PARTS=$PARTS+install
[ $P_TESTINFRA = 0 ] || PARTS=$PARTS+testinfra
[ $P_PROCESS = 0 ] || PARTS=$PARTS+process

# (5) Refuse to stack runs. Kill by PID, never `pkill -f` (see 4).
#
# live_runs() is THE detector, and it is a function so that nothing has to hand-roll one.
# `pgrep -f 'codex exec'` DIES on macOS ("illegal byte sequence") the moment a live run's
# argv carries non-ASCII, which a review prompt routinely does — and it dies by printing
# nothing and exiting non-zero, i.e. it reports BUSY as FREE. A waiter built on it exits
# at once and the next run is refused for "already running", which reads like the slot
# never freed.
#
# COUNT THE CODEX PROCESS, NOT ITS WATCHDOG. The pattern `codex exec` matches TWICE per
# run: the perl watchdog below is exec'd with the codex command as its argv, so its own
# command line carries the pattern. A bare match count reports 2 for one run and the cap
# means half what it says. Anchoring on the command NAME fixes it; the pid list stays
# whole-run so the kill-by-PID advice still points at something killable.
#
# The comm anchor FAILS CLOSED: if the pattern matches but no row's comm is `codex`, the
# anchor is wrong on this box, so report every match rather than reporting FREE.
# Reporting busy costs a wait; reporting free stacks runs, which is the failure this
# detector exists to prevent.
live_runs() {
	_lr_all=$(ps -eo pid,comm,command 2>/dev/null | grep "[c]odex exec")
	[ -n "$_lr_all" ] || return 0
	_lr_real=$(printf '%s\n' "$_lr_all" | awk '$2=="codex"{print $1}')
	[ -n "$_lr_real" ] || { printf '%s\n' "$_lr_all" | awk '{print $1}'; return 0; }
	printf '%s\n' "$_lr_real"
}
live_count() { live_runs | grep -c . ; }

# CODEX_SLOTS — how many reviews may be in flight AT ONCE across the whole box, not just
# this repo: several sessions run concurrently and each one's review is a mandatory,
# foreground, minutes-long step, so a single slot serialises the entire fleet behind
# whoever grabbed it first. The cap is sized to the fleet, not to a measured throughput
# ceiling — nothing here knows the provider's own limits, so if runs start FAILING rather
# than QUEUEING, that ceiling is what you have found and the remedy is a lower
# CODEX_SLOTS, never a longer watchdog.
#
# 8 since 2026-12-09 (the operator's word, beside the fast tier above; it was 4). A
# ceiling, not a target: each pass is also booked through the machine-wide memory slot
# (D-238; 0.5 GB a pass, memclassify.go) when the operator has turned it on, so on a
# 24 GB laptop already running a lane's tests a pass past what free memory allows
# queues at that gate (a MEMORY GATE wait) rather than starting here.
#
# It is enforced by OBSERVATION, not by a lock: N sessions checking simultaneously can all
# see the same free slot and all start, so treat the number as intent and expect an
# occasional overshoot. CODEX_SLOTS=1 for serial behavior. (Read and validated above.)

# The detector's own positive control. `ps -eo pid,command` is the one thing every clause
# here stands on, so prove it can see a process whose argv we KNOW — this shell — before
# trusting a zero from it. Without this, a ps that silently emitted nothing would read as
# "slot free" and every stacking guard below would be inert.
if ! ps -eo pid,command 2>/dev/null | awk -v p=$$ '$1 == p {found=1} END {exit !found}'; then
  die "the process-table detector is BROKEN (ps -eo pid,command cannot see this shell, pid $$) — a zero from it would read as 'slot free'; fix that before trusting any run"
fi

# CODEX_WAIT=<seconds>: block until a slot frees instead of refusing. Parallel sessions
# share a fixed pool, so "come back later" is a normal outcome, not an error — but the
# waiting belongs HERE, on the verified detector, not in a per-session poll. Keep it small
# (<=60s) and re-invoke, rather than asking one blocking call to cover the wait AND the
# run against the 600s foreground cap.
if [ "$WAIT" -gt 0 ]; then
  waited=0
  while [ "$(live_count)" -ge "$SLOTS" ] && [ "$waited" -lt "$WAIT" ]; do
    echo "codex-review: all $SLOTS slots busy (pids: $(live_runs | tr '\n' ' ')); waited ${waited}s of ${WAIT}s" >&2
    sleep 15
    waited=$((waited + 15))
  done
fi

live=$(live_runs || true)
n=$(printf '%s' "$live" | grep -c . || true)
if [ "$n" -ge "$SLOTS" ]; then
  echo "codex-review: all $SLOTS review slots are BUSY ($n live; pids: $(echo "$live" | tr '\n' ' '))." >&2
  ps -o pid,etime,time,%cpu -p $(echo "$live" | tr '\n' ',' | sed 's/,$//') >&2 || true
  echo "  Wait for one instead of stacking: CODEX_WAIT=60 sh scripts/codex-review.sh <prompt>" >&2
  echo "  If a row's CPU time is ~0 while ELAPSED climbs, THAT ONE is WEDGED (almost certainly" >&2
  echo "  backgrounded). Kill that PID specifically — never all of them, and never pkill -f;" >&2
  echo "  a peer session's healthy run is very likely one of these rows." >&2
  echo "codex-review: refusing to start a competing run (exit 75: NOT RUN)" >&2
  # Its own exit code and its own word: a busy pool is "come back later", not a
  # refusal of the request, and the out-file must say nothing was reviewed.
  [ -z "$OUT" ] || echo "codex-review: NOT RUN -- all $SLOTS review slots were busy ($n live); nothing was reviewed. Rerun (CODEX_WAIT=60) to the same out-file." > "$OUT"
  record - 75 - - - - - - - - - - - - - - - -
  exit 75
fi
[ "$n" -eq 0 ] || echo "codex-review: $n of $SLOTS slots in use; starting in the free one." >&2

TMP=$(mktemp -d "${TMPDIR:-/tmp}/codex-review.XXXXXX")
if [ -n "${DIFF_PATHS:-}" ]; then mv "$DIFF_PATHS" "$TMP/paths"; DIFF_PATHS=$TMP/paths; fi
# The signal traps EXIT, and the EXIT trap cleans up once (#128, #120's shape): a trap
# on INT or TERM with no `exit` removed $TMP and sh resumed the script, reading and
# publishing from a directory already gone. sh holds a trap until its foreground perl
# returns, so codex is ended (above) before this exit runs.
trap 'rm -rf "$TMP"' EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

if [ "$SRC" = "-" ]; then cat > "$TMP/raw"; else [ -f "$SRC" ] || die "no such prompt file: $SRC"; cat "$SRC" > "$TMP/raw"; fi
[ -s "$TMP/raw" ] || die "the prompt is empty"

# (7) The standing charter, prepended so settled decisions arrive as GIVENs instead of
# being re-litigated, and environment facts arrive stated instead of being re-derived by
# exploration — which is the dominant timeout mode.
# Both paths on their own lines: check-prose-budget.sh reads them from here.
CHARTER="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)/docs/review-charter.md"
CHARTER_ADAPTER="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)/docs/review-charter-adapter.md"
CHARTER_PROCESS="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)/docs/review-charter-process.md"
CHARTER_INSTALL="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)/docs/review-charter-install.md"
CHARTER_TESTINFRA="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)/docs/review-charter-testinfra.md"
CHARTER_SELECT="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)/charter-select.py"
CHARTER_AREAS="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)/charter-areas.tsv"
REVIEWER_LINE='You are a constrained review pass, and the charter above is already in this prompt: do not open CLAUDE.md, docs/DESIGN.md or docs/review-charter.md unless the review below asks for one of them (AGENTS.md says to read them before CHANGING the repository; a review changes nothing). Read only what the review below asks for.'
if [ "${CODEX_NO_CHARTER:-0}" != "1" ]; then
  [ -f "$CHARTER" ] || die "docs/review-charter.md is missing (CODEX_NO_CHARTER=1 to skip)"
  # The core GIVENs a named diff touches ride in full, the rest as one-line stubs cut from
  # their own words (D-250, #171: the charter was 32-42% of a pass's uncached input).
  # charter-select.py says which, by CHARTER_AREAS, and fails OPEN: a path, a GIVEN or an
  # area the table does not know sends that GIVEN (or all of them) in full, and any fault
  # in it (a missing script or table, a table that does not parse, git failing on the
  # content read) sends the whole core with one stderr line, since D-158 already proved
  # the diff readable and only the selection is lost. No CODEX_DIFF, no selection.
  if [ -n "${DIFF_PATHS:-}" ]; then
    # Into its own file, moved only on success: a selector dying mid-write leaves no
    # partial core for the fallback to append to (Codex code pass).
    { python3 -I -B "$CHARTER_SELECT" select "$CHARTER" "$CHARTER_AREAS" "$DIFF_PATHS" "$CODEX_DIFF" > "$TMP/charter.sel" &&
      mv "$TMP/charter.sel" "$TMP/charter"; } || {
      echo "codex-review: the core GIVENs could not be selected (above); every one rides in full (D-250)" >&2
      cat "$CHARTER" > "$TMP/charter"
    }
  else
    cat "$CHARTER" > "$TMP/charter"
  fi
  if [ $P_ADAPTER = 1 ]; then
    [ -f "$CHARTER_ADAPTER" ] || die "docs/review-charter-adapter.md is missing; CODEX_CHARTER=${CODEX_CHARTER} asked for it"
    { printf '\n\n'; cat "$CHARTER_ADAPTER"; } >> "$TMP/charter"
  fi
  # A missing code-area part refuses like a missing asked-for one: it rides by default
  # because a review without it misses a rule (D-158).
  if [ $P_INSTALL = 1 ]; then
    [ -f "$CHARTER_INSTALL" ] || die "docs/review-charter-install.md is missing (it rides every pass whose CODEX_DIFF does not leave it out)"
    { printf '\n\n'; cat "$CHARTER_INSTALL"; } >> "$TMP/charter"
  fi
  if [ $P_TESTINFRA = 1 ]; then
    [ -f "$CHARTER_TESTINFRA" ] || die "docs/review-charter-testinfra.md is missing (it rides every pass whose CODEX_DIFF does not leave it out)"
    { printf '\n\n'; cat "$CHARTER_TESTINFRA"; } >> "$TMP/charter"
  fi
  if [ $P_PROCESS = 1 ]; then
    [ -f "$CHARTER_PROCESS" ] || die "docs/review-charter-process.md is missing; CODEX_CHARTER=${CODEX_CHARTER} asked for it"
    { printf '\n\n'; cat "$CHARTER_PROCESS"; } >> "$TMP/charter"
  fi
  # One fixed line after the charter (Codex report A1): of 97 surviving out-files, 84
  # passes opened CLAUDE.md, 84 docs/DESIGN.md and 80 the charter itself, because
  # AGENTS.md (which codex loads on every run) says to read them before changing the
  # repository. The charter is ~28% of a pass's input and rides every request; reading
  # it again buys nothing. AGENTS.md says the same to a reviewer. Not under
  # CODEX_NO_CHARTER=1: a pass with no charter may need to read it.
  { cat "$TMP/charter"; printf '\n\n%s\n' "$REVIEWER_LINE"; printf '\n---\n\n'; cat "$TMP/raw"; } > "$TMP/full"
  mv "$TMP/full" "$TMP/raw"
  CHARTER_NOTE="charter=$(wc -c < "$TMP/charter" | tr -d ' ')B($PARTS)"
else
  CHARTER_NOTE="charter=off"
fi

# (4) ASCII-fold, through scripts/ascii-fold.py: its table is the one check-charter.sh
# folds the charter with, so a GIVEN that would reach the reviewer with a `?` in place
# of a character (`fence.Field`'s `␣` did, Codex report A5) fails that check first.
# -I: the cwd is the repository under review, and a planted module there must not run.
FOLD="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)/ascii-fold.py"
[ -f "$FOLD" ] || die "scripts/ascii-fold.py is missing; the prompt cannot be folded
  refused: no fold table"
LC_ALL=C tr -d '\000' < "$TMP/raw" | python3 -I -B "$FOLD" > "$TMP/prompt" || die "scripts/ascii-fold.py failed; nothing was run
  refused: the fold failed"

echo "codex-review: model=$MODEL effort=$EFFORT tier=$TIER(requested) budget=${BUDGET}s $CHARTER_NOTE prompt=$(wc -c < "$TMP/prompt") bytes" >&2
# The caller's half of (1), beside the budget it has to cover (Codex report A7).
echo "codex-review: the caller runs this in the FOREGROUND with a 600000 ms tool timeout: Claude Code's Bash tool backgrounds a call past its 120 s default, and a backgrounded pass can wedge (D-157)" >&2

# (1)(2)(6) Foreground, stdin the prompt file, watchdog. perl and the child it forks
# inherit that stdin, and `exec @ARGV` hands it to codex, which reads `-` from it.
#
# The fork+setpgid+TERM->KILL form, NOT `alarm; exec`. The simpler form is a measured
# NO-OP against a Go child, because Go ignores an uncaught SIGALRM — and its verdict was
# inferred from the child's exit code, so a binary that trapped the signal and exited 0
# within the grace period would read as a SUCCESSFUL run with silently truncated output,
# on the very instrument every review receipt rests on. Here the $timed_out LATCH is the
# verdict (exit 124, unconditional once fired), the parent escalates TERM->KILL on the
# process GROUP, waitpid retries EINTR, and a failed exec is a fail-closed 127.
#
# A SIGNAL TO perl ENDS codex TOO (#128). codex runs in its own process group, so ^C
# (INT to the terminal's foreground group: sh and perl, not codex), a closed terminal
# (HUP) or a harness ending the call (TERM) killed perl by the default action and left
# codex reparented to pid 1: no deadline, a review slot held, writing `-o` into a $TMP
# already gone (reproduced with a `sleep` stand-in: perl rc=143, child alive, ppid 1).
# So INT, HUP and TERM get the timeout's TERM-then-KILL on the group, its flat 2 s grace
# included, and perl exits 128+signal. The handler NEVER reaps: an unreaped child pins
# its pid, so the group id cannot be reused under the KILL (Codex code pass: an early
# reap let a busy machine hand -$pid to an unrelated group); a child already gone is
# reaped, not signalled, and the alarm is disarmed, so a cancel begun is not then
# reported as a timeout. (Dying of the signal instead was tried and
# changed nothing measurable: the wrapper traps INT itself, below, so it exits 130 once
# perl returns, whatever perl's status.) They are BLOCKED across the fork, so a signal
# landing before the handlers exist is held, not fatal; the child unblocks before its
# exec (exec keeps the mask) and keeps whatever dispositions perl inherited (a nohup's
# ignored HUP), as before.
set +e
T0=$(date +%s)
perl -MPOSIX -e '
  my $t = shift;
  my $stops = POSIX::SigSet->new(SIGINT, SIGHUP, SIGTERM);
  sigprocmask(SIG_BLOCK, $stops);
  my $pid = fork();
  die "fork: $!\n" unless defined $pid;
  if ($pid == 0) {
    POSIX::setpgid(0, 0);
    sigprocmask(SIG_UNBLOCK, $stops);
    exec @ARGV; exit 127;
  }
  POSIX::setpgid($pid, $pid);
  my ($stopped, $status) = ("", undef);
  my $reaped = 0;
  my $stop = sub {
    return if $stopped;
    $stopped = $_[0];
    alarm 0;
    return if $reaped;
    # Asked of the kernel, not only the flag: a signal handled between the main loop
    # waitpid and its `$reaped = 1` sees -1 here. 0 is a child alive or a zombie, either
    # of which still pins the group id.
    my $w = waitpid($pid, WNOHANG);
    if ($w == $pid) { $reaped = 1; $status = $?; }
    return if $reaped || $w < 0;
    kill "TERM", -$pid; select undef, undef, undef, 2.0; kill "KILL", -$pid;
  };
  $SIG{$_} = $stop for qw(INT HUP TERM);
  sigprocmask(SIG_UNBLOCK, $stops);
  my $timed_out = 0;
  my $deadline = time + $t;
  $SIG{ALRM} = sub {
    return if time() < $deadline;
    $timed_out = 1;
    kill "TERM", -$pid; select undef, undef, undef, 2.0; kill "KILL", -$pid;
  };
  alarm $t;
  my $waited;
  do { $waited = waitpid($pid, 0); if ($waited == $pid) { $reaped = 1; $status = $?; } } while $waited < 0 && $!{EINTR};
  alarm 0;
  exit 124 if $timed_out;
  exit 128 + ({INT => 2, HUP => 1, TERM => 15}->{$stopped} || 15) if $stopped;
  exit 125 unless defined $status;
  exit(128 + ($status & 127)) if $status & 127;
  exit($status >> 8);
' "$BUDGET" \
  codex exec -s read-only -m "$MODEL" -c model_reasoning_effort="$EFFORT" \
  -c approval_policy="$APPROVAL" -c service_tier="$TIER" -o "$TMP/reply" \
  - < "$TMP/prompt" > "$TMP/out" 2>&1
rc=$?
T1=$(date +%s)
set -e

# (3) VERIFY the header rather than trusting it. ANCHORED to the run header: the block
# between codex's first two `--------` lines, which precedes the echoed prompt, and each
# line matched whole. The old check was an unanchored grep over the entire output, so a
# prompt or a reply that quoted `model: gpt-6-astra` satisfied it, and so did
# `model: gpt-6-astra-mini` for a prefix. The approval line is held to the pin the same
# way (D-272): `on-request`, or no `approval:` line at all, is a MISMATCH, so a codex that
# stops honouring the `-c` (or renames the key) fails the pass instead of passing silently.
hdr() { awk -v k="$1" '/^--------$/ { if (++n == 2) exit; next } n == 1 && index($0, k ": ") == 1 { print substr($0, length(k) + 3); exit }' "$TMP/out"; }
got_model=$(hdr model)
got_effort=$(hdr "reasoning effort")
got_approval=$(hdr approval)
if [ "$got_model" = "$MODEL" ] && [ "$got_effort" = "$EFFORT" ] && [ "$got_approval" = "$APPROVAL" ]; then
  header=ok
else
  header=MISMATCH
  echo "codex-review: HEADER MISMATCH -- the run header says model=${got_model:-<none>} effort=${got_effort:-<none>} approval=${got_approval:-<none>}, not $MODEL / $EFFORT / $APPROVAL." >&2
  if [ "$got_model" != "$MODEL" ] || [ "$got_effort" != "$EFFORT" ]; then
    echo "  A silent downgrade makes this a same-model-family review, i.e. no gate at all." >&2
  fi
  if [ "$got_approval" != "$APPROVAL" ]; then
    echo "  Under an approval policy other than $APPROVAL the reviewer can run commands outside its read-only sandbox (D-272)." >&2
  fi
fi

# codex's own token count: the number on the line after its last `tokens used` line
# (a reply that itself says "tokens used" is followed by prose, not a number). Only
# from a run that finished (rc 0): codex prints the footer last, after the echoed
# prompt, so the last one is its own; a run killed before its footer would hand over
# a `tokens used` line the PROMPT carried. At most 12 digits, so a row stays short.
tokens=
[ "$rc" -ne 0 ] || tokens=$(awk '/^tokens used$/ { if ((getline t) > 0 && t ~ /^[0-9,]+$/) v = t } END { gsub(/,/, "", v); if (length(v) <= 12) print v }' "$TMP/out")
# Exit 3 only overrides a 0: a failed codex keeps its own code, which says more. The
# status line carries both: rc is codex's, exit is this script's.
xrc=$rc
if [ "$rc" -eq 0 ] && { [ "$header" != ok ] || [ ! -s "$TMP/reply" ]; }; then xrc=3; fi

# The record's counts. A command is the line after an `exec` line; one naming the
# three files AGENTS.md's read line names is a charter re-read (A1). Counted over the
# whole transcript, so a prompt that itself carries a bare `exec` line over-counts:
# a ceiling, not an exact figure.
counts=$(awk '/^exec$/ { if ((getline c) > 0) { n++; if (c ~ /CLAUDE\.md|DESIGN\.md|review-charter\.md/) r++ } } END { printf "%d %d", n, r }' "$TMP/out")
session=$(awk '/^--------$/ { if (++n == 2) exit; next } n == 1 && index($0, "session id: ") == 1 { print substr($0, 13); exit }' "$TMP/out")
case $CHARTER_NOTE in charter=off) cpart=off cbytes=0 ;; *) cpart=$PARTS cbytes=$(wc -c < "$TMP/charter" | tr -d ' ') ;; esac

# The token split (#155): input, cached input, output, reasoning output. The footer
# above cannot tell a cache hit from fresh input: it is input - cached + output (all
# 197 of the record's rc-0 passes from 2026-11-11 to 11-23, against their rollouts), so
# whether the charter is a third of a pass or mostly a cache hit could not be read
# from this record. Read from the rollout codex itself writes,
# $CODEX_HOME/sessions/YYYY/MM/DD/rollout-*-<session id>.jsonl (CODEX_HOME defaults to
# ~/.codex, as codex reads it): its last `token_count` event's `total_token_usage`.
# Rejected: `codex exec --json`, the documented JSONL stream with the same usage. It
# replaces the human transcript on stdout, which the header check (3), the session
# id, the command counts and the transcript beside the out-file are all read from;
# every one would have to be rebuilt from a stream no pass here has yet been run
# with, the header check (the pin) included. The rollout needs no change to how codex runs, so
# everything this script reads and writes today stays byte for byte as it was. Read
# only from a pass with a footer (rc 0), and recorded only when the split AGREES with
# the footer, so a rollout of another pass or one not yet flushed cannot stand in for
# this one; else `-` and a stderr note, never zero and never a changed verdict. A
# rollout codex has since compressed (`.jsonl.zst`, days later) is never this pass's.
# A session id word() would rewrite (to `other`) is not looked up: `other` would name
# some other pass's rollout (Codex code pass). python3 -I: already required (the fold,
# 4), and stdlib JSON; nothing from the rollout leaves it but four bounded integers and
# the recorded tier, a word (#209).
split='- - - -' rtier=- _tread=0
# ${HOME:+}: under set -u an unset HOME would end the script here, after the run and
# before its verdict is written.
_chome=${CODEX_HOME:-${HOME:+$HOME/.codex}}
if [ -n "$tokens" ] && [ -n "$session" ] && [ "$(word "$session")" = "$session" ] && [ -n "$_chome" ]; then
  _tread=1
  _rs=$(python3 -I -B -c '
import glob, json, os, re, sys
d, sid, foot = sys.argv[1], sys.argv[2], int(sys.argv[3])
miss = ["-"] * 4
tier, twhy = "-", ""
def done(v, why=""):
    if why:
        sys.stderr.write("codex-review: no token split in the pass record (%s)\n" % why)
    if twhy:
        sys.stderr.write("codex-review: no recorded service tier (%s)\n" % twhy)
    print(" ".join(v + [tier]))
    sys.exit(0)
ps = glob.glob(os.path.join(glob.escape(d), "*", "*", "*", "rollout-*-" + glob.escape(sid) + ".jsonl"))
if len(ps) != 1:
    twhy = "%d rollouts name this session" % len(ps)
    done(miss, twhy)
u = None
# The tier codex SET (#209): the last thread_settings_applied event, replacing any
# earlier one as token_count does, so a later one with no tier leaves none.
st = None
try:
    with open(ps[0], encoding="utf-8", errors="replace") as f:
        for line in f:
            try:
                o = json.loads(line)
            except ValueError:
                continue
            p = o.get("payload") if isinstance(o, dict) else None
            # Every token_count replaces the last: one with no total after a total
            # leaves none, so an earlier figure cannot stand in for the final one.
            if isinstance(p, dict) and p.get("type") == "token_count":
                i = p.get("info")
                t = i.get("total_token_usage") if isinstance(i, dict) else None
                u = t if isinstance(t, dict) else None
            elif isinstance(p, dict) and p.get("type") == "thread_settings_applied":
                s = p.get("thread_settings")
                st = s.get("service_tier") if isinstance(s, dict) else None
except OSError:
    twhy = "its rollout cannot be read"
    done(miss, twhy)
# A word, as word() holds the row to: anything else is `other`, never text.
if st is None:
    twhy = "its rollout records none"
elif isinstance(st, str) and re.fullmatch(r"[A-Za-z0-9._+-]{1,64}", st, re.ASCII):
    tier = st
else:
    tier = "other"
keys = ("input_tokens", "cached_input_tokens", "output_tokens", "reasoning_output_tokens")
if u is None or not all(type(u.get(k)) is int and 0 <= u[k] < 10 ** 12 for k in keys):
    done(miss, "its rollout has no token usage")
v = [u[k] for k in keys]
if v[1] > v[0] or v[0] - v[1] + v[2] != foot:
    done(miss, "its rollout usage disagrees with the tokens-used footer")
done([str(x) for x in v])
' "$_chome/sessions" "$session" "$tokens") || _rs=
  # Four fields, each digits or `-`, then the tier, a word, or the row would shift:
  # python missing or broken.
  if printf '%s\n' "$_rs" | awk '{ n++ } NF != 5 { bad = 1 } { for (i = 1; i <= 4; i++) if ($i !~ /^([0-9]+|-)$/) bad = 1 } $5 !~ /^[A-Za-z0-9._+-]+$/ || length($5) > 64 { bad = 1 } END { exit !(n == 1 && !bad) }'; then
    split=${_rs% *} rtier=${_rs##* }
  fi
fi
# Not read at all (no finished pass, no session id, no CODEX_HOME or HOME): said, so a
# `recorded=none` is never unexplained (Codex code pass). The python says its own misses.
[ "$_tread" = 1 ] || echo "codex-review: no recorded service tier (the rollout was not read: no finished pass, session id or codex home)" >&2
# The recorded tier in the request's names: codex writes the `fast` tier `priority`
# (#209's counts: 437 `priority` rollouts, no `fast`), and a request of `priority`
# compares as `fast` too. Never a changed verdict: a warning, and the status line.
case $rtier in priority) rtier=fast ;; esac
_rq=$TIER; case $_rq in priority) _rq=fast ;; esac
if [ "$rtier" != - ] && [ "$rtier" != "$_rq" ]; then
  echo "codex-review: WARNING -- codex recorded service tier $rtier, not the requested $TIER (its saved setting, not proof of what was sent); the verdict stands." >&2
fi
STATUS="codex-review: status rc=$rc exit=$xrc elapsed=$((T1 - T0))s model=$MODEL effort=$EFFORT header=$header got=${got_model:-none}/${got_effort:-none}/${got_approval:-none} tier=$TIER(requested) recorded=$(if [ "$rtier" = - ]; then printf none; else printf '%s' "$rtier"; fi) $CHARTER_NOTE prompt=$(wc -c < "$TMP/prompt" | tr -d ' ')B tokens=${tokens:-none}"
record "$rc" "$xrc" "$((T1 - T0))" "$header" "$cpart" "$cbytes" "$(wc -c < "$TMP/prompt" | tr -d ' ')" "${tokens:--}" ${counts} "${session:--}" ${split} "$PASS_BASE" "$PASS_TREE" "$rtier"

fired=0
if [ "$rc" -eq 124 ] || [ "$rc" -eq 142 ] || [ "$rc" -eq 14 ]; then
  fired=1
  echo "codex-review: the ${BUDGET}s watchdog FIRED." >&2
  echo "  This is a SCOPE problem, not a reason to background it. Cut the prompt down --" >&2
  echo "  name the exact files/symbols to read, say 'do not explore', 'no web search'." >&2
  echo "  A tightly scoped pass returns in minutes; a broad one explores until it dies." >&2
fi

# The verdict file, built in $TMP and then written OVER the armed files in place (not
# renamed into the directory: a writable out-file in a directory the caller cannot
# write would fail a rename after the run, and the trap would delete the result). The
# transcript goes first, so a verdict never points at a missing one. Writing in place is
# not atomic: an interrupted write leaves a file without its last line, so a verdict
# without its `codex-review: status` line is not a finished verdict.
TR=${OUT:+$OUT.transcript}
{
  if [ "$fired" -eq 1 ]; then
    echo "codex-review: NO VERDICT -- the ${BUDGET}s watchdog fired (rc=$rc); the partial transcript is ${TR:-on stdout}."
  elif [ "$rc" -ne 0 ]; then
    echo "codex-review: NO VERDICT -- codex exited $rc; the transcript is ${TR:-on stdout}."
  elif [ ! -s "$TMP/reply" ]; then
    echo "codex-review: NO VERDICT -- codex exited 0 but wrote no reply; the transcript is ${TR:-on stdout}."
  else
    if [ "$header" != ok ]; then
      echo "codex-review: HEADER MISMATCH -- the run header says model=${got_model:-<none>} effort=${got_effort:-<none>} approval=${got_approval:-<none>}: this reply is NOT a $MODEL@$EFFORT pass under approval $APPROVAL, and no receipt may cite it as one."
    fi
    cat "$TMP/reply"
    echo
  fi
  echo "$STATUS"
} > "$TMP/verdict"

if [ -n "$OUT" ]; then
  { cat "$TMP/out"; echo "$STATUS"; } > "$TR"
  cat "$TMP/verdict" > "$OUT"
  cat "$OUT"
else
  cat "$TMP/out"
  echo "$STATUS"
fi
exit "$xrc"
