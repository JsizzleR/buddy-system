# Changing a running lane's effort

Part of the `buddy-fleet` skill, read before you move a running lane to another
effort level (D-299). A section named in parentheses is SKILL.md's.

    python3 -I ~/.claude/skills/buddy-fleet/lane-effort.py <full session id> <level> [--from <level>]

`<level>` is low, medium, high, xhigh or max. The id is on `buddy who <label>`. Run
it alone, in the foreground. It finds the lane's herdr pane, presses Shift+Up or
Shift+Down there, one key at a time, and reads the new level off the lane's screen
before the next. The change lasts for that session only. The lane's context stays, and so
does its prompt cache.

Claude Code shows the level only for some ten seconds after a change, so the script starts from the
lane's last turn. Moved since then, with no turn after (you put it back at once)?
Say where it is, `lane-effort.py <id> <level> --from <level>`, as the "back" line it prints does. A wrong start shows
at the first key, and stops it there, one level off.

**Whose lane.** Only one you opened, or inherited with `orc-<project>`: never a
peer coordinator's, never the operator's own session, never yours.

**When.** The operator's standing effort decisions bind you as they do at a launch:
move a lane only inside what they allow, and ask where they say nothing. Up, for a
design, a gate or a ruling the lane has reached. Down, for a mechanical tail: a rename, a restack,
a prose fold. Not as the cure for a brief a lane misread:
mend the brief. Put the level back when that part is over.
A review tier never moves with it.

**What it answers.**

- Exit 0: at the level, or there already with no key sent. A running turn may finish
  at the old level. The proof is `buddy sessions` after the lane's next turn, which
  shows `<model>/<level>`; look once, when you next have a reason to.
- Exit 1: refused, no key sent, with the reason: a lane not live or not in herdr, a
  dialog, a menu or the transcript open, a pane somebody scrolled, a cap or a pinned
  level in the settings, a rebound key, or a model older than Opus 5.5, Sonnet 5.5,
  Haiku 5.5 or Fable 5.1, on which Claude Code may first ask about the cache and wait.
- Exit 3: stopped after a key, at a level it could not read or did not expect, or the
  settings file changed meanwhile. Read the pane (`herdr pane read <pane id>`), and
  send nothing more until you know the level; then the same command,
  told where the lane is, goes on. A question on the screen is the operator's to answer.

**Never type `/effort <level>` into a lane,** by herdr or in a brief: it saves the
level as the operator's default for that model, for every later session.

**A lane it cannot reach.** The operator can always press Shift+Up in it. Otherwise
the change needs a restart, so only at a stop, with nothing running under it
(`buddy who <id>`, JOBS and EXIT):

- In a plain terminal: quit it there, then
  `claude --resume <its session id> --effort <level>`, with the flags it was launched
  with (`resume.md`). A level given at the start saves no default.
- A background lane (`claude --bg`): `claude stop <its 8hex>`, then that same
  resume. `claude respawn` is not documented to take an effort.

**A Codex lane: not by this script,** which refuses its pane. Codex 0.179.0 has the
same two keys, and by its source they last for the session; no running Codex lane was
watched here to prove what its screen then shows, and one of its models orders the levels
differently. The operator can press them in the lane's pane, or type
`/model --reasoning=<level>` there, which says "for this session only". Not the
`/model` menu: it can save the choice as their default. At a stop you can resume it
with the level, naming the model too, or it may come back on the default one:
`codex resume <id> -m <model> -c model_reasoning_effort=<level>`.
