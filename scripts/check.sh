#!/bin/sh
# buddy-system repo check.
#
# Usage: sh scripts/check.sh [all|hermetic|live]      (default: all)
#
#   hermetic  the docs checks first (#176), then gofmt, source-shape gates,
#             vet, tests, -race (with a -timeout), the other per-feature
#             done-checks, and the qualification scripts' hermetic self-tests
#             and syntax sweep. Needs nothing but the toolchain, git and
#             python3 (node optional, reported when absent). This is the tier
#             a fresh clone can run, and the tier CI runs.
#   live      the oscar legs, which drive the real pinned server binary.
#   all       both. The DEFAULT, and it exits 2 when the live binary is absent.
#
# WHY `all` IS THE DEFAULT even though it can exit 2 on a fresh clone: the live
# leg is REGISTERED here so it runs somewhere real. A suite that quietly skips
# the leg it cannot run reports the same green as one that ran it, and then
# nobody ever notices the leg stopped running. Exit 2 says "not run", which is a
# different fact from both pass and fail. Ask for `hermetic` when you mean it —
# opting out explicitly is fine; opting out silently is what is refused.
#
# CALLER TRAP, measured: `sh scripts/check.sh | tail` reports rc=0 over a FAILING
# run, because sh has no pipefail. Read the summary line, or drop the pipe.
#
# The -race legs are UNSCOPED on purpose. This repo is a concurrency story
# almost everywhere — a reconnecting daemon, a socket server, per-session
# hooks over a shared SQLite ledger — so a race leg scoped to one package
# would leave the rest ungated, and a race no check can observe is a race
# nobody will find. Its cost, measured from CI log timestamps (#138: the
# median of 5 runs on main, ubuntu, Go 1.26.8): ~300 s of a ~741 s hermetic
# tier, internal/cli ~290 s and internal/store ~150 s of it (the "~17s" this
# said before was stale by more than ten times; ~3 s live, measured locally
# earlier). Paid knowingly: scoping it is the honesty problem. Issue #4:
# before this existed, a real data race sat green at HEAD indefinitely,
# visible only to someone who typed -race by hand.
set -eu
# EXIT 2 IS "NOT RUN", AND ONLY THE TWO PATHS THAT MEAN IT MAY SAY IT (#118).
# Every leg below runs under set -e and its own status becomes this script's,
# and gofmt exits 2 on a file it cannot parse: `fmt=$(gofmt -l ...)` ended
# the run with 2 before any summary line, which a caller reading the code
# takes for a passed hermetic half with the live leg absent (reproduced on
# 6fb58ac by check-check.sh). A self-test whose argparse refuses a flag, or a
# `go vet` that cannot load a package, does the same. So the mapping is one
# trap, not a guard per leg: any 2 that did not come through `notrun=1` (an
# unknown tier; no oscar binary) leaves as 1, a FAIL.
notrun=
trap 'rc=$?; [ "$rc" != 2 ] || [ -n "$notrun" ] || { echo "check.sh: FAIL -- a step above exited 2; exit 2 is reserved for \"not run\" (an unknown tier, or no live server binary), so this run exits 1 (#118)" >&2; exit 1; }' EXIT
# The driver is not a session in any fixture ledger. Standalone done-checks
# also scrub these in lib.sh; cover the Go and pre-push legs here as well.
unset CODEX_THREAD_ID CODEX_SESSION_ID
# GIT'S LOCAL ENVIRONMENT IS NOT THIS SUITE'S (#49). Run from a hook, git hands
# us GIT_DIR, and from a LINKED worktree it is absolute: measured 2026-09-27, a
# pre-push from one sent every fixture's `git -C <tmp> …` into the real
# repository, which came out bare with repositoryformatversion=99. Git's own
# list plus a fixed copy, so a git that dies on the repository it was pointed
# at still leaves nothing set. The test binaries scrub again in TestMain
# (testguard.ScrubGitEnv), for a `go test` started some other way.
for v in $(git rev-parse --local-env-vars 2>/dev/null || true) \
  GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_CONFIG GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT \
  GIT_OBJECT_DIRECTORY GIT_DIR GIT_WORK_TREE GIT_IMPLICIT_WORK_TREE GIT_GRAFT_FILE \
  GIT_INDEX_FILE GIT_NO_REPLACE_OBJECTS GIT_REPLACE_REF_BASE GIT_PREFIX GIT_SHALLOW_FILE \
  GIT_COMMON_DIR; do
  unset "$v"
done
# Safe spelling, not `cd "$(dirname "$0")/.."`: that resolves through the
# CALLER's $CDPATH and can run this whole suite against a DIFFERENT checkout.
# scripts/lib.sh has the measurement.
CDPATH= cd -- "$(dirname -- "$0")/.."

TIER=${1:-all}
case "$TIER" in
  all|hermetic|live) ;;
  *) echo "check.sh: unknown tier '$TIER' (want all, hermetic or live)" >&2; notrun=1; exit 2 ;;
esac
run_hermetic=1; run_live=1
[ "$TIER" = live ] && run_hermetic=0
[ "$TIER" = hermetic ] && run_live=0

if [ "$run_hermetic" = 1 ]; then
  # Per-feature done-checks. A feature whose done-check is not invoked here is
  # a feature nothing gates, and since D-116 that sentence is a gate (below).
  # Each runs through done_check, which records the name only AFTER the check
  # returned 0, so the gate judges what RAN, not what this file spells: a line
  # commented out, inside a dead branch or a function nobody calls, or
  # respelled to some other script records nothing. The `|| exit 1` is not
  # redundant with set -e: a call written `done_check x || …` runs the body
  # with errexit OFF, and the failed check was then recorded as run (Codex
  # code pass). What a check does once running (a NOT RUN skip that exits 0)
  # is its own controls' business: this proves it ran and returned 0.
  ran=" "
  done_check() { sh "scripts/check-$1.sh" || exit 1; ran="$ran$1 "; }
  # THE DOCS CHECKS RUN FIRST (#176). They take about 3 s together and read
  # only prose; they ran after both test legs, so a docs red (a ceiling, an
  # index line, a GIVEN) came only after them: on CI (the run of 43c99f1,
  # 2026-12-01) check-charter reported 14 min into a 23-min job, and later
  # on a loaded machine. Before anything else, gofmt included, so
  # the first `go` this script runs comes after them; check-check.sh plants a
  # red in each beside a control that reaches the first `go test`.
  done_check prose-budget
  done_check index
  done_check charter

  fmt=$(gofmt -l cmd internal)
  [ -z "$fmt" ] || { echo "gofmt needed: $fmt"; exit 1; }
  # Source-shape gate for issue #4. fakeConn's events channel is closed by the
  # daemon's shutdown watcher, so any bare send into it races that close. Exactly
  # one raw send is legal: the guarded one inside emit. This is gated by GREP and
  # not by -race because -race structurally cannot see it — measured, a raw send
  # restored at a test-body call site survives 5 of 5 race runs, since only
  # ChatJoin has a second goroutine live at the same instant. Two clauses on
  # purpose: the count catches a new send, the identity catches this gate being
  # quietly defeated by respelling the line it allows.
  raws=$(grep -o '\.events <-' internal/buddylist/chatd_test.go | wc -l | tr -d ' ')
  [ "$raws" = 1 ] || { echo "check.sh: $raws raw sends into fakeConn.events; exactly 1 is allowed (inside emit). Route events through emit/push — issue #4." >&2; exit 1; }
  grep -q 'case f\.events <- ev:' internal/buddylist/chatd_test.go || { echo "check.sh: emit's guarded send is gone or respelled — re-point this gate in the same commit." >&2; exit 1; }

  # Every script that git executes must at least parse. A hook with a syntax
  # error fails at commit time, which is the worst moment to discover it. The
  # glob also covers scripts/lib.sh, which nothing executes and all four
  # done-checks SOURCE — a syntax error there takes every one of them down.
  for s in .githooks/* scripts/*.sh; do
    [ -f "$s" ] || continue
    sh -n "$s" || { echo "check.sh: $s has a syntax error" >&2; exit 1; }
  done

  # CDPATH GATE, source-shape. `cd "$(dirname "$0")/.."` resolves its operand
  # through the CALLER's exported $CDPATH before the filesystem, so with
  # CDPATH=$HOME/src set for interactive convenience a script can land in a
  # DIFFERENT checkout — and then every leg below builds, seeds and greps that
  # one while reporting GREEN for this one. Six of the nine scripts here carried
  # the unsafe spelling (counted, 2026-09-08); the safe one is `CDPATH= cd -- …`, and
  # scripts/lib.sh carries the reasoning. grep-shaped because no test can see
  # the class: a suite run against the wrong repo still passes.
  #
  # Two clauses, the same as the fakeConn gate above: the scan, and a planted
  # control the scan MUST agree with, so a respelled pattern that matches
  # nothing cannot report the same GREEN as a clean tree. The scan is a pattern
  # and TWO filters: whole-comment lines are dropped (this very comment quotes
  # the bad spelling, and so does lib.sh) and so is the safe spelling itself.
  cdscan() { grep -nHE 'cd +(--)? *"?\$\(dirname' "$@" | grep -v ':[[:space:]]*#' | grep -v 'CDPATH= cd -- '; }
  # THE CONTROL IS FOUR LINES, NOT ONE, because a one-line control arms the
  # pattern and NEITHER FILTER — and the filters are what decide the scan is
  # allowed to drop something. Measured, review 2026-09-08: widen the comment
  # filter to `grep -v '#'` (the sloppy edit somebody reaches for when this
  # comment's own quoting of the bad spelling trips the scan) and restore
  # scripts/run-local.sh:11 to the unsafe spelling it carried until this
  # commit — trailing comment and all, which is how that line is really
  # written. The one-line control still passed, the gate printed NOTHING and
  # exited 0, and the violation shipped. So the control pins WHICH lines come
  # back, not merely that something did:
  #   1  bare violation                  -> MUST be reported
  #   2  violation + trailing comment    -> MUST be reported (arms filter 1)
  #   3  a wholly commented-out mention  -> must NOT be (this file has one)
  #   4  the safe spelling               -> must NOT be (arms filter 2)
  # `dirname` arrives as a printf ARGUMENT so none of these lines spells the bad
  # idiom here and trips the scan on check.sh itself; the control file holds it
  # verbatim.
  cdctl=$(mktemp -t cdpath-control.XXXXXX)
  printf 'cd "$(%s "$0")/.."\ncd "$(%s "$0")/.."   # trailing comment\n  # cd "$(%s "$0")/.."\nCDPATH= cd -- "$(%s -- "$0")/.."\n' dirname dirname dirname dirname > "$cdctl"
  ctlhit=$(cdscan "$cdctl" | sed 's/^[^:]*:\([0-9][0-9]*\):.*$/\1/' | tr '\n' ' ' || true); rm -f "$cdctl"
  [ "$ctlhit" = "1 2 " ] || { echo "check.sh: the CDPATH scan reported line(s) '$ctlhit' of its four-line control, want '1 2 ' — the gate is broken, not the tree" >&2; exit 1; }
  unsafe=$(cdscan .githooks/* scripts/*.sh || true)
  [ -z "$unsafe" ] || { echo "check.sh: CDPATH-unsafe cd — use \`CDPATH= cd -- \"\$(dirname -- \"\$0\")/..\"\` (see scripts/lib.sh):" >&2; echo "$unsafe" >&2; exit 1; }

  # ECHO GATE, source-shape (#227). macOS /bin/sh's echo acts on a backslash
  # escape in its argument (dash's too): `\n` forges a line and `\c` ends the
  # output, newline and all. check-env-check's GREEN line named a `\\cd` case,
  # so its report was cut there and the next check's `ok` was joined to it in
  # every hermetic tier log; the check passed, so nothing failed. Reads the QUOTED text
  # straight after echo in the done-checks: an unquoted `\n` loses its backslash
  # to the shell, and a value's own backslash is not visible to a grep. It also
  # reports two harmless shapes, none in the tree: an escape inside a `$(...)`
  # in that text, and a fixture's own text that spells such an echo; use printf,
  # or a variable, there too (Codex code pass). The control pins which lines come
  # back, as the CDPATH gate's does: both quotes, a trailing comment and a `\"`
  # before the escape are reported; a comment, printf, and an echo whose escape
  # stands in a LATER word are not. It is the scan's SECOND file, so a scan of
  # the first alone fails it. The verb arrives as an argument, so no line here
  # spells the shape.
  echoscan() { grep -nHE "echo +(\"([^\"]|\\\\\")*|'[^']*)\\\\[abcefnrtv0]" "$@" | grep -vE '^[^:]*:[0-9]+:[[:space:]]*#'; }
  echoctl=$(mktemp -t echo-control.XXXXXX)
  printf '%s "a \\\\cd"\n%s '"'"'a\\nb'"'"' # why\n  # %s "a\\n"\nprintf "%%s\\n" "a\\cd"\n%s "$v" | tr "\\n" " "\n%s "(\\"b\\", \\\\cd)"\n' echo echo echo echo echo > "$echoctl"
  ctlhit=$(echoscan /dev/null "$echoctl" | sed 's/^[^:]*:\([0-9][0-9]*\):.*$/\1/' | tr '\n' ' ' || true); rm -f "$echoctl"
  [ "$ctlhit" = "1 2 6 " ] || { echo "check.sh: the echo scan reported line(s) '$ctlhit' of its six-line control, want '1 2 6 ' — the gate is broken, not the tree" >&2; exit 1; }
  escaped=$(echoscan scripts/check.sh scripts/check-*.sh || true)
  [ -z "$escaped" ] || { printf '%s\n' "check.sh: an echo whose text holds a backslash escape, which macOS sh acts on — use printf '%s\\n' (#227):" "$escaped" >&2; exit 1; }

  # GIT-ENV GATE, source-shape (#49). Every package that may run git — it
  # imports os/exec and names "git" anywhere, in a test or in the code its tests
  # drive in-process — must call `testguard.ScrubGitEnv()` as a statement
  # INSIDE its TestMain, where it runs before any test. Keyed on the import
  # and the literal, not on a call spelling: an exec.CommandContext with any
  # context argument, a variable holding "git", or an aliased import all still
  # name both (Codex, #49). The unset at the top covers this script's path;
  # the scrub covers `go test` started from inside any other hook.
  # grep-shaped because the failure is invisible to the suite: a fixture
  # writing into the wrong repository passes. Two clauses, as above: the scan,
  # and a planted five-package control it must agree with, one arm per way to
  # be wrong: a: runs git, no scrub; b: a scrub only in a comment; c: a scrub
  # in TestMain (the one that passes); d: a scrub in an unused helper, not in
  # TestMain; e: exec.CommandContext with a non-`ctx` context and no scrub.
  gitenvscan() {
    for d in "$@"; do
      grep -qs '"os/exec"' "$d"/*.go || continue
      grep -qs '"git"' "$d"/*.go || continue
      ls "$d"/*_test.go >/dev/null 2>&1 || continue
      awk '/^func TestMain\(/{on=1} on{print} on && /^}/{on=0}' "$d"/*_test.go |
        grep -qE '^[[:space:]]*(testguard\.)?ScrubGitEnv\(\)' || echo "$d"
    done
  }
  gectl=$(mktemp -d -t gitenv-control.XXXXXX)
  for p in a b c d e; do mkdir -p "$gectl/$p"; done
  printf 'package a\nimport "os/exec"\nfunc f() { exec.Command("git", "init") }\n' > "$gectl/a/a_test.go"
  printf 'package b\nimport "os/exec"\nfunc f() { exec.Command("git", "init") }\n// testguard.ScrubGitEnv() is only mentioned here\n' > "$gectl/b/b_test.go"
  printf 'package c\nimport "os/exec"\nfunc f() { exec.Command("git", "init") }\nfunc TestMain(m *testing.M) {\n\ttestguard.ScrubGitEnv()\n}\n' > "$gectl/c/c_test.go"
  printf 'package d\nimport "os/exec"\nfunc f() { exec.Command("git", "init") }\nfunc unused() {\n\ttestguard.ScrubGitEnv()\n}\nfunc TestMain(m *testing.M) {\n}\n' > "$gectl/d/d_test.go"
  printf 'package e\nimport "os/exec"\nfunc f() { exec.CommandContext(context.Background(), "git", "init") }\n' > "$gectl/e/e_test.go"
  gehit=$(gitenvscan "$gectl/a" "$gectl/b" "$gectl/c" "$gectl/d" "$gectl/e" | sed "s#^$gectl/##" | tr '\n' ' ')
  rm -rf "$gectl"
  [ "$gehit" = "a b d e " ] || { echo "check.sh: the git-env scan reported '$gehit' of its control, want 'a b d e ' — the gate is broken, not the tree" >&2; exit 1; }
  leaky=$(gitenvscan $(find cmd internal -type d) || true)
  [ -z "$leaky" ] || { echo "check.sh: these packages may run git with no testguard.ScrubGitEnv() in their TestMain (#49):" >&2; echo "$leaky" >&2; exit 1; }
  # ONE LIST IN FOUR PLACES (#49). The fixed copy of git's local environment is
  # what runs when `git rev-parse --local-env-vars` cannot, so every copy must
  # be the whole list: the shell copies once held six names against Go's
  # fifteen (Codex). Each copy is compared with testguard's, and that one must
  # still hold at least the fifteen it was measured with.
  golist=$(sed -n '/^var gitLocalEnv/,/^}/p' internal/testguard/gitenv.go | grep -o '"GIT_[A-Z_]*"' | tr -d '"' | sort -u | tr '\n' ' ')
  [ "$(echo $golist | wc -w | tr -d ' ')" -ge 15 ] || { echo "check.sh: testguard's gitLocalEnv read as '$golist' — fewer than 15 names, the extraction or the list is broken" >&2; exit 1; }
  for f in .githooks/pre-push scripts/check.sh scripts/lib.sh; do
    shlist=$(sed -n '/^[[:space:]]*for _\{0,1\}v in \$(git rev-parse --local-env-vars/,/; do$/p' "$f" | grep -o 'GIT_[A-Z_]*' | sort -u | tr '\n' ' ')
    [ "$shlist" = "$golist" ] || { echo "check.sh: $f's fallback list of git's local env differs from testguard's:" >&2; echo "  $f: $shlist" >&2; echo "  gitenv.go: $golist" >&2; exit 1; }
  done

  # RACE-TIMEOUT GATE, source-shape (#176). Every `go test` run with the
  # race detector names a non-zero -timeout (the legs below say why and how
  # long). grep-shaped because nothing else sees the class: a race leg with
  # no -timeout passes every run until the day a loaded machine pushes one
  # package past go test's default 10 minutes. The scan reads COMMANDS, not
  # lines (Codex code pass): a `\` continuation is joined first, then the
  # line is cut at `;`, `|` and `&&`, so a timeout on the next command cannot
  # stand in for a missing one, nor a flag on the next physical line hide.
  # A whole-comment line is none, and a trailing comment is cut, so a
  # `# -timeout` there counts for nothing. It takes each `go test` with the
  # race detector ON in any spelling go accepts (-race, --race, -race=true;
  # not -race=false), and reports each with no -timeout or a zero one
  # (`-timeout 0` turns the wall off; a quoted value is the same value).
  # Three clauses: the scan; a planted control it must agree with, line by
  # line (respelled flags, a zero, a comment, a second command, a continued
  # line reported; timed lines, quoted or not, a commented-out line, a plain
  # one and race=false not); and the count of race commands this file
  # holds, pinned, so a leg respelled out of the scan's sight (a flag held in
  # a variable) fails instead of leaving it green. The flag reaches the
  # control through printf's %s, so no line here spells it. awk without
  # character classes: CI's awk is mawk.
  racescan() { # <file>...: file:line:command, the line where the command starts
    awk '
      FNR == 1 { buf = "" }
      { line = $0 }
      buf == "" && line ~ /^[ \t]*#/ { next }
      { sub(/[ \t]#.*$/, "", line) }
      line ~ /\\$/ { if (buf == "") at = FNR; buf = buf substr(line, 1, length(line) - 1) " "; next }
      { if (buf == "") at = FNR; cmd = buf line; buf = ""
        n = split(cmd, seg, "[;|]|&&")
        for (i = 1; i <= n; i++)
          if (seg[i] ~ /(^|[^A-Za-z0-9_])go +test([ \t]|$)/ && (" " seg[i] " ") ~ /[ \t]--?race(=(1|t|T|TRUE|true|True))?[ \t;)]/)
            print FILENAME ":" at ":" seg[i] }
    ' "$@"
  }
  untimed() { grep -vE "[[:space:]]--?timeout(=|[[:space:]]+)[\"']?[1-9]"; }
  rtctl=$(mktemp -t race-control.XXXXXX)
  printf 'go test -%s ./a -count=1\n  out=$(go test -count=1 -%s=true ./b 2>&1)\ngo test --%s -timeout 30m ./c\ngo test -%s -timeout=0 ./d\ngo test -%s ./e   # -timeout 30m\n  # go test -%s ./f\ngo test ./g -count=1\nGOFLAGS=-x go test -%s -timeout 25m ./h\ngo test -%s -timeout 0 ./i; go test -timeout 30m ./j\ngo test \\\n  -%s ./k\ngo test -%s -timeout "30m" ./l\ngo test -%s=false ./m\n' race race race race race race race race race race race > "$rtctl"
  # Every scan's own status is read before any filter: piped into `untimed
  # || true` or a count, an awk that fails (mawk on a directory operand: rc
  # 2, no lines; or one failing after its output) read as no finding, and
  # the gate green (Fable read of #176; Codex code pass).
  rtfail() { rm -f "$rtctl"; echo "check.sh: the race-timeout scan itself failed (awk exit $1) — the gate is broken, not the tree" >&2; exit 1; }
  rtc=$(racescan "$rtctl") || rtfail $?; rm -f "$rtctl"
  rtall=$(printf '%s\n' "$rtc" | sed 's/^[^:]*:\([0-9][0-9]*\):.*$/\1/' | tr '\n' ' ' || true)
  rtbare=$(printf '%s\n' "$rtc" | untimed | sed 's/^[^:]*:\([0-9][0-9]*\):.*$/\1/' | tr '\n' ' ' || true)
  [ "$rtall" = "1 2 3 4 5 8 9 10 12 " ] && [ "$rtbare" = "1 2 4 5 9 10 " ] || { echo "check.sh: the race-timeout scan read lines '$rtall' and reported '$rtbare' of its control, want '1 2 3 4 5 8 9 10 12 ' and '1 2 4 5 9 10 ' — the gate is broken, not the tree" >&2; exit 1; }
  rtscan=$(racescan .githooks/* scripts/*.sh) || rtfail $?
  rtbare=$(printf '%s\n' "$rtscan" | untimed || true)
  [ -z "$rtbare" ] || { echo "check.sh: a race-detector go test with no non-zero -timeout; name one, sized from measured runs (#176):" >&2; echo "$rtbare" >&2; exit 1; }
  rtscan=$(racescan scripts/check.sh) || rtfail $?
  rtn=$(printf '%s\n' "$rtscan" | grep -c . || true)
  [ "$rtn" = 2 ] || { echo "check.sh: the race-timeout scan finds $rtn race command(s) in check.sh, want 2 (hermetic, live): a leg respelled out of its sight, or a new one — re-point the pin in the same commit (#176)" >&2; exit 1; }

  # FLEET GATE, source-shape (D-191; docs/NON-GIT-PLAN.md 5.4): nothing a
  # `buddy gate` or `buddy commit-gate` process runs may name the fleet
  # resolver, so BUDDY_FLEET and a fleet ledger's rows can change no verdict.
  # The scan itself is a Go test on internal/cli's call graph
  # (TestGateNeverReachesTheFleetLedger, fleet_reach_test.go), not a grep: a
  # grep of call sites cannot see a two-hop path, and the verdict tests cannot
  # see an open whose result is thrown away. This gate keeps that test from
  # being quietly defeated. Two clauses, as above: the tests RAN and PASSED by
  # name (deleted, renamed or t.Skip'd, `go test ./...` would still print ok;
  # `-run` matching nothing prints "no tests to run" and exits 0, so each
  # verdict line is required), and its forbidden list and roots still name
  # every resolver, the fleet home, both gate verbs and init (a name dropped
  # from the list, or a root, passes the test by asking it less). The names
  # pinned are the scan, the verdict tests (TestGateVerdictsIgnoreTheFleet,
  # fleet_test.go: the gate's output under BUDDY_FLEET) and main's hold
  # (TestBuddyMainOnlyCallsRun, fleet_reach_test.go), all in internal/cli
  # (Fable cross-check, F4: only the scan was pinned, so deleting or skipping
  # the other two left this gate green).
  # D-193 adds the two that keep `buddy fleet gate`/`commit-gate` out:
  # TestFleetVerbSetIsBounded holds the set (neither is a member) and
  # TestFleetVerbActsInTheFleetOnly the refusal at dispatch (a cmdFleetVerb
  # that skipped its set check dies there, not in the set test: the
  # cross-check). cmdFleetVerb dispatches through its table parameter, which
  # the scan's verbs skip hides (the panel's gate lens).
  fleettests="TestGateNeverReachesTheFleetLedger TestGateVerdictsIgnoreTheFleet TestBuddyMainOnlyCallsRun TestFleetVerbSetIsBounded TestFleetVerbActsInTheFleetOnly"
  fleetrun=$(go test ./internal/cli -run "^($(echo $fleettests | tr ' ' '|'))\$" -count=1 -v 2>&1) || { echo "check.sh: the fleet gate's tests failed (D-191):" >&2; echo "$fleetrun" >&2; exit 1; }
  for t in $fleettests; do
    echo "$fleetrun" | grep -q "^--- PASS: $t " || { echo "check.sh: $t did not run and pass by name (deleted, renamed or skipped?) — re-point this gate in the same commit (D-191)" >&2; exit 1; }
  done
  fleetlist=$(grep '^var fleetForbidden = ' internal/cli/fleet_reach_test.go || true)
  for fn in openFleetLedger openSessionLedger mustFleetLedger fleetLedgerPath cmdInitFleet fleetHomeRel besideOf; do
    echo "$fleetlist" | grep -q "\"$fn\"" || { echo "check.sh: fleetForbidden no longer names $fn, so the gate's call-graph scan stopped asking about it (D-191; besideOf, the fleet opened beside a home ledger: D-193)" >&2; exit 1; }
  done
  # The roots are read inside forbiddenFrom and envFleetFrom, the scans' own
  # functions: the test names the same call again in a control, which a
  # whole-file grep would accept in its place (measured: a scan cut to two
  # roots passed that way). Comments are cut first, `//` to the end of the
  # line, so a comment that only mentions the call cannot stand in for it
  # (Codex code pass, finding C4: a `// g.reach(...)` line left above a
  # trimmed call passed). The test's planted controls, one per root, are the
  # semantic clause; these greps keep a root from leaving by an edit nobody
  # reads as one.
  awk '/^func forbiddenFrom\(/{on=1} on{print} on && /^}/{exit}' internal/cli/fleet_reach_test.go | sed 's|//.*||' | grep -q 'withoutHomeReads(g)\.reach("Run", pkgInit, "cmdGate", "cmdCommitGate")' || { echo "check.sh: the fleet gate's scan (forbiddenFrom) no longer walks from Run, init, cmdGate and cmdCommitGate (D-191)" >&2; exit 1; }
  # D-194: the one function a gate process may name the fleet home from (the
  # refusal of a repository ledger that is a fleet's file), and the clause
  # that holds what it reaches to opening nothing. A second name in the list,
  # or the clause dropped from forbiddenFrom, would let the gate locate and
  # open a fleet's file unseen.
  grep -qx 'var fleetHomeReaders = \[\]string{"repoLedgerFleetAlias"}' internal/cli/fleet_reach_test.go || { echo "check.sh: fleetHomeReaders is no longer exactly repoLedgerFleetAlias, the one gate-side reader of the fleet home (D-194)" >&2; exit 1; }
  awk '/^func forbiddenFrom\(/{on=1} on{print} on && /^}/{exit}' internal/cli/fleet_reach_test.go | sed 's|//.*||' | grep -q 'hits := fleetHomeOpens(g)' || { echo "check.sh: forbiddenFrom no longer holds the fleet-home reader to opening nothing (fleetHomeOpens, D-194)" >&2; exit 1; }
  # Its signature too (the panel's tests lens, finding 9c): the scan sees what
  # the reader reaches, not what it hands back, so a reader returning a path
  # its caller then opened would pass it. It takes the repository's ledger and
  # returns only an error.
  grep -qx 'func repoLedgerFleetAlias(ledger string, env Env) error {' internal/cli/fleetalias.go || { echo "check.sh: repoLedgerFleetAlias no longer returns only an error, so a fleet path could leave it unseen by the call-graph scan (D-194)" >&2; exit 1; }
  awk '/^func envFleetFrom\(/{on=1} on{print} on && /^}/{exit}' internal/cli/fleet_reach_test.go | sed 's|//.*||' | grep -q 'g\.reach(pkgInit, "cmdGate", "cmdCommitGate")\[fleetEnvNode\]' || { echo "check.sh: the fleet gate's BUDDY_FLEET scan (envFleetFrom) no longer walks from init, cmdGate and cmdCommitGate to EnvFleet (D-191)" >&2; exit 1; }

  go vet ./...
  # D-241: the memory slot's readers are chosen by build constraint
  # (memread_darwin.go, memread_linux.go, memread_other.go), so the tier on
  # one platform compiles only that platform's file: before this, nothing
  # compiled the Linux wrapper before CI did, and nothing ever compiled the
  # refusal (panel lens c, finding 4). With it a darwin run compiles all three
  # and CI's ubuntu run the Linux wrapper and the refusal (the operator's
  # choice, linux and freebsd, 2026-11-20). The packages
  # are the ones the readers live in and the binary that links them, not ./...:
  # what differs by GOOS here is the reader's selection, and vetting every
  # package twice more buys this leg nothing.
  GOOS=linux go vet ./internal/cli ./cmd/buddy
  GOOS=freebsd go vet ./internal/cli ./cmd/buddy
  # THE RACE LEGS NAME THEIR -timeout (#176). go test's default is 10 minutes
  # per package binary, and the race leg's slowest package is near it.
  # Measured: CI's last five green runs (ubuntu, 2026-11-20 to 2026-12-01)
  # took 425, 475, 517, 517 and 570 s for -race ./internal/cli, 187 to 216 s
  # for ./internal/store; on the operator's machine under load (issue172's
  # lane, #176) one run died at the 10-minute default, one took 810 s
  # and the one that passed 656 s under -timeout 25m. D-239 gives the memory
  # slot no CPU dimension, so nothing keeps that load away. 30m is 2.2 times
  # the slowest run measured. testguard's watchdog (D-053) is unchanged: its
  # wall is twice -test.timeout, so 60 minutes here. The plain leg names it
  # too: it kept the default while ./internal/cli took 136 to 149 s on those
  # CI runs, but on the operator's machine it took 399 s in a tier alone
  # (2026-12-17) and 401 to 542 s beside other lanes (2026-12-22), and three
  # lanes' plain runs that day died at 10 minutes with no test failing. The
  # scan above still holds race legs only: a plain leg that loses its flag
  # goes red only on a run past 10 minutes. The live leg's one
  # package, ./internal/buddylist, took 12 to 15 s under -race on those runs
  # (without the live tag); it names the same 30m so there is one number to read.
  go test -timeout 30m ./... -count=1
  go test -race -timeout 30m ./... -count=1

  # The rest of the per-feature done-checks (done_check, above the docs
  # checks at the top of this tier).
  done_check commit-gate
  done_check own-claim
  done_check pre-push
  done_check local-hooks
  done_check fence
  done_check codex-review
  done_check wait
  done_check skill
  done_check install
  done_check gate-line
  done_check setup-clone
  done_check startup-report
  done_check wake-report
  done_check fleet-report
  done_check model-report
  done_check receipt-check
  done_check subagent-report
  done_check libc-pin
  done_check cost-report
  done_check env-check
  done_check leftover-report
  done_check overhead-report
  done_check launch-batch
  done_check lean-lane
  done_check lane-effort
  done_check land-by-push
  done_check uninstall
  done_check get-ergo
  done_check testguard
  done_check check

  # WIRING GATE (D-116). A check cannot grep for its own invocation once it is
  # not invoked (the prose-budget plan's first Codex pass), so the assertion
  # lives here, where every hermetic run reaches it. Two parts: an ANCHORED
  # list, so deleting a check's file together with its line still fails
  # (discovery alone finds only the files that remain: the second pass); and
  # DISCOVERY over scripts/check-*.sh, so a new check nobody wired fails too.
  # Editing the anchor is a diff line in this file, which is the visibility
  # wanted; it is not tamper-proofing. Two clauses, as above: the comparison,
  # and a planted control it must agree with (b ran; a required check that
  # did not run and a discovered one that did not run are both reported, and
  # the one that ran is not).
  required="commit-gate own-claim pre-push local-hooks fence charter codex-review index wait skill install gate-line setup-clone startup-report wake-report fleet-report model-report receipt-check subagent-report libc-pin prose-budget cost-report env-check leftover-report overhead-report launch-batch lean-lane lane-effort land-by-push uninstall get-ergo testguard check"
  wiring() { # <ran> <required> <discovered> — every name in the last two not in the first
    for n in $2 $3; do
      case "$1" in *" $n "*) ;; *) echo "$n" ;; esac
    done | sort -u | tr '\n' ' '
  }
  [ "$(wiring " b " "a b" "b c")" = "a c " ] || { echo "check.sh: the wiring gate reported '$(wiring " b " "a b" "b c")' of its control, want 'a c ' — the gate is broken, not the tree" >&2; exit 1; }
  found=$(for s in scripts/check-*.sh; do [ -f "$s" ] || continue; s=${s#scripts/check-}; echo "${s%.sh}"; done)
  unwired=$(wiring "$ran" "$required" "$found")
  [ -z "$unwired" ] || { echo "check.sh: done-check(s) that did not run in this tier: ${unwired}— each scripts/check-<name>.sh runs here as \`done_check <name>\` and is named in \`required\` (a required check whose file is gone fails too)" >&2; exit 1; }

  # QUALIFICATION SCRIPTS (review F-32). Before this, none of the .py/.mjs
  # files under scripts/ ran automatically and this file syntax-checked only
  # *.sh, so a qualification checker could stop parsing and every gate here
  # stayed green. The rule above ("a done-check not invoked here is a feature
  # nothing gates") is stated for check-*.sh; its point covers check-*.py.
  #
  # DEPENDENCY POLICY. python3 is REQUIRED by this tier: on macOS the git this
  # tier already needs is the Command Line Tools' git, and the same install
  # ships python3, so this adds no prerequisite there. node is NOT required: it
  # only syntax-checks the one .mjs helper, so its absence is reported loudly
  # (here and on the summary line) as NOT RUN, never as passed. Nothing below
  # launches a native claude/codex, needs the Agent SDK or a receipt under
  # /private/tmp: those self-tests (check-claude-*.py and friends against a
  # retained native receipt) stay manual until they carry synthetic evidence
  # (F-33). -I ignores PYTHON* and user site-packages, which would otherwise
  # let the caller's environment decide what a checker imports; -B keeps
  # __pycache__ out of the tree for a script that forgets dont_write_bytecode.
  command -v python3 >/dev/null 2>&1 || { echo "check.sh: python3 not found — the hermetic tier runs the qualification scripts' self-tests and syntax sweep" >&2; exit 1; }
  # The sweep COMPILES (in memory, no .pyc), not merely ast.parse: compile also
  # refuses what the parser accepts — `return` outside a function, a misplaced
  # `nonlocal`. Two clauses, as above: the sweep, and a planted three-file
  # control it must agree with: a parse error and a compile-only error MUST be
  # reported, a clean file must NOT be. A sweep respelled into ast.parse misses
  # the second; one that never opens its arguments misses both.
  #
  # Compile-time warnings are ERRORS here. An invalid escape (`"\$"` in a
  # plain string) is a SyntaxWarning on 3.12+, printed on stderr at every
  # compile, and a silent DeprecationWarning on this machine's 3.9: CI went
  # red on 615766c, every case of issue-author-gate.py's self-test failing on
  # the warning line, while every local tier passed. Made errors, either one
  # raises SyntaxError from compile, so the control's d_escape.py must be
  # reported and e_raw.py, its raw spelling, must not. Each filter is the one
  # its Python needs (measured: 3.9 DeprecationWarning, 3.14 SyntaxWarning),
  # so the control holds one clause here and the other on CI's 3.12+.
  pysweep() {
    python3 -I -B -c '
import sys, warnings
warnings.simplefilter("error", DeprecationWarning)
warnings.simplefilter("error", SyntaxWarning)
bad = []
for path in sys.argv[1:]:
    try:
        with open(path, "rb") as f:
            compile(f.read(), path, "exec", dont_inherit=True)
    except (SyntaxError, ValueError) as e:
        bad.append(path)
        print("check.sh: %s does not compile: %s" % (path, e), file=sys.stderr)
print(" ".join(p.rsplit("/", 1)[-1] for p in bad))
' "$@"
  }
  pyctl=$(mktemp -d -t pysweep-control.XXXXXX)
  printf 'def f(:\n    pass\n' > "$pyctl/a_parse.py"
  printf 'x = 1\nreturn x\n' > "$pyctl/b_compile.py"
  printf 'def f():\n    return 1\n' > "$pyctl/c_clean.py"
  printf 'def f():\n    """a \\` b"""\n    return "\\\\$"\n' > "$pyctl/d_escape.py"
  printf 'def f():\n    r"""a \\` b"""\n    return "\\\\$"\n' > "$pyctl/e_raw.py"
  pyhit=$(pysweep "$pyctl/a_parse.py" "$pyctl/b_compile.py" "$pyctl/c_clean.py" "$pyctl/d_escape.py" "$pyctl/e_raw.py" 2>/dev/null || true)
  rm -rf "$pyctl"
  [ "$pyhit" = "a_parse.py b_compile.py d_escape.py" ] || { echo "check.sh: the python sweep reported '$pyhit' of its control, want 'a_parse.py b_compile.py d_escape.py' — the gate is broken, not the tree" >&2; exit 1; }
  # skills/*/*.py too (D-177): the model router's script ships to every
  # install, and this sweep was the only compile check a .py file got.
  pybad=$(pysweep scripts/*.py scripts/hooks/*.py skills/*/*.py)
  [ -z "$pybad" ] || { echo "check.sh: scripts that do not compile: $pybad" >&2; exit 1; }
  # NO `assert` STATEMENT IN scripts/*.py (F-39). `python -O` strips them, and
  # these were qualification GATES: measured, under -O qualify-codex trusted
  # hooks it never saw untrusted and qualify-adapters exited 0 over a failed
  # result. Use an explicit check (qualify-codex.require). AST-shaped, not
  # grep-shaped, because fixture programs embedded in string literals assert
  # on purpose (a child python runs them, without -O) and a test's
  # self.assertEqual is a call. The control: a bare assert and a nested one
  # MUST be reported; an assert inside a string and an assertEqual must NOT.
  pyasserts() {
    python3 -I -B -c '
import ast, sys
hits = []
for path in sys.argv[1:]:
    with open(path, "rb") as f:
        tree = ast.parse(f.read(), path)
    hits += ["%s:%d" % (path.rsplit("/", 1)[-1], n.lineno) for n in ast.walk(tree) if isinstance(n, ast.Assert)]
print(" ".join(sorted(hits)))
' "$@"
  }
  pyctl=$(mktemp -d -t pyassert-control.XXXXXX)
  printf 'x = 1\nassert x\n' > "$pyctl/a_bare.py"
  printf 'SRC = "assert False"\nclass T:\n    def t(self):\n        self.assertEqual(1, 1)\n' > "$pyctl/b_text.py"
  printf 'def f(y):\n    if y:\n        assert y, "m"\n' > "$pyctl/c_nested.py"
  pyhit=$(pyasserts "$pyctl/a_bare.py" "$pyctl/b_text.py" "$pyctl/c_nested.py" 2>/dev/null || true)
  rm -rf "$pyctl"
  [ "$pyhit" = "a_bare.py:2 c_nested.py:3" ] || { echo "check.sh: the assert scan reported '$pyhit' of its control, want 'a_bare.py:2 c_nested.py:3' — the gate is broken, not the tree" >&2; exit 1; }
  pyhit=$(pyasserts scripts/*.py scripts/hooks/*.py skills/*/*.py)
  [ -z "$pyhit" ] || { echo "check.sh: assert statements in scripts/ vanish under python -O; use an explicit check: $pyhit" >&2; exit 1; }
  # The self-tests that need nothing but python3: a fake child behind every
  # native proxy (plus TERM/HUP cleanup and owned-identity kills), the
  # loopback provider against itself, and the checkers against SYNTHETIC
  # evidence they build in a temp dir: real git worktrees, SQLite snapshots,
  # wire logs and journals, no harness (check-mixed-fleet.Synthetic). Synthetic
  # evidence tests a checker; it qualifies no native harness. The four SUITE
  # checkers also run their splice tests here, so the run binding (F-13) is
  # exercised by the tree and not only by an ephemeral receipt (audit A-06).
  python3 -I -B scripts/test_native_proxy.py
  python3 -I -B scripts/mixed_fleet_provider.py --self-test
  python3 -I -B scripts/check-mixed-fleet.py --self-test
  python3 -I -B scripts/check-claude-resume.py --self-test
  python3 -I -B scripts/check-claude-interrupted.py --self-test
  python3 -I -B scripts/check-claude-interrupted-compaction.py --self-test
  python3 -I -B scripts/check-interrupted-compaction.py --self-test
  python3 -I -B scripts/check-claude-history.py --self-test
  python3 -I -B scripts/check-claude-compaction.py --self-test
  python3 -I -B scripts/check-compaction.py --self-test
  python3 -I -B scripts/check-claude-delivery.py --self-test
  python3 -I -B scripts/check-interrupted.py --self-test
  python3 -I -B scripts/check-recovery.py --self-test
  python3 -I -B scripts/check-uncertain.py --self-test
  # The model router (D-177): its refusals, each with its positive control, a
  # canary in every text and enum-shaped field of fixture transcripts that must
  # reach no output, the work-tree and torn-table refusals. Fixtures only: it
  # never reads this machine's history.
  python3 -I -B skills/model-router/router.py --self-test
  # The start-tier checkers (consensus "Harness version tracking", Codex P1):
  # the four suites a new harness version's admission record rests on, plus
  # the jobs suite under the D-077 narrow contract. Each refuses, on synthetic
  # evidence, a denied edit that happened, a missing allowed control, a
  # receipt or file spliced from a second run, and passed:true over a failing
  # case; the Mod checker also an altered inventory. The Claude gate and Codex
  # checkers also re-derive claim renewal (F-26, D-078) from the run's ledger
  # images and journal, the Codex one in its --adapter mode: a renewal of the
  # denied or control claim, a renewal that did not move, one journalled after
  # idle, and a dropped move destination are each refused.
  python3 -I -B scripts/check-claude-gate.py --self-test
  python3 -I -B scripts/check-claude-mods.py --self-test
  python3 -I -B scripts/check-claude-own-claim.py --self-test
  python3 -I -B scripts/check-codex-gate.py --self-test
  # The Codex hook-wiring probe (#180) against its fake codex only; it
  # launches nothing real (the --launch run is the operator's).
  python3 -I -B scripts/probe-codex-hooks.py --self-test
  python3 -I -B scripts/check-adapters.py --self-test
  python3 -I -B scripts/check-claude-jobs.py --self-test
  # Admission (D-081): which versions the committed records admit and what a
  # candidate run bound (admission_lib, read by every runner and checker
  # above), and the release runner's record-writing and refusal logic against
  # FAKE suites: a tier withheld for a failing checker, a run bound to other
  # bytes or not bound at all, no record without start or on a dirty tree, a
  # retained package never overwritten, a torn copy or moving source refused.
  # Neither launches a harness.
  python3 -I -B scripts/admission_lib.py --self-test >/dev/null
  python3 -I -B scripts/qualify-release.py --self-test >/dev/null
  # The Agent-model hook (D-117), run as the harness runs it, one child per
  # payload: each refusal beside its positive control (the same call naming a
  # model), the exempt types, other tools, and stdin it cannot read (allowed:
  # it fails open). The operator wires it by hand; nothing installs it.
  python3 -I -B scripts/hooks/agent-model-gate.py --self-test >/dev/null
  # The issue-author hook and its reader (D-215): the hook as the harness runs
  # it, each refused read beside its control (a write, a quoted mention) and a
  # parse failure naming gh refused; the reader against a fake gh first on
  # PATH: a stranger's comment a count beside an all-operator thread, a
  # stranger's issue refused beside the operator's, a gh failure refused. The
  # operator copies and wires both by hand; nothing installs them.
  python3 -I -B scripts/hooks/issue-author-gate.py --self-test >/dev/null
  python3 -I -B scripts/issue-read.py --self-test >/dev/null
  # node --check, with a planted control so a check that accepts everything
  # cannot pass for one that checked.
  mjs_skipped=
  if command -v node >/dev/null 2>&1; then
    jsctl=$(mktemp -d -t mjs-control.XXXXXX)
    printf 'export const = ;\n' > "$jsctl/bad.mjs"
    if node --check "$jsctl/bad.mjs" >/dev/null 2>&1; then
      rm -rf "$jsctl"; echo "check.sh: node --check accepted its broken control — the gate is broken, not the tree" >&2; exit 1
    fi
    rm -rf "$jsctl"
    for s in scripts/*.mjs; do
      [ -f "$s" ] || continue
      node --check "$s" || { echo "check.sh: $s has a syntax error" >&2; exit 1; }
    done
  else
    mjs_skipped="; node --check of scripts/*.mjs NOT RUN (no node on PATH)"
    echo "check.sh: NODE CHECK NOT RUN — no node on PATH, so scripts/*.mjs were not syntax-checked" >&2
  fi
fi

if [ "$run_live" = 1 ]; then
  go vet -tags oscarlive ./internal/buddylist
  if [ -x .cache/oscar-server ]; then
    go test -tags oscarlive ./internal/buddylist -count=1
    go test -race -timeout 30m -tags oscarlive ./internal/buddylist -count=1
  else
    echo "check.sh: LIVE LEG NOT RUN — no .cache/oscar-server; run scripts/get-oscar.sh first" >&2
    notrun=1; exit 2
  fi
fi

case "$TIER" in
  hermetic) echo "check.sh: HERMETIC GREEN (vet + tests + race + done-checks + script self-tests; live leg NOT run${mjs_skipped:-})" ;;
  live)     echo "check.sh: LIVE GREEN" ;;
  all)      echo "check.sh: ALL GREEN (hermetic + race + script self-tests + live${mjs_skipped:-})" ;;
esac
