#!/usr/bin/env python3
# lane-effort.py: moves a running Claude Code lane's effort, for that session only.
# Python 3.8+, stdlib only, run as `python3 -I lane-effort.py <session id> <level> [--from LEVEL]`.
#
# WHY A KEY. Claude Code has one way to change a running session's effort that lasts for the
# session only and that a second session can reach: Shift+Up and Shift+Down in the lane's own
# prompt, one level each. A typed `/effort <level>` SAVES that level as the person's default for
# the model, so this never types it, nor any text, nor Enter. The other routes, and why each was
# refused, are in the decision entry on changing a running lane's effort.
#
# A COORDINATOR'S SCRIPT, NOT A VERB. buddy launches, wakes and types into nothing (D-027); this
# runs under the caller's own permission rules, like the herdr lines of the fleet skill.
#
# THE SCREEN IS THE ONLY WITNESS. After each key Claude Code shows the new level for about ten
# seconds above the prompt, `◉ xhigh · /effort`, or `◉ xhigh · may wait for your next message`
# while a turn runs. So: one key, read that badge, and only then the next key. A badge that names
# another level, or none in time, stops it with what was last seen. It never sends a key to undo:
# where the level is not known, a second key makes it less known.
#
# WHERE IT STARTS FROM is the badge, if one is up; else --from, else the lane's last turn. The
# last two can be out of date (somebody moved the level and no turn has run since), and nothing on
# the screen says so. The first key's badge does: a wrong start is a surprise, and stops it.
#
# WHAT MUST HOLD BEFORE A KEY, checked again before every one: the session is still the live one
# (`/clear` starts another in the same process and pane), the pane still runs the process
# buddy registered for it (a pane id outlives its lane), herdr does not call it blocked,
# it is not scrolled, and its screen ends in the prompt box. The box is matched, never a list of
# dialogs: a dialog this file has not heard of has no prompt box either. A prompt that opens a
# menu (`/`, `@`) is refused too: measured, the key still changes the level there and no badge
# shows.
#
# Between a check and its key a dialog can still open. The key is an arrow, never Enter, so it
# answers nothing; the badge is then missing and this stops.
#
# Exit: 0 at the level, 1 refused with no key sent, 2 usage, 3 stopped after a key.
import json
import os
import re
import subprocess
import sys
import time

USAGE = """usage: python3 -I lane-effort.py <session id> <level> [--from LEVEL]

Moves a running Claude Code lane, in its herdr pane, to an effort level
(low, medium, high, xhigh, max), one key at a time, for that session only.
<session id> is the full id `buddy who <label>` prints. Only a lane you opened
or inherited. --from: the level it is at, where you know its last turn ran at
another (you moved it, and it has not run since). A Codex lane, or one outside herdr: lane-effort.md beside this file.
exit 0 at the level; 1 refused, no key sent; 2 usage; 3 stopped after a key"""

LEVELS = ["low", "medium", "high", "xhigh", "max"]
# From this version on, a model has all five levels and keeps its prompt cache when the level
# changes. An older one asks first while the cache is warm: a dialog that would stall the lane.
SINCE = {"opus": (5, 5), "sonnet": (5, 5), "haiku": (5, 5), "fable": (5, 1)}
MANAGED = ("/Library/Application Support/ClaudeCode/managed-settings.json", "/etc/claude-code/managed-settings.json")
BADGE = re.compile(r"\s+\S (%s) · (?:/effort|may wait for your next message)\Z" % "|".join(LEVELS))
MENU = re.compile(r"\s*❯|\s*\d+\. |.*\b(?:[Ee]sc|Enter) to (?!interrupt)")  # below the box: a dialog's lines
KEYS = re.compile(r"shift\+(?:up|down|arrowup|arrowdown|uparrow|downarrow)\Z|chat:(?:increase|decrease)effort\Z")
RULE = re.compile(r"─{10,}(?: .* ─+)?\Z")
WAIT = 5.0  # seconds for a badge; measured under 0.1


class Refused(Exception):
    pass


def run(*argv):
    try:
        p = subprocess.run(argv, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=15)
    except (OSError, subprocess.TimeoutExpired) as e:
        raise Refused("`%s` did not run (%s)" % (" ".join(argv[:3]), type(e).__name__))
    if p.returncode != 0:
        raise Refused("`%s` exited %d" % (" ".join(argv[:3]), p.returncode))
    return p.stdout.decode("utf-8", "replace")


def herdr(*argv):
    try:
        return dict(json.loads(run("herdr", "pane", *argv))["result"])
    except (ValueError, KeyError, TypeError):
        raise Refused("`herdr pane %s` answered in a form this does not know" % argv[0])


def lane(sid):
    """The session's row of `buddy sessions`: pid, pane, model, last turn's level."""
    rows = [l for l in run("buddy", "sessions").splitlines() if "  (%s)  " % sid in l]
    if len(rows) != 1:
        raise Refused("`buddy sessions` lists no live session under that full id")
    head, tail = rows[0].rsplit("  (%s)  " % sid, 1)  # the label and the path are before the id
    if head.startswith("* "):
        raise Refused("that is this session: its own effort is its operator's")
    if not re.match(r"- .*?\s+live(?: STALE)?\s+started ", head):
        raise Refused("that session is not live")
    pid = re.search(r"(?:^|  )pid (\d+)(?=  |$)", tail)
    if not pid:
        raise Refused("buddy knows no single running process for it (GONE, several, or none)")
    pane = re.search(r"  pane herdr:([A-Za-z0-9:_-]+)(?=  |$)", tail)
    if not pane:
        raise Refused("it is in no herdr pane buddy knows; lane-effort.md says what is left")
    turn = re.search(r"  ([a-z0-9.-]+)/([a-z]+) prompt ", tail)
    if not turn or turn.group(2) not in LEVELS:
        raise Refused("buddy has seen no turn of it with a model and an effort level")
    return int(pid.group(1)), pane.group(1), turn.group(1), turn.group(2)


def check_model(model):
    m = re.match(r"claude-([a-z]+)-(\d{1,2})(?:-(\d{1,2}))?(?:-\d{8})?\Z", model)
    if not m or m.group(1) not in SINCE or (int(m.group(2)), int(m.group(3) or 0)) < SINCE[m.group(1)]:
        raise Refused("on %s Claude Code may ask about the prompt cache first, which would stall the lane" % model)


def check_config(user_dir, cwd, level):
    """A cap, a pin or a rebound key makes the keys do something else, or nothing."""
    for d in (user_dir, os.path.join(cwd, ".claude")):
        for path in [os.path.join(d, n) for n in ("settings.json", "settings.local.json")] + list(MANAGED):
            s = read(path)
            if s is None:
                continue
            try:
                s = json.loads(s)
                cap, pin = s.get("maxEffortLevel"), (s.get("env") or {}).get("CLAUDE_CODE_EFFORT_LEVEL")
            except (ValueError, AttributeError):
                raise Refused("%s does not read as settings" % path)
            if pin:
                raise Refused("%s pins CLAUDE_CODE_EFFORT_LEVEL, which beats the keys" % path)
            if cap is not None and (cap not in LEVELS or LEVELS.index(level) > LEVELS.index(cap)):
                raise Refused("%s caps the effort (maxEffortLevel)" % path)
    keys = read(os.path.join(user_dir, "keybindings.json"))
    try:
        bound = any(KEYS.match(w) for s in strings(json.loads(keys or "{}")) for w in s.lower().split())
    except ValueError:
        raise Refused("keybindings.json does not read as JSON")
    if bound:
        raise Refused("keybindings.json binds the effort keys or actions, so a key may do something else")


def strings(v):
    if isinstance(v, dict):
        return [s for k, x in v.items() for s in [k] + strings(x)]
    if isinstance(v, list):
        return [s for x in v for s in strings(x)]
    return [v] if isinstance(v, str) else []


def read(path):
    try:
        with open(path, "rb") as f:
            return f.read()
    except (FileNotFoundError, NotADirectoryError):
        return None
    except OSError as e:
        raise Refused("%s cannot be read (%s)" % (path, type(e).__name__))


def check_pane(pane, pid):
    got = herdr("get", pane).get("pane") or {}
    if got.get("agent") != "claude":
        raise Refused("herdr does not see Claude Code in pane %s; for Codex read lane-effort.md" % pane)
    if got.get("agent_status") not in ("idle", "working", "done"):
        raise Refused("herdr calls pane %s neither idle nor working: a dialog may be open" % pane)
    if (got.get("scroll") or {}).get("offset_from_bottom") != 0:
        raise Refused("pane %s is scrolled back: somebody is reading it" % pane)
    procs = herdr("process-info", "--pane", pane).get("process_info") or {}
    if procs.get("foreground_process_group_id") != pid or pid not in [p.get("pid") for p in procs.get("foreground_processes") or []]:
        raise Refused("pane %s no longer runs this session's process (pid %d)" % (pane, pid))
    return got.get("cwd") or ""


def screen(pane):
    """The level the badge shows, or None with no badge. Raises unless the screen ends in the prompt box."""
    lines = [l.rstrip() for l in run("herdr", "pane", "read", pane, "--source", "visible").splitlines()]
    rules = [i for i, l in enumerate(lines) if RULE.match(l)]
    if len(rules) < 2 or not re.match(r"❯(?:\s|\Z)", lines[rules[-2] + 1]) or any(MENU.match(l) for l in lines[rules[-1] + 1:]):
        raise Refused("the screen of pane %s does not end in the prompt box: a dialog, a menu or another view is open" % pane)
    top, bottom = rules[-2:]
    draft = " ".join(lines[top + 1:bottom])[1:].strip()
    if draft.startswith("/") or "@" in draft:
        raise Refused("the prompt of pane %s holds text that opens a menu, which hides the level" % pane)
    m = BADGE.match(lines[top - 1]) if top else None
    return m.group(1) if m else None


def press(pane, key, was, want):
    """One key, then the badge. Returns None once it shows `want`, else what went wrong."""
    try:
        run("herdr", "pane", "send-keys", pane, key)
    except Refused as e:
        return "%s, so the key may or may not have arrived" % e
    end, seen, why = time.monotonic() + WAIT, None, None
    while time.monotonic() < end:
        try:
            seen, why = screen(pane), None
        except Exception as e:
            why = str(e) or type(e).__name__
        if why is None and seen == want:
            return None if time.monotonic() < end else "its screen answered too late to go on"
        if why is None and seen not in (None, was):
            break
        time.sleep(0.1)
    return why or ("the screen shows %s, not %s" % (seen, want) if seen else "the screen showed no level")


def main(argv):
    if argv in (["-h"], ["--help"]):
        print(USAGE)
        return 0
    told = argv[3] if len(argv) == 4 and argv[2] == "--from" and argv[3] in LEVELS else None
    if told:
        argv = argv[:2]
    if len(argv) != 2 or not re.match(r"[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}\Z", argv[0]) or argv[1] not in LEVELS:
        print(USAGE, file=sys.stderr)
        print("refused: want one full session id and one of: %s; --from takes one of them too" % " ".join(LEVELS), file=sys.stderr)
        return 2
    sid, level = argv
    user_dir = os.environ.get("CLAUDE_CONFIG_DIR") or os.path.join(os.path.expanduser("~"), ".claude")
    settings = os.path.join(user_dir, "settings.json")
    pid, pane, model, ran_at = lane(sid)
    if pane == os.environ.get("HERDR_PANE_ID"):
        raise Refused("that is this session's own pane")
    check_model(model)
    check_config(user_dir, check_pane(pane, pid), level)
    before = read(settings)
    shown = screen(pane)
    start = shown or told or ran_at
    if start == level:
        print("lane-effort: no key sent: pane %s %s" % (pane, "shows %s already" % level if shown else
              "is at %s by your --from" % level if told else "ran its last turn at %s and shows no level now. "
              "Moved since, with no turn after? Say from where: --from <level>" % level))
        return 0
    at, sent, wrong = start, 0, None
    step = 1 if LEVELS.index(level) > LEVELS.index(start) else -1
    while at != level and not wrong:
        want = LEVELS[LEVELS.index(at) + step]
        try:
            if lane(sid)[:3] != (pid, pane, model):
                raise Refused("its process, pane or model changed meanwhile")
            check_pane(pane, pid)
            shown = screen(pane)
            if shown not in (None, at):
                raise Refused("its screen shows %s now, not %s: somebody else moved it" % (shown, at))
        except Exception as e:
            if not sent:
                raise
            wrong = str(e) or type(e).__name__
            break
        sent += 1
        wrong = press(pane, "shift+up" if step > 0 else "shift+down", at, want)
        if not wrong:
            at = want
    try:
        same = read(settings) == before
    except Refused:
        same = False
    if wrong:
        print("lane-effort: STOPPED after %d key(s), last known at %s: %s. No key was sent to undo it. Look: herdr pane read %s. "
              "Once you know its level, the same command with --from <it> goes on" % (sent, at, wrong, pane), file=sys.stderr)
    else:
        print("lane-effort: pane %s went %s -> %s, %d key(s), each level read back from its screen" % (pane, start, level, sent))
        print("  not confirmed yet: a running turn may finish at %s. After its next turn `buddy sessions` shows %s/%s" % (start, model, level))
        print("  back: python3 -I %s %s %s --from %s" % (os.path.abspath(__file__), sid, start, level))
    if same:
        print("  %s: unchanged" % settings)
    else:
        print("lane-effort: %s CHANGED while this ran: these keys save nothing, so find out what did, and tell the operator" % settings, file=sys.stderr)
    return 3 if wrong or not same else 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except Refused as e:
        print("lane-effort: refused, no key sent: %s" % e, file=sys.stderr)
        sys.exit(1)
    except Exception as e:  # main() keeps every fault after a key to itself
        print("lane-effort: refused, no key sent: something answered in a form this does not know (%s)" % type(e).__name__, file=sys.stderr)
        sys.exit(1)
