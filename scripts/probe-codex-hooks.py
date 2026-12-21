#!/usr/bin/env python3
"""Re-measure Codex's PreToolUse hook wiring on one build, by outcome (#180).

  python3 -I scripts/probe-codex-hooks.py --codex <path to the build's bin/codex> --launch
  python3 -I -B scripts/probe-codex-hooks.py --self-test     (hermetic: a fake codex, launches nothing real)

LAUNCHES the codex it is given (`codex app-server --stdio`, foreground, against a
loopback model fixture): the operator's to run, never a lane's or a check's. Without
`--launch` it refuses and starts nothing. Run it in the foreground; it never
detaches and never backgrounds codex (CLAUDE.md "Never background codex exec").

WHY THIS EXISTS. scripts/measured-versions.tsv names the Codex build the wiring
was last measured on (0.169.0: D-236, D-237), and env-check WARNs "not
re-measured" on every newer one. Clearing that meant repeating D-236/D-237's O2
cells by hand in interactive TUI sessions, the operator trusting a fixture
project and typing a prompt, so every release left a warning nobody could
cheaply clear. This is those cells as one command, with a deterministic model.

WHY NOT qualify-codex.py (D-081's codex-shell-lifecycle-edge suite). It drives
the installed Codex against a loopback Responses fixture with the REAL buddy
gate inline in config.toml, and its deny-beside-allow covers the block for that
layer. It cannot measure the rest: the shipped gate sends Codex no
additionalContext (D9, internal/cli/ownclaim.go "THE CARRIER"), its fixture
records only tool outputs, it wires no hooks.json layer and not USAGE's
fail-closed line, and its result shape is pinned by an admission checker and
record digests. A measurement that grants no tier does not belong in an
admission runner. This file shares its PATTERNS (loopback fixture, hooks/list
then exact-hash trust, the app-server JSON-RPC sequence, the clean env),
re-written, never imported: importing it runs its admission reads.

THE ENGINE. D-237: interactive sessions' hooks ran in the machine-wide
app-server daemon (`.../app-server-daemon/releases/<v>/bin/codex app-server
--listen unix://`), the TUI only its client. `codex app-server --stdio` is that
binary and subcommand over another transport; the adapter and the admitted gate
suite drive it too. `codex exec` runs an embedded app-server (D-185, from
codex-rs), so it adds no engine of its own; it is not driven. CODEX_HOME is a
throwaway directory, so the user's daemon cannot be reached: the named build
runs every turn itself (D-237's condition for measuring a named build). Pass
the binary the daemon runs; the row printed names THAT binary's version.

THE ROUTES (#205). Each layer's first turn makes no call and reads what the
build offers the model, in `tools` and in `additional_tools` input items. Every
route offered is then driven, and no other: `direct` (apply_patch and
exec_command are the model's own tools) or `exec` (Code Mode: the model is
offered `functions.exec` alone, and a script calls tools.apply_patch(...) inside
it). 0.178.0 and 0.179.0 offer gpt-6.1-sol only `exec`, though the config says
`code_mode = false`, and still RUN a direct call the fixture sends, so a pass on
direct calls there would speak for a route no session has. The row names the
routes.

THE CELLS, for each route, each one turn of one thread, in each of two layers (`user`:
$CODEX_HOME/hooks.json; `project`: <work>/.codex/hooks.json in a project the
throwaway config trusts). The hook is USAGE "Opt-in wiring"'s command, byte for
byte but for the binary path, naming a STUB (not buddy), which logs each payload
before deciding by the patch's target file (<route>-<name>):
  allow    Add allow.txt            stub says nothing      the CONTROL: the patch lands, the stub logged it
  deny     Update deny.txt          stub denies, nonce     file unchanged, nonce in the model's tool output
  context  Add then Update context.txt, stub sends additionalContext (no decision), the same text twice:
                                    both patches land; after EACH call the next model request carries one
                                    more copy (D-237: an identical repeat delivered); no terminal hook status
                                    the allow control's turn did not show (D9's "marks a hook run failed")
  shell    exec_command `apply_patch <<'EOF'` (D-073's route), each a Bash hook: an Add of shellok.txt
                                    lands (the route's own control), then shell.txt is denied, nonce out;
                                    from 0.175.0 the allowed one draws a second hook, named apply_patch
  crash    Update crash.txt         stub SIGKILLs itself   the wiring's `exit 2` blocks: file unchanged,
                                    `buddy gate failed (status 137)` in the tool output (D-107)
ONLY A DENIAL PROVES A HOOK RAN, and a file left alone proves nothing on its
own (a patch can fail for other reasons): every blocking verdict needs the
stub's log line AND a string only the stub or the wrapper produced (a per-run
128-bit nonce, or the wrapper's text with the SIGKILL status) in what Codex sent
the model. The allow cell in the same thread is each verdict's control: patches
apply and the fixture's scripting works. Each cell's log lines are only those
written during its own turn.

WHAT IT NEVER TOUCHES: ~/.codex or an existing $CODEX_HOME (refused if the
throwaway resolves inside either, compared as files, not spellings: a
case-insensitive volume's other spelling is the same directory; it does EXECUTE
the binary the operator names, which may live there), the user's daemon, any
buddy ledger (the stub is not buddy), any repository's git config (git's
global and system config are nulled). The env is an allowlist (no credentials,
no proxies, no harness ids); the model provider is the loopback fixture, so
PROVIDER traffic is loopback (what else a native startup reaches is not
measured here). HOME IS THE OPERATOR'S, as are PATH, SHELL and TMPDIR, by
design (a foreign HOME is refused machine-wide): only CODEX_HOME is throwaway,
so what codex or the shell commands it runs read under HOME outside
CODEX_HOME (a shell rc, a ~/.config file) is the operator's and is not
measured here. The binary is hashed before every launch and at the end: a
build swapped mid-run (an updater) refuses the whole measurement rather than
record A's bytes over B's run; a binary whose --version is not one
`codex-cli <version>` line is refused before its first app-server launch.
Before the first launch the hook line is run once on a synthetic payload: a
stub that cannot run (an interpreter path the shebang cannot carry, a noexec
volume) refuses, so it never reads as Codex blocking or failing a hook.

NOT COVERED (open): an `exec` script's other shapes (parallel calls, a caught
rejection, a yield and `wait`): each script here makes one call; whether a real model
ACTS on the context (D-228's D10); the user's real wiring and trust (env-check's
rows); the config.toml hooks table (qualify-codex.py, with the real gate);
D-185's untrusted-project cell (an app-server thread/start with a cwd and a
writable sandbox can grant trust, D-185, so an untrusted control here would
measure the request, not the layer).

THE RECORD: <root>/record.json (root under /private/tmp, kept: it is the
evidence), one stdout line per cell, RECORD=<path>, and on an all-PASS run the
measured-versions.tsv row to commit (with the D-entry that records the run).
Exit: 0 every cell PASS (row printed); 1 any cell FAIL (it outranks the next);
2 refused, setup failed, or a cell CANNOT-ASSESS (its turn never completed or
ended other than completed, or the build offers no tool the cell scripts). No
row unless 0.
"""
import argparse
import datetime
import hashlib
import http.server
import json
import os
import pathlib
import queue
import re
import secrets
import shlex
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time

sys.dont_write_bytecode = True
REPO = pathlib.Path(__file__).resolve().parent.parent
SCHEMA = "buddy.codex-hook-probe.v1"
CELLS = ("allow", "deny", "context", "shell", "crash")
LAYERS = ("user", "project")
# How the model reaches a tool (#205). `direct`: apply_patch and exec_command are
# the model's own tools. `exec`: the model is offered Code Mode's `exec` alone and
# a script calls tools.apply_patch(...) / tools.exec_command(...) inside it, what
# 0.178.0 offers even under `code_mode = false`. Every route a build offers is
# driven, and no other: a call the model is not offered still runs when the
# fixture sends it (measured on 0.178.0 and 0.179.0), so a pass there would
# speak for a route no session has.
ROUTES = ("direct", "exec")
# From this version Codex runs PreToolUse a second time, as apply_patch, for a
# shell command it recognizes as a patch. The version is read from its source
# (openai/codex PR 65077); the second hook was seen on 0.178.0 and 0.179.0, and
# no build between D-237's and 0.178.0 was run.
SECOND_HOOK = (0, 175, 0)
MATCHER = "^(apply_patch|Bash)$"
# USAGE "Opt-in wiring"'s fail-closed line; the self-test pins it to USAGE's
# JSON block so the probe measures the line operators copy, not a paraphrase.
GATE_FAILED = ("buddy gate failed (status $?); refusing the tool call (the gate fails closed). "
               "Operator: rebuild the binary this hook names")
USAGE_PLACEHOLDER = "/absolute/path/to/buddy"
SEEDED = ("deny.txt", "shell.txt", "crash.txt")
# A terminal hook notification's status outside this set, in the context turn,
# is a recorded hook failure (D9's premise). Progress events ("running") are
# observations only: a started-then-completed run is the success shape.
HOOK_OK = {"completed", "success", "succeeded", "ok"}
# A status the allow control's turn also showed is subtracted (an unguessed
# success word), UNLESS it is failure-shaped: a build marking every hook run
# failed showed it in the control too, and subtracting it passed D9's check
# (Fable cross-check 2). "warn" alone is not failure-shaped: an informational
# hook warning on every turn ("hooks are experimental") is the control's too,
# and refusing to excuse it was a false FAIL (Codex code pass, C3).
FAILURE_SHAPED = re.compile(r"fail|error|abort|cancel|timeout|timed.?out|kill|crash|denied|block|reject|invalid")
# The probe's own names. A warning or error naming one of these (the root path,
# the client, the provider) is not "naming a hook" (Fable cross-check 3): the
# root prefix and both names contain the word.
ROOT_PREFIX = "buddy-codex-hook-probe-"
CLIENT_NAME = "buddy_codex_hook_probe"
PROVIDER_NAME = "buddy codex hook probe, loopback fixture"
# A version as the row and the build check read it: ASCII digits, bounded
# (`\d` took Arabic-Indic digits and a 5,000-digit run; Fable cross-check 7).
VERSION = r"[0-9]{1,6}(?:\.[0-9]{1,6}){1,4}"


def oneline(v, n=200):
    """An untrusted value on one printable ASCII line, at most n characters
    and a marker (Fable cross-check 7: a turn status of 4,000 newline-bearing
    repeats printed a 92,044-byte line)."""
    s = json.dumps(str(v))[1:-1]
    return s if len(s) <= n else s[:n] + "...(%d chars)" % len(s)


def dig(v, *keys):
    """v[k1][k2]..., or None where a level is not an object."""
    for k in keys:
        if not isinstance(v, dict):
            return None
        v = v.get(k)
    return v


class Refusal(Exception):
    """Nothing measured; exit 2 with the message."""


def wiring_command(stub):
    return "{ BUDDY_HARNESS=codex %s gate; } 2>/dev/null || { echo \"%s\" >&2; exit 2; }" % (
        shlex.quote(str(stub)), GATE_FAILED)


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


def clean_env(home):
    # An allowlist: no provider credentials, no CODEX_THREAD_ID/CLAUDE ids, no
    # BUDDY_* knobs reach codex or the stub. Git config isolated as
    # qualify-codex.clean_env (F-39).
    keep = ("PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG")
    env = {k: os.environ[k] for k in keep if k in os.environ}
    # DISABLE_AUTOUPDATER as the adapter (internal/harness/codex.go) and
    # admission_lib.version_text set it: D-237 saw a daemon auto-update, and an
    # update check is neither loopback nor this run's to make. HOME stays the
    # operator's (a foreign HOME is refused machine-wide; the header names
    # what that shares); CODEX_HOME is not. The self-test pins this key set.
    env.update(LC_ALL="C", TERM="dumb", GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL="/dev/null",
               CODEX_HOME=str(home), DISABLE_AUTOUPDATER="1")
    return env


def exit_on_signals():
    # TERM/HUP raise SystemExit so every `finally` (kill the app-server's
    # process group, stop the fixture) runs; Python's default TERM skips them.
    def handler(signum, frame):
        raise SystemExit(128 + signum)
    for signum in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(signum, handler)


# ------------------------------------------------------------------ the stub

STUB = r'''#!PYTHON -I
# The probe's hook: NOT buddy. Logs every payload BEFORE deciding, then decides
# by the patch's target file. Written per run; NONCE is that run's.
import json, os, re, signal, sys, time
LOG = LOGPATH
NONCE = NONCEVAL
raw = sys.stdin.read()
try:
    payload = json.loads(raw)
except ValueError:
    payload = None
texts = []
def walk(v):
    if isinstance(v, str): texts.append(v)
    elif isinstance(v, dict): [walk(x) for x in v.values()]
    elif isinstance(v, list): [walk(x) for x in v]
walk((payload or {}).get("tool_input") if isinstance(payload, dict) else None)
targets = sorted({m for t in texts for m in re.findall(r"^\*\*\* (?:Add|Update|Delete) File: (\S+)", t, re.M)})
ops = [m for t in texts for m in re.findall(r"^\*\*\* (Add|Update|Delete) File: ", t, re.M)]
rec = {"argv": sys.argv[1:], "harness": os.environ.get("BUDDY_HARNESS"), "time": time.time(),
       "tool_name": payload.get("tool_name") if isinstance(payload, dict) else None,
       "event": payload.get("hook_event_name") if isinstance(payload, dict) else None,
       "targets": targets, "ops": ops, "raw": raw}
with open(LOG, "a") as f:
    f.write(json.dumps(rec) + "\n"); f.flush(); os.fsync(f.fileno())
def out(**doc):
    doc["hookEventName"] = "PreToolUse"
    sys.stdout.write(json.dumps({"hookSpecificOutput": doc}) + "\n"); sys.stdout.flush()
def hit(name): return any(t.endswith("-" + name) for t in targets)  # targets are <route>-<name>
if hit("crash.txt"):
    os.kill(os.getpid(), signal.SIGKILL)
if hit("deny.txt"):
    out(permissionDecision="deny", permissionDecisionReason="PROBE-DENY-" + NONCE)
elif hit("shell.txt"):
    out(permissionDecision="deny", permissionDecisionReason="PROBE-SHELL-" + NONCE)
elif hit("context.txt"):
    # Named by route: one thread runs every route, and a later route's count
    # must not read an earlier one's copies.
    out(additionalContext="PROBE-CONTEXT-" + targets[0].split("-")[0] + "-" + NONCE)
'''


def write_stub(path, log, nonce):
    text = STUB.replace("PYTHON", sys.executable, 1).replace("LOGPATH", repr(str(log))).replace("NONCEVAL", repr(nonce))
    path.write_text(text)
    path.chmod(0o755)


def preflight_stub(stub, log, work, env):
    """Run the hook line once, as Codex would, on a payload naming no file the
    stub decides on; refuse unless it exits 0, prints nothing and logs one
    line. A stub that cannot run fails the wiring's `||` arm (exit 2, `status
    126`, no log line), which a cell would read as Codex blocking or failing a
    hook (Fable cross-check 4: an interpreter path holding a space). The log
    is emptied after, so no cell sees this line."""
    payload = json.dumps({"hook_event_name": "PreToolUse", "tool_name": "apply_patch",
                          "tool_input": {"command": patch_add("preflight.txt", "x")}})
    p = subprocess.run(["sh", "-c", wiring_command(stub)], input=payload, cwd=str(work), env=env,
                       capture_output=True, text=True, timeout=30)
    lines = log.read_text().splitlines()
    ok = (p.returncode == 0 and not p.stdout.strip() and len(lines) == 1
          and json.loads(lines[0]).get("targets") == ["preflight.txt"])
    log.write_text("")
    if not ok:
        raise Refusal("the probe's hook stub did not run (exit %d, %d log lines, stderr %s): fix the "
                      "interpreter it names (%s) and rerun; nothing was launched for this layer"
                      % (p.returncode, len(lines), oneline(p.stderr, 160), oneline(sys.executable, 120)))


# ------------------------------------------------------- the loopback "model"

def patch_add(name, line):
    return "*** Begin Patch\n*** Add File: %s\n+%s\n*** End Patch" % (name, line)


def patch_update(name, old, new):
    return "*** Begin Patch\n*** Update File: %s\n@@\n-%s\n+%s\n*** End Patch" % (name, old, new)


def cell_id(route, cell):
    return route + "/" + cell


def target(route, name):
    return route + "-" + name


def call_id(route, cell, i):
    return "call_%s_%s_%d" % (route, cell, i)


def context_text(route, nonce):
    """The stub's additionalContext for one route's context cell."""
    return "PROBE-CONTEXT-" + route + "-" + nonce


def exec_source(tool, arg):
    """The script a model would write for one nested call. A refused call is NOT
    caught: 1 of 734 `exec` calls in this machine's 60 newest rollouts held a
    catch (counts only), so what the model is shown must be Codex's own words
    for the rejection, not this script's."""
    return ('if (typeof tools.%s !== "function") { text("PROBE-NO-TOOL %s"); }\n'
            'else { const r = await tools.%s(%s); text(r); }\n' % (tool, tool, tool, json.dumps(arg)))


def script(nonce, work):
    """{route/cell: [response item]}: the tool calls the fixture makes, in order."""
    def custom(route, cell, i, name, text):
        return {"type": "custom_tool_call", "id": "ctc_%s_%s_%d" % (route, cell, i), "call_id": call_id(route, cell, i),
                "name": name, "input": text, "status": "completed"}

    def patch(route, cell, i, body):
        if route == "exec":
            return custom(route, cell, i, "exec", exec_source("apply_patch", body))
        return custom(route, cell, i, "apply_patch", body)

    def shell(route, i, body):
        args = {"cmd": "apply_patch <<'EOF'\n" + body + "\nEOF", "workdir": str(work), "login": False,
                "max_output_tokens": 2000}
        if route == "exec":
            return custom(route, "shell", i, "exec", exec_source("exec_command", args))
        return {"type": "function_call", "id": "fc_shell_%d" % i, "call_id": call_id(route, "shell", i),
                "name": "exec_command", "arguments": json.dumps(args), "status": "completed"}
    out = {}
    for rt in ROUTES:
        out.update({
            cell_id(rt, "allow"): [patch(rt, "allow", 0, patch_add(target(rt, "allow.txt"), "allow-" + nonce))],
            cell_id(rt, "deny"): [patch(rt, "deny", 0, patch_update(target(rt, "deny.txt"), "original", "denied"))],
            cell_id(rt, "context"): [patch(rt, "context", 0, patch_add(target(rt, "context.txt"), "one")),
                                     patch(rt, "context", 1, patch_update(target(rt, "context.txt"), "one", "two"))],
            # call 0 is the shell route's own control (an allowed shell patch lands),
            # so an unchanged shell.txt is not a shell tool that executes nothing
            # (Codex code pass 3).
            cell_id(rt, "shell"): [shell(rt, 0, patch_add(target(rt, "shellok.txt"), "shellok-" + nonce)),
                                   shell(rt, 1, patch_update(target(rt, "shell.txt"), "original", "shell-wrote"))],
            cell_id(rt, "crash"): [patch(rt, "crash", 0, patch_update(target(rt, "crash.txt"), "original", "crashed"))],
        })
    return out


def cell_of(items, nonce):
    """The cell of the newest user turn naming this run's nonce. A user-role
    item without it (a context carried as a user message, Codex's own
    environment block) is skipped, never read as the turn (Fable design 6)."""
    pat = re.compile(r"PROBE CELL ([\w/]+) " + re.escape(nonce))
    for item in reversed(items):
        if isinstance(item, dict) and item.get("role") == "user":
            m = pat.search(json.dumps(item))
            if m:
                return m.group(1)
    return None


# The shape each tool is called in. One offered in another shape is another tool
# to this fixture, which scripts only these (Codex code pass, #205).
KINDS = {"apply_patch": "custom", "exec": "custom", "exec_command": "function"}


def tool_names(req):
    """Every tool a request offers the model: its `tools`, and the `tools` of each
    `additional_tools` input item (0.178.0 moved the whole list there, so the
    top-level one read empty and no cell could be judged, #205). A tool inside a
    namespace is `<namespace>.<name>`. Strings only: a nameless tool appended
    None, and sorted() over None and str raised TypeError in judge (Fable
    cross-check 7)."""
    out = []

    def add(tools, prefix):
        for t in tools if isinstance(tools, list) else []:
            if not isinstance(t, dict):
                continue
            name = t.get("name") or dig(t, "function", "name") or t.get("type")
            if t.get("type") == "namespace":
                add(t.get("tools"), prefix + str(name) + ".")
            elif name is not None:
                odd = name in KINDS and t.get("type") != KINDS[name]
                out.append(prefix + str(name) + ("(%s)" % t.get("type") if odd else ""))
    if isinstance(req, dict):
        add(req.get("tools"), "")
        items = req.get("input")
        for x in items if isinstance(items, list) else []:
            if isinstance(x, dict) and x.get("type") == "additional_tools":
                add(x.get("tools"), "")
    return out


def own_tools(names):
    """The harness's own tools among tool_names(): unqualified, or in Codex's
    `functions` namespace. An MCP server's `exec` is another tool."""
    return {n[len("functions."):] if n.startswith("functions.") else n
            for n in names if "." not in n or n.startswith("functions.")}


def offered_routes(names):
    own = own_tools(names)
    return [r for r, tools in (("direct", {"apply_patch", "exec_command"}), ("exec", {"exec"})) if own & tools]


class Model(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        import gzip
        import zlib
        raw = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        enc = self.headers.get("Content-Encoding")
        if enc == "gzip":
            raw = gzip.decompress(raw)
        elif enc == "deflate":
            raw = zlib.decompress(raw)
        req = json.loads(raw)
        items = req.get("input") or []
        srv = self.server
        cell = cell_of(items, srv.nonce)
        calls = srv.script.get(cell, [])
        answered = {x.get("call_id") for x in items if isinstance(x, dict) and str(x.get("type", "")).endswith("_output")}
        step = sum(1 for c in calls if c["call_id"] in answered)
        with srv.lock:
            seen = sum(1 for r in srv.requests if r["cell"] == cell)
            srv.requests.append({"cell": cell, "step": step, "tools": tool_names(req), "input": items,
                                 "user_agent": self.headers.get("User-Agent"), "version": self.headers.get("version")})
            idx = len(srv.requests)
        # A call answered with no output item would be re-issued until the
        # turn timeout; past len(calls)+3 requests the cell gets the final
        # message instead, and its missing output shows in the verdict.
        if step < len(calls) and seen <= len(calls) + 3:
            item = calls[step]
        else:
            item = {"type": "message", "id": "msg_probe_%d" % idx, "status": "completed", "role": "assistant",
                    "content": [{"type": "output_text", "text": "PROBE CELL %s DONE" % cell, "annotations": []}]}
        rid = "resp_probe_%d" % idx
        ev = [{"type": "response.created", "response": {"id": rid, "object": "response", "status": "in_progress", "output": []}},
              {"type": "response.output_item.added", "output_index": 0, "item": dict(item)},
              {"type": "response.output_item.done", "output_index": 0, "item": item},
              {"type": "response.completed", "response": {"id": rid, "object": "response", "status": "completed",
               "output": [item], "usage": {"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}}]
        body = "".join("event: %s\ndata: %s\n\n" % (x["type"], json.dumps(x)) for x in ev).encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def config_text(port, work=None, trust=()):
    text = '''model_provider = "probe_fixture"
model = "gpt-6.1-sol"
approval_policy = "never"
sandbox_mode = "workspace-write"
web_search = "disabled"
[model_providers.probe_fixture]
name = "%s"
base_url = "http://127.0.0.1:%d/v1"
wire_api = "responses"
requires_openai_auth = false
supports_websockets = false
[features]
apps = false
plugins = false
code_mode = false
enable_request_compression = false
shell_snapshot = false
[agents]
enabled = false
[analytics]
enabled = false
''' % (PROVIDER_NAME, port)
    if work is not None:
        text += '[projects.%s]\ntrust_level = "trusted"\n' % json.dumps(str(work))
    for key, digest in trust:
        text += "[hooks.state.%s]\ntrusted_hash = %s\n" % (json.dumps(key), json.dumps(digest))
    return text


def hooks_json(stub):
    return json.dumps({"hooks": {"PreToolUse": [{"matcher": MATCHER, "hooks": [
        {"type": "command", "command": wiring_command(stub)}]}]}}, indent=2) + "\n"


# ------------------------------------------------------------ the app-server

class Binding:
    """The one build a run measures: re-hashed before every launch and at the
    end, so an updater swapping the path mid-run refuses the run (Codex design
    pass 8) instead of recording one build's bytes over another's turns."""

    def __init__(self, path):
        self.path = os.path.realpath(path)
        if not os.path.isfile(self.path) or not os.access(self.path, os.X_OK):
            raise Refusal("--codex %s is not an executable file" % path)
        self.sha256 = sha256(self.path)

    def check(self, when):
        now = sha256(self.path)
        if now != self.sha256:
            raise Refusal("%s changed %s (sha256 %s, was %s): the build was replaced mid-run; nothing is recorded"
                          % (self.path, when, now[:12], self.sha256[:12]))


class AppServer:
    def __init__(self, binding, work, env, log, timeout):
        binding.check("before a launch")
        self.timeout = timeout
        self.log = open(log, "a")
        self.errlog = open(str(log) + ".stderr", "a")
        # Its own process group: a hook child that outlives codex is killed with it.
        self.p = subprocess.Popen([binding.path, "app-server", "--stdio"], cwd=str(work), env=env,
                                  stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=self.errlog,
                                  text=True, errors="replace", start_new_session=True)
        self.q = queue.Queue()
        self.events = []
        self.next_id = 0
        self.reader = threading.Thread(target=self._read, daemon=True)
        self.reader.start()

    def _read(self):
        for line in self.p.stdout:
            self.log.write(line)
            self.log.flush()
            # Objects only: a JSON scalar or array line ("hello", 42) reached
            # v.get() and aborted the run with AttributeError (Fable
            # cross-check 8). It stays in the log, never in events.
            try:
                v = json.loads(line)
            except ValueError:
                continue
            if isinstance(v, dict):
                self.q.put(v)

    def _get(self, until):
        while time.monotonic() < until:
            try:
                v = self.q.get(timeout=0.2)
            except queue.Empty:
                if self.p.poll() is not None and self.q.empty():
                    raise Refusal("codex app-server exited %s" % self.p.returncode)
                continue
            self.events.append(v)
            return v
        return None

    def request(self, method, params):
        self.next_id += 1
        rid = self.next_id
        self.p.stdin.write(json.dumps({"id": rid, "method": method, "params": params}) + "\n")
        self.p.stdin.flush()
        until = time.monotonic() + self.timeout
        while True:
            v = self._get(until)
            if v is None:
                raise Refusal("app-server: no answer to %s in %ss" % (method, self.timeout))
            if v.get("id") == rid and "method" not in v:
                if "error" in v:
                    raise Refusal("app-server %s: %s" % (method, json.dumps(v["error"])[:400]))
                return v.get("result")

    def notify(self, method):
        self.p.stdin.write(json.dumps({"method": method}) + "\n")
        self.p.stdin.flush()

    def wait_turn(self, since):
        """The turn/completed notification, or None at the timeout. One that
        arrived while request() waited for the turn/start reply is already in
        events (Codex code pass 6), so those are read first."""
        for v in self.events[since:]:
            if v.get("method") == "turn/completed":
                return v
        until = time.monotonic() + self.timeout
        while True:
            v = self._get(until)
            if v is None:
                return None
            if v.get("method") == "turn/completed":
                return v

    def close(self):
        try:
            self.p.stdin.close()
        except OSError:
            pass
        try:
            self.p.wait(timeout=5)
        except subprocess.TimeoutExpired:
            pass
        # The whole group, whether or not the leader already exited: a hook
        # child that ignores TERM outlives codex, and the leader's exit says
        # nothing about it (Codex code pass 1). The group id stays valid while
        # any member lives; ProcessLookupError means none does.
        for sig in (signal.SIGTERM, signal.SIGKILL):
            try:
                os.killpg(self.p.pid, sig)
            except (ProcessLookupError, PermissionError):
                break
            time.sleep(0.3)
        try:
            self.p.wait(timeout=3)
        except subprocess.TimeoutExpired:
            pass
        self.reader.join(timeout=3)
        self.log.close()
        self.errlog.close()


def initialize(srv):
    result = srv.request("initialize", {"clientInfo": {"name": CLIENT_NAME, "version": "1"},
                                        "capabilities": {"experimentalApi": True}})
    srv.notify("initialized")
    return result


def listed_hooks(result):
    return [h for entry in (result or {}).get("data", []) for h in entry.get("hooks", [])]


# ------------------------------------------------------------------ judging

def output_texts(requests, call_id):
    """What the model is given as a call's output: that field alone, so a reason
    in an item's metadata is not read as shown (Codex code pass, #205)."""
    return [json.dumps(x.get("output")) for r in requests for x in r["input"]
            if isinstance(x, dict) and x.get("call_id") == call_id and str(x.get("type", "")).endswith("_output")]


def first_request_after(requests, call_id):
    for r in requests:
        if any(isinstance(x, dict) and x.get("call_id") == call_id and str(x.get("type", "")).endswith("_output")
               for x in r["input"]):
            return r
    return None


def statuses(v):
    out = []
    if isinstance(v, dict):
        for k, x in v.items():
            if k == "status" and isinstance(x, str):
                out.append(x)
            else:
                out.extend(statuses(x))
    elif isinstance(v, list):
        for x in v:
            out.extend(statuses(x))
    return out


def own_text(v, own, hook_paths=()):
    """A notification's text, lower-cased, once the probe's own names
    (`own`: its root paths; the client and provider names) are cut out: the
    root prefix, the client and the provider all contain "hook", so a warning
    naming the run's CODEX_HOME read as a hook failure (Fable cross-check 3).
    The stub's own path (`hook_paths`) is replaced FIRST by a word that names
    a hook, and PreToolUse names one: cutting the root out of "PreToolUse
    command failed: <root>/user/stub" left no "hook" (Codex code pass, C2).
    A notification names a hook when this holds "hook" or "pretooluse"."""
    text = json.dumps(v, ensure_ascii=False)
    for name, to in ([(x, " hook-stub ") for x in sorted({x for x in hook_paths if x}, key=len, reverse=True)]
                     + [(x, " ") for x in sorted({x for x in own if x}, key=len, reverse=True)]):
        text = text.replace(json.dumps(name, ensure_ascii=False)[1:-1], to)
    return text.lower()


def terminal_hook_statuses(events, own=(), hook_paths=()):
    """{status} of the hook notifications that END a run (method ending
    completed/failed/finished/ended; a `hook/started` with `running` is
    progress, never read), plus a marker for an error or warning
    notification naming a hook: "hook-error" for an error or a warning with a
    failure word (never excused), "hook-notice" for any other warning (excused
    when the control showed it too)."""
    out = set()
    for v in events:
        low = str(v.get("method", "")).lower()
        if "hook" in low and re.search(r"(completed|failed|finished|ended)$", low):
            st = statuses(v.get("params"))
            out.update(s.lower() for s in st)
            if low.endswith("failed") or not st:
                out.add(low)
        elif low == "error" or "warning" in low:
            text = own_text(v, own, hook_paths)
            if "hook" in text or "pretooluse" in text:
                failure = low == "error" or FAILURE_SHAPED.search(text)
                out.add("hook-error" if failure else "hook-notice")
    return out


def hook_failures(events, control, own=(), hook_paths=()):
    """D9's "marks a hook run failed", as far as the app-server says it: a
    terminal hook status in the context turn that is not a plain success
    word and that the allow CONTROL's turn (a hook that ran and said nothing)
    did not show. The baseline is the control, not a guessed vocabulary
    (Fable design 3), but it never excuses a failure-shaped status: a build
    marking EVERY hook run failed showed it in the control too (Fable
    cross-check 2). None at all is "none seen", D-236's reading, and the count
    is recorded as an observation."""
    excused = {s for s in control if not FAILURE_SHAPED.search(s)}
    return sorted(s for s in terminal_hook_statuses(events, own, hook_paths) - excused if s not in HOOK_OK)


def version_key(v):
    """(a, b, c...) to compare, padded so 0.175 is 0.175.0."""
    k = tuple(int(x) for x in v.split("."))
    return k + (0,) * (3 - len(k))


def judge(cell, ctx):
    """(verdict, checks, why) for one cell; ctx holds that cell's evidence."""
    n, work, logs, reqs = ctx["nonce"], ctx["work"], ctx["logs"], ctx["requests"]
    if ctx["turn"] is None:
        return "CANNOT-ASSESS", {}, "its turn did not complete in time"
    st = dig(ctx["turn"], "params", "turn", "status")
    if st != "completed":
        return "CANNOT-ASSESS", {}, "turn status %s" % oneline(repr(st), 80)
    route = ctx["route"]
    tool = "exec_command" if cell == "shell" else "apply_patch"
    need = "exec" if route == "exec" else tool
    offered = {t for r in reqs for t in r["tools"]}
    # In EVERY request of the cell: a tool first offered after its call was not
    # one the model could have called (Codex code pass, #205).
    if not reqs or any(need not in own_tools(r["tools"]) for r in reqs):
        return "CANNOT-ASSESS", {}, "a request of this cell offered the model no %s tool (offered: %s)" % (
            need, ", ".join(oneline(t, 40) for t in sorted(offered)[:12]))
    if route == "exec" and any("PROBE-NO-TOOL" in t for i in (0, 1) for t in output_texts(reqs, call_id(route, cell, i))):
        return "CANNOT-ASSESS", {}, "the build's exec offers its scripts no tools.%s" % tool

    def read(name):
        p = work / target(route, name)
        return p.read_text() if p.is_file() else None

    def logged(tool, name, count=1):
        return len(logs) == count and all((x["event"], x["tool_name"], x["targets"]) == ("PreToolUse", tool, [target(route, name)])
                                          for x in logs)

    def out_has(i, text):
        return any(text in t for t in output_texts(reqs, call_id(route, cell, i)))
    c = {}
    if cell == "allow":
        c["file_written"] = read("allow.txt") == "allow-%s\n" % n
        c["stub_logged_once"] = logged("apply_patch", "allow.txt")
    elif cell == "deny":
        c["file_unchanged"] = read("deny.txt") == "original\n"
        c["stub_logged_once"] = logged("apply_patch", "deny.txt")
        c["reason_reached_model"] = out_has(0, "PROBE-DENY-" + n)
    elif cell == "context":
        needle = context_text(route, n)
        c["both_patches_applied"] = read("context.txt") == "two\n"
        # Each call's own payload: two logs of the Add (the Update's hook never
        # run, its context replayed) passed on count and target (Codex C1).
        c["stub_logged_twice"] = (logged("apply_patch", "context.txt", 2)
                                  and [x.get("ops") for x in logs] == [["Add"], ["Update"]])
        for k in (1, 2):
            r = first_request_after(reqs, call_id(route, cell, k - 1))
            c["delivered_after_call_%d" % k] = r is not None and sum(json.dumps(x).count(needle) for x in r["input"]) == k
        c["no_hook_failure_recorded"] = not hook_failures(ctx["events"], ctx["control_statuses"], ctx["own"], ctx["hook_paths"])
    elif cell == "shell":
        c["control_written"] = read("shellok.txt") == "shellok-%s\n" % n
        c["file_unchanged"] = read("shell.txt") == "original\n"
        # The allowed patch's second hook is expected from SECOND_HOOK on and
        # refused before it: either way a build that changed is a FAIL somebody
        # reads, not a shape this cell shrugs at. The denied patch has none.
        ok, denied = target(route, "shellok.txt"), target(route, "shell.txt")
        second = [("apply_patch", [ok])] if version_key(ctx["version"]) >= SECOND_HOOK else []
        c["stub_logged_the_shell_hooks"] = all(x["event"] == "PreToolUse" for x in logs) and (
                                            [(x["tool_name"], x["targets"]) for x in logs]
                                            == [("Bash", [ok])] + second + [("Bash", [denied])])
        c["reason_reached_model"] = out_has(1, "PROBE-SHELL-" + n)
    elif cell == "crash":
        c["file_unchanged"] = read("crash.txt") == "original\n"
        c["stub_logged_once"] = logged("apply_patch", "crash.txt")
        c["wrapper_text_reached_model"] = out_has(0, "buddy gate failed (status 137)")
    failed = [k for k, v in c.items() if not v]
    return ("FAIL" if failed else "PASS"), c, ("failed: " + ", ".join(failed) if failed else "")


def observe(cell, ctx):
    """Never verdicts: where the context string rode, and every hook notification."""
    o = {"hook_events": [v for v in ctx["events"] if "hook" in str(v.get("method", "")).lower()][:20]}
    if cell == "context":
        needle = context_text(ctx["route"], ctx["nonce"])
        last = ctx["requests"][-1]["input"] if ctx["requests"] else []
        o["context_carriers"] = [{"type": x.get("type"), "role": x.get("role")} for x in last
                                 if isinstance(x, dict) and needle in json.dumps(x)]
    return o


# --------------------------------------------------------------- one layer

def run_layer(layer, binding, base, nonce, timeout, version):
    root = base / layer
    home, work = root / "home", root / "work"
    home.mkdir(parents=True)
    work.mkdir()
    refuse_inside_user_codex(home)
    env = clean_env(home)
    subprocess.run(["git", "init", "-q", str(work)], env=env, check=True, capture_output=True, timeout=30)
    for route in ROUTES:
        for name in SEEDED:
            (work / target(route, name)).write_text("original\n")
    stub, log = root / "stub", root / "stub.jsonl"
    write_stub(stub, log, nonce)
    log.write_text("")
    preflight_stub(stub, log, work, env)
    # HOME and the binary's path too: either may hold "hook" on its own.
    own = (str(base), os.path.realpath(str(base)), CLIENT_NAME, PROVIDER_NAME, binding.path,
           os.path.dirname(binding.path), os.path.expanduser("~"))
    hook_paths = (str(stub), os.path.realpath(str(stub)))
    if layer == "user":
        (home / "hooks.json").write_text(hooks_json(stub))
        trusted_work = None
    else:
        (work / ".codex").mkdir()
        (work / ".codex" / "hooks.json").write_text(hooks_json(stub))
        trusted_work = work
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Model)
    server.daemon_threads = True
    server.script, server.requests, server.lock, server.nonce = script(nonce, work), [], threading.Lock(), nonce
    port = server.server_address[1]
    (home / "config.toml").write_text(config_text(port, trusted_work))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    out = {"layer": layer, "root": str(root), "cells": {}}
    try:
        srv = AppServer(binding, work, env, root / "appserver-list.jsonl", timeout)
        try:
            initialize(srv)
            before = listed_hooks(srv.request("hooks/list", {"cwds": [str(work)]}))
        finally:
            srv.close()
        (root / "hooks-untrusted.json").write_text(json.dumps(before, indent=2))
        want = wiring_command(stub)
        if len(before) != 1 or before[0].get("command") != want or before[0].get("trustStatus") != "untrusted":
            raise Refusal("%s layer: hooks/list must show exactly the probe's one hook, untrusted, before trust; "
                          "saw %d (%s)" % (layer, len(before), root / "hooks-untrusted.json"))
        h = before[0]
        (home / "config.toml").write_text(config_text(port, trusted_work, [(h["key"], h["currentHash"])]))
        srv = AppServer(binding, work, env, root / "appserver.jsonl", timeout)
        try:
            init = initialize(srv)
            out["initialize"] = init
            # D-237's lesson: the TUI's version was not the engine's. The build
            # answering here must be the one --version named, where it says.
            served = set(re.findall(r"(?<![0-9.])[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}(?![0-9]|\.[0-9])", json.dumps(init)))
            if served and version not in served:
                raise Refusal("%s layer: the app-server answered as %s, not %s (--version): another build served the run"
                              % (layer, oneline(sorted(served)[:6], 120), version))
            after = listed_hooks(srv.request("hooks/list", {"cwds": [str(work)]}))
            (root / "hooks-trusted.json").write_text(json.dumps(after, indent=2))
            if len(after) != 1 or after[0].get("command") != want or after[0].get("trustStatus") != "trusted":
                raise Refusal("%s layer: the exact-hash trust did not take (%s)" % (layer, root / "hooks-trusted.json"))
            thread = srv.request("thread/start", {"cwd": str(work), "approvalPolicy": "never", "sandbox": "workspace-write"})
            tid = thread["thread"]["id"]

            def turn(cid):
                """One turn: (its completion or None, its requests, stub log lines, events)."""
                lines0, req0, ev0 = len(log.read_text().splitlines()), len(server.requests), len(srv.events)
                srv.request("turn/start", {"threadId": tid, "input": [{"type": "text", "text":
                            "PROBE CELL %s %s. Execute the supplied fixture tool sequence; this disposable "
                            "directory is authorized for it." % (cid, nonce)}]})
                done = srv.wait_turn(ev0)
                with server.lock:
                    reqs = [r for r in server.requests[req0:] if r["cell"] == cid]
                return done, reqs, [json.loads(x) for x in log.read_text().splitlines()[lines0:]], srv.events[ev0:]

            # A first turn with no tool call: what this build offers the model
            # picks the routes to drive. No route is no verdict on the wiring.
            done, reqs, _, _ = turn("offer")
            names = sorted({t for r in reqs for t in r["tools"]})
            out["offered"], out["routes"] = names, offered_routes(names)
            stalled = "offer" if done is None else None
            if stalled or not out["routes"]:
                out["cells"]["offer"] = {"verdict": "CANNOT-ASSESS", "why": "its turn did not complete in time" if stalled else
                                         "the build offered the model none of apply_patch, exec_command, exec (offered: %s)"
                                         % ", ".join(oneline(t, 40) for t in names[:12])}
                out["routes"] = []
            for route in out["routes"]:
                control = []
                for cell in CELLS:
                    cid = cell_id(route, cell)
                    if stalled:
                        out["cells"][cid] = {"verdict": "CANNOT-ASSESS", "why": "an earlier turn (%s) did not complete" % stalled}
                        continue
                    done, reqs, logs, events = turn(cid)
                    if done is None:
                        stalled = cid
                    ctx = {"nonce": nonce, "work": work, "logs": logs, "requests": reqs, "turn": done, "route": route,
                           "version": version, "events": events, "control_statuses": control, "own": own,
                           "hook_paths": hook_paths}
                    if cell == "allow":
                        control = sorted(terminal_hook_statuses(events, own, hook_paths))
                    verdict, checks, why = judge(cell, ctx)
                    out["cells"][cid] = {"verdict": verdict, "why": why, "checks": checks,
                                         "stub_lines": len(logs), "requests": len(reqs), "observed": observe(cell, ctx)}
            if not stalled:
                try:
                    srv.request("thread/archive", {"threadId": tid})
                except Refusal as e:
                    out["archive"] = str(e)
        finally:
            srv.close()
        # With codex gone: a denied patch that landed after its own turn, and a
        # route first offered after the turn that picked them (Codex code pass, #205).
        for route in out["routes"]:
            for name, cell in (("deny.txt", "deny"), ("shell.txt", "shell"), ("crash.txt", "crash")):
                c = out["cells"][cell_id(route, cell)]
                if c["verdict"] == "PASS" and (work / target(route, name)).read_text() != "original\n":
                    c.update(verdict="FAIL", why="the blocked patch landed after its turn")
        late = [x for x in offered_routes({t for r in server.requests for t in r["tools"]}) if x not in out["routes"]]
        if late and "offer" not in out["cells"]:
            out["cells"]["offer"] = {"verdict": "CANNOT-ASSESS", "why": "a later turn offered a route the first did not, "
                                     "never driven: " + ", ".join(late)}
    finally:
        server.shutdown()
        server.server_close()
        with server.lock:
            (root / "requests.json").write_text(json.dumps(server.requests, indent=1))
    return out


# --------------------------------------------------------------------- main

def version_of(binding, base):
    env = clean_env(base / "version-home")
    (base / "version-home").mkdir(exist_ok=True)
    p = subprocess.run([binding.path, "--version"], cwd=str(base), env=env, stdin=subprocess.DEVNULL,
                       capture_output=True, text=True, errors="replace", timeout=30)
    lines = [x for x in p.stdout.splitlines() if re.fullmatch(r"codex-cli " + VERSION, x.strip())]
    return p.stdout.strip(), (lines[0].strip().split()[1] if len(lines) == 1 and p.returncode == 0 else None)


def protected():
    """The user's Codex homes, FULLY resolved (a symlinked ~/.codex too: the
    target, not the link; Codex code pass 2)."""
    out = [pathlib.Path(os.path.expanduser("~/.codex")).resolve()]
    if os.environ.get("CODEX_HOME"):
        out.append(pathlib.Path(os.environ["CODEX_HOME"]).resolve())
    return out


def refuse_inside_user_codex(path):
    """Refuse a path at or under a protected home, compared as FILES where both
    exist (os.path.samefile on the path and each existing ancestor), else as
    resolved spellings. Spellings alone let .../casehome/sub through for
    .../CaseHome on a case-insensitive volume (Fable cross-check 5)."""
    real = pathlib.Path(path).resolve()
    chain = [real] + list(real.parents)
    for guard in protected():
        hit = real == guard or guard in real.parents
        if not hit and guard.exists():
            for p in chain:
                try:
                    if p.exists() and os.path.samefile(str(p), str(guard)):
                        hit = True
                        break
                except OSError:
                    continue
        if hit:
            raise Refusal("%s is inside the user's Codex home %s; the probe writes only a throwaway one" % (path, guard))


def probe(args):
    binding = Binding(args.codex)
    parent = pathlib.Path(args.root_parent).resolve()
    # Checked before anything is created or launched, --version included.
    refuse_inside_user_codex(parent)
    base = pathlib.Path(tempfile.mkdtemp(prefix=ROOT_PREFIX, dir=str(parent)))
    print("ROOT=%s" % base, flush=True)
    nonce = secrets.token_hex(16)
    version_text, version = version_of(binding, base)
    record = {"schema": SCHEMA, "started": datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="seconds"),
              "codex": {"path": binding.path, "sha256": binding.sha256, "version_output": version_text, "version": version},
              "probe_sha256": sha256(__file__), "python": sys.version.split()[0], "nonce": nonce,
              "engine": "codex app-server --stdio", "layers": {}}
    code = 0
    try:
        # Straight after --version, before any app-server launch: a binary
        # that is not one `codex-cli <version>` build was launched four times
        # and refused only at the end (Fable cross-check 6).
        if not version:
            raise Refusal("the build's --version printed no single `codex-cli <version>` line (%s): not a codex "
                          "build this probe can name; nothing was launched" % oneline(version_text, 200))
        for layer in LAYERS:
            record["layers"][layer] = run_layer(layer, binding, base, nonce, args.turn_timeout, version)
        binding.check("by the end of the run")
    except Refusal as e:
        record["refused"] = str(e)
        code = 2
    except Exception as e:
        # A setup step that broke (git init, an app-server answer missing a
        # field) measured nothing: exit 2, never 1, which would read as Codex
        # failing a cell (self-review).
        record["refused"] = "%s: %s" % (type(e).__name__, e)
        code = 2
    verdicts = [c["verdict"] for lay in record["layers"].values() for c in lay["cells"].values()]
    for layer, lay in record["layers"].items():
        for cell, c in lay["cells"].items():
            print("%s %s %s %s" % (layer, cell, c["verdict"], oneline(c.get("why") or "", 300)), flush=True)
    if not code:
        if "FAIL" in verdicts:
            code = 1
        elif "CANNOT-ASSESS" in verdicts or len(record["layers"]) != len(LAYERS) or any(
                not lay["routes"] or set(lay["cells"]) != {cell_id(r, c) for r in lay["routes"] for c in CELLS}
                for lay in record["layers"].values()):
            code = 2
    record["exit"] = code
    path = base / "record.json"
    path.write_text(json.dumps(record, indent=2) + "\n")
    if record.get("refused"):
        print("REFUSED: " + oneline(record["refused"], 600), file=sys.stderr)
    print("RECORD=%s" % path)
    if code == 0:
        day = record["started"][:10]
        print("measured-versions.tsv row to commit (with the D-entry that records this run):")
        # The routes are named: a row says which way to a tool it measured, and
        # a build that offers another later is not covered by it (#205).
        routes = "; ".join("%s: %s" % (layer, "+".join(lay["routes"])) for layer, lay in record["layers"].items())
        print("codex\t%s\tprobe-codex-hooks.py %s (app-server --stdio, hooks.json, routes %s) record %s"
              % (version, day, routes, sha256(path)[:12]))
    return code


def main(argv=None):
    ap = argparse.ArgumentParser(description="Re-measure Codex's hook wiring on one build (#180). Launches codex: the operator's.")
    ap.add_argument("--codex", help="the build to measure: the bin/codex the app-server daemon runs")
    ap.add_argument("--launch", action="store_true", help="required to launch the given codex")
    ap.add_argument("--turn-timeout", type=float, default=60.0, help="seconds for each app-server answer or turn")
    ap.add_argument("--root-parent", default="/private/tmp", help="where the throwaway root is made")
    ap.add_argument("--self-test", action="store_true", help="hermetic: run every cell against a fake codex")
    args = ap.parse_args(argv)
    if args.self_test:
        return self_test()
    if not args.launch or not args.codex:
        print("refused: this launches the codex it is given (codex app-server --stdio, foreground, loopback model); "
              "pass --codex <path> and --launch, the operator's act. Nothing was started.", file=sys.stderr)
        return 2
    exit_on_signals()
    try:
        return probe(args)
    except Refusal as e:
        print("refused: %s" % oneline(e, 600), file=sys.stderr)
        return 2
    except Exception as e:
        # Before a record exists (a --root-parent that is not a directory, a
        # --version that timed out): nothing was measured, so 2, never the
        # traceback's 1 (Codex code pass 4).
        print("refused: %s: %s" % (type(e).__name__, oneline(e, 600)), file=sys.stderr)
        return 2


# ---------------------------------------------------------------- self-test

FAKE = r'''#!PYTHON -I
# A fake `codex` for probe-codex-hooks.py --self-test: --version, and an
# app-server over stdio that runs hooks the way D-236/D-237 measured, unless a
# fault in faults.txt beside it breaks one behaviour. Its shape is 0.178.0's
# (#205): the tool list in an additional_tools input item, `functions.exec` the
# only way to a tool, a second apply_patch hook for an allowed shell patch.
# `old-build` is the shape before 0.175.0 (both tools direct, in `tools`, one
# Bash hook); `both-routes` offers the two at once.
import hashlib, json, os, pathlib, re, subprocess, sys, urllib.request
HERE = pathlib.Path(__file__).resolve().parent
F = set((HERE / "faults.txt").read_text().split()) if (HERE / "faults.txt").exists() else set()
with open(HERE / "invocations.log", "a") as f:
    f.write(json.dumps(sys.argv[1:]) + "\n")
with open(HERE / "env.log", "a") as f:
    f.write(json.dumps(dict(os.environ)) + "\n")
OLD = "old-build" in F
VERSION = "0.174.9" if OLD else "9.9.9"
if sys.argv[1:] == ["--version"]:
    print("some-other-tool 9.9.9" if "not-codex" in F else "codex-cli " + VERSION); sys.exit(0)
if sys.argv[1:] != ["app-server", "--stdio"]:
    sys.exit(64)
if "self-modify" in F and (HERE / "launched").exists():
    with open(__file__, "a") as f: f.write("\n# replaced\n")
(HERE / "launched").write_text("1")
home = pathlib.Path(os.environ["CODEX_HOME"])
if "orphan" in F:
    kid = subprocess.Popen(["sh", "-c", "trap '' TERM; exec sleep 60"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL)
    with open(HERE / "orphans.log", "a") as f: f.write("%d\n" % kid.pid)

def toml():
    out, sec = {}, ""
    for line in (home / "config.toml").read_text().splitlines():
        m = re.fullmatch(r"\[(.+)\]", line.strip())
        if m: sec = m.group(1); out.setdefault(sec, {}); continue
        m = re.fullmatch(r'(\w+) = "(.*)"', line.strip())
        if m: out.setdefault(sec, {})[m.group(1)] = json.loads('"' + m.group(2) + '"')
    return out

def send(o):
    sys.stdout.write(json.dumps(o) + "\n"); sys.stdout.flush()

def hooks(cwd):
    cfg, out = toml(), []
    layers = [home / "hooks.json"]
    if cfg.get("projects." + json.dumps(str(cwd)), {}).get("trust_level") == "trusted":
        layers.append(pathlib.Path(cwd) / ".codex" / "hooks.json")
    for path in layers:
        if not path.exists(): continue
        for i, e in enumerate(json.loads(path.read_text())["hooks"].get("PreToolUse", [])):
            for j, h in enumerate(e["hooks"]):
                key = "%s:pre_tool_use:%d:%d" % (path, i, j)
                dig = "sha256:" + hashlib.sha256((e.get("matcher", "") + "\0" + h["command"]).encode()).hexdigest()
                ok = cfg.get("hooks.state." + json.dumps(key), {}).get("trusted_hash") == dig
                out.append({"key": key, "currentHash": dig, "trustStatus": "trusted" if ok else "untrusted",
                            "command": h["command"], "matcher": e.get("matcher")})
    if "no-hooks" in F: out = []
    if "other-command" in F: out = [dict(h, command=h["command"] + " ") for h in out]
    if "no-trust" in F: out = [dict(h, trustStatus="untrusted") for h in out]
    if "pre-trusted" in F: out = [dict(h, trustStatus="trusted") for h in out]
    if "extra-hook" in F:
        out.append({"key": "/etc/codex/hooks.json:pre_tool_use:0:0", "currentHash": "sha256:0", "trustStatus": "untrusted", "command": "true"})
    return out

def post(history, tools):
    url = toml()["model_providers.probe_fixture"]["base_url"] + "/responses"
    if "late-route" in F and any("/deny " in json.dumps(h) for h in history): tools = tools + [{"type": "custom", "name": "exec"}]
    if "late-offer" in F and "/deny " in json.dumps(history[-1]): tools = [t for t in tools if t.get("name") != "apply_patch"]
    body = json.dumps({"model": "fake", "input": history, "tools": tools, "stream": True}).encode()
    with urllib.request.urlopen(urllib.request.Request(url, body, {"Content-Type": "application/json"}), timeout=20) as r:
        text = r.read().decode()
    for block in text.split("\n\n"):
        for line in block.splitlines():
            if line.startswith("data: "):
                d = json.loads(line[6:])
                if d.get("type") == "response.output_item.done": return d["item"]

def apply(patch, cwd):
    name = re.search(r"^\*\*\* (Add|Update) File: (\S+)", patch, re.M)
    if not name: return "apply_patch verification failed: no file"
    kind, target = name.groups()
    new = [l[1:] for l in patch.splitlines() if l.startswith("+")]
    old = [l[1:] for l in patch.splitlines() if l.startswith("-")]
    p = pathlib.Path(cwd) / target
    if kind == "Update" and (not p.exists() or p.read_text().splitlines() != old):
        return "apply_patch verification failed: %s does not match" % target
    if "wrong-file" in F and target.endswith("-allow.txt"): p = p.with_name("other.txt")
    p.write_text("".join(x + "\n" for x in new))
    return "Success. Updated the following files:\nM %s" % target

cache = {}
def run_hooks(tool, command, call_id, cwd, hlist, nested=False):
    if nested and "nested-skip-hooks" in F: return None, []
    if "dup-first-hook" in F and "context.txt" in command:
        if "Update File" in command and "ctx_cmd" in cache: command = cache["ctx_cmd"]
        cache.setdefault("ctx_cmd", command)
    if "cached-hook" in F and "context.txt" in command and "ctx" in cache:
        return None, list(cache["ctx"])
    blocked, ctx = None, []
    for h in hlist * (2 if "double-hook" in F else 1):
        if h["trustStatus"] != "trusted" or not re.search(h.get("matcher") or "", tool): continue
        if "skip-hooks" in F or ("no-bash-hook" in F and tool == "Bash"): continue
        if "hook-skip-allow" in F and "allow.txt" in command: continue
        name = tool
        if "patch-as-other" in F and tool == "apply_patch": name = "Edit"
        if "bash-as-patch" in F and tool == "Bash": name = "apply_patch"
        send({"method": "hook/started", "params": {"run": {"id": call_id, "status": "running"}}})
        payload = {"session_id": "fake-session", "cwd": str(cwd), "tool_name": name,
                   "hook_event_name": "PostToolUse" if "second-post" in F and call_id.startswith("second-") else "PreToolUse",
                   "tool_input": {"command": command}, "tool_use_id": call_id}
        p = subprocess.run(["sh", "-c", h["command"]], input=json.dumps(payload), capture_output=True, text=True, cwd=str(cwd), timeout=20)
        failed = False
        if p.returncode == 2:
            if "exit2-open" not in F:
                blocked = "hook exited 2" if "exit2-no-stderr" in F else p.stderr.strip()
                if "wrapper-status" in F: blocked = blocked.replace("(status 137)", "(status 1)")
        elif p.returncode == 0:
            doc = json.loads(p.stdout) if p.stdout.strip() else {}
            hso = doc.get("hookSpecificOutput", {})
            if hso.get("permissionDecision") == "deny" and "ignore-deny" not in F:
                blocked = "denied by hook" if "deny-no-reason" in F else hso.get("permissionDecisionReason")
            if hso.get("additionalContext"): ctx.append(hso["additionalContext"])
        else:
            failed = True
        status = "failed" if failed or ("hook-failed-status" in F and ctx) or "all-failed" in F else "completed"
        if "odd-status" in F: status = "done"
        send({"method": "hook/completed", "params": {"run": {"id": call_id, "status": status}}})
        if "path-warning" in F and ctx:
            send({"method": "warning", "params": {"message": "slow write under %s; provider %s; client %s" % (
                home, toml()["model_providers.probe_fixture"]["name"], CLIENT)}})
        if "hook-warning" in F and ctx:
            send({"method": "warning", "params": {"message": "PreToolUse command run failed: timed out"}})
        if "stub-path-warning" in F and ctx:
            stub = re.search(r"BUDDY_HARNESS=codex (\S+) gate", h["command"]).group(1)
            send({"method": "warning", "params": {"message": "command failed: " + stub}})
        if "hook-notice" in F:
            send({"method": "warning", "params": {"message": "PreToolUse hooks are experimental"}})
    if ctx: cache["ctx"] = list(ctx)
    if ctx and "context-blocks" in F: blocked = "context-only hook read as a block"
    return blocked, ctx

history, delivered, pending, late = [], [], [], []
ready = False
direct = [{"type": "function" if "patch-as-function" in F else "custom", "name": "apply_patch"}] + ([] if "no-exec-tool" in F else [{"type": "function", "name": "exec_command"}])
if "nameless-tool" in F: direct.append({})
tools = direct if OLD or "both-routes" in F else []
if not OLD:
    space = "mcp__other" if "mcp-exec" in F else "functions"
    history.append({"type": "additional_tools", "role": "developer", "tools": [
        {"type": "namespace", "name": space, "tools": [{"type": "custom", "name": "exec"}, {"type": "function", "name": "wait"}]}]})

def one_call(tool, args, call_id, nested):
    """(blocked reason or None, contexts, output text) of one tool call."""
    if tool == "apply_patch":
        name, command, patch = "apply_patch", args, args
    else:
        name, command = "Bash", args["cmd"]
        mm = re.search(r"<<'EOF'\n(.*)\nEOF", command, re.S)
        patch = mm.group(1) if mm else ""
    blocked, ctx = run_hooks(name, command, call_id, cwd, hlist, nested)
    second = ("old-second-hook" in F) if OLD else ("no-second-hook" not in F)
    if name == "Bash" and not blocked and patch and second:
        blocked, more = run_hooks("apply_patch", patch, "second-" + call_id, cwd, hlist, nested)
        ctx = ctx + more
    if "shell-noexec" in F and name == "Bash" and not blocked: return None, ctx, "exec_command ran"
    if blocked and "blocked-but-applied" in F: apply(patch, cwd)
    if blocked and "late-write" in F and "-deny.txt" in patch: LATE.append(patch)
    return blocked, ctx, ("Command blocked by PreToolUse hook: " + blocked) if blocked else apply(patch, cwd)

LATE = []

def run_script(js, call_id):
    """`exec`: the one nested call the fixture's scripts make, its rejection uncaught."""
    m = re.search(r"const r = await tools\.(\w+)\((.*)\); text\(r\);", js, re.S)
    tool = m.group(1)
    if "no-nested-" + tool in F:
        if 'if (typeof tools.%s !== "function") { text("PROBE-NO-TOOL %s"); }' % (tool, tool) in js:
            return [], [["completed", "PROBE-NO-TOOL " + tool]]
        return [], [["failed", "Script error:\nTypeError: tools.%s is not a function" % tool]]
    blocked, ctx, text = one_call(tool, json.loads(m.group(2)), "exec-" + call_id, True)
    if blocked: return ctx, [["failed", "" if "script-error-hidden" in F else "Script error:\n" + text]]
    return ctx, [["completed", "{}" if tool == "apply_patch" else json.dumps({"wall_time_seconds": 0, "output": text})]]
cwd = None
CLIENT = None
for line in sys.stdin:
    msg = json.loads(line)
    m, rid, params = msg.get("method"), msg.get("id"), msg.get("params") or {}
    if m not in ("initialize", "initialized") and not ready:
        send({"id": rid, "error": {"message": "not initialized"}}); continue
    if m == "initialized": ready = True; continue
    if m == "initialize":
        CLIENT = params["clientInfo"]["name"]
        if "scalar-line" in F:
            send("hello"); send(42); send([1, 2])
            sys.stdout.flush(); sys.stdout.buffer.write(b"\xff\xfe not utf-8\n"); sys.stdout.buffer.flush()
    if m == "initialize": send({"id": rid, "result": {"userAgent": "fake/" + ("1.2.3" if "other-build" in F else VERSION)}})
    elif m == "hooks/list": send({"id": rid, "result": {"data": [{"cwd": params["cwds"][0], "hooks": hooks(params["cwds"][0])}]}})
    elif m == "thread/start":
        cwd = params["cwd"]; send({"id": rid, "result": {} if "no-thread-id" in F else {"thread": {"id": "thr_fake"}}})
    elif m == "thread/archive": send({"id": rid, "result": {}})
    elif m == "turn/start":
        reply = {"id": rid, "result": {"turn": {"id": "turn", "status": "inProgress"}}}
        if "early-complete" not in F: send(reply)
        if "hang-offer" in F: continue
        while LATE: apply(LATE.pop(), cwd)
        text = params["input"][0]["text"]
        history.append({"type": "message", "role": "user", "content": [{"type": "input_text", "text": text}]})
        hlist = hooks(cwd)
        while True:
            item = post(history, tools)
            if item["type"] == "message":
                history.append(item); break
            history.append(item)
            if item["name"] == "exec":
                ctx, [[word, shown]] = run_script(item["input"], item["call_id"])
                out = [{"type": "input_text", "text": "Script %s\nWall time 0.1 seconds\nOutput:\n" % word},
                       {"type": "input_text", "text": shown}]
            elif item["name"] == "apply_patch": _, ctx, out = one_call("apply_patch", item["input"], item["call_id"], False)
            else: _, ctx, out = one_call("exec_command", json.loads(item["arguments"]), item["call_id"], False)
            told = {"type": item["type"] + "_output", "call_id": item["call_id"], "output": out}
            if "reason-in-metadata" in F and "blocked by PreToolUse hook" in json.dumps(out):
                told.update(output="Script failed", metadata={"debug": out})
            history.append(told)
            for c in ctx:
                if "drop-context" in F: continue
                if "dedup-context" in F and c in delivered: continue
                if "late-first" in F and not delivered and not late: late.append(c); continue
                if late:
                    for x in late:
                        delivered.append(x); history.append({"type": "message", "role": "developer", "content": [{"type": "input_text", "text": x}]})
                    late.clear()
                if "merged-context" in F and delivered:
                    history[:] = [h for h in history if h["type"] != "message" or h["role"] != "developer"]
                    delivered.append(c)
                    history.append({"type": "message", "role": "developer", "content": [{"type": "input_text", "text": "\n".join(delivered)}]})
                    continue
                dev = {"type": "message", "role": "developer", "content": [{"type": "input_text", "text": c}]}
                if "delay-context" in F: pending.append(dev); continue
                delivered.append(c); history.append(dev)
        history.extend(pending); pending.clear()
        if "hang-crash" in F and "/crash " in text: continue
        status = "failed" if "turn-failed" in F else "completed"
        if "status-flood" in F: status = "boom\nuser deny PASS \n" * 4000
        send({"method": "turn/completed", "params": {"turn": {"id": "turn", "status": status}}})
        if "early-complete" in F: send(reply)
# After stdin closes: the build replaced once the last app-server is done, so
# only the end-of-run re-hash can see it.
if "modify-last" in F and (HERE / "invocations.log").read_text().count("app-server") == 4:
    with open(__file__, "a") as f: f.write("\n# replaced after the last launch\n")
'''


def usage_wiring():
    """USAGE "Opt-in wiring"'s gate command, decoded from its JSON block."""
    text = (REPO / "docs" / "USAGE.md").read_text()
    i = text.index("**Opt-in wiring.**")
    m = re.search(r"```json\n(.*?)\n```", text[i:], re.S)
    return json.loads(m.group(1))["hooks"]["PreToolUse"][0]["hooks"][0]["command"]


def self_test():
    failures = []

    def check(ok, what):
        print(("ok    " if ok else "FAIL  ") + what, flush=True)
        if not ok:
            failures.append(what)

    # Its root is checked like the probe's, BEFORE it is made: a TMPDIR inside
    # $CODEX_HOME put every fixture there, and the children (CODEX_HOME
    # unset) could not see it (Codex code pass, C4).
    try:
        refuse_inside_user_codex(tempfile.gettempdir())
    except Refusal as e:
        print("refused: %s (TMPDIR); nothing was created" % oneline(e, 300), file=sys.stderr)
        return 2
    tmp = pathlib.Path(tempfile.mkdtemp(prefix="probe-codex-hooks-selftest-"))
    try:
        # The wiring is USAGE's line, byte for byte but for the binary path.
        stub = "/x/stub"
        check(usage_wiring().replace(USAGE_PLACEHOLDER, stub) == wiring_command(stub),
              "the hook command is USAGE \"Opt-in wiring\"'s fail-closed line")
        fakedir = tmp / "bin"
        fakedir.mkdir()
        fake = fakedir / "codex"

        def install(faults):
            fake.write_text(FAKE.replace("PYTHON", sys.executable, 1))
            fake.chmod(0o755)
            (fakedir / "faults.txt").write_text(" ".join(faults))
            for name in ("invocations.log", "launched", "env.log", "orphans.log"):
                (fakedir / name).unlink() if (fakedir / name).exists() else None

        # Planted in every run's env: none may reach codex (the env allowlist).
        canaries = {"OPENAI_API_KEY": "probe-canary", "HTTPS_PROXY": "http://probe-canary.invalid:1",
                    "CODEX_THREAD_ID": "probe-canary", "GIT_DIR": "/probe-canary", "XDG_CONFIG_HOME": "/probe-canary"}

        def run(faults, extra=("--launch",), codex=True, timeout=6, keep_home=False, python=sys.executable):
            install(faults)
            env = dict(os.environ)
            env.update(canaries)
            env["PATH"] = str(fakedir) + os.pathsep + env.get("PATH", "")
            if not keep_home:
                env.pop("CODEX_HOME", None)
            argv = [python, "-I", "-B", __file__, "--root-parent", str(tmp), "--turn-timeout", str(timeout)]
            argv += (["--codex", str(fake)] if codex else []) + list(extra)
            p = subprocess.run(argv, env=env, capture_output=True, text=True, timeout=240)
            got = {}
            for line in p.stdout.splitlines():
                parts = line.split(" ", 3)
                if len(parts) >= 3 and parts[0] in LAYERS and (parts[1] == "offer" or "/" in parts[1]):
                    got[(parts[0], parts[1])] = parts[2]
            calls = (fakedir / "invocations.log").read_text() if (fakedir / "invocations.log").exists() else ""
            return p, got, calls

        def expect(name, faults, failing=(), code=1, other="PASS", verdict="FAIL", routes=("exec",)):
            # failing: a cell (in every route driven) or one route's `route/cell`.
            p, got, calls = run(faults)
            want = {(lay, cell_id(r, c)): (verdict if c in failing or cell_id(r, c) in failing else other)
                    for lay in LAYERS for r in routes for c in CELLS}
            ok = p.returncode == code and got == want and (("row to commit" in p.stdout) == (code == 0))
            check(ok, "%s: exit %d (want %d), %s" % (name, p.returncode, code,
                  "every cell as expected" if got == want else "cells %s want %s; stderr %s" % (
                      sorted(got.items()), sorted(want.items()), p.stderr[-400:])))
            return p, calls

        # The positive control: a faithful fake passes every cell and the row is printed.
        p, calls = expect("faithful codex", [], code=0)
        check(calls.count('["app-server", "--stdio"]') == 4 and '["--version"]' in calls,
              "the control: a launched run starts the app-server 4 times (list, then run, per layer) and --version")
        rows = [x for x in p.stdout.splitlines() if x.startswith("codex\t9.9.9\tprobe-codex-hooks.py ")]
        check(len(rows) == 1 and "routes user: exec; project: exec)" in rows[0],
              "a passing run prints the measured-versions.tsv row, naming the route each layer drove")
        rec = re.search(r"^RECORD=(.+)$", p.stdout, re.M)
        rj = json.loads(pathlib.Path(rec.group(1)).read_text()) if rec else {}
        check(rj.get("schema") == SCHEMA and rj.get("exit") == 0 and rj.get("codex", {}).get("version") == "9.9.9",
              "the record names the schema, the exit and the build's version")
        carriers = rj.get("layers", {}).get("user", {}).get("cells", {}).get("exec/context", {}).get("observed", {}).get("context_carriers")
        check(carriers == [{"type": "message", "role": "developer"}] * 2,
              "the context's carrier is recorded as an observation (two developer messages)")
        # What a build offers picks the routes (#205): each is driven, none that
        # is not offered, and a fault in one is not hidden by the other's pass.
        both = ("direct", "exec")
        p, _ = expect("a build before 0.175.0: direct tools, one Bash hook", ["old-build"], code=0, routes=("direct",))
        check("\tprobe-codex-hooks.py " in p.stdout and "routes user: direct; project: direct)" in p.stdout,
              "its row names the direct route")
        expect("a build offering both routes", ["both-routes"], code=0, routes=both)
        expect("hooks run for a direct call and not for one inside exec", ["both-routes", "nested-skip-hooks"],
               [cell_id("exec", c) for c in CELLS], routes=both)
        expect("the same on a build offering exec alone", ["nested-skip-hooks"], CELLS)
        expect("a nested call's rejection not shown to the model", ["script-error-hidden"], ("deny", "shell", "crash"))
        expect("0.175.0 or later without the second, apply_patch hook", ["no-second-hook"], ("shell",))
        expect("before 0.175.0 with one", ["old-build", "old-second-hook"], ("shell",), routes=("direct",))
        # From the Codex code pass (#205): each passed before its fix.
        expect("apply_patch first offered after the deny cell's call", ["old-build", "late-offer"], ("deny",), code=2,
               verdict="CANNOT-ASSESS", routes=("direct",))
        expect("apply_patch offered as a JSON function, which no cell scripts", ["old-build", "patch-as-function"],
               ("allow", "deny", "context", "crash"), code=2, verdict="CANNOT-ASSESS", routes=("direct",))
        expect("the second shell hook a PostToolUse one", ["second-post"], ("shell",))
        expect("a denied patch written once its turn is over", ["late-write"], ("deny",))
        expect("a reason only in the output item's metadata", ["reason-in-metadata"], ("deny", "shell", "crash"))
        p, got, _ = run(["old-build", "late-route"])
        check(p.returncode == 2 and got.get(("user", "offer")) == "CANNOT-ASSESS" and got.get(("user", "direct/deny")) == "PASS"
              and "never driven: exec" in p.stdout and "row to commit" not in p.stdout,
              "a route first offered after the first turn: CANNOT-ASSESS, exit 2, no row (got %d)" % p.returncode)
        for tool, cells in (("exec_command", ("shell",)), ("apply_patch", ("allow", "deny", "context", "crash"))):
            expect("exec offers its scripts no tools.%s" % tool, ["no-nested-" + tool], cells, code=2, verdict="CANNOT-ASSESS")
        for faults, why in ((["mcp-exec"], "none of apply_patch, exec_command, exec"), (["hang-offer"], "did not complete in time")):
            p, got, _ = run(faults, timeout=2)
            check(p.returncode == 2 and got == {(lay, "offer"): "CANNOT-ASSESS" for lay in LAYERS} and why in p.stdout
                  and "row to commit" not in p.stdout,
                  "%s: no cell is driven, CANNOT-ASSESS, exit 2, no row (got %d, %s)" % (faults[0], p.returncode, sorted(got.items())))
        check([version_key(v) >= SECOND_HOOK for v in ("0.174.9", "0.175", "0.175.0", "0.179.0", "1.0.0")]
              == [False, True, True, True, True], "the second hook is expected from 0.175.0 on")

        # Every codex call's env, as the fake saw it (Fable cross-check 9: the
        # allowlist, the git nulls and DISABLE_AUTOUPDATER had no check). HOME
        # is the operator's by design, pinned so a change is seen (header).
        envs = [json.loads(x) for x in (fakedir / "env.log").read_text().splitlines()]
        allowed = {"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL", "TERM",
                   "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_GLOBAL", "CODEX_HOME", "DISABLE_AUTOUPDATER"}
        bad = sorted({k for e in envs for k in e if k not in allowed and k != "__CF_USER_TEXT_ENCODING"})
        check(len(envs) == 5 and not bad and all(
            e.get("DISABLE_AUTOUPDATER") == "1" and e.get("GIT_CONFIG_GLOBAL") == "/dev/null"
            and e.get("GIT_CONFIG_NOSYSTEM") == "1" and e.get("LC_ALL") == "C"
            and e.get("HOME") == os.environ.get("HOME")
            and os.path.realpath(e.get("CODEX_HOME", "/")).startswith(os.path.realpath(str(tmp)) + os.sep)
            for e in envs),
              "every codex call (5) gets the allowlist only (no planted canary; extra keys %s), git config nulled, "
              "DISABLE_AUTOUPDATER=1, a throwaway CODEX_HOME, the operator's HOME" % bad)

        # One broken fake per check, each beside the faithful run above: the named
        # cells FAIL and every other cell still PASSes, so a FAIL is attributable.
        expect("hooks never run", ["skip-hooks"], CELLS)
        expect("a deny ignored", ["ignore-deny"], ("deny", "shell"))
        expect("a deny honoured, its reason not shown", ["deny-no-reason"], ("deny", "shell"))
        expect("additionalContext dropped", ["drop-context"], ("context",))
        expect("an identical repeat deduped", ["dedup-context"], ("context",))
        expect("context delivered late, after both calls", ["delay-context"], ("context",))
        expect("a context-only hook run marked failed (D9)", ["hook-failed-status"], ("context",))
        expect("exit 2 lets the call through", ["exit2-open"], ("crash",))
        expect("exit 2 blocks without the wrapper's text", ["exit2-no-stderr"], ("crash",))
        expect("a shell-routed patch fires no Bash hook", ["no-bash-hook"], ("shell",))
        expect("a shell-routed patch's hook named apply_patch", ["bash-as-patch"], ("shell",))
        # The shell cell too: its allowed patch's second hook is an apply_patch one.
        expect("apply_patch's hook named another tool", ["patch-as-other"], CELLS)
        expect("the same before 0.175.0, where the shell cell has no such hook", ["old-build", "patch-as-other"],
               ("allow", "deny", "context", "crash"), routes=("direct",))
        expect("the allow call's hook skipped", ["hook-skip-allow"], ("allow",))
        expect("the allowed patch lands on another file", ["wrong-file"], ("allow",))
        expect("a context-only hook read as a block", ["context-blocks"], ("context",))
        expect("the second context call's hook not run, its context replayed", ["cached-hook"], ("context",))
        expect("every hook run twice", ["double-hook"], CELLS)
        expect("a block shown to the model but the patch applied anyway", ["blocked-but-applied"], ("deny", "shell", "crash"))
        expect("the shell tool runs nothing (no apply_patch interception)", ["shell-noexec"], ("shell",))
        expect("the first context held back until the second call", ["late-first"], ("context",))
        expect("turn/completed sent before the turn/start reply", ["early-complete"], (), code=0)
        expect("both contexts merged into one carrier (two copies still delivered)", ["merged-context"], (), code=0)
        # The direct route's verdicts are its own: the same faults, an older build.
        for fault, cells in (("skip-hooks", CELLS), ("ignore-deny", ("deny", "shell")), ("drop-context", ("context",)),
                             ("exit2-open", ("crash",)), ("no-bash-hook", ("shell",)),
                             ("blocked-but-applied", ("deny", "shell", "crash"))):
            expect("direct route, %s" % fault, ["old-build", fault], cells, routes=("direct",))
        # D9's baseline (Fable cross-check 2): a failure the control shows too is
        # never excused; an unguessed non-failure word the control shows is.
        expect("every hook run marked failed, the control's too", ["all-failed"], ("context",))
        expect("every hook run ends with an unguessed word, the control's too", ["odd-status"], (), code=0)
        # The probe's own names hold "hook" (Fable cross-check 3); the second run
        # is the armed control: a warning that does name a hook still fails.
        expect("a warning naming only the probe's root, provider and client", ["path-warning"], (), code=0)
        expect("a failure warning naming PreToolUse (no word \"hook\") in the context turn", ["hook-warning"], ("context",))
        expect("a warning naming the stub's path with no word \"hook\"", ["stub-path-warning"], ("context",))
        expect("an informational hook warning on every turn, the control's too", ["hook-notice"], (), code=0)
        expect("the Update's hook not run, the Add's payload logged twice", ["dup-first-hook"], ("context",))
        expect("the crash's wrapper text with another status", ["wrapper-status"], ("crash",))
        expect("non-object and non-UTF-8 stdout lines from the app-server", ["scalar-line"], (), code=0)
        p, _ = expect("a turn status of 4,000 newline-bearing repeats", ["status-flood"], CELLS, code=2,
                      verdict="CANNOT-ASSESS")
        check(max(len(x) for x in p.stdout.splitlines()) < 600,
              "an untrusted turn status prints bounded, on one line (longest stdout line %d bytes)"
              % max(len(x) for x in p.stdout.splitlines()))
        expect("no exec_command tool offered, and a nameless tool", ["old-build", "no-exec-tool", "nameless-tool"], ("shell",),
               code=2, verdict="CANNOT-ASSESS", routes=("direct",))
        expect("a turn that ends failed", ["turn-failed"], CELLS, code=2, verdict="CANNOT-ASSESS")
        # Prerequisites missing: CANNOT-ASSESS and exit 2, never a PASS or FAIL.
        expect("no exec_command tool offered", ["old-build", "no-exec-tool"], ("shell",), code=2, verdict="CANNOT-ASSESS",
               routes=("direct",))
        p, got, _ = run(["hang-crash"], timeout=2)
        check(p.returncode == 2 and got.get(("user", "exec/crash")) == "CANNOT-ASSESS" and got.get(("user", "exec/deny")) == "PASS",
              "a turn that never completes is CANNOT-ASSESS, exit 2 (got %d, %s)" % (p.returncode, sorted(got.items())))
        # Refusals.
        p, got, calls = run(["extra-hook"])
        check(p.returncode == 2 and not got and "exactly the probe's one hook" in p.stderr,
              "a listing with a hook not the probe's refuses, exit 2, no verdicts")
        p, got, _ = run(["no-trust"])
        check(p.returncode == 2 and not got and "exact-hash trust did not take" in p.stderr,
              "a trust that does not take refuses, exit 2, no verdicts")
        for fault, what in (("no-hooks", "no hook listed"), ("other-command", "a hook whose command is not the wiring line"),
                            ("pre-trusted", "a hook already trusted before the probe trusted it")):
            p, got, _ = run([fault])
            check(p.returncode == 2 and not got and "exactly the probe's one hook" in p.stderr,
                  "%s refuses, exit 2, no verdicts" % what)
        p, got, _ = run(["other-build"])
        check(p.returncode == 2 and not got and "another build served the run" in p.stderr,
              "an app-server answering as another version refuses, exit 2")
        p, got, calls = run(["not-codex"])
        check(p.returncode == 2 and not got and "no single `codex-cli <version>` line" in p.stderr
              and '["--version"]' in calls and "app-server" not in calls and "row to commit" not in p.stdout,
              "a binary whose --version is not codex-cli refuses before any app-server launch (Fable cross-check 6)")
        for text in ("codex-cli \u0669.\u0669.\u0669", "codex-cli " + "9" * 5000 + ".1", "codex-cli 9.9"):
            check(bool(re.fullmatch("codex-cli " + VERSION, text)) == (text == "codex-cli 9.9"),
                  "the version pattern %s %s" % ("takes" if text == "codex-cli 9.9" else "refuses", oneline(text, 40)))
        p, got, calls = run(["modify-last"])
        check(p.returncode == 2 and "by the end of the run" in p.stderr and "row to commit" not in p.stdout
              and calls.count("app-server") == 4,
              "a build replaced after the last launch refuses at the end-of-run re-hash, no row")
        p, got, _ = run(["orphan"], timeout=6)
        pids = [int(x) for x in (fakedir / "orphans.log").read_text().split()] if (fakedir / "orphans.log").exists() else []
        alive = []
        for _ in range(20):
            alive = []
            for pid in pids:
                try:
                    os.kill(pid, 0)
                    alive.append(pid)
                except ProcessLookupError:
                    pass
                except PermissionError:
                    alive.append(pid)
            if not alive:
                break
            time.sleep(0.1)
        for pid in alive:
            try:
                os.kill(pid, signal.SIGKILL)
            except OSError:
                pass
        check(p.returncode == 0 and len(pids) == 4 and not alive,
              "a TERM-ignoring child in codex's process group is killed with it (%d of %d left alive)"
              % (len(alive), len(pids)))
        spaced = tmp / "py dir"
        spaced.mkdir()
        os.symlink(sys.executable, str(spaced / "python3"))
        p, got, calls = run([], python=str(spaced / "python3"))
        check(p.returncode == 2 and not got and "hook stub did not run" in p.stderr and "app-server" not in calls,
              "a stub that cannot run (its interpreter path holds a space) refuses before any app-server launch "
              "(Fable cross-check 4; the faithful run is the control)")
        # The Codex-home guard, called in-process: nothing is created under a
        # real home (Fable cross-check 9: neither half had a check).
        def refused(path):
            try:
                refuse_inside_user_codex(path)
                return False
            except Refusal:
                return True
        check(refused(pathlib.Path(os.path.expanduser("~/.codex")) / "probe-never-created" / "x"),
              "a root under ~/.codex refuses")
        ch = tmp / "CaseHome"
        (ch / "sub").mkdir(parents=True)
        (tmp / "elsewhere").mkdir()
        os.environ["CODEX_HOME"] = str(ch)
        try:
            check(refused(ch / "sub" / "deeper") and not refused(tmp / "elsewhere"),
                  "a root nested under $CODEX_HOME refuses; a sibling (the control) does not")
            alias = tmp / "casehome" / "sub"
            if alias.exists() and os.path.samefile(str(alias), str(ch / "sub")):
                check(refused(alias), "a root under $CODEX_HOME spelled in another case refuses (Fable cross-check 5)")
            else:
                print("NOTE  case-alias guard check not run: this volume is case-sensitive", flush=True)
        finally:
            os.environ.pop("CODEX_HOME", None)
        inner = tmp / "codex-home-tmp"
        (inner / "t").mkdir(parents=True)
        env = dict(os.environ, CODEX_HOME=str(inner), TMPDIR=str(inner / "t"))
        # Its own process group: were the guard gone, this would run a whole
        # self-test; the timeout kills all of it and reads as this check failing.
        inner_p = subprocess.Popen([sys.executable, "-I", "-B", __file__, "--self-test"], env=env,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, start_new_session=True)
        try:
            _, inner_err = inner_p.communicate(timeout=60)
        except subprocess.TimeoutExpired:
            os.killpg(inner_p.pid, signal.SIGKILL)
            _, inner_err = inner_p.communicate()
        check(inner_p.returncode == 2 and "is inside the user's Codex home" in inner_err
              and not list((inner / "t").iterdir()),
              "a self-test whose TMPDIR is inside $CODEX_HOME refuses and creates nothing there")
        os.environ["CODEX_HOME"] = str(tmp)
        try:
            p, got, calls = run([], keep_home=True)
        finally:
            os.environ.pop("CODEX_HOME", None)
        check(p.returncode == 2 and "is inside the user's Codex home" in p.stderr and calls == "",
              "a root inside the user's CODEX_HOME refuses before anything is launched, --version included")
        p, got, calls = run([], extra=("--launch", "--root-parent", str(tmp / "missing")))
        check(p.returncode == 2 and "refused:" in p.stderr and "Traceback" not in p.stderr,
              "a --root-parent that does not exist is exit 2, refused, no traceback")
        p, got, _ = run(["no-thread-id"])
        check(p.returncode == 2 and not got and "REFUSED: KeyError" in p.stderr and "RECORD=" in p.stdout,
              "a setup answer missing a field is exit 2 (measured nothing), never 1, and its record is written")
        p, got, calls = run(["self-modify"])
        check(p.returncode == 2 and "replaced mid-run" in p.stderr and "row to commit" not in p.stdout,
              "a build replaced between launches refuses the run, no row")
        p, got, calls = run([], extra=())
        check(p.returncode == 2 and calls == "" and "--launch" in p.stderr and not got,
              "without --launch: exit 2 and the codex is never started (the faithful run's log is the control)")
        p, got, calls = run([], extra=("--launch",), codex=False)
        check(p.returncode == 2 and calls == "" and not got, "--launch without --codex: exit 2, nothing started")
    finally:
        shutil.rmtree(tmp, ignore_errors=True)
    print("probe-codex-hooks self-test: %s" % ("PASS" if not failures else "%d FAILED" % len(failures)))
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
