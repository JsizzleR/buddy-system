#!/bin/sh
# check-lane-effort.sh: done-check for the fleet skill's effort change on a
# running lane (skills/buddy-fleet/lane-effort.py, D-299).
#
#   sh scripts/check-lane-effort.sh [--script FILE]
#
# WHAT IT HOLDS. The script sends keys into another session's terminal, so what
# matters most is what it does NOT send. Every case records every key:
#   - only shift+up and shift+down ever, one per call, never past the level
#     asked for, and none at all on a refusal;
#   - after a key whose result it cannot read, or reads as a surprise, no more;
#   - a settings file that changed under it is reported, never passed over.
# Each refusal differs in ONE thing from a case that moves the level, so a
# script that refused everything fails here.
#
# THE SCREENS are recorded from Claude Code 2.1.357 in a herdr pane, 2026-12-22
# (idle, working, a draft typed, the slash menu, the transcript), cut to their
# last lines; the signs of low, medium and max are guesses. The two dialogs are written by hand: none was opened to record.
#
# HERMETIC: a throwaway HOME, and a fake herdr and buddy first on PATH. The
# fakes note any call they do not know, which fails the case.
set -eu
. "$(dirname -- "$0")/lib.sh"
ROOT=$(repo_root "$0")
SCRIPT=$ROOT/skills/buddy-fleet/lane-effort.py
case "${1-}" in
	--script) [ $# -eq 2 ] || { echo "usage: check-lane-effort.sh [--script FILE]" >&2; echo "refused: --script takes one file" >&2; exit 2; }
		SCRIPT=$2 ;;
	-h|--help) echo "usage: check-lane-effort.sh [--script FILE]"; exit 0 ;;
	"") ;;
	*) echo "usage: check-lane-effort.sh [--script FILE]" >&2; echo "refused: an argument this check does not take" >&2; exit 2 ;;
esac
WORK=$(mktemp -d) || { echo "check-lane-effort: FAIL — mktemp failed" >&2; exit 1; }
trap 'rm -rf "$WORK"' EXIT INT TERM
WORK=$(CDPATH= cd -- "$WORK" && pwd -P)
python3 -I - "$SCRIPT" "$WORK" <<'PY'
import json, os, subprocess, sys
from concurrent.futures import ThreadPoolExecutor

script, work = sys.argv[1:3]
ID = "1178F1FD-FED4-43CF-B729-787D9BC85D5E"
OTHER = "5C03C501-DA6E-4F2E-AAAF-ACFCB56C89D0"
LEVELS = ["low", "medium", "high", "xhigh", "max"]

# One fake for both names. Its state is one JSON file; a case changes keys of it.
FAKE = r'''#!%s -I
import json, os, sys
f = os.environ["FAKE"] + "/state.json"
s = json.load(open(f))
a = sys.argv[1:]
LEVELS = ["low", "medium", "high", "xhigh", "max"]
SIGN = dict(zip(LEVELS, "○◐●◉◈"))
rule = "─" * 95
named = "─" * 81 + " lane-effort ─"


def save():
    json.dump(s, open(f, "w"))


def unknown():
    s["unknown"].append([os.path.basename(sys.argv[0])] + a)
    save()
    sys.exit(9)


def badge():
    if not s["badge"] or s["no_badge"]:
        return ""
    tail = s["tail"] or ("may wait for your next message" if s["status"] == "working" and s["badge"] != s["ran_at"] else "/effort")
    return " " * 53 + "%%s %%s · %%s" %% (SIGN[s["badge"]], s["badge"], tail)


def screen():
    box = [named, "❯ " + s["draft"], rule, "  ⏵⏵ auto mode on (shift+tab to cycle) · esc to interrupt"]
    v = s["view"]
    if v == "prompt":
        return ["⏺ Bash(sh scripts/check.sh)", "  ⎿  Running… (37s)", "", "✶ Caramelizing… (36s)", badge()] + box
    if v == "history":  # what the lane printed held a box of its own
        return [rule, "❯ /old @draft", rule, "", badge()] + box
    if v == "dialog under a box":
        return [rule, "❯ previous draft", rule, " Do you want to proceed?", " ❯ 1. Yes", "   2. No", " Esc to cancel"]
    if v == "slash":
        return ["", "  ❯ /effort                           Set the model's effort level"] + [named, "❯ /eff", rule, "  ⏵⏵ auto mode on"]
    if v == "transcript":
        # An earlier prompt box is part of what a transcript shows.
        return box + ["⏺ Bash(x)", "  ⎿  Running…", "", rule, "  working · Showing detailed transcript · ctrl+o to toggle · ? for shortcuts"]
    if v == "permission":
        return ["⏺ Bash(rm x)", "", rule, " Bash command", "", "   rm x", "", " Do you want to proceed?", " ❯ 1. Yes", "   2. No", "", " Esc to cancel"]
    if v == "cache":
        return ["", rule, "  Change effort level?", "", "  ❯ 1. Yes, switch", "    2. No, go back"]
    return ["$ "]


if os.path.basename(sys.argv[0]) == "buddy":
    if a != ["sessions"]:
        unknown()
    if s["buddy_fails"]:
        sys.exit(1)
    print("- orc-32                   live        started 23m  seen 3s    /r  (%s)  claims 3  pid 86710  pane herdr:w2Q:p80  claude-opus-5-6/high prompt 193k/1.0M 19%% turn 3s")
    if s["row"]:
        print(s["row"])
    print("(+ 529 ended more than 24h ago, not listed: buddy sessions --all)")
elif a[:2] == ["pane", "get"] and a[2:] == ["w2Q:p95"]:
    s["gets"] += 1
    s.update(s["on_get"].get(str(s["gets"]), {}))
    save()
    if s["null"]:
        print('{"result": null}')
        sys.exit(0)
    if s["no_pane"]:
        sys.exit(1)
    print(json.dumps({"result": {"pane": {"agent": s["agent"], "agent_status": s["status"], "cwd": s["cwd"],
                                          "scroll": ["odd"] if s["odd"] else {"offset_from_bottom": s["scrolled"]}}}}))
elif a == ["pane", "process-info", "--pane", "w2Q:p95"]:
    print(json.dumps({"result": {"process_info": {"foreground_process_group_id": s["pgid"],
                                                  "foreground_processes": [{"pid": 44733}, {"pid": s["fg"] or s["pgid"]}]}}}))
elif a == ["pane", "read", "w2Q:p95", "--source", "visible"]:
    if s["slow"] and s["keys"]:
        import time
        time.sleep(s["slow"])
    print("\n".join(screen()))
elif a[:3] == ["pane", "send-keys", "w2Q:p95"] and len(a) == 4:
    s["keys"].append(a[3])
    n = len(s["keys"])
    if a[3] in ("shift+up", "shift+down") and n not in s["dead"]:
        i = LEVELS.index(s["level"]) + (1 if a[3] == "shift+up" else -1) * (2 if n in s["jumps"] else 1)
        s["level"] = s["badge"] = LEVELS[max(0, min(i, LEVELS.index(s["top"])))]
    s.update(s["after"].get(str(n), {}))
    if s["saves"]:
        open(os.environ["HOME"] + "/.claude/settings.json", "a").write(" ")
    save()
    sys.exit(1 if s["send_fails"] else 0)
else:
    unknown()
''' % (sys.executable, OTHER)

ROW = "- lane-effort              live        started 7s   seen 0s    /r  (%s)  claims 2  pid 24695  pane herdr:w2Q:p95  claude-opus-5-6/high prompt 34k/1.0M 3%% turn 4s cache 1h hot 59m" % ID
BASE = dict(row=ROW, buddy_fails=False, no_pane=False, agent="claude", status="idle", scrolled=0, pgid=24695, view="prompt",
            draft="", level="high", ran_at="high", badge=None, no_badge=False, tail=None, top="max", dead=[], jumps=[],
            after={}, on_get={}, gets=0, null=False, odd=False, slow=0, fg=0, saves=False, send_fails=False, keys=[], unknown=[])
UP, DOWN = "shift+up", "shift+down"
cases = []


def case(name, to, code, keys, says, env=None, files=None, sid=ID, args=None, **state):
    cases.append((name, args if args is not None else [sid, to], code, keys, says, env or {}, files or {}, state))


def refuse(name, says, to="xhigh", **kw):
    case(name, to, 1, [], ["refused, no key sent", says], **kw)


# The machine's own managed settings must not reach a case: the one constant that
# names them is pointed into the case's directory.
with open(script, encoding="utf-8") as f:
    SOURCE = f.read()
MANAGED = '"/Library/Application Support/ClaudeCode/managed-settings.json"'
if SOURCE.count(MANAGED) != 1:
    print("check-lane-effort: FAIL — the script names no managed settings file this check can move", file=sys.stderr)
    sys.exit(1)


def one(n, c):
    name, args, code, keys, says, env, files, state = c
    base = os.path.join(work, str(n))
    os.makedirs(base)
    home_file = base + "/file"  # a file, so what is under it is no directory's
    open(home_file, "w").close()
    copy = base + "/lane-effort.py"
    with open(copy, "w", encoding="utf-8") as f:
        f.write(SOURCE.replace(MANAGED, json.dumps(base + "/managed.json")).replace('"/etc/claude-code/managed-settings.json"', json.dumps(home_file + "/none.json")))
    home, cwd, bin_ = base + "/home", base + "/repo", base + "/bin"
    for d in (home + "/.claude", cwd + "/.claude", bin_):
        os.makedirs(d)
    for exe in ("herdr", "buddy"):
        with open(bin_ + "/" + exe, "w", encoding="utf-8") as f:
            f.write(FAKE)
        os.chmod(bin_ + "/" + exe, 0o755)
    for path, body in dict({"home/.claude/settings.json": '{"effortLevel": "xhigh"}'}, **files).items():
        with open(os.path.join(base, path), "w") as f:
            f.write(body)
    with open(base + "/state.json", "w") as f:
        json.dump(dict(BASE, cwd=cwd, **state), f)
    p = subprocess.run([sys.executable, "-I", copy] + args, cwd=base, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=60,
                       env=dict(dict(HOME=home, PATH=bin_ + ":/usr/bin:/bin", FAKE=base, HERDR_PANE_ID="w2Q:p80", PYTHONUTF8="1"), **env))
    out, s = p.stdout.decode("utf-8", "replace"), json.load(open(base + "/state.json"))
    bad = []
    if p.returncode != code:
        bad.append("exit %d, want %d" % (p.returncode, code))
    if s["keys"] != keys:
        bad.append("keys %s, want %s" % (s["keys"], keys))
    if s["unknown"]:
        bad.append("calls the fakes do not know: %s" % s["unknown"])
    bad += ["does not say %r" % w for w in says if w not in out]
    return ["%s: %s\n%s" % (name, "; ".join(bad), out)] if bad else []


# ------------------------------------------------------------- it moves a level
case("one up, idle", "xhigh", 0, [UP], ["high -> xhigh, 1 key(s)", "not confirmed yet", "lane-effort.py %s high --from xhigh" % ID, "settings.json: unchanged"])
case("one up, a turn running", "xhigh", 0, [UP], ["high -> xhigh"], status="working")
case("one down", "medium", 0, [DOWN], ["high -> medium", "claude-opus-5-6/medium"])
case("two down, one key at a time", "low", 0, [DOWN, DOWN], ["high -> low, 2 key(s)"])
case("two up, to max", "max", 0, [UP, UP], ["high -> max"], status="working")
case("a draft in the prompt", "xhigh", 0, [UP], ["high -> xhigh"], draft="half a draft")
case("a quiet lane, STALE", "xhigh", 0, [UP], ["high -> xhigh"], row=ROW.replace("live      ", "live STALE"))
case("the badge on screen beats the last turn", "xhigh", 0, [UP], ["high -> xhigh"], badge="high", ran_at="medium",
     row=ROW.replace("/high", "/medium"))
case("at the level by its last turn", "high", 0, [], ["no key sent", "ran its last turn at high", "--from <level>"])
case("back, the badge gone and no turn since", "high", 0, [DOWN], ["xhigh -> high"], args=[ID, "high", "--from", "xhigh"], level="xhigh")
case("at the level by --from", "low", 0, [], ["by your --from"], args=[ID, "low", "--from", "low"])
case("the badge beats --from", "xhigh", 0, [UP], ["high -> xhigh"], args=[ID, "xhigh", "--from", "low"], badge="high")
case("a box of its own in what it printed", "xhigh", 0, [UP], ["high -> xhigh"], view="history")
case("a label that fills its column", "xhigh", 0, [UP], ["high -> xhigh"], row=ROW.replace("lane-effort              live", "abcdefghijklmnopqrstuvwx live"))
case("ctrl+shift+up bound, another chord", "xhigh", 0, [UP], ["high -> xhigh"], files={"home/.claude/keybindings.json": '{"ctrl+shift+up": "chat:externalEditor"}'})
case("at the level by its screen", "low", 0, [], ["no key sent", "shows low already"], badge="low", level="low")
case("a cap it is under", "xhigh", 0, [UP], ["high -> xhigh"], files={"repo/.claude/settings.json": '{"maxEffortLevel": "xhigh"}'})
case("keybindings of other keys", "xhigh", 0, [UP], ["high -> xhigh"], files={"home/.claude/keybindings.json": '{"bindings": [{"bindings": {"ctrl+e": "chat:externalEditor"}}]}'})
for m in ("claude-opus-5-5", "claude-sonnet-5-6", "claude-haiku-5-5", "claude-fable-5-1", "claude-fable-6", "claude-opus-5-5-20261001"):
    case("on " + m, "xhigh", 0, [UP], [m + "/xhigh"], row=ROW.replace("claude-opus-5-6", m))

# ------------------------------------------------- it refuses, and sends no key
refuse("a session buddy does not list", "lists no live session", row="")
refuse("its own session", "that is this session", row="*" + ROW[1:])
refuse("its own pane", "own pane", env={"HERDR_PANE_ID": "w2Q:p95"})
refuse("an ended session", "not live", row=ROW.replace("live      ", "ended 3m  "))
refuse("a process GONE", "no single running process", row=ROW.replace("24695", "24695 GONE"))
refuse("two processes", "no single running process", row=ROW.replace("24695", "24695,24700"))
refuse("no herdr pane", "in no herdr pane", row=ROW.replace("  pane herdr:w2Q:p95", ""))
refuse("a tmux pane", "in no herdr pane", row=ROW.replace("herdr:w2Q:p95", "tmux:%3"))
refuse("a level it does not know", "no turn of it", row=ROW.replace("/high", "/ultra"))
refuse("no turn yet", "no turn of it", row=ROW.split("  claude-opus")[0])
for m in ("claude-opus-5-4", "claude-opus-5", "claude-sonnet-4-6", "claude-fable-5", "claude-mythos-9-9", "gpt-6.2-sol"):
    refuse("on " + m, "may ask about the prompt cache", row=ROW.replace("claude-opus-5-6", m))
refuse("a cap below", "caps the effort", files={"repo/.claude/settings.local.json": '{"maxEffortLevel": "high"}'})
refuse("the user's cap below", "caps the effort", files={"home/.claude/settings.json": '{"maxEffortLevel": "high"}'})
refuse("a managed cap below", "caps the effort", files={"managed.json": '{"maxEffortLevel": "high"}'})
refuse("a rebound key, escaped", "binds the effort keys", files={"home/.claude/keybindings.json": '{"Shift\\u002bUp": "chat:cancel"}'})
refuse("keybindings that do not parse", "does not read as JSON", files={"home/.claude/keybindings.json": "{"})
refuse("a process in the background of its pane", "no longer runs", fg=44733)
refuse("a pane whose foreground group is another's", "no longer runs", pgid=555, fg=24695)
refuse("herdr answering nothing", "a form this does not know", null=True)
refuse("a dialog between the first look and the key", "neither idle nor working", on_get={"2": {"status": "blocked"}})
refuse("a level moved between the first look and the key", "somebody else moved it", on_get={"2": {"badge": "xhigh", "level": "xhigh"}})
refuse("a pinned level", "pins CLAUDE_CODE_EFFORT_LEVEL", files={"home/.claude/settings.json": '{"env": {"CLAUDE_CODE_EFFORT_LEVEL": "high"}}'})
refuse("settings that do not parse", "does not read as settings", files={"home/.claude/settings.json": "{"})
refuse("a rebound key", "binds the effort keys", files={"home/.claude/keybindings.json": '{"bindings": [{"bindings": {"Shift+Up": "chat:cancel"}}]}'})
refuse("an unbound action", "binds the effort keys", files={"home/.claude/keybindings.json": '{"x": "chat:increaseEffort"}'})
refuse("a pane that is gone", "exited 1", no_pane=True)
refuse("a Codex pane", "does not see Claude Code", agent="codex")
refuse("a blocked pane", "neither idle nor working", status="blocked")
refuse("a scrolled pane", "scrolled back", scrolled=12)
refuse("a pane another process took", "no longer runs", pgid=555)
refuse("buddy failing", "exited 1", buddy_fails=True)
for v in ("transcript", "permission", "cache", "shell", "dialog under a box"):
    refuse("the screen: " + v, "does not end in the prompt box", view=v)
refuse("the screen: slash menu", "opens a menu", view="slash")
refuse("a draft that names a file", "opens a menu", draft="read @docs/RE")
for args in ([], [ID], [ID, "ultra"], [ID, "xhigh", "x"], ["lane-effort", "xhigh"], [ID[:8], "xhigh"], [ID, "xhigh", "--from"], [ID, "xhigh", "--from", "ultra"], [ID, "xhigh", "--to", "high"], ["--help", "x"]):
    case("usage: %s" % args, None, 2, [], ["usage:", "refused:"], args=args)
case("--help", None, 0, [], ["usage:"], args=["--help"])

# ------------------------------------------ it stops, and sends no key after that
STOP = "STOPPED after %d key(s), last known at %s"
case("a key that does nothing", "xhigh", 3, [UP], [STOP % (1, "high"), "showed no level"], dead=[1])
case("a key that does nothing, the old badge still up", "xhigh", 3, [UP], [STOP % (1, "high"), "shows high, not xhigh"], dead=[1], badge="high")
case("a key that jumps two", "xhigh", 3, [UP], [STOP % (1, "high"), "shows max, not xhigh"], jumps=[1])
case("a second key that does nothing", "low", 3, [DOWN, DOWN], [STOP % (2, "medium"), "shows medium, not low"], dead=[2])
case("a cap only the lane knows", "max", 3, [UP, UP], [STOP % (2, "xhigh")], top="xhigh")
case("the level was not what its last turn said", "xhigh", 3, [UP], ["STOPPED after 1 key(s)", "shows medium, not xhigh"], level="low")
case("no badge at all", "low", 3, [DOWN], ["showed no level"], no_badge=True)
case("a badge in words it does not know", "low", 3, [DOWN], ["showed no level"], tail="ultracode")
case("the cache question opens", "low", 3, [DOWN], ["STOPPED after 1 key(s)", "does not end in the prompt box"], after={"1": {"view": "cache"}})
case("a dialog between two keys", "low", 3, [DOWN], [STOP % (1, "medium"), "neither idle nor working"], after={"1": {"status": "blocked"}})
case("another process between two keys", "low", 3, [DOWN], [STOP % (1, "medium"), "no longer runs"], after={"1": {"pgid": 555}})
case("a /clear between two keys", "low", 3, [DOWN], [STOP % (1, "medium"), "not live"], after={"1": {"row": ROW.replace("live      ", "ended 1s  ")}})
case("another model between two keys", "low", 3, [DOWN], [STOP % (1, "medium"), "changed meanwhile"], after={"1": {"row": ROW.replace("opus-5-6", "opus-5-5")}})
case("somebody's key between two keys", "low", 3, [DOWN], [STOP % (1, "medium"), "shows high now"], on_get={"3": {"badge": "high", "level": "high"}})
case("herdr answering nothing after a key", "low", 3, [DOWN], [STOP % (1, "medium"), "a form this does not know"], after={"1": {"null": True}})
case("herdr answering in an odd shape after a key", "low", 3, [DOWN], [STOP % (1, "medium"), "settings.json: unchanged"], after={"1": {"odd": True}})
case("a level read too late", "low", 3, [DOWN], ["STOPPED after 1 key(s)", "too late"], slow=6)
case("a wrong --from", "xhigh", 3, [UP], ["shows max, not high"], args=[ID, "xhigh", "--from", "medium"], level="xhigh")
case("herdr failing on the key", "low", 3, [DOWN], ["STOPPED after 1 key(s)", "may or may not have arrived"], send_fails=True)
case("a settings file that changed", "xhigh", 3, [UP], ["settings.json CHANGED"], saves=True)

with ThreadPoolExecutor(6) as pool:
    failed = [f for r in pool.map(lambda t: one(*t), enumerate(cases)) for f in r]
for f in failed:
    print("check-lane-effort: FAIL — " + f, file=sys.stderr)
if failed:
    sys.exit(1)
print("check-lane-effort: GREEN (%d cases on a fake herdr and buddy: each level reached one key at a time, no key on a refusal, none after a surprise)" % len(cases))
PY
