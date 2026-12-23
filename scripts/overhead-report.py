#!/usr/bin/env python3
# overhead-report.py — the reader behind scripts/overhead-report.sh, which
# carries the report's contract (what each table counts, what it misses, the
# knobs). Run it through that script: `python3 -I`, so neither PYTHON* nor a
# user site-packages decides what this imports.
#
# WHY IT EXISTS (#165). Three cost audits (2026-10-28, 2026-11-02,
# 2026-11-30) each ran a script that went with its scratchpad, and their
# numbers did not compare: the 2026-11-02 audit could not reproduce the
# 2026-10-28 component split. This is the 2026-11-30 instrument (#149),
# landed, with #149's definitions kept in ONE place (the DEFINITIONS block
# below, each named as #149 names it) so a later item (#150, #153) extends the
# same counts instead of writing a fourth script.
#
# WHAT CHANGED FROM THE AUDIT'S SCRIPT, each one a caveat #149 names:
#   - one verb per call: 7,862 Bash calls had more than one buddy segment and
#     counted under the first. Table C now also counts every buddy SEGMENT
#     under its own verb (`segments`), the call's bytes split evenly over its
#     segments; `calls` keeps #149's first-verb count so the two compare;
#   - calls inside `$( )` and backticks: 45 were seen and not counted. A
#     command substitution's body is split like the command itself (outside
#     single quotes, nested to a fixed depth) and its buddy segments count,
#     so `id=$(buddy ids take decision 1)` is an `ids` segment (tokenized
#     whole, `ids` read as a command and the call as other work); its other
#     work serves the command around it and changes no request's kind;
#   - the test-run bucket of the tail composition (M) matched go
#     test|build|vet, check.sh, make, npm test, pytest, cargo only: it now
#     also matches the repo's done-checks (`sh scripts/check-*.sh`), a
#     `--self-test`, `python3 ... check*.py|test*.py`, gofmt, linters and the
#     common JS/Swift test runners, behind a `timeout`/`exec`/`nohup`/`nice`
#     prefix too; and a test run wrapped in `buddy mem admit ... && { ...; }`
#     is a test run there, not a buddy verb beside other work (the wrapper is
#     the cost of running the test). It is still a lower bound.
#
# PRIVACY, by construction (the other reports' rule). Nothing read from a
# transcript reaches stdout or stderr except numbers, ISO week labels, and
# names from a FIXED table in this file: verbs (internal/cli/cli.go's
# dispatch table), skills, buddylist MCP tools (internal/buddylist/mcp.go),
# hook events, marker kinds and denial kinds. A value outside its table
# prints as OTHER/(other), never as itself. No session id, command, path,
# description, prompt, hook text or tool result is printed, and no exception
# message (a UnicodeDecodeError names the byte it choked on): an internal
# error prints only its exception's type. The --self-test and
# check-overhead-report.sh plant a sentinel in every text field to hold it.
#
# Stdlib only. Read-only: it opens transcripts for reading and writes nothing.
import bisect
import collections
import datetime as dt
import hashlib
import io
import json
import os
import re
import shlex
import sqlite3
import sys
import tempfile
import time
import urllib.parse

USAGE = ("usage: overhead-report.sh [--weeks N] [--repo] [--jobs N]\n"
         "       overhead-report.sh --calls\n"
         "       overhead-report.sh --self-test")

# ======================================================================
# DEFINITIONS (#149). Reuse them, or two runs do not compare. Each table
# below names the definition it applies; a change here is a change to every
# number #149 published, so it is recorded in the commit that makes it.
#
#   request            one message.id (requestId, else the line's uuid); its
#                      prompt is input + cache_read + cache_creation tokens,
#                      each the max over the id's lines.
#   coordination-only  every tool call in the request is a `buddy` verb (a
#                      Bash call each of whose segments is a buddy call or
#                      FILLER), a buddylist MCP call, or a load of a buddy
#                      skill. `buddy mem admit ... && { cmd; }` is not.
#   carried            bytes/4 x the later main-thread requests of the
#                      session (to a compaction boundary). An upper bound:
#                      the transcripts hold no other context edit.
#   tail               requests after the session's last Edit/Write/
#                      NotebookEdit/MultiEdit call or `git commit`.
#   handoff anchor     the first hook text of kind handoff-size.
#   above 300k         prompt tokens of requests whose prompt is > 300,000,
#                      as a share of the prompt tokens of the sessions that
#                      ended (last main request) that week.
#   week               local-time Monday of the request's first line.
#
# Added by #150/#153 (docs/TAIL-HANDOFF-RESEARCH.md); none moves a number
# above, each is a new column:
#   turn               the main requests from one turn start (a user record
#                      that is no tool result and carries a turnOrigin, or
#                      is neither meta text nor a tool result) to the next.
#   trigger            the turn start's kind (TRIGGERS): operator-typed
#                      (turnOrigin human); peer:buddy-wake (a cross-session
#                      message whose body is buddy's wake line, wake.go);
#                      peer:session (any other cross-session message);
#                      peer:subagent-handback; task:wait|test|subagent|other
#                      (a background job's notification, by the call that
#                      started the job); scheduled (a ScheduleWakeup or /loop
#                      fire); other; (none) before any turn start.
#   mail sender        the class of each inbox line's [sender] slot read in
#                      the turn up to the request, from BUDDY MESSAGES hook
#                      text or a `buddy inbox` result: operator (a slot
#                      reading `operator`), coordinator (`orc-`), peer (any
#                      other); several classes are `mixed`. A label is its
#                      holder's choice: `orc-` is this repo's convention.
#   act                what a request does: the first of ACT_ORDER among its
#                      tool calls' acts, text-only for none.
#   coordination-only+wake  coordination-only with a SendMessage carrying
#                      buddy's wake line and a ScheduleWakeup call counted as
#                      coordination too (#149's definition did not).
#   park               a `buddy release ... --in-run` call (a READY park);
#                      the READY turn is the turn holding a session's last.
#   state note         an Edit/Write/MultiEdit of, or a shell redirect or
#                      tee into, a path ending -state.md or a *handoff*.md
#                      file name (the fleet skill's note, and the older
#                      handoff notes), case-insensitive.
#
# Added by #185 (wake turns; docs/decisions.md D-262); none moves a number
# above, each is a new table (V, V2, V3, V4):
#   role               coordinator: the session's SessionStart digest names
#                      it by a label beginning `orc-` (this repo's
#                      convention, as the mail sender's), or it loaded the
#                      buddy-fleet skill; other: every other main session, a
#                      lane or a session in no fleet (a transcript cannot
#                      tell those apart).
#   wake turn          a turn whose trigger is one of WAKE_TRIGGERS.
#   turn class         what a turn's tool calls did (TURN_CLASSES): no-call
#                      (none); rearm-only (only REARM_ACTS: a wait, a
#                      ScheduleWakeup, `buddy inbox`, a look, job control or
#                      a Read of a background job's output file); coord-only
#                      (those and COORD_ACTS); work (anything else).
#   wait kind          of the Bash call that started a background wait
#                      (WAIT_KINDS): its first `buddy [fleet] wait` segment
#                      that declares one, mail (--for-mail), claim (--on) or
#                      timer (neither), `-noblock` when it has no --block.
#   wait end           the harness's notice for that job (WAIT_ENDS), by the
#                      exit status `buddy wait --block` documents: 0 landed,
#                      3 expired, 4 replaced (cleared or replaced), 5
#                      session-ended; stopped; other. It is the CALL's exit
#                      status: a call with a later segment reports that one.
#
# Added by #218 (what a coordinator pays per lane launch; none moves a number
# above, each is a new table, W and W2):
#   wake cause         what opened a coordinator's turn (WAKE_CAUSES), from
#                      its trigger and the inbox lines read in the WHOLE turn
#                      (BUDDY MESSAGES hook text, `buddy inbox` results):
#                      operator (operator-typed); for a mail turn (a
#                      peer:buddy-wake, or a mail wait's notice that landed,
#                      exit 0): lane-mail (a line from a peer sender that is
#                      not a hand-on), other-mail (lines from the operator or
#                      a coordinator only), hand-on (every line read is
#                      release --to's notice, "handed you ..."), mail-unread
#                      (no inbox line read in the turn); peer-message (any
#                      other cross-session message); mail-wait-replaced (a
#                      mail wait's notice, exit 4: re-armed over itself or
#                      cleared); wait-other (any other wait's notice);
#                      background-job (a test, subagent or other job's
#                      notice, a subagent's handback); keep-alive
#                      (scheduled); other.
#   lane               a distinct label a coordinator started (`herdr agent
#                      start <label>`, `claude --bg ... -n <label>`) or read
#                      mail from (a peer-class inbox sender), per week, held
#                      as a digest and never printed. A batch script's lanes
#                      count once they mail: its argv names none.
#   run                a distinct slug a coordinator claimed with a
#                      `.buddy/slot/main` scope (a run forming), per week.
# ======================================================================
HANDOFF_AT = 300000

# The verb dispatch table of internal/cli/cli.go (var verbs);
# check-overhead-report.sh compares the two. `help` is answered before
# dispatch, so it is named apart.
VERBS = frozenset(
    "init hello bye beat idle busy gate commit-gate claim release ls sweep pause extend"
    " resume msg sent inbox sessions whose status who authority ids mem wait fleet"
    " lifecycle adapter diagnose update uninstall decide calls tidy".split())
HELP_WORDS = frozenset(["help", "version"])
SKILLS = frozenset(["buddy", "buddy-fleet", "buddy-lead", "model-router"])
# internal/buddylist/mcp.go's tool names; the check compares them.
MCP_TOOLS = frozenset(["chat_send", "chat_read", "chat_status", "chat_ack", "chat_who"])
MCP_PREFIX = "mcp__buddylist__"
HOOK_EVENTS = frozenset(["SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse",
                         "Stop", "SubagentStop", "PreCompact", "Notification", "SessionEnd"])
EDIT_TOOLS = frozenset(["Edit", "Write", "NotebookEdit", "MultiEdit"])

# Hook-text marker kinds, first match wins. Every needle is a literal from
# buddy's non-test Go source (check-overhead-report.sh greps each one there,
# so a renamed marker fails the hermetic tier instead of silently moving its
# bytes into other-BUDDY).
HOOK_KINDS = [
    ("inbox", ["BUDDY MESSAGES"]),
    ("chat-alert", ["BUDDY CHAT ALERT"]),
    ("dirty-path", ["BUDDY DIRTY-PATH NOTICE"]),
    ("unclaimed-warn", ["BUDDY UNCLAIMED:"]),
    ("stop-mail-lead", ["BUDDY: mail reached you as this turn ended"]),
    ("wait-owed", ["no wait is declared, so a reply sent while you rest wakes nothing"]),
    ("wait-status", ["BUDDY: your wait LANDED", "BUDDY: you are WAITING on",
                     "BUDDY: an earlier run of this session id was WAITING"]),
    ("nearing-size", ["BUDDY: NEARING"]),
    ("handoff-size", ["BUDDY: your prompt was"]),
    ("authority", ["changed on disk"]),
    ("memory-gate", ["MEMORY GATE"]),
    ("queued-notice", ["queued message(s) not shown here", "queued fleet"]),
    ("digest-claims", ["BUDDY live claims", "BUDDY: no live claims", "BUDDY: you are session",
                       "BUDDY fleet"]),
    ("other-BUDDY", ["BUDDY"]),
]
BUDDY_TEXT_MARKERS = ("BUDDY", "MEMORY GATE")

# PreToolUse denial kinds, first match wins: literals from the gate's deny
# reasons (internal/cli) and the settings.json wrapper's
# "buddy gate failed (status" (README's hook line). The check greps each.
DENY_KINDS = [
    ("pause", ["(buddy pause)", "wait for `buddy resume`"]),
    ("claim-conflict", ["Coordinate or claim different scopes"]),
    ("not-your-claim", ["is inside no claim of this session; refusing",
                        "the own-claim check cannot tell what was meant"]),
    ("memory-gate", ["MEMORY GATE:"]),
    ("ledger-unreadable", ["buddy ledger unavailable", "buddy ledger read failed",
                           "whose ledger is unavailable", "buddy commit-gate: ledger",
                           "buddy gate failed (status"]),
    ("patch-recognition", ["apply_patch", "shell patch routing"]),
    ("other-buddy", ["buddy gate", "buddy: ", "BUDDY"]),
]
DENY_NONBUDDY_MEM = "memory-gate(non-buddy hook cmd)"
DENY_PREFIX = re.compile(r"^PreToolUse:\w+ hook (?:error|returned blocking error)[^:\n]*: ")
DENY_ALT = re.compile(r"^\S+ denied \S+ \w+: ")
CLAIM_REFUSED = re.compile(r"(?m)^REFUSED: ")  # cli.go cmdClaim's refusal lines

# Transcript record types never read (no request, tool call or hook text in
# them); `api-request-blob` copies earlier assistant content and would count
# every call twice.
SKIP_PREFIX = re.compile(r'^\{"type":"(api-request|data-flow|session-owner|permission-mode|mode|'
                         r'custom-title|atis|agent-name|queue-operation|last-prompt|tools-used|'
                         r'file-history|cost-state)')

# ---------------------------------------------------------------- shell words
ENV_ASSIGN = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*=")
BUDDY_TOKEN = re.compile(r"^(?:.*/)?buddy$")
HEREDOC = re.compile(r"(?<!<)<<-?\s*(['\"]?)([A-Za-z_][A-Za-z0-9_]*)\1")
LOOSE_BUDDY = re.compile(r"(?:^|[\s;&|(`$/\"'])buddy[\"']?\s+[a-z-]+")
# FILLER: a segment whose first word is one of these neither makes a request
# coordination-only nor stops it being so (`cd x && buddy who`).
FILLER_FIRST = frozenset(["cd", "true", "echo", "sleep", "{", "}"])
# Shell control words stripped before a segment is judged (`for s in a b; do
# buddy who $s; done`); a segment that is only a loop/conditional frame is
# filler.
LEAD_KEYWORDS = frozenset(["do", "then", "if", "elif", "else", "while", "until", "!", "time"])
FRAME_FIRST = frozenset(["done", "fi", "esac", "for"])
# A command prefix that runs the rest: `timeout 900 buddy wait ...`.
RUNNER_PREFIX = frozenset(["command", "exec", "nohup", "nice", "timeout"])
SUBST_DEPTH = 6

# The tail's test-run bucket (M bucket 4): a Bash call whose every judged
# segment runs one of these. Pipe sinks and filler are ignored, so `go test
# ./... 2>&1 | tail -20` counts; a `buddy mem admit` segment is ignored too.
TEST_CMD = re.compile(
    r"^(?:go (?:test|build|vet|run)\b|gofmt\b|staticcheck\b|golangci-lint\b"
    r"|(?:(?:sh|bash|zsh) (?:-\w+ )*)?(?:\S*/)?check(?:-[\w.-]+)?\.sh\b"
    r"|(?:(?:sh|bash|zsh) (?:-\w+ )*)?\S+\.sh\b.*--self-test\b"
    r"|python3?(?: -\w+)* (?:-m (?:pytest|unittest)\b|\S+\.py\b.*--self-test\b"
    r"|(?:\S*/)?(?:check|test)[\w.-]*\.py\b)"
    r"|pytest\b|make\b|cargo\b"
    r"|(?:npm|pnpm|yarn) (?:run )?(?:test|build|lint|check|typecheck)\b"
    r"|npx (?:vitest|jest|tsc|eslint|playwright)\b|tsc\b|node --test\b"
    r"|swift (?:build|test)\b|xcodebuild\b)")
PIPE_SINKS = frozenset(["tail", "head", "grep", "tee", "wc", "sort", "uniq", "cut"])
TEST_FILLER = FILLER_FIRST | FRAME_FIRST | PIPE_SINKS | frozenset(["printf", "exit", ":", "export", "set"])

# #150/#153: a non-buddy, non-test segment's work kind, by its first word.
GIT_READ = frozenset(["log", "status", "diff", "show", "rev-parse", "branch", "worktree",
                      "ls-files", "merge-base", "cat-file", "remote", "describe", "rev-list",
                      "shortlog", "blame", "config", "reflog", "for-each-ref", "name-rev"])
READ_CMDS = frozenset(["cat", "sed", "head", "tail", "grep", "rg", "ls", "wc", "find", "awk",
                       "jq", "less", "nl", "diff", "stat", "file", "tree", "fd", "column", "od",
                       "xxd", "readlink", "realpath", "pwd", "date", "which", "type"])
# buddy's wake line (internal/cli/wake.go wakeText); check-overhead-report.sh
# greps its literal. Matched whole, in each form an installed buddy printed:
# the clock is local and unmarked from 2026-09-27 (c208604) and UTC with a Z
# from 2026-11-04 (cd76aa9); before c208604 it named no message. A Z-only
# pattern read every wake a pre-11-04 binary sent as peer:session (749 tail
# requests in 11-02..11-23, measured).
WAKE_NEEDLE = "is queued for you ("
WAKE_LINE = re.compile(r"buddy mail #\d+ is queued for you \(\d\d:\d\d:\d\dZ?\): run buddy inbox"
                       r"|buddy mail is queued for you: run buddy inbox")
STATE_NOTE = re.compile(r"(?i)(?:-state|(?:^|/)[^/]*handoff[^/]*)\.md$")
# The [sender] slot: straight after the id, or after buddy's own links
# (CORRECTS, SUPERSEDED, declared ...) and their " — " (inboxLine).
INBOX_SENDER = re.compile(r"(?m)^  #\d+ (?:(?:CORRECTS|SUPERSEDED|declared) [^\n]*? — )?\[(\"?)([^\]\n\"]{0,64})")
JOB_TOOLS = frozenset(["TaskOutput", "TaskStop", "TaskGet", "TaskList", "BashOutput", "KillShell",
                       "KillBash", "Monitor", "McpTaskCheck"])
TRIGGERS = ["operator-typed", "peer:buddy-wake", "peer:session", "peer:subagent-handback",
            "task:wait", "task:test", "task:subagent", "task:other", "scheduled", "other", "(none)"]
MAIL_CLASSES = ["none", "coordinator", "peer", "operator", "mixed"]
LOOK_VERBS = frozenset(["who", "status", "ls", "sessions", "sent", "whose", "authority"])
# First match wins; a request's act is the earliest of its calls' acts.
ACT_ORDER = ["release-park", "release", "msg", "wake-delivery", "wait", "schedule-wakeup",
             "state-note", "test-run", "commit", "edit", "claim", "inbox", "look", "other-buddy",
             "mcp-chat", "skill", "sendmessage-other", "subagent", "job-control", "git-read",
             "re-read", "read", "other-bash", "other-tool", "text-only"]
IN_RUN = re.compile(r"^--?in-run(?:=|$)")
# Literals of buddy's non-test Go source the #150 definitions rest on;
# check-overhead-report.sh greps each beside the marker needles: the wake
# line, an inbox line's head, the park flag.
SOURCE_NEEDLES = [WAKE_NEEDLE, "buddy mail #", "  #%d ", "--in-run", "handed you "]
# Adjacent turns one message can cause twice: a SendMessage wake and the
# landing of a `buddy wait --block` the recipient had open (#150).
DOUBLE_WAKE = frozenset([("peer:buddy-wake", "task:wait"), ("task:wait", "peer:buddy-wake")])
U_PHASES = ["0-no-note", "1-to-note", "2-note", "3-after-note"]
# #185. ORC_DIGEST is hello's digest line (internal/cli/cli.go) up to a label
# that begins `orc-`; its fixed part is a HOOK_KINDS needle already. At a
# LINE START: the digest goes on to claim descriptions and operator mail, and
# a lane whose digest quoted the words mid-line read as a coordinator in
# every role table (Codex code pass). A fenced value is one line inside its
# own row (invariant 9), so it cannot begin one.
ORC_DIGEST = re.compile(r"(?m)^BUDDY: you are session orc-")
WAKE_TRIGGERS = ["peer:buddy-wake", "peer:session", "task:wait", "scheduled"]
TURN_CLASSES = ["no-call", "rearm-only", "coord-only", "work"]
REARM_ACTS = frozenset(["wait", "schedule-wakeup", "inbox", "look", "job-control"])
COORD_ACTS = frozenset(["release-park", "release", "msg", "wake-delivery", "claim", "other-buddy",
                        "mcp-chat", "skill"])
WAIT_KINDS = ["mail", "claim", "timer", "mail-noblock", "claim-noblock", "timer-noblock", "not-a-wait"]
WAIT_ENDS = ["landed", "expired", "replaced", "session-ended", "stopped", "other"]
WAIT_EXITS = {"0": "landed", "3": "expired", "4": "replaced", "5": "session-ended"}
WAIT_SUBS = frozenset(["check", "clear", "ls"])
GO_FALSE = frozenset(["0", "f", "F", "false", "FALSE", "False"])  # strconv.ParseBool's
# #218. One inbox line (inboxLine; `buddy inbox` prints it without its two
# leading spaces, hook text with them: Codex code pass): its [sender] slot (fence.Slot: bare, or a
# quoted string) and whether its body is release --to's notice to the new
# holder (cli.go's "handed you "; SOURCE_NEEDLES holds the literal).
WAKE_CAUSES = ["operator", "lane-mail", "hand-on", "other-mail", "mail-unread", "peer-message",
               "mail-wait-replaced", "wait-other", "background-job", "keep-alive", "other"]
INBOX_LINE = re.compile(r'(?m)^(?:  )?#\d+ (?:(?:CORRECTS|SUPERSEDED|declared) [^\n]*? — )?'
                        r'\[(?:"((?:[^"\\\n]|\\.){0,256})"|([^\]\n]{0,64}))\] (handed you )?')
HANDON_BODY = "handed you "
SLOT_MAIN = ".buddy/slot/main"
SCOPE_FLAG = re.compile(r"^--?scope(?:=(.*))?$")
BG_JOBS = frozenset(["task:test", "task:subagent", "task:other", "peer:subagent-handback"])
WAIT_ON = re.compile(r"^--?on(?:=|$)")
# The harness's own words closing a background job's notice (counted over
# this machine's transcripts on 2026-12-01: `completed (exit code 0)`,
# `failed with exit code N`, `was stopped[ because ...]`). Read from the
# FIRST notification of the record, the one turn_trigger takes the job's id
# from (1,368 of 1,368 such records in this repository's sessions held
# exactly one, counted 2026-12-01), and the LAST match in it: the summary
# quotes the job's description, a model's own words, before them. So each
# is matched at the summary's END, an exit status before `was stopped`, and
# `was stopped` only with no quote after it: a job described as "check why
# worker was stopped" that exited 4 read as stopped while one alternation
# scanned the summary left to right (Codex code pass).
TASK_EXIT = re.compile(r"(?:completed \(exit code (-?\d+)[^<)]{0,80}\)|failed with exit code (\d+))\s*$")
TASK_STOPPED = re.compile(r"was stopped[^<\"]{0,120}$")
TASK_OUT = re.compile(r"/tasks/[^/]+\.output$")
TASK_NOTE = re.compile(r"<tool-use-id>([^<\s]{1,128})</tool-use-id>")


def split_segments(cmd):
    """Split a shell command on top-level && || ; | & and newlines, keeping
    quoted text, $( ) and backticks inside their segment and dropping heredoc
    bodies, an unquoted `# comment` and backslash-newline continuations. Not a
    shell parser: an unbalanced quote ends the scan with the rest as one
    segment. A `$( )` is taken whole wherever it starts, inside double quotes
    too, so its own quotes and separators stay inside it (`"$(printf "%s"
    "a; buddy who b")"` runs one command, Codex code pass on #165)."""
    segs, cur, i, n = [], [], 0, len(cmd)
    q = None
    line_start = 0
    while i < n:
        ch = cmd[i]
        if ch == "\\" and cmd[i + 1:i + 2] == "\n" and q != "'":
            cur.append(" ")  # a continuation joins the lines
            i += 2
            continue
        if ch == "$" and cmd[i + 1:i + 2] == "(" and q in (None, '"'):
            j = _subst_end(cmd, i)
            cur.append(cmd[i:j + 1])
            i = j + 1
            continue
        if q:
            cur.append(ch)
            if ch == "\\" and q == '"' and i + 1 < n:
                cur.append(cmd[i + 1])
                i += 2
                continue
            if ch == q:
                q = None
            i += 1
            continue
        if ch == "\\" and i + 1 < n:
            cur.append(ch)
            cur.append(cmd[i + 1])
            i += 2
            continue
        if ch in "'\"`":
            q = ch
            cur.append(ch)
            i += 1
            continue
        if ch == "#" and (not cur or cur[-1] in " \t"):
            j = cmd.find("\n", i)
            i = n if j < 0 else j  # the newline still ends the segment
            continue
        if ch == "\n":
            line = cmd[line_start:i]
            segs.append("".join(cur))
            cur = []
            terms = [m.group(2) for m in HEREDOC.finditer(line)]
            i += 1
            for t in terms:
                while i < n:
                    j = cmd.find("\n", i)
                    if j < 0:
                        j = n
                    body = cmd[i:j]
                    i = j + 1
                    if body.strip() == t:
                        break
            line_start = i
            continue
        two = cmd[i:i + 2]
        if two in ("&&", "||"):
            segs.append("".join(cur))
            cur = []
            i += 2
            continue
        if ch in ";|":
            segs.append("".join(cur))
            cur = []
            i += 1
            continue
        if ch == "&":
            prev = cmd[i - 1] if i else ""
            nxt = cmd[i + 1] if i + 1 < n else ""
            if prev in "<>" or nxt == ">":
                cur.append(ch)
                i += 1
                continue
            segs.append("".join(cur))
            cur = []
            i += 1
            continue
        cur.append(ch)
        i += 1
    segs.append("".join(cur))
    out = []
    for s in segs:
        s = s.strip()
        while s and s[0] in "({!" and (len(s) == 1 or s[1] in " \t(" or s[0] == "("):
            s = s[1:].strip()
        while s and s[-1] in ")}":
            # a trailing `)` that closes a `$(` in the segment is the
            # substitution's, not a subshell's
            if s[-1] == ")" and s.count("$(") > 0 and s.count("(") >= s.count(")"):
                break
            s = s[:-1].strip()
        if s and not s.startswith("#"):
            out.append(s)
    return out


def substitutions(seg):
    """(bodies, seg with each substitution replaced by `_SUBST_`): the
    command substitutions in a segment, `$( )` (not the arithmetic `$(( ))`)
    and backticks, outside single quotes, double-quoted ones included since
    `"$(buddy who x)"` runs. Outermost only; the caller recurses. The blanked
    segment is what the outer command is judged by: tokenized whole,
    `x=$(buddy ids take ...)` splits into `x=$(buddy` (an assignment) and
    `ids` (read as a command)."""
    bodies, spans = _subst_scan(seg)
    blank, last = [], 0
    for a, b in spans:
        blank.append(seg[last:a])
        blank.append("_SUBST_")
        last = b
    blank.append(seg[last:])
    return bodies, "".join(blank)


def _subst_end(s, i):
    """The index of the `)` closing the `$(` at s[i], or len(s): parens
    counted outside quotes, quotes inside the substitution its own."""
    depth, j, q, n = 1, i + 2, None, len(s)
    while j < n:
        c = s[j]
        if q:
            if c == "\\" and q == '"':
                j += 2
                continue
            if c == q:
                q = None
        elif c in "'\"":
            q = c
        elif c == "\\":
            j += 2
            continue
        elif c == "(":
            depth += 1
        elif c == ")":
            depth -= 1
            if depth == 0:
                return j
        j += 1
    return n


def _subst_scan(seg):
    out, spans, i, n = [], [], 0, len(seg)
    dq = False
    while i < n:
        ch = seg[i]
        if ch == "\\":
            i += 2
            continue
        if ch == "'" and not dq:
            j = seg.find("'", i + 1)
            if j < 0:
                break
            i = j + 1
            continue
        if ch == '"':
            dq = not dq
            i += 1
            continue
        if ch == "`":
            j = i + 1
            while j < n and seg[j] != "`":
                j += 2 if seg[j] == "\\" else 1
            out.append(seg[i + 1:j])
            spans.append((i, min(j + 1, n)))
            i = j + 1
            continue
        if ch == "$" and seg[i + 1:i + 2] == "(" and seg[i + 2:i + 3] != "(":
            j = _subst_end(seg, i)
            out.append(seg[i + 2:j])
            spans.append((i, min(j + 1, n)))
            i = j + 1
            continue
        i += 1
    return out, spans


def tokens(seg):
    try:
        return shlex.split(seg, comments=False, posix=True)
    except ValueError:
        return seg.split()


def tier_call(cmd):
    """#216: whether a command runs the repo's tier script (any tier;
    check-*.sh is not it) as a COMMAND: the script itself, or sh/bash's
    script, after the usual prefixes and a `{` or `(`. A quoted mention (a
    `ps | awk '$2=="scripts/check.sh"'` probe, a printf) runs nothing."""
    for seg in split_segments(cmd):
        tok = tokens(seg)
        while tok and tok[0] in ("{", "(", "!"):
            tok = tok[1:]
        tok = strip_prefix(tok)
        while tok and tok[0] in ("{", "("):
            tok = tok[1:]
        if tok and tok[0] in ("sh", "bash", "zsh", "dash"):
            tok = tok[1:]
            while tok and tok[0].startswith("-"):
                tok = tok[1:]
        if tok and (tok[0] == "scripts/check.sh" or tok[0].endswith("/scripts/check.sh")):
            return True
    return False


def strip_prefix(tok):
    """Drop leading shell control words, env assignments, an `env [opts]`
    prefix and a runner (`timeout 900`, `exec`, `nohup`, `nice -n 5`)."""
    k = 0
    while True:
        k0 = k
        while k < len(tok) and tok[k] in LEAD_KEYWORDS:
            k += 1
        while k < len(tok) and ENV_ASSIGN.match(tok[k]):
            k += 1
        if k < len(tok) and tok[k] == "env":
            k += 1
            while k < len(tok):
                t = tok[k]
                if t in ("-u", "--unset", "-C", "--chdir", "-S"):
                    k += 2
                elif t.startswith("-") or ENV_ASSIGN.match(t):
                    k += 1
                else:
                    break
        if k < len(tok) and tok[k] in RUNNER_PREFIX and not (
                tok[k] == "command" and k + 1 < len(tok) and tok[k + 1] in ("-v", "-V")):
            # `command -v buddy` looks buddy up and runs nothing (Codex, #165)
            r = tok[k]
            k += 1
            while k < len(tok) and tok[k].startswith("-"):
                k += 2 if tok[k] in ("-s", "-k", "-n", "--signal", "--kill-after") else 1
            if r == "timeout" and k < len(tok):
                k += 1  # the duration
        if k == k0:
            return tok[k:]


def buddy_verb(tok):
    """The buddy verb a stripped token list invokes, or None."""
    if not tok or not BUDDY_TOKEN.match(tok[0]):
        return None
    if len(tok) == 1:
        return "(none)"
    v = tok[1]
    if v.startswith("-"):
        return "--help" if v in ("--help", "-h") else "(flag)"
    if v in HELP_WORDS:
        return v
    return v if v in VERBS else "OTHER"


def git_sub(tok):
    """The git subcommand a stripped token list runs, or None."""
    if not tok or not re.match(r"^(?:.*/)?git$", tok[0]):
        return None
    k = 1
    while k < len(tok):
        t = tok[k]
        if t in ("-C", "-c", "--git-dir", "--work-tree"):
            k += 2
        elif t.startswith("-"):
            k += 1
        else:
            return t
    return None


def is_git_commit(tok):
    return git_sub(tok) == "commit"


GIT_LIST_ONLY = frozenset(["branch", "remote", "config", "reflog", "worktree", "stash", "tag"])
GIT_LIST_ARGS = frozenset(["list", "show", "--list", "-l", "-a", "-r", "-v", "-vv", "--show-current",
                           "--get", "--get-all", "--get-regexp"])


def work_act(tok):
    """#150's act for a non-buddy, non-test shell segment: git-read, read or
    other-bash. A command that writes is other-bash (`git worktree add`,
    `sed -i`, `find -delete`), Codex code pass on #150."""
    g = git_sub(tok)
    if g is not None:
        rest = tok[tok.index(g) + 1:] if g in tok else []
        if g in GIT_LIST_ONLY:
            return "git-read" if not rest or rest[0] in GIT_LIST_ARGS else "other-bash"
        return "git-read" if g in GIT_READ else "other-bash"
    w = os.path.basename(tok[0])
    if w not in READ_CMDS:
        return "other-bash"
    if w == "sed" and any(t == "-i" or t.startswith("-i") or t.startswith("--in-place") for t in tok[1:]):
        return "other-bash"
    if w == "find" and any(t in ("-delete", "-exec", "-execdir", "-ok", "-okdir") for t in tok[1:]):
        return "other-bash"
    return "read"


def note_targets(seg):
    """The files a shell segment writes through `>`, `>>`, `&>`, `>|` or
    `tee`, from its shell words (a quoted `x > f` is text, not a
    redirect)."""
    try:
        lx = shlex.shlex(seg, posix=True, punctuation_chars=True)
        lx.whitespace_split = True
        w = list(lx)
    except ValueError:
        return []
    out = []
    for i, t in enumerate(w):
        if t in (">", ">>", "&>", "&>>", ">|") and i + 1 < len(w):
            out.append(w[i + 1])
        elif os.path.basename(t) == "tee" and (i == 0 or w[i - 1] in ("|", "&&", ";")):
            out += [x for x in w[i + 1:] if not x.startswith("-")][:4]
    return out


def verb_act(v, tok):
    """#150's act for one buddy segment (ACT_ORDER)."""
    if v == "fleet" and len(tok) > 2 and tok[2] in VERBS:
        v = tok[2]
    if v == "release":
        return "release-park" if any(IN_RUN.match(t) for t in tok) else "release"
    if v in ("msg", "wait", "claim", "inbox"):
        return v
    return "look" if v in LOOK_VERBS else "other-buddy"


def bool_flag(args, name):
    """A Go boolean flag as `buddy` parses it: `--name`, `-name`, or either
    with `=<value>`, on unless the value is one strconv.ParseBool reads as
    false (`--block=true` read as no block, Codex code pass)."""
    for t in args:
        f, eq, v = t.partition("=")
        if f in ("--" + name, "-" + name) and not (eq and v in GO_FALSE):
            return True
    return False


def wait_kind(tok):
    """#185: the wait kind of one `buddy [fleet] wait` segment (WAIT_KINDS)."""
    a = tok[3:] if tok[1] == "fleet" else tok[2:]
    if a and a[0] in WAIT_SUBS:
        return "not-a-wait"
    k = ("mail" if bool_flag(a, "for-mail") else
         "claim" if any(WAIT_ON.match(t) for t in a) else "timer")
    return k if bool_flag(a, "block") else k + "-noblock"


def task_end(text):
    """#185: a background job's end from its notice (WAIT_ENDS), never its text."""
    head = text.split("</task-notification>", 1)[0]
    if "</summary>" not in head:
        return "other"
    summary = head.rsplit("</summary>", 1)[0]
    m = TASK_EXIT.search(summary)
    if m:
        return WAIT_EXITS.get(m.group(1) or m.group(2), "other")
    return "stopped" if TASK_STOPPED.search(summary) else "other"


def turn_class(ncalls, acts):
    """#185: a turn's class (TURN_CLASSES) from how many of its requests made
    a tool call and the acts of every call in it."""
    if not ncalls:
        return "no-call"
    if acts <= REARM_ACTS:
        return "rearm-only"
    return "coord-only" if acts <= REARM_ACTS | COORD_ACTS else "work"


def judge(cmd, depth=0):
    """-> (verbs in order, other segment count, has_commit, test segments,
    non-test segments, buddy segments found inside a substitution, acts: the
    #150 act of each outer segment, waits: the #185 wait kind of each outer
    wait segment, marks: #218's lane starts and run claims, outer only)."""
    verbs, other, commit, ntest, nontest, insub, acts, waits = [], 0, False, 0, 0, 0, set(), []
    marks = []
    segs = split_segments(cmd)
    if not depth:
        for i, s in enumerate(segs):
            tg = note_targets(s)
            if s.endswith(">") and i + 1 < len(segs):
                tg += tokens(segs[i + 1])[:1]  # `>| f`: split_segments cut at the `|`
            if any(STATE_NOTE.search(t) for t in tg):
                acts.add("state-note")
    for s in segs:
        bodies, outer = substitutions(s) if depth < SUBST_DEPTH else ([], s)
        tok = strip_prefix(tokens(outer))
        v = buddy_verb(tok)
        if not depth:
            marks += launch_marks(v, tok)
        if v is not None:
            verbs.append(v)
            if depth:
                insub += 1
            if not (v == "mem" and len(tok) > 2 and tok[2] == "admit"):
                nontest += 1
                if not depth:
                    acts.add(verb_act(v, tok))
                    if verb_act(v, tok) == "wait":
                        waits.append(wait_kind(tok))
        elif is_git_commit(tok):
            commit = True
            other += 1
            nontest += 1
            acts.add("commit")
        elif not tok or tok[0] in FILLER_FIRST or tok[0] in FRAME_FIRST:
            pass
        else:
            other += 1
            if TEST_CMD.match(" ".join(tok)):
                ntest += 1
                acts.add("test-run")
            elif tok[0] not in TEST_FILLER:
                nontest += 1
                acts.add(work_act(tok))
            elif tok[0] in PIPE_SINKS:
                acts.add("read")
        # A substitution adds its buddy segments and nothing else: the work
        # inside one serves the command around it (`buddy wait --ready
        # "$(git rev-parse HEAD)"` is a wait), so it neither makes a call
        # other work nor a test run. #149 read it so; moving that line would
        # move its coordination-only share (1,048 -> 1,034 requests, week of
        # 11-16, measured).
        for body in bodies:
            sv, _so, _sc, _st, _sn, si, _sa, _sw, _sm = judge(body, depth + 1)
            verbs += sv
            insub += si
    return verbs, other, commit, ntest, nontest, insub, acts, waits, marks


def classify_bash(cmd):
    """-> dict(verb=first or None, verbs, coord, commit, testonly, loose, insub,
    acts). A test-only call's acts are test-run alone: a `| tail` or a
    `buddy mem admit` wrapper is the cost of running it."""
    verbs, other, commit, ntest, nontest, insub, acts, waits, marks = judge(cmd)
    if ntest > 0 and nontest == 0:
        acts = {"test-run"} | (acts & {"state-note"})
    loose = 0
    if not verbs:
        for m in LOOSE_BUDDY.finditer(cmd):
            w = m.group(0).split()[-1]
            loose = max(loose, 2 if w in VERBS else 1)
    return dict(verb=verbs[0] if verbs else None, verbs=verbs, coord=bool(verbs) and other == 0,
                commit=commit, testonly=ntest > 0 and nontest == 0, loose=loose, insub=insub,
                acts=acts, waits=waits, marks=marks)


# ---------------------------------------------------------------- per file
def text_of(content):
    if isinstance(content, str):
        return content, 0
    if isinstance(content, list):
        parts, nontext = [], 0
        for b in content:
            if isinstance(b, dict):
                if b.get("type") == "text" or "text" in b:
                    t = b.get("text")
                    parts.append(t if isinstance(t, str) else "")
                else:
                    nontext += 1
            elif isinstance(b, str):
                parts.append(b)
        return "".join(parts), nontext
    return "", 0


def blen(s):
    return len(s.encode("utf-8", "surrogatepass"))


def first_kind(s, table):
    for name, needles in table:
        for nd in needles:
            if nd in s:
                return name
    return None


def senders_of(s):
    """The mail-sender classes of the inbox lines in s (#150), never a label."""
    out = set()
    for m in INBOX_SENDER.finditer(s):
        lb = m.group(2)
        out.add("operator" if lb == "operator" or lb.startswith("operator (") else
                "coordinator" if lb.startswith("orc-") else "peer")
    return frozenset(out)


def digest(v):
    """A value held to tell two apart, never printed (#218)."""
    return hashlib.sha1(v.encode("utf-8", "surrogatepass")).hexdigest()[:16]


def inbox_reads(s):
    """#218: (the kinds of the inbox lines in s, digests of their peer-class
    senders' labels). A kind is hand-on (release --to's notice), lane-mail
    (any other line from a peer) or other-mail (the operator, a coordinator)."""
    kinds, lanes = set(), set()
    for m in INBOX_LINE.finditer(s):
        lb = m.group(1) if m.group(1) is not None else (m.group(2) or "")
        peer = not (lb == "operator" or lb.startswith("operator (") or lb.startswith("orc-"))
        if m.group(3):
            kinds.add("hand-on")
        else:
            kinds.add("lane-mail" if peer else "other-mail")
        if peer and lb:
            lanes.add(digest(lb.split(" (", 1)[0]))  # `--from <tag>` reads "<label> (<tag>)"
    return frozenset(kinds), frozenset(lanes)


def wake_cause(trig, kind, end, kinds):
    """#218: a coordinator turn's cause (WAKE_CAUSES). kind and end are its
    wait's (task:wait only); kinds, the inbox line kinds read in the turn."""
    if trig == "operator-typed":
        return "operator"
    if trig == "peer:buddy-wake" or (trig == "task:wait" and kind == "mail" and end == "landed"):
        for k in ("lane-mail", "other-mail", "hand-on"):
            if k in kinds:
                return k
        return "mail-unread"
    if trig == "peer:session":
        return "peer-message"
    if trig == "task:wait":
        return "mail-wait-replaced" if kind == "mail" and end == "replaced" else "wait-other"
    if trig in BG_JOBS:
        return "background-job"
    return "keep-alive" if trig == "scheduled" else "other"


def launch_marks(v, tok):
    """#218: ("lane", digest) for a lane start, ("run", digest) for a run's
    forming claim, from one stripped segment (v its buddy verb or None)."""
    if v == "claim":
        a = tok[2:]
        sc = [m.group(1) if m.group(1) is not None else (a[i + 1] if i + 1 < len(a) else "")
              for i, t in enumerate(a) for m in [SCOPE_FLAG.match(t)] if m]
        if a and not a[0].startswith("-") and SLOT_MAIN in sc and not bool_flag(a, "dry-run"):
            return [("run", digest(a[0]))]
        return []
    if v is not None or not tok:
        return []
    w = os.path.basename(tok[0])
    if w == "herdr" and tok[1:3] == ["agent", "start"] and len(tok) > 3 and not tok[3].startswith("-"):
        return [("lane", digest(tok[3]))]
    if w == "claude" and "--bg" in tok:
        for i, t in enumerate(tok[:-1]):
            if t in ("-n", "--name"):
                return [("lane", digest(tok[i + 1]))]
    return []


def turn_trigger(o, m):
    """A user record's turn-start kind (#150), or None if it starts no turn.
    task: triggers come back as ("task", tool_use_id) for aggregate to
    resolve against the call that started the job."""
    if o.get("isSidechain") or o.get("turnCompanion"):
        return None
    c = m.get("content")
    if isinstance(c, list) and any(isinstance(b, dict) and b.get("type") == "tool_result" for b in c):
        return None
    to = o.get("turnOrigin")
    if not isinstance(to, str):
        if o.get("isMeta") or not c:
            return None
        return "other"
    if to == "human":
        return "operator-typed"
    if to == "peer":
        og = o.get("origin") if isinstance(o.get("origin"), dict) else {}
        body = og.get("body") if isinstance(og.get("body"), str) else text_of(c)[0]
        if WAKE_LINE.fullmatch(body.strip()):
            return "peer:buddy-wake"
        if "handback" in og or "senderTaskId" in og:
            return "peer:subagent-handback"
        return "peer:session"
    if to == "task_notification":
        mt = TASK_NOTE.search(text_of(c)[0][:2000])
        return ("task", mt.group(1) if mt else "")
    if to == "scheduled":
        return "scheduled"
    return "other"


def parse_ts(s):
    if not isinstance(s, str) or not s:
        return None
    try:
        return dt.datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp()
    except ValueError:
        return None


def num(v):
    return v if isinstance(v, int) and v > 0 else 0


def parse_file(job):
    path, project, subfile, session = job
    R = dict(path=path, project=project, sub=subfile, session=session, first_ts=None,
             bad=0, lines=0, reqs={}, tools={}, results={}, metas={}, hooks=[], compacts=[], turns=[],
             synth=0, nontext_results=0, deny_python_hook=0, deny_unmatched=0, orc=False, ends={})
    reqs, tools, results = R["reqs"], R["tools"], R["results"]
    try:
        fh = open(path, "r", encoding="utf-8", errors="replace")
    except OSError:
        R["bad"] = -1
        return R
    with fh:
        for ordn, line in enumerate(fh):
            R["lines"] += 1
            if SKIP_PREFIX.match(line):
                continue
            try:
                o = json.loads(line)
            except ValueError:
                R["bad"] += 1
                continue
            if not isinstance(o, dict):
                R["bad"] += 1
                continue
            t = o.get("type")
            ts = parse_ts(o.get("timestamp"))
            if ts is not None and (R["first_ts"] is None or ts < R["first_ts"]):
                R["first_ts"] = ts
            side = bool(o.get("isSidechain")) or subfile
            uuid = o.get("uuid") if isinstance(o.get("uuid"), str) else ""
            m = o.get("message") if isinstance(o.get("message"), dict) else {}
            if t == "assistant":
                if m.get("model") == "<synthetic>":
                    R["synth"] += 1
                    continue
                mid = m.get("id") or o.get("requestId") or ("uuid:" + uuid)
                if not isinstance(mid, str):
                    mid = "uuid:" + uuid
                u = m.get("usage") if isinstance(m.get("usage"), dict) else {}
                r = reqs.get(mid)
                if r is None:
                    r = reqs[mid] = [ordn, ts, 0, 0, 0, 0, side, []]
                r[2] = max(r[2], num(u.get("input_tokens")))
                r[3] = max(r[3], num(u.get("cache_read_input_tokens")))
                r[4] = max(r[4], num(u.get("cache_creation_input_tokens")))
                r[5] = max(r[5], num(u.get("output_tokens")))
                content = m.get("content")
                for b in content if isinstance(content, list) else []:
                    if not isinstance(b, dict) or b.get("type") != "tool_use":
                        continue
                    tid = b.get("id")
                    if not isinstance(tid, str):
                        continue
                    name = b.get("name") if isinstance(b.get("name"), str) else ""
                    inp = b.get("input") if isinstance(b.get("input"), dict) else {}
                    info = {"name": name, "mid": mid}
                    if name == "Bash":
                        cmd = inp.get("command") if isinstance(inp.get("command"), str) else ""
                        info.update(classify_bash(cmd))
                        info["cbytes"] = blen(cmd)
                        info["tier"] = tier_call(cmd)  # #216: a tier run, table P3
                    elif name == "Skill":
                        sk = inp.get("skill") or inp.get("command") or ""
                        sk = sk.lstrip("/").split(":")[-1].strip() if isinstance(sk, str) else ""
                        info["skill"] = sk if sk in SKILLS else None
                    elif name == "Read":
                        fp = inp.get("file_path") if isinstance(inp.get("file_path"), str) else ""
                        info["skillfile"] = "/skills/buddy/" in fp or "/skills/buddy-fleet/" in fp
                        # a digest, held in memory to tell a re-read (#150)
                        info["rp"] = hashlib.sha1(fp.encode("utf-8", "surrogatepass")).hexdigest()[:16]
                        info["taskout"] = bool(TASK_OUT.search(fp))  # #185: a job's output file
                    elif name in EDIT_TOOLS:
                        fp = inp.get("file_path") or inp.get("notebook_path") or ""
                        info["statenote"] = isinstance(fp, str) and bool(STATE_NOTE.search(fp))
                    elif name == "SendMessage":
                        msg = inp.get("message") if isinstance(inp.get("message"), str) else ""
                        info["wake"] = bool(WAKE_LINE.fullmatch(msg.strip()))
                    r[7].append(tid)
                    tools[tid] = info
            elif t == "user":
                c = m.get("content")
                if isinstance(c, list):
                    src = o.get("sourceToolUseID")
                    for b in c:
                        if not isinstance(b, dict):
                            continue
                        if b.get("type") == "tool_result":
                            s, nontext = text_of(b.get("content"))
                            if nontext:
                                R["nontext_results"] += 1
                            iserr = bool(b.get("is_error"))
                            dk = None
                            pref = DENY_PREFIX.match(s) or DENY_ALT.match(s)
                            if iserr and pref:
                                rest = s[pref.end():]
                                head = rest[:1500]
                                if rest.startswith("["):
                                    # "[<hook command>]: reason": whose hook?
                                    cmdpart = rest[:rest.find("]:")] if "]:" in rest[:2000] else ""
                                    if "buddy" in cmdpart and "buddylist" not in cmdpart:
                                        dk = first_kind(head, DENY_KINDS)
                                    elif first_kind(head, DENY_KINDS):
                                        if "MEMORY GATE:" in head:
                                            dk = DENY_NONBUDDY_MEM
                                        R["deny_python_hook"] += 1
                                else:
                                    dk = first_kind(head, DENY_KINDS)
                            elif iserr and first_kind(s[:1500], DENY_KINDS[:6]):
                                R["deny_unmatched"] += 1
                            tid = b.get("tool_use_id")
                            if iserr and pref and isinstance(tid, str) and tid in tools:
                                tools[tid]["hookdenied"] = True  # #216: any hook's denial, P3
                            if isinstance(tid, str):
                                ti = tools.get(tid) or {}
                                ib = ("inbox" in (ti.get("verbs") or ())) or "BUDDY MESSAGES" in s
                                snd = senders_of(s) if ib else frozenset()
                                results[tid] = (ordn, blen(s), dk, bool(CLAIM_REFUSED.search(s)), side, snd,
                                                inbox_reads(s) if ib else None)
                        elif b.get("type") == "text" and isinstance(src, str) and o.get("isMeta"):
                            tx = b.get("text") if isinstance(b.get("text"), str) else ""
                            R["metas"][src] = R["metas"].get(src, 0) + blen(tx)
                if o.get("isCompactSummary"):
                    R["compacts"].append(ordn)
                trg = turn_trigger(o, m)
                if trg is not None:
                    R["turns"].append((ordn, trg))
                    if isinstance(trg, tuple):
                        R["ends"][ordn] = task_end(text_of(c)[0])
            elif t == "system":
                if o.get("subtype") == "compact_boundary":
                    R["compacts"].append(ordn)
            elif t == "attachment":
                a = o.get("attachment") if isinstance(o.get("attachment"), dict) else {}
                at = a.get("type") or ""
                ev = a.get("hookEvent") if isinstance(a.get("hookEvent"), str) and a.get("hookEvent") in HOOK_EVENTS else "(other)"
                txt = None
                if at == "hook_additional_context":
                    txt, _ = text_of(a.get("content"))
                elif at == "hook_success" and ev in ("SessionStart", "UserPromptSubmit"):
                    # PostToolUse's hook_success stdout duplicates its
                    # hook_additional_context, so only these two are read.
                    v = a.get("content")
                    txt = v if isinstance(v, str) and v else a.get("stdout")
                elif at == "hook_blocking_error" and ev == "Stop":
                    be = a.get("blockingError")
                    txt = be.get("blockingError") if isinstance(be, dict) else be
                if ev == "SessionStart" and isinstance(txt, str) and not o.get("isSidechain") and ORC_DIGEST.search(txt):
                    R["orc"] = True
                if isinstance(txt, str) and txt and any(mk in txt for mk in BUDDY_TEXT_MARKERS):
                    kind = first_kind(txt, HOOK_KINDS) or "other-BUDDY"
                    tu = a.get("toolUseID") or o.get("parentUuid") or uuid
                    key = (tu if isinstance(tu, str) else "", ev,
                           hashlib.sha1(txt.encode("utf-8", "surrogatepass")).hexdigest()[:16])
                    R["hooks"].append((ordn, ts, key, ev, kind, blen(txt), side, uuid,
                                       senders_of(txt) if kind == "inbox" else frozenset(),
                                       inbox_reads(txt) if kind == "inbox" else None))
    return R


# ---------------------------------------------------------------- helpers
def week_of(ts):
    d = dt.datetime.fromtimestamp(ts).date()
    return (d - dt.timedelta(days=d.weekday())).isoformat()


def pct(vals, p):
    if not vals:
        return 0
    v = sorted(vals)
    k = max(0, min(len(v) - 1, int(-(-p * len(v) // 100)) - 1))
    return v[k]


def median(vals):
    if not vals:
        return 0
    v = sorted(vals)
    n = len(v)
    return v[n // 2] if n % 2 else (v[n // 2 - 1] + v[n // 2]) / 2


def share(a, b):
    return "%.4f" % (a / b) if b else "NA"


def pc(a, b):
    return "%.1f" % (100.0 * a / b) if b else "NA"


def discover(root):
    jobs = []
    for proj in sorted(os.listdir(root)):
        pdir = os.path.join(root, proj)
        if not os.path.isdir(pdir):
            continue
        for dirpath, _dirnames, filenames in os.walk(pdir):
            rel = os.path.relpath(dirpath, pdir)
            for fn in sorted(filenames):
                if not fn.endswith(".jsonl"):
                    continue
                full = os.path.join(dirpath, fn)
                if rel == ".":
                    jobs.append((full, proj, False, fn[:-6]))
                else:
                    jobs.append((full, proj, True, rel.split(os.sep)[0]))
    return jobs


def repo_main_checkout(here):
    """The main checkout of the repository this script sits in, read from
    `.git` (a directory in the main checkout, a `gitdir:` file in a linked
    worktree), or None. No git subprocess: a report reads files only."""
    root = os.path.dirname(os.path.dirname(os.path.abspath(here)))
    g = os.path.join(root, ".git")
    if os.path.isdir(g):
        return root
    try:
        with open(g, "r", encoding="utf-8") as fh:
            line = fh.readline().strip()
    except OSError:
        return None
    if not line.startswith("gitdir:"):
        return None
    gd = line[len("gitdir:"):].strip()
    k = gd.rfind("/.git/worktrees/")
    return gd[:k] if k > 0 else None


def project_name(path):
    """Claude Code's project directory name for a cwd: every character that
    is not an ASCII letter or digit becomes '-'."""
    return re.sub(r"[^A-Za-z0-9]", "-", path)


# ---------------------------------------------------------------- aggregate
# The acts a READY step is made of (#150's one-step READY): a park, its
# message, the wake delivery, the wait, and the closing text.
READY_ACTS = frozenset(["release-park", "release", "msg", "wake-delivery", "wait",
                        "schedule-wakeup", "text-only"])


def call_acts(info, seen_reads):
    """One tool call's acts (ACT_ORDER), every one a Bash call holds: a park
    or a state note beside a msg still marks S's and U's boundaries (Codex
    code pass on #150). seen_reads holds the digests of the paths the
    session has Read so far; a Read adds its own."""
    if info["name"] == "Bash":
        acts = info.get("acts") or set()
        return set(acts) if acts else {"other-buddy" if info.get("verbs") else "other-bash"}
    return {call_act(info, seen_reads)}


def call_act(info, seen_reads):
    """A non-Bash tool call's act."""
    nm = info["name"]
    if nm.startswith(MCP_PREFIX):
        return "mcp-chat"
    if nm == "Skill":
        return "skill" if info.get("skill") else "other-tool"
    if nm == "SendMessage":
        return "wake-delivery" if info.get("wake") else "sendmessage-other"
    if nm == "ScheduleWakeup":
        return "schedule-wakeup"
    if nm in EDIT_TOOLS:
        return "state-note" if info.get("statenote") else "edit"
    if nm == "Read":
        rp = info.get("rp")
        if rp in seen_reads:
            return "re-read"
        seen_reads.add(rp)
        return "read"
    if nm in ("Grep", "Glob", "LSP"):
        return "read"
    if nm in JOB_TOOLS:
        return "job-control"
    if nm in ("Agent", "Task"):
        return "subagent"
    return "other-tool"


def aggregate(files, repo_prefix):
    files.sort(key=lambda r: (r["first_ts"] if r["first_ts"] is not None else 9e18, r["path"]))
    scopes = ("machine", "repo") if repo_prefix else ("machine",)
    dd = collections.defaultdict
    A = {s: dd(lambda: dd(float)) for s in scopes}
    PROMPTS = {s: dd(list) for s in scopes}
    SESS_WEEK = {s: dd(set) for s in scopes}
    BIG = {s: dd(set) for s in scopes}
    PREFIX = {s: dd(list) for s in scopes}
    C = {s: dd(lambda: [0, 0, 0, 0, 0.0, 0.0]) for s in scopes}
    DV = {s: collections.Counter() for s in scopes}
    F = {s: dd(lambda: [0, 0]) for s in scopes}
    SS = {s: [] for s in scopes}
    G = {s: dd(lambda: [0, 0]) for s in scopes}
    GCLAIM = {s: collections.Counter() for s in scopes}
    H = {s: dd(lambda: [0, 0]) for s in scopes}
    I = {s: dd(lambda: [0, 0]) for s in scopes}
    J = {s: dd(float) for s in scopes}
    K = {s: dd(list) for s in scopes}
    L = {s: dd(lambda: [0, 0]) for s in scopes}
    MB = {s: dd(lambda: [0, 0]) for s in scopes}
    MW = {s: dd(list) for s in scopes}
    NS = {s: dd(list) for s in scopes}
    # #150/#153 (docs/TAIL-HANDOFF-RESEARCH.md)
    P = {s: dd(lambda: [0, 0, 0]) for s in scopes}
    P2 = {s: dd(lambda: [0, 0]) for s in scopes}
    P3 = {s: dd(lambda: [0, 0]) for s in scopes}
    Q = {s: dd(lambda: [0, 0]) for s in scopes}
    Q2 = {s: collections.Counter() for s in scopes}
    Q3 = {s: dd(lambda: [0, 0]) for s in scopes}
    RW = {s: dd(float) for s in scopes}
    SP = {s: dd(list) for s in scopes}
    SP2 = {s: dd(lambda: [0, 0]) for s in scopes}
    TT = {s: dd(list) for s in scopes}
    T2 = {s: dd(lambda: [0, 0, 0, 0, 0]) for s in scopes}
    U = {s: dd(list) for s in scopes}
    U2 = {s: dd(lambda: [0, 0]) for s in scopes}
    U3 = {s: dd(lambda: [0, 0]) for s in scopes}
    # #185 (wake turns)
    V = {s: dd(lambda: [0, 0, 0]) for s in scopes}
    V2 = {s: dd(lambda: [0, 0, 0, 0]) for s in scopes}
    V3 = {s: dd(lambda: [0, 0, 0]) for s in scopes}
    V4 = {s: dd(lambda: [0, 0]) for s in scopes}
    # #218 (coordinator turns by cause; lanes, runs and coordinator sessions per week)
    W = {s: dd(lambda: [0, 0, 0]) for s in scopes}
    WL = {s: dd(set) for s in scopes}
    WR = {s: dd(set) for s in scopes}
    WS = {s: dd(set) for s in scopes}
    cav = collections.Counter()
    for k in ("files", "lines", "bad_lines", "unreadable_files", "synth", "dup_requests_dropped",
              "requests_no_ts", "compaction_boundaries", "tool_use_no_result", "hook_dup_dropped",
              "nontext_results", "deny_python_hook", "deny_candidates_unmatched",
              "denials_in_subagent_lines(not in G)", "calls_with_more_than_one_buddy_segment",
              "buddy_segments_inside_command_substitution",
              "bash_loose_buddy_mention_not_counted",
              "bash_loose_buddy_mention_not_counted_followed_by_a_verb_name",
              "task_notification_job_call_not_found", "main_requests_before_any_turn_start"):
        cav[k] += 0
    seen_mid, seen_tid, seen_res, seen_hook = set(), set(), set(), set()

    for R in files:
        cav["files"] += 1
        cav["lines"] += R["lines"]
        if R["bad"] < 0:
            cav["unreadable_files"] += 1
        else:
            cav["bad_lines"] += R["bad"]
        cav["synth"] += R["synth"]
        cav["nontext_results"] += R["nontext_results"]
        cav["deny_python_hook"] += R["deny_python_hook"]
        cav["deny_candidates_unmatched"] += R["deny_unmatched"]
        sc = ["machine"]
        if repo_prefix and (R["project"] == repo_prefix or R["project"].startswith(repo_prefix + "-")):
            sc.append("repo")
        sess = R["session"]
        for res_ in R["results"].values():
            if res_[2] and res_[4]:
                cav["denials_in_subagent_lines(not in G)"] += 1
        mains = []
        for mid, r in R["reqs"].items():
            if mid in seen_mid:
                cav["dup_requests_dropped"] += 1
                continue
            seen_mid.add(mid)
            if r[1] is None:
                cav["requests_no_ts"] += 1
                continue
            prompt = r[2] + r[3] + r[4]
            wk = week_of(r[1])
            if r[6]:
                for s in sc:
                    L[s][wk][0] += 1
                    L[s][wk][1] += prompt
                continue
            mains.append((r[0], mid, r, prompt, wk))
        mains.sort(key=lambda x: x[0])
        if not mains:
            continue
        ords = [x[0] for x in mains]
        comps = sorted(R["compacts"])
        cav["compaction_boundaries"] += len(comps)

        def later(o):
            # later main requests in this file, up to the next compaction
            lo = bisect.bisect_right(ords, o)
            nc = bisect.bisect_right(comps, o)
            hi = len(ords)
            if nc < len(comps):
                hi = bisect.bisect_left(ords, comps[nc])
            return max(0, hi - lo)

        tools, results = R["tools"], R["results"]
        req_of = {mid: (o, prompt, wk) for (o, mid, r, prompt, wk) in mains}
        for s in sc:
            PREFIX[s][mains[0][4]].append(mains[0][3])
        last_edit_ord = None
        bucket = {}
        act, coordw, parks, notes, seen_reads = {}, set(), [], [], set()
        wacts, firstitem = {}, {}  # #185: a request's acts for its turn's class; D2's first item
        role = "coordinator" if R["orc"] or any(
            i.get("skill") == "buddy-fleet" and i["mid"] in req_of for i in tools.values()) else "other"
        for (o, mid, r, prompt, wk) in mains:
            for s in sc:
                w = A[s][wk]
                w["requests"] += 1
                w["prompt"] += prompt
                w["cache_read"] += r[3]
                w["cache_creation"] += r[4]
                w["output"] += r[5]
                PROMPTS[s][wk].append(prompt)
                SESS_WEEK[s][wk].add(sess)
                if prompt > HANDOFF_AT:
                    BIG[s][wk].add(sess)
            # a repeated assistant record repeats its tool ids (#150's re-read)
            tids = [t for t in dict.fromkeys(r[7]) if t not in seen_tid]
            seen_tid.update(tids)
            if not r[7]:
                bucket[o] = "3-text-only"
                act[o] = "text-only"
                wacts[o] = set()
                continue
            if not tids:
                bucket[o] = "5-other"
                act[o] = "other-tool"
                wacts[o] = {"other-tool"}
                continue
            kinds, firsts, alltest = set(), [], True
            wkinds, cacts = set(), set()
            for t in tids:
                info = tools[t]
                nm = info["name"]
                ca = call_acts(info, seen_reads)
                cacts |= ca
                # #185: reading a background job's output is job control there
                wkacts = wacts.setdefault(o, set())
                wkacts |= {"job-control"} if nm == "Read" and info.get("taskout") else ca
                if nm == "Bash" and info.get("coord") or nm.startswith(MCP_PREFIX) or (
                        nm == "Skill" and info.get("skill")) or (
                        nm == "SendMessage" and info.get("wake")) or nm == "ScheduleWakeup":
                    wkinds.add("coord")
                else:
                    wkinds.add("other")
                if nm == "Bash" and info.get("coord"):
                    kinds.add("coord")
                    firsts.append(info["verb"])
                elif nm.startswith(MCP_PREFIX):
                    kinds.add("coord")
                    tl = nm[len(MCP_PREFIX):]
                    firsts.append("mcp:" + (tl if tl in MCP_TOOLS else "(other)"))
                elif nm == "Skill" and info.get("skill"):
                    kinds.add("coord")
                    firsts.append("skill:" + info["skill"])
                elif nm == "Bash" and info.get("verb"):
                    kinds.add("buddy")
                else:
                    kinds.add("other")
                if not (nm == "Bash" and info.get("testonly")):
                    alltest = False
                if nm in EDIT_TOOLS or (nm == "Bash" and info.get("commit")):
                    last_edit_ord = o
            act[o] = min(cacts, key=ACT_ORDER.index)
            if "release-park" in cacts:
                parks.append(o)
            if "state-note" in cacts:
                notes.append(o)
            if wkinds == {"coord"}:
                coordw.add(o)
                for s in sc:
                    RW[s][(wk, "coordw_req")] += 1
                    RW[s][(wk, "coordw_prompt")] += prompt
            if kinds == {"coord"}:
                bucket[o] = "1-coord-only"
                for s in sc:
                    w = A[s][wk]
                    w["coord_req"] += 1
                    w["coord_prompt"] += prompt
                    w["coord_output"] += r[5]
                    DV[s][(wk, firsts[0])] += 1
                firstitem[o] = firsts[0]
            elif alltest:
                bucket[o] = "4-test-run"
            elif kinds & {"coord", "buddy"}:
                bucket[o] = "2-mixed"
            else:
                bucket[o] = "5-other"
            if kinds != {"coord"} and kinds & {"coord", "buddy"}:
                for s in sc:
                    A[s][wk]["mixed_req"] += 1
        # per tool call (C, G, H, I), main thread
        for t, info in tools.items():
            if info["mid"] not in req_of:
                continue
            o, _, wk = req_of[info["mid"]]
            res = results.get(t)
            if res is None:
                cav["tool_use_no_result"] += 1
            elif (sess, t) in seen_res:
                continue
            seen_res.add((sess, t))
            rbytes = res[1] if res else 0
            nm = info["name"]
            if (nm == "SendMessage" and info.get("wake")) or nm == "ScheduleWakeup":
                key_ = "wake_calls" if nm == "SendMessage" else "schedule_calls"
                for s in sc:
                    RW[s][(wk, key_)] += 1
            if nm == "Bash" and info.get("verb"):
                vs = info["verbs"]
                if len(vs) > 1:
                    cav["calls_with_more_than_one_buddy_segment"] += 1
                cav["buddy_segments_inside_command_substitution"] += info["insub"]
                for s in sc:
                    c = C[s][(wk, info["verb"])]
                    c[0] += 1
                    c[1] += info["cbytes"]
                    c[2] += rbytes
                    for v in vs:
                        cv = C[s][(wk, v)]
                        cv[3] += 1
                        cv[4] += info["cbytes"] / len(vs)
                        cv[5] += rbytes / len(vs)
                    J[s][(wk, "C")] += (info["cbytes"] + rbytes) / 4 * later(o)
                if "claim" in vs and res and res[3]:
                    for s in sc:
                        GCLAIM[s][wk] += 1
            elif nm == "Bash" and info.get("loose"):
                cav["bash_loose_buddy_mention_not_counted"] += 1
                if info["loose"] == 2:
                    cav["bash_loose_buddy_mention_not_counted_followed_by_a_verb_name"] += 1
            if res and res[2]:
                for s in sc:
                    g = G[s][(wk, res[2])]
                    g[0] += 1
                    g[1] += rbytes
                    J[s][(wk, "G")] += rbytes / 4 * later(res[0])
            if nm == "Skill" and info.get("skill"):
                mb = R["metas"].get(t, 0)
                for s in sc:
                    h = H[s][(wk, "skill:" + info["skill"])]
                    h[0] += 1
                    h[1] += rbytes + mb
                    J[s][(wk, "H")] += (rbytes + mb) / 4 * later(o)
            if nm == "Read" and info.get("skillfile"):
                for s in sc:
                    h = H[s][(wk, "read:skills/buddy*")]
                    h[0] += 1
                    h[1] += rbytes
                    J[s][(wk, "H")] += rbytes / 4 * later(o)
            if nm.startswith(MCP_PREFIX):
                tl = nm[len(MCP_PREFIX):]
                tl = tl if tl in MCP_TOOLS else "(other)"
                for s in sc:
                    x = I[s][(wk, tl)]
                    x[0] += 1
                    x[1] += rbytes
                    J[s][(wk, "I")] += rbytes / 4 * later(o)
        # hook text (F)
        ssb = 0
        inbox_ords, handoff_ords, hook_list = [], [], []
        reads = []  # #218: (ord, week, inbox reads) of the main thread
        for (o, ts, key, ev, kind, nb, side, uuid, snd, ib) in R["hooks"]:
            if side or ts is None:
                continue
            k2 = (sess, key)
            if k2 in seen_hook or (uuid and uuid in seen_hook):
                cav["hook_dup_dropped"] += 1
                continue
            seen_hook.add(k2)
            if uuid:
                seen_hook.add(uuid)
            wk = week_of(ts)
            for s in sc:
                f = F[s][(wk, ev, kind)]
                f[0] += 1
                f[1] += nb
                J[s][(wk, "F")] += nb / 4 * later(o)
            if ev == "SessionStart":
                ssb += nb
            hook_list.append((o, kind, snd))
            if ib is not None:
                reads.append((o, wk, ib))
            if kind == "inbox":
                inbox_ords.append(o)
            elif kind == "handoff-size":
                handoff_ords.append(o)
        for s in sc:
            SS[s].append(ssb)
        # #150/#153: each main request's trigger, mail sender and the buddy
        # hook text since the previous request
        turns = sorted(R["turns"])
        t_ords = [x[0] for x in turns]
        # #218: inbox reads in results join the hook's, each keyed by its request's week
        for t, v in results.items():
            if len(v) > 6 and v[6] is not None and not v[4] and (tools.get(t) or {}).get("mid") in req_of:
                reads.append((v[0], req_of[tools[t]["mid"]][2], v[6]))
        reads.sort(key=lambda x: x[0])
        r_ords = [x[0] for x in reads]
        if role == "coordinator":
            for (_o, rw, ib) in reads:
                for s in sc:
                    WL[s][rw] |= ib[1]
            for info in tools.values():
                if info["mid"] not in req_of:
                    continue
                for (mk, dg) in info.get("marks") or ():
                    for s in sc:
                        (WL if mk == "lane" else WR)[s][req_of[info["mid"]][2]].add(dg)
        mail = sorted([(h[0], h[2]) for h in hook_list if h[2]] +
                      [(v[0], v[5]) for v in results.values() if v[5] and not v[4]])
        m_ords = [x[0] for x in mail]
        h_ords = [h[0] for h in hook_list]
        trig, first, mcls, hk, tstart = {}, {}, {}, {}, {}
        resolved = {}  # a task notification, resolved once (its caveat counts notifications)
        tjob = {}  # #185: a task:wait turn's start -> the call that started its job
        prev = -1
        for (o, mid, r, prompt, wk) in mains:
            i = bisect.bisect_left(t_ords, o) - 1
            if i < 0:
                trig[o], ts0 = "(none)", -1
                cav["main_requests_before_any_turn_start"] += 1
            else:
                ts0, tg = turns[i]
                if isinstance(tg, tuple) and i in resolved:
                    tg = resolved[i]
                elif isinstance(tg, tuple):
                    ji = tools.get(tg[1])
                    if ji is None:
                        tg = "task:other"
                        cav["task_notification_job_call_not_found"] += 1
                    elif ji["name"] == "Bash" and ("wait" in (ji.get("verbs") or ()) or
                                                   "wait" in (ji.get("acts") or ())):
                        tg = "task:wait"  # `buddy fleet wait` too
                        tjob[ts0] = ji
                    elif ji["name"] == "Bash" and ji.get("testonly"):
                        tg = "task:test"
                    elif ji["name"] in ("Agent", "Task"):
                        tg = "task:subagent"
                    else:
                        tg = "task:other"
                    resolved[i] = tg
                trig[o] = tg
            tstart[o] = ts0
            first[o] = prev < ts0 or prev < 0
            cl = set()
            for j in range(bisect.bisect_right(m_ords, ts0), bisect.bisect_left(m_ords, o)):
                cl |= mail[j][1]
            mcls[o] = "none" if not cl else next(iter(cl)) if len(cl) == 1 else "mixed"
            hk[o] = {hook_list[j][1] for j in range(bisect.bisect_right(h_ords, prev),
                                                     bisect.bisect_left(h_ords, o))}
            prev = o
        # T: every turn by its trigger, keyed by the week of its first request
        tsize, tprompt = collections.Counter(), collections.Counter()
        for x in mains:
            tsize[tstart[x[0]]] += 1
            tprompt[tstart[x[0]]] += x[3]
        # #185: each turn's class, from every call its requests made
        tacts, tcalls = dd(set), collections.Counter()
        for x in mains:
            tacts[tstart[x[0]]] |= wacts[x[0]]
            tcalls[tstart[x[0]]] += 1 if x[2][7] else 0
        ptrig, pturn = None, None
        for (o, mid, r, prompt, wk) in mains:
            for s in sc:
                Q3[s][(wk, act[o])][0] += 1
                Q3[s][(wk, act[o])][1] += prompt
            if bucket.get(o) == "1-coord-only":
                it = firstitem[o] if firstitem[o] in ("wait", "msg") else "other"
                for s in sc:
                    v3 = V3[s][(wk, role, it, trig[o])]
                    v3[0] += 1
                    v3[1] += prompt
                    v3[2] += "wait-owed" in hk[o]
            if first[o] and trig[o] in WAKE_TRIGGERS:
                t0 = tstart[o]
                cls = turn_class(tcalls[t0], tacts[t0])
                wj = (tjob.get(t0) or {}).get("waits") or []
                kind = next((k for k in wj if k != "not-a-wait"), "not-a-wait")
                for s in sc:
                    v = V[s][(wk, role, trig[o], cls)]
                    v[0] += 1
                    v[1] += tsize[t0]
                    v[2] += tprompt[t0]
                    if trig[o] == "task:wait":
                        v2 = V2[s][(wk, role, kind, R["ends"].get(t0, "other"))]
                        v2[0] += 1
                        v2[1] += tsize[t0]
                        v2[2] += tprompt[t0]
                        v2[3] += cls in ("no-call", "rearm-only")
            if first[o] and role == "coordinator":
                t0 = tstart[o]
                wj = (tjob.get(t0) or {}).get("waits") or []
                kind = next((k for k in wj if k != "not-a-wait"), "not-a-wait")
                nx = t_ords[bisect.bisect_right(t_ords, t0)] if bisect.bisect_right(t_ords, t0) < len(t_ords) else 1 << 62
                kinds = set()
                for (ro, _rw, ib) in reads[bisect.bisect_right(r_ords, t0):bisect.bisect_left(r_ords, nx)]:
                    kinds |= ib[0]
                cause = wake_cause(trig[o], kind, R["ends"].get(t0, "other"), kinds)
                for s in sc:
                    w_ = W[s][(wk, cause)]
                    w_[0] += 1
                    w_[1] += tsize[t0]
                    w_[2] += tprompt[t0]
                    WS[s][wk].add(sess)
            if first[o]:
                for s in sc:
                    TT[s][(wk, trig[o])].append((prompt, tsize[tstart[o]], tprompt[tstart[o]]))
                pair = (ptrig, trig[o])
                if pair in DOUBLE_WAKE:
                    for s in sc:
                        t2 = T2[s][(wk, pair[0] + ">" + pair[1])]
                        t2[0] += 1
                        t2[1] += tsize[pturn]
                        t2[2] += tprompt[pturn]
                        t2[3] += tsize[tstart[o]]
                        t2[4] += tprompt[tstart[o]]
                ptrig, pturn = trig[o], tstart[o]
        # tail (K, M), keyed by the week of the last edit/commit
        if last_edit_ord is not None:
            tail = [x for x in mains if x[0] > last_edit_ord]
            le = [x for x in mains if x[0] == last_edit_ord][0]
            wk = le[4]
            for s in sc:
                K[s][wk].append((len(tail), sum(x[3] for x in tail)))
                for x in tail:
                    mb = MB[s][(wk, bucket.get(x[0], "5-other"))]
                    mb[0] += 1
                    mb[1] += x[3]
                    o = x[0]
                    p_ = P[s][(wk, trig[o])]
                    p_[0] += 1
                    p_[1] += 1 if first[o] else 0
                    p_[2] += x[3]
                    for key_, tab in (((wk, mcls[o]), P2), ((wk, act[o]), Q)):
                        tab[s][key_][0] += 1
                        tab[s][key_][1] += x[3]
                    for kd in hk[o] or {"none"}:
                        P3[s][(wk, kd)][0] += 1
                        P3[s][(wk, kd)][1] += x[3]
                    Q2[s][(wk, trig[o], act[o])] += 1
                    RW[s][(wk, "tail_coord_req")] += bucket.get(o) == "1-coord-only"
                    RW[s][(wk, "tail_coordw_req")] += o in coordw
                    RW[s][(wk, "tail_coordw_prompt")] += x[3] if o in coordw else 0
            ib = [i for i in inbox_ords if i > last_edit_ord]
            after_inbox = sum(1 for x in tail if x[0] > min(ib)) if ib else 0
            minutes = (mains[-1][2][1] - le[2][1]) / 60.0
            for s in sc:
                MW[s][wk].append((after_inbox, minutes))
        # V4 (#185): each Stop held for the owed-wait line, by what the request
        # after it did, keyed by that request's week
        for (ho, kind, _snd) in hook_list:
            if kind != "wait-owed":
                continue
            nx = bisect.bisect_right(ords, ho)
            # what opened the turn AFTER the held one: the session's own job, or mail?
            after = next((trig[x[0]] for x in mains[nx:] if tstart[x[0]] != tstart[mains[nx][0]]), "(none)")
            key_ = ((mains[nx][4], role, act[mains[nx][0]], after) if nx < len(mains) else
                    (mains[-1][4], role, "(no request)", "(none)"))
            for s in sc:
                V4[s][key_][0] += 1
                V4[s][key_][1] += mains[nx][3] if nx < len(mains) else 0
        # handoff overrun (N), keyed by the week of the session's last request
        mx = max(x[3] for x in mains)
        over = [x for x in mains if x[3] > HANDOFF_AT]
        aft = None
        if handoff_ords:
            h0 = min(handoff_ords)
            a = [x for x in mains if x[0] > h0]
            aft = (len(a), sum(x[3] for x in a))
        for s in sc:
            NS[s][mains[-1][4]].append((mx, len(over), sum(x[3] for x in over), aft,
                                        sum(x[3] for x in mains)))
        # SP: the READY turn (the turn holding the last park) and what follows
        # it, keyed by the week of that park
        if parks:
            pk = max(parks)
            pwk = [x for x in mains if x[0] == pk][0][4]
            ready = [x for x in mains if x[0] >= pk and tstart[x[0]] == tstart[pk]]
            after = [x for x in mains if x[0] > pk and tstart[x[0]] != tstart[pk]]
            for s in sc:
                SP[s][pwk].append((len(ready), sum(x[3] for x in ready), len(after),
                                   sum(x[3] for x in after),
                                   sum(1 for x in ready if act[x[0]] in READY_ACTS)))
                for x in after:
                    sp = SP2[s][(pwk, trig[x[0]], mcls[x[0]])]
                    sp[0] += 1
                    sp[1] += x[3]
        # U: after the first handoff notice (#153), keyed as N
        if handoff_ords:
            h0 = min(handoff_ords)
            a = [x for x in mains if x[0] > h0]
            nts = [o for o in notes if o > h0]
            for x in a:
                o = x[0]
                ph = ("0-no-note" if not nts else "1-to-note" if o < nts[0] else
                      "2-note" if o in nts else "3-after-note" if o > nts[-1] else "2-note")
                for s in sc:
                    U2[s][(mains[-1][4], ph, act[o])][0] += 1
                    U2[s][(mains[-1][4], ph, act[o])][1] += x[3]
                    U3[s][(mains[-1][4], trig[o])][0] += 1
                    U3[s][(mains[-1][4], trig[o])][1] += x[3]
            to_note = sum(1 for x in a if nts and x[0] < nts[0])
            for s in sc:
                U[s][mains[-1][4]].append((len(a), sum(x[3] for x in a), bool(nts), to_note,
                                           sum(1 for x in a if nts and x[0] > nts[-1])))
    return dict(scopes=scopes, A=A, PROMPTS=PROMPTS, SESS_WEEK=SESS_WEEK, BIG=BIG, PREFIX=PREFIX,
                C=C, DV=DV, F=F, SS=SS, G=G, GCLAIM=GCLAIM, H=H, I=I, J=J, K=K, L=L, MB=MB,
                MW=MW, NS=NS, P=P, P2=P2, P3=P3, Q=Q, Q2=Q2, Q3=Q3, RW=RW, SP=SP, SP2=SP2, TT=TT, T2=T2,
                U=U, U2=U2, U3=U3, V=V, V2=V2, V3=V3, V4=V4, W=W, WL=WL, WR=WR, WS=WS, cav=cav)


TAIL_BUCKETS = ["1-coord-only", "2-mixed", "3-text-only", "4-test-run", "5-other"]


# ---------------------------------------------------------------- print
def render(X, lastn, out):
    A, L = X["A"], X["L"]
    # A week with hook text and no request still has F rows (Codex, #165).
    allweeks = sorted(set(A["machine"].keys()) | set(L["machine"].keys()) |
                      {k[0] for k in X["F"]["machine"]})
    if lastn:
        allweeks = allweeks[-lastn:]

    def table(title, header, rows):
        out.write("\n## %s\n" % title)
        out.write("\t".join(header) + "\n")
        for r in rows:
            out.write("\t".join(str(x) for x in r) + "\n")

    for s in X["scopes"]:
        weeks = [w for w in allweeks if w in A[s] or w in L[s] or
                 any(k[0] == w for k in X["F"][s])]
        W = A[s]
        ns = X["NS"][s]
        rows = []
        for wk in weeks:
            w = W[wk]
            v = ns[wk]
            ntok = sum(x[2] for x in v)
            cr = w["cache_read"]
            tail_tok = sum(x[1] for x in X["K"][s][wk])
            rows.append((wk, int(w["requests"]), pc(w["coord_prompt"], w["prompt"]),
                         pc(X["J"][s][(wk, "H")], cr), pc(X["J"][s][(wk, "C")], cr),
                         pc(X["J"][s][(wk, "F")], cr), pc(tail_tok, w["prompt"]),
                         pc(ntok, sum(x[4] for x in v)),
                         "%.1f" % (1000.0 * X["DV"][s][(wk, "wait")] / w["requests"]) if w["requests"] else "NA"))
        table("SUMMARY #149's headline columns, percent (definitions: request, coordination-only, "
              "carried, tail, above 300k) scope=%s" % s,
              ["week", "requests", "coord_only_pct_prompt", "carried_pct_cr_skills",
               "carried_pct_cr_verbs", "carried_pct_cr_hooks", "tail_pct_prompt",
               "above_300k_pct_prompt_of_sessions_ended", "wait_only_per_1000_requests"], rows)
        rows = []
        for wk in weeks:
            w = W[wk]
            pr = X["PROMPTS"][s][wk]
            rows.append((wk, len(X["SESS_WEEK"][s][wk]), int(w["requests"]), int(w["prompt"]),
                         int(w["cache_read"]), int(w["cache_creation"]), int(w["output"]),
                         int(median(pr)), pct(pr, 90), len(X["BIG"][s][wk])))
        table("A volume (main threads) scope=%s" % s,
              ["week", "sessions", "requests", "prompt_tok", "cache_read", "cache_creation",
               "output_tok", "median_prompt", "p90_prompt", "sessions_max_prompt_gt_300k"], rows)
        rows = []
        for wk in weeks:
            v = X["PREFIX"][s][wk]
            rows.append((wk, len(v), int(median(v)), pct(v, 90)))
        table("B session prefix: first-request prompt size, by week of that request scope=%s" % s,
              ["week", "sessions", "median_first_prompt", "p90_first_prompt"], rows)
        rows = []
        for (wk, verb), c in sorted(X["C"][s].items()):
            if wk in weeks:
                rows.append((wk, verb, c[0], c[1], c[2], c[3], int(round(c[4])), int(round(c[5]))))
        table("C buddy verb Bash calls: calls/bytes by the call's first verb (#149), segments by each "
              "segment's verb, the call's bytes split evenly over its segments scope=%s" % s,
              ["week", "verb", "calls", "command_bytes", "result_bytes", "segments",
               "segment_command_bytes", "segment_result_bytes"], rows)
        rows = []
        for wk in weeks:
            w = W[wk]
            rows.append((wk, int(w["coord_req"]), share(w["coord_req"], w["requests"]),
                         int(w["coord_prompt"]), share(w["coord_prompt"], w["prompt"]),
                         int(w["coord_output"])))
        table("D coordination-only requests scope=%s" % s,
              ["week", "coord_only_requests", "share_of_requests", "coord_prompt_tok",
               "share_of_prompt_tok", "coord_output_tok"], rows)
        rows = [(wk, v, n) for (wk, v), n in sorted(X["DV"][s].items()) if wk in weeks]
        table("D2 coordination-only requests by first buddy item scope=%s" % s,
              ["week", "first_item", "requests"], rows)
        rows = [(wk, int(W[wk]["mixed_req"])) for wk in weeks]
        table("E mixed requests (buddy item alongside other work) scope=%s" % s,
              ["week", "mixed_requests"], rows)
        rows = [(wk, ev, kind, f[0], f[1]) for (wk, ev, kind), f in sorted(X["F"][s].items()) if wk in weeks]
        table("F hook text attributed to buddy, by marker scope=%s" % s,
              ["week", "hook_event", "marker_kind", "injections", "bytes"], rows)
        v = X["SS"][s]
        nz = [x for x in v if x]
        table("F2 SessionStart buddy text per main session (all weeks) scope=%s" % s,
              ["sessions", "sessions_with_text", "median_bytes_all", "median_bytes_nonzero", "max_bytes"],
              [(len(v), len(nz), median(v), median(nz), max(v) if v else 0)])
        rows = [(wk, kind, g[0], g[1]) for (wk, kind), g in sorted(X["G"][s].items()) if wk in weeks]
        table("G PreToolUse denials carrying a buddy marker, by kind scope=%s" % s,
              ["week", "kind", "count", "bytes"], rows)
        rows = [(wk, X["GCLAIM"][s][wk]) for wk in weeks]
        table("G2 buddy claim calls whose result has a REFUSED: line scope=%s" % s,
              ["week", "claim_refused_calls"], rows)
        rows = [(wk, k, h[0], h[1]) for (wk, k), h in sorted(X["H"][s].items()) if wk in weeks]
        table("H skill loads (Skill result + its skill-body meta text) and Reads of skills/buddy* scope=%s" % s,
              ["week", "item", "count", "result_bytes"], rows)
        rows = [(wk, k, x[0], x[1]) for (wk, k), x in sorted(X["I"][s].items()) if wk in weeks]
        table("I buddylist MCP calls scope=%s" % s, ["week", "tool", "calls", "result_bytes"], rows)
        rows = []
        for wk in weeks:
            cr = W[wk]["cache_read"]
            vals = [X["J"][s][(wk, c)] for c in "CFGHI"]
            tot = sum(vals)
            rows.append([wk] + [int(x) for x in vals] + [int(tot)] +
                        [share(x, cr) for x in vals] + [share(tot, cr)])
        table("J carried: token-reads = bytes/4 x later main requests in the session (to compaction); "
              "C verb calls, F hook text, G denials, H skills, I MCP scope=%s" % s,
              ["week", "C", "F", "G", "H", "I", "total", "C_share_cr", "F_share_cr", "G_share_cr",
               "H_share_cr", "I_share_cr", "total_share_cr"], rows)
        rows = []
        for wk in weeks:
            v = X["K"][s][wk]
            tr = [x[0] for x in v]
            tt = sum(x[1] for x in v)
            rows.append((wk, len(v), median(tr), pct(tr, 90), tt, share(tt, W[wk]["prompt"])))
        table("K tail after the last Edit/Write/NotebookEdit/MultiEdit or git commit "
              "(week of that last call) scope=%s" % s,
              ["week", "sessions", "median_tail_requests", "p90_tail_requests", "tail_prompt_tok",
               "share_of_week_prompt_tok"], rows)
        rows = []
        for wk in weeks:
            m = [X["MB"][s][(wk, b)] for b in TAIL_BUCKETS]
            tot = sum(x[1] for x in m)
            nreq = sum(x[0] for x in m)
            v = X["MW"][s][wk]
            row = [wk]
            for x in m:
                row += [x[0], x[1], share(x[1], tot)]
            row += [sum(1 for x in v if x[0]), sum(x[0] for x in v), share(sum(x[0] for x in v), nreq),
                    "%.1f" % median([x[1] for x in v]) if v else "NA"]
            rows.append(row)
        hdr = ["week"]
        for b in TAIL_BUCKETS:
            hdr += [b + "_req", b + "_prompt_tok", b + "_share_tail_tok"]
        hdr += ["sessions_with_inbox_text_in_tail", "tail_req_after_first_inbox_text_in_tail",
                "share_of_tail_req", "median_minutes_last_edit_to_last_request"]
        table("M tail composition (K's sessions and tail; week of the last edit/commit) scope=%s" % s,
              hdr, rows)
        rows = []
        for wk in weeks:
            v = ns[wk]
            th = [sum(1 for x in v if x[0] > t) for t in (300000, 330000, 350000, 400000)]
            hv = [x[3] for x in v if x[3] is not None]
            rows.append([wk, len(v)] + th + [sum(x[1] for x in v), sum(x[2] for x in v),
                                             share(sum(x[2] for x in v), sum(x[4] for x in v)),
                                             len(hv), median([x[0] for x in hv]) if hv else "NA",
                                             pct([x[0] for x in hv], 90) if hv else "NA",
                                             sum(x[1] for x in hv)])
        table("N handoff overrun (week of the session's last request; anchor = first hook text of "
              "kind handoff-size) scope=%s" % s,
              ["week", "sessions", "sessions_max_gt_300k", "sessions_max_gt_330k", "sessions_max_gt_350k",
               "sessions_max_gt_400k", "requests_gt_300k", "prompt_tok_of_requests_gt_300k",
               "share_of_these_sessions_prompt_tok", "sessions_with_handoff_notice",
               "median_requests_after_first_notice", "p90_requests_after_first_notice",
               "prompt_tok_after_first_notice"], rows)
        rows = []
        for wk in weeks:
            l = L[s][wk]
            rows.append((wk, l[0], l[1], share(W[wk]["prompt"], W[wk]["prompt"] + l[1])))
        table("L subagent requests (not in any table above) scope=%s" % s,
              ["week", "subagent_requests", "subagent_prompt_tok", "main_share_of_prompt_tok"], rows)
        render_tail_handoff(X, s, weeks, table)
        render_wakes(X, s, weeks, table)
    out.write("\n## CAVEATS (counts; what each means is in overhead-report.sh's header)\n")
    for k in sorted(X["cav"]):
        out.write("%s\t%d\n" % (k, X["cav"][k]))


def render_tail_handoff(X, s, weeks, table):
    """#150 and #153's tables (docs/TAIL-HANDOFF-RESEARCH.md); the
    definitions are the DEFINITIONS block's turn, trigger, mail sender, act,
    coordination-only+wake, park and state note."""
    W = X["A"][s]
    tailtok = {wk: sum(x[1] for x in X["K"][s][wk]) for wk in weeks}

    def keyed(tab, order=None):
        rows = []
        for key, v in sorted(tab.items(), key=lambda kv: (kv[0][0], (order.index(kv[0][1])
                                                            if order and kv[0][1] in order else 99),
                                                           kv[0][1:])):
            if key[0] in weeks:
                rows.append(key + tuple(v if isinstance(v, list) else [v]))
        return rows

    rows = [r + (share(r[4], tailtok[r[0]]),) for r in keyed(X["P"][s], TRIGGERS)]
    table("P tail requests by the trigger of their turn (K's tail; week of the last edit/commit) "
          "scope=%s" % s, ["week", "trigger", "requests", "turns", "prompt_tok", "share_tail_tok"], rows)
    rows = [r + (share(r[3], tailtok[r[0]]),) for r in keyed(X["P2"][s], MAIL_CLASSES)]
    table("P2 tail requests by the mail sender read in their turn before them scope=%s" % s,
          ["week", "mail_sender", "requests", "prompt_tok", "share_tail_tok"], rows)
    rows = keyed(X["P3"][s])
    table("P3 tail requests by the buddy hook text kind since the previous request (a request "
          "under several kinds counts under each; none: no buddy hook text) scope=%s" % s,
          ["week", "hook_kind", "requests", "prompt_tok"], rows)
    rows = [r + (share(r[3], tailtok[r[0]]),) for r in keyed(X["Q"][s], ACT_ORDER)]
    table("Q tail requests by act (first of ACT_ORDER among the request's calls) scope=%s" % s,
          ["week", "act", "requests", "prompt_tok", "share_tail_tok"], rows)
    rows = [(wk, tg, a, n) for (wk, tg, a), n in sorted(X["Q2"][s].items()) if wk in weeks]
    table("Q2 tail requests by trigger and act scope=%s" % s, ["week", "trigger", "act", "requests"], rows)
    rows = [r + (share(r[3], W[r[0]]["prompt"]),) for r in keyed(X["Q3"][s], ACT_ORDER)]
    table("Q3 every main request by act scope=%s" % s,
          ["week", "act", "requests", "prompt_tok", "share_week_prompt_tok"], rows)
    rows = []
    RW = X["RW"][s]
    for wk in weeks:
        w = W[wk]
        cw = RW[(wk, "coordw_prompt")]
        rows.append((wk, int(w["coord_req"]), share(w["coord_prompt"], w["prompt"]),
                     int(RW[(wk, "coordw_req")]), share(cw, w["prompt"]),
                     int(cw - w["coord_prompt"]), int(RW[(wk, "wake_calls")]),
                     int(RW[(wk, "schedule_calls")]), int(RW[(wk, "tail_coord_req")]),
                     int(RW[(wk, "tail_coordw_req")]), share(RW[(wk, "tail_coordw_prompt")], tailtok[wk])))
    table("R coordination-only (#149) against coordination-only+wake (SendMessage of buddy's wake "
          "line and ScheduleWakeup counted) scope=%s" % s,
          ["week", "coord_only_req", "coord_only_share_prompt", "coordw_req", "coordw_share_prompt",
           "coordw_added_prompt_tok", "wake_delivery_calls", "schedule_wakeup_calls",
           "tail_coord_only_req", "tail_coordw_req", "tail_coordw_share_tail_tok"], rows)
    rows = []
    for wk in weeks:
        v = X["SP"][s][wk]
        rt = [x[0] for x in v]
        rows.append((wk, len(v), sum(rt), median(rt), pct(rt, 90), sum(x[1] for x in v),
                     sum(x[4] for x in v), sum(x[2] for x in v), sum(x[3] for x in v),
                     sum(1 for x in v if x[2])))
    table("S parked sessions: the READY turn (from the last `release --in-run` to its turn's end) "
          "and the requests after it (week of that park) scope=%s" % s,
          ["week", "sessions_parked", "ready_turn_req", "median_ready_turn_req", "p90_ready_turn_req",
           "ready_turn_prompt_tok", "ready_turn_req_ready_acts", "after_req", "after_prompt_tok",
           "sessions_with_after"], rows)
    rows = [(wk, tg, mc, v[0], v[1]) for (wk, tg, mc), v in sorted(X["SP2"][s].items()) if wk in weeks]
    table("S2 requests after the READY turn by trigger and mail sender scope=%s" % s,
          ["week", "trigger", "mail_sender", "requests", "prompt_tok"], rows)
    rows = []
    for (wk, tg), v in sorted(X["TT"][s].items(), key=lambda kv: (kv[0][0], TRIGGERS.index(kv[0][1]))):
        if wk in weeks:
            fp = [x[0] for x in v]
            rows.append((wk, tg, len(v), sum(x[1] for x in v), sum(x[2] for x in v), median(fp),
                         pct(fp, 90), median([x[1] for x in v])))
    table("T every main turn by trigger (week of its first request): what a wake costs its "
          "recipient scope=%s" % s,
          ["week", "trigger", "turns", "requests", "prompt_tok", "median_first_prompt",
           "p90_first_prompt", "median_requests_per_turn"], rows)
    utok, uph = collections.Counter(), collections.Counter()
    for (wk, ph, a), v in X["U2"][s].items():
        utok[wk] += v[1]
        uph[(wk, ph)] += v[0]
    rows = []
    for (wk, pr), v in sorted(X["T2"][s].items()):
        if wk in weeks:
            wake = v[2] if pr.startswith("peer:buddy-wake") else v[4]
            rows.append((wk, pr, v[0], v[1], v[2], v[3], v[4], wake))
    table("T2 a buddy wake turn and a wait's landing turn back to back, either order (adjacent, "
          "not shown to be one message); wake_turn_prompt_tok is the wake turn's scope=%s" % s,
          ["week", "pair", "pairs", "first_turn_requests", "first_turn_prompt_tok",
           "second_turn_requests", "second_turn_prompt_tok", "wake_turn_prompt_tok"], rows)
    rows = []
    for wk in weeks:
        v = X["U"][s][wk]
        wn = [x for x in v if x[2]]
        rows.append((wk, len(v), sum(x[0] for x in v), median([x[0] for x in v]) if v else "NA",
                     sum(x[1] for x in v), len(wn), median([x[3] for x in wn]) if wn else "NA",
                     median([x[4] for x in wn]) if wn else "NA") +
                    tuple(uph[(wk, ph)] for ph in U_PHASES))
    table("U after the first handoff notice (#153; N's sessions and anchor; week of the session's "
          "last request) scope=%s" % s,
          ["week", "sessions_with_notice", "req_after", "median_req_after", "prompt_tok_after",
           "sessions_with_state_note", "median_req_notice_to_note", "median_req_after_last_note"] +
          ["req_" + ph for ph in U_PHASES], rows)
    rows = [(wk, ph, a, v[0], v[1], share(v[1], utok[wk])) for (wk, ph, a), v in
            sorted(X["U2"][s].items(), key=lambda kv: (kv[0][0], kv[0][1], ACT_ORDER.index(kv[0][2])))
            if wk in weeks]
    table("U2 requests after the first handoff notice by phase (0-no-note, 1-to-note, 2-note, "
          "3-after-note) and act scope=%s" % s,
          ["week", "phase", "act", "requests", "prompt_tok", "share_after_tok"], rows)
    rows = [r + (share(r[3], utok[r[0]]),) for r in keyed(X["U3"][s], TRIGGERS)]
    table("U3 requests after the first handoff notice by trigger scope=%s" % s,
          ["week", "trigger", "requests", "prompt_tok", "share_after_tok"], rows)


def render_wakes(X, s, weeks, table):
    """#185's tables; the definitions are the DEFINITIONS block's role, wake
    turn, turn class, wait kind and wait end."""
    def ix(order, v):
        return order.index(v) if v in order else len(order)

    rows = [k + tuple(v) for k, v in sorted(X["V"][s].items(), key=lambda kv: (
        kv[0][0], kv[0][1], ix(WAKE_TRIGGERS, kv[0][2]), ix(TURN_CLASSES, kv[0][3]))) if k[0] in weeks]
    table("V wake turns by role, trigger and turn class (week of the turn's first request) "
          "scope=%s" % s, ["week", "role", "trigger", "turn_class", "turns", "requests", "prompt_tok"], rows)
    rows = [k + tuple(v) for k, v in sorted(X["V2"][s].items(), key=lambda kv: (
        kv[0][0], kv[0][1], ix(WAIT_KINDS, kv[0][2]), ix(WAIT_ENDS, kv[0][3]))) if k[0] in weeks]
    table("V2 turns a background wait's notice opened (V's task:wait), by role, wait kind and wait "
          "end; quiet_turns: no-call or rearm-only scope=%s" % s,
          ["week", "role", "wait_kind", "wait_end", "turns", "requests", "prompt_tok", "quiet_turns"], rows)
    rows = [k + tuple(v) for k, v in sorted(X["V3"][s].items(), key=lambda kv: (
        kv[0][0], kv[0][1], ix(["wait", "msg", "other"], kv[0][2]), ix(TRIGGERS, kv[0][3]))) if k[0] in weeks]
    table("V3 coordination-only requests (D) by role, first item (wait, msg, other) and their turn's "
          "trigger; after_wait_owed: the Stop's owed-wait line since the previous request scope=%s" % s,
          ["week", "role", "first_item", "trigger", "requests", "prompt_tok", "after_wait_owed"], rows)
    rows = [k + tuple(v) for k, v in sorted(X["V4"][s].items(), key=lambda kv: (
        kv[0][0], kv[0][1], ix(ACT_ORDER, kv[0][2]), ix(TRIGGERS, kv[0][3]))) if k[0] in weeks]
    table("V4 Stops held for the owed-wait line (F's Stop wait-owed) by role, the act of the "
          "request after it (week of that request) and the trigger of the turn after that one "
          "scope=%s" % s,
          ["week", "role", "next_act", "next_turn_trigger", "holds", "next_request_prompt_tok"], rows)
    # #218: what a coordinator pays per lane launch and per run
    def per(n, d):
        return "%.2f" % (float(n) / d) if d else "NA"

    rows = []
    for k, v in sorted(X["W"][s].items(), key=lambda kv: (kv[0][0], ix(WAKE_CAUSES, kv[0][1]))):
        if k[0] in weeks:
            nl, nr = len(X["WL"][s][k[0]]), len(X["WR"][s][k[0]])
            rows.append(k + tuple(v) + (per(v[0], nl), per(v[0], nr)))
    table("W coordinator turns by wake cause (definitions: role, wake cause, lane, run; week of the "
          "turn's first request); per_lane and per_run divide by W2's counts scope=%s" % s,
          ["week", "cause", "turns", "requests", "prompt_tok", "turns_per_lane", "turns_per_run"], rows)
    rows = []
    for wk in weeks:
        nt = sum(v[0] for k, v in X["W"][s].items() if k[0] == wk)
        if not nt:
            continue
        nl, nr = len(X["WL"][s][wk]), len(X["WR"][s][wk])
        mail = sum(v[0] for k, v in X["W"][s].items() if k[0] == wk and k[1] in (
            "lane-mail", "hand-on", "other-mail", "mail-unread", "peer-message", "mail-wait-replaced"))
        rows.append((wk, len(X["WS"][s][wk]), nt, nl, nr, per(nt, nl), per(nt, nr), per(mail, nl)))
    table("W2 coordinator turns per lane and per run: lanes started or heard from, runs formed "
          "(definitions: lane, run); mail_turns: W's mail causes and replaced mail waits scope=%s" % s,
          ["week", "coordinator_sessions", "turns", "lanes", "runs", "turns_per_lane", "turns_per_run",
           "mail_turns_per_lane"], rows)


# ---------------------------------------------------------------- calls (#216)
# `--calls`: what each coordinator call the ledger recorded (D-275's
# coord_calls rows and D-270's extend grants) was FOLLOWED BY, in tokens and
# wall time, read from the transcripts of the sessions the call names.
#
# WHY HERE AND NOT IN buddy (#216, D-280). `buddy calls` scores a call PAID or
# COST from counts the ledger holds; the price of a call (a successor's cold
# start, the turns an extension ran past the old size, the tier a held run
# saved) is in transcripts, and buddy reads no transcript but the one place it
# already does (transcript.go, one turn's usage). This report already joins
# transcripts under a privacy rule, so the price is joined here and keyed by
# the ids `buddy calls` prints (#<row>, g<grant>), the one way a reader puts
# a verdict beside its price.
#
# DEFINITIONS (added by #216; none moves a number above):
#   main request       a request of the session's main transcript file (no
#                      sidechain), its prompt #149's (input + cache read +
#                      cache write), ordered by line.
#   first work         the session's first main request holding an Edit,
#                      Write, NotebookEdit or MultiEdit call or a `git
#                      commit` (the tail definition's acts).
#   successor          a lane's hand-on (a hand-on row recorded by a session
#                      not holding orc-<project>) followed by claim id through
#                      every coordinator's hand-on of the same claim recorded
#                      after it by the session it reached, to the first
#                      session not holding orc-<project>. Unreached: unknown.
#   start-up           the successor's main requests before its first work,
#                      and their prompt tokens: what it spent before working.
#                      No bound on re-reading either way: work (a test, a
#                      review) can come first, and the first work request
#                      can still be reading.
#   extend floor       N x (the lane's prompt at its hand-on) minus the
#                      tokens of the successor's N requests from its first
#                      work on: a LOWER bound on what the lane, extended,
#                      would have carried above the successor for that work,
#                      since its prompt only grows without compaction (each
#                      turn at least its hand-on prompt). Signed.
#   old size           a grant's previous grant to the same incarnation, else
#                      the size the incarnation's own rows recorded before
#                      the grant, else unknown. Never a default.
#   past old           main requests of the granted session dated at or
#                      after the grant whose prompt is over the old size; a
#                      later grant's turns are its earlier grant's too.
#   tier run           a Bash call running scripts/check.sh (any tier) as a
#                      command (tier_call), that no hook denied, in the
#                      transcript of a session that recorded any of the run's
#                      rows, between the run's first row and its close (a
#                      tier is started before RUNNING is declared over it).
#   rider wait         a ready parked in the run (not unparked before its
#                      close): the close's time minus the ready's.
#   item wall          an item claim: from the first transcript line of the
#                      first lane session that recorded a row on it or took
#                      it as a successor, to its last outcome row (else its
#                      last ready).
#
# NOT OBSERVED IS "unknown", never 0 and never arithmetic: a session with no
# readable transcript here (older than Claude Code keeps, another machine, a
# Codex session), an unknown old size, a lane prompt the row did not record
# (-1), a number column holding text (SQLite's INTEGER is not STRICT).
# Ledger values print as numbers, ids and dates only: no slug, label, note,
# session id or model leaves this report (the privacy rule above holds for
# the ledger too).
#
# HOW THE LEDGER IS READ: as fleet-report.sh reads one (its header has the
# why). buddy.db and its -wal or -journal are read into a mode-700 temporary
# directory and read again, until source and copy agree (three tries); the
# copy alone is opened read-write once to fold its WAL, then `mode=ro&
# immutable=1`. Never a buddy verb (one moves last_seen, and a newer binary
# migrates), never sqlite3 on the source (it creates -shm beside it). A hard
# link is refused: its WAL is named for the other name, so it reads short.
CALLS_SCHEMAS = frozenset([22])
CALL_STATES = frozenset(["pass", "fail", "aborted", "closed"])  # an outcome's or a close's, printed
UNK = "unknown"
SESSION_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9-]{0,127}")


class LedgerError(Exception):
    """A ledger this report will not read; its message is a fixed phrase."""


def ledger_path(cwd):
    """BUDDY_LEDGER, else <git common dir>/buddy.db of the nearest checkout
    at or above cwd, read from `.git` (no git subprocess), or None."""
    env = os.environ.get("BUDDY_LEDGER")
    if env:
        return env
    d = os.path.abspath(cwd)
    while True:
        g = os.path.join(d, ".git")
        if os.path.isdir(g):
            return os.path.join(g, "buddy.db")
        if os.path.isfile(g):
            try:
                with open(g, "r", encoding="utf-8") as fh:
                    line = fh.readline().strip()
            except OSError:
                return None
            if not line.startswith("gitdir:"):
                return None
            gd = line[len("gitdir:"):].strip()
            if not os.path.isabs(gd):
                gd = os.path.normpath(os.path.join(d, gd))
            k = gd.rfind("/worktrees/")
            return os.path.join(gd[:k] if k > 0 else gd, "buddy.db")
        up = os.path.dirname(d)
        if up == d:
            return None
        d = up


def _read_bytes(p):
    """p's bytes; None when it is gone (a WAL removed by its last close
    between the listing and the read: the copy is retried, not refused)."""
    if os.path.islink(p) or (os.path.exists(p) and not os.path.isfile(p)):
        raise LedgerError("not a regular file")
    try:
        with open(p, "rb") as fh:
            return fh.read()
    except FileNotFoundError:
        return None


def ledger_snapshot(path, d):
    """Copy path (and its -wal, -journal) into d, folded and immutable; the
    sqlite3 connection on the copy."""
    if not os.path.exists(path):
        raise LedgerError("no ledger")
    if not os.path.islink(path) and os.stat(path).st_nlink != 1:
        # its WAL is named for the other name: copied alone, it reads short
        raise LedgerError("a hard link")
    for _ in range(3):
        sufs = [s for s in ("", "-wal", "-journal") if s == "" or os.path.exists(path + s)]
        blobs = dict((s, _read_bytes(path + s)) for s in sufs)
        again = [s for s in ("", "-wal", "-journal") if s == "" or os.path.exists(path + s)]
        if (again == sufs and None not in blobs.values()
                and all(_read_bytes(path + s) == b for s, b in blobs.items())):
            break
    else:
        raise LedgerError("changing")
    if not blobs[""]:
        raise LedgerError("an empty file")
    copy = os.path.join(d, "l.db")
    for s, b in blobs.items():
        with open(copy + s, "wb") as fh:
            fh.write(b)
    try:
        con = sqlite3.connect(copy)
        con.execute("PRAGMA journal_mode=DELETE").fetchall()
        con.close()
    except sqlite3.Error:
        raise LedgerError("not a SQLite database")
    for s in ("-wal", "-shm", "-journal"):
        if os.path.exists(copy + s):
            os.remove(copy + s)
    uri = "file:%s?mode=ro&immutable=1" % urllib.parse.quote(copy)
    con = sqlite3.connect(uri, uri=True)
    try:
        ver = con.execute("PRAGMA user_version").fetchone()[0]
    except sqlite3.Error:
        raise LedgerError("not a SQLite database")
    if ver not in CALLS_SCHEMAS:
        raise LedgerError("a schema this report was not written against")
    have = set(r[0] for r in con.execute("SELECT name FROM sqlite_master WHERE type='table'"))
    if not {"coord_calls", "handoff_grants"} <= have:
        raise LedgerError("no coordination record")
    return con


def session_file(root, sid):
    """The main transcript of session sid under root, or None. A main file
    is <root>/<project>/<sid>.jsonl; the newest wins if two projects hold it."""
    if not SESSION_ID.fullmatch(sid or ""):
        return None
    best = None
    try:
        projs = os.listdir(root)
    except OSError:
        return None
    for proj in projs:
        f = os.path.join(root, proj, sid + ".jsonl")
        if os.path.isfile(f):
            m = os.path.getmtime(f)
            if best is None or m > best[0]:
                best = (m, f)
    return best[1] if best else None


class Sess(object):
    """One session's main requests, from its transcript: [(ts, prompt,
    cache write, is work, tier tids)], ordered by line."""

    def __init__(self, R):
        self.first_ts = R["first_ts"]
        self.reqs = []
        tools, results = R["tools"], R["results"]
        for r in sorted((r for r in R["reqs"].values() if not r[6]), key=lambda r: r[0]):
            work, tiers = False, 0
            for tid in r[7]:
                ti = tools.get(tid) or {}
                if ti.get("name") in EDIT_TOOLS or ti.get("commit"):
                    work = True
                if ti.get("tier") and not ti.get("hookdenied"):
                    tiers += 1
            self.reqs.append((r[1], r[2] + r[3] + r[4], r[4], work, tiers))

    def first_work(self):
        for i, q in enumerate(self.reqs):
            if q[3]:
                return i
        return None


def _date(t):
    return dt.datetime.fromtimestamp(t, dt.timezone.utc).strftime("%Y-%m-%d")


def _n(v):
    return UNK if v is None else str(v)


_NUMS = frozenset(["id", "coord", "other_coord", "prompt", "size", "created"])


def _typed(con, table, cols):
    """The table's rows as dicts, each value its column's type or not
    observed: a non-STRICT INTEGER column holds text, and text must never
    print (a number -1, a name ''); a row with no whole id or time is
    skipped."""
    out = []
    for r in con.execute("SELECT %s FROM %s ORDER BY id" % (", ".join(cols), table)):
        d = {}
        for c, v in zip(cols, r):
            if c in _NUMS:
                d[c] = v if isinstance(v, int) and not isinstance(v, bool) else -1
            else:
                d[c] = v if isinstance(v, str) else ""
        if d["id"] >= 0 and d["created"] >= 0:
            out.append(d)
    return out


def calls_tables(con, root):
    """-> (header facts, {table: [rows]}) for the P tables."""
    cols = ("id", "kind", "session_id", "incarnation", "coord", "subject_claim", "run_claim",
            "other_session", "other_coord", "state", "prompt", "size", "created")
    rows = _typed(con, "coord_calls", cols)
    gcols = ("id", "session_id", "incarnation", "size", "prompt", "created")
    grants = _typed(con, "handoff_grants", gcols)
    cache = {}

    def sess(sid):
        if sid not in cache:
            f = session_file(root, sid)
            R = parse_file((f, "", False, sid)) if f else None
            cache[sid] = Sess(R) if R and R["bad"] != -1 else None  # unreadable: not observed
        return cache[sid]

    T = collections.OrderedDict((k, []) for k in ("P1", "P2", "P3", "P4"))
    # P1: a lane's hand-ons, followed through coordinators by claim id.
    startups = []
    succ_of = {}  # lane hand-on row id -> successor session id
    acts = collections.OrderedDict()  # one hand-on act: (session, incarnation, second) -> rows
    for h in rows:
        if h["kind"] != "hand-on" or h["coord"] != 0:
            continue
        cur, at = h["other_session"], h["id"]
        coordq = h["other_coord"]
        while coordq == 1:  # row ids only grow: it ends
            nxt = None
            for r in rows:
                if (r["id"] > at and r["kind"] == "hand-on" and r["subject_claim"] == h["subject_claim"]
                        and r["session_id"] == cur):
                    nxt = r
                    break
            if nxt is None:
                cur = None
                break
            cur, at, coordq = nxt["other_session"], nxt["id"], nxt["other_coord"]
        if coordq != 0:
            cur = None
        succ_of[h["id"]] = cur
        acts.setdefault((h["session_id"], h["incarnation"], h["created"], h["other_session"]), []).append(h)
    for hs in acts.values():
        h = hs[0]
        cur = next((succ_of[g["id"]] for g in hs if succ_of[g["id"]]), None)
        items = len(hs)
        lane_p = h["prompt"] if h["prompt"] >= 0 else None
        s = sess(cur) if cur else None
        fw = s.first_work() if s and s.reqs else None
        first_write = s.reqs[0][2] if s and s.reqs else None
        to_n = to_tok = after_n = after_tok = floor = None
        if s and s.reqs and fw is not None:
            to_n, to_tok = fw, sum(q[1] for q in s.reqs[:fw])
            after_n, after_tok = len(s.reqs) - fw, sum(q[1] for q in s.reqs[fw:])
            startups.append(to_tok)
            if lane_p is not None:
                floor = after_n * lane_p - after_tok
        T["P1"].append(["#%d" % h["id"], _date(h["created"]), str(items), _n(lane_p),
                        "yes" if s else "no", _n(first_write), _n(to_n), _n(to_tok),
                        _n(after_n), _n(after_tok), _n(floor)])
    # P2: extend grants.
    med = median(startups) if startups else None
    for g in grants:
        prev = [p for p in grants if p["id"] < g["id"] and (p["session_id"], p["incarnation"]) ==
                (g["session_id"], g["incarnation"])]
        old = prev[-1]["size"] if prev else None
        if old is not None and old < 0:
            old = None
        if old is None:
            own = [r for r in rows if (r["session_id"], r["incarnation"]) == (g["session_id"], g["incarnation"])
                   and r["created"] < g["created"] and r["size"] > 0]
            old = own[-1]["size"] if own else None
        s = sess(g["session_id"])
        n = tok = above = None
        if s and old is not None:
            past = [q for q in s.reqs if q[0] is not None and q[0] >= g["created"] and q[1] > old]
            n, tok, above = len(past), sum(q[1] for q in past), sum(q[1] - old for q in past)
        T["P2"].append(["g%d" % g["id"], _date(g["created"]), _n(old), _n(g["size"] if g["size"] >= 0 else None),
                        "yes" if s else "no", _n(n), _n(tok), _n(above),
                        _n(int(med) if med is not None else None), str(len(startups))])
    # P3: closed runs, with the hold-run / land-now call recorded on them.
    walls = []
    for c in rows:
        if c["kind"] != "run-state" or c["state"] not in CALL_STATES:
            continue
        rc = c["subject_claim"]
        mine = [r for r in rows if r["subject_claim"] == rc and r["id"] <= c["id"]]
        running = [r for r in mine if r["kind"] == "run-state" and r["state"] == "running"]
        call = "-"
        for r in mine:
            if r["kind"] in ("hold-run", "land-now"):
                call = r["kind"]
        waits = []
        for r in rows:
            if r["kind"] != "ready" or r["run_claim"] != rc or r["id"] > c["id"]:
                continue
            if any(u["kind"] == "unpark" and u["subject_claim"] == r["subject_claim"]
                   and r["id"] < u["id"] < c["id"] for u in rows):
                continue
            waits.append(c["created"] - r["created"])
        tiers = wall = None
        if running:
            wall = c["created"] - running[0]["created"]
            walls.append(wall)
        t0 = min(r["created"] for r in mine)
        ss = [sess(sid) for sid in sorted(set(r["session_id"] for r in mine))]
        if all(ss):
            tiers = sum(q[4] for s in ss for q in s.reqs if q[0] is not None and t0 <= q[0] <= c["created"])
        T["P3"].append(["#%d" % c["id"], _date(c["created"]), c["state"], call, str(len(waits)),
                        str(sum(waits)),
                        _n(max(waits) if waits else None), _n(tiers), _n(wall)])
    T["walls"] = walls
    # P4: wall time per lane item.
    items = collections.OrderedDict()
    for r in rows:
        if r["kind"] in ("hand-on", "ready", "outcome", "unpark") and r["subject_claim"]:
            items.setdefault(r["subject_claim"], []).append(r)
    for sc, rs in items.items():
        lanes = set(r["session_id"] for r in rs if r["coord"] == 0)
        lanes |= set(succ_of[r["id"]] for r in rs if r["id"] in succ_of and succ_of[r["id"]])
        starts = [sess(sid).first_ts for sid in sorted(lanes) if sess(sid) and sess(sid).first_ts is not None]
        outs = [r for r in rs if r["kind"] == "outcome"]
        readies = [r for r in rs if r["kind"] == "ready"]
        end = outs[-1] if outs else (readies[-1] if readies else None)
        unparked = readies and any(r["kind"] == "unpark" and r["id"] > readies[-1]["id"] for r in rs)
        how = (end["state"] if end["state"] in CALL_STATES else "other") if outs else (
            "ready" if readies and not unparked else "open")
        if not outs and unparked:
            end = None
        start = min(starts) if starts and len(starts) == len(lanes) else None
        wall = int(end["created"] - start) if end and start is not None else None
        T["P4"].append(["#%d" % rs[0]["id"], _date(rs[0]["created"]), how, str(len(lanes)),
                        str(len(starts)), _n(wall)])
    facts = (len(rows), len(grants), sum(1 for v in cache.values() if v), len(cache))
    return facts, T


P_HEADS = {
    "P1": ("## P1 a lane's hand-on: what its successor paid, beside the extension it was not given",
           "call\tdate\titems\tlane_prompt\tsucc_transcript\tsucc_first_write\tstartup_reqs\tstartup_tokens"
           "\tafter_reqs\tafter_tokens\textend_floor"),
    "P2": ("## P2 an extend grant: the turns run past the old size, beside a hand-on's start-up",
           "grant\tdate\told_size\tsize\ttranscript\tpast_old_reqs\tpast_old_tokens\tabove_old_tokens"
           "\talt_startup_median\talt_from_handons"),
    "P3": ("## P3 a closed run: its riders' wait and its tier runs, beside one more tier",
           "close\tdate\tstate\tcall\triders\twait_sum_s\twait_max_s\ttier_runs\trunning_to_close_s"),
    "P4": ("## P4 a lane item's wall time",
           "item\tdate\tend\tlane_sessions\ttranscripts\twall_s"),
}


def render_calls(facts, T, out):
    out.write("overhead-report --calls: what each recorded coordinator call was followed by, in tokens "
              "and wall time (#216).\n")
    out.write("Ids are `buddy calls`'s (#row, gN); numbers, dates and fixed words only; no slug, label, "
              "note, session id or text is printed. unknown is NOT OBSERVED, never 0.\n")
    out.write("ledger calls=%d grants=%d; transcripts joined=%d of %d sessions named\n" % facts)
    for k in ("P1", "P2", "P3", "P4"):
        head, cols = P_HEADS[k]
        out.write("\n%s\n%s\n" % (head, cols))
        for r in reversed(T[k]):
            out.write("\t".join(r) + "\n")
        if k == "P3":
            w = T["walls"]
            out.write("one more tier: median running_to_close_s %s over %d closed runs\n"
                      % (_n(int(median(w)) if w else None), len(w)))


def run_calls(root, ledger, out, err):
    if not ledger:
        return refuse(err, "--calls: no ledger (not in a git checkout; set BUDDY_LEDGER)")
    with tempfile.TemporaryDirectory() as d:
        os.chmod(d, 0o700)
        try:
            con = ledger_snapshot(ledger, d)
        except LedgerError as e:
            err.write("overhead-report: --calls: ledger unreadable (%s)\n" % e.args[0])
            return 1
        try:
            facts, T = calls_tables(con, root)
        finally:
            con.close()
    render_calls(facts, T, out)
    return 0


# ---------------------------------------------------------------- main
def refuse(err, why):
    err.write(USAGE + "\nrefused: %s\n" % why)
    return 2


def run(root, lastn, repo_main, jobs, out):
    js = discover(root)
    if jobs > 1 and len(js) > 1:
        import multiprocessing as mp
        with mp.Pool(jobs) as pool:
            files = list(pool.imap_unordered(parse_file, js, chunksize=4))
    else:
        files = [parse_file(j) for j in js]
    prefix = project_name(repo_main) if repo_main else None
    X = aggregate(files, prefix)
    out.write("overhead-report: what buddy costs in model context, per week (#149's definitions).\n")
    out.write("Counts, byte lengths, token counts, week labels and fixed marker names only; "
              "no message text, command, path or session id is printed.\n")
    out.write("transcripts read=%d (main and subagent files under the projects directory)\n" % len(js))
    if repo_main is not None or prefix:
        out.write("scope=repo: project directories named for this repository's main checkout or "
                  "beginning with that name and '-'\n")
    render(X, lastn, out)
    return 0


def main(argv, out=sys.stdout, err=sys.stderr):
    lastn, repo, jobs, calls = None, False, None, False
    i = 0
    while i < len(argv):
        a = argv[i]
        if a in ("-h", "--help"):
            out.write(USAGE + "\n")
            return 0
        if a == "--self-test":
            if len(argv) != 1:
                return refuse(err, "--self-test takes no other argument")
            return self_test(out, err)
        if a in ("--weeks", "--jobs"):
            if i + 1 >= len(argv) or not re.fullmatch(r"[1-9][0-9]{0,3}", argv[i + 1]):
                return refuse(err, "%s takes a positive whole number" % a)
            if a == "--weeks":
                lastn = int(argv[i + 1])
            else:
                jobs = int(argv[i + 1])
            i += 2
            continue
        if a == "--repo":
            repo = True
            i += 1
            continue
        if a == "--calls":
            calls = True
            i += 1
            continue
        return refuse(err, "an argument this report does not take")
    root = os.environ.get("CLAUDE_PROJECTS_DIR") or os.path.expanduser("~/.claude/projects")
    if not os.path.isdir(root):
        return refuse(err, "no transcripts directory (CLAUDE_PROJECTS_DIR or ~/.claude/projects)")
    if calls:
        if lastn is not None or repo or jobs is not None:
            return refuse(err, "--calls takes no other argument")
        return run_calls(root, ledger_path(os.getcwd()), out, err)
    repo_main = None
    if repo:
        repo_main = repo_main_checkout(__file__)
        if not repo_main:
            return refuse(err, "--repo: this script is not inside a git checkout")
    if jobs is None:
        jobs = max(1, min(4, (os.cpu_count() or 2) - 1))
    return run(root, lastn, repo_main, jobs, out)


# ---------------------------------------------------------------- self-test
SENTINEL = "SENTINEL_q7Zx"


def _fixture(root):
    """A transcript tree whose every text field carries SENTINEL. Returns
    the repo main-checkout path the fixture's repo project is named for."""
    repo = "/fx/" + SENTINEL + "/repo"
    proj = os.path.join(root, project_name(repo))
    os.makedirs(os.path.join(proj, "s1", "subagents"))
    other = os.path.join(root, "-fx-elsewhere")
    os.makedirs(other)
    S = SENTINEL
    lines = []
    clock = [0]

    def ts():
        clock[0] += 60
        return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(1763337600 + clock[0]))  # 2025-11-17 Mon

    def asst(mid, tools=(), usage=(10, 1000, 100, 5), text=None, side=False):
        content = [{"type": "text", "text": text or ("thinking " + S)}]
        for tid, name, inp in tools:
            content.append({"type": "tool_use", "id": tid, "name": name, "input": inp})
        rec = {"type": "assistant", "timestamp": ts(), "uuid": "u-" + mid,
               "message": {"id": mid, "model": "claude-x", "content": content,
                           "usage": {"input_tokens": usage[0], "cache_read_input_tokens": usage[1],
                                     "cache_creation_input_tokens": usage[2], "output_tokens": usage[3]}}}
        if side:
            rec["isSidechain"] = True
        lines.append(json.dumps(rec))

    def res(tid, text, err=False):
        lines.append(json.dumps({"type": "user", "timestamp": ts(), "message": {"content": [
            {"type": "tool_result", "tool_use_id": tid, "content": text, "is_error": err}]}}))

    def hook(ev, at, text, uid=None):
        a = {"type": at, "hookEvent": ev}
        if at == "hook_additional_context":
            a["content"] = [text]
        elif at == "hook_success":
            a["content"] = text
        else:
            a["blockingError"] = {"blockingError": text}
        lines.append(json.dumps({"type": "attachment", "timestamp": ts(), "uuid": uid or "h%d" % len(lines),
                                 "attachment": a}))

    def bash(mid, tid, cmd, result, usage=(10, 1000, 100, 5), err=False):
        asst(mid, [(tid, "Bash", {"command": cmd})], usage)
        res(tid, result, err)

    hook("SessionStart", "hook_success", "BUDDY: you are session x " + S)              # digest-claims
    lines.append(json.dumps({"type": "user", "timestamp": ts(), "message": {"content": "go " + S}}))
    # r1: coordination-only claim, refused
    bash("m1", "t1", "cd /x && buddy claim a --desc '%s'" % S, "REFUSED: held " + S)
    # r2: one call, two who segments (fix 1)
    bash("m2", "t2", "buddy who a; buddy who b " + S, "ok " + S)
    # r3: ids inside $( ) (fix 2), coordination-only with echo filler
    bash("m3", "t3", 'id=$(buddy ids take decision 1 --note %s) && echo "$id"' % S, "D-1 " + S)
    # r4: a buddy verb beside other work: mixed
    bash("m4", "t4", "git status && buddy status " + S, "clean " + S)
    # r5: a skill load, its body as meta text
    asst("m5", [("t5", "Skill", {"skill": "buddy", "args": S})])
    res("t5", "Launching skill: buddy")
    lines.append(json.dumps({"type": "user", "timestamp": ts(), "isMeta": True, "sourceToolUseID": "t5",
                             "message": {"content": [{"type": "text", "text": "BODY " + S}]}}))
    # r6: an edit (last edit is r9 below)
    asst("m6", [("t6", "Edit", {"file_path": "/fx/" + S, "old_string": S, "new_string": S})])
    res("t6", "edited " + S)
    # r7: memory-gate denial from buddy's gate
    bash("m7", "t7", "go test ./... " + S,
         "PreToolUse:Bash hook error: [buddy gate]: MEMORY GATE: wait " + S, err=True)
    # r8: an MCP chat read; a tool name outside the fixed table
    asst("m8", [("t8", MCP_PREFIX + "chat_read", {"room": S}), ("t8b", MCP_PREFIX + S, {})])
    res("t8", "chat " + S)
    res("t8b", "x " + S)
    # r9: git commit: the last edit
    bash("m9", "t9", "git commit -m '%s'" % S, "[main abc] " + S, usage=(10, 290000, 100, 5))
    # tail: r10 plain test run, r11 mem-admit-wrapped done-check (fix 3), r12 text only,
    # an inbox delivery, r13 coordination-only wait, r14 other work
    bash("m10", "t10", "go test ./internal/... 2>&1 | tail -5", "ok " + S, usage=(10, 301000, 100, 5))
    hook("UserPromptSubmit", "hook_additional_context", "BUDDY: your prompt was 301k " + S)  # handoff
    bash("m11", "t11", "buddy mem admit test --wait 900 && { sh scripts/check-foo.sh; }", "ok " + S,
         usage=(10, 302000, 100, 5))
    asst("m12", [], usage=(10, 303000, 100, 5), text="just text " + S)
    hook("UserPromptSubmit", "hook_additional_context", "BUDDY MESSAGES (1) " + S)          # inbox
    bash("m13", "t13", "timeout 900 buddy wait --for-mail --block", "LANDED " + S, usage=(10, 2000, 100, 5))
    bash("m14", "t14", "cat README.md " + S, "text " + S, usage=(10, 2000, 100, 5))
    hook("Stop", "hook_blocking_error", "BUDDY: no wait is declared, so a reply sent while you rest wakes nothing " + S)
    hook(S, "hook_additional_context", "BUDDY CHAT ALERT " + S)   # event outside the fixed table
    hook([S], "hook_additional_context", "BUDDY CHAT ALERT " + S, uid="h-list")  # an event that is no string
    lines.append('{"type":"assistant","message":{"content":"torn ' + S)                     # torn line
    lines.append(json.dumps({"type": "assistant", "timestamp": ts(),
                             "message": {"model": "<synthetic>", "content": [{"type": "text", "text": S}]}}))
    asst("m15s", [("t15s", "Bash", {"command": "buddy who " + S})], side=True)               # sidechain
    with open(os.path.join(proj, "s1.jsonl"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    # a subagent file: L only
    lines[:] = []
    asst("m16", [("t16", "Bash", {"command": "buddy ls " + S})])
    with open(os.path.join(proj, "s1", "subagents", "agent-a.jsonl"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    # another project: a resumed copy of m1 (dropped) and one request of its own
    lines[:] = []
    clock[0] += 3600
    bash("m1", "t1", "buddy claim a", "REFUSED: held " + S)
    bash("m17", "t17", "make test " + S, "ok " + S)
    clock[0] += 7 * 86400  # a week with hook text and no request
    hook("SessionStart", "hook_success", "BUDDY live claims " + S)
    with open(os.path.join(other, "s2.jsonl"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    # s3, week of 2025-12-01 (#150/#153): a typed turn holding a handoff
    # notice, a read and its re-read, a test, the state note, an edit and the
    # commit, then the READY turn (park, msg, wake delivery, text); a peer
    # wake turn carrying a coordinator's inbox line (inbox, text, wait); the
    # wait's task notification turn (ScheduleWakeup).
    lines[:] = []
    clock[0] = 14 * 86400

    def turn(kind, content, meta=False, **extra):
        rec = {"type": "user", "timestamp": ts(), "turnOrigin": kind, "message": {"content": content}}
        if meta:
            rec["isMeta"] = True
        rec.update(extra)
        lines.append(json.dumps(rec))

    turn("human", "go " + S)
    hook("UserPromptSubmit", "hook_additional_context", "BUDDY: your prompt was 301k " + S)  # handoff
    asst("m30", [("t30", "Read", {"file_path": "/fx/a" + S})])
    lines.append(lines[-1])  # a repeated assistant record: one Read, not a read and a re-read
    res("t30", "a " + S)
    asst("m31", [("t31", "Read", {"file_path": "/fx/a" + S, "offset": 5})])
    res("t31", "a " + S)
    bash("m32", "t32", "go test ./x/... " + S, "ok " + S)
    # the note written beside a msg: the request's act is msg, and it still marks U's phase
    bash("m33", "t33", "cat > /fx/%s-state.md <<'EOF'\n%s\nEOF\nbuddy msg orc-1 'past size %s'" % (S, S, S),
         "queued " + S)
    asst("m34", [("t34", "Edit", {"file_path": "/fx/" + S, "old_string": S, "new_string": S})])
    res("t34", "edited " + S)
    bash("m35", "t35", "git commit -m '%s'" % S, "[x 1] " + S)
    bash("m36", "t36", "buddy release item --to orc-1 --in-run r1 " + S, "parked " + S)
    bash("m37", "t37", "buddy msg orc-1 'READY %s' && git log -1" % S, "queued " + S)
    asst("m38", [("t38", "SendMessage", {"to": "uds:/" + S,
                                         "message": "buddy mail #7 is queued for you (10:00:00Z): run buddy inbox"})])
    res("t38", "sent " + S)
    asst("m39", [], text="done " + S)
    turn("peer", "<cross-session-message>" + S, meta=True,
         origin={"kind": "peer", "from": "uds:/" + S,
                 "body": "buddy mail #9 is queued for you (10:01:00Z): run buddy inbox"})
    hook("UserPromptSubmit", "hook_additional_context",
         "BUDDY MESSAGES (x):\n  #9 [orc-1] " + S + "\n")
    bash("m40", "t40", "buddy inbox", '  #9 ["operator (%s)"] %s\n' % (S, S))
    asst("m41", [], text="ack " + S)
    bash("m42", "t42", "buddy fleet wait --for-mail --block", "started " + S)
    turn("task_notification", "<task-notification><tool-use-id>t42</tool-use-id><summary>%s</summary>"
         "</task-notification>" % S)
    # two calls: the request's act is the earlier in ACT_ORDER (schedule-wakeup)
    asst("m43", [("t43b", MCP_PREFIX + "chat_read", {"room": S}),
                 ("t43", "ScheduleWakeup", {"delaySeconds": 1200, "prompt": S})])
    res("t43b", "chat " + S)
    res("t43", "scheduled " + S)
    # a second wake straight after the wait's landing: T2's other order
    turn("peer", "<cross-session-message>" + S, meta=True,
         origin={"kind": "peer", "from": "uds:/" + S,
                 "body": "buddy mail #10 is queued for you (10:02:00Z): run buddy inbox"})
    # its own prompt size, so T2 can tell each turn's tokens apart (3,330 for m40-m42, 1,110 for m43)
    asst("m44", [], usage=(10, 7000, 100, 5), text="again " + S)
    with open(os.path.join(proj, "s3.jsonl"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    # s4, week of 2025-12-08: the state note written by the Write tool (s3's is a Bash note),
    # after a handoff notice, then one request after it
    lines[:] = []
    clock[0] = 21 * 86400
    turn("human", "go " + S)
    # its own uuid: a hook record seen twice (by uuid) is a resumed copy, and s3's is h1 too
    hook("UserPromptSubmit", "hook_additional_context", "BUDDY: your prompt was 301k " + S, uid="h4-1")
    asst("m50", [("t50", "Write", {"file_path": "/fx/%s-state.md" % S, "content": S})])
    res("t50", "written " + S)
    bash("m51", "t51", "cat README.md " + S, "text " + S)
    # a SendMessage quoting the wake line inside other text is not a wake delivery
    asst("m52", [("t52", "SendMessage", {"to": "uds:/" + S, "message": "quoting buddy mail #8 is queued for "
                                         "you (10:00:00Z): run buddy inbox, then " + S})])
    res("t52", "sent " + S)
    with open(os.path.join(proj, "s4.jsonl"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    # s5, week of 2025-12-15 (#185): a coordinator by its digest's label. A typed turn that sends
    # a msg and is held for the owed-wait line, its held step arming a mail wait; that wait's
    # notice (exit 3, expired) opens a turn that only re-arms, on a claim; that one's notice (exit
    # 0, landed) opens a turn that reads the job's output and does other work; a notice for a
    # mail wait cleared by its own session (exit 4) opens a turn with no call at all.
    lines[:] = []
    clock[0] = 28 * 86400

    def notice(tid, tail):
        turn("task_notification", "<task-notification><tool-use-id>%s</tool-use-id><status>x</status>"
             "<summary>Background command \"%s failed with exit code 9\" %s</summary>"
             "</task-notification>" % (tid, S, tail))

    hook("SessionStart", "hook_success", "BUDDY: you are session orc-7 (%s). Claim " % S, uid="h5-1")
    turn("human", "go " + S)
    bash("m60", "t60", "buddy msg lane 'go %s'" % S, "queued " + S)
    asst("m60b", [], text="resting " + S)
    hook("Stop", "hook_blocking_error",
         "BUDDY: you hold a claim, but no wait is declared, so a reply sent while you rest wakes nothing " + S,
         uid="h5-2")
    bash("m61", "t61", "buddy wait --for-mail --until 30m --block", "started " + S)
    notice("t61", "failed with exit code 3")
    bash("m62", "t62", "buddy wait clear; buddy wait --on=r1 --block || buddy wait --until 5m", "started " + S)
    notice("t62", "completed (exit code 0)")
    asst("m63", [("t63", "Read", {"file_path": "/fx/%s/tasks/b1.output" % S})])
    res("t63", "LANDED " + S)
    bash("m64", "t64", "git merge --ff-only x && buddy wait --for-mail --block", "started " + S)
    notice("t64", "failed with exit code 4")
    asst("m65", [], text="nothing to do " + S)
    with open(os.path.join(proj, "s5.jsonl"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    # s6, same week: no digest label, a coordinator by its buddy-fleet skill load; a wake turn
    # that reads a background job's output file (job control there, not a read), then its inbox,
    # and declares a timer with no block: rearm-only
    lines[:] = []
    turn("human", "go " + S)
    asst("m70", [("t70", "Skill", {"skill": "buddy-fleet"})])
    res("t70", "Launching skill: buddy-fleet")
    turn("peer", "<cross-session-message>" + S, meta=True,
         origin={"kind": "peer", "from": "uds:/" + S,
                 "body": "buddy mail #11 is queued for you (10:03:00Z): run buddy inbox"})
    asst("m70b", [("t70b", "Read", {"file_path": "/fx/%s/tasks/b2.output" % S})])
    res("t70b", "ok " + S)
    bash("m71", "t71", "buddy inbox && buddy wait --until 2h", "declared " + S)
    with open(os.path.join(proj, "s6.jsonl"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    # s7, week of 2025-12-22 (#218): a coordinator by its digest's label opens two lanes and forms a
    # run in a typed turn (the run's claim twice: one run), then rests on a mail wait. Its notice
    # (exit 0) opens a turn whose inbox read is a hand-on alone; a peer wake's turn reads a READY
    # beside a hand-on (lane-mail: one turn carried both); a mail wait re-armed over itself (exit
    # 4); a keep-alive fire; a test's notice; a wake whose turn reads no inbox line; a wake reading a
    # hand-on from a third, quoted label, by hook text. Three lanes, one run, eight turns.
    lines[:] = []
    clock[0] = 35 * 86400
    hook("SessionStart", "hook_success", "BUDDY: you are session orc-9 (%s). Claim " % S, uid="h7-1")
    turn("human", "go " + S)
    bash("m80", "t80", "herdr agent start lane-a --kind claude --pane p1 -- -n lane-a '%s'" % S, "x " + S)
    bash("m81", "t81", "env -u CLAUDE_CODE_SESSION_ID claude --bg -n lane-b '%s'" % S, "x " + S)
    bash("m82", "t82", "buddy claim r9 --desc '%s' --scope .buddy/slot/main --scope=.buddy/slot/r9 && "
         "buddy claim r9 --desc x --scope .buddy/slot/r9 --scope .buddy/slot/main" % S, "ok " + S)
    bash("m83", "t83", "buddy wait --for-mail --block", "started " + S)
    notice("t83", "completed (exit code 0)")
    bash("m84", "t84", "buddy inbox", '#3 [lane-a] handed you claim "x" (release --to) %s\n' % S)
    bash("m85", "t85", "buddy wait --for-mail --block", "started " + S)
    turn("peer", "<cross-session-message>" + S, meta=True,
         origin={"kind": "peer", "from": "uds:/" + S,
                 "body": "buddy mail #4 is queued for you (10:04:00Z): run buddy inbox"})
    bash("m86", "t86", "buddy inbox", '#4 [lane-a] handed you x %s\n#5 ["lane-a (review)"] READY %s\n' % (S, S))
    asst("m86b", [], text="ok " + S)
    notice("t85", "failed with exit code 4")
    bash("m87", "t87", "buddy wait --for-mail --block", "started " + S)
    turn("scheduled", "tick " + S)
    asst("m88", [], text="tick " + S)
    bash("m89", "t89", "go test ./... " + S, "ok " + S)
    notice("t89", "completed (exit code 0)")
    asst("m90", [], text="tested " + S)
    turn("peer", "<cross-session-message>" + S, meta=True,
         origin={"kind": "peer", "from": "uds:/" + S,
                 "body": "buddy mail #6 is queued for you (10:05:00Z): run buddy inbox"})
    asst("m91", [], text="later " + S)
    turn("peer", "<cross-session-message>" + S, meta=True,
         origin={"kind": "peer", "from": "uds:/" + S,
                 "body": "buddy mail #7 is queued for you (10:06:00Z): run buddy inbox"})
    hook("UserPromptSubmit", "hook_additional_context",
         'BUDDY MESSAGES (x):\n  #7 ["lane c"] handed you %s\n' % S, uid="h7-2")
    asst("m92", [], text="noted " + S)
    with open(os.path.join(proj, "s7.jsonl"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(lines) + "\n")
    return repo


def _rows(text):
    """{table letter or name: [row lists]} from the report's output."""
    out, cur = {}, None
    for ln in text.splitlines():
        if ln.startswith("## "):
            cur = ln[3:].split(" ")[0] + "@" + ln.rsplit("scope=", 1)[-1] if "scope=" in ln else ln[3:].split(" ")[0]
            out[cur] = []
        elif cur and ln and not ln.startswith("week\t") and not ln.startswith("sessions\t"):
            out[cur].append(ln.split("\t"))
    return out


# ---------------------------------------------------------------- calls self-test (#216)
_CALLS_DDL = """
CREATE TABLE coord_calls (id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, auto INTEGER NOT NULL DEFAULT 1,
  session_id TEXT NOT NULL, incarnation TEXT NOT NULL DEFAULT 'i', coord INTEGER NOT NULL DEFAULT 0,
  subject TEXT NOT NULL DEFAULT '', subject_claim TEXT NOT NULL DEFAULT '', run_claim TEXT NOT NULL DEFAULT '',
  other_session TEXT NOT NULL DEFAULT '', other_incarnation TEXT NOT NULL DEFAULT '',
  other_coord INTEGER NOT NULL DEFAULT -1, state TEXT NOT NULL DEFAULT '', reds INTEGER NOT NULL DEFAULT -1,
  prompt INTEGER NOT NULL DEFAULT -1, peak INTEGER NOT NULL DEFAULT -1, dips INTEGER NOT NULL DEFAULT -1,
  size INTEGER NOT NULL DEFAULT -1, left_est INTEGER NOT NULL DEFAULT -1, riders_ready INTEGER NOT NULL DEFAULT -1,
  riders_waiting INTEGER NOT NULL DEFAULT -1, model TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL);
CREATE TABLE handoff_grants (id INTEGER PRIMARY KEY AUTOINCREMENT, session_id TEXT NOT NULL,
  incarnation TEXT NOT NULL, size INTEGER NOT NULL, max INTEGER NOT NULL, prompt INTEGER NOT NULL,
  note TEXT NOT NULL, granter_session TEXT NOT NULL, granter_incarnation TEXT NOT NULL, created INTEGER NOT NULL);
"""
_T0 = 1800000000


def _calls_fixture(d, ver=22, wal=False):
    """A ledger and transcripts under d: (ledger path, projects root, open
    connection or None). Every text field holds the sentinel."""
    led = os.path.join(d, "repo", ".git", "buddy.db")
    os.makedirs(os.path.dirname(led))
    con = sqlite3.connect(led)
    if wal:
        con.execute("PRAGMA journal_mode=WAL").fetchall()
    con.executescript(_CALLS_DDL)
    con.execute("PRAGMA user_version=%d" % ver)
    S = SENTINEL
    rows = [  # (kind, session, coord, subject_claim, run_claim, other, other_coord, state, prompt, size, dt)
        ("run-state", "sess-c", 1, "R1", "", "", -1, "forming", -1, -1, 0),
        ("ready", "sess-l0", 0, "I0", "R1", "", -1, "", -1, 300000, 100),
        ("run-state", "sess-c", 1, "R1", "", "", -1, "running", -1, -1, 200),
        ("outcome", "sess-c", 1, "I0", "", "", -1, "pass", -1, -1, 1000),
        ("run-state", "sess-c", 1, "R1", "", "", -1, "pass", -1, -1, 1000),
        ("hand-on", "sess-l", 0, "I1", "", "sess-c", 1, "", 300000, 300000, 2000),
        ("hand-on", "sess-l", 0, "I1d", "", "sess-c", 1, "", 300000, 300000, 2000),
        ("hand-on", "sess-x", 1, "I1", "", "sess-z", 0, "", -1, -1, 2050),   # a decoy: not the holder
        ("hand-on", "sess-c", 1, "I1", "", "sess-c2", 1, "", -1, -1, 2100),
        ("hand-on", "sess-c2", 1, "I1", "", "sess-s", 0, "", -1, -1, 2200),
        ("hand-on", "sess-l3", 0, "I3", "", "sess-c", 1, "", 280000, 300000, 2300),
        ("run-state", "sess-c2", 1, "R2", "", "", -1, "forming", -1, -1, 4000),
        ("ready", "sess-s", 0, "I1", "R2", "", -1, "", -1, 300000, 5000),
        ("hold-run", "sess-h", 1, "R2", "", "", -1, "", -1, -1, 5100),  # its tier counts too
        ("ready", "sess-l2", 0, "I2", "R2", "", -1, "", -1, 300000, 5200),
        ("unpark", "sess-c2", 1, "I2", "", "", -1, "", -1, -1, 5300),
        ("ready", "sess-l9", 0, "I9", "R9", "", -1, "", -1, 300000, 5400),  # another run's rider
        ("ready", "sess-l5", 0, "I5", "R2", "", -1, "", -1, 300000, 5500),
        ("run-state", "sess-c2", 1, "R2", "", "", -1, "running", -1, -1, 6000),
        ("run-state", "sess-c2", 1, "R2", "", "", -1, "pass", -1, -1, 9000),
        ("outcome", "sess-g", 0, "IG", "", "", -1, "pass", -1, 300000, 9500),
        ("hand-on", "sess-l4", 0, "I4", "", "sess-s4", 0, "", 250000, 300000, 6900),  # no coordinator
        ("outcome", "sess-s4", 0, "I4", "", "", -1, "pass", -1, 300000, 7200),
        ("hand-on", "sess-l", 0, "I1e", "", "sess-s4", 0, "", 300000, 300000, 2000),  # a second act, same second
    ]
    for k, s, c, sc, rc, o, oc, st, p, sz, t in rows:
        con.execute("INSERT INTO coord_calls (kind, session_id, coord, subject, subject_claim, run_claim, "
                    "other_session, other_coord, state, prompt, size, model, note, created) "
                    "VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                    (k, s, c, S + sc, sc, rc, o, oc, st, p, sz, S, S, _T0 + t))
    for s, inc, sz, t in (("sess-g", "i", 340000, 10000), ("sess-g", "i", 380000, 12000),
                          ("sess-none", "i", S, 12100), ("sess-g", "j", 400000, 12200)):
        con.execute("INSERT INTO handoff_grants (session_id, incarnation, size, max, prompt, note, "
                    "granter_session, granter_incarnation, created) VALUES (?,?,?,?,?,?,?,?,?)",
                    (s, inc, sz, 500000, 1, S, S, S, _T0 + t))
    con.commit()
    if not wal:
        con.close()
        con = None
    root = os.path.join(d, "projects")

    def ts(t):
        return dt.datetime.fromtimestamp(_T0 + t, dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.000Z")

    def tx(proj, sid, reqs):
        os.makedirs(os.path.join(root, proj), exist_ok=True)
        with open(os.path.join(root, proj, sid + ".jsonl"), "w", encoding="utf-8") as fh:
            fh.write(json.dumps({"type": "user", "timestamp": ts(reqs[0][0] - 50), "uuid": "u0",
                                 "message": {"role": "user", "content": S}}) + "\n")
            for n, q in enumerate(reqs):
                t, read, write, tool, side = q[:5]
                content = [{"type": "text", "text": S}]
                if tool:
                    content.append(dict(tool, type="tool_use", id="t%d" % n))
                fh.write(json.dumps({"type": "assistant", "timestamp": ts(t), "uuid": "a%d" % n,
                                     "isSidechain": side,
                                     "message": {"id": "m%d" % n, "model": "claude-x", "content": content,
                                                 "usage": {"input_tokens": 0, "cache_read_input_tokens": read,
                                                           "cache_creation_input_tokens": write,
                                                           "output_tokens": 5}}}) + "\n")
                if len(q) > 5:
                    fh.write(json.dumps({"type": "user", "timestamp": ts(t + 1), "uuid": "r%d" % n, "message": {
                        "role": "user", "content": [{"type": "tool_result", "tool_use_id": "t%d" % n,
                                                     "content": q[5], "is_error": True}]}}) + "\n")

    ed = {"name": "Edit", "input": {"file_path": "/x/" + S, "old_string": S, "new_string": S}}

    def sh(c):
        return {"name": "Bash", "input": {"command": c}}
    tx("-p-" + S, "sess-l", [(1000, 290000, 0, None, False), (1900, 300000, 0, None, False)])
    tx("-p-" + S, "sess-s", [(2300, 20000, 30000, None, False), (2350, 999999, 0, None, True),
                             (2400, 60000, 0, None, False), (2500, 70000, 0, ed, False),
                             (2600, 80000, 0, None, False)])
    tx("-p-q", "sess-c2", [(3000, 1000, 0, sh("sh scripts/check.sh hermetic"), False),
                           (5900, 1000, 0, sh("cd /w && buddy mem admit tier --wait 900 && "
                                              "{ sh scripts/check.sh hermetic > /t/" + S + " 2>&1; }"), False),
                           (5950, 1000, 0, sh("ps -Ao command= | awk '$2==\"scripts/check.sh\"'"), False),
                           (5960, 1000, 0, sh("grep 'scripts/check.sh hermetic' /t/x"), False),
                           (5970, 1000, 0, sh("sh scripts/check.sh hermetic"), False,
                            "PreToolUse:Bash hook error: [buddy gate]: MEMORY GATE: wait " + S),
                           (5980, 1000, 0, sh("sh scripts/check.sh hermetic"), False,
                            "PreToolUse:Bash hook error: [policy]: refused " + S),
                           (5990, 1000, 0, sh("printf '%s\\n' 'sh scripts/check.sh hermetic'"), False),
                           (20000, 1000, 0, sh("sh scripts/check.sh"), False)])
    tx("-p-q", "sess-g", [(9000, 310000, 0, None, False), (10500, 320000, 0, None, False),
                          (11000, 290000, 0, None, False), (12000, 345000, 0, None, False),
                          (12500, 350000, 0, None, False),
                          (13000, 330000, 0, None, False), (13500, 340000, 0, None, False)])
    tx("-p-q", "sess-h", [(5150, 1000, 0, sh("sh scripts/check.sh hermetic"), False),
                          (9100, 1000, 0, sh("sh scripts/check.sh hermetic"), False)])
    tx("-p-q", "sess-s4", [(7000, 10000, 5000, None, False), (7100, 20000, 0, sh("git commit -m " + S), False)])
    return led, root, con


def _p_tables(text):
    out, cur = {}, None
    for ln in text.splitlines():
        if ln.startswith("## P"):
            cur = ln[3:5]
            out[cur] = []
        elif cur and "\t" in ln and not ln.split("\t")[0].isalpha():
            out[cur].append(ln.split("\t"))
    return out


def calls_self_test(want):
    for cmd, hit in (("sh scripts/check.sh hermetic", True), ("cd x && sh scripts/check.sh", True),
                     ("buddy mem admit tier && { sh /a/b/scripts/check.sh hermetic > f; }", True),
                     ("scripts/check.sh all", True), ("( cd x; ./scripts/check.sh )", True),
                     ("timeout 900 bash -e scripts/check.sh", True), ("sh scripts/check-wait.sh", False),
                     ("awk '$2==\"scripts/check.sh\"'", False), ("grep 'scripts/check.sh hermetic' f", False),
                     ("printf '%s' 'sh scripts/check.sh hermetic'", False), ("echo scripts/check.sh", False)):
        want(tier_call(cmd) == hit, "tier_call on %r" % cmd)
    for wal in (False, True):
        with tempfile.TemporaryDirectory() as d:
            led, root, con = _calls_fixture(d, wal=wal)
            before = sorted(os.listdir(os.path.dirname(led)))
            o, e = io.StringIO(), io.StringIO()
            rc = run_calls(root, led, o, e)
            # Listed BEFORE the fixture's own close: the last close of a WAL
            # database deletes its -wal and -shm. Apple's SQLite keeps them, so
            # the other order passed under /usr/bin/python3 and failed on CI.
            after = sorted(os.listdir(os.path.dirname(led)))
            if con is not None:
                con.close()
            want(rc == 0 and not e.getvalue(), "--calls on the fixture (wal=%s): rc %d" % (wal, rc))
            want(after == before, "--calls wrote beside the ledger")
            text = o.getvalue()
            want(SENTINEL not in text and "sess-" not in text, "--calls printed a text field (wal=%s)" % wal)
            P = _p_tables(text)
            want(P.get("P1") == [
                ["#24", "2027-01-15", "1", "300000", "yes", "5000", "1", "15000", "1", "20000", "280000"],
                ["#22", "2027-01-15", "1", "250000", "yes", "5000", "1", "15000", "1", "20000", "230000"],
                ["#11", "2027-01-15", "1", "280000", "no"] + [UNK] * 6,
                ["#6", "2027-01-15", "2", "300000", "yes", "30000", "2", "110000", "2", "150000", "450000"]],
                "P1 (wal=%s): %r" % (wal, P.get("P1")))
            want(P.get("P2") == [
                ["g4", "2027-01-15", UNK, "400000", "yes", UNK, UNK, UNK, "15000", "3"],
                ["g3", "2027-01-15", UNK, UNK, "no", UNK, UNK, UNK, "15000", "3"],
                ["g2", "2027-01-15", "340000", "380000", "yes", "2", "695000", "15000", "15000", "3"],
                ["g1", "2027-01-15", "300000", "340000", "yes", "5", "1685000", "185000", "15000", "3"]],
                "P2 (wal=%s): %r" % (wal, P.get("P2")))
            want(P.get("P3") == [
                ["#20", "2027-01-15", "pass", "hold-run", "2", "7500", "4000", "2", "3000"],
                ["#5", "2027-01-15", "pass", "-", "1", "900", "900", UNK, "800"]],
                "P3 (wal=%s): %r" % (wal, P.get("P3")))
            want("median running_to_close_s 1900 over 2 closed runs" in text, "P3's one more tier")
            want(P.get("P4") == [
                ["#24", "2027-01-15", "open", "2", "2", UNK],
                ["#22", "2027-01-15", "pass", "2", "1", UNK],
                ["#21", "2027-01-15", "pass", "1", "1", "550"],
                ["#18", "2027-01-15", "ready", "1", "0", UNK],
                ["#17", "2027-01-15", "ready", "1", "0", UNK],
                ["#15", "2027-01-15", "open", "1", "0", UNK],
                ["#11", "2027-01-15", "open", "1", "0", UNK],
                ["#7", "2027-01-15", "open", "1", "1", UNK],
                ["#6", "2027-01-15", "ready", "2", "2", "4050"],
                ["#2", "2027-01-15", "pass", "1", "0", UNK]],
                "P4 (wal=%s): %r" % (wal, P.get("P4")))
    # A WAL its last close removed between the listing and the reads is
    # copied again, never copied as nothing.
    with tempfile.TemporaryDirectory() as d:
        led, root, con = _calls_fixture(d, wal=True)
        real, gone = _read_bytes, []

        def flaky(p):
            if p.endswith("-wal") and len(gone) < 2:
                gone.append(p)
                return None
            return real(p)
        globals()["_read_bytes"] = flaky
        try:
            with tempfile.TemporaryDirectory() as d2:
                n = ledger_snapshot(led, d2).execute("SELECT count(*) FROM coord_calls").fetchone()[0]
        except Exception as ex:
            n = type(ex).__name__
        finally:
            globals()["_read_bytes"] = real
            con.close()
        want(n == 24 and len(gone) == 2, "a vanished WAL is copied again: %r" % (n,))
    # An unreadable transcript is not observed; a hard-linked ledger is refused.
    with tempfile.TemporaryDirectory() as d:
        led, root, _ = _calls_fixture(d)
        g = os.path.join(root, "-p-q", "sess-g.jsonl")
        os.chmod(g, 0)
        o, e = io.StringIO(), io.StringIO()
        rc = run_calls(root, led, o, e)
        os.chmod(g, 0o600)
        P = _p_tables(o.getvalue())
        unread = os.access(g, os.R_OK) and rc == 0 and [r[:8] for r in P.get("P2", [])[2:]]
        want(unread == [["g2", "2027-01-15", "340000", "380000", "no", UNK, UNK, UNK],
                        ["g1", "2027-01-15", "300000", "340000", "no", UNK, UNK, UNK]],
             "an unreadable transcript reads as observed: %r" % (unread,))
        os.link(led, led + ".alias")
        o, e = io.StringIO(), io.StringIO()
        want(run_calls(root, led, o, e) == 1 and "(a hard link)" in e.getvalue(), "a hard-linked ledger")
    with tempfile.TemporaryDirectory() as d:
        led, root, _ = _calls_fixture(d, ver=21)
        o, e = io.StringIO(), io.StringIO()
        want(run_calls(root, led, o, e) == 1 and "ledger unreadable (a schema" in e.getvalue()
             and not o.getvalue(), "a schema-21 ledger is refused")
        o, e = io.StringIO(), io.StringIO()
        want(run_calls(root, led + "x", o, e) == 1 and "(no ledger)" in e.getvalue(), "a missing ledger")
        want(ledger_path(os.path.join(d, "repo")) == led, "the ledger of a main checkout")
        os.makedirs(os.path.join(d, "wt", "sub"))
        with open(os.path.join(d, "wt", ".git"), "w") as fh:
            fh.write("gitdir: %s\n" % os.path.join(d, "repo", ".git", "worktrees", "wt"))
        want(ledger_path(os.path.join(d, "wt", "sub")) == led, "the ledger of a linked worktree")


def self_test(out, err):
    """Run the report over a fixture and check what each definition and each
    caveat fix must give. No assert: python -O strips it."""
    fails = []

    def want(cond, what):
        if not cond:
            fails.append(what)

    # The split and the three fixes, on commands alone.
    c = classify_bash("buddy who a; buddy who b")
    want(c["verbs"] == ["who", "who"] and c["coord"], "two buddy segments are two who segments")
    c = classify_bash('x=$(buddy ids take decision 1) && echo "$x"')
    want(c["verbs"] == ["ids"] and c["coord"] and c["insub"] == 1, "an ids call inside $( ) is counted")
    c = classify_bash('echo "`buddy who a`"')
    want(c["verbs"] == ["who"], "a backtick substitution inside double quotes is counted")
    c = classify_bash("echo '$(buddy who a)'")
    want(c["verbs"] == [] and c["loose"] == 2, "a substitution inside single quotes runs nothing")
    c = classify_bash('buddy wait --on a --ready "$(git rev-parse HEAD)"')
    want(c["verbs"] == ["wait"] and c["coord"], "a git call inside a verb's $( ) serves the verb")
    c = classify_bash("go test $(go list ./... | grep -v x)")
    want(c["testonly"], "a substitution does not stop a test run being one")
    c = classify_bash("buddy msg a \"$(buddy who b)\"")
    want(c["verbs"] == ["msg", "who"] and c["coord"], "a substitution inside a buddy call counts too")
    c = classify_bash("buddy mem admit test --wait 900 && { go test ./...; }")
    want(c["verbs"] == ["mem"] and not c["coord"] and c["testonly"],
         "a mem-admit-wrapped test is a test run, not coordination-only")
    for cmd in ("sh scripts/check-wait.sh", "python3 -I -B scripts/x.py --self-test",
                "timeout 600 go test -race ./internal/cli 2>&1 | tail -3", "gofmt -l .",
                "go vet ./... && sh scripts/check.sh hermetic > /tmp/o; echo rc=$?"):
        want(classify_bash(cmd)["testonly"], "a test run: " + cmd)
    for cmd in ("cat README.md", "go test ./... && git push", "buddy who a"):
        want(not classify_bash(cmd)["testonly"], "not a test run: " + cmd)
    want(classify_bash("git -C x commit -m y")["commit"], "git -C x commit is a commit")
    want(classify_bash("buddy who a # look; buddy ls")["verbs"] == ["who"], "a comment runs nothing")
    want(classify_bash('buddy msg p "$(printf "%s" "ok; buddy who p")"')["verbs"] == ["msg"],
         "a quoted separator inside a double-quoted $( ) splits nothing")
    want(classify_bash("buddy \\\n  who a")["verbs"] == ["who"], "a line continuation joins the words")
    c = classify_bash("command -v buddy && buddy inbox")
    want(c["verbs"] == ["inbox"] and not c["coord"], "command -v is a lookup, not a buddy call")
    want(classify_bash("buddy frobnicate")["verbs"] == ["OTHER"], "an unknown verb prints as OTHER")
    # #150/#153 acts on commands alone, each with its negative control
    for cmd, act in (("cat > ~/.buddy/briefs/x-state.md <<'EOF'\nn\nEOF", "state-note"),
                     ("echo n | tee -a docs/HANDOFF-2.md", "state-note"),
                     ("buddy release a --to b --in-run r", "release-park"),
                     ("buddy release a", "release"), ("buddy fleet wait --block", "wait"),
                     ("buddy release a --in-run=r", "release-park"),
                     ("git log -3 | head", "git-read"), ("git push", "other-bash"),
                     ("buddy who a", "look"), ("sed -n 1,5p x", "read")):
        got = classify_bash(cmd)["acts"]
        want(act in got, "act %s for %r, got %r" % (act, cmd, got))
    for cmd in ("printf x >| lane-state.md", "printf n > a-state.md; buddy msg orc-1 READY",
                'echo n >> "/x/handoff 2.md"'):
        want("state-note" in classify_bash(cmd)["acts"], "a state note: " + cmd)
    want({"state-note", "msg"} <= classify_bash("printf n > a-state.md; buddy msg orc-1 READY")["acts"],
         "a note beside a msg keeps both acts")
    for cmd in ("cat docs/handoff.md", "go test ./... > /tmp/handoff.log", "echo x > notes.md",
                "echo 'x > lane-state.md'"):
        want("state-note" not in classify_bash(cmd)["acts"], "not a state note: " + cmd)
    for cmd, act in (("git worktree add ../lane", "other-bash"), ("git worktree list", "git-read"),
                     ("git branch -D x", "other-bash"), ("git branch", "git-read"),
                     ("sed -i '' 's/a/b/' f", "other-bash"), ("find . -name x -delete", "other-bash"),
                     ("find . -name x", "read")):
        want(classify_bash(cmd)["acts"] == {act}, "act %s for %r, got %r" % (act, cmd, classify_bash(cmd)["acts"]))
    want(classify_bash("go test ./... 2>&1 | tail -3")["acts"] == {"test-run"},
         "a test-only call's acts are test-run alone")
    # mail-sender classes, never a label
    for line, cls in (('  #9 ["operator (x)"] hi', {"operator"}), ("  #9 [operator] hi", {"operator"}),
                      ("  #3 [orc-2] x", {"coordinator"}), ("  #4 CORRECTS #3 (above) — [p1] y", {"peer"}),
                      ("BUDDY MESSAGES (x):\n  #1 [a] b\n  #2 [orc-1] c\n", {"peer", "coordinator"}),
                      ("no inbox line [orc-1]", set()), ("  #9 [orc-1] status — [operator] next", {"coordinator"}),
                      ("  #9 [operator-helper] x", {"peer"}),
                      ('  #9 declared RELAYED from "a", not re-measured — [orc-3] x', {"coordinator"})):
        want(senders_of(line) == cls, "senders_of %r: %r" % (line, senders_of(line)))
    # turn starts, each kind once, and what starts no turn
    for rec, msg_, kind in (
            ({"turnOrigin": "human"}, {"content": "x"}, "operator-typed"),
            ({"turnOrigin": "peer", "origin": {"body": "buddy mail #3 is queued for you (01:02:03Z): run buddy inbox"}},
             {"content": "x"}, "peer:buddy-wake"),
            ({"turnOrigin": "peer", "origin": {"body": "buddy mail #3 is queued for you (01:02:03): run buddy inbox"}},
             {"content": "x"}, "peer:buddy-wake"),
            ({"turnOrigin": "peer", "origin": {"body": "buddy mail is queued for you: run buddy inbox"}},
             {"content": "x"}, "peer:buddy-wake"),
            ({"turnOrigin": "peer", "origin": {"body": "buddy mail #3 is queued for you (01:02): run buddy inbox"}},
             {"content": "x"}, "peer:session"),
            ({"turnOrigin": "peer", "origin": {"body": "quoting buddy mail #3 is queued for you (01:02:03Z): "
                                                      "run buddy inbox, then reply"}},
             {"content": "x"}, "peer:session"),
            ({"turnOrigin": "peer", "origin": {"body": "x", "handback": True}}, {"content": "x"},
             "peer:subagent-handback"),
            ({"turnOrigin": "peer", "origin": {"body": "x", "from": "uds:/x"}}, {"content": "x"}, "peer:session"),
            ({"turnOrigin": "peer", "origin": {"body": "Do not send buddy mail #7 is queued for you ("}},
             {"content": "x"}, "peer:session"),
            ({"turnOrigin": "task_notification"}, {"content": "<tool-use-id>t9</tool-use-id>"}, ("task", "t9")),
            ({"turnOrigin": "scheduled"}, {"content": "x"}, "scheduled"),
            ({"turnOrigin": "sdk"}, {"content": "x"}, "other"),
            ({}, {"content": "typed"}, "other"),
            ({"isMeta": True}, {"content": "skill body"}, None),
            ({"turnOrigin": "human", "turnCompanion": True}, {"content": "x"}, None),
            ({"turnOrigin": "human", "isSidechain": True}, {"content": "x"}, None),
            ({}, {"content": [{"type": "tool_result", "tool_use_id": "t"}]}, None)):
        got = turn_trigger(rec, msg_)
        want(got == kind, "turn_trigger %r: %r, want %r" % (rec, got, kind))

    saved = os.environ.get("TZ")
    os.environ["TZ"] = "UTC"
    time.tzset()
    try:
        with tempfile.TemporaryDirectory() as d:
            repo = _fixture(d)
            buf = io.StringIO()
            rc = run(d, None, repo, 1, buf)
    finally:
        if saved is None:
            os.environ.pop("TZ", None)
        else:
            os.environ["TZ"] = saved
        time.tzset()
    text = buf.getvalue()
    want(rc == 0, "the report ran")
    want(SENTINEL not in text, "no transcript text reaches the output")
    T = _rows(text)
    WK = "2025-11-17"

    def row(table, *key):
        for r in T.get(table, []):
            if tuple(r[:len(key)]) == key:
                return r
        return None

    a = row("A@machine", WK)
    # main requests: s1 m1..m14 (14) + s2 m17 (m1's copy dropped) = 15
    want(a is not None and a[2] == "15", "A: 15 main requests (a resumed copy is dropped), got %r" % (a,))
    ar = row("A@repo", WK)
    want(ar is not None and ar[2] == "14", "A repo: the other project's request is not the repo's")
    who = row("C@machine", WK, "who")
    want(who is not None and who[2] == "1" and who[5] == "2", "C: one who call, two who segments: %r" % (who,))
    ids = row("C@machine", WK, "ids")
    want(ids is not None and ids[5] == "1", "C: the ids call inside $( ) is counted")
    wait = row("C@machine", WK, "wait")
    want(wait is not None and wait[2] == "1", "C: a call behind `timeout 900` is counted")
    want(row("C@machine", WK, "ls") is None, "C: a subagent's call is not a main-thread call")
    # coordination-only: m1 claim, m2 who, m3 ids, m5 skill, m13 wait = 5 (m8 has an MCP read
    # beside an MCP tool outside the table, both coordination); m8 too = 6
    d_ = row("D@machine", WK)
    want(d_ is not None and d_[1] == "6", "D: six coordination-only requests, got %r" % (d_,))
    want(row("D2@machine", WK, "mcp:(other)") is None and row("D2@machine", WK, "mcp:chat_read") is not None,
         "D2: the request's first item is its first tool")
    want(row("I@machine", WK, "(other)") is not None, "I: an MCP tool outside the table prints as (other)")
    e = row("E@machine", WK)
    want(e is not None and e[1] == "2", "E: m4 and m11 are a buddy verb beside other work, got %r" % (e,))
    want(row("F@machine", WK, "UserPromptSubmit", "inbox") is not None, "F: the inbox delivery")
    want(row("F@machine", WK, "Stop", "wait-owed") is not None, "F: the wait-owed line")
    want(row("F@machine", WK, "(other)", "chat-alert") is not None, "F: a hook event outside the table")
    want(row("F@machine", "2025-11-24", "SessionStart", "digest-claims") is not None,
         "F: a week with hook text and no request keeps its row")
    want(row("G@machine", WK, "memory-gate") is not None, "G: the memory-gate denial")
    g2 = row("G2@machine", WK)
    want(g2 is not None and g2[1] == "1", "G2: one refused claim (its resumed copy dropped)")
    h = row("H@machine", WK, "skill:buddy")
    want(h is not None and h[3] == str(len("Launching skill: buddy") + len("BODY " + SENTINEL)),
         "H: the skill result plus its meta body: %r" % (h,))
    k = row("K@machine", WK)
    # tail: m10 m11 m12 m13 m14 = 5 requests after m9's commit
    want(k is not None and k[1] == "1" and k[2] == "5", "K: one session, five tail requests: %r" % (k,))
    m = row("M@machine", WK)
    if m is not None:
        b = {TAIL_BUCKETS[i]: m[1 + 3 * i] for i in range(5)}
        want(b == {"1-coord-only": "1", "2-mixed": "0", "3-text-only": "1", "4-test-run": "2",
                   "5-other": "1"}, "M: tail buckets %r" % (b,))
        # the inbox text lands before m13: m13, m14 are after it
        want(m[17] == "2", "M: two tail requests after the inbox text, got %r" % (m[17],))
    else:
        want(False, "M: a row")
    n = row("N@machine", WK)
    # s1 ends this week; requests above 300k: m10 m11 m12; anchor before m11: m11..m14 after
    want(n is not None and n[6] == "3" and n[9] == "1" and n[10] == "4", "N: overrun %r" % (n,))
    l_ = row("L@machine", WK)
    want(l_ is not None and l_[1] == "2", "L: the sidechain and the subagent file's requests")
    j = row("J@machine", WK)
    want(j is not None and int(j[1]) > 0 and int(j[4]) > 0, "J: carried verb calls and skills")
    s = row("SUMMARY@machine", WK)
    want(s is not None and s[1] == "15", "SUMMARY: the week's requests")
    cav = dict((r[0], r[1]) for r in T.get("CAVEATS", []) if len(r) == 2)
    want(cav.get("bad_lines") == "1", "CAVEATS: the torn line is counted")
    want(cav.get("dup_requests_dropped") == "1", "CAVEATS: the resumed copy is dropped")
    want(cav.get("buddy_segments_inside_command_substitution") == "1", "CAVEATS: one segment inside $( )")
    want(cav.get("calls_with_more_than_one_buddy_segment") == "4", "CAVEATS: m2, m62, m71 and m82 have two segments or more")
    # #150/#153, over s3 (week of 2025-12-01)
    W3 = "2025-12-01"

    def col(table, idx, *key):
        r = row(table, *key)
        return r[idx] if r is not None and len(r) > idx else None

    for tg, n, turns in (("operator-typed", "4", "0"), ("peer:buddy-wake", "4", "2"), ("task:wait", "1", "1")):
        want((col("P@machine", 2, W3, tg), col("P@machine", 3, W3, tg)) == (n, turns),
             "P: %s tail requests %s in %s new turns: %r" % (tg, n, turns, row("P@machine", W3, tg)))
    want(col("P2@machine", 2, W3, "none") == "6" and col("P2@machine", 2, W3, "mixed") == "2"
         and col("P2@machine", 2, W3, "coordinator") == "1",
         "P2: the coordinator's hook line, then a quoted operator slot in `buddy inbox`'s result: %r"
         % (T.get("P2@machine"),))
    want(col("P3@machine", 2, W3, "inbox") == "1" and col("P3@machine", 2, W3, "none") == "8",
         "P3: one tail request after inbox hook text: %r" % (T.get("P3@machine"),))
    for a, n in (("release-park", "1"), ("msg", "1"), ("wake-delivery", "1"), ("text-only", "3"),
                 ("inbox", "1"), ("wait", "1"), ("schedule-wakeup", "1")):
        want(col("Q@machine", 2, W3, a) == n, "Q: %s %s: %r" % (a, n, row("Q@machine", W3, a)))
    want(col("Q2@machine", 3, W3, "peer:buddy-wake", "inbox") == "1", "Q2: inbox under the peer wake")
    want(col("Q3@machine", 2, W3, "wake-delivery") == "1" and col("Q3@machine", 2, W3, "read") == "1"
         and col("Q3@machine", 2, W3, "re-read") == "1" and col("Q3@machine", 2, W3, "msg") == "2",
         "Q3: every request by act: %r" % (T.get("Q3@machine"),))
    r3 = row("R@machine", W3)
    # m37 is a msg beside a git read: neither definition counts it, and its act is msg
    want(r3 is not None and r3[1] == "3" and r3[3] == "5" and r3[6] == "1" and r3[7] == "1"
         and r3[8] == "3" and r3[9] == "5", "R: 3 coordination-only, 5 with the wake and the "
         "ScheduleWakeup: %r" % (r3,))
    s3 = row("S@machine", W3)
    want(s3 is not None and s3[1:4] == ["1", "4", "4"] and s3[6] == "4" and s3[7] == "5" and s3[9] == "1",
         "S: one park, a READY turn of 4 (all READY acts), 5 requests after it: %r" % (s3,))
    want(col("S2@machine", 3, W3, "peer:buddy-wake", "coordinator") == "1"
         and col("S2@machine", 3, W3, "peer:buddy-wake", "mixed") == "2"
         and col("S2@machine", 3, W3, "task:wait", "none") == "1"
         and col("S2@machine", 3, W3, "peer:buddy-wake", "none") == "1", "S2: %r" % (T.get("S2@machine"),))
    want(col("T@machine", 2, W3, "operator-typed") == "1" and col("T@machine", 3, W3, "operator-typed") == "10"
         and col("T@machine", 3, W3, "peer:buddy-wake") == "4" and col("T@machine", 2, W3, "task:wait") == "1",
         "T: turns %r" % (T.get("T@machine"),))
    # wake (m40-m42) then the fleet wait's landing (m43), then a wake again (m44)
    t2a, t2b = row("T2@machine", W3, "peer:buddy-wake>task:wait"), row("T2@machine", W3, "task:wait>peer:buddy-wake")
    # each turn's prompt by value: m40-m42 3 x 1,110, m43 1,110, m44 7,110; the wake turn's column
    # names the wake side of the pair, never the other
    want(t2a is not None and t2a[2:8] == ["1", "3", "3330", "1", "1110", "3330"],
         "T2: wake then wait, the wake turn first: %r" % (t2a,))
    want(t2b is not None and t2b[2:8] == ["1", "1", "1110", "1", "7110", "7110"],
         "T2: wait then wake, the wake turn second: %r" % (t2b,))
    u3 = row("U@machine", W3)
    want(u3 is not None and u3[1:3] == ["1", "15"] and u3[5:8] == ["1", "3", "11"]
         and u3[8:12] == ["0", "3", "1", "11"],
         "U: 15 after the notice, 3 to the note, 11 after it: %r" % (u3,))
    for ph, a, n in (("1-to-note", "read", "1"), ("1-to-note", "re-read", "1"), ("1-to-note", "test-run", "1"),
                     ("2-note", "msg", "1"), ("3-after-note", "edit", "1"), ("3-after-note", "commit", "1")):
        want(col("U2@machine", 3, W3, ph, a) == n, "U2: %s %s: %r" % (ph, a, row("U2@machine", W3, ph, a)))
    want(col("U3@machine", 2, W3, "operator-typed") == "10", "U3: by trigger %r" % (T.get("U3@machine"),))
    # s4: a Write-tool state note marks the note phase too
    W4 = "2025-12-08"
    want(col("U@machine", 5, W4) == "1" and col("U2@machine", 3, W4, "2-note", "state-note") == "1"
         and col("U2@machine", 3, W4, "3-after-note", "read") == "1",
         "U: a Write-tool state note: %r %r" % (row("U@machine", W4), T.get("U2@machine")))
    want(col("R@machine", 6, W4) == "0" and col("Q3@machine", 2, W4, "sendmessage-other") == "1",
         "R/Q3: a quoted wake line is another SendMessage: %r" % (row("R@machine", W4),))
    want(col("P@machine", 2, WK, "other") == "5", "P: s1's prompt has no turnOrigin: other")
    # #185: wake turns. s3 (no digest label, no fleet skill) is `other`: its wake turn (inbox,
    # text, a fleet mail wait) only re-arms, the wait's notice names no exit status (other) and
    # opens a coord-only turn (a chat read beside a ScheduleWakeup), the last wake no call
    want(row("V@machine", W3, "other", "peer:buddy-wake", "rearm-only") == [
        W3, "other", "peer:buddy-wake", "rearm-only", "1", "3", "3330"]
         and col("V@machine", 4, W3, "other", "peer:buddy-wake", "no-call") == "1"
         and col("V@machine", 4, W3, "other", "task:wait", "coord-only") == "1"
         and row("V@machine", W3, "other", "operator-typed", "work") is None,
         "V: s3's wake turns by class, and no row for a typed turn: %r" % (T.get("V@machine"),))
    want(row("V2@machine", W3, "other", "mail", "other") == [W3, "other", "mail", "other", "1", "1", "1110", "0"],
         "V2: a fleet mail wait whose notice names no exit status: %r" % (T.get("V2@machine"),))
    W5 = "2025-12-15"
    for kind, end, quiet in (("mail", "expired", "1"), ("claim", "landed", "0"), ("mail", "replaced", "1")):
        want(row("V2@machine", W5, "coordinator", kind, end) == [W5, "coordinator", kind, end, "1",
                                                                 "1" if quiet == "1" else "2",
                                                                 "1110" if quiet == "1" else "2220", quiet],
             "V2: the coordinator's %s wait that %s: %r" % (kind, end, T.get("V2@machine")))
    want(len([r for r in T.get("V2@machine", []) if r[0] == W5]) == 3
         and not [r for r in T.get("V2@machine", []) if r[2] == "not-a-wait"],
         "V2: only the turns a wait's notice opened, never a peer's wake: %r" % (T.get("V2@machine"),))
    want(row("V@machine", W5, "coordinator", "peer:buddy-wake", "rearm-only") == [
        W5, "coordinator", "peer:buddy-wake", "rearm-only", "1", "2", "2220"],
         "V: s6's wake turn reads a job's output file and re-arms: rearm-only, two requests: %r"
         % (T.get("V@machine"),))
    want(col("V@machine", 4, W5, "coordinator", "task:wait", "rearm-only") == "1"
         and col("V@machine", 4, W5, "coordinator", "task:wait", "work") == "1"
         and col("V@machine", 4, W5, "coordinator", "task:wait", "no-call") == "1"
         and col("V@machine", 4, W5, "coordinator", "peer:buddy-wake", "rearm-only") == "1"
         and not [r for r in T.get("V@machine", []) if r[0] == W5 and r[1] == "other"],
         "V: a coordinator by label (s5) and by the fleet skill (s6), each turn's class: %r"
         % (T.get("V@machine"),))
    want(row("V3@machine", W5, "coordinator", "msg", "operator-typed") == [
        W5, "coordinator", "msg", "operator-typed", "1", "1110", "0"]
         and row("V3@machine", W5, "coordinator", "wait", "operator-typed") == [
             W5, "coordinator", "wait", "operator-typed", "1", "1110", "1"]
         and col("V3@machine", 4, W5, "coordinator", "wait", "task:wait") == "1"
         and col("V3@machine", 4, W5, "coordinator", "other", "operator-typed") == "1"
         and col("V3@machine", 4, W5, "coordinator", "other", "peer:buddy-wake") == "1",
         "V3: coordination-only requests by first item and trigger, one after the owed line: %r"
         % (T.get("V3@machine"),))
    want(row("V4@machine", W5, "coordinator", "wait") == [W5, "coordinator", "wait", "task:wait", "1", "1110"]
         and row("V4@machine", WK, "other", "(no request)") == [WK, "other", "(no request)", "(none)", "1", "0"],
         "V4: a hold answered by a wait whose notice opens the next turn, and s1's hold with no "
         "request after it: %r" % (T.get("V4@machine"),))
    # #218: s7's coordinator turns by cause, and per lane and per run
    W7 = "2025-12-22"
    for cause, n in (("operator", "1"), ("hand-on", "2"), ("lane-mail", "1"), ("mail-wait-replaced", "1"),
                     ("keep-alive", "1"), ("background-job", "1"), ("mail-unread", "1")):
        want(col("W@machine", 2, W7, cause) == n, "W: %s %s: %r" % (cause, n, T.get("W@machine")))
    want(row("W@machine", W7, "operator") == [W7, "operator", "1", "4", "4440", "0.33", "1.00"],
         "W: the typed turn's four requests, per lane (3) and per run (1): %r" % (row("W@machine", W7, "operator"),))
    want(len([r for r in T.get("W@machine", []) if r[0] == W7]) == 7
         and not [r for r in T.get("W@machine", []) if r[0] == W7 and r[1] in ("other", "wait-other", "other-mail")]
         and not [r for r in T.get("W@machine", []) if r[0] in (WK, W3, W4)]
         and col("W@machine", 2, W5, "wait-other") == "2" and col("W@machine", 2, W5, "mail-wait-replaced") == "1"
         and col("W@machine", 2, W5, "mail-unread") == "1",
         "W: seven causes in s7, none other; none for a session that is not a coordinator (s1, s3, s4); "
         "s5's expired mail wait and landed claim wait are wait-other, its exit 4 replaced: %r"
         % (T.get("W@machine"),))
    want(row("W2@machine", W7) == [W7, "1", "8", "3", "1", "2.67", "8.00", "1.67"],
         "W2: one coordinator, eight turns, three lanes (started, by --bg, heard by hook text), one run: %r"
         % (row("W2@machine", W7),))
    want(row("W2@repo", W7) == row("W2@machine", W7), "W2: the repo scope holds s7 too")
    for txt, got in (('  #1 [lane-a] handed you x', ({"hand-on"}, 1)), ('#1 [lane-a] READY', ({"lane-mail"}, 1)), ('  #1 [orc-2] go\n  #2 [operator] hi', ({"other-mail"}, 0)),
                     ('  #1 ["a] b"] handed you x', ({"hand-on"}, 1)), ('  #1 declared LEAD — [l] x', ({"lane-mail"}, 1)),
                     ('  #1 [l] says handed you x', ({"lane-mail"}, 1)), ('no line [l] handed you', (set(), 0))):
        k, ls = inbox_reads(txt)
        want((set(k), len(ls)) == got, "inbox_reads %r: %r" % (txt, (set(k), len(ls))))
    for cmd, marks in (("herdr agent start x --kind claude", ["lane"]), ("herdr agent start --help", []),
                       ("buddy mem admit lane && { herdr agent start x >l 2>&1; buddy who u; }", ["lane"]),
                       ("herdr tab create --label x", []), ("claude --bg -n y 'go'", ["lane"]), ("claude -n y", []),
                       ("buddy claim r --scope .buddy/slot/main", ["run"]), ("buddy claim r --scope=.buddy/slot/main", ["run"]),
                       ("buddy claim r --scope .buddy/slot/mainx", []), ("buddy claim --scope .buddy/slot/main", []),
                       ("buddy claim r --scope .buddy/slot/main --dry-run", []),
                       ('echo "$(herdr agent start z)"', [])):
        want([m[0] for m in classify_bash(cmd)["marks"]] == marks, "marks of %r: %r" % (cmd, classify_bash(cmd)["marks"]))
    for cmd, kinds in (("buddy wait --for-mail --block", ["mail"]), ("buddy wait --on r --ready HEAD", ["claim-noblock"]),
                       ("buddy fleet wait --until 2h --block", ["timer"]), ("buddy wait check", ["not-a-wait"]),
                       ("buddy fleet wait check", ["not-a-wait"]), ("buddy fleet wait --for-mail", ["mail-noblock"]),
                       ("buddy wait --on=r --block || buddy wait --until 5m", ["claim", "timer-noblock"]),
                       ("buddy wait --for-mail=true -block=1", ["mail"]),
                       ("buddy wait -for-mail=false --block=false --until 1h", ["timer-noblock"]),
                       ("buddy wait clear && buddy wait --on=r --block", ["not-a-wait", "claim"]),
                       ("buddy msg a \"$(buddy wait ls)\"", []), ("buddy who a", [])):
        want(classify_bash(cmd)["waits"] == kinds, "wait kinds of %r: %r" % (cmd, classify_bash(cmd)["waits"]))
    for txt, end in (("<summary>x completed (exit code 0)</summary>", "landed"),
                     ("<summary>x failed with exit code 3</summary>", "expired"),
                     ("<summary>x failed with exit code 4</summary>", "replaced"),
                     ("<summary>x failed with exit code 5</summary>", "session-ended"),
                     ("<summary>x was stopped because the system is running low on memory</summary>", "stopped"),
                     ("<summary>x failed with exit code 143</summary>", "other"),
                     ("<summary>\"failed with exit code 3\" completed (exit code 0)</summary>", "landed"),
                     ("<summary>x completed (exit code 1: No matches found)</summary>", "other"),
                     ("<summary>x</summary>", "other"),
                     # a description that quotes a whole ending: the LAST match in the notification
                     ("<summary>\"x completed (exit code 0)</summary>\" failed with exit code 4</summary>", "replaced"),
                     # the description's own words: an exit status wins, and a quoted "was stopped" is no stop
                     ("<summary>Background command \"check why worker was stopped\" failed with exit code 4</summary>",
                      "replaced"),
                     ("<summary>Background command \"it was stopped\" ended</summary>", "other"),
                     ("<summary>Background command \"x\" was stopped</summary>", "stopped"),
                     ("<summary>x completed (exit code 0)", "other"),
                     # two notifications in one record: the FIRST, whose job the trigger names
                     ("<task-notification><summary>x failed with exit code 4</summary></task-notification>"
                      "<task-notification><summary>y completed (exit code 0)</summary></task-notification>", "replaced")):
        want(task_end(txt) == end, "task_end %r: %r" % (txt, task_end(txt)))
    for txt, orc in (("BUDDY: you are session orc-7 (x). Claim", True),
                     ("BGHOOK state=armed\nBUDDY: you are session orc-7 (x). Claim", True),
                     ("BUDDY: you are session lane-a (x). Claim\n  #9 [op] Example: BUDDY: you are session orc-7", False),
                     ("BUDDY: you are session forc-7 (x)", False)):
        want(bool(ORC_DIGEST.search(txt)) == orc, "ORC_DIGEST on %r" % (txt,))
    for ncalls, acts, cls in ((0, set(), "no-call"), (1, set(REARM_ACTS), "rearm-only"), (2, {"wait"}, "rearm-only"),
                              (1, {"wait", "msg"}, "coord-only"), (1, set(REARM_ACTS | COORD_ACTS), "coord-only"),
                              (1, {"wait", "edit"}, "work"), (1, {"read"}, "work")):
        want(turn_class(ncalls, acts) == cls, "turn_class(%d, %r): %r" % (ncalls, sorted(acts), turn_class(ncalls, acts)))
    calls_self_test(want)
    # The positive control for the privacy check: the fixture holds the sentinel.
    with tempfile.TemporaryDirectory() as d:
        _fixture(d)
        held = 0
        for dp, _dn, fns in os.walk(d):
            for fn in fns:
                with open(os.path.join(dp, fn), "r", encoding="utf-8") as fh:
                    held += fh.read().count(SENTINEL)
        want(held >= 30, "control: the fixture plants the sentinel (%d)" % held)
    if fails:
        for f in fails:
            err.write("overhead-report self-test: FAIL - %s\n" % f)
        return 1
    out.write("overhead-report self-test: ok\n")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except KeyboardInterrupt:
        sys.exit(130)
    except BrokenPipeError:
        sys.exit(1)
    except Exception as e:  # never the message: it can quote transcript text
        sys.stderr.write("overhead-report: internal error (%s)\n" % type(e).__name__)
        sys.exit(1)
