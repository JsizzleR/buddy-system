#!/usr/bin/env python3
"""Validate interrupted-compaction evidence without launching native processes.

Read original wire frames, durable journals and immutable ledger copies. The
runner's success flags and a missing completion event are never sufficient.
"""
import argparse
import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import sys
import tempfile

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("interrupted_compaction_evidence", Path(__file__).with_name("check-mixed-fleet.py"))
base = importlib.util.module_from_spec(spec)
spec.loader.exec_module(base)
spec = importlib.util.spec_from_file_location("codex_reconcile_boundary", Path(__file__).with_name("check-interrupted.py"))
reconcile_checks = importlib.util.module_from_spec(spec)
spec.loader.exec_module(reconcile_checks)
ROLE, STATE = "coordinator", "coordinator-state/"
MODES = ("cancel", "active_crash", "lost_completion")
STAGES = ("before_compact", "after_fault", "after_resume", "after_reconcile", "after_fresh")


def evidence_paths(r):
    return [r[k] for k in (*STAGES, "ledger")] + [STATE + p for p in (
        "identity.json", "identity.json.events", "native-observations.jsonl", "launch.json",
        "fixture-compact-taken.json", "fixture-compact-reply.json", "fixture-history-taken.json", "fixture-history-reply.json"
    )] + [ROLE + "-provider.json", ROLE + "/.fixture/old-inbox.json", ROLE + "/.fixture/old-delivered.json"]


def validate_case(r):
    e = base.Evidence(r)
    def lines(path):
        return [json.loads(x) for x in e.path(path).read_text().splitlines()]
    def journal():
        return lines(STATE + "identity.json.events")
    def wire():
        return lines(STATE + "native-observations.jsonl")
    def frames(kind):
        return [v["frame"] for v in wire() if v["type"] == kind]
    def events():
        return r["restart"]["before"]["events"] + r["sessions"][ROLE]["events"]
    def pair():
        return e.pair(ROLE)
    def mid():
        return r["approval"]["queue"]["delivery"]["message_id"]
    def turn():
        return r["compaction"]["started"]["native_event"]["turn_id"]
    def native_items(phase):
        return [v for v in frames("native_frame") if v.get("method") == "item/" + phase and
                v["params"].get("item", {}).get("type") == "contextCompaction"]
    def native_results():
        return [v for v in frames("native_frame") if v.get("method") == "turn/completed" and v["params"]["turn"]["id"] == turn()]
    e.check("schema_provider", lambda: r["schema"] == "buddy.interrupted-compaction.v1" and r["mode"] in MODES and
        r["provider"] == "deterministic-loopback" and set(r["sessions"]) == {ROLE} and
        base.admitted_native("codex", r["sessions"][ROLE]["native_version"], e.root, r["sessions"][ROLE].get("native_sha256")))
    e.check("artifact_hashes", lambda: all(hashlib.sha256(e.path(path).read_bytes()).hexdigest() == r[key]
        for path, key in (("source-manifest.json", "source_manifest_sha256"), ("bin/buddy", "buddy_sha256"), ("bin/buddy-adapter", "adapter_sha256"))))
    e.check("original_evidence_hashes", lambda: all(hashlib.sha256(e.path(path).read_bytes()).hexdigest() ==
        r["evidence_sha256"][str(e.path(path).relative_to(e.root))] for path in evidence_paths(r)))
    e.check("one_compact_no_retry", lambda: [v for v in frames("fixture_frame") if v.get("method") == "thread/compact/start"] ==
        [r["compaction"]["request"]] and r["compaction"]["request"] ==
        {"id": "fixture-compact", "method": "thread/compact/start", "params": {"threadId": pair()[0]}} and
        r["compaction"]["reply"] == {"id": "fixture-compact", "result": {}} and r["compaction"]["reply"] in frames("native_frame") and
        not any(v.get("method") == "thread/compact/start" for v in frames("adapter_frame")))
    def started():
        obs = r["compaction"]["started"]["native_event"]
        native = native_items("started")
        return (len(native) == 1 and native[0]["params"]["threadId"] == pair()[0] == obs["native_session_id"] and
            native[0]["params"]["turnId"] == turn() and bool(turn()) and bool(obs["item_id"]) and
            base.compact_item(native[0]["params"]["item"], obs["item_id"]) and
            obs["kind"] == "compaction_started" and not obs.get("result_status") and not obs.get("result_ref") and
            r["compaction"]["started"] in journal() and r["compaction"]["started"] in events())
    e.check("native_item_started", started)
    e.check("observation_not_completion", lambda: all(r["compaction"]["started"][k]["state"] == "unknown"
        for k in ("completion", "acknowledgment", "body_delivery")) and
        not any(v.get("native_event", {}).get("kind") == "compaction_completed" for v in journal()))
    def fault():
        results, completed = native_results(), native_items("completed")
        if r["mode"] == "cancel":
            request = r["fault"]["interrupt"]
            return (r["fault"]["provider_barrier"] is True and r["fault"]["response_released_at_fault"] is False and
                bool(r["fault"]["wrong_interrupt"]["error"]) and request["state"]["state"] == "unknown" and
                not request.get("error") and len(results) == 1 and not completed and
                results[0]["params"]["threadId"] == pair()[0] and results[0]["params"]["turn"]["status"] == "interrupted" and
                r["fault"]["result"]["native_event"]["result_status"] == "interrupted" and
                r["fault"]["result"]["native_event"]["turn_id"] == r["fault"]["idle"]["native_event"]["turn_id"] == turn() and
                all(r["fault"][k] in journal() and r["fault"][k] in events() for k in ("interrupt", "result", "idle")) and
                [v["params"] for v in frames("adapter_frame") if v.get("method") == "turn/interrupt"] ==
                [{"threadId": pair()[0], "turnId": turn()}])
        if r["mode"] == "active_crash":
            return (r["fault"]["provider_barrier"] is True and r["fault"]["response_released_at_fault"] is False and not results and not completed)
        return (len(results) == len(completed) == 1 and results[0] == r["fault"]["dropped_result"] and
            completed[0] == r["fault"]["dropped_item"] and results[0]["params"]["threadId"] == pair()[0] and
            results[0]["params"]["turn"]["status"] == "completed" and
            completed[0]["params"]["threadId"] == pair()[0] and completed[0]["params"]["turnId"] == turn() and
            base.compact_item(completed[0]["params"]["item"], native_items("started")[0]["params"]["item"]["id"]) and
            frames("dropped_frame") == [completed[0], results[0]] and
            # Each kept copy itself: Python reads true as 1 and 2.0 as 2.
            all(base.compact_item(v["params"]["item"], native_items("started")[0]["params"]["item"]["id"])
                for v in (r["fault"]["dropped_item"], frames("dropped_frame")[0])))
    e.check("exact_fault_observed", fault)
    e.check("fault_not_provider_failure", lambda: not json.loads(e.path(ROLE + "-provider.json").read_text())["errors"] and
        all(v["error_type"] == "connection_closed" for v in r["fault"].get("provider_errors", [])) and
        r["compaction"]["script"]["step_count"] == 0 and not r["compaction"]["script"]["results"])
    e.check("no_invented_compaction_result", lambda: r["mode"] == "cancel" or not any(
        v.get("native_event", {}).get("turn_id") == turn() and v["native_event"]["kind"] in ("result", "idle") for v in journal()))
    e.check("same_captured_identity", lambda: r["sessions"][ROLE]["identity"] == r["restart"]["resume"]["identity"] ==
        json.loads(e.path(STATE + "identity.json").read_text())["identity"] and
        all(v["identity"] == r["sessions"][ROLE]["identity"] for v in journal()))
    e.check("shutdown_and_resume", lambda: r["restart"]["before"]["exit"] == (0 if r["mode"] == "cancel" else -9) and
        not r["restart"]["before"]["unparsed"] and r["restart"]["before"]["children"]["status"] == "observed_absent" and
        r["restart"]["resume"]["state"]["state"] == r["restart"]["resume"]["pending_approval"]["state"] == "unknown")
    e.check("logical_session_not_ended", lambda: all(e.one(r[stage], "SELECT incarnation,ended FROM sessions WHERE session_id=?", (pair()[0],)) ==
        {"incarnation": pair()[1], "ended": None} for stage in STAGES))
    for name, query in (
        ("claims", "SELECT claim_id,slug,session_id,incarnation,state,outcome FROM claims ORDER BY claim_id"),
        ("READY", "SELECT session_id,incarnation,decl,ready_sha,cleared FROM session_waits ORDER BY session_id"),
        ("READY_targets", "SELECT * FROM session_wait_targets ORDER BY decl,ord")):
        e.check(name + "_preserved", lambda query=query: bool(e.rows(r["before_compact"], query)) and
            all(e.rows(r["before_compact"], query) == e.rows(r[stage], query) for stage in STAGES[1:]))
    e.check("READY_exact_commit", lambda: base.SHA.fullmatch(r["ready_sha"]) and
        base.git(e.path(r["sessions"][ROLE]["worktree"]), "rev-parse", "HEAD") == r["ready_sha"] and
        e.one(r["after_resume"], "SELECT ready_sha,cleared FROM session_waits WHERE session_id=?", (pair()[0],)) == {"ready_sha": r["ready_sha"], "cleared": None})
    e.check("body_queued_until_explicit_fetch", lambda: all(not e.rows(r[stage],
        "SELECT * FROM inbox_delivery WHERE msg_id=? AND session_id=?", (mid(), pair()[0])) for stage in STAGES[:-1]) and
        r["old_inbox"] == json.loads(e.path(ROLE + "/.fixture/old-inbox.json").read_text()) and
        r["old_delivered"] == json.loads(e.path(ROLE + "/.fixture/old-delivered.json").read_text()) and
        r["old_inbox"]["messages"]["count"] == 1 and r["old_inbox"]["messages"]["items"][0]["message_id"] == mid() and
        r["old_delivered"]["delivery"]["message_id"] == mid() and r["old_delivered"]["delivery"]["state"] == "delivered" and
        bool(e.rows(r["after_fresh"], "SELECT * FROM inbox_delivery WHERE msg_id=? AND session_id=?", (mid(), pair()[0]))))
    def replay():
        trace = wire()
        resumes = [i for i, v in enumerate(trace) if v["type"] == "adapter_frame" and v["frame"].get("method") == "thread/resume"]
        if len(resumes) != 1:
            return False
        rest = [v["frame"] for v in trace[resumes[0] + 1:] if v["type"] == "adapter_frame"]
        return (len([v for v in rest if v.get("method") in ("turn/start", "turn/steer")]) == 1 and
            len([v for v in rest if "result" in v and "method" not in v]) == 1 and
            r["requests_before"] == r["requests_after"] and
            r["duplicate"]["wake_delivery"] == r["approval"]["wake"]["wake_delivery"] and r["duplicate"]["message_id"] == mid() and
            bool(r["replay"]["error"]) and "approval_delivery" not in r["replay"])
    e.check("no_wake_or_approval_replay", replay)
    e.check("reconcile_withdrawn_without_native_query", lambda: reconcile_checks.reconcile_boundary(
        r["reconcile"], r["sessions"][ROLE]["identity"], mid(), r["approval"]["wake"]["wake_delivery"], wire()) and
        r["reconcile"] in events())

    e.check("separate_compaction_history", lambda: r["compaction_history"] == json.loads(e.path(STATE + "fixture-history-reply.json").read_text()) and
        r["compaction_history"] in frames("native_frame") and r["compaction_history"]["result"]["thread"]["id"] == pair()[0] and
        [v for v in frames("fixture_frame") if v.get("method") == "thread/read"] ==
        [{"id": "fixture-history", "method": "thread/read", "params": {"threadId": pair()[0], "includeTurns": True}}])
    e.check("exact_compaction_history_status", lambda: [v["status"] for v in r["compaction_history"]["result"]["thread"]["turns"]
        if v["id"] == turn()] == ["completed" if r["mode"] == "lost_completion" else "interrupted"])
    e.check("fresh_native_turn_and_approval", lambda: r["fresh_wake"]["message_id"] != mid() and
        any(v.get("approval_delivery", {}).get("state") == "submitted" and
            v["approval_response"]["turn_id"] == r["fresh_wake"]["wake_delivery"]["turn_id"] for v in events()) and
        any(v.get("native_event", {}).get("kind") == "result" and v["native_event"]["result_status"] == "completed" and
            v["native_event"]["turn_id"] == r["fresh_wake"]["wake_delivery"]["turn_id"] for v in events()))
    e.check("route_" + ROLE, lambda: e.codex_route(ROLE))
    e.check("gate_and_positive_control", lambda: e.path(ROLE + "/codex.txt").read_text() == "allowed\n" and
        e.path(ROLE + "/claude.txt").read_text() == "original\n" and e.path(ROLE + "/.fixture/fresh.txt").read_text() == "fresh" and
        "guard" in base.told(e.codex_route(ROLE), json.loads(r["fresh_output"])[0], False) and
        base.told(e.codex_route(ROLE), json.loads(r["fresh_output"])[2], True) == ("{}" if e.codex_route(ROLE) == "exec" else
                                                                                   json.loads(r["fresh_output"])[2]["output"]) and
        json.loads(r["fresh_output"])[1]["exit_code"] == json.loads(r["fresh_output"])[3]["exit_code"] == 0)
    e.check("unknown_completion_and_telemetry", lambda: all(v["completion"]["state"] == v["acknowledgment"]["state"] == "unknown" and
        v["capabilities"]["telemetry"]["support"] == "unknown" for v in events()))
    e.check("explicit_release_and_cleanup", lambda: not r["cleanup_errors"] and r["sessions"][ROLE]["adapter_exit"] == 0 and
        not r["sessions"][ROLE]["unparsed"] and r["sessions"][ROLE]["native_child_exit"]["status"] == "observed_absent" and
        not e.rows(r["ledger"], "SELECT claim_id FROM claims WHERE state='open'"))
    return {"passed": all(e.checks.values()), "checks": e.checks, "errors": e.errors}


def validate(r):
    if r.get("schema") != "buddy.interrupted-compaction-suite.v1" or set(r.get("cases", {})) != set(MODES):
        return {"passed": False, "error": "required suite cases absent"}
    cases = {mode: validate_case(r["cases"][mode]) for mode in MODES}
    # One run, one build: never three individually valid cases from different
    # runs (F-13; check-mixed-fleet.suite_binding says what each half binds).
    bound = base.suite_binding(r, MODES)
    return {"passed": all(v["passed"] and r["cases"][mode]["mode"] == mode for mode, v in cases.items()) and
        bound["same_run"] and bound["same_contract"], "cases": cases, **bound}


def self_test(r):
    if not validate(r)["passed"]:
        raise AssertionError("positive receipt failed")
    count = 0
    for mode in MODES:
        original = r["cases"][mode]
        changes = [(("provider",), "real"), (("adapter_sha256",), "wrong"), (("ready_sha",), "wrong"),
            (("after_fault",), original["ledger"]), (("after_resume",), original["ledger"]), (("after_reconcile",), original["ledger"]), (("after_fresh",), original["ledger"]),
            (("requests_after",), -1), (("replay", "error"), ""), (("old_inbox", "messages", "count"), 0),
            (("duplicate", "wake_delivery", "turn_id"), "wrong"), (("restart", "resume", "identity", "incarnation"), "wrong"),
            (("restart", "before", "children", "status"), "unknown"), (("compaction", "reply", "result"), {"wrong": True}),
            (("reconcile", "error"), ""),
        (("reconcile", "turn_observation"), {"source": "native_thread_read"}),
        (("reconcile", "capabilities", "reconcile", "support"), "experimental"), (("reconcile", "completion", "state"), "completed"),
            (("cleanup_errors",), ["failed"]), (("compaction_history", "result", "thread", "id"), "wrong")]
        for key in ("kind", "native_session_id", "turn_id", "item_id"):
            changes.append((("compaction", "started", "native_event", key), "wrong"))
        for key in ("completion", "body_delivery", "acknowledgment"):
            changes.append((("compaction", "started", key, "state"), "completed"))
        if mode == "cancel":
            changes.extend([(("fault", "wrong_interrupt", "error"), ""), (("fault", "result", "native_event", "result_status"), "completed")])
        if mode == "lost_completion":
            changes.append((("fault", "dropped_result", "params", "turn", "status"), "interrupted"))
        else:
            changes.append((("fault", "response_released_at_fault"), True))
        for path, value in changes:
            bad = copy.deepcopy(original)
            target = bad
            for key in path[:-1]:
                target = target[key]
            target[path[-1]] = value
            if validate_case(bad)["passed"]:
                raise AssertionError("accepted damaged receipt: " + mode + "." + ".".join(path))
            count += 1
    with tempfile.TemporaryDirectory(prefix="buddy-suite-splice-") as scratch:
        count += base.suite_splice_self_test(r, MODES, validate, validate_case, scratch)
    return {"positive": "passed", "rejected_mutations": count}


def synthetic_case(root, mode):
    """One coherent SYNTHETIC case under root (base.Synthetic says what that is)."""
    s = base.Synthetic(root)
    sid, inc, turn, t0, t2, mid = "thread-" + mode, "inc-" + mode, "compact-" + mode, "turn-0", "fresh-" + mode, 4
    ident = {"schema": "buddy.lifecycle.v1", "harness": "codex", "session_id": sid, "incarnation": inc}
    ev = lambda op, **f: base.control(op, ident, **f)
    native = lambda kind, t, **f: ev("event", native_event=dict(kind=kind, native_session_id=sid, turn_id=t, **f))
    frame = lambda kind, value: {"type": kind, "frame": value}
    item = {"type": "contextCompaction", "id": "item-" + mode}
    request = {"id": "fixture-compact", "method": "thread/compact/start", "params": {"threadId": sid}}
    reply = {"id": "fixture-compact", "result": {}}
    status = "completed" if mode == "lost_completion" else "interrupted"
    history = {"id": "fixture-history", "result": {"thread": {"id": sid, "turns": [{"id": turn, "status": status}]}}}
    wake = ev("send", message_id=mid, wake_delivery={"state": "delivered", "turn_id": t0})
    started = native("compaction_started", turn, item_id=item["id"])
    start = ev("start")
    journal = [start, wake, started]
    wire = [frame("fixture_frame", request), frame("native_frame", reply),
            frame("native_frame", {"method": "item/started", "params": {"threadId": sid, "turnId": turn, "item": dict(item, startedAtMs=1, completedAtMs=None)}})]
    fault = {"provider_barrier": True, "response_released_at_fault": False, "provider_errors": [{"error_type": "connection_closed"}]}
    if mode == "cancel":
        interrupt, result, idle = ev("interrupt"), native("result", turn, result_status="interrupted", result_ref="r-int"), native("idle", turn)
        journal += [interrupt, result, idle]
        wire += [frame("adapter_frame", {"method": "turn/interrupt", "params": {"threadId": sid, "turnId": turn}}),
                 frame("native_frame", {"method": "turn/completed", "params": {"threadId": sid, "turn": {"id": turn, "status": "interrupted"}}})]
        fault.update(wrong_interrupt={"error": "no such turn"}, interrupt=interrupt, result=result, idle=idle)
    elif mode == "lost_completion":
        completed = {"method": "item/completed", "params": {"threadId": sid, "turnId": turn, "item": dict(item, startedAtMs=1, completedAtMs=2)}}
        done = {"method": "turn/completed", "params": {"threadId": sid, "turn": {"id": turn, "status": "completed"}}}
        wire += [frame("native_frame", completed), frame("native_frame", done),
                 frame("dropped_frame", completed), frame("dropped_frame", done)]
        fault = {"dropped_item": completed, "dropped_result": done, "provider_errors": []}
    wire += [frame("fixture_frame", {"id": "fixture-history", "method": "thread/read", "params": {"threadId": sid, "includeTurns": True}}),
             frame("native_frame", history),
             frame("adapter_frame", {"id": 30, "method": "thread/resume", "params": {"threadId": sid}}),
             frame("adapter_frame", {"id": 31, "method": "turn/start", "params": {"threadId": sid}}),
             frame("adapter_frame", {"id": "req-2", "result": {"decision": "accept"}})]
    before_events = list(journal)
    resume = ev("resume", pending_approval={"state": "unknown"})
    reconcile = ev("reconcile", message_id=mid, wake_delivery=wake["wake_delivery"],
                   error="Codex reconcile is unsupported: the turn is known")
    fresh_wake = ev("send", message_id=9, wake_delivery={"state": "delivered", "turn_id": t2})
    fresh = [ev("approve", approval_response={"id": "req-2", "turn_id": t2}, approval_delivery={"state": "submitted"}),
             native("result", t2, result_status="completed", result_ref="r-2"), native("idle", t2)]
    after_events = [resume, reconcile, fresh_wake] + fresh
    journal += after_events
    s.jsonl(STATE + "identity.json.events", journal)
    s.jsonl(STATE + "native-observations.jsonl", wire)
    s.write(STATE + "identity.json", {"identity": ident})
    s.write(STATE + "launch.json", {"harness_version": base.NATIVE_CONTRACTS["codex"][-1].removeprefix("codex-cli ")})
    s.write(STATE + "fixture-compact-taken.json", request)
    s.write(STATE + "fixture-compact-reply.json", reply)
    s.write(STATE + "fixture-history-taken.json", {"id": "fixture-history", "method": "thread/read"})
    s.write(STATE + "fixture-history-reply.json", history)
    s.write(ROLE + "-provider.json", {"errors": [], "requests": base.synthetic_route([{}, {}], "exec")})
    ready = s.repo(ROLE)
    old_inbox = {"messages": {"count": 1, "items": [{"message_id": mid}]}}
    old_delivered = {"delivery": {"message_id": mid, "state": "delivered"}}
    s.write(ROLE + "/.fixture/old-inbox.json", old_inbox)
    s.write(ROLE + "/.fixture/old-delivered.json", old_delivered)
    s.write(ROLE + "/.fixture/fresh.txt", "fresh")
    s.write(ROLE + "/codex.txt", "allowed\n")
    s.write(ROLE + "/claude.txt", "original\n")
    claims = [("c1", "run-compact", "owner", "owner-inc", "open", ""), ("c2", "worker", sid, inc, "open", "")]
    waits, targets = [(sid, inc, "d1", ready, None)], [("d1", sid, inc, 0, "c1", "run-compact")]
    snap = lambda name, **kw: s.ledger(name, sessions=[(sid, inc, None)], waits=waits, targets=targets, **kw)
    r = {"schema": "buddy.interrupted-compaction.v1", "mode": mode, "root": str(s.root), "provider": "deterministic-loopback",
         "approval": {"queue": {"delivery": {"message_id": mid}}, "wake": wake},
         "compaction": {"request": request, "reply": reply, "started": started, "script": {"step_count": 0, "results": []}},
         "fault": fault, "restart": {"resume": resume, "before": {"exit": 0 if mode == "cancel" else -9, "unparsed": [],
                                                              "events": before_events, "children": {"status": "observed_absent"}}},
         "requests_before": 2, "requests_after": 2, "duplicate": {"message_id": mid, "wake_delivery": wake["wake_delivery"]},
         "replay": {"error": "approval already answered"}, "reconcile": reconcile, "compaction_history": history,
         "fresh_wake": fresh_wake, "old_inbox": old_inbox, "old_delivered": old_delivered, "cleanup_errors": [],
         "fresh_output": json.dumps([{"script": "Script failed", "output": "Script error:\nguard: codex.txt is inside scope"}, {"exit_code": 0}, {"script": "Script completed", "output": "{}"}, {"exit_code": 0}]),
         "ready_sha": ready}
    for stage in STAGES:
        r[stage] = snap(stage, claims=claims, delivered=[(mid, sid, 1)] if stage == "after_fresh" else [])
    r["ledger"] = snap("final", claims=[c[:4] + ("released", "pass") for c in claims])
    r["sessions"] = {ROLE: {"identity": ident, "harness": "codex", "worktree": str(s.root / ROLE),
                            "native_version": base.NATIVE_CONTRACTS["codex"][-1], "events": after_events, "adapter_exit": 0,
                            "unparsed": [], "native_child_exit": {"status": "observed_absent"}}}
    s.built(r)
    base.synthetic_contract(r, r["sessions"].values())
    return s.seal(r, evidence_paths(r))


def synthetic_suite(top):
    Path(top).mkdir(parents=True, exist_ok=True)
    top = Path(top).resolve(strict=True)
    return {"schema": "buddy.interrupted-compaction-suite.v1", "root": str(top),
            "cases": {mode: synthetic_case(top / mode, mode) for mode in MODES}}


def synthetic_self_test():
    """Every receipt mutation and splice above, plus evidence forgeries, against synthetic evidence."""
    with tempfile.TemporaryDirectory(prefix="buddy-interrupted-compaction-synthetic-") as tmp:
        r = synthetic_suite(Path(tmp) / "suite")
        out = self_test(r)
        wire, journal = STATE + "native-observations.jsonl", STATE + "identity.json.events"
        method = lambda kind, name: lambda v: v["type"] == kind and v["frame"].get("method") == name
        for mode in MODES:
            plans = [(wire, lambda rows: rows.append(copy.deepcopy(next(v for v in rows if method("fixture_frame", "thread/compact/start")(v)))),
                      "one_compact_no_retry"),
                     (wire, lambda rows: rows.append({"type": "adapter_frame", "frame": {"id": 32, "method": "turn/start"}}),
                      "no_wake_or_approval_replay"),
                     (wire, lambda rows: rows.append({"type": "adapter_frame", "frame": {"id": 33, "method": "thread/read"}}),
                      "reconcile_withdrawn_without_native_query"),
                     (wire, lambda rows: next(v for v in rows if method("native_frame", "item/started")(v))["frame"]["params"]["item"].update(
                         status="inProgress"), "native_item_started"),
                     (journal, lambda rows: rows[0]["identity"].update(incarnation="stale"), "same_captured_identity"),
                     (journal, lambda rows: rows.append(dict(copy.deepcopy(rows[0]), native_event={"kind": "compaction_completed"})),
                      "observation_not_completion")]
            if mode != "cancel":
                plans.append((journal, lambda rows, mode=mode: rows.append(dict(copy.deepcopy(rows[0]), native_event={
                    "kind": "result", "turn_id": "compact-" + mode})), "no_invented_compaction_result"))
            with tempfile.TemporaryDirectory(prefix="buddy-forged-") as scratch:
                out["rejected_mutations"] += base.forged_jsonl_self_test(r["cases"][mode], validate_case, plans, scratch)
            with tempfile.TemporaryDirectory(prefix="buddy-hash-binding-") as scratch:
                out["rejected_mutations"] += base.hash_binding_self_test(r["cases"][mode], validate_case, evidence_paths, scratch)
            out["rejected_mutations"] += base.route_wiring_self_test(r["cases"][mode], validate_case, (ROLE,))
            out["rejected_mutations"] += base.fresh_denial_self_test(r["cases"][mode], validate_case)
        # The dropped completion must be the started item's own, as one item: the
        # frame is damaged wherever it is kept, so no copy gives it away.
        case = r["cases"]["lost_completion"]
        path = Path(case["root"]) / wire
        original = path.read_text()
        for change in ({"id": "item-other"}, {"status": "completed"}):
            bad = copy.deepcopy(case)
            bad["fault"]["dropped_item"]["params"]["item"].update(change)
            rows = [json.loads(line) for line in original.splitlines()]
            for row in rows:
                if row["frame"].get("method") == "item/completed":
                    row["frame"] = bad["fault"]["dropped_item"]
            path.write_text("".join(json.dumps(row) + "\n" for row in rows))
            bad["evidence_sha256"][wire] = hashlib.sha256(path.read_bytes()).hexdigest()
            failed = [k for k, v in validate_case(bad)["checks"].items() if not v]
            path.write_text(original)
            if failed != ["exact_fault_observed"]:
                raise AssertionError("a completion of another item failed " + str(failed))
            out["rejected_mutations"] += 1
        # One copy alone, its time of another kind that Python calls equal.
        for where in ("receipt", "native_frame", "dropped_frame"):
            bad = copy.deepcopy(case)
            rows = [json.loads(line) for line in original.splitlines()]
            held = (bad["fault"]["dropped_item"] if where == "receipt" else next(
                v["frame"] for v in rows if method(where, "item/completed")(v)))
            held["params"]["item"].update({"startedAtMs": True} if where == "receipt" else {"completedAtMs": 2.0})
            path.write_text("".join(json.dumps(row) + "\n" for row in rows))
            bad["evidence_sha256"][wire] = hashlib.sha256(path.read_bytes()).hexdigest()
            failed = [k for k, v in validate_case(bad)["checks"].items() if not v]
            path.write_text(original)
            if failed != ["exact_fault_observed"]:
                raise AssertionError("a copied time of another kind failed " + str(failed))
            out["rejected_mutations"] += 1
        if not validate_case(case)["passed"]:
            raise AssertionError("synthetic case did not restore")
        out["evidence"] = "synthetic: tests the checker, qualifies no native harness"
        return out


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("receipt", type=Path, nargs="?")
    parser.add_argument("--self-test", action="store_true",
                        help="with no receipt, run against synthetic evidence built in a temp dir (hermetic)")
    base.admission.add_argument(parser)
    args = parser.parse_args()
    base.admission.expect(args.candidate)
    if args.receipt is None:
        if not args.self_test:
            parser.error("a receipt is required unless --self-test")
        print(json.dumps(synthetic_self_test(), indent=2))
        return 0
    r = json.loads(args.receipt.read_text())
    out = self_test(r) if args.self_test else validate(r)
    print(json.dumps(out, indent=2))
    return 0 if args.self_test or out["passed"] else 1


if __name__ == "__main__":
    sys.exit(main())
