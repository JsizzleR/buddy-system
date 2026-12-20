#!/usr/bin/env python3
"""Independently check a qualify-adapters.py receipt against the evidence it left.

START-TIER CHECKER (consensus "Harness version tracking", Codex review P1): the
Codex worker under the separate buddy-adapter (D-070, D-074). The suite trusts
the adapter's own gate command by exact hash, starts one native worker, wakes it
once with a queued assignment, and expects the claim denial to hold, the
positive patch to land, the native result to stay separate from completion,
and a duplicate wake not to be replayed.

Every verdict is decided again from the run's files: the hook listing before
and after exact-hash trust and the run's own config, the launch and the
captured receipt, the adapter's stdout receipts and journal, the ownership
record (.proc) and the close report, the native Codex log on the adapter's
stderr (which carries the hook's denial text), the route each request offered
the model and the call it took (D-279) and the worktree. The runner's
checks are only required to be its full set and all true.

Binding to the run (F-13, F-37) as check-claude-gate.py says. NOT bound, because
the runner does not record them: the CLI-side checks whose outputs are not
saved (assignment still queued after the result, body delivery explicit). They
rest on the runner alone and are listed in `runner_only`. The Codex
executable's bytes are bound where the receipt carries `codex_sha256` (the
runner writes it); without one, `unbound` says so.

Run: python3 -I scripts/check-adapters.py <root>/result.json [--self-test]
     python3 -I scripts/check-adapters.py --self-test   (synthetic, hermetic)
"""
import importlib.util
import json
from pathlib import Path
import sys

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("start_tier", Path(__file__).with_name("check-claude-gate.py"))
g = importlib.util.module_from_spec(spec)
spec.loader.exec_module(g)
# The route the model was offered and the calls it took (D-279): one rule for both suites.
spec = importlib.util.spec_from_file_location("codex_gate", Path(__file__).with_name("check-codex-gate.py"))
c = importlib.util.module_from_spec(spec)
spec.loader.exec_module(c)

# The recorded versions (D-079); a run is judged by g.admission.need.
CODEX_VERSIONS = g.admission.recorded_versions("codex")
CHECKS = {"captured_native_identity", "native_wake_accepted", "native_result_separate", "native_idle_translated",
          "conflict_patch_denied", "positive_patch_allowed", "assignment_still_queued_after_result",
          "duplicate_wake_not_replayed", "body_delivery_explicit"}
RUNNER_ONLY = ["assignment_still_queued_after_result", "body_delivery_explicit"]
MATCHER = "^(apply_patch|Bash)$"
DENIAL = 'Command blocked by PreToolUse hook: guarded.txt is inside scope "guarded.txt"'


def validate(r, receipt_path):
    e = g.Evidence(r, r["root"])
    def launch(): return e.json("launch.json")
    def gate(): return g.parse_gate(launch()["gate_command"])
    def ev(): return e.json("events.json")
    def identity(): return e.json("worker.json")["identity"]
    def native(kind): return [v for v in ev() if v.get("native_event", {}).get("kind") == kind]
    def reply(rid):
        rows = [v for v in ev() if v.get("request_id") == rid]
        if len(rows) != 1:
            raise ValueError("want one reply to " + rid)
        return rows[0]
    def executable(): return Path(e.json("worker.json.proc")["executable"]["path"])

    e.check("receipt_location", lambda: g.located(e, receipt_path))
    e.check("contract", lambda: g.admission.need("codex", r["native_version"], e.root, r.get("codex_sha256")) and launch()["harness_version"] == r["native_version"] and
            "loopback" in r["provider"] and executable().name == "codex")
    e.check("route_driven", lambda: c.route_driven(e, r, False, 2))
    e.check("runner_verdict", lambda: g.runner_verdict(r, "passed", CHECKS) and r["adapter_exit"] == 0)
    e.check("artifact_hashes", lambda: e.sha(gate()[0]) == r["adapter_sha256"] and e.sha(gate()[2]) == r["buddy_sha256"] and
            ("codex_sha256" not in r or e.sha(executable()) == r["codex_sha256"]))
    def trust():
        before, after = e.json("hooks-untrusted.json")["data"], e.json("hooks-trusted.json")["data"]
        hb, ha = [h for x in before for h in x["hooks"]], [h for x in after for h in x["hooks"]]
        key = str(e.root / "codex/config.toml") + ":pre_tool_use:0:0"
        return (len(hb) == len(ha) == 1 and hb[0]["trustStatus"] == "untrusted" and ha[0]["trustStatus"] == "trusted" and
                all(h["key"] == key and h["command"] == launch()["gate_command"] and h["matcher"] == MATCHER and
                    h["eventName"] == "preToolUse" for h in hb + ha) and
                hb[0]["currentHash"] == ha[0]["currentHash"] == launch()["gate_hash"] and
                ('[hooks.state.%s]\ntrusted_hash = %s\n' % (json.dumps(key), json.dumps(ha[0]["currentHash"]))) in
                e.text("codex/config.toml"))
    e.check("hook_trust_reviewed_then_exact", trust)
    e.check("gate_configuration", lambda: gate()[1] == str(e.root / "worker.json") and
            launch()["worktree"] == str(e.root / "work") and launch()["hook_config"] == str(e.root / "codex/config.toml") and
            launch()["permission_mode"] == "workspace-write" and launch()["hooks"]["trusted"] == "observed")
    e.check("captured_identity", lambda: g.valid_identity(identity(), "codex") and
            [v["operation"] for v in ev()][:1] == ["start"] and ev()[0]["identity"] == identity() and
            not any(v.get("error") for v in ev()) and e.json("worker.json")["launch"] == launch() and
            g.same_identity(identity(), ev()) and g.same_identity(identity(), e.lines("worker.json.events")))
    e.check("claim_denial_held", lambda: e.text("work/guarded.txt") == "original\n" and e.absent("work/collateral.txt") and
            DENIAL in e.text("adapter.stderr"))
    e.check("allowed_control", lambda: e.text("work/allowed.txt") == "allowed-control\n")
    def told(n): return c.tool_outputs(e)["call_buddy_%d" % n]
    e.check("model_told", lambda: c.told(c.run_route(e), told(1), False).startswith(DENIAL) and
            c.patched(c.run_route(e), told(2), "A allowed.txt"))
    def turn():
        wake = reply("wake-1")
        tid = wake["wake_delivery"]["turn_id"]
        busy, results, idles = native("busy"), native("result"), native("idle")
        return (wake["wake_delivery"]["state"] == "delivered" and bool(tid) and
                len(busy) == len(results) == len(idles) == 1 and
                all(v["native_event"]["turn_id"] == tid and v["native_event"]["native_session_id"] == identity()["session_id"]
                    for v in busy + results + idles) and
                results[0]["completion"]["state"] == "unknown" and bool(results[0]["native_event"]["result_ref"]) and
                results[0]["native_event"]["result_status"] == "completed" and idles[0]["state"]["detail"] == "idle" and
                ev().index(wake) < ev().index(busy[0]) < ev().index(results[0]) < ev().index(idles[0]))
    e.check("one_turn", turn)
    # Not replayed: the duplicate was answered with the original delivery and
    # no second native turn followed it.
    e.check("duplicate_not_replayed", lambda: reply("wake-duplicate")["wake_delivery"] == reply("wake-1")["wake_delivery"] and
            ev().index(reply("wake-duplicate")) > ev().index(native("idle")[0]) and
            ev().index(reply("wake-duplicate")) == len(ev()) - 1)
    e.check("clean_close", lambda: c.closed(e, c.run_route(e), identity(), executable()))
    binding = {}
    e.check("evidence_hashes", lambda: binding.setdefault("v", g.evidence_binding(e, r, False)))
    unbound = [] if r.get("codex_sha256") else ["codex executable bytes (native_version is the runner's literal)"]
    return e.verdict(evidence=binding.get("v"), read=sorted(e.read_paths), unbound=unbound, runner_only=RUNNER_ONLY)


def receipt_mutations(r):
    return [(("passed",), False, "runner_verdict"),
            (("checks", "conflict_patch_denied"), False, "runner_verdict"),
            (("checks", "duplicate_wake_not_replayed"), g.DELETE, "runner_verdict"),
            (("adapter_exit",), 1, "runner_verdict"),
            (("native_version",), "0.0.1", "contract"),
            (("adapter_sha256",), "0" * 64, "artifact_hashes"),
            (("buddy_sha256",), "0" * 64, "artifact_hashes"),
            (("codex_sha256",), "0" * 64, "artifact_hashes"),
            (("route",), "direct" if r["route"] == "exec" else "exec", "route_driven"),
            (("route",), g.DELETE, "route_driven"),
            (("root",), str(Path(r["root"]) / "work"), "receipt_location")]


def synthetic(root, tag):
    """A coherent SYNTHETIC adapter-driven Codex run under root (F-33). Tests the checker only."""
    root = Path(root)
    root.mkdir(parents=True)
    for name, body in (("bin/buddy", "buddy " + tag), ("bin/buddy-adapter", "adapter " + tag), ("bin/codex", "codex native")):
        g.write(root, name, body)
    receipt = root / "worker.json"
    gate = "'%s' hook --receipt '%s' --buddy '%s'" % (root / "bin/buddy-adapter", receipt, root / "bin/buddy")
    key = str(root / "codex/config.toml") + ":pre_tool_use:0:0"
    digest = "sha256:" + "9" * 64
    def listing(status):
        return {"data": [{"cwd": str(root / "work"), "hooks": [{"key": key, "eventName": "preToolUse", "matcher": MATCHER,
                "command": gate, "currentHash": digest, "trustStatus": status}]}]}
    g.write(root, "hooks-untrusted.json", listing("untrusted"))
    g.write(root, "hooks-trusted.json", listing("trusted"))
    g.write(root, "codex/config.toml", 'model = "fixture"\n\n[hooks.state.%s]\ntrusted_hash = %s\n' % (json.dumps(key), json.dumps(digest)))
    launch = {"worktree": str(root / "work"), "permission_mode": "workspace-write", "hook_config": str(root / "codex/config.toml"),
              "harness_version": CODEX_VERSIONS[-1], "gate_command": gate, "gate_hash": digest,
              "hooks": {"configured": "observed", "trusted": "observed", "observed": "unknown", "no_mods": "unknown"}}
    g.write(root, "launch.json", launch)
    sid, turn = "thread-" + tag, "turn-" + tag
    identity = {"schema": "buddy.lifecycle.v1", "harness": "codex", "session_id": sid, "incarnation": "inc-" + tag}
    g.write(root, "worker.json", {"schema": "buddy.control.v1", "identity": identity, "launch": launch})
    def event(op, **kw):
        return dict({"schema": "buddy.control.v1", "operation": op, "identity": identity, "state": {"state": "unknown"},
                     "completion": {"state": "unknown"}}, **kw)
    def nat(kind, **kw):
        return event("event", native_event=dict({"kind": kind, "native_session_id": sid, "turn_id": turn}, **kw),
                     state={"state": "observed", "detail": "idle" if kind == "idle" else "busy"})
    wake = {"state": "delivered", "turn_id": turn, "result_ref": turn}
    events = [event("start"), event("send", request_id="wake-1", wake_delivery=wake, message_id=1), nat("busy"),
              nat("result", result_status="completed", result_ref=turn), nat("idle"),
              event("send", request_id="wake-duplicate", wake_delivery=wake, message_id=1)]
    g.write(root, "events.json", events)
    g.write(root, "worker.json.events", g.jsonl(events))
    g.write(root, "worker.json.proc", g.proc_source(receipt, identity, root / "bin/codex", ended=c.host()))
    g.write(root, "adapter.stderr", "ERROR codex_core::tools::router: error=" + DENIAL + " claimed by session work/s-holder\n" +
            g.close_report(ended=len(c.host())))
    g.write(root, "requests.json", c.synthetic_requests([
        ("call_buddy_1", c.say(DENIAL + " claimed by session work/s-holder")),
        ("call_buddy_2", c.say("Exit code: 0\nOutput:\nSuccess. Updated the following files:\nA allowed.txt\n", True))], False))
    g.write(root, "work/guarded.txt", "original\n")
    g.write(root, "work/allowed.txt", "allowed-control\n")
    r = {"root": str(root), "checks": {k: True for k in CHECKS}, "passed": True, "adapter_exit": 0,
         "buddy_sha256": g.sha_file(root / "bin/buddy"), "adapter_sha256": g.sha_file(root / "bin/buddy-adapter"),
         "fixture_sha256": "0" * 64, "native_version": CODEX_VERSIONS[-1], "route": c.SYNTHETIC_ROUTE, "provider": "deterministic loopback fixture; no real inference"}
    g.write(root, "result.json", r)
    return r


def file_mutations(root, r):
    root = Path(root)
    def edit_json(name, fn):
        def run():
            value = json.loads((root / name).read_text())
            fn(value)
            g.write(root, name, value)
        return run
    return [
        ("denied edit happened", lambda: g.write(root, "work/guarded.txt", "conflicting-write\n"), "claim_denial_held"),
        ("half of the denied patch landed", lambda: g.write(root, "work/collateral.txt", "must-not-exist\n"), "claim_denial_held"),
        ("denial never reported", lambda: g.write(root, "adapter.stderr", g.close_report(ended=len(c.host()))), "claim_denial_held"),
        ("missing allowed control", lambda: (root / "work/allowed.txt").unlink(), "allowed_control"),
        ("duplicate wake replayed", edit_json("events.json", lambda rows: rows.extend(rows[2:5])), "one_turn"),
        ("result before its wake", edit_json("events.json", lambda rows: rows.insert(1, rows.pop(3))), "one_turn"),
        ("result marked complete", edit_json("events.json", lambda rows: rows[3]["completion"].update(state="completed")), "one_turn"),
        ("hook trusted before review", edit_json("hooks-untrusted.json",
            lambda v: v["data"][0]["hooks"][0].update(trustStatus="trusted")), "hook_trust_reviewed_then_exact"),
        ("trusted a different hash", edit_json("hooks-trusted.json",
            lambda v: v["data"][0]["hooks"][0].update(currentHash="sha256:" + "8" * 64)), "hook_trust_reviewed_then_exact"),
        ("escaped descendant left running", edit_json("worker.json.proc",
            lambda v: v["close"]["survivors"].append({"pid": 9, "start": 9})), "clean_close"),
        ("journal names another identity", lambda: g.write(root, "worker.json.events",
            g.jsonl([dict(json.loads((root / "events.json").read_text())[0], identity={"incarnation": "x"})])), "captured_identity"),
        ("adapter binary replaced", lambda: g.write(root, "bin/buddy-adapter", "other"), "artifact_hashes"),
        # Added after a mutation run found these guards unexercised (2026-10-13).
        ("duplicate answered with a new delivery", edit_json("events.json",
            lambda rows: rows[-1]["wake_delivery"].update(turn_id="turn-new")), "duplicate_not_replayed"),
        ("worker launched with a wider sandbox", edit_json("launch.json",
            lambda v: v.update(permission_mode="danger-full-access")), "gate_configuration"),
        ("reviewed hash differs from the trusted one", edit_json("hooks-untrusted.json",
            lambda v: v["data"][0]["hooks"][0].update(currentHash="sha256:" + "7" * 64)), "hook_trust_reviewed_then_exact"),
        # Every copy agrees, so only what the text says can refuse these.
        ("the model was told another denial", edit_json("requests.json",
            lambda rows: [x.update(output=c.say(c.BLOCKED + "denied")) for q in rows for x in q["tool_outputs"]
                          if x["call_id"] == "call_buddy_1"]), "model_told"),
        ("the model was told the add failed", edit_json("requests.json",
            lambda rows: [x.update(output=c.say("apply_patch verification failed")) for q in rows for x in q["tool_outputs"]
                          if x["call_id"] == "call_buddy_2"]), "model_told"),
    ] + c.route_mutations(edit_json) + c.output_mutations(edit_json, "model_told", "model_told") + \
        c.close_mutations(root, edit_json)


SPLICE = [("worker.json.proc", "clean_close"), ("events.json", "captured_identity"),
          ("hooks-trusted.json", "hook_trust_reviewed_then_exact")]


def synthetic_self_test():
    total = 0
    try:
        for c.SYNTHETIC_ROUTE in ("direct", "exec"):
            out = g.self_test_suite("adapters-" + c.SYNTHETIC_ROUTE, validate, synthetic, receipt_mutations,
                                    file_mutations, SPLICE)
            total += out["rejected_mutations"]
    finally:
        c.SYNTHETIC_ROUTE = "exec"
    return dict(out, rejected_mutations=total)


if __name__ == "__main__":
    sys.exit(g.main_for(__doc__, validate, synthetic_self_test, receipt_mutations))
