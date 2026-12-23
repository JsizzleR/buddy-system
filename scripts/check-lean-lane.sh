#!/bin/sh
# check-lean-lane.sh: done-check for the fleet skill's lean lane start
# (skills/buddy-fleet/lean-lane.py, D-296).
#
#   sh scripts/check-lean-lane.sh [--script FILE]
#
# WHAT IT HOLDS. The script prints launch arguments that leave out what no lane
# uses, and it can break a launch in three ways, each with its own cases here:
#   - it stops a lane from opening (a flag this harness does not know, a
#     settings file that is not there): every fault must print NOTHING on
#     stdout and exit 0, which the launch line reads as a normal start;
#   - it takes what the user relies on: a hook, their own plugin or skill, a
#     skill they had hidden, an item they asked to keep;
#   - it edits a person's configuration: a whole-home checksum, before and
#     after, less the one directory it may write.
# Every "prints nothing" case differs in one thing from a case that prints
# arguments, so a script that always printed nothing fails here.
#
# HERMETIC: a throwaway HOME, and fake claude and codex first on PATH. Neither
# real binary is run; the fakes fail on any call but the ones they fake.
set -eu
. "$(dirname -- "$0")/lib.sh"
ROOT=$(repo_root "$0")
SCRIPT=$ROOT/skills/buddy-fleet/lean-lane.py
case "${1-}" in
	--script) [ $# -eq 2 ] || { echo "usage: check-lean-lane.sh [--script FILE]" >&2; echo "refused: --script takes one file" >&2; exit 2; }
		SCRIPT=$2 ;;
	-h|--help) echo "usage: check-lean-lane.sh [--script FILE]"; exit 0 ;;
	"") ;;
	*) echo "usage: check-lean-lane.sh [--script FILE]" >&2; echo "refused: an argument this check does not take" >&2; exit 2 ;;
esac
WORK=$(mktemp -d) || { echo "check-lean-lane: FAIL — mktemp failed" >&2; exit 1; }
trap 'rm -rf "$WORK"' EXIT INT TERM
WORK=$(CDPATH= cd -- "$WORK" && pwd -P)
python3 -I - "$SCRIPT" "$WORK" "$ROOT" <<'PY'
import hashlib, json, os, re, shutil, subprocess, sys, threading

script, work = sys.argv[1:3]
ran = 0


def fail(msg):
    print("check-lean-lane: FAIL — " + msg, file=sys.stderr)
    sys.exit(1)


def put(path, body, mode=0o644):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        f.write(body)
    os.chmod(path, mode)


CLAUDE = """#!/bin/sh
[ "$*" = --help ] || { echo "fake claude: $*" >>"$FAKE/unexpected"; exit 9; }
echo "  ${CLAUDE_FLAGS---no-chrome --settings}"
[ -z "${CLAUDE_HANGS-}" ] || exec sleep 60
[ -z "${CLAUDE_FAILS-}" ]
"""
# As 0.179.0: a feature nobody knows exits 1, `--disable` shows as false.
CODEX = """#!/bin/sh
[ "$1 $2" = "features list" ] || { echo "fake codex: $*" >>"$FAKE/unexpected"; exit 9; }
shift 2
apps=${CODEX_APPS-true}; hooks=true
while [ $# -gt 0 ]; do
	[ -z "${CODEX_NO_DISABLE-}" ] || exit 1
	case "$1 $2" in
	"--disable apps") apps=false; [ -z "${CODEX_TAKES_HOOKS-}" ] || hooks=false ;;
	*) echo "Error: Unknown feature flag" >&2; exit 1 ;;
	esac
	shift 2
done
[ "$apps" = absent ] || echo "apps      stable  $apps"
echo "hooks     stable  $hooks"
"""


class Home:
    """One case's machine: its own HOME, repository and fakes."""

    def __init__(self, name="home"):
        global ran
        ran += 1
        self.base = os.path.join(work, str(ran))
        self.home = os.path.join(self.base, name)
        self.cwd = os.path.join(self.base, "repo", "sub")
        self.bin = os.path.join(self.base, "bin")
        os.makedirs(self.home)
        os.makedirs(self.cwd)
        put(self.bin + "/claude", CLAUDE, 0o755)
        put(self.bin + "/codex", CODEX, 0o755)
        self.skills()
        put(self.home + "/.claude/settings.json", '{"hooks": {"PreToolUse": []}, "permissions": {"deny": ["WebFetch"]}}')

    def skills(self, root=None):
        root = root or self.home + "/.claude"
        for n in ("buddy", "buddy-lead", "model-router", "mine"):
            put("%s/skills/%s/SKILL.md" % (root, n), "x")
        put(root + "/skills/synced/acct_1/manifest.json", json.dumps({"skills": [
            {"name": "docx", "source": "anthropic"}, {"name": "morning", "source": "anthropic-example"},
            {"name": "my-own", "source": "user"}, {"name": "unmarked"}]}))
        put(root + "/skills/synced/.trash/manifest.json", '{"skills": [{"name": "old", "source": "anthropic"}]}')

    def sums(self):
        out = {}
        its = self.home + "/.buddy"  # may be made, and hold the one directory it writes
        for d, dirs, files in os.walk(self.base):
            if d == its and "lane-settings" in dirs:
                dirs.remove("lane-settings")
            if d == self.home and ".buddy" in dirs and os.listdir(its) == ["lane-settings"]:
                dirs.remove(".buddy")
            out[d] = sorted(dirs)
            for f in files:
                with open(os.path.join(d, f), "rb") as fh:
                    out[os.path.join(d, f)] = hashlib.sha256(fh.read()).hexdigest()
        return out

    def run(self, *argv, **env):
        before = self.sums()
        path = env.pop("PATH", self.bin + ":/usr/bin:/bin")
        cwd = env.pop("cwd", self.cwd)
        e = dict(dict(HOME=self.home, PATH=path, FAKE=self.base), **env)
        p = subprocess.run([sys.executable, "-I", script] + list(argv), env=e, cwd=cwd,
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=60)
        out, self.err = p.stdout.decode(), p.stderr.decode()
        what = "%s %s" % (" ".join(argv), env or "")
        if p.returncode != 0:
            fail("%s: exit %d, want 0 always (a fault is a normal start):\n%s" % (what, p.returncode, self.err))
        if self.sums() != before:
            fail("%s: a file outside ~/.buddy/lane-settings changed, or a harness was called as no fake expects" % what)
        if not self.err:
            fail("%s: said nothing on stderr" % what)
        return out.split()

    def settings(self, args):
        if "--settings" not in args:
            return {}
        with open(args[args.index("--settings") + 1]) as f:
            return json.load(f)


# Exact, so what must never be written fails here too: `loop` (what a lane waits
# with past 50 minutes), disableBundledSkills (which removes it), hooks, plugins.
BUNDLED = """artifact-capabilities artifact-design artifact-diagramming batch claude-api claude-approvals
claude-in-chrome code-review computer-use dataviz debug design design-sync eval-builder
fewer-permission-prompts keybindings-help motion run run-skill-generator schedule ship simplify slides
steward update-config verify whiteboard workflow-authoring""".split()
TOOLS = ["AskUserQuestion", "ListAgents", "ReportFindings", "Workflow"]
FULL = {"disableClaudeAiConnectors": True, "enableArtifact": False,
        "permissions": {"deny": TOOLS + ["mcp__claude-artifacts", "mcp__claude_ai_Claude_Docs"]},
        "skillOverrides": {n: "name-only" for n in BUNDLED + ["anthropic-skills:docx", "anthropic-skills:morning",
                                                              "buddy-lead", "model-router"]}}


def want(name, got, exp):
    if got != exp:
        fail("%s: got\n  %s\nwant\n  %s" % (name, got, exp))


def without(keys=(), deny=(), skills=(), theirs=None):
    s = json.loads(json.dumps(FULL))
    for k in keys:
        del s[k]
    if "permissions" in s:
        s["permissions"]["deny"] = [d for d in s["permissions"]["deny"] if d not in deny]
    for n in skills:
        del s["skillOverrides"][n]
    s.get("skillOverrides", {}).update(theirs or {})
    return s


def lean(name, h, exp, *argv, **env):
    """A claude start that must carry exactly these settings."""
    a = h.run("claude", *argv, **env)
    want(name + ": the settings", h.settings(a), exp)
    return a


def normal(name, h, *argv, **env):
    want(name + ": stdout", h.run(*argv, **env), [])
    if "a normal start" not in h.err:
        fail("%s: stderr does not say it is a normal start: %s" % (name, h.err))


# ------------------------------------------------------------------- claude
# A harness that never answers: beside the other cases, since it takes the
# script's own limit (20 s) to give up.
hung = Home()
slow = threading.Thread(target=lambda: setattr(hung, "ok", hung.run("claude", CLAUDE_HANGS="1") == [] and "TimeoutExpired" in hung.err), daemon=True)
slow.start()

h = Home()
a = lean("claude", h, FULL)
want("claude: the arguments", a[:2] + [len(a)], ["--no-chrome", "--settings", 3])
if not a[2].startswith(h.home + "/.buddy/lane-settings/"):
    fail("the settings file is at %s" % a[2])
want("claude: what it says it left out", "without: chrome connectors artifacts skills Workflow ReportFindings AskUserQuestion ListAgents (" in h.err, True)

# The path is the content's: the same start reuses the file, another --keep
# writes its own, and a damaged one is replaced before it is named.
ino = os.stat(a[2]).st_ino
b = lean("again", h, FULL)
want("again: the same file, not rewritten", (b[2], os.stat(b[2]).st_ino), (a[2], ino))
c = lean("--keep Workflow", h, without(deny=["Workflow"]), "--keep", "Workflow")
want("--keep Workflow: its own file, the first one untouched", (c[2] != a[2], os.stat(a[2]).st_ino), (True, ino))
put(a[2], "{")
lean("a damaged settings file", h, FULL)
os.rename(a[2], h.base + "/moved")
os.symlink(h.base + "/moved", a[2])
lean("a link where the settings file goes", h, FULL)
want("a link where the settings file goes: replaced", os.path.islink(a[2]), False)
os.unlink(a[2])
os.mkfifo(a[2])
lean("a pipe where the settings file goes", h, FULL)
os.unlink(a[2])
mask = os.umask(0o400)
h.run("claude")
os.umask(mask)
want("a umask that hides a file from its owner", os.stat(a[2]).st_mode & 0o777, 0o600)
want("no temporary file left", sorted(os.listdir(os.path.dirname(a[2]))), sorted(os.path.basename(p) for p in (a[2], c[2])))

KEEPS = {
    "connectors": without(["disableClaudeAiConnectors"], ["mcp__claude_ai_Claude_Docs"]),
    "artifacts": without(["enableArtifact"], ["mcp__claude-artifacts"]),
    "skills": without(["skillOverrides"]),
    "chrome": without(skills=["claude-in-chrome"]),
}
KEEPS.update({t: without(deny=[t]) for t in TOOLS})
for item, exp in KEEPS.items():
    a = lean("--keep " + item, h, exp, "--keep", item)
    want("--keep %s: --no-chrome" % item, "--no-chrome" in a, item != "chrome")
    want("--keep %s: named as left out" % item, " %s " % item in h.err.split("(")[0], False)
    a = lean("BUDDY_LANE_KEEP=" + item, h, exp, BUDDY_LANE_KEEP=item)
    want("BUDDY_LANE_KEEP=%s: --no-chrome" % item, "--no-chrome" in a, item != "chrome")
lean("two kept, one for every lane", h, without(["disableClaudeAiConnectors", "enableArtifact"], ["mcp__claude_ai_Claude_Docs", "mcp__claude-artifacts"]),
     "--keep", "connectors", BUDDY_LANE_KEEP="apps, artifacts")
want("everything but chrome kept", h.run("claude", "--keep", "connectors,artifacts,skills," + ",".join(TOOLS)), ["--no-chrome"])
for argv, env in ((("claude", "--keep", "all"), {}), (("claude",), {"BUDDY_LANE_KEEP": "all"}), (("codex", "--keep", "all"), {}),
                  (("claude", "--keep", "chrom"), {}), (("claude",), {"BUDDY_LANE_KEEP": "conectors"}),
                  (("claude", "--keep"), {}), (("claude", "chrome"), {}), (("gemini",), {}), ((), {})):
    normal(" ".join(argv) + str(env), h, *argv, **env)

# A harness that lacks a flag is never given it.
want("no --no-chrome in its help", h.run("claude", CLAUDE_FLAGS="--settings")[:1], ["--settings"])
want("no --no-chrome: not named as left out", "chrome" in h.err, False)
want("no --settings in its help", h.run("claude", CLAUDE_FLAGS="--no-chrome"), ["--no-chrome"])
want("no --settings: only chrome is named", "connectors" in h.err, False)
normal("neither flag in its help", h, "claude", CLAUDE_FLAGS="--model")
normal("flags that only begin alike", h, "claude", CLAUDE_FLAGS="--no-chrome-extension --settings-file")
normal("its help fails", h, "claude", CLAUDE_FAILS="1")
normal("no claude on PATH", h, "claude", PATH="/nonexistent")
normal("no codex on PATH", h, "codex", PATH="/nonexistent")

# A home the launch line would split, and one that cannot be written.
normal("a home with a space", Home("my home"), "claude")
want("a home with a space: a start that needs no file", Home("my home").run("codex")[:1], ["--disable"])
h = Home()
normal("HOME by a relative path", h, "claude", HOME="home", cwd=h.base)
normal("HOME is not there", h, "claude", HOME=h.base + "/gone")
normal("HOME is empty", h, "claude", HOME="")
put(h.home + "/.buddy/lane-settings", "a file")
normal("the settings directory cannot be made", h, "claude")

# What the user's own settings say of a skill stands, at every level, and is
# carried over whole: only lists are documented to merge.
for where in ("home/.claude/settings.json", "repo/.claude/settings.json", "repo/.claude/settings.local.json"):
    h = Home()
    put(os.path.join(h.base, where), '{"skillOverrides": {"anthropic-skills:docx": "off", "mine": "off"}}')
    lean("docx and mine off in " + where, h, without(theirs={"anthropic-skills:docx": "off", "mine": "off"}))
h = Home()
for where, v in (("home/.claude/settings.json", "off"), ("repo/.claude/settings.json", "on"), ("repo/.claude/settings.local.json", "name-only"), ("repo/sub/.claude/settings.json", "user-invocable-only")):
    put(os.path.join(h.base, where), '{"skillOverrides": {"mine": "%s"}}' % v)
    lean("the nearest settings win: " + where, h, without(theirs={"mine": v}))
h = Home()
put(h.home + "/.claude/settings.json", '{"skillOverrides": {"docx": "off"}}')
lean("docx off by its short name", h, without(skills=["anthropic-skills:docx"], theirs={"docx": "off"}))

# The lane's directory decides, not the coordinator's, and a linked worktree
# has its main checkout's local settings, skills and workflows (Claude Code's docs).
HID = '{"skillOverrides": {"anthropic-skills:docx": "off"}}'
h = Home()
put(h.cwd + "/.claude/settings.local.json", HID)
lean("--in the lane's directory", h, without(theirs={"anthropic-skills:docx": "off"}), "--in", h.cwd, cwd="/")
lean("--in: not the directory it runs in", h, FULL, "--in", h.home)
normal("--in a directory that is not there", h, "claude", "--in", h.base + "/gone")
h = Home()
put(h.base + "/main/.claude/settings.local.json", HID)
put(h.base + "/main/.claude/skills/run/SKILL.md", "x")
put(h.base + "/repo/.git", "gitdir: %s/main/.git/worktrees/repo\n" % h.base)
lean("a linked worktree", h, without(skills=["run"], theirs={"anthropic-skills:docx": "off"}))
put(h.base + "/repo/.git", "gitdir: %s/main/.git/modules/repo\n" % h.base)
lean("a submodule is no worktree", h, FULL)
for where in ("home/.claude/workflows/w.js", "repo/.claude/workflows/w.js"):
    h = Home()
    put(os.path.join(h.base, where), "x")
    a = lean("a saved workflow, " + where, h, without(deny=["Workflow"]))
    want("a saved workflow: not named as left out", "Workflow" in h.err, False)

# A skill or command of the user's or the repo's that has a bundled one's name.
for where in ("home/.claude/skills/run/SKILL.md", "repo/.claude/skills/run/SKILL.md", "repo/sub/.claude/commands/run.md"):
    h = Home()
    put(os.path.join(h.base, where), "x")
    lean("their own run, " + where, h, without(skills=["run"]))

for where in ("home/.claude/settings.json", "home/.claude/skills/synced/acct_1/manifest.json"):
    h = Home()
    put(os.path.join(h.base, where), "{")
    lean("cannot be read: " + where, h, without(["skillOverrides"]))
    want("cannot be read: said so, once, and not as left out", (h.err.count("skills"), h.err.count("skills keep")), (1, 1))
h = Home()
shutil.rmtree(h.home + "/.claude/skills")
lean("no skills of buddy's or of a sync", h, without(skills=["anthropic-skills:docx", "anthropic-skills:morning", "buddy-lead", "model-router"]))
h = Home()
shutil.rmtree(h.home + "/.claude/skills")
h.skills(h.base + "/conf")
lean("CLAUDE_CONFIG_DIR", h, FULL, CLAUDE_CONFIG_DIR=h.base + "/conf")

# -------------------------------------------------------------------- codex
h = Home()
want("codex", h.run("codex"), ["--disable", "apps"])
want("codex: writes no settings file", os.path.exists(h.home + "/.buddy"), False)
want("codex, a Claude item kept for every lane", h.run("codex", BUDDY_LANE_KEEP="chrome"), ["--disable", "apps"])
normal("codex --keep apps", h, "codex", "--keep", "apps")
for v in ("false", "absent"):
    normal("codex, apps " + v, h, "codex", CODEX_APPS=v)
normal("codex that takes no --disable", h, "codex", CODEX_NO_DISABLE="1")
normal("codex whose --disable apps turns hooks off", h, "codex", CODEX_TAKES_HOOKS="1")

# ----------------------------------------------------- --help and the launch
p = subprocess.run([sys.executable, "-I", script, "--help"], stdout=subprocess.PIPE)
for item in list(KEEPS) + ["apps", "all"]:
    if " %s" % item not in p.stdout.decode().replace(",", ""):
        fail("--help does not name " + item)
# Each recipe that runs it: on one line (a break inside $( ) ends the command),
# in a form the script takes.
skill = os.path.join(sys.argv[3], "skills/buddy-fleet")
for page, n in (("SKILL.md", 2), ("launch-batch.md", 1), ("resume.md", 1)):
    with open(os.path.join(skill, page), encoding="utf-8") as f:
        forms = re.findall(r"\$\((?:<lean>|python3 -I(?=\s+~/\.claude/skills/buddy-fleet/lean-lane\.py))([^)]*)\)", f.read())
    want("%s: the launch lines that run it" % page, len(forms), n)
    for form in forms:
        h = Home()
        argv = form.replace("~/.claude/skills/buddy-fleet/lean-lane.py", "").replace("<repo>", h.cwd).replace('"$repo"', h.cwd).split()
        if "\n" in form or not h.run(*argv):
            fail("%s: `$(... %s)` breaks over a line, or gives a normal start: %s" % (page, form.strip(), h.err))
# The launch line splits the output in sh, and in zsh, the Bash tool's shell on macOS.
h = Home()
for sh in [s for s in ("/bin/sh", "/bin/zsh") if os.path.exists(s)]:
    q = subprocess.run([sh, "-c", 'set -- $("$PY" -I "$S" claude) -n x; echo $#; echo "$1"'], cwd=h.cwd, stderr=subprocess.DEVNULL,
                       env=dict(HOME=h.home, PATH=h.bin + ":/usr/bin:/bin", FAKE=h.base, S=script, PY=sys.executable), stdout=subprocess.PIPE)
    want("the launch line in " + sh, q.stdout.decode().split(), ["5", "--no-chrome"])
slow.join(40)
want("a claude that never answers is given up on", getattr(hung, "ok", None), True)
print("check-lean-lane: GREEN (claude and codex, on %d throwaway homes: what is left out, each item kept, every fault a normal start, no other file changed)" % ran)
PY
