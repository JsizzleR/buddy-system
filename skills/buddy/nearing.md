# Nearing your handoff size

Part of the `buddy` skill, kept beside its SKILL.md. Read it when a prompt
says you are past 85% of the size you hand off at, or when you are past the
size itself with a short list left (lane step 5).

**What the line is.** The `busy` hook says it once as you cross 85% of your
`BUDDY_HANDOFF_AT` (255k of 300k), or of the size your coordinator extended
you to (`extended by <label>` in the line). It is said again only after you
fall back under 85% of the declared size, or after a new grant. Like the size
line, it is an observation: it refuses nothing.

**A lane, in the same turn, sends ONE message and works on:**

    buddy msg orc-<project> "<item> NEARING SIZE <prompt>/<size>: left: <list>; to finish: ~<N>k"

- `<list>` is what is left as steps that END: a fold, a test run, a review
  pass, READY. "And then" is not a step.
- `<N>k` is your own estimate of how much your prompt grows before you are
  done: big tool outputs (test logs, diffs, a review) count, not your words.
- Do not wait for an answer. The coordinator answers `EXTENDED to <size>`,
  which may also come unasked, before this line (your `buddy sessions` row
  then says `granted <size>`), or nothing, which means hand off at your size
  as ever (lane step 5).
- Told this again under a grant: send again only if the list changed or it no
  longer fits.

**Past the size, with no grant, and a short list left** (you crossed in one
turn, or your NEARING SIZE got no answer): once, you may ask,
`buddy msg orc-<project> "<item> ASK EXTEND <size>: left: <list>"`, rest on
`buddy wait --for-mail --until 4m --block`, and do the list if your
`buddy sessions` row says `granted`. Else hand on as lane step 5 says.

**A coordinator** told this about itself, with one batch left that ends
(the run landing, its lanes to close), may extend itself: the `buddy-fleet`
skill's `handoff.md`, "Nearly wrapped up?". With more to come, it is a
successor's.
