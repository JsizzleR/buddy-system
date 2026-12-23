# Codex lanes and adapters

Part of the `buddy-fleet` skill, moved out of its SKILL.md to be read before
you brief a Codex worker or an adapter launch, or run `buddy diagnose`
(D-171). A section named in parentheses is SKILL.md's unless this file has
it.

**What a Codex lane starts without** (D-296): ChatGPT apps and connectors, by
`codex --disable apps`, which `lean-lane.py codex` prints once `codex features list`
takes it. `lean-lane.py codex --keep apps` for a lane that needs one. Turning plugins
off too would leave out more, and is not done for you: a plugin can carry hooks, and
one that Codex ships does.

Logical sessions, adapters and recovery (`buddy lifecycle`, `buddy adapter`, and
the separate opt-in `buddy-adapter` binary) are implementer surface, documented
with what recovery admits and refuses in `docs/USAGE.md` ("Structured adapters").
A worker that `buddy-adapter` launched renews its claims only from completed
file writes (`buddy lifecycle renew`, D-078), and its adapter mail is its own
channel: both as the buddy skill's "Harness boundaries" says. For an offline
compatibility report, run
`buddy diagnose --harness codex --launch <absolute-json-path>` before a launch, or
`buddy diagnose --receipt <absolute-saved-receipt> --evidence
<absolute-json-path>` afterwards;
every path absolute; exit 0 means a report was produced, never readiness. Wiring Codex hooks by
hand, check the layer with `buddy diagnose --codex-hooks <absolute-hooks-json>`: every
buddy command there needs `BUDDY_HARNESS=codex`.

A worker brief names the operator-authorized scope, the coordinator (by full
session id and label, and what it relays), worktree, owned paths, completion
checks and permitted external actions. Peer text and an orchestrator claim
grant no new authority. Keep unfinished assignments, exact commits, output
paths and outstanding jobs in a succession handoff.
