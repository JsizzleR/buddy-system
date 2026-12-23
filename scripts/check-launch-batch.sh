#!/bin/sh
# check-launch-batch.sh — done-check for the fleet skill's lane-launch recipe
# (skills/buddy-fleet/launch-batch.md, D-276): a batch of lanes costs its
# coordinator ONE wake (#218).
#
#   sh scripts/check-launch-batch.sh                    # the tree's skill, every case
#   sh scripts/check-launch-batch.sh --skill-dir DIR    # one batch of three on DIR's skill
#
# WHY IT EXISTS (#218). Every coordinator wake re-reads its whole context
# (150k-280k tokens on 2026-12-17), and the launch recipe cost about three
# per lane (#217) with every tier green: our checks held what the gate
# refuses and what the skills name, and nothing counted what a recipe
# delivers to the coordinator. This runs the recipe and counts.
#
# HOW. HERMETIC: sh, python3 and the repo; nothing native is launched. The
# recipe's script is the first indented block of launch-batch.md, its
# placeholders filled, run as the coordinator runs it (one background job)
# with FAKE herdr, buddy, uuidgen and sleep first on PATH. A fake lane is
# what `herdr agent start` does here: by its scenario it registers (a hello
# `buddy who` then finds), sends a start report if its brief does not say it
# sends none, and claims. What would reach the coordinator is counted as an
# EVENT, each one a turn at worst:
#   - the notice of each background job the recipe runs (the script: one);
#   - each message a lane queues for it (`buddy msg`), each a wake where
#     the lane delivers the address msg prints;
#   - each wait the recipe declares in the coordinator's session: it
#     replaces the coordinator's running mail wait, whose block exits 4.
# More than one event per batch FAILS.
#
# WHICH RECIPE. Read off the skill under test, so an older tree is judged by
# its own text: the "Admit lanes" bullet's gate (the next lane starts once
# the previous one "holds its claim", or after its "first report"), whether
# the brief clause says a lane "sends no start report", and whether
# launch-batch.md exists. Without the file the recipe is SKILL.md's per-lane
# one (a foreground start, no notice); a report gate then rests the
# coordinator on a mail wait per lane, one background job each, which the
# prose cannot run and this driver plays. Neither gate phrase found: FAIL,
# so a reworded recipe re-points this check in the same commit.
#
# CASES, each with the control that proves its assertion could fire:
#   - three lanes that claim: 1 event, 3 starts, 3 admits, a `buddy who` row
#     for each last; agent_pane_busy once: retried once, still 1 event;
#   - every start carries lean-lane.py's arguments (D-296), and where that is
#     not installed the lanes start as before;
#   - a lane that never claims (the last one too), a lane that never registers, a refused
#     admit: the script STOPS there, starts nothing after, still 1 event;
#   - CONTROLS that must fail the bar: lanes whose brief asks for a start
#     report (4 events: the counter counts mail), the script with a mail
#     wait declared in it (2: it counts a replaced wait), and the pre-#217
#     rule (6), its "Admit lanes" bullet and brief clause as of 1b3d84e,
#     embedded below because CI clones without history.
set -eu
. "$(dirname -- "$0")/lib.sh"
ROOT=$(repo_root "$0")
CDPATH= cd -- "$ROOT"
LC_ALL=C; export LC_ALL

fail() { echo "check-launch-batch: FAIL — $*" >&2; exit 1; }

SKILLDIR=skills/buddy-fleet
ONE=
case "${1-}" in
	--skill-dir) [ $# -eq 2 ] || { echo "usage: check-launch-batch.sh [--skill-dir DIR]" >&2; echo "refused: --skill-dir takes one directory" >&2; exit 2; }
		SKILLDIR=$2; ONE=1 ;;
	-h|--help) echo "usage: check-launch-batch.sh [--skill-dir DIR]"; exit 0 ;;
	"") [ $# -eq 0 ] || { echo "refused: an argument this check does not take" >&2; exit 2; } ;;
	*) echo "usage: check-launch-batch.sh [--skill-dir DIR]" >&2; echo "refused: an argument this check does not take" >&2; exit 2 ;;
esac
[ -f "$SKILLDIR/SKILL.md" ] || fail "no SKILL.md in $SKILLDIR"

WORK=$(mktemp -d) || fail "mktemp failed"
trap 'rm -rf "$WORK"' EXIT INT TERM
WORK=$(CDPATH= cd -- "$WORK" && pwd -P)
BIN=$WORK/bin
mkdir "$BIN"

# ---------------------------------------------------------------- the fakes
# State lives in $ST (set per run): reg.<id> holds a registered lane's label,
# claim.<id> its claim, behav.<label> its scenario, events one line each.
cat >"$BIN/buddy" <<'EOF'
#!/bin/sh
case "$1" in
who)
	id=$2
	[ -f "$ST/reg.$id" ] || { echo "buddy who: no session or claim \"$id\"" >&2; exit 1; }
	echo "- $(cat "$ST/reg.$id")  ($id)  live  started 1s  pid 4242  pane w1:p"
	if [ -f "$ST/claim.$id" ]; then echo "CLAIMS HELD  1"; else echo "NONE         claims"; fi
	exit 0 ;;
mem)
	[ "$2" = admit ] || exit 2
	echo admit >>"$ST/admits"
	[ ! -f "$ST/refuse-admit" ] || { echo "MEMORY GATE: refused (fake)"; exit 3; }
	exit 0 ;;
msg)
	[ -n "${FAKE_LANE-}" ] && echo "mail from $FAKE_LANE" >>"$ST/events"
	exit 0 ;;
wait)
	case "${2-}" in check|ls) exit 0 ;; esac
	# A declaration in the coordinator's session replaces its running mail
	# wait (store/wait.go mints one per declaration; the block exits 4).
	[ -n "${FAKE_LANE-}" ] || echo "wait declared: the running mail block exits 4" >>"$ST/events"
	exit 0 ;;
claim)
	[ -n "${FAKE_LANE-}" ] && touch "$ST/claim.$FAKE_ID"
	exit 0 ;;
esac
exit 0
EOF
cat >"$BIN/herdr" <<'EOF'
#!/bin/sh
case "$1 $2" in
"tab create")
	n=$(($(cat "$ST/panes" 2>/dev/null || echo 0) + 1)); echo "$n" >"$ST/panes"
	echo "$*" >>"$ST/tabs"
	printf '{"result":{"root_pane":{"pane_id":"w1:p%s"}}}\n' "$n" ;;
"pane get")
	printf '{"pane_id":"%s","state":"idle"}\n' "$3" ;;
"agent start")
	label=$3; id=; prompt=
	echo "$*" >>"$ST/argv"
	shift 3
	while [ $# -gt 0 ]; do
		case "$1" in --session-id) id=$2; shift ;; esac
		prompt=$1; shift
	done
	echo "$label" >>"$ST/starts"
	b=$(cat "$ST/behav.$label" 2>/dev/null || echo claim)
	if [ "$b" = busy ]; then
		echo claim >"$ST/behav.$label"
		echo '{"error":{"code":"agent_pane_busy"}}'; exit 1
	fi
	[ "$b" = noregister ] && exit 1
	echo "$label" >"$ST/reg.$id"
	brief=$(printf '%s\n' "$prompt" | sed -n 's/.* Read \(.*\) in full and follow it as your brief\..*/\1/p')
	grep -q NO-START-REPORT "$brief" 2>/dev/null || FAKE_LANE=$label FAKE_ID=$id buddy msg orc-test "STARTED $label"
	[ "$b" = noclaim ] || FAKE_LANE=$label FAKE_ID=$id buddy claim "$label" --scope "x/$label"
	exit 1 ;;
*) exit 2 ;;
esac
EOF
printf '#!/bin/sh\nn=$(($(cat "$ST/uuids" 2>/dev/null || echo 0) + 1)); echo "$n" >"$ST/uuids"\nprintf "00000000-0000-4000-8000-%%012d\\n" "$n"\n' >"$BIN/uuidgen"
printf '#!/bin/sh\nexit 0\n' >"$BIN/sleep"
# The lean arguments (D-296): the recipe runs the INSTALLED script, so a
# throwaway HOME holds a copy of the tree's (another HOME, none: the start is
# then a normal one), and a fake claude answers the --help it asks for.
printf '#!/bin/sh\n[ "$*" = --help ] && echo "  --no-chrome --settings"\n' >"$BIN/claude"
chmod +x "$BIN"/*
HOME=$WORK/home; export HOME
unset BUDDY_LANE_KEEP CLAUDE_CONFIG_DIR
mkdir -p "$HOME/.claude/skills/buddy-fleet" "$WORK/bare"
[ ! -f "$SKILLDIR/lean-lane.py" ] || cp "$SKILLDIR/lean-lane.py" "$HOME/.claude/skills/buddy-fleet/"

# ---------------------------------------------------------------- the recipe
# The skill's text, whitespace folded, one line.
flat() { tr '\n' ' ' <"$1" | tr -s ' \t' '  '; }

# gate DIR -> claim | report, read off the "Admit lanes" bullet
gate() {
	b=$(flat "$1/SKILL.md" | sed -n 's/.*- \*\*Admit lanes\(.*\)/\1/p' | sed 's/ - \*\*.*//')
	case "$b" in
		*"previous one holds its claim"*) echo claim ;;
		*"previous one's first report"*) echo report ;;
		*) echo unknown ;;
	esac
}
# reports DIR -> no | yes: whether the brief clause says a lane sends none
# (the whole sentence's head, so "no start report until ..." reads as a report)
reports() { case "$(flat "$1/SKILL.md")" in *"sends no start report: its claim"*) echo no ;; *) echo yes ;; esac; }

# script DIR OUT: the first indented block of launch-batch.md, filled
script() {
	awk 'BEGIN{s=0} /^    /{ if (s<2) { s=1; print substr($0,5) } next } { if (s==1) s=2 }' "$1/launch-batch.md" >"$2.raw"
	[ -s "$2.raw" ] || fail "launch-batch.md in $1 holds no indented script block"
	esc() { printf '%s' "$1" | sed 's/[&|\\]/\\&/g'; } # a path holding & | or \ stays itself
	sed -e "s|<workspace>|w1|; s|<checkout>|$(esc "$WORK/repo")|; s|<list file>|$(esc "$LIST")|" \
		-e "s|<model>|m|; s|<effort>|high|; s|<mode>|auto|" "$2.raw" >"$2"
	! grep -n '<[a-z][a-z ]*>' "$2" >&2 || fail "a placeholder this check does not fill (above): re-point it in the same commit"
	grep -q 'herdr agent start' "$2" || fail "control: the extracted block starts no lane"
}

# run DIR SCENARIO [extra line] -> sets EV (events), STARTS, ADMITS, OUT, RC
#   SCENARIO: one word per lane, a b c in order: claim busy noclaim noregister;
#   refuse: the first admit is refused.
run() {
	dir=$1; scen=$2; extra=${3-}
	ST=$(mktemp -d "$WORK/st.XXXXXX"); export ST
	: >"$ST/events"; : >"$ST/starts"; : >"$ST/admits"
	mkdir -p "$WORK/repo"
	LIST=$ST/list; : >"$LIST"
	i=0
	for b in $scen; do
		case "$b" in refuse) touch "$ST/refuse-admit"; continue ;; esac
		i=$((i + 1)); l=lane-$i
		echo "$b" >"$ST/behav.$l"
		echo "You are $l." >"$ST/brief.$l"
		[ "$(reports "$dir")" = yes ] || echo "NO-START-REPORT: your claim is the report." >>"$ST/brief.$l"
		size=; [ $i = 2 ] && size=400000
		echo "$l $ST/brief.$l $size" >>"$LIST"
	done
	g=$(gate "$dir")
	if [ -f "$dir/launch-batch.md" ]; then
		[ "$g" = claim ] || fail "launch-batch.md beside an \"Admit lanes\" gate of '$g'"
		script "$dir" "$ST/launch.sh"
		[ -z "$extra" ] || echo "$extra" >>"$ST/launch.sh"
		set +e
		OUT=$(PATH="$BIN:$PATH" sh "$ST/launch.sh" 2>&1); RC=$?
		set -e
		echo "the recipe's background job exited" >>"$ST/events"
	elif [ "$g" = report ]; then
		# SKILL.md's per-lane recipe (no script): a foreground start, then
		# a rest on a mail wait until the lane's first report lands it.
		OUT=; RC=0
		while read -r l br sz; do
			before=$(wc -l <"$ST/events")
			pane=$(PATH="$BIN:$PATH" herdr tab create --label "$l" | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["result"]["root_pane"]["pane_id"])')
			id=$(PATH="$BIN:$PATH" uuidgen)
			PATH="$BIN:$PATH" herdr agent start "$l" --kind claude --pane "$pane" -- -n "$l" --session-id "$id" \
				"You are $l. Read $br in full and follow it as your brief." >/dev/null 2>&1 || :
			after=$(wc -l <"$ST/events")
			[ "$after" -gt "$before" ] || { OUT="STOP: the coordinator waits on a first report $l never sends"; RC=1; break; }
			echo "the mail wait's background job exited (first report of $l)" >>"$ST/events"
		done <"$LIST"
	else
		fail "$dir/SKILL.md's \"Admit lanes\" bullet names neither gate this check knows (the previous lane's claim, or its first report): re-point the check"
	fi
	EV=$(wc -l <"$ST/events" | tr -d ' ')
	STARTS=$(wc -l <"$ST/starts" | tr -d ' ')
	ADMITS=$(wc -l <"$ST/admits" | tr -d ' ')
}

verdict() { # name want-events: the bar, and the count named
	[ "$EV" -le 1 ] && v=PASS || v=FAIL
	echo "check-launch-batch: $1: $EV event(s) reach the coordinator for the batch: $v"
}

if [ -n "$ONE" ]; then
	run "$SKILLDIR" "claim claim claim"
	verdict "$SKILLDIR, three lanes"
	sed 's/^/  /' "$ST/events"
	[ "$STARTS" = 3 ] || fail "$STARTS of 3 lanes started: the batch did not run (rc $RC):
$OUT"
	[ "$EV" -le 1 ] || exit 1
	exit 0
fi

# ---------------------------------------------------------------- cases
rows() { printf '%s\n' "$OUT" | grep -c ' live  started' || :; }

run "$SKILLDIR" "claim claim claim"
[ "$RC" = 0 ] || fail "three lanes: exit $RC:
$OUT"
[ "$STARTS" = 3 ] && [ "$ADMITS" = 3 ] || fail "three lanes: $STARTS starts, $ADMITS admits, want 3 and 3 (control: the fakes ran)"
[ "$(rows)" = 3 ] || fail "three lanes: want a buddy who row each, last:
$OUT"
grep -q 'BUDDY_HANDOFF_AT=400000' "$ST/tabs" || fail "three lanes: lane 2's handoff size did not reach its tab"
[ "$EV" = 1 ] || fail "three lanes: $EV events reach the coordinator, want 1: $(tr '\n' ';' <"$ST/events")"

# D-296: every start carries the lean arguments, and the file they name is there.
n=$(grep -c -- "-- -n lane-[123] --session-id [0-9a-f-]* --no-chrome --settings $HOME/.buddy/lane-settings/[0-9a-f]*\.json --model m " "$ST/argv" || :)
[ "$n" = 3 ] && ls "$HOME"/.buddy/lane-settings/*.json >/dev/null || fail "three lanes: $n of 3 starts carry the lean arguments:
$(cat "$ST/argv")"
printf '%s\n' "$OUT" | grep -q '^lean-lane: this lane starts without: chrome ' || fail "three lanes: the output does not say what the lanes start without"
HOME=$WORK/bare; run "$SKILLDIR" "claim claim claim"; HOME=$WORK/home
[ "$RC" = 0 ] && [ "$STARTS" = 3 ] && ! grep -q -- --settings "$ST/argv" || fail "no lean-lane.py installed: exit $RC, $STARTS starts, want 0 and 3 normal ones:
$OUT"

run "$SKILLDIR" "claim busy claim"
[ "$RC" = 0 ] && [ "$STARTS" = 4 ] && [ "$(rows)" = 3 ] || fail "agent_pane_busy once: exit $RC, $STARTS starts (want 4: one retry):
$OUT"
[ "$EV" = 1 ] || fail "agent_pane_busy once: $EV events, want 1"

run "$SKILLDIR" "claim noclaim claim"
[ "$RC" = 1 ] && [ "$STARTS" = 2 ] || fail "a lane that never claims: exit $RC, $STARTS starts (want 1, 2: nothing after it):
$OUT"
printf '%s\n' "$OUT" | grep -q '^STOP: lane-2 holds no claim after 300 s' || fail "a lane that never claims: no STOP naming it:
$OUT"
printf '%s\n' "$OUT" | grep -q '"state":"idle"' || fail "a lane that never claims: its pane was not printed"
[ "$EV" = 1 ] || fail "a lane that never claims: $EV events, want 1"

run "$SKILLDIR" "claim claim noclaim"
[ "$RC" = 1 ] && [ "$STARTS" = 3 ] || fail "the last lane never claims: exit $RC, $STARTS starts (want 1, 3)"
printf '%s\n' "$OUT" | grep -q '^STOP: lane-3 holds no claim after 300 s' || fail "the last lane never claims: its claim was not waited for:
$OUT"
[ "$EV" = 1 ] || fail "the last lane never claims: $EV events, want 1"

run "$SKILLDIR" "noregister claim claim"
[ "$RC" = 1 ] && [ "$STARTS" = 1 ] || fail "a lane that never registers: exit $RC, $STARTS starts (want 1, 1)"
printf '%s\n' "$OUT" | grep -q '^STOP: lane-1 not registered in 30 s' || fail "a lane that never registers: no STOP naming it:
$OUT"
[ "$EV" = 1 ] || fail "a lane that never registers: $EV events, want 1"

run "$SKILLDIR" "refuse claim claim"
[ "$RC" = 1 ] && [ "$STARTS" = 0 ] || fail "a refused admit: exit $RC, $STARTS starts (want 1, 0)"
printf '%s\n' "$OUT" | grep -q '^STOP: admit refused before lane-1' || fail "a refused admit: no STOP:
$OUT"
[ "$EV" = 1 ] || fail "a refused admit: $EV events, want 1"

# CONTROLS: each must fail the bar, by the count named.
cp -R "$SKILLDIR" "$WORK/reporting"
python3 -I -c 'import sys; p=sys.argv[1]; s=open(p).read(); s=s.replace("sends no start", "sends a start"); open(p,"w").write(s)' "$WORK/reporting/SKILL.md"
run "$WORK/reporting" "claim claim claim"
[ "$EV" = 4 ] || fail "control: lanes whose brief asks for a start report: $EV events, want 4 (the job and three reports)"
verdict "control, lanes that send a start report" >/dev/null

run "$SKILLDIR" "claim claim claim" 'buddy wait --for-mail --until 1h --block'
[ "$EV" = 2 ] || fail "control: a mail wait declared by the script: $EV events, want 2 (the job and a replaced wait)"

# The pre-#217 rule, as 1b3d84e's skills/buddy-fleet/SKILL.md said it (the
# "Admit lanes" bullet and the brief clause's last sentence), and no
# launch-batch.md.
mkdir "$WORK/pre217"
cat >"$WORK/pre217/SKILL.md" <<'EOF'
- **Admit lanes one at a time, never in a burst** (D-209). Start the next
  lane only after the previous one's first report AND a memory check that
  counts what is already booked on the MACHINE: every repository's sessions
  and heavy jobs (a whole-package or `-race` test run, a done-check, a VM),
  not only your fleet's.
- **Either way, the brief rides the launch**, as the lane's first user
  prompt. Claim before you edit; report to it with buddy msg. Read <file>."
EOF
run "$WORK/pre217" "claim claim claim"
[ "$EV" = 6 ] && [ "$STARTS" = 3 ] || fail "control: the pre-#217 rule: $EV events, $STARTS starts, want 6 and 3 (a report and its wait's notice per lane)"

echo "check-launch-batch: GREEN (one event per batch of three, each lane lean, or normal where lean-lane.py is missing; busy, no claim, a last lane unclaimed, no hello and a refused admit stop with one; controls: start reports 4, a declared wait 2, the pre-#217 rule 6)"
