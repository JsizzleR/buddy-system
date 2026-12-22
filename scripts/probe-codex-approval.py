#!/usr/bin/env python3
"""What approval does a command inside a Code Mode script ask, through the adapter?

WHY (#219, D-283's Do 4). From 0.178.0 Codex offers its model `functions.exec`
alone, and the six suites on mixed_fleet_provider.py each need one step whose
command asks an explicit approval. ScriptedTurn.matches_approval admits only a
shape somebody measured, and only the DIRECT exec_command's had been. This runs
the calls and records every approval request whole, as the adapter publishes it
and as Codex framed it, so what the provider is taught is read, not guessed.

One real `codex app-server` under buddy-adapter, in a disposable repository,
against the loopback provider; the adapter asks for approvalPolicy on-request.
Three turns, one call each:

  plain      by the offered route, asking nothing: the control that an approval
             comes of the ask, not of the route. It must raise none.
  escalated  by the offered route, sandbox_permissions "require_escalated".
  direct     the same ask as a direct exec_command, which 0.178.0 and later
             still RUN though the model was never offered it: the known shape,
             beside the other in one record. On a build offering the direct
             tools it is `escalated` again.

A request is allowed only if the provider's matches_approval takes it as it
stands (`matched`), once in a turn that asked; anything else is recorded, left
unanswered and fails the run. Exit 0 only if
every turn did what is said above and every request matched.

It LAUNCHES codex: operator-authorized only, like the qualify scripts.
"""
import argparse
import datetime
import importlib.util
import json
import shutil
import sys
import tempfile
import traceback
from pathlib import Path

sys.dont_write_bytecode = True
REPO = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("approval_interrupted", REPO / "scripts/qualify-interrupted.py")
interrupted = importlib.util.module_from_spec(spec)
spec.loader.exec_module(interrupted)
recovery, mixed, common = interrupted.recovery, interrupted.mixed, interrupted.common
control = recovery.control
ROLE = "probe"
TURNS = ("plain", "escalated", "direct")


def provider_class():
    from mixed_fleet_provider import ScriptedProvider

    class Probe(ScriptedProvider):
        def _answer(self, fingerprint, offered, route):
            # The one place a call may leave the offered route: the control, and
            # an identical retry of it. The log keeps the offer as it was made.
            turn = self._active or (self._queued[0] if self._queued else None)
            if turn is not None and turn.label == "direct":
                offered, route = ("exec_command",), "direct"
            return super()._answer(fingerprint, offered, route)
    return Probe


def one_turn(fleet, name):
    client, provider = fleet.clients[ROLE], fleet.providers[ROLE]
    effect = fleet.worktrees[ROLE] / ".fixture" / (name + ".txt")
    step = fleet.shell(ROLE, name, "(work/'.fixture/%s.txt').write_text('ran')" % name, require_approval=name != "plain")
    script = provider.queue_turn(name, [step])
    queued = fleet.queue(ROLE, ROLE, "Fixed approval probe; no new authority")
    row = {"turn": name, "approvals": []}
    fleet.result["turns"].append(row)
    row["wake"] = control(fleet, ROLE, name + "-wake", "send", message_id=queued["delivery"]["message_id"])
    while True:
        event = client.wait(lambda r: r.get("native_event", {}).get("kind") in ("approval", "result"), timeout=55)
        if event["native_event"]["kind"] == "result":
            break
        approval = event["native_event"]["approval"]
        issued = script._items[script.issued[-1]]
        detail = approval.get("detail", {})
        seen = {"event": event, "effect_before_answer": effect.exists(), "issued": issued,
                "matched": script.matches_approval(detail),
                "item_id_is": ("call_id" if detail.get("itemId") == issued["call_id"] else
                               "item id" if detail.get("itemId") == issued["id"] else "neither")}
        row["approvals"].append(seen)
        # Recorded either way; allowed only as matched, asked for, and once.
        if name == "plain" or len(row["approvals"]) != 1 or not seen["matched"]:
            raise RuntimeError("an approval request this turn did not script: " + json.dumps(approval))
        seen["answer"] = control(fleet, ROLE, "%s-allow-%d" % (name, len(row["approvals"])), "approve", operator=True,
                                 approval={"id": approval["id"], "native_session_id": approval["native_session_id"],
                                           "turn_id": approval["turn_id"], "decision": "allow"})
    client.wait(lambda r: r.get("native_event", {}).get("kind") == "idle")
    row.update(results=script.results, ran=effect.exists())
    script.assert_complete()


def judge(result):
    turns = {row["turn"]: row for row in result["turns"]}
    checks = {name + "_ran": bool(turns.get(name, {}).get("ran")) for name in TURNS}
    checks["plain_asks_nothing"] = "plain" in turns and turns["plain"]["approvals"] == []
    for name in ("escalated", "direct"):
        asked = turns.get(name, {}).get("approvals", [])
        checks[name + "_asks_once_before_running"] = len(asked) == 1 and not asked[0]["effect_before_answer"]
        checks[name + "_matched"] = len(asked) == 1 and asked[0]["matched"] is True
    # Every request Codex framed is one the adapter published, in order, and
    # none is missing from either side.
    published = [seen["event"]["native_event"]["approval"] for row in result["turns"] for seen in row["approvals"]]
    checks["native_requests_are_the_published"] = (
        [(f["id"], f["method"], f["params"]) for f in result["native_requests"]] ==
        [(a["id"], a["kind"], a["detail"]) for a in published])
    return checks


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--codex", default=shutil.which("codex"))
    args = parser.parse_args()
    sys.modules["buddy_admission_lib"].bind_args(args)
    common.exit_on_signals()
    root = Path(tempfile.mkdtemp(prefix="buddy-codex-approval-", dir="/private/tmp"))
    print("ROOT=" + str(root), flush=True)
    result = {"schema": "buddy.codex-approval-probe.v1", "root": str(root), "passed": False, "turns": [], "sessions": {},
              "started_at": datetime.datetime.now(datetime.timezone.utc).isoformat(),
              "fixture_sources": {name: common.digest(REPO / "scripts" / name) for name in
                                  ("probe-codex-approval.py", "mixed_fleet_provider.py", "qualify-mixed-fleet.py", "qualify-codex.py")}}
    fleet = mixed.Fleet(root, result, args)
    try:
        fleet.preflight(("codex",))
        fleet.prepare(roles=((ROLE, "codex", ROLE),), observer=interrupted.observer, provider_factory=provider_class())
        for name in TURNS:
            one_turn(fleet, name)
    except Exception:
        result["error"] = traceback.format_exc()
    finally:
        fleet.close()
        # Codex's own frames: the request as it left the server, not only as
        # the adapter published it.
        trace = root / (ROLE + "-state") / "native-observations.jsonl"
        frames = [json.loads(line).get("frame") or {} for line in trace.read_text().splitlines()] if trace.exists() else []
        result["native_requests"] = [f for f in frames if "id" in f and "method" in f]
        result["checks"] = judge(result)
        result["passed"] = "error" not in result and not result["cleanup_errors"] and all(result["checks"].values())
        common.write_json(root / "result.json", result)
        print("RECEIPT=" + str(root / "result.json"), flush=True)
        print(json.dumps({k: result.get(k) for k in ("passed", "checks", "error", "cleanup_errors")}, indent=2), flush=True)
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    sys.exit(main())
