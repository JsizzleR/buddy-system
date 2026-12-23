package cli

// STALE, keyed on the HOLDER (D-090). One judgement, every view.
//
// THE FAILURE. A claim renews only when a tool call names a path it covers
// (store.Beat), so two kinds of claim go unrenewed while their holder works:
// a `.buddy/slot/` claim, which names a resource no tool call ever touches,
// and a parked lane's claim, held across a wait in which it edits nothing.
// Every view then marked the claim STALE by its renewal alone, and the
// refusal said "holder last renewed 34m ago; it still refuses, so ask the
// operator" about a holder seen five seconds earlier. On one fleet of 144
// sessions, 6 of 7 claim refusals in one bucket carried that note with every
// holder live, and three decisions turned on it: a lane deferred its work, a
// lane told the operator "only you can free a stale claim" about a six-hour
// slot whose holder was running ("6h stale, seems something off?"), and a
// lane re-claimed "so they aren't swept" — stale never sweeps. staleNote's
// own comment said the intent was "the holder had stopped beating"; what it
// computed was the claim's renewal.
//
// THE RULE. Renewal still decides whether there is anything to say: a claim
// renewed inside StaleAfter, or whose renewal was never recorded, says
// nothing, unless its holder ENDED or is MISSING. Past it, the HOLDER decides the words:
//
//   - the holder has ENDED: said at any age, with the plain sweep or the
//     successful claim that frees it. It said "ask the operator", who has
//     nothing to decide there (D-301);
//   - every process it registered is GONE, or it has not been seen past
//     StaleAfter: STALE, and "ask the operator" — the wording issue #18
//     introduced, for the case it was written about;
//   - otherwise the holder is live and seen: "claim unrenewed 34m; holder
//     seen 5s ago", and the move is to ask the HOLDER, `buddy msg <slug>`;
//   - a claim whose every scope is a `.buddy/slot/` path, held by a live
//     holder, says NOTHING. A slot is a resource, not a file: no tool call
//     can renew it, so "unrenewed" is true of every slot held past thirty
//     minutes and tells the reader nothing about whether the run it guards
//     is alive. The holder's liveness is the whole story there, and when
//     the holder is live there is no story.
//
// WORDS ONLY. Nothing here reaches a verdict: a claim refuses, renews, is
// orphaned and is swept exactly as before (D-022, D-026, invariant 11). GONE
// is the roster's diagnostic, read the same way — nothing ends on it.

import (
	"fmt"
	"strings"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

// holderState is what the ledger knows about a claim's holder, most
// positive evidence first.
type holderState int

const (
	holderLive   holderState = iota // seen inside StaleAfter, and no registered process known GONE
	holderEnded                     // the session said bye
	holderGone                      // it registered processes and none of them exists any more
	holderSilent                    // not seen past StaleAfter
	// holderMissing: the claim names a session the ledger has no row for
	// (issue #126; only a hand-edited ledger does this). Checked FIRST: the row's
	// zero values read as live (no end time) and silent (no last-seen), and the
	// remedies those arms name free nothing here (`sweep --force` and
	// `release --session` both need the row: measured by the panel).
	holderMissing
)

// staleKind is the judgement on one claim.
type staleKind int

const (
	staleNone      staleKind = iota // nothing to say
	staleUnrenewed                  // the claim is unrenewed, its holder is live: ask the holder
	staleQuiet                      // the claim is unrenewed and its holder quiet: STALE, ask the operator; or its holder ended (endedRemedy) or missing
)

// staleness is one claim's judgement with the facts its words quote.
type staleness struct {
	kind    staleKind
	holder  holderState
	session string    // the holder's session id, for the GONE arm's remedy
	renewed time.Time // when the claim last renewed
	seen    time.Time // when the holder was last seen
	ended   time.Time // when the holder ended, if it did
	mine    bool      // the reader IS the holder, by session id (readBy)
	cmd     string    // how buddy names itself in a remedy (buddyCmd)
}

// holders is what one view reads, once, to judge every claim it prints: the
// registered processes of every session, for GONE. A view that cannot read
// them judges without GONE (procs nil): a listing must not fail for the
// reason a claim must, and every other fact rides the claim row itself.
type holders struct {
	env   Env
	procs map[string][]store.ProcRef
	// reader is the session id the view is printed to, "" when nobody said
	// (readBy). Only rowNote's words turn on it.
	reader string
}

// readBy names the reader, so a row can tell its holder "yours" instead of
// "ask the holder" (issue #195: about 640 such lines on two fleets' own
// `status`, each reading as a blocker).
//
// BY SESSION ID, NEVER BY LABEL: two sessions may wear one label, and telling
// a peer "yours" of a claim that refuses it is the one wrong answer here that
// costs something. So only an id somebody said counts: the environment's, else
// asserted (status's own --session, with nothing in the environment). An
// environment that names ANOTHER session wins over the flag, ids that
// disagree name nobody, and whoAmI's guess from the directory is not asked
// for: all three print the peer's words, today's.
func (h holders) readBy(asserted string) holders {
	id, _, err := environmentSession(h.env)
	switch {
	case err != nil:
		h.reader = ""
	case id != "":
		h.reader = id
	default:
		h.reader = asserted
	}
	return h
}

func readHolders(env Env, st *store.Store) holders {
	h := holders{env: env}
	if st != nil {
		if procs, err := st.SessionProcs(); err == nil {
			h.procs = procs
		}
	}
	return h
}

// state classifies a holder. GONE needs EVERY registered process gone: a
// second --resume on one id registers a second process, and one of two gone
// is a session that is still there (the roster prints both).
func (h holders) state(now time.Time, si store.SessionInfo) holderState {
	switch {
	case si.Missing:
		return holderMissing
	case !si.Live():
		return holderEnded
	case h.allGone(si.SessionID):
		return holderGone
	case now.Sub(si.LastSeen) > store.StaleAfter:
		return holderSilent
	default:
		return holderLive
	}
}

func (h holders) allGone(sessionID string) bool {
	procs := h.procs[sessionID]
	if len(procs) == 0 {
		return false // nothing registered is "cannot say", never GONE
	}
	for _, p := range procs {
		if h.env.procAlive(p) {
			return false
		}
	}
	return true
}

// judge is THE staleness rule (see the header). Every view calls it.
func (h holders) judge(now time.Time, c store.ClaimInfo) staleness {
	s := staleness{session: c.Owner.SessionID, renewed: c.Renewed, seen: c.Owner.LastSeen,
		ended: c.Owner.Ended, holder: h.state(now, c.Owner),
		mine: h.reader != "" && h.reader == c.Owner.SessionID, cmd: buddyCmd(h.env)}
	// A holder with no session row is said whatever the claim's age: a claim
	// renewed a minute ago otherwise prints as a plain row, and nothing would
	// say its holder does not exist (Codex design pass, #126).
	//
	// So is an ENDED one's (D-301): its claim is over whatever its age, and
	// for its first half hour the row read as a working session's.
	if c.State == "open" && (s.holder == holderMissing || s.holder == holderEnded) {
		s.kind = staleQuiet
		return s
	}
	// The zero-clock guard (issue #13): an unrecorded renewal is not 56
	// years old, and "unknown" is not "abandoned".
	if c.State != "open" || c.Renewed.IsZero() || now.Sub(c.Renewed) <= store.StaleAfter {
		return s
	}
	switch {
	case s.holder != holderLive:
		s.kind = staleQuiet
	case !slotClaim(c.Scopes):
		s.kind = staleUnrenewed
	}
	return s
}

// slotClaim reports whether every scope of a claim is a resource slot.
func slotClaim(scopes []string) bool {
	if len(scopes) == 0 {
		return false
	}
	for _, sc := range scopes {
		if !isSlot(sc) {
			return false
		}
	}
	return true
}

// holderPhrase says what the ledger knows about a quiet or live holder.
func (s staleness) holderPhrase(now time.Time) string {
	switch s.holder {
	case holderMissing:
		return "holder's session row is MISSING from the ledger"
	case holderEnded:
		return "holder ENDED " + age(now, s.ended) + " ago"
	case holderGone:
		return "holder's harness process GONE, last seen " + age(now, s.seen) + " ago"
	case holderSilent:
		return "holder not seen " + age(now, s.seen)
	default:
		return "holder seen " + age(now, s.seen) + " ago"
	}
}

// byeRemedy names what frees a claim whose holder's harness process is GONE
// (issue #75). A lane killed with no bye (a herdr crash, a pane closed without
// SessionEnd: 68 of 119 closes on one fleet, D-091) leaves its claims open,
// and the remedies the refusals named did nothing for a day: `sweep --force`
// orphans only sessions silent past ForceAfter (24h), and a bare `release` from
// a shared checkout cannot tell who is calling. A plain `bye <id>` does work:
// the manual form ends a session only when no process it registered is alive
// (store.ByeFrom), and then a plain `sweep` orphans an ended session's claims.
//
// Plain, never --force, and only on the GONE arm. --force ends a session
// whatever is still running, so a holder that is merely SILENT, or one resumed
// between this read and the operator's command, would be ended under a live
// process; the plain form re-checks that evidence itself, in the same
// transaction as its effect, and refuses. Nothing here is a verdict: the claim
// refuses exactly as before until the operator acts (invariant 11).
//
// The id is written as a command only when it pastes back as printed (an
// older binary's row may hold any id; pasteID's rule since D-201), and never
// when it starts with "-": shell quoting does not stop `bye` reading
// it as a flag, and an id `--help` printed `buddy bye --help`, which shows the
// usage and ends nothing (Codex code pass).
//
// RESUMABLE FIRST (D-261 R2(a)). GONE is not always a crash: a `claude --bg`
// lane idle 60 minutes is stopped with no SessionEnd, its row live, its pid
// GONE and its claims held, and `claude attach <8hex>` resumed one with its
// claims as they were (D-261, once). A bye there ends a lane the operator
// could have brought back, so the words say so before the bye. Generic: every
// GONE holder gets the clause, a row with no pane included and not singled
// out (keying it on the pane was NOT RULED). Words only, and no read: the
// gate's deny prints this, inside its 100 ms budget (invariant 11 stands;
// nothing here ends or frees anything).
func byeRemedy(session string) string {
	bye := "buddy bye <the holder's id> (it cannot be pasted back as printed)"
	// pasteID (D-201) is this rule and stricter: an admitted id is never
	// empty, never `-`-leading, and pastes back as printed.
	if p, ok := pasteID(session); ok {
		bye = "buddy bye " + p
	}
	return bye + ", then a plain buddy sweep; but first, " + resumableClause(session)
}

// resumableClause is R2(a)'s words, shared by byeRemedy and the gh-stack
// slot's GONE arm (ghSlotHolder, issue #190), so the two cannot drift: a
// release frees the claim a resumed lane still believes it holds, the same
// risk as a bye.
func resumableClause(session string) string {
	return "it may be a background lane: if claude agents lists it, " + attachCmd(session) + " may resume it, claims held"
}

// attachCmd is the resume resumableClause names (byeRemedy, ghSlotHolder).
// The argument is the id's first eight characters (the `<8hex>` `claude --bg`
// prints, its session id's prefix: D-056, D-261's probe 861bb621), written
// only when all eight are lowercase hex, so nothing a peer wrote reaches the
// line but [0-9a-f] (invariant 9 needs no fence for it); any other id is
// named, not written.
func attachCmd(session string) string {
	if len(session) >= 8 && strings.Trim(session[:8], "0123456789abcdef") == "" {
		return "claude attach " + session[:8]
	}
	return "claude attach <the first 8 hex of its id>"
}

// endedRemedy names what frees a claim whose holder has ENDED (D-301): both
// run orphanEnded. A SUCCESSFUL claim, because a refused one rolls back and
// frees nothing (Codex design pass). Any session may run either.
func endedRemedy(cmd string) string {
	return "a plain `" + cmd + " sweep` frees it, and so does any successful `" + cmd + " claim`"
}

// missingRemedy names what frees a claim whose holder has no session row
// (issue #126): a hand-run hello writes the row back, a plain bye ends it (no
// process is registered, so nothing refuses), and a plain sweep orphans an
// ended session's claims. TestAMissingSessionRow runs exactly this and watches
// the claim go. `sweep --force` and `release --session` are never named: both
// need the row, and the panel watched each free nothing.
//
// A bye REFUSED because a process the holder registered still runs (its
// session_procs rows outlive the deleted sessions row) means the holder is
// alive: the words say so and name its two exits, asked or forced (Fable
// cross-check, run as named). An id that does not paste back is one hello
// refuses too (D-201), so that arm names no recipe at all.
func missingRemedy(session string) string {
	if p, ok := pasteID(session); ok {
		return "buddy hello --session " + p + " </dev/null, then buddy bye " + p + ", then a plain buddy sweep" +
			" (a bye refused because its process still runs means the holder is alive: ask it to release, or end it with buddy bye " + p + " --force)"
	}
	return "nothing a verb can do from here (its id cannot be pasted back as printed, and buddy hello refuses it)"
}

// holderName is a claim holder as a sentence or column names it: its label, or,
// when its session row is MISSING (issue #126), its session id, since it has no
// label and an empty one printed "held by  (" with nobody named. Raw: every
// caller fences it for its own slot.
func holderName(o store.SessionInfo) string {
	if o.Missing {
		return o.SessionID
	}
	return o.Label
}

// refusalNote is the tail of a REFUSED line (claim and dry run). It names
// what to do, because that is what issue #18 found missing: a blocked
// session could not tell "somebody is working on this" from "somebody left".
// msgTarget is a name that resolves to the holder (msgTargetFor); it is
// written as a command only when it pastes back as printed (onFlags' rule).
func (s staleness) refusalNote(now time.Time, msgTarget string) string {
	switch s.kind {
	case staleQuiet:
		if s.holder == holderMissing {
			return fmt.Sprintf("  — %s; it still refuses, so ask the operator: %s", s.holderPhrase(now), missingRemedy(s.session))
		}
		if s.holder == holderGone {
			return fmt.Sprintf("  — STALE: claim unrenewed %s, %s; it still refuses, so ask the operator: %s",
				age(now, s.renewed), s.holderPhrase(now), byeRemedy(s.session))
		}
		if s.holder == holderEnded {
			return fmt.Sprintf("  — %s; it still refuses until freed: %s", s.holderPhrase(now), endedRemedy(s.cmd))
		}
		return fmt.Sprintf("  — STALE: claim unrenewed %s, %s; it still refuses, so ask the operator",
			age(now, s.renewed), s.holderPhrase(now))
	case staleUnrenewed:
		ask := "buddy msg <the holder> (its name cannot be pasted back as printed)"
		if msgTarget != "" && fence.Line(msgTarget, 128) == msgTarget {
			ask = "buddy msg " + shellQuote(msgTarget)
		}
		return fmt.Sprintf("  — claim unrenewed %s; %s; it still refuses, so ask the holder: %s",
			age(now, s.renewed), s.holderPhrase(now), ask)
	}
	return ""
}

// rowNote is the tail of a claim row in `who`/`status` and `whose`. "still
// refuses" rides both arms: `whose` is the first place a session looks to
// decide whether it may write, and a bare STALE reads as permission (D-022).
//
// The holder itself is not told to ask the holder (#195): the claim is its
// own, and what stays true for it is that peers are still refused. The quiet
// arms keep one wording for every reader: they report what peers see of the
// holder (its process GONE, not seen, ended), which its holder needs too.
func (s staleness) rowNote(now time.Time) string {
	switch s.kind {
	case staleQuiet:
		if s.holder == holderMissing {
			return fmt.Sprintf("  (%s; still refuses — ask the operator: %s)", s.holderPhrase(now), missingRemedy(s.session))
		}
		if s.holder == holderGone {
			return fmt.Sprintf("  STALE (claim unrenewed %s, %s; still refuses — ask the operator: %s)", age(now, s.renewed), s.holderPhrase(now), byeRemedy(s.session))
		}
		if s.holder == holderEnded {
			return fmt.Sprintf("  %s (still refuses until freed: %s)", s.holderPhrase(now), endedRemedy(s.cmd))
		}
		return fmt.Sprintf("  STALE (claim unrenewed %s, %s; still refuses — ask the operator)", age(now, s.renewed), s.holderPhrase(now))
	case staleUnrenewed:
		if s.mine {
			return fmt.Sprintf("  unrenewed %s (yours: still refuses peers until you release it)", age(now, s.renewed))
		}
		return fmt.Sprintf("  unrenewed %s, %s (still refuses — ask the holder)", age(now, s.renewed), s.holderPhrase(now))
	}
	return ""
}

// helloMark is the hello digest's bracket. Only a quiet holder earns one: the
// digest is budgeted (D-036) and read by every session at start, and an
// unrenewed claim of a live holder needs no action from any of them.
func (s staleness) helloMark(now time.Time) string {
	if s.kind != staleQuiet {
		return ""
	}
	if s.holder == holderEnded {
		return " [" + s.holderPhrase(now) + "]"
	}
	return " [STALE: " + s.holderPhrase(now) + "]"
}

// conflictNotes judges a conflict set for printConflicts. A Conflict carries
// the holding claim's slug, and an open slug is one holder, so the claim row
// (with its owner) is found by slug. One that cannot be found, or whose holder
// is not the one the refusal named — released between the refusal and this
// read and re-taken by another session, or a ledger that would not answer —
// falls back to the renewal alone and today's wording, which is the
// conservative direction: it sends the reader to the operator, never to a
// holder that may not exist.
//
// The holder is matched by session id where the conflict carries one (the
// dry run) and by label always: the refusal path rebuilds its set from
// store.ErrRefused, which carries the label and not the id, so without the
// label a slug released and re-taken by a live session between the two reads
// would judge the new holder's claim under the old holder's name (Codex code
// pass). Residual: the same label worn twice (hello warns about it).
func conflictNotes(env Env, st *store.Store, conflicts []store.Conflict, now time.Time) []string {
	bySlug := map[string]store.ClaimInfo{}
	if st != nil {
		if open, err := st.Claims(false); err == nil {
			for _, c := range open {
				bySlug[c.Slug] = c
			}
		}
	}
	h := readHolders(env, st)
	out := make([]string, len(conflicts))
	for i, cf := range conflicts {
		c, ok := bySlug[cf.Slug]
		// A holder with no session row has no label to match, and the refusal
		// names it by its session id (labelOf's fallback), so that is its name
		// here; matching the empty label instead dropped it to the renewal-only
		// wording, which never says the row is missing (issue #126).
		name := c.Owner.Label
		if c.Owner.Missing {
			name = c.Owner.SessionID
		}
		if !ok || name != cf.Claimant || (cf.Session != "" && c.Owner.SessionID != cf.Session) {
			out[i] = renewalOnlyNote(now, cf.Renewed)
			continue
		}
		c.Renewed = cf.Renewed // the refusal's own reading of the renewal
		out[i] = h.judge(now, c).refusalNote(now, msgTargetFor(st, cf.Slug, c.Owner.SessionID))
	}
	return out
}

// renewalOnlyNote is the wording when the holder cannot be re-read.
func renewalOnlyNote(now, renewed time.Time) string {
	if renewed.IsZero() || now.Sub(renewed) <= store.StaleAfter {
		return ""
	}
	return fmt.Sprintf("  — STALE: claim unrenewed %s, its holder could not be re-read; it still refuses, so ask the operator", age(now, renewed))
}

// msgTargetFor is the name the refusal tells the reader to message: the slug,
// when the slug resolves to the holder, else the holder's session id. A slug
// does not always reach its holder: `all` and a full session id come before
// it, and within a tier a label or short form does (D-013), so a claim slugged
// `all` printed `buddy msg all` (a broadcast), and one slugged like another
// live session's label addressed that session (Codex code pass). Since D-139
// the order is no longer one list: a live holder's slug wins over an ended
// session's label, and an ended holder's slug loses to a live label. The
// resolution check below, not any order, is what keeps the answer right. The
// id is the second choice because it is long, and exact; and only under the
// paste rule (D-201), else "" and the caller's placeholder: an older binary's
// row under the id `all` printed `buddy msg 'all'`, a broadcast, when its
// slug did not resolve (Codex code pass). The slug arm refuses the broadcast
// resolution too, reachesOnly's test: a slug `all` resolves to every session
// with ID `all`, which equalled such a holder's id (Codex re-verify).
func msgTargetFor(st *store.Store, slug, holder string) string {
	if st != nil {
		if t, err := st.ResolveTarget(slug); err == nil && t.Via != "all" && t.ID == holder {
			return slug
		}
	}
	return pasteIDOr(holder, "")
}

// gateHolder is the commit gate's description of a claim's holder, the way
// the reader has to act on it. An open claim whose owner has ENDED needs a
// plain `buddy sweep` (it orphans ended sessions' claims; the --force this
// once named is for the silent, issue #75), not a conversation, and calling that owner "live"
// sends the reader to talk to nobody; OwnerOf applies no liveness filter of
// its own, so this is the only place the gate makes the distinction. It was
// commitgate.go's claimState, which tested the CLAIM's renewal and printed the
// holder's last-seen age beside it, so a holder seen a minute ago read "live
// but SILENT for 1m" (D-090).
func (h holders) gateHolder(now time.Time, c store.ClaimInfo) string {
	switch h.state(now, c.Owner) {
	case holderMissing:
		return "session row MISSING from the ledger — nobody will answer; ask the operator: " + missingRemedy(c.Owner.SessionID)
	case holderEnded:
		return "session ENDED — nobody will answer; " + endedRemedy(buddyCmd(h.env))
	case holderGone:
		return "live but its harness process is GONE, last seen " + age(now, c.Owner.LastSeen) + " — ask the operator: " + byeRemedy(c.Owner.SessionID)
	case holderSilent:
		return "live but SILENT for " + age(now, c.Owner.LastSeen) + " — it may be gone"
	default:
		return "live, last seen " + age(now, c.Owner.LastSeen)
	}
}
