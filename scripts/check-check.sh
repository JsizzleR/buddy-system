#!/bin/sh
# check-check.sh — done-check for check.sh's own EXIT STATUS (#118), and for
# the order and race-leg timeouts of its hermetic tier (#176, case 5 below).
#
# WHY. check.sh reserves exit 2 for "not run": the live leg had no server
# binary, or the tier name was unknown, so nothing was judged (CLAUDE.md,
# "check.sh exit 2 means the live leg did not run"). Every other leg ran
# under `set -e` and passed its own status straight through, and gofmt exits
# 2 on a file it cannot parse: `fmt=$(gofmt -l cmd internal)` carried that 2
# out of check.sh before any summary line, so a broken tree read as a tier
# whose hermetic half passed (#118, reproduced here on 6fb58ac: rc=2). The
# same held for any other leg that exits 2 (a self-test whose argparse
# refuses a renamed flag; a `go vet` that cannot load a package).
#
# HOW IT JUDGES. A copy of check.sh in a fixture tree that holds only what
# the leg under test reaches: `cmd/` and `internal/` for gofmt, and a `go` on
# PATH that exits with the status the case names, so the live tier reaches its
# not-run branch without the toolchain doing anything. Exact exit status per
# case, and the summary line's absence.
#
# CONTROLS. The deliberate exit 2s still exit 2 (an unknown tier; a live leg
# with no .cache/oscar-server): a fix that folded EVERY 2 into 1 would erase
# "not run" and fail them. An unformatted but parseable file still fails as
# "gofmt needed", proving the fixture reaches the gofmt leg at all. And a leg
# other than gofmt (the live leg's `go vet`, shimmed to exit 2) must fail as
# 1 too: a fix spelled on the gofmt line alone passes the first case and
# fails this one.
#
# Every shell check.sh may be run by: /bin/sh, and dash and bash when present
# (Linux CI's /bin/sh is dash; macOS's is bash).
set -u
. "$(dirname -- "$0")/lib.sh"
ROOT=$(repo_root "$0")
CDPATH= cd -- "$ROOT"

fail() { echo "check-check: FAIL — $*" >&2; exit 1; }
command -v gofmt >/dev/null 2>&1 || fail "gofmt not found"

WORK=$(mktemp -d) || fail "mktemp failed"
trap 'rm -rf "$WORK"' EXIT INT TERM

# fixture <name>: a tree with check.sh and empty cmd/ and internal/; prints its root.
fixture() {
	f="$WORK/$1"
	mkdir -p "$f/scripts" "$f/cmd" "$f/internal" "$f/shim" || fail "mkdir $f"
	cp scripts/check.sh "$f/scripts/check.sh" || fail "cp check.sh"
	# The docs checks run before gofmt (#176): passing stubs here, so these
	# cases reach the leg they judge; case 5 runs the real ones.
	for c in prose-budget index charter; do
		printf 'exit 0\n' > "$f/scripts/check-$c.sh" || fail "stub check-$c.sh"
	done
	# A go that exits $GO_RC and does nothing else; the cases that reach it name it.
	printf '#!/bin/sh\nexit "${GO_RC:-0}"\n' > "$f/shim/go" && chmod +x "$f/shim/go" || fail "shim go"
	echo "$f"
}

# expect <shell> <want rc> <label> <fixture> <tier> [GO_RC]: run, compare, and
# require no GREEN line on any non-zero.
expect() {
	sh_=$1 want=$2 label=$3 f=$4 tier=$5 gorc=${6:-0}
	out=$(cd "$f" && GO_RC=$gorc PATH="$f/shim:$PATH" "$sh_" scripts/check.sh "$tier" 2>&1)
	rc=$?
	[ "$rc" = "$want" ] || fail "$sh_: $label: rc=$rc, want $want:
$out"
	case "$out" in *GREEN*) fail "$sh_: $label: printed a GREEN line on rc=$rc:
$out" ;; esac
	printf '%s\n' "$out"
}

shells=/bin/sh
for s in dash bash; do
	p=$(command -v "$s" 2>/dev/null) && [ "$p" != /bin/sh ] && shells="$shells $p"
done

PARSE=$(fixture parse)
printf 'package x\nfunc f( {\n' > "$PARSE/internal/bad.go"
UNFMT=$(fixture unfmt)
printf 'package x\nfunc  f() {}\n' > "$UNFMT/internal/ugly.go"
LIVE=$(fixture live)

for sh_ in $shells; do
	# 1. The defect: gofmt cannot parse a file -> FAIL (1), not "not run" (2).
	out=$(expect "$sh_" 1 "gofmt parse error" "$PARSE" hermetic) || exit 1
	echo "$out" | grep -q "expected ')'" || fail "$sh_: gofmt's own error did not reach the output: $out"
	echo "$out" | grep -q 'exit 2 is reserved' || fail "$sh_: the parse-error FAIL does not say why it is not exit 2: $out"
	# 2. Control: the fixture reaches the gofmt leg (a parseable, unformatted file).
	out=$(expect "$sh_" 1 "gofmt needed" "$UNFMT" hermetic) || exit 1
	echo "$out" | grep -q '^gofmt needed: internal/ugly.go' || fail "$sh_: the unformatted control did not reach the gofmt leg: $out"
	# 3. Control: the deliberate "not run" exits keep their 2.
	out=$(expect "$sh_" 2 "unknown tier" "$LIVE" nosuchtier) || exit 1
	echo "$out" | grep -q "unknown tier 'nosuchtier'" || fail "$sh_: unknown-tier refusal changed: $out"
	out=$(expect "$sh_" 2 "live leg not run" "$LIVE" live 0) || exit 1
	echo "$out" | grep -q 'LIVE LEG NOT RUN' || fail "$sh_: the not-run line is missing: $out"
	# 4. A leg other than gofmt that exits 2 (the live leg's go vet) is a FAIL too.
	out=$(expect "$sh_" 1 "go vet exits 2" "$LIVE" live 2) || exit 1
	case "$out" in *'LIVE LEG NOT RUN'*) fail "$sh_: go vet's 2 went on to the not-run branch: $out" ;; esac
done

# 5. THE DOCS CHECKS FAIL FAST, AND THE RACE LEGS KEEP THEIR -timeout (#176).
# These need the whole tree, not an empty one: what is judged is that the run
# STOPS before the first `go test`, and the control must show the same tree
# reaching it, so every gate ahead of that line has to pass on its own. The
# tree is the files git lists (tracked and untracked, ignored ones left out:
# what check-prose-budget measures), in a fresh repository, and a `go` and a
# `gofmt` that append their name and argv to a log and exit 0, so a red must
# stop before gofmt too (Codex code pass: with only `go` logged, gofmt moved
# ahead of the docs checks passed). The first `go` check.sh runs is the fleet
# gate's `go test`: with nothing on its stdout, that gate fails, so the
# control's status is 1 and is not what it is judged by: the log is. Each red is planted in exactly one check's input, a change none of the
# others reads, so moving one check back behind the tests reaches the log;
# each one is undone before the next, and the control runs last on the tree
# they leave. One shell, the one CI runs as sh: the order of
# legs is not shell-specific, and each run reads the whole tree.
FULL="$WORK/full"
mkdir -p "$FULL/shim" || fail "mkdir $FULL"
git -c core.quotePath=false ls-files -z -co --exclude-standard | tar --null -T - -cf - | tar -xf - -C "$FULL" || fail "copy the tree"
git -C "$FULL" init -q || fail "git init $FULL"
for t in go gofmt; do
	printf '#!/bin/sh\nprintf "%%s %%s\\n" %s "$*" >> "$GO_LOG"\nexit 0\n' "$t" > "$FULL/shim/$t" && chmod +x "$FULL/shim/$t" || fail "shim $t"
done
GO_LOG="$WORK/go.log"
# reach <label> <want message> [none|nogo]: run the hermetic tier; with
# `none` (a docs red), no `gofmt` or `go` may have run, with `nogo` (a race
# gate red, a source-shape gate after gofmt) no `go`, and the message must be
# in the output; else gofmt ran, the first `go` is a `go test`, and the
# message is NOT in the output.
reach() {
	: > "$GO_LOG"
	out=$(cd "$FULL" && GO_LOG=$GO_LOG PATH="$FULL/shim:$PATH" sh scripts/check.sh hermetic 2>&1)
	rc=$?
	first=$(head -n 1 "$GO_LOG")
	firstgo=$(grep '^go ' "$GO_LOG" | head -n 1)
	case "$out" in *'check.sh: HERMETIC GREEN'*) fail "$1: printed the tier's GREEN line: $out" ;; esac
	if [ -n "${3:-}" ]; then
		[ "$rc" = 1 ] || fail "$1: rc=$rc, want 1: $out"
		[ "$3" = nogo ] && first=$firstgo
		[ -z "$first" ] || fail "$1: check.sh ran \`$first\` before stopping (#176): $out"
		case "$out" in *"$2"*) ;; *) fail "$1: the output does not name '$2': $out" ;; esac
	else
		grep -q '^gofmt ' "$GO_LOG" || fail "$1: gofmt never ran: $out"
		case "$firstgo" in 'go test '*) ;; *) fail "$1: the first go call was '$firstgo', want a go test: $out" ;; esac
		case "$out" in *"$2"*) fail "$1: the control printed '$2': $out" ;; esac
	fi
}
# plant <file> <sed expression>: edit one file of the tree, keeping a copy; unplant restores it.
plant() { cp "$FULL/$1" "$WORK/planted" && sed "$2" "$WORK/planted" > "$FULL/$1" && ! cmp -s "$WORK/planted" "$FULL/$1" || fail "plant $1 did not change it"; planted=$1; }
unplant() { cp "$WORK/planted" "$FULL/$planted" || fail "unplant $planted"; }
# Each docs check's red: a ceiling under CLAUDE.md's size (only the budget
# reads the table); D-017 swapped for D-999 on CLAUDE.md's Columns line, same
# bytes (only the index reads that section against the record); D-017 swapped
# for D-916 in the charter (only check-charter reads the charter against the
# record; its own planted control is D-999, so the swap there names another).
plant docs/prose-budget.tsv 's/^CLAUDE\.md	[0-9]*	/CLAUDE.md	4096	/'
reach "prose-budget red" "check-prose-budget: FAIL" none; unplant
plant CLAUDE.md 's/^- \*\*Columns\*\* (D-017)\./- **Columns** (D-999)./'
reach "index red" "check-index: FAIL" none; unplant
plant docs/review-charter.md 's/D-017/D-916/g'
reach "charter red" "check-charter: decisions with no GIVEN" none; unplant
# The race-timeout gate's two clauses, each red planted in the tree's own
# check.sh: a new race leg with no -timeout (the scan), and the hermetic leg's
# flag moved into a variable, out of the scan's sight (the pin). The flag
# arrives through printf's %s so this file spells no race line for the scan.
rl=$(printf -- '-%s' race)
plant scripts/check.sh "s|^  go test $rl -timeout 30m ./\\.\\.\\. -count=1\$|&\\
  go test $rl ./internal/store -count=1|"
reach "race leg with no -timeout" "a race-detector go test with no non-zero -timeout" nogo; unplant
plant scripts/check.sh "s|^  go test $rl -timeout 30m ./\\.\\.\\. -count=1\$|  rf=$rl; go test \$rf ./... -count=1|"
reach "race leg out of the scan's sight" "the race-timeout scan finds 1 race command(s)" nogo; unplant
# The control: the same tree, every plant undone, reaches the first go test.
reach "control" "FAIL" ""
cmp -s scripts/check.sh "$FULL/scripts/check.sh" || fail "the control's check.sh is not this tree's"

echo "check-check: ok ($(echo $shells | wc -w | tr -d ' ') shell(s): a stray exit 2 fails as 1; unknown tier and live-not-run keep 2; a docs red, a race leg with no -timeout and one out of the scan's sight each stop the tier before any go (a docs red before gofmt too), beside a control that reaches go test)"
