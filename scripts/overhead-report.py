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
import sys
import tempfile
import time

USAGE = ("usage: overhead-report.sh [--weeks N] [--repo] [--jobs N]\n"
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
# ======================================================================
HANDOFF_AT = 300000

# The verb dispatch table of internal/cli/cli.go (var verbs);
# check-overhead-report.sh compares the two. `help` is answered before
# dispatch, so it is named apart.
VERBS = frozenset(
    "init hello bye beat idle busy gate commit-gate claim release ls sweep pause"
    " resume msg sent inbox sessions whose status who authority ids mem wait fleet"
    " lifecycle adapter diagnose update uninstall".split())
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


def is_git_commit(tok):
    if not tok or not re.match(r"^(?:.*/)?git$", tok[0]):
        return False
    k = 1
    while k < len(tok):
        t = tok[k]
        if t in ("-C", "-c", "--git-dir", "--work-tree"):
            k += 2
        elif t.startswith("-"):
            k += 1
        else:
            return t == "commit"
    return False


def judge(cmd, depth=0):
    """-> (verbs in order, other segment count, has_commit, test segments,
    non-test segments, buddy segments found inside a substitution)."""
    verbs, other, commit, ntest, nontest, insub = [], 0, False, 0, 0, 0
    for s in split_segments(cmd):
        bodies, outer = substitutions(s) if depth < SUBST_DEPTH else ([], s)
        tok = strip_prefix(tokens(outer))
        v = buddy_verb(tok)
        if v is not None:
            verbs.append(v)
            if depth:
                insub += 1
            if not (v == "mem" and len(tok) > 2 and tok[2] == "admit"):
                nontest += 1
        elif is_git_commit(tok):
            commit = True
            other += 1
            nontest += 1
        elif not tok or tok[0] in FILLER_FIRST or tok[0] in FRAME_FIRST:
            pass
        else:
            other += 1
            if TEST_CMD.match(" ".join(tok)):
                ntest += 1
            elif tok[0] not in TEST_FILLER:
                nontest += 1
        # A substitution adds its buddy segments and nothing else: the work
        # inside one serves the command around it (`buddy wait --ready
        # "$(git rev-parse HEAD)"` is a wait), so it neither makes a call
        # other work nor a test run. #149 read it so; moving that line would
        # move its coordination-only share (1,048 -> 1,034 requests, week of
        # 11-16, measured).
        for body in bodies:
            sv, _so, _sc, _st, _sn, si = judge(body, depth + 1)
            verbs += sv
            insub += si
    return verbs, other, commit, ntest, nontest, insub


def classify_bash(cmd):
    """-> dict(verb=first or None, verbs, coord, commit, testonly, loose, insub)"""
    verbs, other, commit, ntest, nontest, insub = judge(cmd)
    loose = 0
    if not verbs:
        for m in LOOSE_BUDDY.finditer(cmd):
            w = m.group(0).split()[-1]
            loose = max(loose, 2 if w in VERBS else 1)
    return dict(verb=verbs[0] if verbs else None, verbs=verbs, coord=bool(verbs) and other == 0,
                commit=commit, testonly=ntest > 0 and nontest == 0, loose=loose, insub=insub)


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
             bad=0, lines=0, reqs={}, tools={}, results={}, metas={}, hooks=[], compacts=[],
             synth=0, nontext_results=0, deny_python_hook=0, deny_unmatched=0)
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
                    elif name == "Skill":
                        sk = inp.get("skill") or inp.get("command") or ""
                        sk = sk.lstrip("/").split(":")[-1].strip() if isinstance(sk, str) else ""
                        info["skill"] = sk if sk in SKILLS else None
                    elif name == "Read":
                        fp = inp.get("file_path") if isinstance(inp.get("file_path"), str) else ""
                        info["skillfile"] = "/skills/buddy/" in fp or "/skills/buddy-fleet/" in fp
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
                            if isinstance(tid, str):
                                results[tid] = (ordn, blen(s), dk, bool(CLAIM_REFUSED.search(s)), side)
                        elif b.get("type") == "text" and isinstance(src, str) and o.get("isMeta"):
                            tx = b.get("text") if isinstance(b.get("text"), str) else ""
                            R["metas"][src] = R["metas"].get(src, 0) + blen(tx)
                if o.get("isCompactSummary"):
                    R["compacts"].append(ordn)
            elif t == "system":
                if o.get("subtype") == "compact_boundary":
                    R["compacts"].append(ordn)
            elif t == "attachment":
                a = o.get("attachment") if isinstance(o.get("attachment"), dict) else {}
                at = a.get("type") or ""
                ev = a.get("hookEvent") if a.get("hookEvent") in HOOK_EVENTS else "(other)"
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
                if isinstance(txt, str) and txt and any(mk in txt for mk in BUDDY_TEXT_MARKERS):
                    kind = first_kind(txt, HOOK_KINDS) or "other-BUDDY"
                    tu = a.get("toolUseID") or o.get("parentUuid") or uuid
                    key = (tu if isinstance(tu, str) else "", ev,
                           hashlib.sha1(txt.encode("utf-8", "surrogatepass")).hexdigest()[:16])
                    R["hooks"].append((ordn, ts, key, ev, kind, blen(txt), side, uuid))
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
    cav = collections.Counter()
    for k in ("files", "lines", "bad_lines", "unreadable_files", "synth", "dup_requests_dropped",
              "requests_no_ts", "compaction_boundaries", "tool_use_no_result", "hook_dup_dropped",
              "nontext_results", "deny_python_hook", "deny_candidates_unmatched",
              "denials_in_subagent_lines(not in G)", "calls_with_more_than_one_buddy_segment",
              "buddy_segments_inside_command_substitution",
              "bash_loose_buddy_mention_not_counted",
              "bash_loose_buddy_mention_not_counted_followed_by_a_verb_name"):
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
            tids = [t for t in r[7] if t not in seen_tid]
            seen_tid.update(tids)
            if not r[7]:
                bucket[o] = "3-text-only"
                continue
            if not tids:
                bucket[o] = "5-other"
                continue
            kinds, firsts, alltest = set(), [], True
            for t in tids:
                info = tools[t]
                nm = info["name"]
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
            if kinds == {"coord"}:
                bucket[o] = "1-coord-only"
                for s in sc:
                    w = A[s][wk]
                    w["coord_req"] += 1
                    w["coord_prompt"] += prompt
                    w["coord_output"] += r[5]
                    DV[s][(wk, firsts[0])] += 1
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
        inbox_ords, handoff_ords = [], []
        for (o, ts, key, ev, kind, nb, side, uuid) in R["hooks"]:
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
            if kind == "inbox":
                inbox_ords.append(o)
            elif kind == "handoff-size":
                handoff_ords.append(o)
        for s in sc:
            SS[s].append(ssb)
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
            ib = [i for i in inbox_ords if i > last_edit_ord]
            after_inbox = sum(1 for x in tail if x[0] > min(ib)) if ib else 0
            minutes = (mains[-1][2][1] - le[2][1]) / 60.0
            for s in sc:
                MW[s][wk].append((after_inbox, minutes))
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
    return dict(scopes=scopes, A=A, PROMPTS=PROMPTS, SESS_WEEK=SESS_WEEK, BIG=BIG, PREFIX=PREFIX,
                C=C, DV=DV, F=F, SS=SS, G=G, GCLAIM=GCLAIM, H=H, I=I, J=J, K=K, L=L, MB=MB,
                MW=MW, NS=NS, cav=cav)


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
    out.write("\n## CAVEATS (counts; what each means is in overhead-report.sh's header)\n")
    for k in sorted(X["cav"]):
        out.write("%s\t%d\n" % (k, X["cav"][k]))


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
    lastn, repo, jobs = None, False, None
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
        return refuse(err, "an argument this report does not take")
    root = os.environ.get("CLAUDE_PROJECTS_DIR") or os.path.expanduser("~/.claude/projects")
    if not os.path.isdir(root):
        return refuse(err, "no transcripts directory (CLAUDE_PROJECTS_DIR or ~/.claude/projects)")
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

    def hook(ev, at, text):
        a = {"type": at, "hookEvent": ev}
        if at == "hook_additional_context":
            a["content"] = [text]
        elif at == "hook_success":
            a["content"] = text
        else:
            a["blockingError"] = {"blockingError": text}
        lines.append(json.dumps({"type": "attachment", "timestamp": ts(), "uuid": "h%d" % len(lines),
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
    want(cav.get("calls_with_more_than_one_buddy_segment") == "1", "CAVEATS: m2 has two segments")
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
