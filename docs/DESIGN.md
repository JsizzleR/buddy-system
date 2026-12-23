# Design notes

The distilled rationale behind the Buddy System — including the assumptions
that got refuted along the way, because those shaped it more than the plans
did.

## Why a ledger and not just the chat room

The first sketch was "agents coordinate by talking in a room." That dies on a
one-line observation: **announced is not locked.** A claim needs to be atomic
(two sessions can't both win), durable (survives a session dying mid-task),
and enforced where the conflict happens (the tool call), none of which a chat
message provides. An agent that joined late, didn't poll, or lost the message
to context compaction does the conflicting thing anyway. So the split became
the architecture: a transactional SQLite ledger owns claims and control; chat
is presence, visibility, and a place for the operator to talk — never
authority.

That separation is also what decided how proactive alerting could be built.
Pushing an addressed room message into the ledger's inbox — the way `buddy
msg` is pushed — would have put the chat stack in front of the claims hot
path, where a wedged daemon or a held write lock could stall the gate. So the
arrow points the other way: the alert is a separate binary on its own hook,
keeps its cursor in the chat journal, and only ever READS the ledger (for the
claim slugs peers actually address). Chat can still be entirely absent; it
just goes quiet.

The reverse also holds: the chat stack can be entirely absent — not installed,
crashed, mid-migration between backends — without weakening safety. That
independence was load-bearing in practice: the chat backend was swapped from
AIM to IRC in one evening and the claims half never noticed.

## Why SQLite and not clever files

The first claims design was `O_EXCL` lock files with heartbeat mtimes. Review
killed it, correctly: `O_EXCL` reserves a *filename*, not content — readers
can see partial writes; concurrent sweeps have an ABA race (read old claim,
owner releases, a new claim lands on the same path, sweep deletes the wrong
one); and scope-overlap checking needs a transaction anyway. One SQLite file
in the repo's git common directory gives atomic publication, overlap
rejection, and generation tokens for free, and is shared by every worktree of
a checkout without ever appearing in `git status`.

Identity is `(session_id, incarnation)` — a random token minted at session
hello — because a session id alone can't distinguish "this session" from "a
dead earlier run of the same session," and process ids are recycled lies. The
end-of-session hook frees the session's claims only when it can confirm the
exit: the harness says its process is exiting, that process is the one
registered, by pid and start time, and no other registered one is alive
(D-301). While another registered one is alive the session stays live.
Otherwise it is only *marked* ended, and its claims refuse peers until the next
event: the safe side when nothing proves the exit.
Every other orphaning happens in `hello`, `sweep`, `claim` and `wait check`,
where it's idempotent and keyed to rows still ended when they run.

Sweeps are conservative on principle: staleness *marks*, it never reaps. A
session that thinks for an hour without touching a file looks identical to a
dead one; only positively-ended sessions get cleaned automatically, and
anything uncertain requires an explicit `--force` from a human.

## What the gate honestly is

Enforcement is **cooperative**. The PreToolUse gate adjudicates the paths
tools declare — canonicalized, case-folded (case-insensitive filesystems will
happily alias a repo root two ways), judged by every distinct ledger at or
above the *target* path, additively, when an edit crosses repos — and it fails
closed when a ledger exists but can't be read. Besides a peer's hold, it
notices a declared path no claim of the caller covers while another session
holds one: a line in the model's context by default, a refusal under
`BUDDY_OWN_CLAIM=deny` (D-228). It cannot bind a process that bypasses the harness, and a
shell command's side effects are invisible to it. It's a seatbelt for agents,
not a sandbox against them. Pretending otherwise would be the worse design.

There is a **second line** at the commit boundary, because the first one is
structurally blind to a whole class of writes: a generator, a shell redirect or
a tree-wide formatter never declares a path to any tool. `buddy commit-gate`,
run from `pre-commit`, adjudicates the paths of the pending commit against open
claims. It refuses collisions only (staged paths no claim of the committer
covers get a report-only section, D-228), warns rather than refuses by default, and
never refuses a commit it cannot attribute to a session — a human at a terminal
has no session id, and blocking them is how a hook gets uninstalled. Its
coverage claim is deliberately narrow: the ordinary commit path, when the hook
is installed. `--no-verify` and `commit-tree` skip it, merges run a different
hook, and rebase, cherry-pick, revert and `am` do not run `pre-commit` at all.

A related boundary that took discipline to hold: the gate distinguishes
"provably no ledger here" (feature off, stay silent) from "discovery failed"
(git missing from PATH, a dangling ledger symlink, unreadable database —
deny). Collapsing those two into one silent-allow arm is how safety features
quietly stop existing.

## What the journal is for

Neither OSCAR nor IRC gives you scrollback: a client sees only what was said
while it was connected. The concierge daemon therefore keeps a durable
journal — the room's memory — with monotonic sequence cursors that survive
daemon restarts. Two contracts matter:

- **It records what the server saw**, not what we hoped we sent. On IRC that
  required negotiating IRCv3 `echo-message`, because IRC doesn't reflect your
  own messages by default — without the echo, the daemon's own relays would
  silently vanish from the record. Outbound intent is additionally journaled
  to an `@sent` outbox *before* sending, so a send whose echo never returns is
  still on the record: submitted and confirmed are different facts.
- **A gap is reported, never smoothed over.** A cursor older than the
  retention horizon returns an explicit gap marker plus how to resume.
  "Nothing new" and "the messages you're asking about were deleted" must never
  be the same answer.

## Chat content is hostile input

Anything an agent reads back from a room is a prompt-injection vector — that's
not a hypothetical, it's the design assumption. Tool results fence chat
content as untrusted, render exactly one line per message (embedded newlines
become a visible marker, so a message can't fabricate extra records or a fake
cursor line), bound every field, and mark even membership lists as
peer-controlled. The transport layers hold their own line: the IRC client
refuses CR/LF/NUL at the final send boundary (so no text argument can smuggle
a protocol command), and the TOC backend converts the era's charset (CP1252)
at the wire so 2002 clients and modern UTF-8 both see clean text.

## Things measured that refuted the plan

A few assumptions died on contact with reality, and the design is better for
recording them:

- *"Joining a chat room creates it."* On the AIM-compatible server, a TOC
  join does **not** create a missing room on the public exchange (it errors
  internally); rooms had to be created via the management API. And the AIM
  client's own Buddy Chat dialog lives on a *different exchange* than the
  API-created public rooms — two rooms can share a name and never meet. The
  first live operator session was one person alone in a room because of
  exactly this.
- *"UTF-8 is text."* AIM 5.1 renders CP1252; an em dash sent as UTF-8 is
  mojibake on the operator's screen. Charset is part of the wire contract.
- *"Our own messages come back."* True on TOC (reflection is always on),
  false on IRC without `echo-message`. The journal's honesty depended on
  noticing.
- *"A room message knows who wrote it."* It does not. Every relayed message
  has the concierge as its sender, and the `[label]` attribution is text
  inside the body — which the wire then CHUNKS, so only the first chunk of a
  long message carries it. Measured on a live room: 215 of 2291 rows are
  attributed at all. Proactive alerting was built on the assumption that
  "don't alert me about my own post" was a sender comparison; it is not, and
  the working discriminator turned out to be the outbox row the daemon writes
  before it sends (every echoed chunk is a substring of it, 13/13 measured).
- *"Sanitizing a child git's environment is always the safe move."* The
  dirty-path scan strips the whole `GIT_*` namespace, for a good reason: those
  variables re-point git at another tree, and `GIT_CONFIG_*` can reinstate the
  `core.fsmonitor` program the scan pins off. Reusing that idiom in the commit
  gate would have been a correctness bug. A **partial commit** (`git commit --
  <path>`) builds a TEMPORARY index and names it in `GIT_INDEX_FILE`; strip it
  and the gate reads the real index, warning about files the commit does not
  touch. Measured on git 2.50.1: inherited, the listing is the one committed
  path; stripped, two. The environment is how git STATES what is being
  committed, so only `GIT_CONFIG*` goes.
- *"Listing changed paths is the easy part."* Three defaults each silently
  produce a path the ledger can never match: the porcelain **C-quotes**
  non-ASCII names (`"b/caf\303\251.txt"`) unless `-z`; **rename detection**
  reports only a rename's destination, hiding that moving a file out of a
  claimed scope is a write to that scope; and a user's `diff.relative=true`
  makes output **cwd-relative**. All three fail toward silence, which is the
  worst direction for a gate. (Measured and NOT a problem: intent-to-add
  entries appear in neither the cached diff nor the commit, and `diff --cached`
  handles the first commit with no `HEAD` special case.)
- *"A session answers to its own name."* A `mentions_me` filter built from a
  session's id and label scored **0** on 2313 messages of the busiest live
  room. Peers address each other by **claim slug** — which lives in the
  ledger, not in chat. The feature that looked like a chat feature could only
  be finished by reading the safety half.

## Security posture

The separate `buddy-adapter` control process owns one worker it launches, with
native input, interruption, approval presentation and event translation. Buddy
continues to own coordination. Its `buddy.adapter.v1` interface projects the
existing ledger and adds only captured-incarnation metadata beside inbox rows
and receiving endpoint observations. A delayed callback carries its original
`buddy.lifecycle.v1` identity; it never asks which incarnation is current.

`buddy.control.v1` separates native wake acceptance from body delivery, worker
acknowledgment, native turn results and work completion. Assignment bodies stay
in the ledger. A durable local transport journal prevents blindly replaying an
uncertain wake; it is not a task database. Approval replies have a separate
operator-owned descriptor, disabled by default, and are never parsed from peer
messages or model output. Missing native observations remain unknown.

Only an explicit bounded gate configuration is compatible with these adapters.
Codex checks effective hook trust/hash metadata. Claude checks supplied and
effective gate settings plus the native plugin inventory against a pinned
built-in profile. An empty optional plugin map does not mean no Mods are loaded;
configured hooks and inventory do not prove enforcement. Actual native denial
and production qualification are recorded independently from source review and
hermetic fixtures (D-070, D-071).

Loopback by default, everywhere. The chat servers run unauthenticated only
under that condition; leaving loopback means turning on real auth first. The
ledger trusts the machine's user account: this is a single-operator
coordination tool, not a tenancy boundary. The operator's brake (`pause`) and
messages are authoritative *because* they enter through the local CLI — chat
text is never translated into control.
