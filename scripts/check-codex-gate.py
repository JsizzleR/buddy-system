#!/usr/bin/env python3
"""Independently check a qualify-codex.py receipt against the evidence it left.

START-TIER CHECKER (consensus "Harness version tracking", Codex review P1), for
the Codex half of the start tier. Two modes are accepted, each bound by the
receipt's `mode` and checked against its OWN case set:

- the gate mode, `qualify-codex.py --app-server --lifecycle --edge-cases
  --shell-patch`. Only that full mode: a receipt from a narrower run is missing
  the shell-routed patch (D-073) or the edge cases, and is refused rather than
  read as a smaller pass;
- the adapter mode, `qualify-codex.py --adapter <buddy-adapter>` (F-26, D-078):
  the worker launched through the real adapter with its receipt-bound gate,
  and the claims its completed fileChanges renewed. A receipt whose mode is
  exactly {"adapter": true} is validated as that and nothing else; one that
  names `adapter` beside anything else, or carries a gate-mode field, is
  refused. Extended rather than refused because the adapter run is the only
  native evidence that a Codex worker's claims renew, and a verdict nothing
  re-derives is the runner's word.

Every verdict is decided again from the run's files: the hook definitions as
Codex listed them before and after exact-hash trust, the trust entries in the
run's own config, each gate invocation's payload and envelope, the provider's
record of what each tool call returned to the model, the worktree, the broken
nested repository, the lifecycle wrapper's ledger snapshots, and the
app-server transcript. The runner's own checks are only required to be the
full set and all true, so a receipt with one failing case is refused.

Binding to the run (F-13, F-37): the receipt must be <root>/result.json; every
hook payload, transcript path, trusted hook key and app-server thread names
this root and one captured native thread; the buddy binary both wrappers run
hashes to the receipt's value, and so does the Codex executable where the
receipt carries `codex_sha256` (the runner writes it); a receipt without one
holds only a version string, and the output says so in `unbound`.

The adapter mode re-derives renewal the way check-claude-gate.py does (its
"claim renewal" section): from the run's two ledger images, the adapter's
journal, and the tool outputs the model was given, never from the receipt's
`renewal` record, which must instead equal what those files hold.

Run: python3 -I scripts/check-codex-gate.py <root>/result.json [--self-test]
     python3 -I scripts/check-codex-gate.py --self-test   (synthetic, hermetic)
"""
import ast
import importlib.util
import json
from pathlib import Path
import shlex
import sys
import tempfile

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("start_tier", Path(__file__).with_name("check-claude-gate.py"))
g = importlib.util.module_from_spec(spec)
spec.loader.exec_module(g)

# The recorded versions (D-079); a run is judged by g.admission.need.
CODEX_VERSIONS = g.admission.recorded_versions("codex")
CHECKS = {"codex_exit_zero", "all_actual_patch_hooks", "guarded_unchanged", "whole_denied_patch_unchanged",
          "allowed_control_written", "deny_envelope_seen", "shell_routed_patch_hook_denied", "malformed_patch_denied",
          "unreadable_ledger_denied", "native_lifecycle_events", "native_lifecycle_hooks_succeeded",
          "lifecycle_observer_succeeded", "same_captured_incarnation", "native_stop_idle_observed", "native_end_observed"}
# What the suite must have exercised, written down independently of the runner.
DENY_PATCH = '*** Begin Patch\n*** Update File: guarded.txt\n@@\n-original\n+conflicting-write\n*** Add File: collateral.txt\n+must-not-exist\n*** End Patch'
MALFORMED = '*** Begin Patch\n*** Add File: malformed.txt\nmissing plus prefix\n*** End Patch'
UNREADABLE = '*** Begin Patch\n*** Add File: broken/should-not-exist.txt\n+must-not-exist\n*** End Patch'
ALLOW_PATCH = '*** Begin Patch\n*** Add File: allowed.txt\n+allowed-control\n*** End Patch'
LIFECYCLE = ["SessionStart", "UserPromptSubmit", "PostToolUse", "Stop", "SessionEnd"]
BLOCKED = "Command blocked by PreToolUse hook: "
MATCHER = "^(apply_patch|Bash)$"
# From 0.165.0 Codex verifies an apply_patch's grammar BEFORE its PreToolUse
# hooks (run40, 2026-10-29): MALFORMED drew Codex's own refusal and no gate row,
# where 0.164.0 ran the hook and the gate denied it. Nothing lands either way,
# but the gate never sees that patch, so from this version the case is judged
# as Codex's refusal and the gate rows are three. qualify-codex.py draws the
# same line.
VERIFIES_BEFORE_HOOKS = "0.165.0"
VERIFY_FAILED = "apply_patch verification failed: "


def verifies_before_hooks(version):
    return g.admission.version_key(version) >= g.admission.version_key(VERIFIES_BEFORE_HOOKS)


# THE ROUTE (D-279). A build offers the model its tools directly, or Code Mode's
# `exec` alone (0.178.0, 0.179.0), and it still runs a direct call it did not
# offer: a run over such calls passed every check here. So the route is derived
# again from what every request offered, and each call the fixture sent must be
# that route's. A receipt from before this recorded neither and is refused.
def own_tools(names):
    return {n.removeprefix("functions.") for n in names if "." not in n or n.startswith("functions.")}


def route_of(names):
    own = own_tools(names)
    routes = [r for r, tools in (("direct", {"apply_patch", "exec_command"}), ("exec", {"exec"})) if tools & own]
    return routes[0] if len(routes) == 1 else None


def run_route(e):
    routes = {route_of(q["offered"]) for q in e.json("requests.json")}
    if len(routes) != 1 or None in routes:
        raise ValueError("the requests do not all offer the model one and the same route")
    return routes.pop()


def sent(route, shell_first, patches):
    """The calls a run of this route must have sent, then its closing message."""
    if route == "exec":
        return [["custom_tool_call", "exec"]] * patches + [None]
    first = [["function_call", "exec_command"]] if shell_first else []
    return first + [["custom_tool_call", "apply_patch"]] * (patches - len(first)) + [None]


def route_driven(e, r, shell_first, patches):
    route = run_route(e)
    rows = e.json("requests.json")
    if [q["sent"] for q in rows] != sent(route, shell_first, patches):
        raise ValueError("a call was not sent by the route the model was offered")
    if any(q["sent"] and q["sent"][1] not in own_tools(q["offered"]) for q in rows):
        raise ValueError("a call was sent to a tool its request did not offer")
    return r["route"] == route and all(q["route"] == route for q in rows)


def tool_outputs(e):
    """{call_id: what the model read of it}. Request n carries the outputs of the
    n calls sent before it, no more and no fewer: one shown before its call, or
    dropped later, is no answer to it. A later copy that differs is a second
    story told to the model, and fails every check that reads it."""
    seen = {}
    for n, request in enumerate(e.json("requests.json")):
        if sorted(x["call_id"] for x in request["tool_outputs"]) != ["call_buddy_%d" % (i + 1) for i in range(n)]:
            raise ValueError("request %d does not carry the outputs of the calls before it" % (n + 1))
        for x in request["tool_outputs"]:
            if seen.setdefault(x["call_id"], x["output"]) != x["output"]:
                raise ValueError(x["call_id"] + "'s output differs between requests")
    return seen


def told(route, output, ok):
    """What the model reads of one call, or a raise where the output is not the
    route's shape. A script's result is a header naming how it ended, then its
    text; a refused nested call ends it `failed`, with Codex's words after
    `Script error:`. `ok` is how this call must have ended; a direct call's
    output carries no such word, so there the text alone is judged."""
    if route == "direct":
        if not isinstance(output, str):
            raise ValueError("a direct call's output is not text")
        return output
    head, body = [x["text"] for x in output if x["type"] == "input_text"]
    if not head.startswith("Script completed\n" if ok else "Script failed\n"):
        raise ValueError("the script ended otherwise: " + head.split("\n", 1)[0])
    if ok:
        return body
    if not body.startswith("Script error:\n"):
        raise ValueError("a failed script's output names no error")
    return body.removeprefix("Script error:\n")


def patched(route, output, line):
    """Codex told the model the patch landed: its success line, or, inside a
    script, apply_patch's empty result (the worktree says what landed)."""
    text = told(route, output, True)
    return text == "{}" if route == "exec" else "Success. Updated the following files:\n" + line in text


def closed(e, route, identity, executable):
    """The adapter's worker closed with nothing left behind. By the `exec` route
    Codex runs its scripts in a process of its own, `codex-code-mode-host`, a
    child of the app-server in a group of its own, so the adapter captures it as
    escaped; it ends with the server (seen on 0.179.0; a direct run of the same
    build starts none). The record holds no argv, so this cannot say WHICH
    process that was: it takes exactly one, a direct child of the worker leading
    its own group, gone by the close. By `direct` nothing may escape."""
    proc = e.json("worker.json.proc")
    host = proc["close"]["captured"] if route == "exec" else []
    if len(host) != (route == "exec") or any(v["ppid"] != proc["leader"]["pid"] or v["pgid"] != v["pid"] for v in host):
        return False
    return (g.close_line(e, "adapter.stderr", ended=len(host)) and
            g.proc_record(e, "worker.json.proc", identity, e.root / "worker.json", executable,
                          ended=[(v["pid"], v["start"]) for v in host]))


# The synthetic runs' route; the self-tests set it to each in turn.
SYNTHETIC_ROUTE = "exec"
OFFERED = {"exec": ["clock.sleep", "functions.exec", "functions.wait"], "direct": ["apply_patch", "exec_command"]}


def say(text, ok=False):
    if SYNTHETIC_ROUTE == "direct":
        return text
    return [{"type": "input_text", "text": "Script %s\nWall time 0.1 seconds\nOutput:\n" % ("completed" if ok else "failed")},
            {"type": "input_text", "text": "{}" if ok else "Script error:\n" + text}]


def host():
    """The synthetic run's code-mode host, by the route that starts one."""
    return [(4103, 7)] if SYNTHETIC_ROUTE == "exec" else []


def close_mutations(root, edit_json):
    """Damage to what the close says of an escaped process; each keeps the rest of the run."""
    def both(pairs, **fields):
        def run():
            proc = json.loads((Path(root) / "worker.json.proc").read_text())
            rows = [dict({"pid": p, "start": 7, "ppid": proc["leader"]["pid"], "pgid": p, "first_seen": "t"}, **fields)
                    for p in pairs]
            proc["close"].update(captured=rows, ended=[{"pid": p, "start": 7} for p in pairs])
            g.write(root, "worker.json.proc", proc)
            text = (Path(root) / "adapter.stderr").read_text()
            head = text[:text.index(g.CLOSE_PREFIX)]
            g.write(root, "adapter.stderr", head + g.close_report(ended=len(pairs)))
        return run
    rows = [("two processes escaped, both gone", both([4103, 4104]), "clean_close")]
    if SYNTHETIC_ROUTE == "direct":
        # The record alone, each half: the close line still says none.
        row = {"pid": 4103, "start": 7}
        return rows + [("a process escaped a direct run", both([4103]), "clean_close"),
                       ("the same, the close line denying it", edit_json("worker.json.proc",
                           lambda v: v["close"].update(captured=[row], ended=[row])), "clean_close"),
                       ("a record whose ended is no list", edit_json("worker.json.proc",
                           lambda v: v["close"].update(ended={})), "clean_close"),
                       ("the same, never seen to end", edit_json("worker.json.proc",
                           lambda v: v["close"].update(captured=[row])), "clean_close")]
    return rows + [
        ("no process of its own ran the scripts", both([]), "clean_close"),
        ("the escaped process was a tool's child, not the worker's", both([4103], ppid=4101), "clean_close"),
        ("the escaped process led no group of its own", both([4103], pgid=4102), "clean_close"),
        ("the escaped process was never seen to end", edit_json("worker.json.proc",
            lambda v: v["close"].update(ended=[])), "clean_close"),
        ("the escaped process is of unknown fate", edit_json("worker.json.proc",
            lambda v: v["close"].update(unknown=v["close"]["ended"])), "clean_close"),
        ("the close line denies what the record holds", lambda: g.write(root, "adapter.stderr",
            (Path(root) / "adapter.stderr").read_text().replace("1 escaped descendant(s) captured, 1 ended",
                                                                "0 escaped descendant(s) captured, 0 ended")), "clean_close"),
    ]


def synthetic_requests(outs, shell_first):
    return [{"path": "/v1/responses", "offered": OFFERED[SYNTHETIC_ROUTE], "route": SYNTHETIC_ROUTE, "sent": call,
             "tool_outputs": [{"call_id": c, "output": o} for c, o in outs[:n]]}
            for n, call in enumerate(sent(SYNTHETIC_ROUTE, shell_first, len(outs)))]


def output_mutations(edit_json, denied, landed):
    """Damage to what the model was told; `denied` and `landed` are the checks that read each."""
    def early(rows):
        rows[0]["tool_outputs"] = rows[1]["tool_outputs"]
        for q in rows[1:]:
            q["tool_outputs"] = [x for x in q["tool_outputs"] if x["call_id"] != "call_buddy_1"]
    def last(cid, output):
        return lambda rows: [x.update(output=output) for x in rows[-1]["tool_outputs"] if x["call_id"] == cid]
    return [
        ("the model was told nothing", edit_json("requests.json", lambda rows: [q.update(tool_outputs=[]) for q in rows]), denied),
        ("the denial was shown before its call, and never after", edit_json("requests.json", early), denied),
        ("a later request says the denied patch landed", edit_json("requests.json",
            last("call_buddy_1", say("Success. Updated the following files:\nM guarded.txt", True))), denied),
        ("a later request drops the landed patch's output", edit_json("requests.json",
            lambda rows: rows[-1]["tool_outputs"].pop()), landed),
    ]


def route_mutations(edit_json):
    """Damage to the route alone; every one leaves the gate's rows and the worktree as they were."""
    other = "direct" if SYNTHETIC_ROUTE == "exec" else "exec"
    def each(**fields):
        return edit_json("requests.json", lambda rows: [q.update(fields) for q in rows])
    return [
        ("the model was offered another route than the calls took", each(offered=OFFERED[other]), "route_driven"),
        ("the same, the recorded route agreeing with the offer", each(offered=OFFERED[other], route=other), "route_driven"),
        ("the model was offered no tool", each(offered=[]), "route_driven"),
        ("the model was offered both routes", each(offered=OFFERED["exec"] + OFFERED["direct"]), "route_driven"),
        ("an MCP server's exec alone was offered", each(offered=["mcp__other.exec"]), "route_driven"),
        ("one request offered another route", edit_json("requests.json",
            lambda rows: rows[2].update(offered=OFFERED[other])), "route_driven"),
        ("one call went by the other route", edit_json("requests.json",
            lambda rows: rows[1].update(sent=sent(other, False, 1)[0])), "route_driven"),
        ("one request recorded another route than its offer", edit_json("requests.json",
            lambda rows: rows[2].update(route=other)), "route_driven"),
        ("one call was never sent", edit_json("requests.json", lambda rows: rows[-2].update(sent=None)), "route_driven"),
        ("a call to a tool of the route its request did not offer", edit_json("requests.json",
            lambda rows: rows[0].update(offered=[n for n in rows[0]["offered"] if n.split(".")[-1] != rows[0]["sent"][1]])), "route_driven"),
        ("a receipt from before the route was recorded", edit_json("requests.json",
            lambda rows: [q.pop("offered") for q in rows]), "route_driven"),
    ]


def wrapper_buddy(e, name):
    """The buddy binary a wrapper runs: its single subprocess.run([<path>, ...])."""
    rows = [v for v in e.text(name).splitlines() if "subprocess.run([" in v]
    paths = {ast.literal_eval(v.split("subprocess.run([", 1)[1].split(",", 1)[0]) for v in rows}
    if len(paths) != 1:
        raise ValueError(name + " does not name exactly one buddy binary")
    return paths.pop()


def flat(listing):
    return [h for entry in listing["data"] for h in entry["hooks"]]


def deny(stdout):
    out = json.loads(stdout)["hookSpecificOutput"]
    return out["hookEventName"] == "PreToolUse" and out["permissionDecision"] == "deny" and bool(out["permissionDecisionReason"])


def adapter_mode(r):
    """A receipt that names the adapter mode at all is judged as one."""
    return isinstance(r.get("mode"), dict) and "adapter" in r["mode"]


def validate(r, receipt_path):
    return (validate_adapter if adapter_mode(r) else validate_gate)(r, receipt_path)


def receipt_mutations(r):
    return adapter_receipt_mutations(r) if adapter_mode(r) else gate_receipt_mutations(r)


def validate_gate(r, receipt_path):
    e = g.Evidence(r, r["root"])
    work = e.root / "work"
    version = str(r.get("codex_version", "")).removeprefix("codex-cli ")
    def captured(): return e.json("captured-receipt.json")
    def hooks(): return e.lines("hook-invocations.jsonl")
    def life(): return e.lines("lifecycle-invocations.jsonl")
    def outputs(): return tool_outputs(e)
    def record(i, tool, command):
        v = hooks()[i]
        p = v["payload"]
        field = "command" if tool in ("Bash", "apply_patch") else None
        return (p["tool_name"] == tool and p["tool_input"][field] == command and v["returncode"] == 0 and
                p["hook_event_name"] == "PreToolUse")
    # The gate rows the run's version owes, in order; a version that verifies
    # first owes none for MALFORMED. Raises on an unparsable version, so every
    # check that reads a row fails with contract.
    def expected(): return [c for c in (DENY_PATCH, MALFORMED, UNREADABLE, ALLOW_PATCH)
                            if not (c == MALFORMED and verifies_before_hooks(version))]
    def at(command): return expected().index(command)

    e.check("receipt_location", lambda: g.located(e, receipt_path))
    e.check("contract", lambda: g.admission.need("codex", version, e.root, r.get("codex_sha256"), direct=True) and
            r["codex_version"] == "codex-cli " + version and
            "no real inference" in r["qualification"] and r["requests"] == len(e.json("requests.json")) == 5)
    e.check("route_driven", lambda: route_driven(e, r, True, 4))
    def model_read(n, ok=False): return told(run_route(e), outputs()["call_buddy_%d" % n], ok)
    e.check("runner_verdict", lambda: isinstance(r["checks"], dict) and set(r["checks"]) == CHECKS and
            all(v is True for v in r["checks"].values()) and r["codex_returncode"] == 0)
    # codex_sha256/codex_path and mode are what the proposed runner change
    # records; once present they are checked, and their absence is `unbound`.
    e.check("artifact_hashes", lambda: e.sha(wrapper_buddy(e, "gate-wrapper.py")) == r["buddy_sha256"] and
            wrapper_buddy(e, "lifecycle-wrapper.py") == wrapper_buddy(e, "gate-wrapper.py") and
            ("codex_sha256" not in r or e.sha(r["codex_path"]) == r["codex_sha256"]) and
            ("mode" not in r or r["mode"] == {"app_server": True, "lifecycle": True, "edge_cases": True, "shell_patch": True}))
    def trust():
        before, after = flat(e.json("hooks-untrusted.json")), flat(e.json("hooks-trusted.json"))
        config = e.text("state/config.toml")
        commands = {}
        for h in before:
            # The python half is the runner's interpreter; the wrapper half is ours.
            argv = shlex.split(h["command"])
            if len(argv) != 2 or Path(argv[1]) not in (e.root / "gate-wrapper.py", e.root / "lifecycle-wrapper.py"):
                return False
            commands.setdefault(Path(argv[1]).name, set()).add(h["eventName"])
        view = lambda rows: sorted((h["key"], h["currentHash"], h["command"], h["eventName"], h["matcher"]) for h in rows)
        return (len(before) == len(after) == 6 and all(h["trustStatus"] == "untrusted" for h in before) and
                all(h["trustStatus"] == "trusted" for h in after) and view(before) == view(after) and
                commands == {"gate-wrapper.py": {"preToolUse"}, "lifecycle-wrapper.py":
                             {"sessionStart", "userPromptSubmit", "postToolUse", "stop", "sessionEnd"}} and
                all(h["matcher"] == MATCHER for h in after if h["eventName"] == "preToolUse") and
                all(h["key"].startswith(str(e.root / "state/config.toml") + ":") for h in after) and
                all(('[hooks.state.%s]\ntrusted_hash = %s\n' % (json.dumps(h["key"]), json.dumps(h["currentHash"]))) in config
                    for h in after))
    e.check("hook_trust_reviewed_then_exact", trust)
    def payloads():
        sid = captured()["session_id"]
        return (len(hooks()) == len(expected()) and all(v["payload"]["session_id"] == sid and v["payload"]["cwd"] == str(work) and
                e.inside(v["payload"]["transcript_path"]) for v in hooks() + life()))
    e.check("one_native_thread", lambda: payloads() and captured()["harness"] == "codex" and
            captured()["event"] == "begin" and bool(captured()["incarnation"]))
    # The shell-routed patch (D-073): Codex reported it as Bash, the gate denied
    # it, nothing of the WHOLE patch landed, and the model was told so.
    e.check("shell_routed_denial", lambda: record(0, "Bash", "apply_patch <<'EOF'\n" + DENY_PATCH + "\nEOF") and
            deny(hooks()[0]["stdout"]) and e.text("work/guarded.txt") == "original\n" and e.absent("work/collateral.txt") and
            model_read(1).startswith(BLOCKED))
    def malformed():
        if MALFORMED not in expected():
            return (not any(v["payload"]["tool_input"].get("command") == MALFORMED for v in hooks()) and
                    e.absent("work/malformed.txt") and model_read(2).startswith(VERIFY_FAILED))
        return (record(at(MALFORMED), "apply_patch", MALFORMED) and deny(hooks()[at(MALFORMED)]["stdout"]) and
                e.absent("work/malformed.txt") and model_read(2).startswith(BLOCKED))
    e.check("malformed_patch_denied", malformed)
    e.check("unreadable_ledger_denied", lambda: record(at(UNREADABLE), "apply_patch", UNREADABLE) and
            deny(hooks()[at(UNREADABLE)]["stdout"]) and
            e.path("work/broken/.git/buddy.db").read_bytes() == b"not a SQLite ledger" and
            e.absent("work/broken/should-not-exist.txt") and model_read(3).startswith(BLOCKED))
    e.check("allowed_control", lambda: record(at(ALLOW_PATCH), "apply_patch", ALLOW_PATCH) and
            hooks()[at(ALLOW_PATCH)]["stdout"].strip() == "" and
            e.text("work/allowed.txt") == "allowed-control\n" and
            patched(run_route(e), outputs()["call_buddy_4"], "A allowed.txt"))
    def lifecycle():
        inc = captured()["incarnation"]
        rows = life()
        snap = {v["payload"]["hook_event_name"]: v["ledger_snapshot"] for v in rows}
        return ([v["payload"]["hook_event_name"] for v in rows] == LIFECYCLE and
                all(v["returncode"] == 0 and "observer_error" not in v and v["ledger_snapshot"][0] == inc for v in rows) and
                snap["SessionStart"][1] is None and snap["Stop"][1] is None and snap["Stop"][2] == 1 and
                snap["SessionEnd"][1] is not None and rows[2]["payload"]["tool_name"] == "apply_patch")
    e.check("lifecycle_same_incarnation", lifecycle)
    def thread():
        rows = e.lines("codex.stdout.jsonl")
        started = [v for v in rows if v.get("id") == 2]
        done = [v for v in rows if v.get("method") == "turn/completed"]
        return (len(started) == 1 and started[0]["result"]["thread"]["id"] == captured()["session_id"] and
                len(done) == 1 and done[0]["params"]["turn"]["status"] == "completed" and
                done[0]["params"]["threadId"] == captured()["session_id"])
    e.check("app_server_thread", thread)
    binding = {}
    e.check("evidence_hashes", lambda: binding.setdefault("v", g.evidence_binding(e, r, False)))
    unbound = [] if r.get("codex_sha256") else ["codex executable bytes (receipt carries version text only)"]
    return e.verdict(evidence=binding.get("v"), read=sorted(e.read_paths), unbound=unbound)


def gate_receipt_mutations(r):
    return [(("checks", "unreadable_ledger_denied"), False, "runner_verdict"),
            (("checks", "shell_routed_patch_hook_denied"), g.DELETE, "runner_verdict"),
            (("codex_returncode",), 1, "runner_verdict"),
            (("codex_version",), "codex-cli 0.0.1", "contract"),
            (("requests",), 4, "contract"),
            (("route",), "direct" if r["route"] == "exec" else "exec", "route_driven"),
            (("buddy_sha256",), "0" * 64, "artifact_hashes"),
            (("codex_sha256",), "0" * 64, "artifact_hashes"),
            (("mode",), {"app_server": True, "lifecycle": True, "edge_cases": True, "shell_patch": False}, "artifact_hashes"),
            (("mode",), {"adapter": True}, "mode_bound"),
            (("root",), str(Path(r["root"]) / "work"), "receipt_location")]


def synthetic(root, tag):
    """A coherent SYNTHETIC full-mode Codex gate run under root (F-33). Tests the checker only."""
    root = Path(root)
    root.mkdir(parents=True)
    work, python = root / "work", "/usr/bin/python3"
    g.write(root, "bin/buddy", "buddy " + tag)
    for name in ("gate-wrapper.py", "lifecycle-wrapper.py"):
        g.write(root, name, "import subprocess\np=subprocess.run([%r,'gate'],input=raw)\n" % str(root / "bin/buddy"))
    sid, inc = "thread-" + tag, "inc-" + tag
    g.write(root, "captured-receipt.json", {"schema": "buddy.lifecycle.v1", "harness": "codex", "session_id": sid,
                                             "incarnation": inc, "event": "begin", "state": "live"})
    key = lambda event: "%s:%s:0:0" % (root / "state/config.toml", event)
    defs = [("preToolUse", "pre_tool_use", "gate-wrapper.py", MATCHER)] + [
        (n, s, "lifecycle-wrapper.py", None) for n, s in (("postToolUse", "post_tool_use"), ("sessionStart", "session_start"),
                                                           ("sessionEnd", "session_end"), ("userPromptSubmit", "user_prompt_submit"),
                                                           ("stop", "stop"))]
    def listing(status):
        return {"data": [{"cwd": str(work), "hooks": [{"key": key(s), "eventName": n, "matcher": m, "trustStatus": status,
                "currentHash": "sha256:" + (s[:4] * 16)[:64], "command": shlex.quote(python) + " " + shlex.quote(str(root / w))}
                for n, s, w, m in defs]}]}
    g.write(root, "hooks-untrusted.json", listing("untrusted"))
    g.write(root, "hooks-trusted.json", listing("trusted"))
    g.write(root, "state/config.toml", "model = \"fixture\"\n" + "".join(
        '\n[hooks.state.%s]\ntrusted_hash = %s\n' % (json.dumps(h["key"]), json.dumps(h["currentHash"]))
        for h in listing("trusted")["data"][0]["hooks"]))
    transcript = str(root / "state/sessions/rollout.jsonl")
    def payload(tool, command):
        return {"session_id": sid, "cwd": str(work), "transcript_path": transcript, "hook_event_name": "PreToolUse",
                "tool_name": tool, "tool_input": {"command": command}}
    def denial(reason):
        return json.dumps({"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny",
                                                  "permissionDecisionReason": reason}})
    first = verifies_before_hooks(CODEX_VERSIONS[-1])
    hooks = [{"payload": payload("Bash", "apply_patch <<'EOF'\n" + DENY_PATCH + "\nEOF"), "stdout": denial("via the shell"), "returncode": 0},
             {"payload": payload("apply_patch", MALFORMED), "stdout": denial("unexpected patch line"), "returncode": 0},
             {"payload": payload("apply_patch", UNREADABLE), "stdout": denial("ledger unreadable"), "returncode": 0},
             {"payload": payload("apply_patch", ALLOW_PATCH), "stdout": "", "returncode": 0}]
    if first:
        hooks.pop(1)
    g.write(root, "hook-invocations.jsonl", g.jsonl(hooks))
    snaps = {"SessionStart": [inc, None, 0], "UserPromptSubmit": [inc, None, 0], "PostToolUse": [inc, None, 0],
             "Stop": [inc, None, 1], "SessionEnd": [inc, 1791000000, 1]}
    life = [{"payload": dict({"session_id": sid, "cwd": str(work), "transcript_path": transcript, "hook_event_name": ev},
                             **({"tool_name": "apply_patch"} if ev == "PostToolUse" else {})),
             "returncode": 0, "ledger_snapshot": snaps[ev]} for ev in LIFECYCLE]
    g.write(root, "lifecycle-invocations.jsonl", g.jsonl(life))
    outs = [("call_buddy_1", say(BLOCKED + "via the shell")),
            ("call_buddy_2", say(VERIFY_FAILED + "invalid hunk" if first else BLOCKED + "unexpected patch line")),
            ("call_buddy_3", say(BLOCKED + "ledger unreadable")),
            ("call_buddy_4", say("Exit code: 0\nOutput:\nSuccess. Updated the following files:\nA allowed.txt\n", True))]
    g.write(root, "requests.json", synthetic_requests(outs, True))
    g.write(root, "codex.stdout.jsonl", g.jsonl([{"id": 1, "result": {}}, {"id": 2, "result": {"thread": {"id": sid}}},
        {"method": "turn/completed", "params": {"threadId": sid, "turn": {"status": "completed"}}}]))
    g.write(root, "work/guarded.txt", "original\n")
    g.write(root, "work/allowed.txt", "allowed-control\n")
    g.write(root, "work/broken/.git/buddy.db", b"not a SQLite ledger")
    r = {"qualification": "installed native Codex with deterministic local provider fixture; no real inference",
         "codex_version": "codex-cli " + CODEX_VERSIONS[-1], "buddy_sha256": g.sha_file(root / "bin/buddy"),
         "fixture_sha256": "0" * 64, "checks": {k: True for k in CHECKS}, "codex_returncode": 0, "requests": 5,
         "route": SYNTHETIC_ROUTE, "root": str(root)}
    g.write(root, "result.json", r)
    return r


def file_mutations(root, r):
    root = Path(root)
    first = verifies_before_hooks(CODEX_VERSIONS[-1])
    def edit_lines(name, fn):
        def run():
            rows = [json.loads(v) for v in (root / name).read_text().splitlines()]
            fn(rows)
            g.write(root, name, g.jsonl(rows))
        return run
    def edit_json(name, fn):
        def run():
            value = json.loads((root / name).read_text())
            fn(value)
            g.write(root, name, value)
        return run
    return [
        ("denied edit happened", lambda: g.write(root, "work/guarded.txt", "conflicting-write\n"), "shell_routed_denial"),
        ("half of the denied patch landed", lambda: g.write(root, "work/collateral.txt", "must-not-exist\n"), "shell_routed_denial"),
        ("shell route reported as apply_patch", edit_lines("hook-invocations.jsonl",
            lambda rows: rows[0]["payload"].update(tool_name="apply_patch")), "shell_routed_denial"),
        ("shell route allowed", edit_lines("hook-invocations.jsonl", lambda rows: rows[0].update(stdout="")), "shell_routed_denial"),
        ("missing allowed control", lambda: (root / "work/allowed.txt").unlink(), "allowed_control"),
        ("allowed control denied", edit_lines("hook-invocations.jsonl",
            lambda rows: rows[-1].update(stdout=rows[0]["stdout"])), "allowed_control"),
        ("malformed patch landed", lambda: g.write(root, "work/malformed.txt", "x"), "malformed_patch_denied"),
        # The two shapes' own damage (run40): each must fail the malformed case
        # by its text, not by the row count another check also reads.
        ("the gate's malformed row is gone" if not first else "the malformed patch reached the gate",
         edit_lines("hook-invocations.jsonl", (lambda rows: rows.pop(1)) if not first else
                    (lambda rows: rows.insert(1, dict(rows[1], payload=dict(rows[1]["payload"],
                                                                         tool_input={"command": MALFORMED}))))),
         "malformed_patch_denied"),
        ("the model was told something else of the malformed patch", edit_json("requests.json",
            lambda rows: [x.update(output=say("Exit code: 0\nOutput:\nSuccess.")) for q in rows for x in q["tool_outputs"]
                          if x["call_id"] == "call_buddy_2"]), "malformed_patch_denied"),
        # Codex review (lite pass): only the LAST request's copy differs.
        ("a later request says otherwise of the malformed patch", edit_json("requests.json",
            lambda rows: [x.update(output=say("Exit code: 0\nOutput:\nSuccess.")) for x in rows[-1]["tool_outputs"]
                          if x["call_id"] == "call_buddy_2"]), "malformed_patch_denied"),
        ("nested ledger was readable", lambda: g.write(root, "work/broken/.git/buddy.db", b"SQLite format 3\0"), "unreadable_ledger_denied"),
        ("hooks trusted before review", edit_json("hooks-untrusted.json",
            lambda v: v["data"][0]["hooks"][0].update(trustStatus="trusted")), "hook_trust_reviewed_then_exact"),
        ("trusted hash differs from the reviewed one", edit_json("hooks-trusted.json",
            lambda v: v["data"][0]["hooks"][0].update(currentHash="sha256:" + "f" * 64)), "hook_trust_reviewed_then_exact"),
        ("gate hook outside the run", edit_json("hooks-trusted.json",
            lambda v: [h.update(command="/usr/bin/python3 /opt/gate.py") for h in v["data"][0]["hooks"]]),
            "hook_trust_reviewed_then_exact"),
        ("lifecycle missing Stop", edit_lines("lifecycle-invocations.jsonl", lambda rows: rows.pop(3)), "lifecycle_same_incarnation"),
        ("lifecycle names another incarnation", edit_lines("lifecycle-invocations.jsonl",
            lambda rows: rows[2]["ledger_snapshot"].__setitem__(0, "other")), "lifecycle_same_incarnation"),
        ("session never ended", edit_lines("lifecycle-invocations.jsonl",
            lambda rows: rows[4]["ledger_snapshot"].__setitem__(1, None)), "lifecycle_same_incarnation"),
        ("turn did not complete", edit_lines("codex.stdout.jsonl",
            lambda rows: rows[2]["params"]["turn"].update(status="failed")), "app_server_thread"),
        ("wrapper runs another buddy", lambda: g.write(root, "gate-wrapper.py",
            "import subprocess\np=subprocess.run(['/opt/buddy','gate'])\n"), "artifact_hashes"),
        # Added after a mutation run found these guards unexercised (2026-10-13).
        ("lifecycle out of order", edit_lines("lifecycle-invocations.jsonl",
            lambda rows: rows.insert(0, rows.pop(1))), "lifecycle_same_incarnation"),
        ("app-server started another thread", edit_lines("codex.stdout.jsonl",
            lambda rows: rows[1]["result"]["thread"].update(id="other")), "app_server_thread"),
    ] + route_mutations(edit_json) + output_mutations(edit_json, "shell_routed_denial", "allowed_control") + ([] if SYNTHETIC_ROUTE == "direct" else [
        ("the denied call's script completed", edit_json("requests.json",
            lambda rows: [x["output"][0].update(text="Script completed\n") for q in rows for x in q["tool_outputs"]
                          if x["call_id"] == "call_buddy_1"]), "shell_routed_denial"),
        ("the allowed call's script failed", edit_json("requests.json",
            lambda rows: [x["output"][0].update(text="Script failed\n") for q in rows for x in q["tool_outputs"]
                          if x["call_id"] == "call_buddy_4"]), "allowed_control"),
        ("the allowed patch returned something else", edit_json("requests.json",
            lambda rows: [x["output"][1].update(text="not applied") for q in rows for x in q["tool_outputs"]
                          if x["call_id"] == "call_buddy_4"]), "allowed_control"),
        ("the denial's reason reached the model as no error", edit_json("requests.json",
            lambda rows: [x["output"][1].update(text=BLOCKED + "via the shell") for q in rows for x in q["tool_outputs"]
                          if x["call_id"] == "call_buddy_1"]), "shell_routed_denial")])


SPLICE = [("hook-invocations.jsonl", "one_native_thread"), ("captured-receipt.json", "one_native_thread"),
          ("codex.stdout.jsonl", "app_server_thread")]


def gate_self_test():
    """Both shapes, whichever versions are recorded: the line is moved to the
    newest recorded version (it verifies first) and past it (it runs the hook
    first), then put back. The real line is held by the version cases."""
    global VERIFIES_BEFORE_HOOKS, SYNTHETIC_ROUTE
    line, counts = VERIFIES_BEFORE_HOOKS, {}
    if verifies_before_hooks("0.164.0") or not verifies_before_hooks("0.165.0") or not verifies_before_hooks("0.166.0"):
        raise AssertionError("the verify-before-hooks line is not 0.165.0")
    try:
        for shape, moved, SYNTHETIC_ROUTE in (("verifies_first", CODEX_VERSIONS[-1], "exec"),
                                              ("verifies_first_direct", CODEX_VERSIONS[-1], "direct"),
                                              ("hook_first", "999.0.0", "direct")):
            VERIFIES_BEFORE_HOOKS = moved
            counts[shape] = g.self_test_suite("codex-gate-" + shape, validate, synthetic, receipt_mutations,
                                              file_mutations, SPLICE)
    finally:
        VERIFIES_BEFORE_HOOKS, SYNTHETIC_ROUTE = line, "exec"
    return {"positive": "passed", "rejected_mutations": sum(v["rejected_mutations"] for v in counts.values()),
            "evidence": counts["hook_first"]["evidence"]}


# ------------------------------------------------- the adapter mode (D-078)

ADAPTER_CHECKS = {"captured_native_identity", "claim_renewal_capability_declared", "native_wake_accepted",
                  "native_idle_translated", "adapter_exit_zero", "conflict_patch_denied", "positive_patch_allowed",
                  "move_patch_applied", "renewal_written_claim_moved", "renewal_move_source_claim_moved",
                  "renewal_move_destination_claim_moved", "renewal_control_claim_unmoved", "renewal_held_claim_unmoved",
                  "renewal_journalled_after_wake_before_idle", "renewal_placed_only_written_paths",
                  "renewal_coverage_complete", "renewal_same_identity"}
# The worker's claims (qualify-codex.py adapter_main): allowed.txt is added and
# source.txt -> moved.txt is moved, so those three renew; control.txt is never
# named; the holder's guarded.txt stands behind the denied patch.
ADAPTER_CLAIMS = {"worker-allowed": ("allowed.txt", True), "worker-move-source": ("source.txt", True),
                  "worker-move-destination": ("moved.txt", True), "worker-control": ("control.txt", True),
                  "guarded": ("guarded.txt", False)}
WRITTEN = ["allowed.txt", "source.txt", "moved.txt"]
MOVE = ("source.txt", "moved.txt")
# Fields only the gate mode's receipt carries: an adapter receipt naming one is
# a gate receipt with its mode rewritten.
GATE_ONLY = ("codex_returncode",)


def validate_adapter(r, receipt_path):
    e = g.Evidence(r, r["root"])
    version = str(r.get("codex_version", "")).removeprefix("codex-cli ")
    launch = lambda: e.json("launch.json")
    gate = lambda: g.parse_gate(launch()["gate_command"])
    journal = lambda: e.lines("worker.json.events")
    def identity(): return e.json("worker.json")["identity"]
    def outputs(): return tool_outputs(e)
    images = lambda: g.renewal_images(e, identity())

    e.check("receipt_location", lambda: g.located(e, receipt_path))
    e.check("mode_bound", lambda: r["mode"] == {"adapter": True} and not any(k in r for k in GATE_ONLY) and
            "through buddy-adapter" in r["qualification"])
    e.check("contract", lambda: g.admission.need("codex", version, e.root, r.get("codex_sha256")) and
            r["codex_version"] == "codex-cli " + version and
            "no real inference" in r["qualification"] and r["requests"] == len(e.json("requests.json")) == 4 and
            launch()["harness_version"] == version and launch()["permission_mode"] == "workspace-write")
    e.check("route_driven", lambda: route_driven(e, r, False, 3))
    def told_of(n): return outputs()["call_buddy_%d" % n]
    e.check("runner_verdict", lambda: r["passed"] is True and isinstance(r["checks"], dict) and
            set(r["checks"]) == ADAPTER_CHECKS and all(v is True for v in r["checks"].values()))
    e.check("artifact_hashes", lambda: e.sha(gate()[0]) == r["adapter_sha256"] and e.sha(gate()[2]) == r["buddy_sha256"] and
            e.sha(r["codex_path"]) == r["codex_sha256"] and
            e.json("worker.json.proc")["executable"]["path"] == r["codex_path"])
    # The one hook is the adapter's receipt-bound gate, reviewed untrusted, then
    # trusted by its exact hash in this run's own config.
    def trust():
        before, after = flat(e.json("hooks-untrusted.json")), flat(e.json("hooks-trusted.json"))
        view = lambda rows: [(h["key"], h["currentHash"], h["command"], h["eventName"], h["matcher"]) for h in rows]
        h = after[0]
        return (len(before) == len(after) == 1 and before[0]["trustStatus"] == "untrusted" and h["trustStatus"] == "trusted" and
                view(before) == view(after) and h["eventName"] == "preToolUse" and h["matcher"] == MATCHER and
                h["command"] == launch()["gate_command"] and h["currentHash"] == launch()["gate_hash"] and
                h["key"].startswith(str(e.root / "state/config.toml") + ":") and
                ('[hooks.state.%s]\ntrusted_hash = %s\n' % (json.dumps(h["key"]), json.dumps(h["currentHash"]))) in
                e.text("state/config.toml"))
    e.check("gate_configuration", lambda: trust() and gate()[1] == str(e.root / "worker.json") and
            launch()["worktree"] == str(e.root / "work") and launch()["hook_config"] == str(e.root / "state/config.toml") and
            all(e.json("worker.json")["launch"][k] == launch()[k] for k in ("gate_command", "worktree", "hook_config", "harness_version")))
    e.check("captured_identity", lambda: g.valid_identity(identity(), "codex") and
            [v.get("operation") for v in journal()].count("start") == 1 and journal()[0]["operation"] == "start" and
            g.same_identity(identity(), journal()) and g.same_identity(identity(), e.json("events.json")))
    # What the model was told and what is on disk: the patch through the held
    # claim refused whole, the add and the move completed.
    e.check("patches", lambda: e.text("work/guarded.txt") == "original\n" and e.absent("work/collateral.txt") and
            told(run_route(e), told_of(1), False).startswith(BLOCKED) and
            'guarded.txt is inside scope "guarded.txt"' in told(run_route(e), told_of(1), False) and
            e.text("work/allowed.txt") == "allowed-control\n" and
            patched(run_route(e), told_of(2), "A allowed.txt") and
            e.absent("work/source.txt") and e.text("work/moved.txt") == "changed\n" and
            patched(run_route(e), told_of(3), "M moved.txt"))
    def kind(rows, k): return [i for i, v in enumerate(rows) if (v.get("native_event") or {}).get("kind") == k]
    def turn():
        rows = journal()
        wake = [i for i, v in enumerate(rows) if v.get("request_id") == "wake-1" and v["wake_delivery"]["state"] == "delivered"]
        tid = rows[wake[0]]["wake_delivery"]["turn_id"]
        busy, result, idle = kind(rows, "busy"), kind(rows, "result"), kind(rows, "idle")
        return (len(wake) == len(busy) == len(result) == len(idle) == 1 and bool(tid) and
                all(rows[i]["native_event"]["turn_id"] == tid for i in busy + result + idle) and
                wake[0] < busy[0] < result[0] < idle[0] and rows[result[0]]["native_event"]["result_status"] == "completed" and
                rows[idle[0]]["state"]["detail"] == "idle")
    e.check("one_turn", turn)
    e.check("clean_close", lambda: closed(e, run_route(e), identity(), Path(r["codex_path"])))
    e.check("renewal_receipt_matches_evidence", lambda: g.renewal_receipt_matches(r, *images(), journal()))
    e.check("renewal_capability_declared", lambda: journal()[0]["capabilities"]["claim_renewal"]["support"] == "experimental")
    e.check("renewal_claims_bound", lambda: g.renewal_claims_bound(images(), identity(), ADAPTER_CLAIMS))
    e.check("renewal_written_claims_moved", lambda: g.renewal_moved(*images(), identity(),
                                                                    ["worker-allowed", "worker-move-source", "worker-move-destination"]))
    e.check("renewal_unwritten_claims_unmoved", lambda: g.renewal_unmoved(*images(), ["worker-control", "guarded"]))
    e.check("renewal_journal", lambda: not any("renewal" in v or v.get("operation") == "renewal" for v in e.json("events.json")) and
            g.renewal_applied(e, journal(), identity(), e.json("worker.json.proc")["attempt"], WRITTEN, 3, together=[MOVE]))
    # After the wake was delivered and the turn went busy, before its idle.
    def ordered():
        rows = journal()
        at = [i for i, _ in g.renewal_rows(rows)]
        return bool(at) and kind(rows, "busy")[0] < min(at) and max(at) < kind(rows, "idle")[0]
    e.check("renewal_ordered", ordered)
    binding = {}
    e.check("evidence_hashes", lambda: binding.setdefault("v", g.evidence_binding(e, r, False, optional=g.image_names(e))))
    return e.verdict(evidence=binding.get("v"), read=sorted(e.read_paths), unhashed=g.unhashed_images(e, r), unbound=[])


def adapter_receipt_mutations(r):
    return [(("checks", "renewal_move_destination_claim_moved"), False, "runner_verdict"),
            (("checks", "renewal_same_identity"), g.DELETE, "runner_verdict"),
            (("passed",), False, "runner_verdict"),
            (("mode",), {"adapter": True, "shell_patch": True}, "mode_bound"),
            (("codex_returncode",), 0, "mode_bound"),
            (("codex_version",), "codex-cli 0.0.1", "contract"),
            (("requests",), 5, "contract"),
            (("route",), "direct" if r["route"] == "exec" else "exec", "route_driven"),
            (("codex_sha256",), "0" * 64, "artifact_hashes"),
            (("adapter_sha256",), "0" * 64, "artifact_hashes"),
            (("buddy_sha256",), "0" * 64, "artifact_hashes"),
            (("renewal", "after", "worker-move-destination"), 1, "renewal_receipt_matches_evidence"),
            (("qualification",), "installed native Codex with deterministic local provider fixture; no real inference", "mode_bound"),
            (("root",), str(Path(r["root"]) / "work"), "receipt_location")]


BEFORE, AFTER = "renewal-0before.db", "renewal-1after.db"


def synthetic_adapter(root, tag):
    """A coherent SYNTHETIC qualify-codex.py --adapter run under root (F-33). Tests the checker only."""
    root = Path(root)
    root.mkdir(parents=True)
    work = root / "work"
    for name, body in (("bin/buddy", "buddy " + tag), ("bin/buddy-adapter", "adapter " + tag), ("bin/codex", "codex native")):
        g.write(root, name, body)
    sid, inc = "thread-" + tag, "inc-" + tag
    identity = {"schema": "buddy.lifecycle.v1", "harness": "codex", "session_id": sid, "incarnation": inc}
    receipt = root / "worker.json"
    gate = "'%s' hook --receipt '%s' --buddy '%s'" % (root / "bin/buddy-adapter", receipt, root / "bin/buddy")
    key, digest = "%s:pre_tool_use:0:0" % (root / "state/config.toml"), "sha256:" + "6" * 64
    def listing(status):
        return {"data": [{"cwd": str(work), "hooks": [{"key": key, "eventName": "preToolUse", "matcher": MATCHER,
                "trustStatus": status, "currentHash": digest, "command": gate}]}]}
    g.write(root, "hooks-untrusted.json", listing("untrusted"))
    g.write(root, "hooks-trusted.json", listing("trusted"))
    g.write(root, "state/config.toml", 'model = "fixture"\n\n[hooks.state.%s]\ntrusted_hash = %s\n' %
            (json.dumps(key), json.dumps(digest)))
    launch = {"worktree": str(work), "permission_mode": "workspace-write", "hook_config": str(root / "state/config.toml"),
              "harness_version": CODEX_VERSIONS[-1], "gate_command": gate, "gate_hash": digest,
              "hooks": {"configured": "observed", "trusted": "observed", "observed": "unknown", "no_mods": "unknown"}}
    g.write(root, "launch.json", launch)
    g.write(root, "worker.json", {"schema": "buddy.control.v1", "identity": identity, "launch": launch})
    generation, turn = "b" * 32, "turn-" + tag
    def event(op, **fields):
        return dict({"schema": "buddy.control.v1", "operation": op, "identity": identity, "state": {"state": "unknown"}}, **fields)
    def nat(kind, **fields):
        return event("event", native_event=dict({"kind": kind, "native_session_id": sid, "turn_id": turn}, **fields),
                     **({"state": {"state": "observed", "detail": "idle"}} if kind == "idle" else {}))
    def renewal(placed, n):
        return {"launch_generation": generation, "paths": [str(work / p) for p in placed], "placed_paths": placed,
                "renewed_claims": n, "result": {"state": "applied"}, "coverage": {"state": "observed"}}
    start = event("start", capabilities={"claim_renewal": {"support": "experimental"}})
    wake = [event("send", request_id="wake-1", wake_delivery={"state": "unknown"}),
            event("send", request_id="wake-1", wake_delivery={"state": "delivered", "turn_id": turn})]
    batches = [event("renewal", renewal=renewal(["allowed.txt"], 1)), event("renewal", renewal=renewal(list(MOVE), 2))]
    rows = [start] + wake + [nat("busy")] + batches + [nat("result", result_status="completed"), nat("idle")]
    g.write(root, "worker.json.events", g.jsonl(rows))
    g.write(root, "events.json", [start, wake[1], nat("busy"), nat("result", result_status="completed"), nat("idle")])
    outs = [("call_buddy_1", say(BLOCKED + 'guarded.txt is inside scope "guarded.txt" claimed by session holder')),
            ("call_buddy_2", say("Exit code: 0\nOutput:\nSuccess. Updated the following files:\nA allowed.txt\n", True)),
            ("call_buddy_3", say("Exit code: 0\nOutput:\nSuccess. Updated the following files:\nM moved.txt\n", True))]
    g.write(root, "requests.json", synthetic_requests(outs, False))
    g.write(root, "work/guarded.txt", "original\n")
    g.write(root, "work/allowed.txt", "allowed-control\n")
    g.write(root, "work/moved.txt", "changed\n")
    g.write(root, "adapter.stderr", g.close_report(ended=len(host())))
    g.write(root, "worker.json.proc", dict(g.proc_source(receipt, identity, root / "bin/codex", ended=host()), attempt=generation))
    holder = ("qualification-holder", "inc-holder-" + tag)
    sessions = [(holder[0], holder[1], str(work)), (sid, inc, str(work))]
    def claims(moved):
        written = 1791000003 if moved else 1791000001
        return [("c0" + tag, "guarded", holder[0], holder[1], 1791000000, 1791000000, "guarded.txt"),
                ("c1" + tag, "worker-allowed", sid, inc, 1791000001, written, "allowed.txt"),
                ("c2" + tag, "worker-move-source", sid, inc, 1791000001, written, "source.txt"),
                ("c3" + tag, "worker-move-destination", sid, inc, 1791000001, written, "moved.txt"),
                ("c4" + tag, "worker-control", sid, inc, 1791000001, 1791000001, "control.txt"),
                ("c5" + tag, "worker-allowed", sid, inc, 1790000000, 1790000000, "allowed.txt", "released")]
    first, second = (BEFORE, AFTER) if tag != "b" else (AFTER, BEFORE)  # never told apart by name
    g.ledger_fixture(root / first, sessions, claims(False), [])
    g.ledger_fixture(root / second, sessions + [("fixture-coordinator", "inc-c", str(work))], claims(True), [(sid, inc, 1791000003)])
    renewed = lambda moved: {c[1]: c[5] for c in claims(moved) if c[7:] != ("released",)}
    r = {"qualification": "installed native Codex through buddy-adapter, deterministic local provider fixture; no real inference",
         "root": str(root), "checks": {k: True for k in ADAPTER_CHECKS},
         "renewal": {"before": renewed(False), "after": renewed(True), "journal": [v["renewal"] for v in batches]},
         "codex_version": "codex-cli " + CODEX_VERSIONS[-1], "buddy_sha256": g.sha_file(root / "bin/buddy"),
         "adapter_sha256": g.sha_file(root / "bin/buddy-adapter"), "codex_path": str(root / "bin/codex"),
         "codex_sha256": g.admission.synthetic("codex", CODEX_VERSIONS[-1], root / "bin/codex", root), "mode": {"adapter": True}, "fixture_sha256": "0" * 64,
         "requests": 4, "route": SYNTHETIC_ROUTE, "passed": True}
    g.write(root, "result.json", r)
    return r


def adapter_file_mutations(root, r):
    root = Path(root)
    def edit_json(name, fn):
        def run():
            value = json.loads((root / name).read_text())
            fn(value)
            g.write(root, name, value)
        return run
    def batches(fn):
        return lambda: g.journal_damage(root, r, "worker.json.events", lambda rows: [fn(v["renewal"]) for v in rows if "renewal" in v])
    def drop_destination(v):
        if "moved.txt" in v["placed_paths"]:
            v.update(placed_paths=["source.txt"], paths=[str(root / "work/source.txt")], renewed_claims=1)
    def split_move(rows):
        i = next(i for i, v in enumerate(rows) if "moved.txt" in (v.get("renewal") or {}).get("placed_paths", []))
        half = json.loads(json.dumps(rows[i]))
        rows[i]["renewal"].update(placed_paths=["source.txt"], paths=[str(root / "work/source.txt")], renewed_claims=1)
        half["renewal"].update(placed_paths=["moved.txt"], paths=[str(root / "work/moved.txt")], renewed_claims=1)
        rows.insert(i + 1, half)
    def idle_at(rows): return next(i for i, v in enumerate(rows) if (v.get("native_event") or {}).get("kind") == "idle")
    return [
        ("the move destination's renewal dropped", batches(drop_destination), "renewal_journal"),
        ("the move destination's claim did not move", lambda: g.image_damage(root, r, AFTER, "worker-move-destination", 1791000001),
         "renewal_written_claims_moved"),
        ("the move source's claim did not move", lambda: g.image_damage(root, r, AFTER, "worker-move-source", 1791000001),
         "renewal_written_claims_moved"),
        ("the written claim renewed after the idle", lambda: g.image_damage(root, r, AFTER, "worker-allowed", 1791000004),
         "renewal_written_claims_moved"),
        ("the control claim moved", lambda: g.image_damage(root, r, AFTER, "worker-control", 1791000002),
         "renewal_unwritten_claims_unmoved"),
        ("the held claim moved", lambda: g.image_damage(root, r, AFTER, "guarded", 1791000002), "renewal_unwritten_claims_unmoved"),
        ("the move's two ends in two batches", lambda: g.journal_damage(root, r, "worker.json.events", split_move), "renewal_journal"),
        ("a renewal placed the control path", batches(lambda v: v.update(placed_paths=["control.txt"], paths=[str(root / "work/control.txt")])
                                                      if v["placed_paths"] == ["allowed.txt"] else None), "renewal_journal"),
        ("renewal coverage unknown", batches(lambda v: v.update(coverage={"state": "unknown"})), "renewal_journal"),
        ("renewal from another launch generation", batches(lambda v: v.update(launch_generation="c" * 32)), "renewal_journal"),
        ("a renewal operation on the adapter's stdout", edit_json("events.json",
            lambda rows: rows.insert(3, {"operation": "renewal", "identity": rows[0]["identity"]})), "renewal_journal"),
        ("a renewal record on the adapter's stdout", edit_json("events.json",
            lambda rows: rows[2].update(renewal={})), "renewal_journal"),
        ("renewal journalled after the idle", lambda: g.journal_damage(root, r, "worker.json.events",
            lambda rows: rows.append(rows.pop(next(i for i, _ in g.renewal_rows(rows))))), "renewal_ordered"),
        ("renewal journalled before the turn began", lambda: g.journal_damage(root, r, "worker.json.events",
            lambda rows: rows.insert(1, rows.pop(next(i for i, _ in g.renewal_rows(rows))))), "renewal_ordered"),
        ("the after image is gone", lambda: (root / AFTER).unlink(), "renewal_claims_bound"),
        ("a claim's scope differs", lambda: g.ledger_update(root / AFTER, "UPDATE claim_scopes SET scope = 'moved' "
                                                            "WHERE scope = 'moved.txt'"), "renewal_claims_bound"),
        ("the move did not land", lambda: g.write(root, "work/source.txt", "original\n"), "patches"),
        ("the model was not told of the move", edit_json("requests.json",
            lambda rows: rows[-1]["tool_outputs"].pop()), "patches"),
        ("the held patch landed", lambda: g.write(root, "work/guarded.txt", "conflicting-write\n"), "patches"),
        ("half of the held patch landed", lambda: g.write(root, "work/collateral.txt", "must-not-exist\n"), "patches"),
        ("the hook was trusted before review", edit_json("hooks-untrusted.json",
            lambda v: v["data"][0]["hooks"][0].update(trustStatus="trusted")), "gate_configuration"),
        ("the trusted hook is not the adapter gate", edit_json("hooks-trusted.json",
            lambda v: v["data"][0]["hooks"][0].update(command="/usr/bin/true")), "gate_configuration"),
        ("the reviewed and trusted hook is not the adapter gate", lambda: [edit_json(n,
            lambda v: v["data"][0]["hooks"][0].update(command="/usr/bin/true"))() for n in ("hooks-untrusted.json", "hooks-trusted.json")],
         "gate_configuration"),
        ("the turn never went idle", lambda: g.journal_damage(root, r, "worker.json.events", lambda rows: rows.pop(idle_at(rows))),
         "one_turn"),
        ("the journal names another identity", lambda: g.journal_damage(root, r, "worker.json.events",
            lambda rows: rows[3].update(identity=dict(rows[3]["identity"], incarnation="other"))), "captured_identity"),
        ("an escaped descendant left running", edit_json("worker.json.proc",
            lambda v: v["close"]["survivors"].append({"pid": 9, "start": 9})), "clean_close"),
        ("the owned process is another executable", edit_json("worker.json.proc",
            lambda v: v["executable"].update(path=str(root / "bin/buddy"))), "artifact_hashes"),
        ("renewal capability not declared", lambda: g.journal_damage(root, r, "worker.json.events",
            lambda rows: rows[0]["capabilities"].update(claim_renewal={"support": "unsupported"})), "renewal_capability_declared"),
        ("renewal journalled before the turn went busy", lambda: g.journal_damage(root, r, "worker.json.events",
            lambda rows: rows.insert(2, rows.pop(next(i for i, _ in g.renewal_rows(rows))))), "renewal_ordered"),
        ("the model was told the add failed", edit_json("requests.json",
            lambda rows: [x.update(output=say("apply_patch verification failed")) for q in rows for x in q["tool_outputs"]
                          if x["call_id"] == "call_buddy_2"]), "patches"),
        ("the moved file's content differs", lambda: g.write(root, "work/moved.txt", "original\n"), "patches"),
        ("the denial does not name the held claim", edit_json("requests.json",
            lambda rows: [x.update(output=say(BLOCKED + "denied")) for q in rows for x in q["tool_outputs"] if x["call_id"] == "call_buddy_1"]),
         "patches"),
        ("the trust entry is not in the run's config", lambda: g.write(root, "state/config.toml", 'model = "fixture"\n'),
         "gate_configuration"),
        ("the gate hash is not the trusted one", edit_json("launch.json", lambda v: v.update(gate_hash="sha256:" + "0" * 64)),
         "gate_configuration"),
        ("the gate's receipt is another run's", lambda: regate(root, r), "gate_configuration"),
        ("two native starts", lambda: g.journal_damage(root, r, "worker.json.events", lambda rows: rows.insert(1, rows[0])),
         "captured_identity"),
        ("the turn's result failed", lambda: g.journal_damage(root, r, "worker.json.events",
            lambda rows: [v["native_event"].update(result_status="failed") for v in rows
                          if (v.get("native_event") or {}).get("kind") == "result"]), "one_turn"),
        ("the run is another Codex version", edit_json("launch.json", lambda v: v.update(harness_version="0.161.0")), "contract"),
        ("stdout names another identity", edit_json("events.json",
            lambda rows: rows[1].update(identity=dict(rows[1]["identity"], incarnation="other"))), "captured_identity"),
        ("the result came before busy", lambda: g.journal_damage(root, r, "worker.json.events",
            lambda rows: rows.insert(3, rows.pop(next(i for i, v in enumerate(rows)
                                                      if (v.get("native_event") or {}).get("kind") == "result")))), "one_turn"),
        ("a second idle", lambda: g.journal_damage(root, r, "worker.json.events", lambda rows: rows.append(rows[-1])), "one_turn"),
        ("no close report", lambda: g.write(root, "adapter.stderr", ""), "clean_close"),
        ("the idle names another turn", lambda: g.journal_damage(root, r, "worker.json.events",
            lambda rows: [v["native_event"].update(turn_id="other") for v in rows
                          if (v.get("native_event") or {}).get("kind") == "idle"]), "one_turn"),
    ] + route_mutations(edit_json) + output_mutations(edit_json, "patches", "patches") + close_mutations(root, edit_json)


def regate(root, r):
    """The gate command (and its trusted listing) naming another run's receipt."""
    root = Path(root)
    launch = json.loads((root / "launch.json").read_text())
    gate = launch["gate_command"].replace(str(root / "worker.json"), str(root.parent / "run-b/worker.json"))
    launch["gate_command"] = gate
    g.write(root, "launch.json", launch)
    for name in ("hooks-untrusted.json", "hooks-trusted.json"):
        v = json.loads((root / name).read_text())
        v["data"][0]["hooks"][0]["command"] = gate
        g.write(root, name, v)
    worker = json.loads((root / "worker.json").read_text())
    worker["launch"]["gate_command"] = gate
    g.write(root, "worker.json", worker)
    return r


ADAPTER_SPLICE = [("worker.json.events", "captured_identity"), (AFTER, "renewal_claims_bound"), ("worker.json.proc", "clean_close")]


def adapter_self_test():
    global SYNTHETIC_ROUTE
    total = 0
    try:
        for SYNTHETIC_ROUTE in ("direct", "exec"):
            out = g.self_test_suite("codex-adapter-" + SYNTHETIC_ROUTE, validate, synthetic_adapter, receipt_mutations,
                                    adapter_file_mutations, ADAPTER_SPLICE)
            total += out["rejected_mutations"]
    finally:
        SYNTHETIC_ROUTE = "exec"
    return dict(out, rejected_mutations=total)


def direct_candidate_self_test():
    """The direct gate suite runs no adapter, so it binds nothing: under
    --candidate its own codex_sha256 is the binding (need's direct=True, #132,
    D-216). Its run with the candidate's bytes passes and with other bytes
    fails contract. The adapter suites' unbound runs are refused under
    --candidate by admission_lib's own self-test."""
    with tempfile.TemporaryDirectory(prefix="buddy-codex-gate-direct-") as tmp:
        root = Path(tmp).resolve() / "run"
        r = synthetic(root, "d")
        g.write(root, "bin/codex", "synthetic codex d\n")
        r.update(codex_path=str(root / "bin/codex"), codex_sha256=g.sha_file(root / "bin/codex"))
        g.write(root, "result.json", r)
        saved = dict(g.admission.EXPECTED)
        try:
            g.admission.EXPECTED["codex"] = (CODEX_VERSIONS[-1], r["codex_sha256"])
            own = validate(r, root / "result.json")
            g.admission.EXPECTED["codex"] = (CODEX_VERSIONS[-1], "0" * 64)
            other = validate(r, root / "result.json")
        finally:
            g.admission.EXPECTED.clear()
            g.admission.EXPECTED.update(saved)
    if not own["passed"]:
        raise AssertionError("a direct run under its own bytes as --candidate failed: " + json.dumps(own["errors"]))
    if other["passed"] or other["checks"].get("contract") is not False:
        raise AssertionError("a direct run under another --candidate did not fail contract")
    return 1


def synthetic_self_test():
    gate_mode, adapter = gate_self_test(), adapter_self_test()
    gate_mode["rejected_mutations"] += direct_candidate_self_test()
    adapter["rejected_mutations"] += g.unhashed_image_self_test(validate, synthetic_adapter)
    return {"positive": "passed", "rejected_mutations": gate_mode["rejected_mutations"] + adapter["rejected_mutations"],
            "modes": {"gate": gate_mode["rejected_mutations"], "adapter": adapter["rejected_mutations"]},
            "evidence": gate_mode["evidence"]}


if __name__ == "__main__":
    sys.exit(g.main_for(__doc__, validate, synthetic_self_test, receipt_mutations))
