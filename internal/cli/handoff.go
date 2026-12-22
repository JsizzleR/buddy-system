package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

// EnvHandoffAt is the operator's declaration of the prompt size at which THIS
// session should hand its work to a successor, in tokens ("500k", "1M"),
// parsed exactly as EnvContextWindow is (declaredWindow: the same suffixes,
// the same wrap guard, and unset or unparseable is OFF).
//
// WHY (#46, D-055). An orchestrator cannot tell it has grown past the point
// its operator wants it handed off, and nothing told it. Measured over one
// fleet repo, 15 days: 4 orchestrator successions, and in 3 of them the
// OPERATOR noticed the size and started the handoff. The one that went well
// was told early (~290k) and took 43 s with no operator prompt; the one that
// went badly auto-compacted at 970k, grew back to 919k before anyone asked,
// and its successor took 17 operator prompts over 2 hours to re-orient. The
// roster already prints `prompt 507k` for anyone who looks — but the model
// does not know its own prompt size, and `buddy status` is a place it has no
// reason to look.
//
// DECLARED, like the window (D-015), and for the same reason: it cannot be
// derived. Nothing in a transcript says which session is the orchestrator,
// and roles were cut (D-015) — so the operator sets it on the ONE process it
// applies to (`BUDDY_HANDOFF_AT=500k claude`), and lanes are never nagged. A
// hook is a child of its session's own process, so the declaration reaches
// that session's hooks and no other session's.
const EnvHandoffAt = "BUDDY_HANDOFF_AT"

// EnvHandoffMax is the operator's declaration of the largest size a finish-up
// allowance may reach (D-270, #192), parsed as EnvHandoffAt is. Declared for
// the reason the size is (D-015, D-055): it is one operator's number, and no
// built-in one is right for another. UNSET OR UNPARSEABLE MEANS NO GRANTS:
// `buddy extend` refuses, and a reader counts none.
//
// WHY A MAXIMUM AT ALL. The size exists because of what was measured past it:
// in the busiest project 129 of 184 sessions passed 300k, and $852 fell on
// requests at 300k or more (the 2026-11-13 audit). The bound is what keeps
// that saving while one nearly finished lane is spared a successor's cold
// start.
const EnvHandoffMax = "BUDDY_HANDOFF_MAX"

// grantedSize is the size a session declaring at hands off at, granted size,
// in a process declaring max: the grant up to max, and never below at.
//
// THE READER'S OWN max, though `extend` already judged the grant against the
// granter's: a maximum the operator lowered binds grants already standing, and
// an inline `BUDDY_HANDOFF_MAX=2M buddy extend` gains nothing. A size declared
// above max stays itself: a grant can only add.
func grantedSize(at, max, size int64) int64 {
	if size > max { // max 0 (undeclared) leaves nothing
		size = max
	}
	if at <= 0 || size <= at {
		return at
	}
	return size
}

// handoffNote is the one line busy adds to the prompt that opens a turn when
// the session's LAST OBSERVED prompt is at or past its declared handoff size,
// and "" otherwise: undeclared, unparseable, no observation yet, or under.
//
// THE OBSERVATION LAGS BY ONE REQUEST. It is the footprint the Stop hook (or
// the last beat) read from the session's own transcript — the same number the
// roster prints as `prompt N` — so the line says "last observed" and carries
// the turn's age, never "now". A prompt hook cannot know the size of the
// request it is about to open; claiming to would be the confident wrong
// number D-015 exists to stop.
//
// ONCE PER STEP, on a turn-opening prompt, and otherwise only after a claim
// of a new item (claimHandoff, D-224: a typed verb's own output) — never on beat.
// Beat fires on every tool call, and a line repeated fifty times a turn is a
// line that gets tuned out, at a context cost on exactly the session that can
// least afford it. A turn that runs no tool at all (an orchestrator answering
// its operator in prose) still gets it, which beat could not give. It used to
// be once per TURN (D-055); see busyHandoff for why it is now once per step
// (D-096).
//
// AN OBSERVATION, NOT A CONTROL (invariant 10). It refuses nothing, reserves
// no slug (D-030), names no role, and schedules nothing: what to do about it
// is the skill's recipe, which the line only points at. It names BOTH arms
// (D-064): once the size is declared fleet-wide in settings, a lane hears it
// too, and a lane must not open its own successor (D-056). Since D-254 the two
// arms differ in more than who opens the successor: a coordinator still
// finishes its round and writes its handoff file, while a lane finishes only
// the tool step in hand, writes no state note, and hands its claims to its
// coordinator in the one PAST SIZE+DONE report. The line said "finish the
// round" for both and cited a lane step that had moved (6, then 5; #184), so
// each place it cites is now pinned to the skill text by
// TestHandoffNoteCitesTheSkillAsItReads: moving a step fails the tier.
func handoffNote(now time.Time, at int64, c store.ContextSample, observed bool) string {
	return handoffLine(now, at, c, observed, EnvHandoffAt)
}

// handoffLine is handoffNote with the words for where the size came from: the
// variable, or the grant that moved it (D-270).
func handoffLine(now time.Time, at int64, c store.ContextSample, observed bool, from string) string {
	if at <= 0 || !observed || c.Prompt < at {
		return ""
	}
	return fmt.Sprintf("BUDDY: your prompt was %s at your last observed request (turn %s ago), "+
		"at or past the %s you hand off at (%s) — a coordinator finishes its round and hands off "+
		"(buddy-fleet skill, \"Handing off a coordinator\"); a lane finishes the tool step in hand, writes no state note "+
		"and hands its claims on with PAST SIZE+DONE (buddy skill, \"Landing through an orchestrator\" step 5)\n",
		tokens(c.Prompt), age(now, c.TurnAt), tokens(at), from)
}

// extension is a session's finish-up allowance as THIS process counts it
// (D-270): the size it comes to here, and whose grant it is. ok is false when
// there is none, or it adds nothing to the declared size. read is false when
// the ledger would not say: busy then says nothing rather than the declared
// size's line over a grant it could not see. A claim's line is the declared
// size's either way.
func extension(st *store.Store, si store.SessionInfo, env Env, at int64) (size int64, by string, ok, read bool) {
	size, g, ok, read := grantOf(st, si, env, at)
	return size, g.Granter, ok, read
}

// grantOf is extension with the whole grant, for the NEARING line, which
// reads the prompt it was granted at (busyNearing).
func grantOf(st *store.Store, si store.SessionInfo, env Env, at int64) (size int64, g store.HandoffGrant, ok, read bool) {
	most := declaredWindow(env.getenv(EnvHandoffMax))
	if most <= at {
		g.ID = -1 // no grant can count, so none is read, and NearingTell checks none
		return at, g, false, true
	}
	g, has, err := st.HandoffGrantOf(si.SessionID, si.Incarnation)
	if err != nil {
		return at, store.HandoffGrant{}, false, false
	}
	if !has {
		return at, g, false, true
	}
	size = grantedSize(at, most, g.Size)
	return size, g, size > at, true
}

// handoffStep is the growth past the declared size after which the line is
// said again: at the size, then at every 25k past it (D-096).
//
// WHY 25k, from the counts. Per turn, the prompt grows by a median of 1.9k
// (p75 6k, p90 24k, p95 48k; 662 main-thread turns of this repo's own
// sessions), so 25k is about a dozen ordinary turns, and only one turn in ten
// grows past it alone. On one fleet the line fired 442 times in 87 sessions,
// up to 27 in one, while lanes ran to ~350k against a 300k declaration: one
// line per turn past it. At 25k that lane hears three lines (300k, 325k,
// 350k): enough that a session still growing hears it again, few enough that
// it is still read.
const handoffStep = 25_000

// busyHandoff reads what handoffNote needs for one session: its declaration
// from this process's environment and its observation from the ledger, for
// its CURRENT incarnation only (sampleOf) — a predecessor's footprint is not
// this session's, and a revived session that has not yet taken a turn has no
// number to be told about.
//
// ONCE PER STEP (D-096, amending D-055's "per turn"). The line said the same
// thing on every turn-opening prompt past the size: 442 times in 87 sessions
// on one fleet, up to 27 in one session, on the task notifications, subagent
// hand-backs and /loop keep-alives of lanes already parked after their
// handoff, and twice when two queued prompts opened together. Now the
// observation's STEP past the size — 0 at the size, 1 at +25k, … — is claimed
// in the ledger (store.HandoffTell) and the line printed only by the call that
// claimed it. Under the size, the claims are forgotten — by the newest
// sample's own upsert, which carries the declared size (sampleOfUsage) — so a
// session that compacts and grows back is told at its next crossing.
//
// EVERY KIND OF TURN, because the payload cannot tell them apart. The turn's
// origin (typed, task notification, peer message or hand-back, scheduled
// wake) is on the TRANSCRIPT's user record (`origin.kind`, `turnOrigin`), but
// the UserPromptSubmit payload carries only the prompt text, prompt_id and
// the session fields (read from the 2.1.304 hook-input builder), and the
// record is not on disk when this hook runs: measured 2026-10-20 on 2.1.304,
// 7 of 7 turns (typed, task notification, peer message, agent hand-back,
// /loop wake) had no record at hook time nor 300 ms later. And deferring the line to a typed prompt would starve
// exactly the session it is for: in this repo's own transcripts 234 turns
// opened on a task notification and 137 on a peer message against 329 typed,
// and a fleet coordinator can go hours between typed prompts. Told once per
// step, a turn of any kind carries it into the session's context, and the
// repetition the fleet complained of is gone.
//
// A ledger error while claiming says nothing: the line is advice (invariant
// 10), and a missed step is told at the next one.
//
// A GRANT MOVES WHERE THE LINE STARTS, NOT THE GRID (D-270). Past the declared
// size, the session's grant (extension) is read, and under the granted size
// nothing is said. The steps stay on the grid from the DECLARED size, the one
// number a grant or a moved maximum does not change: on a grid from the
// granted size, lowering the maximum would renumber the steps and tell one
// already told again. RecordContext's reset stays the declared size's, for the
// same register.
func busyHandoff(st *store.Store, si store.SessionInfo, known bool, env Env) string {
	at := declaredWindow(env.getenv(EnvHandoffAt))
	if at <= 0 || !known {
		return "" // the common case costs no ledger read
	}
	c, observed := sampleOf(st, si)
	if !observed {
		return ""
	}
	if c.Prompt < at {
		return "" // under: claim nothing (the sample's own upsert reset the step)
	}
	size, by, extended, read := extension(st, si, env, at)
	if !read || c.Prompt < size {
		return ""
	}
	if told, err := st.HandoffTell(si.SessionID, si.Incarnation, c.Prompt, (c.Prompt-at)/handoffStep); err != nil || !told {
		return ""
	}
	if extended {
		return handoffLine(nowOf(env), size, c, observed,
			fmt.Sprintf("extended by %s; %s is %s", fence.Field(by, 64), EnvHandoffAt, tokens(at)))
	}
	return handoffNote(nowOf(env), at, c, observed)
}

// claimHandoffHeld is what claimHandoff needs from BEFORE the write: the
// slugs the caller holds, read only when a handoff size is declared (the
// common case costs no ledger read). armed is false when undeclared or when
// the read failed; either says nothing (invariant 10).
func claimHandoffHeld(st *store.Store, si store.SessionInfo, env Env) (held []string, armed bool) {
	if declaredWindow(env.getenv(EnvHandoffAt)) <= 0 {
		return nil, false
	}
	all, err := st.Claims(false)
	if err != nil {
		return nil, false
	}
	for _, c := range all {
		if c.Owner.SessionID == si.SessionID {
			held = append(held, c.Slug)
		}
	}
	return held, true
}

// claimHandoff is handoffNote's line on a successful claim of a NEW ITEM by
// a session whose last observed prompt is at or past its declared handoff
// size (D-224, issue #141; reopens what D-142 recorded as not built).
//
// WHY AT THE CLAIM. busy speaks when a prompt opens a turn, and a lane told
// there may already be mid-turn on the next item. Measured over 21 days of one
// machine's transcripts: of 386 lanes told, 22 took new work after the notice
// (a new item, or an Agent call after finishing one), all in one project, and
// 7 of the lanes that claimed a new item past the size had not been told at
// all (they crossed mid-turn). The claim is the one moment new work starts,
// and it is a typed verb's own output, printed once per claim, so the
// repetition that kept the line off beat (D-055, D-096) does not arise.
//
// A NEW ITEM is all of: a slug the caller did not hold before this claim (a
// re-claim refreshes, D-030), compared EXACTLY, as the ledger looks a slug up
// (`Item` held, `item` is a second claim); some scope outside .buddy/slot/,
// judged on the scope as the ledger stores it (NormalizeScope: a slot spelled
// `./.buddy/slot/x` is a slot, and `.buddy/slot/../../pkg` is `pkg`), since
// a slot serves the item in hand; and a slug that neither extends a held one
// nor is extended by one (`<held>-…`, the `<item>-shared` convention), folded
// by the one rule (invariant 13). Both spellings found by the Codex code pass. That is a shape test, not intent: a sibling can be
// new work and an item can serve the one in hand; the line is advice either
// way, and a coordinator that assigned the item knowingly hears the lane's
// report and decides.
//
// AN OBSERVATION (invariant 10): it refuses nothing and changes no exit code;
// the claim is made before it is said. The step register (D-096) is busy's
// and is not touched: a claim past the size says it whatever busy has told.
//
// THE DECLARED SIZE, GRANT OR NOT (D-270): a finish-up allowance is for what
// was left of the item in hand, so a new item under one is told, and told so.
func claimHandoff(env Env, st *store.Store, si store.SessionInfo, slug string, scopes []string, held []string, armed bool) string {
	if !armed {
		return ""
	}
	stored := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		if n, err := store.NormalizeScope(sc); err == nil {
			sc = n // the claim succeeded, so every scope normalized; raw is a fallback
		}
		stored = append(stored, sc)
	}
	if slotClaim(stored) {
		return ""
	}
	f := store.Fold(slug)
	for _, h := range held {
		g := store.Fold(h)
		if h == slug || strings.HasPrefix(f, g+"-") || strings.HasPrefix(g, f+"-") {
			return ""
		}
	}
	c, observed := sampleOf(st, si)
	at, from := declaredWindow(env.getenv(EnvHandoffAt)), EnvHandoffAt
	if size, by, extended, _ := extension(st, si, env, at); extended {
		from += fmt.Sprintf("; the %s %s extended you to is for finishing, not for a new item", tokens(size), fence.Field(by, 64))
	}
	return handoffLine(nowOf(env), at, c, observed, from)
}

// busyNearing is the NEARING line (D-274, #215): once, on the prompt that
// opens a turn, when the session's last observed prompt has reached 85% of
// the size it hands off at (store.NearHandoff) and not the size itself, whose
// line is busyHandoff's. "" otherwise.
//
// WHY BEFORE THE SIZE. A coordinator may extend a nearly finished lane
// (D-270), but in one coordinator run of about two hours four lanes reached
// 300k and handed off, and it extended none: the first word it heard was the
// lane's PAST SIZE+DONE, after which the lane had handed its claims back and
// stopped (#215). A lane cannot send a message by itself, so the hook tells
// the LANE to send one, with what only it knows (what is left, its estimate
// of the tokens to finish), and the coordinator answers `buddy extend` or
// nothing. No answer means the lane hands off at its size, as before.
//
// THE SIZE A GRANT MOVED IT TO, NOT THE DECLARED ONE: a lane extended to 400k
// is told at 340k, so it can say again what is left, and its coordinator can
// grant more up to the maximum or let it hand off. A grant re-arms the notice
// (GrantHandoff), except that a lane the grant already found past 85% of the
// new size is not told at once: its coordinator granted knowing its size, and
// the line would only send the report it just answered back to it.
//
// ONCE PER CROSSING, on the step register (store's values below zero): a lane
// that falls under 85% of the declared size and grows back is told again, one
// that falls only into the band is not, and one already told the handoff line
// is not told this one on the way back up. Same reasons as busyHandoff's for
// riding busy and never beat, and every kind of turn.
//
// AN OBSERVATION (invariant 10): it refuses nothing, and the message is the
// lane's to send, a peer's word, never control (invariant 4).
func busyNearing(st *store.Store, si store.SessionInfo, known bool, env Env) string {
	at := declaredWindow(env.getenv(EnvHandoffAt))
	if at <= 0 || !known {
		return ""
	}
	c, observed := sampleOf(st, si)
	if !observed || c.Prompt < store.NearHandoff(at) {
		return ""
	}
	size, g, extended, read := grantOf(st, si, env, at)
	if !read || c.Prompt >= size {
		return "" // past the size: busyHandoff's line, or nothing it could see
	}
	near := store.NearHandoff(size)
	if c.Prompt < near || (extended && g.Prompt >= near) {
		return ""
	}
	if told, err := st.NearingTell(si.SessionID, si.Incarnation, c.Prompt, g.ID); err != nil || !told {
		return ""
	}
	from := EnvHandoffAt
	if extended {
		from = fmt.Sprintf("extended by %s; %s is %s", fence.Field(g.Granter, 64), EnvHandoffAt, tokens(at))
	}
	return nearingLine(nowOf(env), size, c, from)
}

// nearingLine is busyNearing's words. Its own prefix, not the handoff line's
// "BUDDY: your prompt was", which scripts/overhead-report.py counts as that
// line: "BUDDY: NEARING" is its kind there. Both arms, as handoffLine names both
// (D-064): the size may be declared fleet-wide, so a coordinator hears it too,
// and its extend is the one it may give itself.
func nearingLine(now time.Time, size int64, c store.ContextSample, from string) string {
	return fmt.Sprintf("BUDDY: NEARING your handoff size: your prompt was %s at your last observed request (turn %s ago), past %d%% of the %s you hand off at (%s) — "+
		"a lane sends its coordinator ONE message beginning NEARING SIZE (this size, what is left, its own estimate of the tokens to finish) and works on; "+
		"a coordinator with one batch left may extend itself (buddy skill, nearing.md)\n",
		tokens(c.Prompt), age(now, c.TurnAt), store.NearPercent, tokens(size), from)
}

// nearingListMax bounds the coordinator's list per prompt; the rest are
// listed at its next one (store.NearingList).
const nearingListMax = 12

// busyNearingList is the coordinator's half (#215 Ask 2): when this session
// holds the open claim orc-<project> (a second coordinator gets no list:
// store.NearingList says why), one line listing the sessions told NEARING since
// its last prompt, each once, with the extend it may answer with. "" for anyone else, in a fleet's ledger
// (which refuses extend), and when no size is declared here (the common case
// costs no ledger read).
//
// LABELS AND COUNTS ONLY, fenced on one line (invariant 9): what is left is
// in the lane's own message, a peer's text, and stays in the inbox's fenced
// block. A ledger error says nothing (invariant 10); the listing was not
// moved, so the next prompt says it.
func busyNearingList(st *store.Store, rc repoContext, si store.SessionInfo, known bool, env Env) string {
	at := declaredWindow(env.getenv(EnvHandoffAt))
	if at <= 0 || !known || rc.fleet != "" {
		return ""
	}
	project := mainCheckoutName(filepath.Dir(rc.ledger))
	if project == "" {
		return ""
	}
	lanes, err := st.NearingList(si.SessionID, si.Incarnation, "orc-"+project, nearingListMax)
	if err != nil || len(lanes) == 0 {
		return ""
	}
	now := nowOf(env)
	names := make([]string, 0, len(lanes))
	for _, l := range lanes {
		who := l.Label
		if who == "" {
			who = l.SessionID
		}
		names = append(names, fmt.Sprintf("%s (%s, turn %s ago)", fence.Field(who, 64), tokens(l.Prompt), age(now, l.TurnAt)))
	}
	hint := fmt.Sprintf("no %s is declared here above %s, so extend is refused: they hand off at their size", EnvHandoffMax, tokens(at))
	if most := declaredWindow(env.getenv(EnvHandoffMax)); most > at {
		hint = fmt.Sprintf("answer each in this turn: `buddy extend <label> --at <size> --for \"<what is left>\"` (up to %s) when what is left fits in one more stretch and no new batch starts, or let it hand off at its size", tokens(most))
	}
	return fmt.Sprintf("BUDDY: NEARING their handoff size (each told past %d%% of it): %s — %s (buddy-fleet skill, step 10)\n",
		store.NearPercent, strings.Join(names, ", "), hint)
}
