#!/usr/bin/env python3
# lean-lane.py: the launch arguments that start a lane without what no lane uses (D-296).
# Python 3.8+, stdlib only, run as `python3 -I lean-lane.py claude|codex [--in DIR] [--keep ITEM]...`.
#
# WHY. A lane's first request carried about 21k tokens of tools, skills and connectors that no
# lane had called in two weeks, and every later request, and every helper it starts, reads them
# again. The measurements, and what each figure is of, are D-296's.
#
# IT PRINTS ARGUMENTS AND LAUNCHES NOTHING. The launch line holds `$(python3 -I ... claude)`, so
# stdout is the arguments or EMPTY, and what was left out, or why nothing was, goes to stderr.
# Empty is a normal start: whatever goes wrong here (no claude on PATH, an odd home, a file that
# cannot be written or read) prints nothing and exits 0. A lane that starts heavy costs tokens; a
# lane that does not start costs the item. So each flag is looked for in the harness's own help
# first (an unknown one stops the start), and the settings file is written before it is named
# (`claude --settings <no such file>` exits with an error).
#
# A LAUNCH OPTION, NEVER A SETTING. It edits no user, project or Codex configuration: the person's
# own sessions keep everything. The one file written is ~/.buddy/lane-settings/<hash>.json, named
# by its content, so two launches with different --keep never rewrite each other's.
#
# WHAT IT NEVER TOUCHES: hooks, the gate, MCP servers the user configured (buddylist), plugins,
# skills the user or the repo wrote. Claude Code merges `permissions.deny` lists, so no deny rule
# of the user's is lost. Only lists are documented to merge, so the user's own skillOverrides are
# carried into the file whole, and win: --settings outranks theirs, and would otherwise show again
# a skill they had hidden.
#
# A SKILL KEEPS ITS NAME (`name-only`) and loses its description, which is nearly all of its
# cost; a lane can still load it. Refused:
#   - `off`: took a document skill from a user whose lanes write documents;
#   - `disableBundledSkills`: also removes /loop, which the core skill arms for a long wait, so
#     bundled skills are named one by one here, without loop (a name this Claude Code does not
#     have hides nothing; one missing from the list only costs its description);
#   - `skillListingMaxDescChars`: cuts the description of the user's own skills too;
#   - `syncClaudeAiSkills: false`: can move the downloaded skills of EVERY session to the trash.
# Of the skills synced from claude.ai only Anthropic's are named, by the `source` in the sync's
# own manifest: one a user made there is theirs.
#
# CODEX: `codex --disable apps` alone. `codex --disable plugins` leaves out more and was refused: a plugin can
# carry hooks, and one that Codex ships carries three. The exact flags are rehearsed on `codex
# features list` first, because a name it does not know stops a start.
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

USAGE = """usage: python3 -I lean-lane.py claude|codex [--in DIR] [--keep ITEM]...
Prints the arguments that start a lane without what no lane uses; nothing = a normal start.
  claude: chrome      Claude in Chrome
          connectors  claude.ai connectors
          artifacts   the artifact tools
          skills      the descriptions of bundled skills (not loop), of Anthropic's synced
                      skills, buddy-lead and model-router; the names stay, and still load
          Workflow, ReportFindings, AskUserQuestion, ListAgents   the tool of that name
                      (Workflow stays by itself where you or the repository saved one)
  codex:  apps        ChatGPT apps and connectors
  all     everything: a normal start
--in is the directory the lane starts in (default: this one): its own settings are read.
--keep keeps one for this lane. BUDDY_LANE_KEEP="connectors chrome" keeps them for every lane."""
TOOLS = ("Workflow", "ReportFindings", "AskUserQuestion", "ListAgents")
ITEMS = {"claude": ("chrome", "connectors", "artifacts", "skills") + TOOLS, "codex": ("apps",)}
SHIPPED = ("buddy-lead", "model-router")  # buddy's own, for a person and for a coordinator
BUNDLED = ("artifact-capabilities", "artifact-design", "artifact-diagramming", "batch", "claude-api",
           "claude-approvals", "claude-in-chrome", "code-review", "computer-use", "dataviz", "debug", "design",
           "design-sync", "eval-builder", "fewer-permission-prompts", "keybindings-help", "motion", "run",
           "run-skill-generator", "schedule", "ship", "simplify", "slides", "steward", "update-config",
           "verify", "whiteboard", "workflow-authoring")


class Normal(Exception):
    """Why this lane gets a normal start."""


def run(*argv):
    p = subprocess.run(argv, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                       stderr=subprocess.DEVNULL, timeout=20)
    if p.returncode != 0:
        raise Normal("`%s` exited %d" % (" ".join([os.path.basename(argv[0])] + list(argv[1:])), p.returncode))
    return p.stdout.decode("utf-8", "replace")


def config_dirs(user_dir, lane):
    """The user's directory, then .claude of the lane's directory and of every one above it, the
    nearest last. A linked worktree reads its main checkout's too: Claude Code takes local
    settings, and project skills the worktree lacks, from there."""
    above, d = [], os.path.realpath(lane)
    while d not in above:
        above.append(d)
        git = os.path.join(d, ".git")
        if os.path.isfile(git):
            with open(git, encoding="utf-8") as f:
                main = re.match(r"gitdir: (.+)/\.git/worktrees/", f.read())
            if main:
                above.append(os.path.join(d, main.group(1)))
        d = os.path.dirname(d)
    return list(dict.fromkeys([user_dir] + [os.path.join(d, ".claude") for d in reversed(above)]))


def read_json(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def skill_overrides(user_dir, dirs, keep):
    """Ours by name only, and over them the user's own. A file that does not read: none at all."""
    try:
        names = [n for n in BUNDLED if not (n == "claude-in-chrome" and "chrome" in keep) and not any(
            os.path.exists(os.path.join(d, p)) for d in dirs for p in ("skills/" + n, "commands/%s.md" % n))]
        names += [n for n in SHIPPED if os.path.isfile(os.path.join(user_dir, "skills", n, "SKILL.md"))]
        synced = os.path.join(user_dir, "skills", "synced")
        for account in sorted(os.listdir(synced)) if os.path.isdir(synced) else []:
            manifest = os.path.join(synced, account, "manifest.json")
            if account.startswith(".") or not os.path.isfile(manifest):
                continue
            names += ["anthropic-skills:" + s["name"] for s in read_json(manifest)["skills"]
                      if str(s.get("source", "")).startswith("anthropic")]
        theirs = {}
        for f in [os.path.join(d, n) for d in dirs for n in ("settings.json", "settings.local.json")]:
            if os.path.exists(f):
                theirs.update(read_json(f).get("skillOverrides") or {})
        return dict({n: "name-only" for n in names if n.split(":")[-1] not in theirs}, **theirs)
    except Exception as e:
        print("lean-lane: skills keep their descriptions (%s)" % type(e).__name__, file=sys.stderr)
        return {}


def claude(home, lane, keep):
    user_dir = os.environ.get("CLAUDE_CONFIG_DIR") or os.path.join(home, ".claude")
    dirs = config_dirs(user_dir, lane)
    if any(os.path.isdir(os.path.join(d, "workflows")) for d in dirs):
        keep = keep + ["Workflow"]
    helped = re.findall(r"(?<![\w-])--[\w-]+", run(shutil.which("claude") or "claude", "--help"))
    s, deny, args, left = {}, [], [], [i for i in ITEMS["claude"] if i not in keep]
    if "connectors" not in keep:
        s["disableClaudeAiConnectors"] = True
        deny.append("mcp__claude_ai_Claude_Docs")  # needs no sign-in, so the key leaves it
    if "artifacts" not in keep:
        s["enableArtifact"] = False
        deny.append("mcp__claude-artifacts")
    deny += [t for t in TOOLS if t not in keep]
    if deny:
        s["permissions"] = {"deny": sorted(deny)}
    overrides = {} if "skills" in keep else skill_overrides(user_dir, dirs, keep)
    if overrides:
        s["skillOverrides"] = overrides
    elif "skills" in left:
        left.remove("skills")
    if "chrome" in left and "--no-chrome" in helped:
        args.append("--no-chrome")
    elif "chrome" in left:
        left.remove("chrome")
    if s and "--settings" in helped:
        args += ["--settings", write(home, s)]
    else:
        left = [i for i in left if i == "chrome"]
    return args, left


def write(home, settings):
    body = json.dumps(settings, indent=1, sort_keys=True).encode() + b"\n"
    d = os.path.join(home, ".buddy", "lane-settings")
    path = os.path.join(d, hashlib.sha256(body).hexdigest()[:12] + ".json")
    if not re.match(r"[A-Za-z0-9/._@+-]+\Z", path):
        raise Normal("the settings path holds a character a launch line would split or expand")
    if os.path.isfile(path) and not os.path.islink(path):  # a link's target could change later
        with open(path, "rb") as f:
            if f.read() == body:
                return path
    os.makedirs(d, exist_ok=True)
    fd, tmp = tempfile.mkstemp(dir=d)
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(body)
        os.chmod(tmp, 0o600)  # readable whatever the umask
        os.replace(tmp, path)
    except BaseException:
        os.unlink(tmp)
        raise
    return path


def features(exe, *flags):
    return {w[0]: w[-1] for w in (l.split() for l in run(exe, "features", "list", *flags).splitlines()) if w}


def codex(home, lane, keep):
    exe = shutil.which("codex") or "codex"
    before = features(exe)
    drop = [f for f in ITEMS["codex"] if f not in keep and before.get(f) == "true"]
    args = [a for f in drop for a in ("--disable", f)]
    if args and features(exe, *args) != dict(before, **{f: "false" for f in drop}):
        raise Normal("`codex features list` shows the flags changing more, or less, than they name")
    return args, drop


def main(argv):
    if len(argv) == 1 and argv[0] in ("-h", "--help"):
        print(USAGE)
        return
    keep = re.split(r"[\s,]+", os.environ.get("BUDDY_LANE_KEEP", "").strip())
    rest, lane = argv[1:], os.curdir
    while len(rest) >= 2 and rest[0] in ("--keep", "--in"):
        if rest[0] == "--in":
            lane = rest[1]
        else:
            keep += re.split(r"[\s,]+", rest[1].strip())
        rest = rest[2:]
    known = {"all", ""}.union(*ITEMS.values())
    if not argv or argv[0] not in ITEMS or rest:
        raise Normal("not a form this takes; see --help")
    if not known.issuperset(keep):
        # A misspelt item must not cost the lane what it was meant to keep.
        raise Normal("--keep or BUDDY_LANE_KEEP names no such item: %s" % " ".join(sorted(set(keep) - known)))
    if "all" in keep:
        raise Normal("asked to keep all")
    home = os.environ.get("HOME", "")
    if not (os.path.isabs(home) and os.path.isdir(home) and os.path.isdir(lane)):
        raise Normal("HOME or --in is not a directory (HOME by its full path)")
    args, left = {"claude": claude, "codex": codex}[argv[0]](home, lane, keep)
    if not args:
        raise Normal("nothing to leave out")
    print("lean-lane: this lane starts without: %s (--keep <item> keeps one)"
          % " ".join(left), file=sys.stderr)
    print(" ".join(args))


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except Normal as e:
        print("lean-lane: a normal start: %s" % e, file=sys.stderr)
    except Exception as e:
        print("lean-lane: a normal start: %s" % type(e).__name__, file=sys.stderr)
