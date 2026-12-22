#!/bin/sh
# overhead-report.sh — what buddy costs in model context and model requests,
# per week, read from Claude Code transcripts: the token-overhead audit's
# instrument (#149), landed (#165). Counts, byte lengths, token counts, ISO
# week labels and fixed marker names only: no message text, prompt, command,
# path, hook text, tool result or session id is ever printed.
#
#   sh scripts/overhead-report.sh [--weeks N] [--repo] [--jobs N]
#   sh scripts/overhead-report.sh --calls
#   sh scripts/overhead-report.sh --self-test
#
# It reads every project under ~/.claude/projects (buddy's cost is the
# machine's: every project's sessions run its hooks), read-only, every file
# whatever its age; --weeks N prints the newest N weeks only. --repo adds
# each table again for this repository alone: project directories named for
# its main checkout or beginning with that name and '-' (its worktrees; a
# sibling checkout so named is counted too). --jobs N parses with N worker
# processes (default min(4, cpus-1)).
#
# WHY IT EXISTS. Three cost audits used three scripts that went with their
# scratchpads, and their numbers did not compare: the 2026-11-02 audit could
# not reproduce the 2026-10-28 component split. This is the 2026-11-30 one,
# its definitions kept in one block of overhead-report.py and named as #149
# names them (request, coordination-only, carried, tail, handoff anchor,
# above 300k, week), so a later lever (#150, #153) is measured by the same
# counts. Change a definition there and the commit says which #149 number it
# moves.
#
# THE TABLES, each per week (local-time Monday) and main threads unless said:
#   SUMMARY  #149's headline row: requests; coordination-only share of prompt
#            tokens; carried share of cache reads for skills / verb calls /
#            hook text; tail share of prompt tokens; prompt tokens above 300k
#            as a share of the prompt tokens of the sessions that ended that
#            week; coordination-only requests whose first item is `wait`, per
#            1,000 requests.
#   A volume  B session prefix (first request's prompt)
#   C verb calls by verb: `calls`, command and result bytes by the call's
#            FIRST buddy verb (#149's count), and `segments` by each buddy
#            segment's own verb, the call's bytes split evenly over them
#   D coordination-only requests, D2 by first item, E mixed requests
#   F hook text by event and marker kind (needles: literals of buddy's
#            source, which check-overhead-report.sh greps), F2 SessionStart
#   G denials by kind (PreToolUse results carrying a buddy deny literal),
#            G2 `buddy claim` calls whose result has a `REFUSED:` line
#   H skill loads, I buddylist MCP calls, J carried bytes
#   K the tail, M its composition (coordination-only, mixed, text-only,
#            test run, other; tail requests after inbox text in the tail;
#            minutes from the last edit to the last request)
#   N handoff overrun   L subagent requests (in no table above)
#   #150/#153 (docs/TAIL-HANDOFF-RESEARCH.md; definitions turn, trigger,
#   mail sender, act, coordination-only+wake, park, state note):
#   P  tail requests by their turn's trigger, P2 by the mail sender read in
#      the turn, P3 by the buddy hook text since the previous request
#   Q  tail requests by act, Q2 by trigger and act, Q3 every main request
#      by act
#   R  coordination-only against coordination-only+wake
#   S  the READY turn of a parked session and the requests after it, S2
#      those after it by trigger and mail sender
#   T  every main turn by trigger: what a wake costs its recipient; T2 a
#      wake turn and a wait's landing turn back to back
#   U  after the first handoff notice, by phase (to the state note, the
#      note, after it), U2 by phase and act, U3 by trigger
#   #185 (docs/decisions.md D-262; definitions role, wake turn, turn class,
#   wait kind, wait end):
#   V  wake turns (a peer's wake or message, a background wait's notice, a
#      scheduled fire) by role, trigger and what the turn's calls did
#   V2 the turns a background wait's notice opened, by role, wait kind and
#      how the wait ended (landed, expired, replaced ...), with the quiet ones
#   V3 coordination-only requests (D) by role, first item and trigger, and
#      those straight after the Stop's owed-wait line
#   V4 Stops held for the owed-wait line, by role, what the held step did and
#      what opened the next turn (the session's own job, or mail)
#   #218 (definitions wake cause, lane, run): what a coordinator pays per
#   lane launch, the count #217's three wakes per launch went unseen without:
#   W  every coordinator turn by what opened it (the operator, a lane's mail,
#      a hand-on notice, a mail wait re-armed over itself, another job's
#      notice, a keep-alive ...), per lane and per run
#   W2 per week: coordinator sessions, turns, lanes, runs, and turns and mail
#      turns per lane
#   CAVEATS  counts of what was dropped, skipped or not counted
#
# WHAT IT MISSES (the CAVEATS lines count each):
#   - carried is an upper bound: bytes/4 x later requests to a compaction
#     boundary; no other context edit is visible in a transcript;
#   - a buddy call inside `bash -c`, `xargs`, a script or quoted prose is
#     not counted (bash_loose_buddy_mention_not_counted bounds it); one inside
#     `$( )` or backticks IS, since #165 (#149 missed 45);
#   - the test-run bucket of M is a fixed list of runners (the repo's
#     done-checks, `--self-test`, go test|build|vet|run, gofmt, linters, make,
#     cargo, pytest, the JS and Swift runners), a lower bound still; a test
#     behind `buddy mem admit ... && { ...; }` is a test run there;
#   - "after inbox" does not show the mail caused the request, nor a
#     trigger that its turn's requests answer it; a coordinator is a sender
#     label beginning `orc-`, a convention, not a check;
#   - a state note written by `cp`, an editor or a script is not seen;
#   - a role is read off a label or a skill load, so a coordinator wearing
#     another label that never loaded the fleet skill counts as `other`, which
#     also holds every session in no fleet; a wait's end is its CALL's exit
#     status, so `buddy wait --block; <more>` reports the later segment's;
#     turn class `work` holds a wake turn that only looked around with git
#     or a Read before re-arming;
#   - W's mail causes read the inbox lines read in the turn: a turn that
#     read none is mail-unread, and one that read a hand-on beside a READY is
#     lane-mail (one wake carried both); a lane launched by a script counts
#     only once it mails, and a run only by its forming claim's
#     `.buddy/slot/main` scope;
#   - edge weeks are partial; transcripts older than Claude Code keeps
#     (about 30 days) are gone.
#
# --calls (#216, D-280) prints instead what each coordinator call the ledger
# recorded was followed by, keyed by `buddy calls`'s ids: P1 a lane's
# hand-on (its successor's first cache write and start-up tokens, beside a
# floor on what extending would have carried), P2 an extend grant (the turns
# run past the old size, beside this ledger's median start-up), P3 a closed
# run (riders' wait, tier runs, running to close, beside the median), P4 a
# lane item's wall time. overhead-report.py's calls block holds the
# definitions. The ledger is read as fleet-report.sh reads one, from a
# private immutable copy; what is not observed prints `unknown`. A ledger
# it will not read exits 1 with one fixed phrase.
#
# KNOBS
#   CLAUDE_PROJECTS_DIR  where transcripts live (default ~/.claude/projects;
#                        the done-check points it at a fixture)
#   BUDDY_LEDGER         --calls' ledger (default: <git common dir>/buddy.db
#                        of the cwd's checkout), at schema 22
#
# A usage error exits 2 with `refused: <reason>` last on stderr and nothing on
# stdout; an internal error prints only its exception's type.
set -eu
command -v python3 >/dev/null 2>&1 || { echo "overhead-report: missing required command: python3" >&2; exit 2; }
exec python3 -I -B "$(dirname -- "$0")/overhead-report.py" "$@"
