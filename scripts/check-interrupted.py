#!/usr/bin/env python3
"""Read-only independent evidence checks for the interrupted recovery fixture.

No receipt-supplied executable runs and no live Buddy store opens. Damage tests
need an actual passing receipt and change only an in-memory copy of its claims.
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
spec = importlib.util.spec_from_file_location("interrupted_evidence", Path(__file__).with_name("check-mixed-fleet.py"))
base = importlib.util.module_from_spec(spec)
spec.loader.exec_module(base)
ROLES = ("interrupt", "active_crash", "approval_crash", "lost_result")
# The roles whose first call the fault cuts off, and what Codex says of it (D-289).
CUTS = {"interrupt": base.CUT_BY_INTERRUPT, "approval_crash": base.CUT_BY_CRASH}


def reconcile_boundary(response, identity, message_id, delivery, wire):
    """D-077: known-turn history is withdrawn; a lost-turn journal stays unknown.

    Inspect every adapter-written native frame, not receipt offsets. Fixture
    history captures are explicitly separate and never become adapter evidence.
    """
    if (response.get("schema") != "buddy.control.v1" or response.get("operation") != "reconcile" or
            response.get("identity") != identity or response.get("message_id") != message_id or
            response.get("wake_delivery") != delivery or
            response.get("capabilities", {}).get("reconcile", {}).get("support") != "unsupported" or
            any(response.get(key, {}).get("state") != "unknown"
                for key in ("completion", "acknowledgment", "body_delivery")) or
            any(row.get("type") == "adapter_frame" and
                row.get("frame", {}).get("method") in ("thread/read", "thread/turns/list") for row in wire)):
        return False
    if delivery.get("turn_id"):
        return ("Codex reconcile is unsupported" in response.get("error", "") and
                "turn_observation" not in response)
    observation = response.get("turn_observation", {})
    return (not response.get("error") and observation.get("source") == "transport_journal" and
            observation.get("native_session_id") == identity["session_id"] and
            not observation.get("turn_id") and observation.get("status", {}).get("state") == "unknown")


# RECOUNTS (review F-36). requests_before/requests_after and provider_barrier
# were values the runner took itself (len(provider.requests), Event.is_set()),
# and the checks compared them with each other. The provider's own timeline
# (mixed_fleet_provider.ScriptedProvider.timeline) lists every request in
# arrival order, every answer it wrote, and the runner's markers placed in that
# stream; these COUNT rows in it. Receipts from before it existed fail here.
def provider_timeline(log):
    """The timeline, if its request rows are exactly the log's requests in order."""
    rows = log["timeline"]
    if [v["index"] for v in rows if v["event"] == "request"] != list(range(1, len(log["requests"]) + 1)):
        raise ValueError("provider timeline does not list its own requests in order")
    return rows


def marker(rows, label):
    hits = [i for i, v in enumerate(rows) if v == {"event": "marker", "label": label}]
    if len(hits) != 1:
        raise ValueError("expected exactly one timeline marker " + label)
    return hits[0]


def replay_window(log, requests_before, requests_after):
    """No request reached the provider inside the window; the receipt's counts are the log's."""
    rows = provider_timeline(log)
    start, end = marker(rows, "replay-window:open"), marker(rows, "replay-window:close")
    before = sum(v["event"] == "request" for v in rows[:start])
    inside = sum(v["event"] == "request" for v in rows[start:end])
    return start < end and inside == 0 and before == requests_before == requests_after


def held_at_fault(log):
    """Indexes of requests that had reached the provider and had no answer when the fault came."""
    rows = provider_timeline(log)
    fault = marker(rows, "fault")
    answered = {v["index"] for v in rows[:fault] if v["event"] in ("responded", "closed")}
    return [v["index"] for v in rows[:fault] if v["event"] == "request" and v["index"] not in answered]


def evidence_paths(r):
    """Every original this checker reads (F-37: none was bound before)."""
    paths = ["native-versions.json", "source-manifest.json", r["ledger"]]
    for role in ROLES:
        c, worktree = r["cases"][role], Path(r["sessions"][role]["worktree"])
        paths += [role + "-state/native-observations.jsonl", role + "-provider.json", c["ledger_before"], c["ledger_after_reconcile"],
                  worktree / ".fixture/fresh.txt"]
        if "ledger_after_crash" in c:
            paths.append(c["ledger_after_crash"])
        if role == "lost_result":
            paths.append(worktree / ".fixture/once.txt")
    return paths


def validate(receipt):
    e = base.Evidence(receipt)
    r = receipt
    e.check("schema_roles_provider", lambda: r["schema"] == "buddy.interrupted.v1" and
        r["provider"] == "deterministic-loopback" and set(r["cases"]) == set(r["sessions"]) == set(ROLES))
    # F-37: the originals, the build and the native executables are bound.
    e.check("original_evidence_hashes", lambda: all(hashlib.sha256(e.path(p).read_bytes()).hexdigest() ==
        r["evidence_sha256"][str(e.path(p).relative_to(e.root))] for p in evidence_paths(r)))
    e.check("artifact_hashes", lambda: base.built_artifacts(e))
    e.check("native_executables", lambda: base.native_binding(e, ROLES))
    for role in ROLES:
        c = r["cases"].get(role, {})
        pair = e.pair(role)
        def check(name, predicate):
            e.check(role + ":" + name, predicate)
        check("bound_wake", lambda: c["wake"]["identity"] == e.session(role)["identity"] == c["identity"] and
              c["wake"]["message_id"] == c["queue"]["delivery"]["message_id"] and
              c["wake"]["wake_delivery"]["state"] == "delivered" and bool(c["wake"]["wake_delivery"]["turn_id"]))
        turn = c.get("wake", {}).get("wake_delivery", {}).get("turn_id")
        mid = c.get("wake", {}).get("message_id")
        check("busy_exact_turn", lambda: c["busy"]["native_event"] ==
              {"kind": "busy", "native_session_id": pair[0], "turn_id": turn})
        check("replay_window_recounted", lambda: replay_window(json.loads(e.path(role + "-provider.json").read_text()),
              c["requests_before"], c["requests_after"]))
        e.check("route_" + role, lambda: e.codex_route(role, cut=CUTS.get(role)))
        check("duplicate_without_inference", lambda: c["requests_before"] == c["requests_after"] and
              c["duplicate"]["wake_delivery"] == c["wake"]["wake_delivery"] and
              c["duplicate"]["message_id"] == mid and not c["duplicate"].get("error"))
        check("reconcile_withdrawn_without_native_query", lambda: reconcile_boundary(
            c["reconcile"], c["identity"], mid, c["wake"]["wake_delivery"],
            [json.loads(line) for line in e.path(role + "-state/native-observations.jsonl").read_text().splitlines()]) and
            c["reconcile"] in e.session(role)["events"])
        check("claim_remains_open", lambda: e.one(c["ledger_after_reconcile"],
              "SELECT session_id,incarnation,state,outcome FROM claims WHERE slug=?", (role,)) ==
              {"session_id": pair[0], "incarnation": pair[1], "state": "open", "outcome": ""})
        check("claim_id_preserved", lambda: e.one(c["ledger_before"],
              "SELECT claim_id,session_id,incarnation,state FROM claims WHERE slug=?", (role,)) ==
              e.one(c["ledger_after_reconcile"], "SELECT claim_id,session_id,incarnation,state FROM claims WHERE slug=?", (role,)))
        check("body_still_queued", lambda: not e.rows(c["ledger_after_reconcile"],
              "SELECT * FROM inbox_delivery WHERE msg_id=? AND session_id=?", (mid, pair[0])))
        check("explicit_recovery_delivery", lambda: c["recovered"]["messages"]["count"] == 1 and
              c["delivered"]["delivery"]["message_id"] == mid and c["delivered"]["delivery"]["state"] == "delivered" and
              bool(e.rows(r["ledger"], "SELECT * FROM inbox_delivery WHERE msg_id=? AND session_id=?", (mid, pair[0]))))
        fresh = c.get("fresh_wake", {}).get("wake_delivery", {}).get("turn_id")
        check("fresh_turn_and_approval", lambda: fresh and fresh != turn and
              e.path(Path(e.session(role)["worktree"]) / ".fixture/fresh.txt").read_text() == "fresh" and
              any(v.get("approval_delivery", {}).get("state") == "submitted" and
                  v["approval_response"]["turn_id"] == fresh for v in e.session(role)["events"]) and
              any(v.get("native_event", {}).get("result_status") == "completed" and
                  v["native_event"]["turn_id"] == fresh for v in e.session(role)["events"]))
        if role != "interrupt":
            check("crash_and_same_identity_resume", lambda: c["crash"]["exit"] == -9 and not c["crash"]["unparsed"] and
                  c["crash"]["children"]["status"] == "observed_absent" and
                  c["resume"]["identity"] == c["identity"] and c["resume"]["state"]["state"] == "unknown" and
                  c["resume"]["pending_approval"]["state"] == "unknown")
            check("crash_not_logical_end", lambda: e.one(c["ledger_after_crash"],
                  "SELECT incarnation,ended FROM sessions WHERE session_id=?", (pair[0],)) ==
                  {"incarnation": pair[1], "ended": None})
        if role in ("active_crash", "approval_crash"):
            check("unfinished_turn_remains_unobserved", lambda:
                  not any(v.get("native_event", {}).get("kind") == "result" and v["native_event"]["turn_id"] == turn
                          for v in c["crash"]["events"]) and "turn_observation" not in c["reconcile"])
        if role == "active_crash":
            check("crash_during_provider_request", lambda: c["provider_barrier"] is True and
                  bool(held_at_fault(json.loads(e.path(role + "-provider.json").read_text()))))
        if role in ("interrupt", "approval_crash"):
            check("pending_and_stale_approval_refused", lambda: c["approval"]["pending_approval"]["state"] == "observed" and
                  c["approval"]["native_event"]["approval"]["turn_id"] == turn and
                  bool(c["replay"].get("error")) and "approval_delivery" not in c["replay"] and
                  not (Path(e.session(role)["worktree"]) / ".fixture/unapproved.txt").exists())
        if role == "interrupt":
            check("interrupted_is_not_completed", lambda: c["interrupt"]["state"]["state"] == "unknown" and
                  c["result"]["native_event"]["result_status"] == "interrupted" and
                  c["result"]["native_event"]["turn_id"] == turn and "turn_observation" not in c["reconcile"])
        if role == "lost_result":
            check("dropped_result_is_fixture_evidence_only", lambda: c["dropped"]["method"] == "turn/completed" and
                  c["dropped"]["params"]["threadId"] == pair[0] and c["dropped"]["params"]["turn"]["id"] == turn and
                  c["dropped"]["params"]["turn"]["status"] == "completed" and "turn_observation" not in c["reconcile"] and
                  not any(v.get("native_event", {}).get("kind") == "result" and v["native_event"]["turn_id"] == turn
                          for v in c["crash"]["events"]) and
                  e.path(Path(e.session(role)["worktree"]) / ".fixture/once.txt").read_text() == "once\n")
    e.check("all_receipts_keep_completion_unknown", lambda: all(
        v["identity"] == r["sessions"][role]["identity"] and v["completion"]["state"] == "unknown" and
        v["acknowledgment"]["state"] == "unknown" for role in ROLES
        for v in r["sessions"][role]["events"] + r["cases"][role].get("crash", {}).get("events", [])))
    e.check("closed_children_and_claims", lambda: not r["cleanup_errors"] and
            all(s["adapter_exit"] == 0 and not s["unparsed"] and s["native_child_exit"]["status"] == "observed_absent"
                for s in r["sessions"].values()) and not e.rows(r["ledger"], "SELECT claim_id FROM claims WHERE state='open'"))
    return {"passed": all(e.checks.values()), "checks": e.checks, "errors": e.errors}


def self_test(receipt):
    if not validate(receipt)["passed"]:
        raise AssertionError("positive receipt failed")
    changes = [(("provider",), "real"), (("cleanup_errors",), ["failed"]),
               # F-37: the native executables, the build and the originals.
               (("native_versions", "codex", "executable_sha256"), "0" * 64), (("adapter_sha256",), "wrong"),
               (("evidence_sha256", "native-versions.json"), "changed"),
               (("evidence_sha256", ROLES[0] + "-state/native-observations.jsonl"), "changed")]
    for role in ROLES:
        prefix = ("cases", role)
        changes.append((("sessions", role, "native_sha256"), "0" * 64))
        changes += [(prefix + path, value) for path, value in (
            (("wake", "wake_delivery", "turn_id"), "other"),
            (("requests_after",), -1),
            (("reconcile", "error"), ""),
            (("reconcile", "wake_delivery", "turn_id"), "other"),
            (("reconcile", "turn_observation"), {"source": "native_thread_read"}),
            (("reconcile", "capabilities", "reconcile", "support"), "experimental"),
            (("reconcile", "completion", "state"), "completed"),
            (("recovered", "messages", "count"), 0),
            (("fresh_wake", "wake_delivery", "turn_id"), "other"))]
        if role != "interrupt":
            changes += [(prefix + ("crash", "exit"), 0), (prefix + ("resume", "identity", "incarnation"), "wrong")]
        if role in ("interrupt", "approval_crash"):
            changes.append((prefix + ("replay", "error"), ""))
    for path, value in changes:
        damaged = copy.deepcopy(receipt)
        target = damaged
        for key in path[:-1]:
            target = target[key]
        target[path[-1]] = value
        if validate(damaged)["passed"]:
            raise AssertionError("accepted damaged evidence: " + str(path))
    return {"positive": "passed", "damaged_cases_rejected": len(changes)}


def synthetic(root):
    """A coherent SYNTHETIC interrupted-recovery capture under root (base.Synthetic says what that is)."""
    s = base.Synthetic(root)
    r = {"schema": "buddy.interrupted.v1", "root": str(s.root), "provider": "deterministic-loopback",
         "cleanup_errors": [], "cases": {}, "sessions": {}}
    final_claims, final_delivered, sessions = [], [], []
    for index, role in enumerate(ROLES):
        sid, inc, turn, fresh, mid = "thread-" + role, "inc-" + role, "turn-" + role, "fresh-" + role, 10 + index
        ident = {"schema": "buddy.lifecycle.v1", "harness": "codex", "session_id": sid, "incarnation": inc}
        ev = lambda op, ident=ident, **f: base.control(op, ident, **f)
        native = lambda kind, t, sid=sid, ev=ev, **f: ev("event", native_event=dict(kind=kind, native_session_id=sid, turn_id=t, **f))
        wake = ev("send", message_id=mid, wake_delivery={"state": "delivered", "turn_id": turn})
        reconcile = ev("reconcile", message_id=mid, wake_delivery=wake["wake_delivery"],
                       error="Codex reconcile is unsupported: the turn is known")
        fresh_wake = ev("send", message_id=50 + index, wake_delivery={"state": "delivered", "turn_id": fresh})
        events = [reconcile, fresh_wake,
                  ev("approve", approval_response={"id": "req-f", "turn_id": fresh}, approval_delivery={"state": "submitted"}),
                  native("result", fresh, result_status="completed", result_ref="r-f"), native("idle", fresh)]
        c = {"identity": ident, "wake": wake, "queue": {"delivery": {"message_id": mid}}, "busy": native("busy", turn),
             "requests_before": 3, "requests_after": 3, "duplicate": {"message_id": mid, "wake_delivery": wake["wake_delivery"]},
             "reconcile": reconcile, "recovered": {"messages": {"count": 1, "items": [{"message_id": mid}]}},
             "delivered": {"delivery": {"message_id": mid, "state": "delivered"}}, "fresh_wake": fresh_wake}
        s.jsonl(role + "-state/native-observations.jsonl", [
            {"type": "adapter_frame", "frame": {"id": 1, "method": "turn/start", "params": {"threadId": sid}}},
            {"type": "native_frame", "frame": {"method": "turn/started", "params": {"threadId": sid, "turn": {"id": turn}}}}])
        worktree = s.root / role
        s.write(role + "/.fixture/fresh.txt", "fresh")
        # Three requests before the window (the third held across the fault in
        # active_crash, answered to a closed client after it), none inside it,
        # and the fresh turn's after it.
        held = role == "active_crash"
        timeline = [{"event": "request", "index": 1}, {"event": "responded", "index": 1},
                    {"event": "request", "index": 2}, {"event": "responded", "index": 2}, {"event": "request", "index": 3}]
        timeline += ([] if held else [{"event": "responded", "index": 3}])
        timeline += [] if role == "interrupt" else [{"event": "marker", "label": "fault"}]
        timeline += [{"event": "closed", "index": 3}] if held else []
        timeline += [{"event": "marker", "label": "replay-window:open"}, {"event": "marker", "label": "replay-window:close"},
                     {"event": "request", "index": 4}, {"event": "responded", "index": 4}]
        s.write(role + "-provider.json", {"requests": base.synthetic_route([{"input_fingerprint": str(i)} for i in range(4)],
                                                                           "direct"), "errors": [],
                                          "timeline": timeline})
        claim = ("claim-" + role, role, sid, inc)
        ledger = lambda name, state="open", outcome="", delivered=(): s.ledger(
            role + "-" + name, sessions=[(sid, inc, None)], claims=[claim + (state, outcome)], delivered=delivered)
        c["ledger_before"] = ledger("before")
        c["ledger_after_reconcile"] = ledger("after-reconcile")
        final_claims.append(claim + ("released", "pass"))
        final_delivered.append((mid, sid, 1))
        sessions.append((sid, inc, None))
        if role != "interrupt":
            c["crash"] = {"exit": -9, "unparsed": [], "children": {"status": "observed_absent"},
                          "events": [ev("start"), wake]}
            c["resume"] = ev("resume", pending_approval={"state": "unknown"})
            c["ledger_after_crash"] = ledger("after-crash")
        if role == "active_crash":
            c["provider_barrier"] = True
        if role in ("interrupt", "approval_crash"):
            c["approval"] = ev("event", pending_approval={"state": "observed"},
                               native_event={"kind": "approval", "native_session_id": sid, "approval": {"id": "req-1", "turn_id": turn}})
            c["replay"] = {"error": "approval already answered"}
        if role == "interrupt":
            c["interrupt"] = ev("interrupt")
            c["result"] = native("result", turn, result_status="interrupted", result_ref="r-i")
        if role == "lost_result":
            c["dropped"] = {"method": "turn/completed", "params": {"threadId": sid, "turn": {"id": turn, "status": "completed"}}}
            s.write(role + "/.fixture/once.txt", "once\n")
        r["cases"][role] = c
        r["sessions"][role] = {"identity": ident, "harness": "codex", "worktree": str(worktree),
                               "native_version": base.NATIVE_CONTRACTS["codex"][-1], "events": events, "adapter_exit": 0, "unparsed": [],
                               "native_child_exit": {"status": "observed_absent"}}
    r["ledger"] = s.ledger("final", sessions=sessions, claims=final_claims, delivered=final_delivered)
    s.built(r)
    base.synthetic_natives(s, r, ("codex",))
    return s.seal(r, evidence_paths(r))


def synthetic_self_test():
    """The receipt mutations above, plus evidence edits, against synthetic evidence."""
    with tempfile.TemporaryDirectory(prefix="buddy-interrupted-synthetic-") as tmp:
        r = synthetic(Path(tmp) / "case")
        out = self_test(r)
        # The wire is read, not trusted: an adapter history query anywhere in
        # it must fail the reconcile boundary for that role, and no other.
        for role in ROLES:
            path = Path(r["root"]) / (role + "-state/native-observations.jsonl")
            original = path.read_bytes()
            path.write_bytes(original + (json.dumps({"type": "adapter_frame", "frame": {"id": 9, "method": "thread/read"}}) + "\n").encode())
            try:
                # Hash re-recorded: the refusal must be the semantic check alone.
                bad = copy.deepcopy(r)
                bad["evidence_sha256"][role + "-state/native-observations.jsonl"] = hashlib.sha256(path.read_bytes()).hexdigest()
                verdict = validate(bad)
                failed = sorted(k for k, v in verdict["checks"].items() if not v)
                if failed != [role + ":reconcile_withdrawn_without_native_query"]:
                    raise AssertionError("a native history query in " + role + "'s wire failed " + str(failed))
            finally:
                path.write_bytes(original)
            out["damaged_cases_rejected"] += 1
        if not validate(r)["passed"]:
            raise AssertionError("synthetic control did not restore")
        out["damaged_cases_rejected"] += base.native_self_test(r, validate, evidence_paths)
        out["damaged_cases_rejected"] += base.route_wiring_self_test(r, validate, ROLES, {
            "interrupt": "aborted by user after 0.2s", "approval_crash": "aborted"})
        # F-36: forge the provider's timeline with its hash RE-RECORDED, so only
        # the recount can refuse; the receipt's counts are left as they were.
        def forge(role, edit, expect):
            path = Path(r["root"]) / (role + "-provider.json")
            original = path.read_bytes()
            log = json.loads(original)
            edit(log)
            path.write_text(json.dumps(log))
            bad = copy.deepcopy(r)
            bad["evidence_sha256"][role + "-provider.json"] = hashlib.sha256(path.read_bytes()).hexdigest()
            try:
                checks = validate(bad)["checks"]
                if checks.get("original_evidence_hashes") is not True or checks.get(role + ":" + expect) is not False:
                    raise AssertionError("forged %s timeline: hashes=%r %s=%r" % (
                        role, checks.get("original_evidence_hashes"), expect, checks.get(role + ":" + expect)))
            finally:
                path.write_bytes(original)
            out["damaged_cases_rejected"] += 1
        opened = {"event": "marker", "label": "replay-window:open"}
        closed = {"event": "marker", "label": "replay-window:close"}
        def early_window(log):
            # Open the window before the third request: it lands inside.
            rows = log["timeline"]
            rows.remove(opened)
            rows.insert(next(i for i, v in enumerate(rows) if v == {"event": "request", "index": 3}), opened)
        def replayed_inside(log):
            # One more request INSIDE the window, the log otherwise consistent
            # and the receipt's counts untouched: only "nothing inside" sees it.
            rows = log["timeline"]
            at = rows.index(closed)
            rows[at:at] = [{"event": "request", "index": 4}, {"event": "responded", "index": 4}]
            for v in rows[at + 2:]:
                if v.get("index"):
                    v["index"] += 1
            log["requests"].append({"input_fingerprint": "replayed"})
        def reversed_window(log):
            rows = log["timeline"]
            rows.remove(opened)
            rows.insert(rows.index(closed) + 1, opened)
        def unlisted_request(log):
            # The timeline names a request the provider's log does not hold.
            log["requests"].pop()
        for role in ROLES:
            for edit in (early_window, replayed_inside, reversed_window, unlisted_request,
                         lambda log: log["timeline"].clear()):
                forge(role, edit, "replay_window_recounted")
            # A self-count that agrees with itself and not with the provider:
            # the old comparison (before == after) passes it; the recount must not.
            bad = copy.deepcopy(r)
            bad["cases"][role].update(requests_before=2, requests_after=2)
            checks = validate(bad)["checks"]
            if checks[role + ":duplicate_without_inference"] is not True or checks[role + ":replay_window_recounted"] is not False:
                raise AssertionError("a consistent miscount in " + role + " was not refused by the recount alone")
            out["damaged_cases_rejected"] += 1
        # The held request answered BEFORE the fault: nothing was held.
        forge("active_crash", lambda log: log["timeline"].insert(log["timeline"].index({"event": "marker", "label": "fault"}),
                                                                 {"event": "responded", "index": 3}), "crash_during_provider_request")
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
    receipt = json.loads(args.receipt.read_text())
    result = self_test(receipt) if args.self_test else validate(receipt)
    print(json.dumps(result, indent=2))
    return 0 if args.self_test or result["passed"] else 1

if __name__ == "__main__":
    sys.exit(main())
