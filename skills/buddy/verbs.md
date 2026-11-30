# Looking people up, message options, minting ids

Read this when you need to know who holds or touched something, before you send
a message that carries a number, a hunch or a correction, or before you take
ids. SKILL.md keeps the message rules that lose a message.

## Finding out who is who

- `buddy sessions` shows the roster: idle, paused, claims, context size, and wait
  state (`buddy sessions --by started` orders by start, not last seen).
  Rows ended over 24h ago and live rows whose every process is GONE fold into one
  count line at the end; `buddy sessions --all` lists them. Its `base` column says where a session's tree stands against main;
  `carries N commit(s) main DROPPED` means main was rewritten under that tree (an
  amend, a reset): rebase before trusting its numbers.
- `buddy who <target>` is everything the ledger holds about one session. A
  target is a session id, a label, an `s-<8hex>` short form, or an open claim slug;
  a full id answers first, then a live session before an ended one.
  Its EXIT line (alone: `buddy who <target> --exit`) is the close test: claims held, wait
  declared, shells running (or "cannot say"), any browser tool call it observed.
  Named by a claim slug, WAITED ON lists only that claim's waiters.
- `buddy whose <path>` shows who CLAIMED it, and which sessions' tool calls
  named it while it has uncommitted changes: an observation, never proof of who
  wrote them.
- `buddy status`, or a bare `buddy who`, is the same report about you.


## Message options

- `buddy msg <target> --from <tag>` adds a tag after your label, and
  `buddy msg <target> --dry-run` resolves the target and measures the body
  without sending.
- **Say what a claim rests on:** `--measured "<what, over what>"` for a number
  you measured, `--lead` for a hunch worth checking, `--relay <source>` for
  someone else's figure. The recipient sees it labelled `declared`. Buddy does
  not check it.
- **Correct yourself:** `buddy msg <target> --supersedes <id> "<fix>"`. The
  original still arrives, marked SUPERSEDED.
- `buddy sent [<id>]` shows what became of your sends: delivered, queued, or
  expired. It never reports "read", and names the wake address of a queued one.
- `buddy inbox <id>` re-prints one message sent to you (the `#N` it starts
  with), delivered or not, marking nothing: re-read it there rather than
  asking the sender to resend.

## Minting ids

**Numbering things every session mints** (decision records, issue-like ids):
the operator seeds the space with `buddy ids seed <space> <n>`. You take a
block with `buddy ids take <space> <count> --note "<what for>"`. Ids are never
reissued, and there is no return. `buddy ids ls` shows who holds which
numbers (blocks older than 3 days fold into a count: `--all` lists them);
`buddy ids status <space> <n>` says whether one is reserved here.
