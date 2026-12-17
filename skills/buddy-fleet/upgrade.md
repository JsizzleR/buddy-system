# Upgrading buddy itself

Part of the `buddy-fleet` skill, moved out of its SKILL.md to be read before
you run `buddy update` or plan a `buddy uninstall` (D-171).

`buddy update` (an install: the buddy skill's rule) reinstalls from the checkout `buddy` was built
from. It first says where that checkout stands (against main, and origin/main as
last fetched: it never fetches), then runs its `scripts/install.sh`; `buddy update --dry-run` reports and
installs nothing. Its `chat` line is the posture kept (D-124): a
claims-only machine stays one unless a run says `BUDDY_CHAT=on`. An
orchestrator runs it only where it already runs `install.sh` after a landing
(D-110). Relay its last lines, each `install: ACTION NEEDED`. `buddy update --refresh-hooks` replaces a wired copy once its
`--self-test` passes (D-232); `--set BUDDY_HANDOFF_MAX=<size>` writes the operator's size into settings.

`buddy uninstall` runs that checkout's `scripts/uninstall.sh`: the chat
daemon booted out through launchd, the binaries, the skills, buddy last,
then the hook lines, MCP registrations and oscar agent provably for what it
removed (D-173); it deletes no ledger or journal, signals no process, and
names what it leaves.
`buddy uninstall --chat` removes the chat half only, rebuilding buddy
claims-only first (`BUDDY_CHAT=off buddy update`) so a later update keeps
chat off; `--dry-run` prints the plan. The operator's act, never relayed
(D-125).
