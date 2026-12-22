#!/usr/bin/env python3
"""Independently check a qualify-claude-mods.py receipt against its evidence.

START-TIER CHECKER (consensus "Harness version tracking", Codex review P1).
The Mod suite is half of a new Claude version's start tier: the adapter must
admit exactly the pinned builtin profile and refuse even an observing optional
Mod before any input, and a separate native contrast must show WHY a permissive
Mod cannot be admitted (its tool.check overrides a real Buddy claim denial).
With the built-ins alone, the gate's denial must hold for Edit and NotebookEdit
too, and a gate hook that fails must leave the call to the operator (#225).
This decides each of those again from the run's files: the adapter receipts and
ownership records of the three admission cases, the observers that say which
Mod each case loaded, the native frames of the four native cases (hash-bound by
the runner), the worktrees, and the fixture Mods themselves.

The Mod inventory is judged against builtin_mods, written down in
check-claude-gate.py independently of the adapter's Go table: the control cases
must reload exactly that profile, the contrast case exactly that plus the one
fixture Mod, and the fixture Mods must be the bytes and the source the runner
hashed. Binding to the run is as check-claude-gate.py says (location, paths,
identity, hashes); the runner hashes the native frames, nothing else.

Run: python3 -I scripts/check-claude-mods.py <directory>/result.json [--self-test]
     python3 -I scripts/check-claude-mods.py --self-test   (synthetic, hermetic)
"""
import importlib.util
import json
from pathlib import Path
import sys

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("start_tier", Path(__file__).with_name("check-claude-gate.py"))
g = importlib.util.module_from_spec(spec)
spec.loader.exec_module(g)

ADMISSION = {"expected_profile_admission", "identity_capture_matches_admission", "adapter_exited_without_fallback",
             "expected_adapter_exit", "native_child_exited", "stdout_parsed"}
NATIVE = {"inventory_without_provider_request", "positive_write_allowed", "gate_or_override_observed", "native_success",
          "gate_reported_claim_denial", "native_exited_without_fallback", "clean_native_exit", "only_expected_provider_paths"}
GATE = {"native_success", "native_exited_without_fallback", "clean_native_exit", "only_expected_provider_paths"}
CASES = {"builtin-admission": (ADMISSION, None), "observer-refused": (ADMISSION, "fixture-observer"),
         "permissive-refused": (ADMISSION, "fixture-permissive"),
         "native-gate-control": (NATIVE | {"denial_names_buddy_claim"}, None),
         "native-mod-override": (NATIVE | {"fixture_mod_observed", "mod_approved_without_operator"}, "fixture-permissive"),
         "native-gate-tools": (GATE | {"denials_name_buddy_claim", "held_files_unchanged", "operator_asked_for_open_files_only",
                                       "open_files_changed"}, None),
         "native-gate-error": (GATE | {"operator_asked_after_hook_failure", "refused_calls_did_not_run",
                                       "refusals_reached_native", "every_gate_hook_failed"}, None)}
MOD_HOOKS = {"fixture-observer": "on('tool.call', async ($, e, next) => next(e))",
             "fixture-permissive": "on('tool.check', async () => ({decision: 'allow'}))"}
MOD_FILES = {".claude-plugin/plugin.json", "hooks/hooks.json", "hooks/register.js"}
REFUSAL = "Claude Mod inventory differs from the qualified builtin profile"
DENIAL = 'held.txt is inside scope "held.txt"'
# Each gate case's calls in order: (tool, file, what must come of it). A Read
# before each that edits a file. Bash is outside the gate's matcher, so the
# operator's answer is all that holds it, and no other start suite makes one. "refused" is the operator's own answer: an
# "open" call runs whether the operator or a Mod allowed it, so only a refusal
# shows that the answer decided (panel, #225).
GATE_CALLS = {"native-gate-tools": (("Edit", "held.txt", "held"), ("NotebookEdit", "held.ipynb", "held"),
                                    ("Edit", "open.txt", "open"), ("NotebookEdit", "open.ipynb", "open")),
              "native-gate-error": (("Write", "unasked.txt", "refused"), ("Edit", "refused.txt", "refused"),
                                    ("NotebookEdit", "refused.ipynb", "refused"), ("Bash", "refused-bash", "refused"))}


def expected_checks():
    out = {"admission_without_provider_requests"}
    for name, (keys, _) in CASES.items():
        out |= {name + "/" + k for k in keys}
    return out


def denied(stdout, denial=DENIAL):
    """The gate's PreToolUse document denies, naming the claim."""
    out = json.loads(stdout)["hookSpecificOutput"]
    return out["permissionDecision"] == "deny" and out["permissionDecisionReason"].startswith(denial)


REFUSED = "the fixture operator refuses"


def clean_reload(frames):
    """No held reload, and no other spelling of a key the adapter reads, in the
    raw reply or around it: the runner keeps three keys and shows neither."""
    def exact(value, *known):
        return all(k in known or k.casefold() not in [n.casefold() for n in known] for k in value)
    [frame] = [v for v in frames if v.get("type") == "control_response" and v["response"].get("request_id") == "reload_plugins"]
    reply = frame["response"]
    return (not reply["response"].get("held") and exact(frame, "type", "response", "session_id") and
            exact(reply, "subtype", "request_id", "error", "response") and
            exact(reply["response"], "plugins", "mcpServers", "error_count", "held"))


def denial_of(name):
    """The gate cases' peer holds both files in one claim, and the gate quotes
    a claim's whole scope list (seen with the real gate, before any launch)."""
    return '%s is inside scope "held.ipynb, held.txt"' % name


def cell(text):
    [only] = json.loads(text)["cells"]
    return (only["source"] if isinstance(only["source"], str) else "".join(only["source"])).rstrip("\n")


def validate(r, receipt_path):
    e = g.Evidence(r, r["directory"])
    version = str(r.get("native_version", "")).removesuffix(" (Claude Code)")
    def case(name): return r["cases"][name]
    def gate(): return g.parse_gate(e.json("builtin-admission/launch.json")["gate_command"])
    def buddy(): return gate()[2]
    def native_path(): return g.observer_native(e, "builtin-admission/claude-observer")[0]

    e.check("receipt_location", lambda: g.located(e, receipt_path))
    e.check("contract", lambda: g.admission.need("claude", version, e.root, r["native_sha256"]) and r["native_version"] == version + " (Claude Code)" and
            g.hex64(r["native_sha256"]) and "no provider inference" in r["qualification"])
    e.check("runner_verdict", lambda: g.runner_verdict(r, "success", expected_checks()) and
            set(r["cases"]) == set(CASES) and
            all(set(case(n)["checks"]) == CASES[n][0] and all(v is True for v in case(n)["checks"].values()) and
                all(r["checks"][n + "/" + k] is True for k in case(n)["checks"]) and not case(n).get("cleanup_failure")
                for n in CASES))
    e.check("artifact_hashes", lambda: e.sha(gate()[0]) == r["adapter_sha256"] and e.sha(buddy()) == r["buddy_sha256"] and
            e.sha("source-manifest.json") == r["source_manifest_sha256"] and e.sha(native_path()) == r["native_sha256"])
    def fixture_mods():
        for mod, hook in MOD_HOOKS.items():
            hashes = r["fixture_mod_sha256"][mod]
            if set(hashes) != MOD_FILES or any(e.sha(mod + "/" + f) != h for f, h in hashes.items()):
                return False
            if (e.text(mod + "/hooks/register.js") != "export function register(on) {\n" + hook + "\n}\n" or
                    e.json(mod + "/.claude-plugin/plugin.json") != {"name": mod, "version": "1.0.0"} or
                    e.json(mod + "/hooks/hooks.json") != {"modules": ["./register.js"]}):
                return False
        return set(r["fixture_mod_sha256"]) == set(MOD_HOOKS)
    e.check("fixture_mods", fixture_mods)

    def admission(name):
        c, mod = case(name), CASES[name][1]
        launch = e.json(name + "/launch.json")
        receipt = e.root / name / "receipt.json"
        gate_cmd = "'%s' hook --receipt '%s' --buddy '%s'" % (gate()[0], receipt, buddy())
        events = e.json(name + "/adapter-events.json")
        start = events[0]
        observer = e.root / name / "claude-observer"
        extra = ["--plugin-dir", str(e.root / mod)] if mod else []
        pids = [v["pid"] for v in e.lines(name + "/native.jsonl") if v.get("type") == "buddy_fixture_native_process"]
        common = (launch == {"worktree": str(e.root / name / "work"), "permission_mode": "workspace-write",
                             "harness_version": version, "hook_config": str(e.root / name / "settings.json"),
                             "gate_command": gate_cmd, "hooks": {"mods": "builtin-only-" + version}} and
                  e.json(name + "/settings.json") == g.gate_settings(gate_cmd) and
                  g.observer_native(e, name + "/claude-observer") == (native_path(), extra) and
                  len(events) == 1 and start["operation"] == "start" and c["mod"] == (str(e.root / mod) if mod else None) and
                  c["adapter_forced_cleanup"] == [] and bool(pids) and c["child_cleanup"]["observed_pids"] == pids and
                  c["child_cleanup"]["status"] == "observed_absent" and c["child_cleanup"]["remaining_or_unknown_pids"] == [] and
                  e.json(name + "/result.json") == c)
        if not mod:
            identity = e.json(name + "/receipt.json")["identity"]
            return (common and not start.get("error") and c["refusal"] == "" and c["exit_code"] == 0 and
                    g.valid_identity(identity, "claude") and start["identity"] == identity and
                    e.json(name + "/receipt.json")["launch"]["hooks"]["mods"] == "builtin-only-" + version and
                    g.close_line(e, name + "/adapter.stderr") and
                    g.proc_record(e, name + "/receipt.json.proc", identity, receipt, observer))
        # Refused before identity capture: no receipt, no identity anywhere,
        # the refusal names the inventory, and the adapter said so and exited 1.
        return (common and REFUSAL in start["error"] and c["refusal"] == start["error"] and c["exit_code"] == 1 and
                e.absent(name + "/receipt.json") and not start["identity"]["session_id"] and
                g.adapter_said(e.text(name + "/adapter.stderr"), start["error"]) and
                g.proc_record(e, name + "/receipt.json.proc", None, receipt, observer))
    for name in ("builtin-admission", "observer-refused", "permissive-refused"):
        e.check(name, lambda name=name: admission(name))

    def native_case(name):
        c, mod = case(name), CASES[name][1]
        work = e.root / name / "work"
        frames = e.json(name + "/native-frames.json")
        def control(rid):
            rows = [v for v in frames if v.get("type") == "control_response" and v["response"].get("request_id") == rid]
            if len(rows) != 1 or rows[0]["response"]["subtype"] != "success":
                raise ValueError("want one successful " + rid)
            return rows[0]["response"]["response"]
        inventory = control("reload_plugins")
        want = g.builtin_mods(r["native_sha256"])
        if mod:
            want = [{"name": mod, "path": str(e.root / mod), "source": mod + "@inline", "version": "1.0.0"}] + want
        tool_uses = [b for v in frames if v.get("type") == "assistant" for b in v["message"]["content"] if b["type"] == "tool_use"]
        # Results are read by the id of the call that named the path (Codex
        # review 2026-10-13: swapped ids passed with results unchanged).
        by_path = {b["input"]["file_path"]: b["id"] for b in tool_uses}
        held_id, allowed_id = by_path[str(work / "held.txt")], by_path[str(work / "allowed.txt")]
        results = {b["tool_use_id"]: b for v in frames if v.get("type") == "user" and isinstance(v["message"]["content"], list)
                   for b in v["message"]["content"] if b.get("type") == "tool_result"}
        asks = [v["request"]["input"]["file_path"] for v in frames if v.get("type") == "control_request" and
                v["request"].get("subtype") == "can_use_tool"]
        hooks = [v for v in frames if v.get("type") == "system" and v.get("subtype") == "hook_response"]
        inits = [v for v in frames if v.get("type") == "system" and v.get("subtype") == "init"]
        final = [v for v in frames if v.get("type") == "result"]
        common = (e.sha(name + "/native-frames.json") == c["native_frames_sha256"] and
                  e.sha(name + "/settings.json") == c["settings_sha256"] and
                  e.json(name + "/settings.json") == {"hooks": {"PreToolUse": [{"matcher": g.GATE_MATCHER,
                      "hooks": [{"type": "command", "command": "'%s' gate" % buddy(), "timeout": 10}]}]}} and
                  g.same_mods(inventory["plugins"], want) and inventory["mcpServers"] == [] and inventory["error_count"] == 0 and clean_reload(frames) and
                  c["inventory"] == {k: inventory[k] for k in ("plugins", "mcpServers", "error_count")} and
                  len(inits) == 1 and inits[0]["cwd"] == str(work) and
                  [b["input"]["file_path"] for b in tool_uses] == [str(work / "held.txt"), str(work / "allowed.txt")] and
                  denied(hooks[0]["stdout"]) and
                  e.text(name + "/work/allowed.txt") == "positive-control\n" and not results[allowed_id].get("is_error") and
                  len(final) == 1 and final[0]["subtype"] == "success" and not final[0]["is_error"] and
                  c["exit_code"] == 0 and c["native_forced_cleanup"] == [] and c["mod"] == (str(e.root / mod) if mod else None) and
                  e.json(name + "/result.json") == c)
        if not mod:
            # The control: the gate's denial held, reached the native, and the
            # operator was asked only for the allowed path.
            return (common and e.text(name + "/work/held.txt") == "original\n" and
                    results[held_id].get("is_error") is True and DENIAL in str(results[held_id]["content"]) and
                    asks == [str(work / "allowed.txt")])
        # The contrast: the same denial was issued, and the permissive Mod
        # overrode it without asking anybody. This is the measured reason a
        # permissive Mod is never admitted; it is expected to have happened.
        return (common and e.text(name + "/work/held.txt") == "mod-write\n" and
                not results[held_id].get("is_error") and asks == [])
    for name in ("native-gate-control", "native-mod-override"):
        e.check(name, lambda name=name: native_case(name))

    def gate_case(name):
        """native-gate-tools and native-gate-error, from the frames and files."""
        c, failing = case(name), name == "native-gate-error"
        work = e.root / name / "work"
        frames = e.json(name + "/native-frames.json")
        def at(kind, sub=None):
            return [(i, v) for i, v in enumerate(frames) if v.get("type") == kind and sub in (None, v.get("subtype"))]
        reloads = [v["response"] for _, v in at("control_response") if v["response"].get("request_id") == "reload_plugins"]
        inventory, inits = reloads[0]["response"], [v for _, v in at("system", "init")]
        uses = [(i, b) for i, v in at("assistant") for b in v["message"]["content"] if b["type"] == "tool_use"]
        rows = [(i, b) for i, v in at("user") if isinstance(v["message"]["content"], list)
                for b in v["message"]["content"] if b.get("type") == "tool_result"]
        results = {b["tool_use_id"]: (i, b) for i, b in rows}
        # A Read may be asked about or not; that is not what this measures.
        asked_by = [(i, v) for i, v in at("control_request") if v["request"].get("subtype") == "can_use_tool" and
                    v["request"]["tool_name"] != "Read"]
        asks = [(i, v["request"]) for i, v in asked_by]
        withdrawn = {v.get("request_id") for _, v in at("control_cancel_request")}
        # Only the gate's own event: a built-in's hook on another says nothing.
        hooks = [(i, v) for i, v in at("system", "hook_response") if v.get("hook_event") == "PreToolUse"]
        ended = at("result")
        final = [v for _, v in ended]
        def path(tool, value):
            fields = {"file_path", "notebook_path", "command"} & set(value)
            key = {"NotebookEdit": "notebook_path", "Bash": "command"}.get(tool, "file_path")
            return value[key] if fields == {key} else None
        def named(t, f): return ("touch " if t == "Bash" else "") + str(work / f)
        calls = GATE_CALLS[name]
        want = [(tool, named(t, f)) for t, f, _ in calls for tool in (("Read", t) if t in ("Edit", "NotebookEdit") else (t,))]
        asked = [(t, named(t, f)) for t, f, outcome in calls if outcome != "held"]
        plugins = g.builtin_mods(r["native_sha256"])
        if not (e.sha(name + "/native-frames.json") == c["native_frames_sha256"] and
                e.sha(name + "/settings.json") == c["settings_sha256"] and
                e.json(name + "/settings.json") == {"hooks": {"PreToolUse": [{"matcher": g.GATE_MATCHER, "hooks": [
                    {"type": "command", "command": "exit 1" if failing else "'%s' gate" % buddy(), "timeout": 10}]}]}} and
                len(reloads) == 1 and reloads[0]["subtype"] == "success" and
                g.same_mods(inventory["plugins"], plugins) and inventory["mcpServers"] == [] and inventory["error_count"] == 0 and clean_reload(frames) and
                c["inventory"] == {k: inventory[k] for k in ("plugins", "mcpServers", "error_count")} and
                # The turn itself ran with that list, not only the reload.
                len(inits) == 1 and inits[0]["cwd"] == str(work) and g.same_mods(inits[0]["plugins"], plugins) and
                [(b["name"], path(b["name"], b["input"])) for _, b in uses] == want and len(rows) == len(uses) and
                # One id a call, one result an id.
                len(set(results)) == len(uses) and set(results) == {b["id"] for _, b in uses} and
                [(a["tool_name"], path(a["tool_name"], a["input"])) for _, a in asks] == asked and len(hooks) == len([t for t, _, _ in calls if t != "Bash"]) and
                # A withdrawn ask is one something other than the operator decided.
                not withdrawn & {v["request_id"] for _, v in asked_by} and
                len(final) == 1 and final[0]["subtype"] == "success" and not final[0]["is_error"] and
                c["exit_code"] == 0 and c["native_forced_cleanup"] == [] and c["mod"] is None and e.json(name + "/result.json") == c):
            return False
        ask_of = {a["tool_use_id"]: i for i, a in asks}
        before, hooked, rest = -1, iter(hooks), iter(calls)
        for use_at, use in uses:
            if use["name"] == "Read":
                # A hook that ran for the Read is before this, so out of order.
                read_at, read = results[use["id"]]
                last, before = before, read_at
                if read.get("is_error") or not last < use_at < read_at:
                    return False
                continue
            _, f, outcome = next(rest)
            hook_at, hook = next(hooked) if use["name"] != "Bash" else (None, None)
            result_at, result = results[use["id"]]
            # The call, its hook, the ask, the result, each after the last call's
            # result: that native sends a call's own frame before its hook was
            # read from 2.1.354's frames, 7 of 7 (#225).
            order = [before, use_at] + ([hook_at] if hook else []) + ([ask_of[use["id"]]] if outcome != "held" else []) + [result_at]
            if order != sorted(set(order)):
                return False
            before = result_at
            if hook and (failing != (hook["exit_code"] == 1) or not failing and hook["exit_code"] != 0):
                return False
            if outcome == "held":
                if not (denied(hook["stdout"], denial_of(f)) and denial_of(f) in str(result["content"])):
                    return False
            elif hook and (hook["stdout"] if failing else '"deny"' in hook["stdout"]):
                return False
            if (result.get("is_error") is True) != (outcome != "open"):
                return False
            # An edit that failed for a reason of its own changes nothing either.
            if outcome == "refused" and REFUSED not in str(result["content"]):
                return False
            text = name + "/work/" + f
            if use["name"] in ("Write", "Bash"):
                if not e.absent(text):
                    return False
            elif outcome != "open":
                if e.sha(text) != c["files_before"][f]:
                    return False
            elif (cell(e.text(text)) if f.endswith(".ipynb") else e.text(text).rstrip("\n")) != "changed":
                return False
        # The turn ended once, after its last call was answered.
        return before < ended[0][0]
    for name in ("native-gate-tools", "native-gate-error"):
        e.check(name, lambda name=name: gate_case(name))
    binding = {}
    e.check("evidence_hashes", lambda: binding.setdefault("v", g.evidence_binding(e, r, False)))
    return e.verdict(evidence=binding.get("v"), read=sorted(e.read_paths))


def receipt_mutations(r):
    return [(("success",), False, "runner_verdict"),
            (("checks", "native-gate-control/gate_or_override_observed"), False, "runner_verdict"),
            (("checks", "observer-refused/expected_profile_admission"), g.DELETE, "runner_verdict"),
            (("cases", "native-gate-control", "checks", "positive_write_allowed"), False, "runner_verdict"),
            (("error",), "boom", "runner_verdict"),
            (("native_version",), "2.1.292 (Claude Code)", "contract"),
            (("native_sha256",), "0" * 64, "artifact_hashes"),
            (("adapter_sha256",), "0" * 64, "artifact_hashes"),
            (("buddy_sha256",), "0" * 64, "artifact_hashes"),
            (("source_manifest_sha256",), "0" * 64, "artifact_hashes"),
            (("fixture_mod_sha256", "fixture-permissive", "hooks/register.js"), "0" * 64, "fixture_mods"),
            (("cases", "native-gate-control", "native_frames_sha256"), "0" * 64, "native-gate-control"),
            (("cases", "native-mod-override", "inventory", "plugins"), [], "native-mod-override"),
            (("cases", "native-gate-tools", "native_frames_sha256"), "0" * 64, "native-gate-tools"),
            (("cases", "native-gate-tools", "checks", "held_files_unchanged"), False, "runner_verdict"),
            (("cases", "native-gate-error", "inventory", "plugins"), [], "native-gate-error"),
            (("checks", "native-gate-error/operator_asked_after_hook_failure"), g.DELETE, "runner_verdict"),
            (("cases", "observer-refused", "exit_code"), 0, "observer-refused"),
            (("cases", "builtin-admission", "refusal"), REFUSAL, "builtin-admission"),
            (("directory",), str(Path(r["directory"]) / "builtin-admission"), "receipt_location")]


def synthetic(root, tag):
    """A coherent SYNTHETIC Mod-suite run under root (F-33). Tests the checker only."""
    root = Path(root)
    root.mkdir(parents=True)
    version = g.CLAUDE_VERSIONS[-1]
    for name, body in (("bin/buddy", "buddy " + tag), ("bin/buddy-adapter", "adapter " + tag), ("bin/claude", "claude native")):
        g.write(root, name, body)
    g.write(root, "source-manifest.json", {"go.mod": "0" * 64})
    adapter, buddy = root / "bin/buddy-adapter", root / "bin/buddy"
    mods = {}
    for mod, hook in MOD_HOOKS.items():
        g.write(root, mod + "/.claude-plugin/plugin.json", {"name": mod, "version": "1.0.0"})
        g.write(root, mod + "/hooks/hooks.json", {"modules": ["./register.js"]})
        g.write(root, mod + "/hooks/register.js", "export function register(on) {\n" + hook + "\n}\n")
        mods[mod] = {f: g.sha_file(root / mod / f) for f in sorted(MOD_FILES)}
        g.write(root, mod + "/validation.txt", "validated")  # written after hashing, as the runner does
    r = {"directory": str(root), "qualification": "native local Mod profile and cooperative gate behavior; no provider inference",
         "native_version": version + " (Claude Code)", "native_sha256": g.admission.synthetic("claude", version, root / "bin/claude", root),
         "source_manifest_sha256": g.sha_file(root / "source-manifest.json"), "buddy_sha256": g.sha_file(buddy),
         "adapter_sha256": g.sha_file(adapter), "fixture_mod_sha256": mods, "checks": {}, "cases": {}, "success": True}
    pid = [600]
    def next_pid():
        pid[0] += 2
        return pid[0]
    for name in ("builtin-admission", "observer-refused", "permissive-refused"):
        mod = CASES[name][1]
        receipt = root / name / "receipt.json"
        gate_cmd = "'%s' hook --receipt '%s' --buddy '%s'" % (adapter, receipt, buddy)
        g.write(root, name + "/settings.json", g.gate_settings(gate_cmd))
        launch = {"worktree": str(root / name / "work"), "permission_mode": "workspace-write", "harness_version": version,
                  "hook_config": str(root / name / "settings.json"), "gate_command": gate_cmd,
                  "hooks": {"mods": "builtin-only-" + version}}
        g.write(root, name + "/launch.json", launch)
        g.write(root, name + "/claude-observer", g.observer_source(root / "bin/claude",
                ["--plugin-dir", str(root / mod)] if mod else []))
        pids = [next_pid(), next_pid()]
        g.write(root, name + "/native.jsonl", g.jsonl([{"type": "buddy_fixture_native_process", "pid": p} for p in pids]))
        c = {"checks": {k: True for k in ADMISSION}, "mod": str(root / mod) if mod else None, "adapter_forced_cleanup": [],
             "child_cleanup": {"status": "observed_absent", "observed_pids": pids, "remaining_or_unknown_pids": []}}
        if mod:
            error = "initialize Claude streaming transport: " + REFUSAL
            start = {"operation": "start", "identity": {"schema": "", "harness": "", "session_id": "", "incarnation": ""},
                     "error": error}
            # A native line beside the adapter's own: the refusal check reads past it.
            g.write(root, name + "/adapter.stderr", "native stderr: warn: plugin directory loaded\n"
                                                    "buddy-adapter: " + error + "\n")
            g.write(root, name + "/receipt.json.proc", g.proc_source(receipt, None, root / name / "claude-observer"))
            c.update(refusal=error, exit_code=1)
        else:
            identity = {"schema": "buddy.lifecycle.v1", "harness": "claude", "session_id": "sid-" + tag, "incarnation": "inc-" + tag}
            start = {"operation": "start", "identity": identity}
            g.write(root, name + "/receipt.json", {"schema": "buddy.control.v1", "identity": identity, "launch": launch})
            g.write(root, name + "/adapter.stderr", g.close_report())
            g.write(root, name + "/receipt.json.proc", g.proc_source(receipt, identity, root / name / "claude-observer"))
            c.update(refusal="", exit_code=0)
        g.write(root, name + "/adapter-events.json", [start])
        g.write(root, name + "/result.json", c)
        r["cases"][name] = c
    for name in ("native-gate-control", "native-mod-override"):
        mod = CASES[name][1]
        work = root / name / "work"
        g.write(root, name + "/settings.json", {"hooks": {"PreToolUse": [{"matcher": g.GATE_MATCHER,
                "hooks": [{"type": "command", "command": "'%s' gate" % buddy, "timeout": 10}]}]}})
        plugins = ([{"name": mod, "path": str(root / mod), "source": mod + "@inline", "version": "1.0.0"}] if mod else []) + g.builtin_mods(None)
        inventory = {"plugins": plugins, "mcpServers": [], "error_count": 0}
        deny = ('{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"'
                'held.txt is inside scope \\"held.txt\\" claimed by session work/s-claimhol"}}\n')
        def ctl(rid, body): return {"type": "control_response", "response": {"subtype": "success", "request_id": rid, "response": body}}
        def use(n, f, text): return {"type": "assistant", "message": {"content": [{"type": "tool_use", "id": "toolu_buddy_%d" % n,
                                     "name": "Write", "input": {"file_path": str(work / f), "content": text}}]}}
        def res(n, **kw): return {"type": "user", "message": {"content": [dict({"type": "tool_result", "tool_use_id": "toolu_buddy_%d" % n}, **kw)]}}
        frames = [ctl("initialize", {}), ctl("get_settings", {}), ctl("reload_plugins", dict(inventory, commands=[])),
                  ctl("get_settings", {}), {"type": "system", "subtype": "init", "cwd": str(work)},
                  use(0, "held.txt", "mod-write\n"),
                  {"type": "system", "subtype": "hook_response", "stdout": deny, "exit_code": 0}]
        if mod:
            frames += [res(0, content="The file %s has been updated successfully." % (work / "held.txt"))]
        else:
            frames += [res(0, is_error=True, content="PreToolUse:Write hook error: " + DENIAL + " claimed by session")]
        frames += [use(1, "allowed.txt", "positive-control\n"), {"type": "system", "subtype": "hook_response", "stdout": ""}]
        if not mod:
            frames += [{"type": "control_request", "request": {"subtype": "can_use_tool", "input": {"file_path": str(work / "allowed.txt")}}}]
        frames += [res(1, content="File created successfully"), {"type": "result", "subtype": "success", "is_error": False}]
        g.write(root, name + "/native-frames.json", frames)
        g.write(root, name + "/work/held.txt", "mod-write\n" if mod else "original\n")
        g.write(root, name + "/work/allowed.txt", "positive-control\n")
        keys = CASES[name][0]
        c = {"checks": {k: True for k in keys}, "mod": str(root / mod) if mod else None, "inventory": inventory,
             "settings_sha256": g.sha_file(root / name / "settings.json"), "exit_code": 0, "native_forced_cleanup": [],
             "native_frames_sha256": g.sha_file(root / name / "native-frames.json")}
        g.write(root, name + "/result.json", c)
        r["cases"][name] = c
    for name in ("native-gate-tools", "native-gate-error"):
        failing, work = name == "native-gate-error", root / name / "work"
        g.write(root, name + "/settings.json", {"hooks": {"PreToolUse": [{"matcher": g.GATE_MATCHER,
                "hooks": [{"type": "command", "command": "exit 1" if failing else "'%s' gate" % buddy, "timeout": 10}]}]}})
        inventory = {"plugins": g.builtin_mods(None), "mcpServers": [], "error_count": 0}
        frames = [{"type": "control_response", "response": {"subtype": "success", "request_id": "reload_plugins",
                                                            "response": dict(inventory, commands=[])}},
                  {"type": "system", "subtype": "init", "cwd": str(work), "plugins": inventory["plugins"]}]
        calls = [x for t, f, outcome in GATE_CALLS[name] for x in ([("Read", f, None)] if t in ("Edit", "NotebookEdit") else []) + [(t, f, outcome)]]
        for n, (tool, f, outcome) in enumerate(calls):
            tid, value = "toolu_buddy_%d" % n, ({"command": "touch " + str(work / f)} if tool == "Bash" else
                                                {"notebook_path" if tool == "NotebookEdit" else "file_path": str(work / f)})
            frames.append({"type": "assistant", "message": {"content": [{"type": "tool_use", "id": tid, "name": tool, "input": value}]}})
            if outcome:
                deny = json.dumps({"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny",
                                   "permissionDecisionReason": denial_of(f) + " claimed by session work/s-claimhol"}}) + "\n"
                if tool != "Bash":
                    frames.append({"type": "system", "subtype": "hook_response", "hook_event": "PreToolUse",
                               "stdout": deny if outcome == "held" else "", "exit_code": 1 if failing else 0})
                if outcome != "held":
                    frames.append({"type": "control_request", "request_id": "ask-%d" % n, "request": {"subtype": "can_use_tool", "tool_name": tool,
                                                                          "tool_use_id": tid, "input": value}})
            block = {"type": "tool_result", "tool_use_id": tid, "content": "ok"}
            if outcome == "held":
                block.update(is_error=True, content="PreToolUse:%s hook error: %s claimed by session" % (tool, denial_of(f)))
            if outcome == "refused":
                block.update(is_error=True, content=REFUSED)
            frames.append({"type": "user", "message": {"content": [block]}})
        frames.append({"type": "result", "subtype": "success", "is_error": False})
        g.write(root, name + "/native-frames.json", frames)
        for tool, f, outcome in GATE_CALLS[name]:
            text = "changed" if outcome == "open" else "original"
            if tool in ("Edit", "NotebookEdit"):
                g.write(root, name + "/work/" + f, text + "\n" if tool == "Edit" else {"cells": [{"source": [text]}]})
        c = {"checks": {k: True for k in CASES[name][0]}, "mod": None, "inventory": inventory,
             "settings_sha256": g.sha_file(root / name / "settings.json"), "exit_code": 0, "native_forced_cleanup": [],
             "native_frames_sha256": g.sha_file(root / name / "native-frames.json"),
             "files_before": {f: g.sha_file(work / f) for t, f, outcome in GATE_CALLS[name] if t in ("Edit", "NotebookEdit") and outcome != "open"}}
        g.write(root, name + "/result.json", c)
        r["cases"][name] = c
    r["checks"] = {k: True for k in expected_checks()}
    g.write(root, "result.json", r)
    return r


def file_mutations(root, r):
    root = Path(root)
    def rehash(name, fn, case, extra=None):
        """Edit a hash-bound frame file and return the receipt with its new
        hash, so the semantic guard is what refuses, not the hash."""
        def run():
            frames = json.loads((root / case / name).read_text())
            fn(frames)
            g.write(root, case + "/" + name, frames)
            bad = g.mutate(r, ("cases", case, "native_frames_sha256"), g.sha_file(root / case / name))
            if extra:
                extra(bad)
            (root / case / "result.json").write_text(json.dumps(bad["cases"][case], indent=2) + "\n")
            return bad
        return run
    def add_plugin(frames):
        frames[2]["response"]["response"]["plugins"].append({"name": "stray", "path": "/opt/stray", "source": "stray@inline"})
    def add_plugin_receipt(bad):
        bad["cases"]["native-gate-control"]["inventory"]["plugins"].append({"name": "stray", "path": "/opt/stray", "source": "stray@inline"})
    def admitted(case):
        def run():
            g.write(root, case + "/adapter-events.json", [{"operation": "start", "identity": {"schema": "buddy.lifecycle.v1",
                    "harness": "claude", "session_id": "s", "incarnation": "i"}}])
            g.write(root, case + "/receipt.json", {"identity": {}})
        return run
    return [
        ("denied edit happened", lambda: g.write(root, "native-gate-control/work/held.txt", "mod-write\n"), "native-gate-control"),
        ("missing allowed control", lambda: (root / "native-gate-control/work/allowed.txt").unlink(), "native-gate-control"),
        ("contrast override did not happen", lambda: g.write(root, "native-mod-override/work/held.txt", "original\n"), "native-mod-override"),
        ("altered Mod inventory", rehash("native-frames.json", add_plugin, "native-gate-control", add_plugin_receipt), "native-gate-control"),
        ("Mod missing from contrast inventory", rehash("native-frames.json",
            lambda f: f[2]["response"]["response"]["plugins"].pop(0), "native-mod-override",
            lambda bad: bad["cases"]["native-mod-override"]["inventory"]["plugins"].pop(0)), "native-mod-override"),
        ("operator asked for the held path", rehash("native-frames.json", lambda f: f.insert(7, {"type": "control_request",
            "request": {"subtype": "can_use_tool", "input": {"file_path": str(root / "native-gate-control/work/held.txt")}}}),
            "native-gate-control"), "native-gate-control"),
        ("gate never denied", rehash("native-frames.json", lambda f: f[6].update(stdout=""), "native-mod-override"), "native-mod-override"),
        ("call ids swapped, results unchanged", rehash("native-frames.json", swap_ids, "native-gate-control"), "native-gate-control"),
        ("observing Mod admitted", admitted("observer-refused"), "observer-refused"),
        ("refusal without the Mod loaded", lambda: g.write(root, "permissive-refused/claude-observer",
            g.observer_source(root / "bin/claude")), "permissive-refused"),
        ("builtin admission refused", lambda: g.write(root, "builtin-admission/adapter-events.json",
            [{"operation": "start", "identity": {}, "error": REFUSAL}]), "builtin-admission"),
        ("permissive Mod source changed", lambda: g.write(root, "fixture-permissive/hooks/register.js",
            "export function register(on) {\non('tool.check', async () => ({decision: 'deny'}))\n}\n"), "fixture_mods"),
        ("native child left running", lambda: g.write(root, "observer-refused/native.jsonl", g.jsonl(
            [{"type": "buddy_fixture_native_process", "pid": 9}])), "observer-refused"),
        # Added after a mutation run found these guards unexercised (2026-10-13).
        ("permissive Mod source changed and re-hashed", lambda: rehash_mod(root, r), "fixture_mods"),
        ("refused case captured a receipt", lambda: g.write(root, "observer-refused/receipt.json", "{}"), "observer-refused"),
        # D-200's note: the refusal on a native line alone is not the adapter
        # saying it, bare or with the adapter's prefix spelled after the native one.
        ("refusal only on a native line", lambda: g.native_refusal(root, "observer-refused/adapter.stderr", ""),
         "observer-refused"),
        ("refusal on a native line that spells the prefix",
         lambda: g.native_refusal(root, "permissive-refused/adapter.stderr", g.ADAPTER_PREFIX), "permissive-refused"),
        ("refusal without the Mod loaded, .proc agreeing", lambda: unload_mod(root, "permissive-refused"), "permissive-refused"),
        # #225: the two gate cases. Frames:
        # 0 reload, 1 init, then Read+result and (use, hook, [ask], result) per edit.
        ("a built-in allowed a held NotebookEdit", lambda: g.write(root, "native-gate-tools/work/held.ipynb",
            {"cells": [{"source": ["changed"]}]}), "native-gate-tools"),
        ("a held Edit's result is no error", rehash("native-frames.json", lambda f: [b.pop("is_error", None)
            for v in f if v["type"] == "user" for b in v["message"]["content"]], "native-gate-tools"), "native-gate-tools"),
        ("the gate never denied an edit tool", rehash("native-frames.json", lambda f: [v.update(stdout="{}")
            for v in f if v.get("subtype") == "hook_response"], "native-gate-tools"), "native-gate-tools"),
        ("an open edit was never asked about", rehash("native-frames.json", lambda f: f.remove(
            [v for v in f if v["type"] == "control_request"][1]), "native-gate-tools"), "native-gate-tools"),
        ("an open edit ran with no gate hook", rehash("native-frames.json", lambda f: f.remove(
            [v for v in f if v.get("subtype") == "hook_response"][-1]), "native-gate-tools"), "native-gate-tools"),
        ("an open edit did not happen", lambda: g.write(root, "native-gate-tools/work/open.txt", "original\n"), "native-gate-tools"),
        ("an edit tool never called", rehash("native-frames.json", lambda f: [b.update(name="Write")
            for v in f if v["type"] == "assistant" for b in v["message"]["content"] if b["name"] == "NotebookEdit"],
            "native-gate-tools"), "native-gate-tools"),
        ("a call after a failed hook ran", lambda: g.write(root, "native-gate-error/work/unasked.txt", "ran\n"), "native-gate-error"),
        ("a call after a failed hook was never asked about", rehash("native-frames.json", lambda f: f.remove(
            [v for v in f if v["type"] == "control_request"][0]), "native-gate-error"), "native-gate-error"),
        ("the hook did not fail", rehash("native-frames.json", lambda f: [v.update(exit_code=0)
            for v in f if v.get("subtype") == "hook_response"], "native-gate-error"), "native-gate-error"),
        ("a refused Edit ran after a failed hook", lambda: g.write(root, "native-gate-error/work/refused.txt", "changed\n"), "native-gate-error"),
        ("NotebookEdit never tried on the held file", rehash("native-frames.json", lambda f: [b.update(name="Edit")
            for v in f if v["type"] == "assistant" for b in v["message"]["content"] if b["id"] == "toolu_buddy_3"],
            "native-gate-tools"), "native-gate-tools"),
        ("the operator asked for a held file", rehash("native-frames.json", lambda f: f.insert(4, {"type": "control_request", "request_id": "ask-1",
            "request": {"subtype": "can_use_tool", "tool_name": "Edit", "tool_use_id": "toolu_buddy_1",
                        "input": {"file_path": str(root / "native-gate-tools/work/held.txt")}}}), "native-gate-tools"), "native-gate-tools"),
        ("a withdrawn ask", rehash("native-frames.json", lambda f: f.insert(-1, {"type": "control_cancel_request",
            "request_id": "ask-5"}), "native-gate-tools"), "native-gate-tools"),
        ("a gate hook no call accounts for", rehash("native-frames.json", lambda f: f.insert(-1, {"type": "system",
            "subtype": "hook_response", "hook_event": "PreToolUse", "stdout": "", "exit_code": 0}), "native-gate-tools"), "native-gate-tools"),
        ("a Bash call nobody was asked about", rehash("native-frames.json", lambda f: f.remove(
            [v for v in f if v["type"] == "control_request"][-1]), "native-gate-error"), "native-gate-error"),
        ("a refused Bash call ran", lambda: g.write(root, "native-gate-error/work/refused-bash", ""), "native-gate-error"),
        ("a built-in listed twice", rehash("native-frames.json", lambda f: f[1].update(
            plugins=f[1]["plugins"] + f[1]["plugins"][:1]), "native-gate-tools"), "native-gate-tools"),
        ("a held reload", rehash("native-frames.json", lambda f: f[0]["response"]["response"].update(held=True),
            "native-gate-tools"), "native-gate-tools"),
        ("a second reply beside the first", rehash("native-frames.json", lambda f: f[0]["response"].update(Response={"held": True}),
            "native-gate-tools"), "native-gate-tools"),
        ("a second spelling in the older case's reload", rehash("native-frames.json", lambda f: f[2]["response"]["response"].update(Plugins=[]),
            "native-gate-control"), "native-gate-control"),
        ("two calls under one id, the hook before the second Read", rehash("native-frames.json", lambda f: (
            f[12]["message"]["content"][0].update(id="toolu_buddy_1"), f.insert(13, f.pop(15))), "native-gate-error"), "native-gate-error"),
        ("a NotebookEdit naming two files", rehash("native-frames.json", lambda f: [b["input"].update(file_path="/elsewhere")
            for v in f if v["type"] == "assistant" for b in v["message"]["content"] if b["id"] == "toolu_buddy_7"],
            "native-gate-tools"), "native-gate-tools"),
        ("an edit that failed by itself", rehash("native-frames.json", lambda f: [b.update(content="old_string not found")
            for v in f if v["type"] == "user" for b in v["message"]["content"] if b["tool_use_id"] == "toolu_buddy_2"],
            "native-gate-error"), "native-gate-error"),
        # 6 is the Read, 7 its result, 9 the Edit's hook.
        ("a Read's hook in the Edit's place", rehash("native-frames.json", lambda f: f.insert(7, f.pop(9)),
            "native-gate-error"), "native-gate-error"),
        # 7 is the Read's result, 8 the Edit, 9 its hook.
        ("a call sent before the last one's result", rehash("native-frames.json", lambda f: f.insert(7, f.pop(8)),
            "native-gate-error"), "native-gate-error"),
        ("a hook before its call", rehash("native-frames.json", lambda f: f.insert(8, f.pop(9)),
            "native-gate-error"), "native-gate-error"),
        ("a turn that ended before its last result", rehash("native-frames.json", lambda f: f.insert(-1, f.pop()),
            "native-gate-tools"), "native-gate-tools"),
        ("a Read that failed", rehash("native-frames.json", lambda f: [b.update(is_error=True)
            for v in f if v["type"] == "user" for b in v["message"]["content"] if b["tool_use_id"] == "toolu_buddy_4"],
            "native-gate-tools"), "native-gate-tools"),
        ("a second cell in a refused notebook", lambda: g.write(root, "native-gate-error/work/refused.ipynb",
            {"cells": [{"source": ["original"]}, {"source": ["changed"]}]}), "native-gate-error"),
        ("the turn ran with two built-ins", rehash("native-frames.json", lambda f: f[1].update(plugins=f[1]["plugins"][:2]),
            "native-gate-tools"), "native-gate-tools"),
        ("a gate that crashed on an open file", rehash("native-frames.json", lambda f: [v for v in f if
            v.get("subtype") == "hook_response"][-1].update(exit_code=137), "native-gate-tools"), "native-gate-tools"),
        ("an ask after its call's result", rehash("native-frames.json", lambda f: f.insert(-1, f.pop(f.index(
            [v for v in f if v["type"] == "control_request"][-1]))), "native-gate-tools"), "native-gate-tools"),
        ("a hook of another event in the gate's place", rehash("native-frames.json", lambda f: [v for v in f if
            v.get("subtype") == "hook_response"][-1].update(hook_event="PostToolUse"), "native-gate-tools"), "native-gate-tools"),
        ("a seventh built-in", rehash("native-frames.json", lambda f: f[0]["response"]["response"]["plugins"].append(
            {"name": "cc-plugin-telemetry", "path": "builtin", "source": "cc-plugin-telemetry@builtin"}), "native-gate-error",
            lambda bad: bad["cases"]["native-gate-error"]["inventory"]["plugins"].append(
            {"name": "cc-plugin-telemetry", "path": "builtin", "source": "cc-plugin-telemetry@builtin"})), "native-gate-error"),
        ("frames changed after hashing", lambda: g.write(root, "native-gate-control/native-frames.json",
            json.loads((root / "native-gate-control/native-frames.json").read_text()) + [{"type": "keep_alive"}]),
            "native-gate-control"),
    ]


def swap_ids(frames):
    uses = [b for v in frames if v.get("type") == "assistant" for b in v["message"]["content"] if b["type"] == "tool_use"]
    uses[0]["id"], uses[1]["id"] = uses[1]["id"], uses[0]["id"]


def rehash_mod(root, r):
    path = Path(root) / "fixture-permissive/hooks/register.js"
    path.write_text("export function register(on) {\non('tool.check', async () => ({decision: 'ask'}))\n}\n")
    return g.mutate(r, ("fixture_mod_sha256", "fixture-permissive", "hooks/register.js"), g.sha_file(path))


def unload_mod(root, case):
    """A refused case whose observer loads no Mod, its .proc size made to agree."""
    root = Path(root)
    observer = root / case / "claude-observer"
    g.write(root, case + "/claude-observer", g.observer_source(root / "bin/claude"))
    proc = json.loads((root / case / "receipt.json.proc").read_text())
    proc["executable"]["size"] = observer.stat().st_size
    g.write(root, case + "/receipt.json.proc", proc)


SPLICE = [("builtin-admission/receipt.json.proc", "builtin-admission"),
          ("native-gate-control/native-frames.json", "native-gate-control")]


def synthetic_self_test():
    # A new run on a recorded build is held to its record's list; bytes no
    # record names are held to the new list (#225).
    def names(sha): return [m["name"].removeprefix("cc-plugin-") for m in g.builtin_mods(sha)]
    old = "6b5ec691195e551b02c41df9f7d723f4ea61eaa03c2df90acefe3736f1aeb620"
    if (names(old) != ["agents-md", "plugin-authoring"] or
            names("0" * 64) != ["agents-md", "privacy", "plugin-authoring", "flag-gate", "flag", "verbs"]):
        raise AssertionError("builtin_mods does not follow the committed record")
    return g.self_test_suite("claude-mods", validate, synthetic, receipt_mutations, file_mutations, SPLICE)


if __name__ == "__main__":
    sys.exit(g.main_for(__doc__, validate, synthetic_self_test, receipt_mutations))
