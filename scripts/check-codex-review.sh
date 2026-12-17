#!/bin/sh
# check-codex-review.sh — the done-check for scripts/codex-review.sh's verdict: what
# the out-file says and what the script exits with, on every exit path (Codex report
# A2, A6, A8).
#
# WHY A GATE. Every review receipt rests on this one instrument, and until this check
# nothing tested it: a downgraded header exited 0 with a stderr WARNING and an
# unmarked out-file, a "slots busy" refusal left the previous pass's verdict in place
# at the same path (a lane rerunning read it as this one's), `CODEX_BUDGET=abc` or `0`
# meant no watchdog, and a missing out-file directory lost the whole run after it ran.
# Each case below is one of those exits, driven by a STUB `codex` on PATH (a real pass
# costs minutes and money, and its header cannot be made to lie on demand). The stub
# prints codex exec's own layout (version line, a `--------`-fenced header, `user`, the
# echoed prompt, `codex`, the reply, `tokens used`), writes the reply where `-o` says,
# and records each launch, so a refusal can be shown to have run nothing.
#
# Positive controls: the `ok` case (rc 0, header ok, the reply alone in the out-file)
# proves the stub is reachable and the script can pass, so every refusal below is the
# script's verdict and not a broken harness; each stale-file case plants a sentinel
# and the `ok` case shows the same sentinel overwritten by a pass that ran.
#
# Hermetic: a temp dir, a private PATH head, no network, no real codex. The busy case
# needs a process the slot detector counts: it starts the stub as `codex exec busy`
# (its argv carries the pattern) with CODEX_SLOTS=1. A real codex run elsewhere on the
# machine does not add to that count, it HIDES the stub: live_runs counts only rows
# whose command NAME is `codex` once there is one, and the stub's is /bin/sh (only the
# fallback, when no row's is, counts it). The case holds either way, since one run of
# either kind is at a cap of 1; a case that needs its stubs counted beside a real run
# would not (slots8, below). Every other case sets CODEX_SLOTS high enough that a
# peer's runs cannot make it NOT RUN.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
# lib.sh unsets git's local environment (D-057): with a GIT_DIR inherited from a
# hook, the pass record below would land in the real repository's common dir.
. "$ROOT/scripts/lib.sh"
SCRIPT=$ROOT/scripts/codex-review.sh
T=$(mktemp -d "${TMPDIR:-/tmp}/check-codex-review.XXXXXX")
BUSY=
trap '[ -z "$BUSY" ] || kill "$BUSY" 2>/dev/null || true; rm -rf "$T"' EXIT INT TERM
mkdir -p "$T/bin" "$T/out"
# Every case runs from a temp git repository, so the pass record (A3) lands in ITS
# common dir, never this checkout's.
mkrepo "$T/repo"
REC=$T/repo/.git/codex-passes.tsv

cat > "$T/bin/codex" <<'STUB'
#!/bin/sh
# Stub codex: STUB_MODE picks the run; every launch is logged to $STUB_LOG.
[ "${1:-}" = exec ] || exit 64
[ "${2:-}" = busy ] && { sleep 60; exit 0; }
# Linux's execve refuses any ONE argument over MAX_ARG_STRLEN (131072 bytes, NUL
# included) with E2BIG, and the shell then exits 126 having run nothing (#108, D-196);
# macOS has no per-argument cap. The stub refuses the same way on every platform, so a
# prompt that rides argv fails here on the machine that would have passed it. BEFORE the
# launch is logged: a refused exec launched nothing, and a case's launch count must say
# so (Fable cross-check).
argmax=0 LC_ALL=C
for a; do [ ${#a} -le "$argmax" ] || argmax=${#a}; done
echo "$argmax" > "$STUB_LOG.argmax"
[ "$argmax" -lt 131072 ] || { echo "stub codex: Argument list too long (an argument of $argmax bytes)" >&2; exit 126; }
echo launched >> "$STUB_LOG"
echo $$ > "$STUB_LOG.pid"
# Like real codex, the header echoes what argv asked for (-m, -c model_reasoning_effort,
# -c approval_policy), and a default when it asked for nothing, so dropping a pin is a
# mismatch here too. The approval default is `on-request`, what this machine's config
# (`approvals_reviewer = "auto_review"`) gave every unpinned pass (D-272, #204).
reply= prompt= prev= model=stub-default-model effort=stub-default-effort approval=on-request
for a; do
  [ "$prev" = -o ] && reply=$a
  [ "$prev" = -m ] && model=$a
  case $prev$a in -cmodel_reasoning_effort=*) effort=${a#model_reasoning_effort=} ;; esac
  case $prev$a in -cservice_tier=*) echo "${a#service_tier=}" > "$STUB_LOG.tier" ;; esac
  case $prev$a in -capproval_policy=*) approval=${a#approval_policy=}; echo "$approval" > "$STUB_LOG.approval" ;; esac
  prev=$a prompt=$a
done
# Like real codex, `-` reads the prompt from stdin; any other last word IS the prompt.
# The route is recorded, so a check can tell a prompt on stdin from one on argv.
if [ "$prompt" = - ]; then
  echo stdin > "$STUB_LOG.via"; cat > "$STUB_LOG.prompt"; prompt=$(cat "$STUB_LOG.prompt")
else
  echo argv > "$STUB_LOG.via"; printf '%s' "$prompt" > "$STUB_LOG.prompt"
fi
rc=0 sleep=0 write=1 nomodel=0 noapproval=0
case ${STUB_MODE:-ok} in
  ok) ;;
  nomodel) nomodel=1 ;;
  # The pin handed over and not honoured (a codex that ignores the -c), and a header
  # with no approval line at all (one that stops printing it): each must fail the pass.
  approval) approval=on-request ;;
  noapproval) noapproval=1 ;;
  downgrade) model=gpt-5-mini ;;
  prefix) model=gpt-6.3-astra-mini ;;
  effort) effort=high ;;
  slow) sleep=10 ;;
  park) sleep=120 ;;
  noreply) write=0 ;;
  fail) rc=1 write=0 ;;
  # The branch moves while the pass runs (#191: a WIP commit amended mid-pass).
  commit) echo moved >> "$PWD/moved.txt"; git add moved.txt && git commit -qm moved-mid-pass || rc=99 ;;
esac
echo "OpenAI Codex v0.166.0"
echo "--------"
echo "workdir: $PWD"
[ "$nomodel" -eq 1 ] || echo "model: $model"
echo "provider: openai"
[ "$noapproval" -eq 1 ] || echo "approval: $approval"
echo "sandbox: read-only"
echo "reasoning effort: $effort"
echo "session id: ${STUB_SESSION:-00000000-0000-0000-0000-000000000001}"
echo "--------"
echo "user"
printf '%s\n' "$prompt"
[ "$sleep" -eq 0 ] || sleep "$sleep"
echo "exec"
echo "/bin/zsh -lc 'cat CLAUDE.md' succeeded"
echo "TRANSCRIPT-ONLY-LINE"
echo "codex"
echo "REPLY: one finding. model: gpt-6.3-astra"
echo "tokens used"
echo "12,345"
[ "$write" -eq 0 ] || printf 'REPLY: one finding. model: gpt-6.3-astra\n' > "$reply"
echo "REPLY: one finding. model: gpt-6.3-astra"
# Like real codex, a rollout under $CODEX_HOME (else ~/.codex) whose name ends in the
# session id, its token usage in `token_count` events (#155): a line that is not JSON,
# one whose info is null (codex's first), a smaller running total, review text, then the
# final total, which agrees with the footer (40000 - 30000 + 2345 = 12345). Written
# ONLY under the check's own temp dir ($STUB_ROOT), never a real ~/.codex.
ch=${CODEX_HOME:-$HOME/.codex}
case $ch in "${STUB_ROOT:-/nonexistent}"/*) ;; *) exit $rc ;; esac
sid=${STUB_SESSION:-00000000-0000-0000-0000-000000000001} inp=40000 ext=jsonl
case ${STUB_ROLLOUT:-ok} in none) exit $rc ;; disagree) inp=40001 ;; compressed) ext=jsonl.zst ;; other) sid=other ;; esac
# The tier codex SET (#209), as real codex writes it: a `thread_settings_applied` event,
# the `fast` tier spelled `priority`. What argv asked for, unless STUB_RECTIER says
# otherwise (`absent`: the event carries no tier). An earlier event with another tier
# comes first, so a reader taking the first instead of the last is wrong here.
rt=$(cat "$STUB_LOG.tier" 2>/dev/null || true); [ "$rt" != fast ] || rt=priority
case ${STUB_RECTIER:-} in '') ;; absent) rt= ;; *) rt=$STUB_RECTIER ;; esac
mkdir -p "$ch/sessions/2026/11/30"
f="$ch/sessions/2026/11/30/rollout-2026-11-30T00-00-00-$sid.$ext"
{
  echo 'not json'
  echo '{"type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.3-astra","service_tier":"lite"}}}'
  printf '%s\n' "{\"type\":\"event_msg\",\"payload\":{\"type\":\"thread_settings_applied\",\"thread_settings\":{\"model\":\"gpt-6.3-astra\"${rt:+,\"service_tier\":\"$rt\"},\"approval_policy\":\"never\"}}}"
  echo '{"type":"event_msg","payload":{"type":"token_count","info":null}}'
  echo '{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":20000,"cached_input_tokens":1000,"output_tokens":5,"reasoning_output_tokens":1}}}}'
  echo '{"type":"response_item","payload":{"type":"message","content":"REVIEW-TEXT-q81 one finding"}}'
  [ "${STUB_ROLLOUT:-ok}" = nousage ] ||
    echo "{\"type\":\"event_msg\",\"payload\":{\"type\":\"token_count\",\"info\":{\"total_token_usage\":{\"input_tokens\":$inp,\"cached_input_tokens\":30000,\"cache_write_input_tokens\":0,\"output_tokens\":2345,\"reasoning_output_tokens\":1000,\"total_tokens\":42345}}}}"
  # A final token_count with no total: the earlier one must not stand in for it.
  [ "${STUB_ROLLOUT:-ok}" != nulllast ] || echo '{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":null}}}'
} > "$f"
if [ "${STUB_ROLLOUT:-ok}" = two ]; then mkdir -p "$ch/sessions/2026/12/01"; cp "$f" "$ch/sessions/2026/12/01/"; fi
exit $rc
STUB
chmod +x "$T/bin/codex"
# Stub date (D-269): the default tier is fast while `date -u +%Y%m%d` is before
# 20270101, so the cases below would change verdict on New Year's Day. STUB_TODAY
# answers exactly that call; every other call (the out-file's start stamp, the elapsed
# clock) and an empty STUB_TODAY go to the real date. Exported here as a day past the
# window, so every case not about the tier runs on the standing default whatever the
# clock says; the tier cases set their own day.
REALDATE=$(command -v date)
cat > "$T/bin/date" <<STUB
#!/bin/sh
if [ -n "\${STUB_TODAY:-}" ] && [ "\$#" -eq 2 ] && [ "\$1" = -u ] && [ "\$2" = +%Y%m%d ]; then
  printf '%s\\n' "\$STUB_TODAY"; exit 0
fi
exec "$REALDATE" "\$@"
STUB
chmod +x "$T/bin/date"
STUB_TODAY=20270101; export STUB_TODAY

printf 'Review this. Do not explore.\n' > "$T/prompt"
# A prompt that quotes a whole pinned header: the old unanchored grep took it as the
# run's header.
printf 'Quoted header:\nmodel: gpt-6.3-astra\nreasoning effort: xhigh\n' > "$T/quote"

# The caller's own CODEX_* knobs must not reach the cases: CODEX_EFFORT=high would make
# the positive control fail on correct code, CODEX_WAIT would change the busy timing.
CLEAN="-u CODEX_MODEL -u CODEX_EFFORT -u CODEX_TIER -u CODEX_BUDGET -u CODEX_SLOTS -u CODEX_WAIT -u CODEX_CHARTER -u CODEX_NO_CHARTER -u CODEX_DIFF -u CODEX_HOME"
fails=0
fail() { echo "check-codex-review: FAIL $*" >&2; fails=$((fails + 1)); }

# run <name> <want-rc> <out-file> [VAR=value ...] -- runs the script on $T/prompt
# (or $PROMPT, set on its own line: an assignment prefixed to a function call
# persists after it in sh), recording its rc and the stub's launch count.
run() {
  _n=$1 _want=$2 _out=$3; shift 3
  : > "$T/log"
  # The route and argv records are per launch: one left by an earlier case would let
  # onstdin pass a case whose launch never recorded either.
  rm -f "$T/log.via" "$T/log.argmax" "$T/log.tier" "$T/log.approval"
  # Each case's rollouts in a fresh CODEX_HOME of the check's own (RUN_CODEX_HOME= for
  # one left to default to $HOME/.codex), so one case's rollout cannot serve another.
  rm -rf "$T/codexhome"
  set +e
  ( cd "${RUNDIR:-$T/repo}" && env $CLEAN PATH="$T/bin:$PATH" STUB_LOG="$T/log" STUB_ROOT="$T" CODEX_HOME="${RUN_CODEX_HOME-$T/codexhome}" CODEX_SLOTS=1000 CODEX_NO_CHARTER=1 "$@" \
    sh "$SCRIPT" "${PROMPT:-$T/prompt}" "$_out" > "$T/stdout.$_n" 2> "$T/stderr.$_n" )
  _rc=$?
  set -e
  launched=$(grep -c . "$T/log" || true)
  [ "$_rc" -eq "$_want" ] || fail "$_n: exit $_rc, want $_want (stderr: $(head -3 "$T/stderr.$_n" | tr '\n' ' '))"
}
first() { head -1 "$1"; }
rows() { if [ -f "$REC" ]; then grep -c . "$REC"; else echo 0; fi; }
# lastrow <field-number>... — those fields of the record's last row, space-joined.
lastrow() { tail -1 "$REC" | awk -F '\t' -v want="$*" 'BEGIN { n = split(want, w, " ") } { for (i = 1; i <= n; i++) printf "%s%s", $w[i], (i < n ? " " : "\n") }'; }
has() { grep -qF -- "$2" "$1"; }
# onstdin <name> -- the last launch read its prompt from stdin (`-`) and no argv string
# came near the prompt's size (D-196). 4096: the longest word the script itself passes
# is a temp path or a pinned `-c` value, well under it.
onstdin() {
  [ "$(cat "$T/log.via" 2>/dev/null)" = stdin ] || fail "$1: the prompt reached codex on $(cat "$T/log.via" 2>/dev/null || echo nothing), want stdin"
  [ "$(cat "$T/log.argmax" 2>/dev/null || echo 999999)" -lt 4096 ] || fail "$1: an argv string of $(cat "$T/log.argmax") bytes reached codex"
}
stale() { echo "SENTINEL-7f3a old verdict from an earlier pass" > "$1"; echo "SENTINEL-7f3a old transcript" > "$1.transcript"; }
# charter_of <parts-word> — the charter those parts make, unfolded, in the script's order
# (adapter, install, testinfra, process; D-128, D-147, D-158).
# The core is $CORE when a case set it (the D-250 selection a named diff makes), else whole.
charter_of() {
  cat "${CORE:-$ROOT/docs/review-charter.md}"
  for _pt in adapter install testinfra process; do
    case +$1+ in *+$_pt+*) printf '\n\n'; cat "$ROOT/docs/review-charter-$_pt.md" ;; esac
  done
}
# prefix_is <name> <parts-word> — the prompt begins with EXACTLY that charter, folded, then
# the reviewer line: presence and heading order alone would pass a part sent twice or cut
# short (Codex code pass, D-147).
prefix_is() {
  { charter_of "$2"; printf '\n\nYou are a constrained review pass, and the charter above'; } |
    python3 -I -B "$ROOT/scripts/ascii-fold.py" > "$T/want.prompt"
  head -c "$(wc -c < "$T/want.prompt")" "$T/log.prompt" | cmp -s - "$T/want.prompt" ||
    fail "$1: the prompt does not begin with exactly the charter $2, its parts in order, then the reviewer line"
}

# --- ok: the positive control, with the real charter prepended ---
O=$T/out/ok.txt; stale "$O"
run ok 0 "$O" CODEX_NO_CHARTER=0
[ "$launched" -eq 1 ] || fail "ok: stub launched $launched times, want 1"
onstdin ok
[ "$(first "$O")" = "REPLY: one finding. model: gpt-6.3-astra" ] || fail "ok: first line is '$(first "$O")', want the reply"
has "$O" SENTINEL-7f3a && fail "ok: the stale verdict survived a pass that ran"
has "$O.transcript" SENTINEL-7f3a && fail "ok: the stale transcript survived a pass that ran"
has "$O" TRANSCRIPT-ONLY-LINE && fail "ok: the transcript leaked into the out-file"
has "$O" "# Review charter" && fail "ok: the echoed charter is in the out-file"
has "$O.transcript" TRANSCRIPT-ONLY-LINE || fail "ok: the transcript is not beside the out-file"
has "$O.transcript" "# Review charter" || fail "ok: the charter did not reach codex (control for the line above)"
# A1: the fixed reviewer line rides after the charter and before the review prompt.
awk '/^# Review charter/ { c = NR } /^You are a constrained review pass, and the charter above/ { l = NR } /^Review this. Do not explore./ { p = NR } END { exit !(c && l && p && c < l && l < p) }' "$T/log.prompt" || fail "ok: the reviewer line is not between the charter and the prompt"
st=$(tail -1 "$O")
case $st in "codex-review: status rc=0 exit=0 "*) ;; *) fail "ok: last line is '$st', want the status line" ;; esac
# D-272: codex was handed the approval pin, and the header that echoed it was read.
[ "$(cat "$T/log.approval" 2>/dev/null)" = never ] || fail "ok: codex was asked for approval_policy '$(cat "$T/log.approval" 2>/dev/null)', want never"
for k in "header=ok" "got=gpt-6.3-astra/xhigh/never" "tier=default(requested) recorded=default " "model=gpt-6.3-astra" "effort=xhigh" "tokens=12345" "B(core+install+testinfra)" "prompt=" "elapsed="; do
  case $st in *"$k"*) ;; *) fail "ok: status line lacks '$k': $st" ;; esac
done
[ "$(tail -1 "$O.transcript")" = "$st" ] || fail "ok: the transcript does not end with the status line"
cmp -s "$O" "$T/stdout.ok" || fail "ok: stdout is not the out-file's content"
# A3: one row, counts only. Fields: 1 time 2 rc 3 exit 4 elapsed 5 model 6 effort
# 7 header 8 charter 9 charter_bytes 10 prompt_bytes 11 tokens 12 commands
# 13 charter_reads 14 session, then the token split (#155): 15 input 16 cached_input
# 17 output 18 reasoning_output, read from the stub's rollout, then the reviewed range
# (#191): 19 base 20 tree, `-` each here (no CODEX_DIFF). The stub ran one command,
# `cat CLAUDE.md`.
[ "$(rows)" = 1 ] || fail "ok: the record has $(rows) rows, want 1"
# No knob: the code-area parts ride (D-158).
cb=$(charter_of core+install+testinfra | wc -c | tr -d ' ')
[ "$(lastrow 2 3 5 6 7 8 9 11 12 13 14)" = "0 0 gpt-6.3-astra xhigh ok core+install+testinfra $cb 12345 1 1 00000000-0000-0000-0000-000000000001" ] ||
  fail "ok: record row is '$(lastrow 2 3 5 6 7 8 9 11 12 13 14)'"
[ "$(lastrow 15 16 17 18)" = "40000 30000 2345 1000" ] || fail "ok: the token split is '$(lastrow 15 16 17 18)', want the rollout's last total"
[ "$(lastrow 19 20)" = "- -" ] || fail "ok: the range is '$(lastrow 19 20)', want '- -' with no CODEX_DIFF"
[ "$(awk -F '\t' '{ print NF }' "$REC")" = 21 ] || fail "ok: the record row does not have 21 fields"
# #209: the tier the rollout recorded, the last event's, equal to the request: no warning.
[ "$(lastrow 21)" = default ] || fail "ok: the recorded tier field is '$(lastrow 21)', want default"
grep -q WARNING "$T/stderr.ok" && fail "ok: a warning for a recorded tier equal to the request"
grep -q REVIEW-TEXT-q81 "$REC" && fail "ok: rollout text reached the pass record"
tail -1 "$REC" | awk -F '\t' '$1 ~ /^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$/ && $4 ~ /^[0-9]+$/ && $10 ~ /^[0-9]+$/ { ok = 1 } END { exit !ok }' ||
  fail "ok: the record row's time, elapsed or prompt bytes are malformed: $(tail -1 "$REC")"
grep -q -e REPLY -e "Review this" -e "Review charter" "$REC" && fail "ok: review or prompt text reached the pass record"
# A7: the caller's half of the foreground rule is printed beside the budget line, and
# the tier is said to be requested, not pinned ("stop doing" 4).
grep -q '^codex-review: model=.* tier=default(requested) budget=' "$T/stderr.ok" || fail "ok: the budget line does not say the tier is requested"
awk '/^codex-review: model=.* budget=/ { b = NR } /^codex-review: the caller runs this in the FOREGROUND with a 600000 ms tool timeout/ { r = NR } END { exit !(b && r == b + 1) }' "$T/stderr.ok" ||
  fail "ok: the foreground requirement is not on the line after the budget line"

# --- no out-file: stdout is the transcript, then the status line ---
: > "$T/log"
( cd "$T/repo" && env $CLEAN PATH="$T/bin:$PATH" STUB_LOG="$T/log" CODEX_HOME="$T/codexhome" CODEX_SLOTS=1000 CODEX_NO_CHARTER=1 sh "$SCRIPT" "$T/prompt" > "$T/stdout.none" 2>/dev/null ) || fail "none: exit $?"
has "$T/stdout.none" TRANSCRIPT-ONLY-LINE || fail "none: stdout lacks the transcript"
case $(tail -1 "$T/stdout.none") in "codex-review: status rc=0 "*) ;; *) fail "none: stdout does not end with the status line" ;; esac

# --- the default tier by date (D-269): fast through 2026-12-31, default from 2027-01-01,
# CODEX_TIER winning on either side. Each case reads both the budget line and the
# -c service_tier codex was handed, so a line that says one tier while codex is asked
# for another fails. `today` takes the real clock's word for the same call; the clock is
# read again after its run and either read's tier is accepted, so a check that straddles
# 2027-01-01 00:00Z is not red on correct code (Codex code pass). ---
tierof() { if [ "$("$REALDATE" -u +%Y%m%d)" -lt 20270101 ]; then echo fast; else echo default; fi; }
tday=$(tierof)
for c in 20261209::fast 20261231::fast 20270101::default 20991231::default garbage::default 2026120::default 20261231:default:default 20270101:fast:fast "today::$tday"; do
  day=${c%%:*} rest=${c#*:}; ct=${rest%%:*} want=${rest#*:}
  n=tier-$day-${ct:-unset}
  [ "$day" != today ] || day= # empty: the stub hands the call to the real date
  if [ -n "$ct" ]; then run "$n" 0 "$T/out/$n.txt" STUB_TODAY="$day" CODEX_TIER="$ct"
  else run "$n" 0 "$T/out/$n.txt" STUB_TODAY="$day"; fi
  [ "$n" != tier-today-unset ] || [ "$(cat "$T/log.tier" 2>/dev/null)" != "$(tierof)" ] || want=$(tierof)
  grep -q "^codex-review: model=.* tier=$want(requested) budget=" "$T/stderr.$n" || fail "$n: the budget line does not say tier=$want(requested)"
  [ "$(cat "$T/log.tier" 2>/dev/null)" = "$want" ] || fail "$n: codex was asked for service_tier '$(cat "$T/log.tier" 2>/dev/null)', want $want"
  has "$T/out/$n.txt" "tier=$want(requested)" || fail "$n: the status line does not say tier=$want(requested)"
  # #209: the stub records `fast` as `priority`, as codex does; the script maps it back.
  has "$T/out/$n.txt" "recorded=$want " || fail "$n: the status line does not say recorded=$want"
  grep -q WARNING "$T/stderr.$n" && fail "$n: a warning for a recorded tier equal to the request"
done

# --- the recorded tier (#209): from the rollout's last thread_settings_applied, in the
# request's names, a difference a WARNING and never a changed verdict or exit, absent
# said so, a value that is not a word `other`. ---
O=$T/out/rtier-differ.txt; stale "$O"
run rtier-differ 0 "$O" STUB_RECTIER=flex
[ "$(first "$O")" = "REPLY: one finding. model: gpt-6.3-astra" ] || fail "rtier-differ: the verdict changed: '$(first "$O")'"
has "$O" "header=ok" || fail "rtier-differ: the header verdict changed"
has "$O" "tier=default(requested) recorded=flex " || fail "rtier-differ: the status line does not show both tiers"
grep -q '^codex-review: WARNING -- codex recorded service tier flex, not the requested default' "$T/stderr.rtier-differ" || fail "rtier-differ: no warning"
[ "$(lastrow 21)" = flex ] || fail "rtier-differ: the recorded tier field is '$(lastrow 21)', want flex"
O=$T/out/rtier-absent.txt
run rtier-absent 0 "$O" STUB_RECTIER=absent
has "$O" "tier=default(requested) recorded=none " || fail "rtier-absent: the status line does not say recorded=none"
has "$T/stderr.rtier-absent" "no recorded service tier (its rollout records none)" || fail "rtier-absent: no stderr note"
grep -q WARNING "$T/stderr.rtier-absent" && fail "rtier-absent: an absent tier warned"
[ "$(lastrow 21 15)" = "- 40000" ] || fail "rtier-absent: the tier and split fields are '$(lastrow 21 15)', want '- 40000'"
O=$T/out/rtier-priority.txt
run rtier-priority 0 "$O" CODEX_TIER=priority STUB_RECTIER=priority
has "$O" "tier=priority(requested) recorded=fast " || fail "rtier-priority: the status line does not map priority to fast"
grep -q WARNING "$T/stderr.rtier-priority" && fail "rtier-priority: a request of priority warned against its own record"
O=$T/out/rtier-hostile.txt
run rtier-hostile 0 "$O" 'STUB_RECTIER=x\tCANARYt5 y'
[ "$(lastrow 21)" = other ] || fail "rtier-hostile: the recorded tier field is '$(lastrow 21)', want other"
[ "$(tail -1 "$REC" | awk -F '\t' '{ print NF }')" = 21 ] || fail "rtier-hostile: the row does not have 21 fields"
grep -q CANARYt5 "$REC" "$O" && fail "rtier-hostile: a planted value reached the record or the out-file"
# `-n` is a word and must reach the status line too (echo would print nothing; Codex).
O=$T/out/rtier-dashn.txt
run rtier-dashn 0 "$O" STUB_RECTIER=-n
has "$O" " recorded=-n " || fail "rtier-dashn: the status line does not say recorded=-n"
[ "$(lastrow 21)" = -n ] || fail "rtier-dashn: the recorded tier field is '$(lastrow 21)', want -n"

# --- header mismatches exit 3 and say so first ---
# approval and noapproval (D-272): the model and effort are right and only the approval
# line is not `never`, so these die only if that line is checked.
for m in downgrade prefix effort approval noapproval; do
  O=$T/out/$m.txt; stale "$O"
  run "$m" 3 "$O" STUB_MODE=$m
  case $(first "$O") in "codex-review: HEADER MISMATCH"*) ;; *) fail "$m: first line '$(first "$O")', want HEADER MISMATCH" ;; esac
  has "$O" "header=MISMATCH" || fail "$m: status line lacks header=MISMATCH"
  has "$O" "status rc=0 exit=3 " || fail "$m: status line does not show codex rc 0 and exit 3"
  has "$O" SENTINEL-7f3a && fail "$m: stale verdict survived"
done
grep -qF 'approval=on-request, not gpt-6.3-astra / xhigh / never' "$T/stderr.approval" || fail "approval: stderr does not name the header's approval on-request"
grep -q 'approval=<none>, not' "$T/stderr.noapproval" || fail "noapproval: stderr does not say the header had no approval line"
has "$T/out/approval.txt" "got=gpt-6.3-astra/xhigh/on-request" || fail "approval: status line does not show got=gpt-6.3-astra/xhigh/on-request"
# The anchor: a prompt and a reply that both quote the pinned header do not rescue a
# downgraded run (the old grep over the whole output passed it).
O=$T/out/quote.txt
PROMPT=$T/quote; run quote 3 "$O" STUB_MODE=downgrade; PROMPT=
has "$O.transcript" "reasoning effort: xhigh" || fail "quote: the quoted header never reached the transcript (the case tests nothing)"
case $(first "$O") in "codex-review: HEADER MISMATCH"*) ;; *) fail "quote: a quoted header passed the check" ;; esac
# A header with no model line at all, and the pinned one quoted on its own line in the
# body: a line-anchored match over the whole output takes the body's line.
O=$T/out/nomodel.txt
PROMPT=$T/quote; run nomodel 3 "$O" STUB_MODE=nomodel; PROMPT=
case $(first "$O") in "codex-review: HEADER MISMATCH"*) ;; *) fail "nomodel: a body line stood in for the header's missing model" ;; esac

# --- the fold: the prompt codex receives is ASCII, fence.Field's characters spelled ---
printf 'fence.Field renders a space as \342\220\243 and an empty result as \342\210\205 \342\200\224 ok\n' > "$T/utf8"
O=$T/out/fold.txt
PROMPT=$T/utf8; run fold 0 "$O"; PROMPT=
# Read the prompt the stub was handed, not the transcript: the transcript's header
# carries the working directory, which may itself be non-ASCII.
has "$T/log.prompt" "renders a space as <SP> and an empty result as <EMPTY> -- ok" || fail "fold: the prompt did not reach codex folded (<SP>, <EMPTY>, --)"
LC_ALL=C grep -q "$(printf '[\200-\377]')" "$T/log.prompt" && fail "fold: a non-ASCII byte reached codex"

# --- busy: its own exit code, NOT RUN, nothing launched ---
O=$T/out/busy.txt; stale "$O"
PATH="$T/bin:$PATH" STUB_LOG=/dev/null codex exec busy &
BUSY=$!
i=0; until ps -eo command | grep -q "[c]odex exec busy"; do i=$((i + 1)); [ $i -lt 50 ] || break; sleep 0.1; done
run busy 75 "$O" CODEX_SLOTS=1
kill "$BUSY" 2>/dev/null || true; wait "$BUSY" 2>/dev/null || true; BUSY=
case $(first "$O") in "codex-review: NOT RUN"*) ;; *) fail "busy: first line '$(first "$O")', want NOT RUN" ;; esac
has "$O" SENTINEL-7f3a && fail "busy: the stale verdict survived a busy refusal"
has "$O.transcript" SENTINEL-7f3a && fail "busy: the stale transcript survived a busy refusal"
[ "$launched" -eq 0 ] || fail "busy: stub launched $launched times, want 0"
[ "$(lastrow 2 3 7 14 15 16 17 18 19 20 21)" = "- 75 - - - - - - - - -" ] || fail "busy: the record's last row is '$(lastrow 2 3 7 14 15 16 17 18 19 20 21)', want a NOT RUN row"

# --- the default slot count is 8 (D-269): with one live stub and CODEX_SLOTS unset, the
# script names its cap, "1 of 8 slots in use" as it starts, or "all 8 review slots" if
# real runs elsewhere fill it. Not eight stubs at a NOT RUN: the detector counts only
# rows whose command NAME is codex once any is live (live_runs), so one real pass on the
# machine hides every stub (whose name is sh) and eight stubs proved nothing then
# (measured: it ran, exit 0, beside a lane's real pass). Whatever is counted, n >= 1,
# so the number named is the cap. run() pins CODEX_SLOTS, so this calls the script. ---
O=$T/out/slots8.txt; stale "$O"
PATH="$T/bin:$PATH" STUB_LOG=/dev/null codex exec busy &
BUSY=$!
i=0; until ps -eo command | grep -q "[c]odex exec busy"; do i=$((i + 1)); [ $i -lt 50 ] || break; sleep 0.1; done
: > "$T/log"
set +e
( cd "$T/repo" && env $CLEAN PATH="$T/bin:$PATH" STUB_LOG="$T/log" CODEX_HOME="$T/codexhome" CODEX_NO_CHARTER=1 sh "$SCRIPT" "$T/prompt" "$O" > /dev/null 2> "$T/stderr.slots8" )
_rc=$?
set -e
kill "$BUSY" 2>/dev/null || true; wait "$BUSY" 2>/dev/null || true; BUSY=
case $_rc in
  0) grep -q '^codex-review: [1-7] of 8 slots in use; starting in the free one\.$' "$T/stderr.slots8" || fail "slots8: ran without naming 8 slots: $(grep 'slots' "$T/stderr.slots8" | head -1)" ;;
  75) has "$O" "NOT RUN -- all 8 review slots were busy" || fail "slots8: NOT RUN does not name 8 slots: $(first "$O")" ;;
  *) fail "slots8: exit $_rc, want 0 or 75" ;;
esac

# --- refusals before the run: exit 1, NO VERDICT, nothing launched ---
nrows=$(rows)
for kv in CODEX_BUDGET=abc CODEX_BUDGET=0 CODEX_BUDGET=9m CODEX_BUDGET=4294967296 CODEX_BUDGET=0600 CODEX_SLOTS=x CODEX_SLOTS=0 CODEX_SLOTS=9223372036854775808 CODEX_WAIT=1m CODEX_WAIT=3601 CODEX_CHARTER=bogus CODEX_CHARTER= CODEX_CHARTER=adapter+process CODEX_CHARTER=process CODEX_CHARTER=all; do
  n=refuse-$(echo "$kv" | tr '=' '-')
  O=$T/out/$n.txt; stale "$O"
  run "$n" 1 "$O" "$kv"
  case $(first "$O") in "codex-review: NO VERDICT -- refused"*) ;; *) fail "$n: first line '$(first "$O")', want NO VERDICT -- refused" ;; esac
  has "$O" SENTINEL-7f3a && fail "$n: stale verdict survived"
  has "$O" "refused: " || fail "$n: out-file does not name the refusal"
  [ "$launched" -eq 0 ] || fail "$n: stub launched $launched times, want 0"
done
[ "$(rows)" = "$nrows" ] || fail "refusals: a refused request wrote a pass record row"
# Positive control for the knob refusals: valid values run.
run knobs-ok 0 "$T/out/knobs.txt" CODEX_BUDGET=86400 CODEX_SLOTS=1000 CODEX_WAIT=0
[ "$launched" -eq 1 ] || fail "knobs-ok: stub launched $launched times, want 1"
# No charter, no reviewer line: a pass without the charter may need to open it.
has "$T/log.prompt" "You are a constrained review pass" && fail "knobs-ok: the reviewer line rode a CODEX_NO_CHARTER=1 pass"

# --- the charter's parts (D-128, D-147): each value sends exactly its files, in order,
# and says so in the status line and the record. In the loop above, `process` and `all`
# refused beside run()'s CODEX_NO_CHARTER=1; here they run, the positive control. ---
for v in core:core+install+testinfra adapter:core+adapter+install+testinfra process:core+install+testinfra+process all:core+adapter+install+testinfra+process; do
  val=${v%%:*} parts=${v#*:}
  O=$T/out/parts-$val.txt; stale "$O"
  run "parts-$val" 0 "$O" CODEX_NO_CHARTER=0 CODEX_CHARTER=$val
  has "$O" "B($parts) " || fail "parts-$val: status line lacks B($parts): $(tail -1 "$O")"
  [ "$(lastrow 8)" = "$parts" ] || fail "parts-$val: record says charter '$(lastrow 8)', want $parts"
  a=0; p=0
  has "$T/log.prompt" "# Review charter: adapter GIVENs (full text)" && a=1
  has "$T/log.prompt" "# Review charter: process GIVENs (full text)" && p=1
  case $parts in *adapter*) [ $a = 1 ] || fail "parts-$val: the adapter file did not reach codex" ;; *) [ $a = 0 ] || fail "parts-$val: the adapter file reached codex unasked" ;; esac
  case $parts in *process) [ $p = 1 ] || fail "parts-$val: the process file did not reach codex" ;; *) [ $p = 0 ] || fail "parts-$val: the process file reached codex unasked" ;; esac
  prefix_is "parts-$val" "$parts"
  onstdin "parts-$val"
done

# --- a prompt over Linux's per-argument cap (#108, D-196): CI's all-parts prompt was
# 131,952 bytes and exited 126 on argv. On stdin it runs, and arrives byte for byte. ---
awk 'BEGIN { for (i = 0; i < 2200; i++) printf "line %04d of a prompt over MAX_ARG_STRLEN; 71 bytes, newline included.\n", i }' > "$T/big"
[ "$(wc -c < "$T/big")" -gt 131072 ] || fail "big: the fixture is $(wc -c < "$T/big") bytes, not over the cap"
O=$T/out/big.txt
PROMPT=$T/big; run big 0 "$O"; PROMPT=
[ "$launched" -eq 1 ] || fail "big: stub launched $launched times, want 1"
onstdin big
cmp -s "$T/big" "$T/log.prompt" || fail "big: the prompt codex read is not the prompt file"

# --- the code-area parts (D-158): CODEX_DIFF drops a part only when git names the diff's
# paths and none is in its area; everything else sends the part or refuses. Each case is
# a commit (or a working-tree change) in its own repository, so the paths are exactly
# known. The positive controls: one path in each area keeps that part (and the case with
# neither drops both, proving a dropped part is reachable at all). ---
D=$T/drepo; mkrepo "$D"
mkdir -p "$D/scripts/hooks" "$D/internal/store" "$D/internal/testguard" "$D/internal/cli" "$D/sub" "$D/docs"
for f in scripts/install.sh internal/store/x.go internal/testguard/w.go internal/cli/cli_test.go sub/n.txt README.md CLAUDE.md docs/USAGE.md; do echo v1 > "$D/$f"; done
printf '1. **A core GIVEN.**\n\n53. **An install stub.** (full text: part `install`)\n\n55. **A testinfra stub.** (full text: part `testinfra`)\n' > "$D/docs/review-charter.md"
git -C "$D" add -A && git -C "$D" commit -qm base
dcommit() { for f; do echo "v-$f-$(date +%s%N)" >> "$D/$f"; done; git -C "$D" add -A; git -C "$D" commit -qm "$*"; }
# diffcase <name> <want-parts> <CODEX_DIFF> [VAR=value ...]
diffcase() {
  _dn=$1 _dp=$2 _dd=$3; shift 3
  O=$T/out/diff-$_dn.txt; stale "$O"
  RUNDIR=${DRUN:-$D}; run "diff-$_dn" 0 "$O" CODEX_NO_CHARTER=0 "CODEX_DIFF=$_dd" "$@"; RUNDIR=
  has "$O" "B($_dp) " || fail "diff-$_dn: status line lacks B($_dp): $(tail -1 "$O")"
  want_core "${DRUN:-$D}" "$_dd"; CORE=$T/want.core
  prefix_is "diff-$_dn" "$_dp"; CORE=
  has "$T/stderr.diff-$_dn" "codex-review: CODEX_DIFF=$_dd:" || fail "diff-$_dn: no stderr line naming the pick"
}
# want_core <dir> <rev> — the core GIVENs that diff selects (D-250), from the selector fed
# the paths git names there: these cases pin the PARTS; the selection's own cases, with
# expectations written out by hand on a planted charter, are after the refusals below.
want_core() {
  ( cd "$1" && { git -c diff.relative=false diff --name-only -z --no-renames "$2" --
      git ls-files -z --others --exclude-standard --full-name -- "$(git rev-parse --show-toplevel)"; } > "$T/want.paths" &&
    python3 -I -B "$ROOT/scripts/charter-select.py" select "$ROOT/docs/review-charter.md" "$ROOT/scripts/charter-areas.tsv" \
      "$T/want.paths" "$2" > "$T/want.core" 2> /dev/null ) || cat "$ROOT/docs/review-charter.md" > "$T/want.core"
}
dcommit internal/store/x.go
diffcase none core HEAD~1..HEAD
diffcase none-adapter core+adapter HEAD~1..HEAD CODEX_CHARTER=adapter
dcommit scripts/install.sh
diffcase install core+install HEAD~1..HEAD
dcommit internal/testguard/w.go
diffcase testinfra core+testinfra HEAD~1..HEAD
diffcase both-range core+install+testinfra HEAD~3..HEAD CODEX_CHARTER=core
# The prose that restates these GIVENs is not in an area (D-158: it rests on the stubs).
dcommit README.md CLAUDE.md docs/USAGE.md
diffcase prose core HEAD~1..HEAD
# ...unless a changed line names the part's subject (Codex code pass's counterexamples).
echo 'Installation fails when the optional hook is missing.' >> "$D/README.md"; git -C "$D" commit -qam prose-install
diffcase prose-install core+install HEAD~1..HEAD
echo "The watchdog's hard deadline is the test timeout." >> "$D/CLAUDE.md"; git -C "$D" commit -qam prose-testinfra
diffcase prose-testinfra core+testinfra HEAD~1..HEAD
# A touched prose file with no changed line (a mode change) cannot say which part it
# touched, so both ride (mutation: dropping that arm sent neither).
chmod +x "$D/README.md"; git -C "$D" commit -qam prose-mode
diffcase prose-mode core+install+testinfra HEAD~1..HEAD
# A changed charter line carrying a part's mark is that stub edited: the part rides. A
# charter change elsewhere does not bring one (the control).
printf '\n2. **A new core GIVEN.**\n' >> "$D/docs/review-charter.md"; git -C "$D" commit -qam charter-core
diffcase charter-core core HEAD~1..HEAD
sed 's/An install stub/An install stub, edited/' "$D/docs/review-charter.md" > "$D/rc.tmp" && mv "$D/rc.tmp" "$D/docs/review-charter.md"; git -C "$D" commit -qam charter-install
diffcase charter-install core+install HEAD~1..HEAD
grep -v 'testinfra stub' "$D/docs/review-charter.md" > "$D/rc.tmp" && mv "$D/rc.tmp" "$D/docs/review-charter.md"; git -C "$D" commit -qam charter-testinfra-gone
diffcase charter-removed core+testinfra HEAD~1..HEAD
# The stub-line read survives a subdirectory cwd, forced color and a `-diff` attribute,
# each of which hid the edited stub (Codex code pass).
stubedit() { sed "s/An install stub[^.]*/An install stub, edited $1/" "$D/docs/review-charter.md" > "$D/rc.tmp" && mv "$D/rc.tmp" "$D/docs/review-charter.md"; git -C "$D" commit -qam "stub $1"; }
stubedit sub; DRUN=$D/sub; diffcase charter-subdir core+install HEAD~1..HEAD; DRUN=
git -C "$D" config color.diff always; git -C "$D" config color.ui always
stubedit color; diffcase charter-color core+install HEAD~1..HEAD
git -C "$D" config --unset color.diff; git -C "$D" config --unset color.ui
printf 'docs/review-charter.md -diff\n' > "$D/.gitattributes"; git -C "$D" add .gitattributes; git -C "$D" commit -qm attr
stubedit binary; diffcase charter-binary core+install HEAD~1..HEAD
git -C "$D" rm -q .gitattributes; git -C "$D" commit -qm unattr
# A submodule at an area's root: git names the gitlink by its bare path (Codex code pass).
# A gitlink written straight into the index, so no clone and no network.
E=$T/erepo; mkrepo "$E"; echo a > "$E/f"; git -C "$E" add f; git -C "$E" commit -qm one
git -C "$E" update-index --add --cacheinfo "160000,$(git -C "$E" rev-parse HEAD),internal/testguard"; git -C "$E" commit -qm link
# (`commit -a` would drop the gitlink: it has no directory in the working tree.)
echo b > "$E/f"; git -C "$E" add f; git -C "$E" commit -qm two
git -C "$E" update-index --cacheinfo "160000,$(git -C "$E" rev-parse HEAD),internal/testguard"; git -C "$E" commit -qm bump
DRUN=$E; diffcase gitlink core+testinfra HEAD~1..HEAD; DRUN=
# Every area path, one commit each: the list is the spec, so dropping a path from the
# script's area is a red here (Codex code pass: deleting update.go went unseen).
AREA_PATHS="install:scripts/install.sh install:scripts/uninstall.sh install:scripts/install-lock.sh install:scripts/wire-hooks.py \
  install:scripts/gate-hook.py install:scripts/install-skill.sh install:scripts/skill-dest.sh install:scripts/setup-clone.sh install:scripts/codex-gate-row.sh \
  install:scripts/check-install.sh install:scripts/check-uninstall.sh install:scripts/check-gate-line.sh \
  install:scripts/check-setup-clone.sh install:scripts/hooks/agent-model-gate.py install:internal/cli/update.go \
  install:internal/cli/update_test.go install:internal/cli/uninstall.go install:internal/cli/uninstall_test.go \
  install:internal/cli/browser_test.go install:docs/review-charter-install.md \
  testinfra:internal/testguard/testguard.go testinfra:internal/testguard/sub/x.go testinfra:internal/cli/cli_test.go \
  testinfra:internal/buddylist/main_test.go testinfra:internal/harness/ledger_test.go testinfra:internal/store/migrate_test.go \
  testinfra:cmd/buddy-adapter/hook_test.go testinfra:scripts/check-testguard.sh \
  testinfra:docs/review-charter-testinfra.md"
for ap in $AREA_PATHS; do
  mkdir -p "$D/$(dirname "${ap#*:}")"; dcommit "${ap#*:}"
  diffcase "area-$(printf '%s' "${ap#*:}" | tr -c 'A-Za-z0-9.' '_')" "core+${ap%%:*}" HEAD~1..HEAD
done
# The list above against the TREE: every file with a TestMain (GIVEN 55, D-220: each arms
# the watchdog) is a testinfra area path in it, so a TestMain added in a new package, and
# so in no area, is red here rather than reviewed against the stub alone. The per-path
# loop holds the script to the list; this holds the list to the tree. The declaration is
# check-testguard.sh's (`func /* entrypoint */ TestMain(` is legal Go: a literal
# `^func TestMain(` missed it, Codex code pass), read by git grep over tracked and
# untracked files, and any exit but match (0) or none (1) is red, never a shorter list.
# Controls: a planted repository whose scan must be exactly its two declarations (a
# commented and an untracked one, beside a method and a call), a scan git cannot run
# counting red, and the real scan must find cli_test.go's, so an empty scan is not a pass.
TM='^func([[:space:]]|/\*[^*]*\*/)+TestMain\('
testmains() { # <dir>: sets TMS to the *_test.go files under it declaring TestMain, space-separated
  # Not $(testmains): a fail inside a command substitution counts in a subshell, and is lost.
  TMS=$(cd "$1" && git grep --untracked -l -E "$TM" -- '*_test.go') || {
    _rc=$?; [ "$_rc" = 1 ] || fail "testmain scan in $1: git grep exited $_rc"; TMS=; }
  TMS=$(printf '%s' "$TMS" | tr '\n' ' ')
}
G=$T/tmscan; git init -q "$G"; mkdir -p "$G/a" "$G/b" "$G/c"
printf 'package a\nfunc /* entrypoint */ TestMain(m *testing.M) {}\n' > "$G/a/x_test.go"
printf 'package c\nfunc (s) TestMain(m *testing.M) {}\nfunc f() { TestMain(nil) }\n' > "$G/c/z_test.go"
git -C "$G" add a c
printf 'package b\nfunc TestMain(m *testing.M) {}\n' > "$G/b/y_test.go"
testmains "$G"
[ "$TMS" = "a/x_test.go b/y_test.go" ] || fail "testmain scan control: planted repo scanned as '$TMS', want a/x_test.go b/y_test.go"
# The error arm, armed: a directory git cannot grep (no repository; the ceiling keeps git
# from finding one above the temp dir) must cost exactly one failure, then is forgiven.
mkdir -p "$T/norepo"; _f0=$fails
# Exported and unset, not prefixed: before a function call sh may keep the assignment.
GIT_CEILING_DIRECTORIES=$T; export GIT_CEILING_DIRECTORIES
testmains "$T/norepo"
unset GIT_CEILING_DIRECTORIES
if [ "$fails" -eq $((_f0 + 1)) ]; then fails=$_f0; else fail "testmain scan control: a git grep that cannot run was not red"; fi
testmains "$ROOT"; tm=$TMS
case " $tm " in *" internal/cli/cli_test.go "*) ;; *) fail "testmain scan control: cli_test.go's TestMain not found (got: $tm)" ;; esac
for f in $tm; do
  case $f in internal/testguard/*) continue ;; esac # the package itself is in the area whole
  case " $AREA_PATHS " in *" testinfra:$f "*) ;; *) fail "testmain: $f has a TestMain and is no testinfra area path in codex-review.sh's list" ;; esac
done
# A rename's OLD end is a path in the area: --no-renames names both ends.
git -C "$D" mv scripts/install.sh sub/renamed.sh && git -C "$D" commit -qm rename
diffcase rename core+install HEAD~1..HEAD
# A single rev is that rev against the working tree: an uncommitted change counts, and so
# does an untracked new file (a new file in an area must not hide).
echo dirty >> "$D/internal/cli/cli_test.go"
diffcase worktree core+testinfra HEAD
git -C "$D" checkout -q -- internal/cli/cli_test.go
echo new > "$D/scripts/hooks/new.py"
echo dirty >> "$D/sub/n.txt"
diffcase untracked core+install HEAD
rm "$D/scripts/hooks/new.py"
diffcase tracked-only core HEAD
git -C "$D" checkout -q -- sub/n.txt
# Paths are the top's, whatever the cwd and the repository's diff.relative: run from sub/
# with diff.relative=true, a change outside sub/ is still seen.
git -C "$D" config diff.relative true
dcommit internal/testguard/w.go
DRUN=$D/sub; diffcase relative core+testinfra HEAD~1..HEAD; DRUN=
git -C "$D" config --unset diff.relative
# Refusals: before any run, nothing launched, the out-file names the refusal, and a
# leading-dash value writes no file (git would take --output=<file> as an option).
for kv in CODEX_DIFF= CODEX_DIFF=--output=$T/injected CODEX_DIFF=no-such-rev CODEX_DIFF=HEAD..HEAD; do
  n=refuse-diff-$(printf '%s' "${kv#CODEX_DIFF=}" | tr -c 'A-Za-z0-9.' '_')
  O=$T/out/$n.txt; stale "$O"
  RUNDIR=$D; run "$n" 1 "$O" CODEX_NO_CHARTER=0 "$kv"; RUNDIR=
  has "$O" "refused: " || fail "$n: out-file does not name the refusal"
  has "$O" "refused: CODEX_DIFF with CODEX_NO_CHARTER" && fail "$n: refused for the wrong reason"
  [ "$launched" -eq 0 ] || fail "$n: stub launched $launched times, want 0"
done
[ ! -e "$T/injected" ] || fail "refuse-diff: a leading-dash CODEX_DIFF reached git as an option and wrote a file"
O=$T/out/refuse-diff-nocharter.txt; stale "$O"
RUNDIR=$D; run refuse-diff-nocharter 1 "$O" CODEX_DIFF=HEAD~1..HEAD; RUNDIR=
has "$O" "refused: CODEX_DIFF with CODEX_NO_CHARTER=1" || fail "refuse-diff-nocharter: out-file does not name the refusal"
mkdir -p "$T/nogit2"
O=$T/out/refuse-diff-nogit.txt; stale "$O"
RUNDIR=$T/nogit2; run refuse-diff-nogit 1 "$O" CODEX_NO_CHARTER=0 CODEX_DIFF=HEAD; RUNDIR=
has "$O" "refused: CODEX_DIFF outside a git checkout" || fail "refuse-diff-nogit: out-file does not name the refusal"

# --- the reviewed range (#191): fields 19 base and 20 tree, the ids git resolves
# CODEX_DIFF to before codex runs, `-` where there is no one answer. Each case writes one
# row to $D's own record. The ok case above is the no-CODEX_DIFF control (`- -`). ---
DREC=$D/.git/codex-passes.tsv
drange() { tail -1 "$DREC" | awk -F '\t' '{ print NF, $19, $20 }'; }
rid() { git -C "$D" rev-parse --verify "$1"; }
# rangecase <name> <CODEX_DIFF> <want-base> <want-tree> [VAR=value ...]
rangecase() {
  _rn=$1 _rd=$2 _rb=$3 _rt=$4; shift 4
  _r0=$(grep -c . "$DREC" 2> /dev/null || true)
  RUNDIR=${DRUN:-$D}; run "range-$_rn" 0 "$T/out/range-$_rn.txt" CODEX_NO_CHARTER=0 "CODEX_DIFF=$_rd" "$@"; RUNDIR=
  [ "$(grep -c . "$DREC")" = $((${_r0:-0} + 1)) ] || fail "range-$_rn: the pass wrote no row"
  [ "$(drange)" = "21 $_rb $_rt" ] || fail "range-$_rn: the row's field count and range are '$(drange)', want '21 $_rb $_rt'"
}
dcommit sub/n.txt; dcommit sub/n.txt
rangecase two-dot HEAD~1..HEAD "$(rid HEAD~1)" "$(rid 'HEAD^{tree}')"
rangecase three-dot HEAD~2...HEAD "$(rid HEAD~2)" "$(rid 'HEAD^{tree}')"
# A left end that is not the merge base: the base is the merge base (Codex code pass:
# the linear case above cannot tell the two apart).
_side=$(git -C "$D" commit-tree -p HEAD~1 -m side 'HEAD~1^{tree}')
rangecase three-dot-side "$_side...HEAD" "$(rid HEAD~1)" "$(rid 'HEAD^{tree}')"
rangecase bang 'HEAD^!' "$(rid HEAD~1)" "$(rid 'HEAD^{tree}')"
rangecase open-end HEAD~1.. "$(rid HEAD~1)" "$(rid 'HEAD^{tree}')"
# A tip that is not HEAD: that tip's tree, not the checkout's (control for the above).
rangecase old-tip HEAD~2..HEAD~1 "$(rid HEAD~2)" "$(rid 'HEAD~1^{tree}')"
# An annotated tag is peeled: the base is its commit, never the tag object.
git -C "$D" tag -a -m t rtag HEAD~1
[ "$(rid rtag)" != "$(rid HEAD~1)" ] || fail "range-tag: the tag is not an object of its own (the case tests nothing)"
rangecase tag rtag..HEAD "$(rid HEAD~1)" "$(rid 'HEAD^{tree}')"
# <rev> against the working tree: HEAD's tree when the tree is HEAD's, a stat-only touch
# included; a tracked change (staged or not) or an untracked file is `-`, the base kept.
rangecase wt-clean HEAD~1 "$(rid HEAD~1)" "$(rid 'HEAD^{tree}')"
touch -t 200001010000 "$D/sub/n.txt"
rangecase wt-touched HEAD~1 "$(rid HEAD~1)" "$(rid 'HEAD^{tree}')"
echo dirty >> "$D/sub/n.txt"
rangecase wt-dirty HEAD~1 "$(rid HEAD~1)" -
git -C "$D" add sub/n.txt
rangecase wt-staged HEAD~1 "$(rid HEAD~1)" -
git -C "$D" reset -q --hard HEAD
echo u > "$D/sub/untracked.txt"
rangecase wt-untracked HEAD~1 "$(rid HEAD~1)" -
rm "$D/sub/untracked.txt"
# An edit under assume-unchanged (or skip-worktree) is one `git diff` does not see, but
# codex reads it: `-` (Codex code pass).
git -C "$D" update-index --assume-unchanged sub/n.txt; echo hidden >> "$D/sub/n.txt"
[ -z "$(git -C "$D" diff --name-only HEAD)" ] || fail "range-assumed: git diff sees the hidden edit (the case tests nothing)"
rangecase wt-assumed HEAD~1 "$(rid HEAD~1)" -
git -C "$D" update-index --no-assume-unchanged sub/n.txt; git -C "$D" checkout -q -- sub/n.txt
git -C "$D" update-index --skip-worktree sub/n.txt
rangecase wt-skip HEAD~1 "$(rid HEAD~1)" -
git -C "$D" update-index --no-skip-worktree sub/n.txt
# ...seen from a subdirectory under diff.relative=true, a change outside it included.
git -C "$D" config diff.relative true; echo dirty >> "$D/README.md"
DRUN=$D/sub; rangecase wt-relative HEAD~1 "$(rid HEAD~1)" -; DRUN=
git -C "$D" config --unset diff.relative; git -C "$D" checkout -q -- README.md
DRUN=$D/sub; rangecase wt-subdir-clean HEAD~1 "$(rid HEAD~1)" "$(rid 'HEAD^{tree}')"; DRUN=
# Resolved BEFORE codex runs: the stub commits mid-pass and the row names the range as it
# stood at the start (resolving at record time names the moved branch).
_mb=$(rid HEAD~1) _mt=$(rid 'HEAD^{tree}')
rangecase moved HEAD~1..HEAD "$_mb" "$_mt" STUB_MODE=commit
[ "$(git -C "$D" log -1 --format=%s)" = moved-mid-pass ] || fail "range-moved: the stub did not commit (the case tests nothing)"
# Two merge bases (a criss-cross): git warns and picks one; the row's base is `-`, its
# tip still the tree. In a repository of its own, so $D's history stays linear.
X=$T/xrepo; mkrepo "$X"; echo 0 > "$X/f"; git -C "$X" add f; git -C "$X" commit -qm c0
git -C "$X" branch -q y; git -C "$X" checkout -qb x
echo 1 > "$X/a"; git -C "$X" add a; git -C "$X" commit -qm c1
git -C "$X" checkout -q y; echo 2 > "$X/b"; git -C "$X" add b; git -C "$X" commit -qm c2
git -C "$X" checkout -q x; git -C "$X" merge -q --no-edit y; git -C "$X" checkout -q y; git -C "$X" merge -q --no-edit x~1
echo 3 > "$X/c"; git -C "$X" add c; git -C "$X" commit -qm c3
[ "$(git -C "$X" merge-base --all x y | grep -c .)" = 2 ] || fail "range-crisscross: x and y do not have two merge bases (the case tests nothing)"
_xt=$(git -C "$X" rev-parse 'y^{tree}')
_sv=$DREC; DREC=$X/.git/codex-passes.tsv; DRUN=$X; rangecase crisscross x...y - "$_xt"; DRUN=; DREC=$_sv
# A git whose answer is not a word (a wrapper, a format to come) is recorded as `other`,
# never as its text: the row's word rule holds the new fields too.
mkdir -p "$T/gitbin"; _rg=$(command -v git)
printf '#!/bin/sh\ncase "$*" in *"^{tree}"*|*"^{commit}"*) printf "id with spaces CANARYrg91\\n"; exit 0 ;; esac\nexec "%s" "$@"\n' "$_rg" > "$T/gitbin/git"; chmod +x "$T/gitbin/git"
rangecase hostile HEAD~1..HEAD other other "PATH=$T/gitbin:$T/bin:$PATH"
grep -q CANARYrg91 "$DREC" && fail "range-hostile: a planted value reached the pass record"

# --- the core GIVENs a named diff selects (D-250, #171), on a planted charter and table:
# a copy of the script whose ../docs and table are the fixture's, so every expectation is
# written here by hand. GIVEN 1 is area alpha, 2 beta (and src/c by fallback), 3 has no
# row, 4 is `all`, 5 names an area no row defines, 6 is beta and names D-901. full_is /
# stub_is read the prompt itself: a GIVEN's detail sentence is its full text, its
# `(stub)` line the stub. Every case is beside a control that stubs what it sends whole,
# so "it sent everything" cannot pass for "the rule held" (an unarmed selection would). ---
F=$T/fx; mkdir -p "$F/scripts" "$F/docs"
cp "$ROOT/scripts/codex-review.sh" "$ROOT/scripts/ascii-fold.py" "$ROOT/scripts/charter-select.py" "$F/scripts/"
for _pt in adapter install testinfra process; do cp "$ROOT/docs/review-charter-$_pt.md" "$F/docs/"; done
cat > "$F/docs/review-charter.md" <<'CHARTER'
# Review charter

A planted head.

## Settled decisions (GIVENs)

1. **Alpha rule.** Alpha detail one,
   wrapped. Glob alpha was cut. Do not propose them. **Bold alpha rule.**
   See D-902.

2. **Beta rule.** Beta detail two. Never beta-y.

3. **Untabled rule.** Untabled detail three.

4. **Always rule.** Always detail four.

5. **Undefined-area rule.** Undefined detail five.

6. **Dnum rule (D-901).** Dnum detail six, a long one.

## Environment facts (measured, do not re-derive)

- A planted fact.
CHARTER
printf '# planted\narea\talpha\tsrc/a/*\narea\tbeta\tsrc/b/*\narea\tquiet\tdoc/*\tdocs/review-charter.md\nfallback\tsrc/c/*\tbeta\ngiven\t1\talpha\t# why\ngiven\t2\tbeta\ngiven\t4\tall\ngiven\t5\talpha\tnosuch\ngiven\t6\tbeta\n' > "$F/scripts/charter-areas.tsv"
cp "$F/scripts/charter-areas.tsv" "$T/areas.good"
S=$T/srepo; mkrepo "$S"; mkdir -p "$S/src/a" "$S/src/b" "$S/src/c" "$S/doc" "$S/other" "$S/docs"
for f in src/a/x src/b/y src/c/z doc/d other/o; do echo v1 > "$S/$f"; done
cp "$F/docs/review-charter.md" "$S/docs/review-charter.md"
git -C "$S" add -A && git -C "$S" commit -qm base
scommit() { for f; do echo "v-$f-$(date +%s%N)" >> "$S/$f"; done; git -C "$S" add -A; git -C "$S" commit -qm "$*"; }
# selcase <name> <CODEX_DIFF|-> [VAR=value ...] — runs the planted script from $S
selcase() {
  _sn=$1 _sd=$2; shift 2
  O=$T/out/sel-$_sn.txt; stale "$O"
  if [ "$_sd" = - ]; then set -- "$@"; else set -- "CODEX_DIFF=$_sd" "$@"; fi
  _sv=$SCRIPT; SCRIPT=$F/scripts/codex-review.sh; RUNDIR=$S; run "sel-$_sn" 0 "$O" CODEX_NO_CHARTER=0 "$@"; RUNDIR=; SCRIPT=$_sv
}
# (`if`, not `&&`: a false test ending a function's last command would end the check.)
full_is() { for _g; do has "$T/log.prompt" "$(detail_of "$_g")" || fail "sel-$_sn: GIVEN $_g is not in full"; if stubline "$_g"; then fail "sel-$_sn: GIVEN $_g is a stub and in full"; fi; done; }
stub_is() { for _g; do if has "$T/log.prompt" "$(detail_of "$_g")"; then fail "sel-$_sn: GIVEN $_g's full text was sent"; fi; stubline "$_g" || fail "sel-$_sn: GIVEN $_g has no one-line stub"; done; }
detail_of() { case $1 in 1) echo 'Alpha detail one' ;; 2) echo 'Beta detail two' ;; 3) echo 'Untabled detail three' ;; 4) echo 'Always detail four' ;; 5) echo 'Undefined detail five' ;; 6) echo 'Dnum detail six' ;; esac; }
# A stub keeps the rule and its fences on its one line: GIVEN 1's `Do not propose them`
# with the sentence naming "them", its second bold rule and the D-number in its text; 2's
# `Never` sentence; 6's D-number from its lead, not repeated.
stubline() { case $1 in
  1) grep -qxF '1. **Alpha rule.** Glob alpha was cut. Do not propose them. **Bold alpha rule.** (D-902) (stub)' "$T/log.prompt" ;;
  2) grep -qxF '2. **Beta rule.** Never beta-y. (stub)' "$T/log.prompt" ;;
  6) grep -qxF '6. **Dnum rule (D-901).** (stub)' "$T/log.prompt" ;;
  *) grep -q "^$1\. .*(stub)\$" "$T/log.prompt" ;;
esac; }
whole_core() { # the prompt's core is the planted charter byte for byte (nothing stubbed)
  python3 -I -B "$ROOT/scripts/ascii-fold.py" < "$F/docs/review-charter.md" > "$T/want.whole"
  head -c "$(wc -c < "$T/want.whole")" "$T/log.prompt" | cmp -s - "$T/want.whole" || fail "sel-$_sn: the core is not the whole charter"
}
# A diff in alpha: 1 full, 2 and 6 stubbed (the control), 3 (no row), 4 (`all`) and 5 (an
# undefined area) full; the stub note rides once; the stderr line counts it.
scommit src/a/x; selcase alpha HEAD~1..HEAD
full_is 1 3 4 5; stub_is 2 6
[ "$(grep -c 'GIVENs below end `(stub)`' "$T/log.prompt")" = 1 ] || fail "sel-alpha: the stub note is not in the prompt once"
has "$T/stderr.sel-alpha" "codex-review: 4 of 6 core GIVENs in full, 2 stubbed; areas: alpha" || fail "sel-alpha: no stderr line counting the selection"
# Beta, the control for alpha: the same rules the other way round.
scommit src/b/y; selcase beta HEAD~1..HEAD
full_is 2 3 4 5 6; stub_is 1
# A fallback: src/c is in no area, and its fallback row puts it in beta.
scommit src/c/z; selcase fallback HEAD~1..HEAD
full_is 2 6; stub_is 1
# A diff that selects nothing: doc/ is an area no GIVEN names, so every tabled GIVEN with a
# defined area is stubbed; 3 (no row: the GIVEN missing from the table), 4 and 5 still full.
scommit doc/d; selcase nothing HEAD~1..HEAD
full_is 3 4 5; stub_is 1 2 6
# ...and with GIVEN 1's row removed, 1 rides in full beside 2 still stubbed.
grep -v '^given	1	' "$T/areas.good" > "$F/scripts/charter-areas.tsv"
selcase untabled HEAD~1..HEAD
full_is 1 3; stub_is 2 6
cp "$T/areas.good" "$F/scripts/charter-areas.tsv"
# A path in no area and under no fallback sends EVERY GIVEN, the charter byte for byte.
scommit other/o; selcase unmapped HEAD~1..HEAD
full_is 1 2 6; whole_core
# No CODEX_DIFF: no selection, the whole charter (control: `nothing` above stubbed three).
selcase unset -
full_is 1 2 6; whole_core
# An unreadable CODEX_DIFF stops before any charter is sent (D-158's refusal, kept): never
# a stubbed pass. Its control is every case above, which read theirs.
O=$T/out/sel-unreadable.txt; stale "$O"
_sv=$SCRIPT; SCRIPT=$F/scripts/codex-review.sh; RUNDIR=$S; run sel-unreadable 1 "$O" CODEX_NO_CHARTER=0 CODEX_DIFF=no-such-rev; RUNDIR=; SCRIPT=$_sv
has "$O" "refused: CODEX_DIFF is not a diff git can read" || fail "sel-unreadable: out-file does not name the refusal"
[ "$launched" -eq 0 ] || fail "sel-unreadable: stub launched $launched times, want 0"
# A changed line inside a GIVEN of the charter under review brings that GIVEN whole: its
# numbered line (2) and, the other's control, a continuation line (1), which a hunk read
# without the whole GIVEN around it could not place (Codex code pass).
sed 's/Beta detail two/Beta detail two, edited/' "$S/docs/review-charter.md" > "$S/rc.tmp" && mv "$S/rc.tmp" "$S/docs/review-charter.md"
git -C "$S" commit -qam charter-beta; selcase charter HEAD~1..HEAD
full_is 2; stub_is 1 6
sed 's/Glob alpha was cut/Glob alpha was cut, edited/' "$S/docs/review-charter.md" > "$S/rc.tmp" && mv "$S/rc.tmp" "$S/docs/review-charter.md"
git -C "$S" commit -qam charter-alpha; selcase charter-continued HEAD~1..HEAD
full_is 1; stub_is 2 6
# A changed line naming a D-number brings every GIVEN that cites it (6 names D-901): added,
# removed, and in a line that reads like a diff header (`++ D-901` is `+++ D-901` in the
# diff; Codex code pass).
echo 'amends D-901' >> "$S/doc/d"; git -C "$S" commit -qam dnum; selcase dnum HEAD~1..HEAD
full_is 6; stub_is 1 2
grep -v 'D-901' "$S/doc/d" > "$S/d.tmp" && mv "$S/d.tmp" "$S/doc/d"; git -C "$S" commit -qam dnum-gone; selcase dnum-removed HEAD~1..HEAD
full_is 6; stub_is 1 2
echo '++ D-901' >> "$S/doc/d"; git -C "$S" commit -qam dnum-header; selcase dnum-header HEAD~1..HEAD
full_is 6; stub_is 1 2
# An untracked file's text counts as changed lines (its path already does, D-158); the
# control is the same tracked change with the file gone.
echo 'see D-901' > "$S/doc/new"; echo more >> "$S/doc/d"; selcase dnum-untracked HEAD
full_is 6; stub_is 1 2
rm "$S/doc/new"; selcase dnum-untracked-gone HEAD
stub_is 1 2 6
git -C "$S" checkout -q -- doc/d
# A fault in the selector (a table line that parses as nothing) sends the whole charter
# and says so; the control is `nothing`, the same diff with a good table.
printf 'bogus\trow\n' >> "$F/scripts/charter-areas.tsv"
scommit doc/d; selcase fault HEAD~1..HEAD
full_is 1 2 6; whole_core
has "$T/stderr.sel-fault" "every one rides in full (D-250)" || fail "sel-fault: no stderr line naming the fallback"
# A fallback into an area no row defines is a fault too, not a path in no GIVEN's area
# (Codex code pass: src/c would have stubbed 2 and 6); the control is `fallback` above.
sed 's/fallback	src\/c\/\*	beta/fallback	src\/c\/*	nosuch/' "$T/areas.good" > "$F/scripts/charter-areas.tsv"
grep -q 'fallback	src/c/\*	nosuch' "$F/scripts/charter-areas.tsv" || fail "sel-badfallback: the planted table was not rewritten"
scommit src/c/z; selcase badfallback HEAD~1..HEAD
full_is 1 2 6; whole_core
cp "$T/areas.good" "$F/scripts/charter-areas.tsv"
# The real table against the real charter: every row names a GIVEN it has and areas it
# defines (charter-select.py check, also run by check-charter.sh).
python3 -I -B "$ROOT/scripts/charter-select.py" check "$ROOT/docs/review-charter.md" "$ROOT/scripts/charter-areas.tsv" > "$T/selcheck.out" 2>&1 ||
  fail "charter-areas.tsv: $(head -3 "$T/selcheck.out" | tr '\n' ' ')"

# A missing prompt, after the out-file is armed.
O=$T/out/noprompt.txt; stale "$O"
PROMPT=$T/absent; run noprompt 1 "$O"; PROMPT=
case $(first "$O") in "codex-review: NO VERDICT -- refused"*) ;; *) fail "noprompt: first line '$(first "$O")'" ;; esac

# --- a missing out-file directory refuses BEFORE the run ---
run nodir 1 "$T/out/missing/dir/v.txt"
[ "$launched" -eq 0 ] || fail "nodir: stub launched $launched times, want 0 (the run would be lost)"
[ ! -e "$T/out/missing" ] || fail "nodir: the directory was created"
has "$T/stderr.nodir" "refused: missing out-file directory" || fail "nodir: stderr does not name the refusal"

# --- the watchdog: 124, NO VERDICT, the partial transcript kept ---
O=$T/out/slow.txt; stale "$O"
run slow 124 "$O" STUB_MODE=slow CODEX_BUDGET=1
case $(first "$O") in "codex-review: NO VERDICT -- the 1s watchdog fired"*) ;; *) fail "slow: first line '$(first "$O")'" ;; esac
has "$O.transcript" "OpenAI Codex" || fail "slow: the partial transcript was not kept"
has "$O" "codex-review: status rc=124" || fail "slow: no status line"

# --- the arming itself: a run killed mid-pass leaves NO VERDICT, not the old file ---
# Every other case overwrites the out-file at its end, so only a run that never reaches
# its end shows the line written before it ran.
O=$T/out/killed.txt; stale "$O"; : > "$T/log"
( cd "$T/repo" && exec env $CLEAN PATH="$T/bin:$PATH" STUB_LOG="$T/log" STUB_MODE=slow CODEX_HOME="$T/codexhome" CODEX_SLOTS=1000 CODEX_NO_CHARTER=1 CODEX_BUDGET=60 \
  sh "$SCRIPT" "$T/prompt" "$O" > /dev/null 2>&1 ) &
K=$!
i=0; until grep -q launched "$T/log" 2>/dev/null; do i=$((i + 1)); [ $i -lt 100 ] || break; sleep 0.1; done
kill -9 "$K" 2>/dev/null || true; wait "$K" 2>/dev/null || true
[ -s "$T/log.pid" ] && kill "$(cat "$T/log.pid")" 2>/dev/null || true
case $(first "$O") in "codex-review: NO VERDICT -- this pass has not finished"*) ;; *) fail "killed: first line '$(first "$O")', want the armed NO VERDICT" ;; esac
case $(first "$O.transcript") in "codex-review: NO VERDICT -- this pass has not finished"*) ;; *) fail "killed: transcript not armed" ;; esac
grep -q launched "$T/log" || fail "killed: the stub never launched (the case tests nothing)"

# --- a signal to the wrapper ends codex too (#128) ---
# codex runs in its own process group, so ^C (INT to the terminal's group: sh and perl),
# a hangup or a harness's TERM once killed perl alone and left codex running, reparented,
# with no deadline (reproduced here on 6fb58ac: the stub survived every case). The
# wrapper starts in a group of its own with INT at its default, as at a terminal (a
# background job of this sh starts with INT ignored). Control: the stub is alive at the
# signal, so a stub already gone cannot pass. And TERM to perl ALONE (a harness that
# kills one pid): codex ends, and the wrapper, still running, reports codex's 143.
# STUB_MODE=park sleeps 120 s, past any pause a loaded machine adds before the signal
# (Codex code pass: `slow`'s 10 s could end the stub first and fail a correct tree).
# sigstop <name> <signal> <want-rc> <group|perl>
sigstop() {
  _n=$1 _s=$2 _want=$3 _to=$4 O=$T/out/$1.txt; stale "$O"; : > "$T/log"; rm -f "$T/log.pid"
  ( cd "$T/repo" && exec perl -e '$SIG{INT} = "DEFAULT"; setpgrp(0, 0); exec @ARGV or exit 127' env $CLEAN PATH="$T/bin:$PATH" STUB_LOG="$T/log" STUB_MODE=park CODEX_HOME="$T/codexhome" CODEX_SLOTS=1000 CODEX_NO_CHARTER=1 CODEX_BUDGET=300 \
    sh "$SCRIPT" "$T/prompt" "$O" > "$T/stdout.$_n" 2> "$T/stderr.$_n" ) &
  K=$!
  i=0; until [ -s "$T/log.pid" ]; do i=$((i + 1)); [ $i -lt 100 ] || break; sleep 0.1; done
  _c=$(cat "$T/log.pid" 2>/dev/null || true)
  if [ -z "$_c" ] || ! kill -0 "$_c" 2>/dev/null; then
    fail "$_n: the stub was not running when the signal was due (the case tests nothing)"; kill -KILL -"$K" 2>/dev/null || true; wait "$K" 2>/dev/null || true; return 0
  fi
  if [ "$_to" = perl ]; then _k=$(LC_ALL=C ps -o ppid= -p "$_c" | tr -d ' '); else _k=-$K; fi
  kill -"$_s" "$_k" 2>/dev/null || fail "$_n: the $_s could not be sent to $_k"
  _rc=0; wait "$K" || _rc=$?
  i=0; while kill -0 "$_c" 2>/dev/null && [ $i -lt 30 ]; do i=$((i + 1)); sleep 0.1; done
  if kill -0 "$_c" 2>/dev/null; then
    fail "$_n: codex (stub pid $_c) outlived the wrapper's $_s (ppid $(LC_ALL=C ps -o ppid= -p "$_c" | tr -d ' '))"; kill -KILL "$_c" 2>/dev/null || true
  fi
  [ "$_rc" -eq "$_want" ] || fail "$_n: the wrapper exited $_rc after $_s, want $_want (stderr: $(head -3 "$T/stderr.$_n" | tr '\n' ' '))"
}
for _sg in INT:130 HUP:129 TERM:143; do
  sigstop "sig-${_sg%:*}" "${_sg%:*}" "${_sg#*:}" group
  # Stopped before its end: the armed line stands, never a verdict read from a $TMP gone.
  case $(first "$O") in "codex-review: NO VERDICT -- this pass has not finished"*) ;; *) fail "sig-${_sg%:*}: first line '$(first "$O")', want the armed NO VERDICT" ;; esac
done
sigstop sig-perl TERM 143 perl
case $(first "$O") in "codex-review: NO VERDICT -- codex exited 143"*) ;; *) fail "sig-perl: first line '$(first "$O")', want codex's 143 reported" ;; esac

# --- an out-file writable in a directory that is not: the result is still published ---
mkdir "$T/ro"; O=$T/ro/v.txt; stale "$O"; chmod a-w "$T/ro"
run rodir 0 "$O"
[ "$(first "$O")" = "REPLY: one finding. model: gpt-6.3-astra" ] || fail "rodir: first line '$(first "$O")', want the reply"
chmod u+w "$T/ro"

# --- the record holds no value that could break a row: a model name with a tab and a
# session id with spaces become `other`, and the row keeps its 21 fields ---
run hostile 0 "$T/out/hostile.txt" "CODEX_MODEL=gpt	CANARYzq7x" "CODEX_EFFORT=hi	CANARYzq7x" "STUB_SESSION=a b CANARYzq7x"
[ "$(lastrow 5 6 14)" = "other other other" ] || fail "hostile: model/effort/session fields are '$(lastrow 5 6 14)', want 'other other other'"
# `-n` passes the character test and must still be printed (echo would print nothing).
run dashn 0 "$T/out/dashn.txt" CODEX_MODEL=-n STUB_SESSION=-n
[ "$(lastrow 5 14)" = "-n -n" ] || fail "dashn: model/session fields are '$(lastrow 5 14)', want '-n -n'"
[ "$(tail -1 "$REC" | awk -F '\t' '{ print NF }')" = 21 ] || fail "hostile: the row does not have 21 fields"
grep -q CANARYzq7x "$REC" && fail "hostile: a planted value reached the pass record"
# --- not in a git checkout: no row, a stderr note, the verdict unchanged ---
mkdir "$T/nogit"; n0=$(rows)
RUNDIR=$T/nogit; run nogit 0 "$T/out/nogit.txt"; RUNDIR=
[ "$(rows)" = "$n0" ] || fail "nogit: a row was written from outside a checkout"
has "$T/stderr.nogit" "no pass record (not in a git checkout)" || fail "nogit: no stderr note"
[ "$(first "$T/out/nogit.txt")" = "REPLY: one finding. model: gpt-6.3-astra" ] || fail "nogit: the verdict was not published"
# --- a record that cannot be written: a stderr note, the verdict and exit unchanged ---
mv "$REC" "$T/rec.saved"; mkdir "$REC"
run recfail 0 "$T/out/recfail.txt"
has "$T/stderr.recfail" "the pass record could not be written" || fail "recfail: no stderr note"
[ "$(first "$T/out/recfail.txt")" = "REPLY: one finding. model: gpt-6.3-astra" ] || fail "recfail: the verdict was not published"
rmdir "$REC"; mv "$T/rec.saved" "$REC"
# --- a killed run's tokens are not read: a prompt carrying a footer of its own ---
printf 'tokens used\n999999\n' > "$T/fakefoot"
PROMPT=$T/fakefoot; run fakefoot 124 "$T/out/fakefoot.txt" STUB_MODE=slow CODEX_BUDGET=1; PROMPT=
[ "$(lastrow 2 11 15 16 17 18)" = "124 - - - - -" ] || fail "fakefoot: a killed run recorded tokens '$(lastrow 11 15 16 17 18)' from its prompt"
has "$T/out/fakefoot.txt" "recorded=none " || fail "fakefoot: a killed run's status line does not say recorded=none"
has "$T/stderr.fakefoot" "no recorded service tier (the rollout was not read" || fail "fakefoot: no stderr note that the rollout was not read"

# --- the token split (#155): read only when exactly one uncompressed rollout names the
# session and its last total agrees with the footer; else `-` (never zero), a stderr
# note, and the verdict and exit unchanged. The ok case above is the positive control:
# the same stub's rollout is read there. ---
# `other`: a session id word() rewrites, and a rollout named `other` there to be found.
for m in none disagree two nousage compressed nulllast other; do
  O=$T/out/split-$m.txt
  _s=; [ $m != other ] || _s="STUB_SESSION=bad session"
  run "split-$m" 0 "$O" STUB_ROLLOUT=$m ${_s:+"$_s"}
  [ "$(lastrow 11 15 16 17 18)" = "12345 - - - -" ] || fail "split-$m: the row's tokens and split are '$(lastrow 11 15 16 17 18)', want '12345 - - - -'"
  # #209: the tier is read from the one rollout of this session whether or not its usage
  # agrees; no such rollout, no tier.
  case $m in disagree | nousage | nulllast) _wt=default ;; *) _wt=- ;; esac
  [ "$(lastrow 21)" = "$_wt" ] || fail "split-$m: the recorded tier field is '$(lastrow 21)', want $_wt"
  [ $m != other ] || [ -f "$T/codexhome/sessions/2026/11/30/rollout-2026-11-30T00-00-00-other.jsonl" ] || fail "split-other: no rollout named other was planted (the case tests nothing)"
  [ $m = other ] || has "$T/stderr.split-$m" "no token split in the pass record" || fail "split-$m: no stderr note"
  [ "$(first "$O")" = "REPLY: one finding. model: gpt-6.3-astra" ] || fail "split-$m: the verdict changed: '$(first "$O")'"
done
# CODEX_HOME unset: the rollout is read from $HOME/.codex, where codex writes it.
RUN_CODEX_HOME=; run split-home 0 "$T/out/split-home.txt" HOME="$T/home"; unset RUN_CODEX_HOME
[ -d "$T/home/.codex/sessions" ] || fail "split-home: the stub wrote no rollout under HOME (the case tests nothing)"
[ "$(lastrow 15 16 17 18)" = "40000 30000 2345 1000" ] || fail "split-home: the token split is '$(lastrow 15 16 17 18)', want it read from \$HOME/.codex"
# HOME and CODEX_HOME both unset: nothing to read, and under the script's set -u the
# verdict is still published and the row still written (an unguarded $HOME ended it).
O=$T/out/split-nohome.txt; stale "$O"; n0=$(rows)
( cd "$T/repo" && env -u HOME $CLEAN PATH="$T/bin:$PATH" STUB_LOG="$T/log" CODEX_SLOTS=1000 CODEX_NO_CHARTER=1 sh "$SCRIPT" "$T/prompt" "$O" > /dev/null 2> "$T/stderr.split-nohome" ) ||
  fail "split-nohome: exit $? (stderr: $(head -3 "$T/stderr.split-nohome" | tr '\n' ' '))"
[ "$(first "$O")" = "REPLY: one finding. model: gpt-6.3-astra" ] || fail "split-nohome: the verdict was not published: '$(first "$O")'"
[ "$(rows)" = $((n0 + 1)) ] && [ "$(lastrow 11 15 16 17 18)" = "12345 - - - -" ] || fail "split-nohome: the row is '$(lastrow 11 15 16 17 18)', want '12345 - - - -'"
has "$O" "recorded=none " || fail "split-nohome: the status line does not say recorded=none"
has "$T/stderr.split-nohome" "no recorded service tier (the rollout was not read" || fail "split-nohome: no stderr note that the rollout was not read"

# --- codex ran but gave no reply: exit 3; codex failed: its own code ---
O=$T/out/noreply.txt; stale "$O"
run noreply 3 "$O" STUB_MODE=noreply
case $(first "$O") in "codex-review: NO VERDICT -- codex exited 0 but wrote no reply"*) ;; *) fail "noreply: first line '$(first "$O")'" ;; esac
O=$T/out/fail.txt; stale "$O"
run fail 1 "$O" STUB_MODE=fail
case $(first "$O") in "codex-review: NO VERDICT -- codex exited 1"*) ;; *) fail "fail: first line '$(first "$O")'" ;; esac
[ "$launched" -eq 1 ] || fail "fail: stub launched $launched times, want 1 (a refusal would also exit 1)"

if [ "$fails" -ne 0 ]; then
  echo "check-codex-review: RED ($fails failure(s))" >&2
  exit 1
fi
echo "check-codex-review: GREEN (ok + reviewer line + pass record, no-out, 9 default tiers by date + override (D-269), 5 header mismatches (2 of the approval pin, D-272) + quoted header + no model line, fold, busy 75, default 8 slots, 15 knob refusals + control, 4 charter parts on stdin, a prompt over 128 KiB, 21 CODEX_DIFF picks + 28 area paths + every TestMain listed + 6 refusals, 17 core selections (D-250) + the real table, killed mid-run, INT + HUP + TERM to the group and TERM to perl end codex, read-only dir, missing prompt, missing dir, watchdog 124, no reply 3, codex failure, hostile record values, -n, no git, 19 reviewed ranges (#191), record write failure, prompt footer, token split read + 7 missing + HOME default + no HOME, the recorded tier (#209): equal, differing, absent, priority, hostile, -n, not read)"
