#!/bin/sh
# check-overhead-report.sh — done-check for scripts/overhead-report.sh (#165).
#
# HERMETIC: sh and python3, which the hermetic tier already requires. The
# transcripts are fixtures in a throwaway CLAUDE_PROJECTS_DIR; nothing under
# ~/.claude is read.
#
# What must hold, each with the control that proves the assertion could fire:
#   - the report's --self-test: #149's definitions over a fixture transcript
#     (a resumed copy dropped, a sidechain and a subagent file in L only, the
#     tail and its buckets, the handoff anchor, a denial, a refused claim, a
#     skill load with its body) and the three caveat fixes (one verb per
#     segment, a call inside `$( )`, the wider test-run bucket), with a
#     sentinel in every text field that its output must not hold;
#   - NO TRANSCRIPT TEXT end to end, through the .sh: a canary in a command,
#     a tool result, hook text, a hook event, an MCP tool name, a skill
#     name, a session file name, a project directory name, a torn line and a
#     line that is not UTF-8; the control greps the fixture for the canary
#     first, and a row the fixture alone can produce proves it was read;
#     then neither stdout nor stderr may hold it;
#   - the report's VERBS is internal/cli/cli.go's dispatch table and its
#     MCP_TOOLS is internal/buddylist/mcp.go's tool names: a verb or tool
#     added there would otherwise print as OTHER and its bytes vanish from
#     its row;
#   - every marker and deny needle is a literal of buddy's non-test Go
#     source (the wrapper's "buddy gate failed (status" is README's hook
#     line): a marker renamed in the source would move its bytes into
#     other-BUDDY without a word. Control: a planted needle no source holds
#     is reported;
#   - --calls (#216) in the self-test too: a fixture ledger (folded from a
#     live WAL and from a closed file, nothing written beside it) joined to
#     fixture transcripts, every P table's rows exact, the sentinel in every
#     ledger text field kept out; a schema-21 ledger and a missing one exit 1;
#   - an unknown argument, a bad --weeks or --jobs, and --self-test or
#     --calls with another argument are refused, exit 2, `refused:` last, nothing on
#     stdout; --help exits 0.
set -eu
. "$(dirname -- "$0")/lib.sh"
ROOT=$(repo_root "$0")
CDPATH= cd -- "$ROOT"

fail() { echo "check-overhead-report: FAIL — $*" >&2; exit 1; }

WORK=$(mktemp -d) || fail "mktemp failed"
trap 'rm -rf "$WORK"' EXIT INT TERM

# 1. The self-test.
sh scripts/overhead-report.sh --self-test >"$WORK/st.out" 2>&1 || { cat "$WORK/st.out" >&2; fail "the --self-test failed"; }
grep -qx 'overhead-report self-test: ok' "$WORK/st.out" || fail "the --self-test printed no ok line"

# 2. No transcript text, end to end.
K=CANARY_r3Wp
PR="$WORK/projects"
P="$PR/-fx-$K"
mkdir -p "$P"
{
	printf '%s\n' '{"type":"assistant","timestamp":"2026-11-17T10:00:00Z","message":{"id":"msg_1","model":"m","content":[{"type":"text","text":"'$K'"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"buddy '$K' && buddy who '$K'"}}],"usage":{"input_tokens":1,"cache_read_input_tokens":5,"cache_creation_input_tokens":1,"output_tokens":1}}}'
	printf '%s\n' '{"type":"user","timestamp":"2026-11-17T10:00:01Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"REFUSED: '$K'"}]}}'
	printf '%s\n' '{"type":"assistant","timestamp":"2026-11-17T10:01:00Z","message":{"id":"msg_2","model":"m","content":[{"type":"tool_use","id":"t2","name":"mcp__buddylist__'$K'","input":{}},{"type":"tool_use","id":"t3","name":"Skill","input":{"skill":"'$K'"}}],"usage":{"input_tokens":1,"cache_read_input_tokens":5,"cache_creation_input_tokens":1,"output_tokens":1}}}'
	printf '%s\n' '{"type":"attachment","timestamp":"2026-11-17T10:01:30Z","attachment":{"type":"hook_additional_context","hookEvent":"'$K'","content":["BUDDY MESSAGES '$K'"]}}'
	# #150/#153 fields: a peer turn's origin, a SendMessage body, a state
	# note's path, a task notification's tool-use id
	printf '%s\n' '{"type":"user","timestamp":"2026-11-17T10:02:00Z","turnOrigin":"peer","isMeta":true,"origin":{"kind":"peer","from":"uds:/'$K'","body":"'$K'"},"message":{"content":"'$K'"}}'
	printf '%s\n' '{"type":"assistant","timestamp":"2026-11-17T10:03:00Z","message":{"id":"msg_3","model":"m","content":[{"type":"tool_use","id":"t4","name":"SendMessage","input":{"to":"'$K'","message":"'$K'"}},{"type":"tool_use","id":"t5","name":"Write","input":{"file_path":"/'$K'-state.md","content":"'$K'"}}],"usage":{"input_tokens":1,"cache_read_input_tokens":5,"cache_creation_input_tokens":1,"output_tokens":1}}}'
	printf '%s\n' '{"type":"user","timestamp":"2026-11-17T10:04:00Z","turnOrigin":"task_notification","message":{"content":"<task-notification><tool-use-id>'$K'</tool-use-id></task-notification>"}}'
	printf '%s\n' '{"type":"assistant","timestamp":"2026-11-17T10:05:00Z","message":{"id":"msg_4","model":"m","content":[{"type":"text","text":"'$K'"}],"usage":{"input_tokens":1,"cache_read_input_tokens":5,"cache_creation_input_tokens":1,"output_tokens":1}}}'
	printf '%s\n' '{"type":"assistant","timestamp":"2026-11-17T10:06:00Z","message":{"id":"msg_5","model":"m","content":[{"type":"text","text":"'$K'"}],"usage":{"input_tokens":1,"cache_read_input_tokens":5,"cache_creation_input_tokens":1,"output_tokens":1}}}'
	printf '%s\n' '{"type":"assistant","message":{"content":"'$K
	printf '\377%s\n' "$K"
} >"$P/$K.jsonl"
[ "$(grep -c "$K" "$P/$K.jsonl")" -ge 8 ] || fail "control: the fixture does not hold the canary"
rc=0
# TZ=UTC: a week is a local-time Monday, and the rows below name one.
TZ=UTC CLAUDE_PROJECTS_DIR=$PR sh scripts/overhead-report.sh >"$WORK/e2e.out" 2>"$WORK/e2e.err" || rc=$?
[ "$rc" = 0 ] || { cat "$WORK/e2e.err" >&2; fail "the report exited $rc over the canary fixture"; }
grep -q "$(printf '^2026-11-16\tOTHER\t1\t')" "$WORK/e2e.out" || { cat "$WORK/e2e.out" >&2; fail "control: the canary fixture was not read (no OTHER verb row)"; }
grep -q "$(printf '^2026-11-16\t(other)\tinbox\t1\t')" "$WORK/e2e.out" || fail "control: the canary hook event did not print as (other)"
grep -q "$(printf '^bad_lines\t2$')" "$WORK/e2e.out" || fail "control: the torn and non-UTF-8 lines were not counted"
grep -q "$(printf '^2026-11-16\tpeer:session\t1\t1\t')" "$WORK/e2e.out" || fail "control: the canary peer turn was not read (no T row)"
grep -q "$(printf '^task_notification_job_call_not_found\t1$')" "$WORK/e2e.out" || fail "control: the canary task notification was not read, or was counted once per request (two follow it)"
! grep -q "$K" "$WORK/e2e.out" "$WORK/e2e.err" || fail "transcript text reached the report's output"

# 3. The fixed tables are the source's.
want=$(sed -n '/^var verbs = map\[string\]verb{/,/^}/p' internal/cli/cli.go | sed -n 's/^[[:space:]]*"\([a-z-]*\)":.*/\1/p' | sort)
mod() { python3 -I -B -c '
import importlib.util, sys
s = importlib.util.spec_from_file_location("overhead_report", sys.argv[1])
m = importlib.util.module_from_spec(s)
s.loader.exec_module(m)
w = sys.argv[2]
if w == "verbs":
    print("\n".join(sorted(m.VERBS)))
elif w == "mcp":
    print("\n".join(sorted(m.MCP_TOOLS)))
else:
    for _, ns in m.HOOK_KINDS + m.DENY_KINDS:
        for n in ns:
            print(n)
    for n in m.SOURCE_NEEDLES:
        print(n)
' scripts/overhead-report.py "$1"; }
got=$(mod verbs)
case "$want" in *claim*) ;; *) fail "control: read no verbs from internal/cli/cli.go's table" ;; esac
[ "$want" = "$got" ] || fail "the report's VERBS differs from internal/cli/cli.go's verbs table: $(printf '%s\n' "$want" "$got" | sort | uniq -u | tr '\n' ' ')"
want=$(sed -n 's/^[[:space:]]*name:[[:space:]]*"\(chat_[a-z_]*\)",.*/\1/p' internal/buddylist/mcp.go | sort)
case "$want" in *chat_read*) ;; *) fail "control: read no tool names from internal/buddylist/mcp.go" ;; esac
[ "$want" = "$(mod mcp)" ] || fail "the report's MCP_TOOLS differs from internal/buddylist/mcp.go's tools: $(printf '%s\n' "$want" "$(mod mcp)" | sort | uniq -u | tr '\n' ' ')"

# 4. Every needle is a literal of the source. find, not a glob: the Go files
# sit at several depths.
mod needles >"$WORK/needles"
find internal cmd -name '*.go' ! -name '*_test.go' -type f >"$WORK/gofiles"
echo README.md >>"$WORK/gofiles"
missing() { python3 -I -B -c '
import sys
srcs = "".join(open(p, encoding="utf-8", errors="replace").read() for p in open(sys.argv[2]).read().split("\n") if p)
for n in open(sys.argv[1], encoding="utf-8").read().split("\n"):
    if n and n not in srcs:
        print(n)
' "$1" "$WORK/gofiles"; }
printf 'BUDDY MESSAGES\nNO_SUCH_NEEDLE_q4\n' >"$WORK/control"
[ "$(missing "$WORK/control")" = "NO_SUCH_NEEDLE_q4" ] || fail "control: the needle scan did not report a needle no source holds — the gate is broken, not the tree"
[ "$(wc -l <"$WORK/needles" | tr -d ' ')" -ge 34 ] || fail "control: read too few needles from the report"
grep -qxF 'is queued for you (' "$WORK/needles" || fail "control: the #150 source needles were not read"
m=$(missing "$WORK/needles")
[ -z "$m" ] || fail "marker or deny needle(s) no non-test Go source (or README's hook line) holds, so their rows would silently empty: $(echo "$m" | tr '\n' '|')"

# 5. Refusals, each with nothing on stdout; --help answers.
refuse() {
	rc=0
	CLAUDE_PROJECTS_DIR=$PR sh scripts/overhead-report.sh "$@" >"$WORK/r.out" 2>"$WORK/r.err" || rc=$?
	[ "$rc" = 2 ] || fail "'$*' exited $rc, want 2"
	[ ! -s "$WORK/r.out" ] || fail "'$*' printed on stdout"
	tail -n 1 "$WORK/r.err" | grep -q '^refused: ' || fail "'$*' did not end with refused:"
}
refuse --bogus
refuse --weeks
refuse --weeks 0
refuse --weeks x
refuse --jobs -1
refuse --self-test --repo
refuse --calls --repo
refuse --calls --weeks 2
sh scripts/overhead-report.sh --help >"$WORK/h.out" 2>&1 || fail "--help did not exit 0"
grep -q '^usage: overhead-report.sh' "$WORK/h.out" || fail "--help printed no usage"

echo "check-overhead-report: ok"
