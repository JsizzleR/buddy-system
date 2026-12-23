package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

// calls.go — the coordination record (#216): `buddy decide`, `buddy calls`,
// and the rows `claim` and `release` write without anyone asking.
//
// THE ASK (the operator, #216): "storing runs in the db to help an
// orchestrator optimize on a per project basis ... those last two calls i
// made were great, but this one call i made, was bad, and actually cost us."
// The table, and why it is append-only and joined by claim id, is
// internal/store/calls.go's header.
//
// RIDING A VERB WITHOUT EVER COSTING IT (invariant 10). claim and release are
// wrapped in the dispatch table by withCalls, which reads what it needs BEFORE
// the verb runs (the caller's role and its claims), lets the verb run exactly
// as before, and only if the verb returned nil reads the same claims by id and
// writes what changed, in its own transaction. A failure anywhere in the
// wrapper is one stderr line and nothing else: the verb's stdout, exit code
// and effect are what they would have been with no record at all. Not inside
// the verb's transaction: a failing insert there would roll the verb back,
// the refusal invariant 10 forbids, and the write lock every peer's gate
// waits on would hold the record's SQL too. Cost of the cut: a crash between
// the verb's commit and the record's loses one row.
//
// WHY A WRAPPER AND NOT A LINE IN EACH VERB. The rows are a DIFF of the
// caller's claims before and after: a transfer keeps a claim's id and moves
// its holder (a hand-on), a park sets in_run (a ready), a release with an
// outcome closes it. Reading the diff covers every success path release has
// (single, a set, --to, --in-run without --to: the design pass's finding 1)
// without a hook in each, and the role is read before the mutation, so a
// coordinator who hands its own orc-<project> on in the same call is still
// recorded as the coordinator it was (finding 8).

// usageDecide and usageCalls are the two verbs' usage lines.
const (
	usageDecide = "usage: buddy decide <kind> --for <item|run|session|model id> --why <one line> [--left <size>] [--session <id>]\n       kinds: handoff hold-run land-now open-lane fold-into-lane model-pick extra-review early-stack"
	usageCalls  = "usage: buddy calls [--last <n>] [--kind <kind>] [--why]"
)

// callsWhyMax bounds --why: one line of a report, the record's own cap.
const callsWhyMax = store.CallNoteMax

// The run states a run claim's description may lead with (the fleet skill's
// run claim), and the literal each is stored as: never the bytes read.
var runWords = map[string]string{"FORMING": "forming", "PINNED": "pinned", "RUNNING": "running"}

// callVerb names which verb withCalls is wrapping.
type callVerb int

const (
	callsClaim callVerb = iota
	callsRelease
)

// withCalls wraps claim or release (see the header). It never changes what
// fn does or returns.
func withCalls(v callVerb, fn func([]string, Env) error) func([]string, Env) error {
	return func(args []string, env Env) error {
		pre := callsBefore(v, args, env)
		err := fn(args, env)
		if err == nil && pre != nil {
			callsAfter(pre, env)
		}
		return err
	}
}

// callsPre is what withCalls read before the verb.
type callsPre struct {
	verb      callVerb
	session   string // the caller's explicit --session, as the verb reads it
	me        store.CallFacts
	coordSlug string
	size      int64
	slugs     []string
	claims    []store.CallClaim // the caller's open claims among slugs, before
	riders    map[string][2]int64
	flags     map[string]bool // which of release's acts the caller named
}

// callsBefore reads the caller's role and claims. nil means "record nothing":
// no ledger, a fleet ledger, an unknown caller, or anything failing. A panic
// here is recovered to nil, so the verb runs whatever happened.
func callsBefore(v callVerb, args []string, env Env) (pre *callsPre) {
	defer func() {
		if r := recover(); r != nil {
			callsWarn(env, fmt.Errorf("panic: %v", r))
			pre = nil
		}
	}()
	slugs := callSlugs(v, args)
	if len(slugs) == 0 {
		return nil
	}
	quiet := quietEnv(env)
	st, rc, err := mustFleetLedger(env.Cwd, quiet)
	if err != nil {
		return nil
	}
	defer st.Close()
	if rc.fleet != "" {
		return nil
	}
	project := mainCheckoutName(filepath.Dir(rc.ledger))
	if project == "" {
		return nil
	}
	explicit := callSessionArg(args)
	me, err := whoAmI(st, quiet, explicit)
	if err != nil {
		return nil
	}
	pre = &callsPre{verb: v, session: explicit, coordSlug: "orc-" + project, slugs: slugs,
		riders: map[string][2]int64{}, flags: callFlags(args)}
	pre.me = st.CallFactsOf(me.SessionID, me.Incarnation, pre.coordSlug)
	pre.size = callSizeInForce(st, me, env)
	if pre.claims, err = st.CallClaimsHeld(me.SessionID, me.Incarnation, slugs); err != nil {
		return nil
	}
	for i, c := range pre.claims {
		if !c.Item && !c.Run && st.CallWasRun(c.ClaimID) {
			pre.claims[i].Run, c.Run = true, true
		}
		if c.Run {
			r, w := st.RunRiders(c.ClaimID)
			pre.riders[c.ClaimID] = [2]int64{r, w}
		}
	}
	return pre
}

// callsAfter reads the same claims after the verb and writes the diff. Every
// failure is one stderr line.
func callsAfter(pre *callsPre, env Env) {
	defer func() {
		if r := recover(); r != nil {
			callsWarn(env, fmt.Errorf("panic: %v", r))
		}
	}()
	st, rc, err := mustFleetLedger(env.Cwd, quietEnv(env))
	if err != nil {
		callsWarn(env, err)
		return
	}
	defer st.Close()
	if rc.fleet != "" {
		return
	}
	var rows []store.CallRow
	switch pre.verb {
	case callsRelease:
		rows, err = releaseCallRows(st, pre)
	case callsClaim:
		rows, err = claimCallRows(st, pre, env)
	}
	if err != nil {
		callsWarn(env, err)
		return
	}
	if err := st.RecordCalls(rows); err != nil {
		callsWarn(env, err)
	}
	if pre.verb == callsClaim {
		modelNotice(st, pre, env) // last, so nothing it does costs a row (#220)
	}
}

// releaseCallRows is the diff a release made in the caller's claims.
//
// ONLY WHAT THIS CALL ASKED FOR. The after-read is a second transaction, so a
// peer's verb can land between the release's commit and it: A hands x to B,
// B releases x with an outcome, and A's diff would read B's outcome as its
// own (the Codex code pass). Each kind is therefore recorded only when the
// caller's own flags name that act (--to a hand-on, --in-run a ready,
// --unpark or --to an unpark, --outcome an outcome), and a close only when
// the claim was still the caller's when it closed. What remains is two
// concurrent acts of the same kind on one claim, recorded open.
func releaseCallRows(st *store.Store, pre *callsPre) ([]store.CallRow, error) {
	var rows []store.CallRow
	for _, before := range pre.claims {
		after, ok, err := st.CallClaimByID(before.ClaimID)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		mine := after.Session == pre.me.Session && after.Incarnation == pre.me.Incarnation
		switch {
		case before.Item:
			parked, nowParked := before.InRun != "", after.InRun != ""
			moved := !mine
			// A ready is a park in a run it was not in: first parked, or moved
			// straight from one run to another (parked.go allows it; the run
			// closing never clears in_run), whose pass is the new run's (the
			// panel's wrapper lens: a move from R1 to R2 wrote no row).
			if pre.flags["in-run"] && nowParked && after.InRun != before.InRun {
				r := callRow(store.CallReady, pre, before)
				r.RunClaim = after.InRun
				rows = append(rows, r)
			}
			if (pre.flags["unpark"] || pre.flags["to"]) && parked && !nowParked && after.State == "open" {
				// --unpark, or a rider handed to a fixer (transfer.go withdraws
				// it): its ready no longer stands, so a pass of that run is not
				// this item's (the panel's scoring lens).
				rows = append(rows, unparkRow(pre, before))
			}
			// A parked rider handed on with its run (the coordinator's one-call
			// handoff) stays parked: its holder moved, its readiness did not.
			if pre.flags["to"] && !nowParked && after.State == "open" && moved {
				r := callRow(store.CallHandOn, pre, before)
				// The recipient's role AFTER the move: a successor coordinator
				// handed orc-<project> in the same call is a coordinator now.
				o := st.CallFactsOf(after.Session, after.Incarnation, pre.coordSlug)
				r.Other = store.CallFacts{Session: after.Session, Incarnation: after.Incarnation, Coord: o.Coord}
				rows = append(rows, r)
			}
			if pre.flags["outcome"] && mine && after.State != "open" && after.Outcome != "" {
				r := callRow(store.CallOutcome, pre, before)
				r.State = after.Outcome
				r.Reds = redsOf(after.OutcomeNote)
				rows = append(rows, r)
			}
		case before.Run:
			if after.State != "released" || !mine {
				// Handed on, or a partial --scope release: the run goes on. Or
				// ORPHANED since by its holder's exit, which this release did
				// not do (D-301; Codex design pass).
				continue
			}
			r := callRow(store.CallRunState, pre, before)
			r.State = "closed"
			if after.Outcome != "" {
				r.State = after.Outcome
			}
			if n, ok := pre.riders[before.ClaimID]; ok {
				r.RidersReady, r.RidersWaiting = n[0], n[1]
			}
			rows = append(rows, r)
		}
	}
	return rows, nil
}

// claimCallRows records a run claim's new state word, and prints the
// coordinator's two count lines when the claim taken makes it one
// (store.CoordRoleOf).
func claimCallRows(st *store.Store, pre *callsPre, env Env) ([]store.CallRow, error) {
	slug := pre.slugs[0]
	held, err := st.CallClaimsHeld(pre.me.Session, pre.me.Incarnation, []string{slug})
	if err != nil || len(held) == 0 {
		return nil, err
	}
	after := held[0]
	var before *store.CallClaim
	if len(pre.claims) > 0 && pre.claims[0].ClaimID == after.ClaimID {
		before = &pre.claims[0]
	}
	if before == nil && store.CoordRoleOf(slug, pre.coordSlug) != store.CoordNone {
		callsSummary(st, env)
	}
	if before != nil && before.Item && before.InRun != "" && after.InRun == "" {
		// A re-claim withdraws a parked rider (store.Claim clears in_run).
		return []store.CallRow{unparkRow(pre, *before)}, nil
	}
	if !after.Run {
		return nil, nil
	}
	word := firstWord(after.Descr)
	state, ok := runWords[word]
	if !ok {
		return nil, nil
	}
	if before != nil {
		prev := firstWord(before.Descr)
		// A refresh with the same word is no new state, except a RUNNING whose
		// description changed: a new RUNNING declaration (the design pass's
		// finding 7: counted as declarations, never as tiers).
		if prev == word && !(word == "RUNNING" && before.Descr != after.Descr) {
			return nil, nil
		}
	}
	r := callRow(store.CallRunState, pre, after)
	r.State = state
	r.RidersReady, r.RidersWaiting = st.RunRiders(after.ClaimID)
	return []store.CallRow{r}, nil
}

// unparkRow says rider c left the run it was parked in.
func unparkRow(pre *callsPre, c store.CallClaim) store.CallRow {
	r := callRow(store.CallUnpark, pre, c)
	r.RunClaim = c.InRun
	return r
}

// callRow is an auto row about claim c, recorded by the caller.
func callRow(kind string, pre *callsPre, c store.CallClaim) store.CallRow {
	r := store.NewCallRow(kind, pre.me)
	r.Auto = true
	r.Size = pre.size
	r.Subject = callSubject(c.Slug)
	r.SubjectClaim = c.ClaimID
	return r
}

// callSubject is a slug as the record keeps it: itself when it fits the
// column's cap on one line, else fenced shorter, so one long or broken slug
// in a set does not lose every row of the call (RecordCalls refuses the whole
// set, the panel's wrapper lens). The subject is display only; the join is
// the claim id.
func callSubject(slug string) string {
	if len(slug) > 0 && len(slug) <= store.CallSubjectMax && !strings.ContainsAny(slug, "\r\n") {
		return slug
	}
	return fence.Line(slug, store.CallSubjectMax-32)
}

// quietEnv is env with stderr discarded, for the record's own reads: the
// verb has already said, or is about to say, whatever its ledger open and its
// caller resolution print (whoAmI's "assuming you are" line, inferred from
// the directory), and a second copy of it is a change in the verb's output.
func quietEnv(env Env) Env {
	env.Stderr = io.Discard
	return env
}

// callsWarn is the record's one line when it could not be written.
func callsWarn(env Env, err error) {
	if env.Stderr == nil {
		return
	}
	fmt.Fprintf(env.Stderr, "buddy: coordination record not written (%s)\n", fence.Line(err.Error(), 160))
}

// callSlugs is the slugs a claim or release names, read as each verb reads
// them: claim's first argument, release's every argument before the first flag.
func callSlugs(v callVerb, args []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			break
		}
		// A slug named twice is one claim, as release itself reads the set
		// (release_set.go): two rows for one move would count it twice.
		if seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
		if v == callsClaim {
			break
		}
	}
	return out
}

// callFlags is which of release's acts the call names, each as the flag
// package spells it (-x, --x, -x=v, --x=v), up to a bare `--`. A value that
// spells a flag is refused by the verb (D-028), which then records nothing.
func callFlags(args []string) map[string]bool {
	out := map[string]bool{}
	for _, a := range args {
		if a == "--" {
			break
		}
		name := strings.TrimLeft(a, "-")
		if name == a || len(a)-len(name) > 2 {
			continue
		}
		if i := strings.IndexByte(name, '='); i >= 0 {
			name = name[:i]
		}
		switch name {
		case "to", "in-run", "unpark", "outcome", "dry-run":
			out[name] = true
		}
	}
	return out
}

// callSessionArg is the --session value the verb's own parser will read, ""
// for none. A value that spells a flag, or a missing one, the verb refuses
// (D-028), and then nothing is recorded anyway.
func callSessionArg(args []string) string {
	got := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		for _, p := range []string{"--session", "-session"} {
			if a == p && i+1 < len(args) {
				got = args[i+1]
			} else if strings.HasPrefix(a, p+"=") {
				got = a[len(p)+1:]
			}
		}
	}
	return got
}

// callSizeInForce is the caller's handoff size as its own process reads it:
// a counted grant, else BUDDY_HANDOFF_AT; -1 when undeclared or unread.
func callSizeInForce(st *store.Store, si store.SessionInfo, env Env) int64 {
	at := declaredWindow(env.getenv(EnvHandoffAt))
	if at <= 0 {
		return -1
	}
	size, _, _, read := extension(st, si, env, at)
	if !read {
		return -1
	}
	return size
}

// firstWord is a description's first space-separated word.
func firstWord(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// redsOf reads a release note's first word `reds=<n>` in model-report's
// grammar (D-175): n 0..999, no leading zero, once (a second ` reds=` makes
// it bad). -1 when missing or bad.
func redsOf(note string) int64 {
	if !strings.HasPrefix(note, "reds=") {
		return -1
	}
	w := note[len("reds="):]
	rest := ""
	if i := strings.IndexAny(w, " \t"); i >= 0 {
		w, rest = w[:i], w[i:]
	}
	if strings.Contains(rest, " reds=") || len(w) == 0 || len(w) > 3 || (len(w) > 1 && w[0] == '0') {
		return -1
	}
	n, err := strconv.ParseInt(w, 10, 64)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

// ---- buddy decide ----

func cmdDecide(args []string, env Env) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		if len(args) > 0 && (args[0] == "--help" || args[0] == "-help" || args[0] == "-h") {
			fmt.Fprintln(env.Stdout, usageDecide)
			return nil
		}
		return errors.New(usageDecide)
	}
	kind := args[0]
	fs := flag.NewFlagSet("decide", flag.ContinueOnError)
	forArg := fs.String("for", "", "the item or run slug, the session, or (model-pick) the model id, the call is about")
	why := fs.String("why", "", "one line: why, recorded as data and never checked")
	left := fs.String("left", "", "the lane's own estimate of what is left, in tokens (40k)")
	var session string
	sessionFlag(fs, &session)
	if help, err := parseFlags(fs, args[1:], usageDecide, env); help || err != nil {
		return err
	}
	if err := noStray("decide", fs, usageDecide); err != nil {
		return err
	}
	if !store.IsDecideKind(kind) {
		return usageRefusal(fmt.Sprintf("%s is not a kind decide records (verbs record hand-on, ready, outcome and run-state themselves); nothing was recorded",
			strconv.Quote(fence.Line(kind, 64))), usageDecide)
	}
	// Exactly as typed: claims keep distinct slugs `x` and `x `, and a trimmed
	// subject joined the wrong claim id for good (the Codex code pass).
	subject := *forArg
	if strings.TrimSpace(subject) == "" || len(subject) > store.CallSubjectMax || strings.ContainsAny(subject, "\r\n") {
		return usageRefusal(fmt.Sprintf("--for needs the item, run or session, 1 to %d bytes on one line; nothing was recorded",
			store.CallSubjectMax), usageDecide)
	}
	note := strings.TrimSpace(*why)
	if note == "" || len(note) > callsWhyMax || strings.ContainsAny(note, "\r\n") {
		return usageRefusal(fmt.Sprintf("--why needs one line, 1 to %d bytes, got %d; nothing was recorded", callsWhyMax, len(note)), usageDecide)
	}
	leftEst := int64(-1)
	leftGiven := false
	fs.Visit(func(f *flag.Flag) { leftGiven = leftGiven || f.Name == "left" })
	if leftGiven {
		if leftEst = declaredWindow(*left); leftEst == 0 {
			return usageRefusal(fmt.Sprintf("--left needs a size in tokens, as 40k, got %s; nothing was recorded",
				strconv.Quote(fence.Line(*left, 64))), usageDecide)
		}
	}
	st, rc, err := mustFleetLedger(env.Cwd, env)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := fleetRefusal(rc, "decide", fleetNoCalls); err != nil {
		return err
	}
	project := mainCheckoutName(filepath.Dir(rc.ledger))
	if project == "" {
		return errors.New("refused: this repository's main checkout has no name, so no claim orc-<project> names its coordinator")
	}
	coordSlug := "orc-" + project
	me, err := whoAmI(st, env, session)
	if err != nil {
		return err
	}
	r := store.NewCallRow(kind, st.CallFactsOf(me.SessionID, me.Incarnation, coordSlug))
	r.Size = callSizeInForce(st, me, env)
	r.Subject, r.Note, r.LeftEst = subject, note, leftEst
	// --for is resolved ONCE, here: an open claim by its exact slug, else a
	// session. Unresolved, the row is kept and every verdict on it is UNKNOWN
	// (the design pass, finding 2): a name is never joined later.
	resolved, answers := "not resolved: every verdict on it is UNKNOWN", false
	if c, ok, err := st.CallOpenClaim(subject); err != nil {
		return fencedErr(err)
	} else if ok {
		r.SubjectClaim = c.ClaimID
		resolved = "the claim " + fence.Line(c.Slug, 128)
		if c.Run {
			r.RidersReady, r.RidersWaiting = st.RunRiders(c.ClaimID)
			resolved = "the run " + fence.Line(c.Slug, 128)
		}
	} else if tgt, err := st.ResolveTarget(subject); err == nil && tgt.ID != store.AllTarget && tgt.Incarnation != "" {
		o := st.CallFactsOf(tgt.ID, tgt.Incarnation, coordSlug)
		r.Other = store.CallFacts{Session: tgt.ID, Incarnation: tgt.Incarnation, Coord: o.Coord}
		resolved = "the session " + fence.Line(tgt.Label, 64)
	} else if kind == "model-pick" && modelSeen(st, subject) {
		// The answer to the newer-model line (modelnotice.go). Last, and only
		// for an id seen here: an item slug can have a model id's shape
		// (`fix-9`), and a mistyped id must read "not resolved".
		answers = r.By.Coord == 1
		resolved = "a model: the newer-model line is answered here until a newer one is seen"
		if !answers {
			resolved = "a model, but the newer-model line is answered only by the session holding " + fence.Line(coordSlug, 128) + " or " + fence.Line(coordSlug+"-<n>", 128)
		}
	}
	if answers {
		// An answer counts only after a "told" row of its id (modelnotice.go):
		// this session knows of the model now, whether or not the line came.
		if _, err := st.TellModel(r.By, subject); err != nil {
			return fencedErr(err)
		}
	}
	if err := st.RecordCalls([]store.CallRow{r}); err != nil {
		return fencedErr(err)
	}
	fmt.Fprintf(env.Stdout, "recorded %s for %s (%s)\n", kind, fence.Line(subject, 128), resolved)
	return nil
}

// fleetNoCalls is decide's and calls' refusal in a fleet ledger: the record
// is a project's, and a fleet ledger is no project's (D-191).
const fleetNoCalls = "the coordination record is kept in a repository's ledger, one per project"

// ---- buddy calls ----

func cmdCalls(args []string, env Env) error {
	fs := flag.NewFlagSet("calls", flag.ContinueOnError)
	last := fs.Int("last", 20, "how many scored calls, newest first (1 to 500)")
	kind := fs.String("kind", "", "only this kind: extend, hand-on, run, or a decide kind")
	why := fs.Bool("why", false, "print each decide row's --why under it")
	if help, err := parseFlags(fs, args, usageCalls, env); help || err != nil {
		return err
	}
	if err := noStray("calls", fs, usageCalls); err != nil {
		return err
	}
	if *last < 1 || *last > 500 {
		return usageRefusal(fmt.Sprintf("--last is 1 to 500, got %d", *last), usageCalls)
	}
	if *kind != "" && !store.IsDecideKind(*kind) && *kind != "extend" && *kind != store.CallHandOn && *kind != "run" {
		return usageRefusal(fmt.Sprintf("--kind %s is not one calls lists", strconv.Quote(fence.Line(*kind, 64))), usageCalls)
	}
	st, rc, err := mustFleetLedger(env.Cwd, env)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := fleetRefusal(rc, "calls", fleetNoCalls); err != nil {
		return err
	}
	scored, err := loadScored(st, env)
	if err != nil {
		return fencedErr(err)
	}
	if *kind != "" {
		var keep []scoredCall
		for _, s := range scored {
			if s.Kind == *kind {
				keep = append(keep, s)
			}
		}
		scored = keep
	}
	if len(scored) > *last {
		scored = scored[:*last]
	}
	now := nowOf(env)
	fmt.Fprintf(env.Stdout, "CALLS  %d shown, newest first; %s\n", len(scored), verdictCounts(scored))
	if len(scored) == 0 {
		fmt.Fprintln(env.Stdout, "none recorded in this project's ledger yet")
		return nil
	}
	for _, s := range scored {
		by := "-"
		if s.By != "" {
			by = fence.Field(s.By, 64)
		}
		fmt.Fprintf(env.Stdout, "%-6s %-4s %-14s %s  by %s  %s  -> %s  %s\n", s.Ref, age(now, s.Created), s.Kind,
			fence.Field(s.Subject, 64), by, s.Inputs, s.Verdict, s.Reason)
		for _, l := range s.Links {
			fmt.Fprintf(env.Stdout, "         %s\n", l)
		}
		if *why && s.Note != "" {
			fmt.Fprintf(env.Stdout, "         why: %s\n", fence.Line(s.Note, callsWhyMax))
		}
	}
	return nil
}

// loadScored reads the record and scores it under this process's maximum.
func loadScored(st *store.Store, env Env) ([]scoredCall, error) {
	rows, err := st.CallRows()
	if err != nil {
		return nil, err
	}
	grants, err := st.GrantRows()
	if err != nil {
		return nil, err
	}
	live, err := st.CallLive()
	if err != nil {
		return nil, err
	}
	return scoreCalls(rows, grants, live, declaredWindow(env.getenv(EnvHandoffMax))), nil
}

// callsSummary is a coordinator's two lines when it takes its claim
// (#216 proposal 4; no SessionStart line, since a session's role is unknown
// when it starts and every lane would pay for one coordinator's bytes,
// D-010). An error prints nothing: an observation.
func callsSummary(st *store.Store, env Env) {
	scored, err := loadScored(st, env)
	if err != nil || len(scored) == 0 {
		return
	}
	count := func(kinds []string, n int) (map[string]int, int) {
		out, seen := map[string]int{}, 0
		for _, s := range scored {
			for _, k := range kinds {
				if s.Kind == k && seen < n {
					out[s.Verdict]++
					seen++
				}
			}
		}
		return out, seen
	}
	h, hn := count([]string{store.CallHandOn}, 10)
	if declaredWindow(env.getenv(EnvHandoffMax)) <= 0 {
		// Undeclared, every judged hand-on is UNKNOWN, and "0 would have fit"
		// read as a finding (the Fable cross-check): say none was judged.
		fmt.Fprintf(env.Stdout, "calls: last %d lane hand-ons: none judged against an extension, no %s declared here; %d pending, %d unknown (buddy calls)\n",
			hn, EnvHandoffMax, h[verdictPending], h[verdictUnknown])
	} else {
		fmt.Fprintf(env.Stdout, "calls: last %d lane hand-ons: %d would have fit an extension, %d ran to size or had no room, %d pending, %d unknown (buddy calls)\n",
			hn, h[verdictCost], h[verdictPaid], h[verdictPending], h[verdictUnknown])
	}
	r, rn := count([]string{"hold-run", "land-now"}, 5)
	e, en := count([]string{"extend"}, 10)
	fmt.Fprintf(env.Stdout, "calls: last %d hold/land calls: %d paid, %d cost; last %d extends: %d paid, %d cost\n",
		rn, r[verdictPaid], r[verdictCost], en, e[verdictPaid], e[verdictCost])
}

// ---- scoring ----

// The verdicts. Each is a HYPOTHESIS from the counts its reason names, never a
// price: no token or dollar amount is computed (pricing needs transcripts,
// recorded open).
const (
	verdictPaid    = "PAID"
	verdictCost    = "COST"
	verdictPending = "PENDING"
	verdictUnknown = "UNKNOWN"
	verdictNone    = "-" // a run's evidence line: no call to score
)

// scoredCall is one line of `buddy calls`. Subject, By and Note are peer text,
// fenced at print; Inputs, Reason and Links are built here from integers and
// fenced labels only.
type scoredCall struct {
	Ref     string // "#<row id>" or "g<grant id>"
	order   int64  // the row's id (a grant's, under every row of its second): the tie order
	Created time.Time
	Kind    string
	Subject string
	By      string
	Inputs  string
	Verdict string
	Reason  string
	Links   []string
	Note    string
}

// scoreCalls applies the rules (the design, section 5) to the whole record and
// returns the scored calls, newest first. most is the READER's
// BUDDY_HANDOFF_MAX, 0 when undeclared. live maps a live session to its
// current incarnation.
func scoreCalls(rows []store.CallRow, grants []store.GrantRow, live map[string]string, most int64) []scoredCall {
	byClaim := map[string][]store.CallRow{}
	for _, r := range rows {
		if r.SubjectClaim != "" {
			byClaim[r.SubjectClaim] = append(byClaim[r.SubjectClaim], r)
		}
	}
	sc := scorer{rows: rows, byClaim: byClaim, live: live, most: most}
	var out []scoredCall
	out = append(out, sc.extends(grants)...)
	for _, r := range rows {
		switch {
		case r.Kind == store.CallHandOn && r.By.Coord != 1:
			out = append(out, sc.handOn(r))
		case r.Auto && r.Kind == "model-pick":
			// "The coordinator was told of a newer model" (#220): no call.
		case store.IsDecideKind(r.Kind):
			out = append(out, sc.decided(r))
		}
	}
	out = append(out, sc.runs()...)
	// Newest first; in one second, the later row first (ids are the record's
	// order; the Codex code pass: a same-second tie showed the older), then
	// grants by id.
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.After(out[j].Created)
		}
		return out[i].order > out[j].order
	})
	return out
}

type scorer struct {
	rows    []store.CallRow
	byClaim map[string][]store.CallRow
	live    map[string]string
	most    int64
}

func (sc scorer) isLive(session, inc string) bool {
	got, ok := sc.live[session]
	return ok && got == inc
}

// success says what became of item claim X from row id from on: "pass" (a
// pass outcome, or a ready that still stands in a run that closed pass),
// "fail" (a fail or aborted outcome), "pending" (a standing ready in a run not
// closed yet: parking is readiness, never success, the design pass's finding
// 5), or "" (nothing recorded, or a ready since withdrawn).
//
// AN OUTCOME IS THE LAST WORD, wherever it sits: it closes the claim, so a
// claim id has at most one, and a red rider dropped from a run that then
// passed is red, not carried by the run (the panel's scoring lens: the first
// draft returned pass at the ready and never saw the outcome after it). Of the
// readies, only the LAST stands; an unpark after it withdraws it.
func (sc scorer) success(claim string, from int64) string {
	var standing *store.CallRow
	for _, r := range sc.byClaim[claim] {
		if r.ID < from {
			continue
		}
		switch r.Kind {
		case store.CallOutcome:
			if r.State == "pass" {
				return "pass"
			}
			return "fail"
		case store.CallReady:
			r := r
			standing = &r
		case store.CallUnpark:
			standing = nil
		}
	}
	if standing == nil {
		return ""
	}
	switch sc.runEnd(standing.RunClaim, standing.ID) {
	case "pass":
		return "pass"
	case "":
		return "pending"
	}
	return ""
}

// runEnd is the state of run R's first close after row id from: pass, fail,
// aborted, closed (no outcome), or "" while it has not closed.
func (sc scorer) runEnd(run string, from int64) string {
	for _, r := range sc.byClaim[run] {
		if r.ID > from && r.Kind == store.CallRunState {
			switch r.State {
			case "pass", "fail", "aborted", "closed":
				return r.State
			}
		}
	}
	return ""
}

// extends scores the NEWEST grant of each incarnation; an older one of the
// same incarnation is listed as superseded (the design pass, finding 4).
func (sc scorer) extends(grants []store.GrantRow) []scoredCall {
	newest := map[string]int64{}
	for _, g := range grants {
		newest[g.Session+"\x00"+g.Incarnation] = g.ID
	}
	var out []scoredCall
	for _, g := range grants {
		s := scoredCall{Ref: fmt.Sprintf("g%d", g.ID), order: g.ID - 1<<40, Created: g.Created, Kind: "extend", By: "",
			Inputs: "grant " + tokens(g.Size) + " at " + seenTokens(g.Prompt, true)}
		// The label is peer text, fenced ONCE where every subject is printed
		// (fence.Field in cmdCalls's row); fencing it here as well would
		// escape that pass's own ␣ and ⏎ markers (Field and Line are not
		// idempotent). check-fence flagged it inside the Sprintf above, which
		// formats only the id (the r1217b tier's red).
		s.Subject = labelOr(g.Label, g.Session)
		if newest[g.Session+"\x00"+g.Incarnation] != g.ID {
			s.Verdict, s.Reason = verdictUnknown, "superseded by a later grant to the same incarnation"
			out = append(out, s)
			continue
		}
		if sc.most > 0 && g.Size > sc.most {
			// The size in force is capped by the READER's maximum, as
			// grantedSize caps it for the lane's own hooks: a lowered maximum
			// binds a grant already standing (the panel's scoring lens).
			g.Size = sc.most
			s.Inputs += " (in force " + tokens(g.Size) + ")"
		}
		s.Verdict, s.Reason = sc.extendVerdict(g)
		out = append(out, s)
	}
	return out
}

func (sc scorer) extendVerdict(g store.GrantRow) (string, string) {
	t0 := g.Created.Unix()
	tie := false
	var finish []store.CallRow
	for _, r := range sc.rows {
		if r.By.Session != g.Session || r.By.Incarnation != g.Incarnation {
			continue
		}
		// A coordinator's hand-on is routing another's item, not handing on
		// its own work (the panel's scoring lens): it neither costs nor
		// finishes the grant. Its role unread, which it was is unknown (the
		// Codex code pass: -1 was taken for a lane, and scored COST). In the
		// grant's own second too: a lane's hand-on there is a tie, so an
		// unread one may be one (a lane's self-review: it was skipped as no row).
		ownHandOn := r.Kind == store.CallHandOn && r.By.Coord == 0
		if r.Kind == store.CallHandOn && r.By.Coord < 0 && r.Created.Unix() >= t0 {
			return verdictUnknown, "the recorder's role at hand-on #" + strconv.FormatInt(r.ID, 10) + " was not read"
		}
		finishing := r.Kind == store.CallReady || r.Kind == store.CallOutcome
		if !ownHandOn && !finishing {
			continue
		}
		at := r.Created.Unix()
		if at == t0 {
			tie = true
			continue
		}
		if at < t0 {
			continue
		}
		if ownHandOn {
			return verdictCost, "extended, then handed on anyway (hand-on #" + strconv.FormatInt(r.ID, 10) + ")"
		}
		finish = append(finish, r)
	}
	if tie {
		return verdictUnknown, "a row in the grant's own second cannot be ordered against it"
	}
	if len(finish) == 0 {
		if sc.isLive(g.Session, g.Incarnation) {
			return verdictPending, "no ready or outcome recorded yet"
		}
		return verdictUnknown, "ended with no ready, outcome or hand-on recorded"
	}
	// Every finish is weighed: one that passed inside the grant pays it,
	// whatever an earlier one became (the panel: only the first was read).
	// Otherwise PENDING if one may still pass, else the first one's reason.
	// The size witness is the LAST finish: with no dip it bounds every earlier
	// one (the Codex code pass), so an early small peak never vouches for a
	// later, larger completion.
	last := finish[len(finish)-1]
	verdict, reason := "", ""
	for _, f := range finish {
		w := f
		w.By.Peak, w.By.Dips = last.By.Peak, last.By.Dips
		v, why := sc.finishVerdict(g, w)
		if v == verdictPaid {
			return v, why
		}
		if verdict == "" || (v == verdictPending && verdict != verdictPending) {
			verdict, reason = v, why
		}
	}
	return verdict, reason
}

// finishVerdict is one ready or outcome row f, by the granted incarnation,
// against grant g.
func (sc scorer) finishVerdict(g store.GrantRow, f store.CallRow) (string, string) {
	if why := sizeGap(f); why != "" {
		return verdictUnknown, why
	}
	if f.By.Peak > g.Size {
		return verdictUnknown, "peak " + tokens(f.By.Peak) + " is past the grant: not finished inside it"
	}
	switch sc.success(f.SubjectClaim, f.ID) {
	case "pass":
		return verdictPaid, "finished inside the grant: peak " + tokens(f.By.Peak) + " of " + tokens(g.Size) + ", no hand-on recorded"
	case "pending":
		return verdictPending, "ready at peak " + tokens(f.By.Peak) + "; its run has not closed"
	case "fail":
		return verdictUnknown, "the item went red"
	}
	return verdictUnknown, "no outcome recorded for the item"
}

// sizeGap is why a row's sizes cannot support a size verdict, "" when they can:
// unread, or the context dipped (a compaction or a rewind), so its peak no
// longer bounds what it held.
func sizeGap(r store.CallRow) string {
	switch {
	case r.By.Peak < 0 || r.By.Dips < 0:
		return "no peak observed for #" + strconv.FormatInt(r.ID, 10) + "'s recorder"
	case r.By.Dips > 0:
		return "its context dipped " + strconv.FormatInt(r.By.Dips, 10) + "x (a compaction or a rewind): its peak bounds nothing"
	}
	return ""
}

// handOn scores a LANE's hand-on against the simple alternative, an
// extension (the design, section 5).
func (sc scorer) handOn(h store.CallRow) scoredCall {
	s := scoredCall{Ref: "#" + strconv.FormatInt(h.ID, 10), order: h.ID, Created: h.Created, Kind: h.Kind, Subject: h.Subject,
		By: labelOr(h.ByLabel, h.By.Session), Inputs: "at " + seenTokens(h.By.Prompt, false) + " of " + seenTokens(h.Size, false)}
	verdict := func(v, why string) scoredCall { s.Verdict, s.Reason = v, why; return s }
	if h.By.Coord < 0 {
		return verdict(verdictUnknown, "the recorder's role was not read")
	}
	if h.By.Prompt < 0 {
		return verdict(verdictUnknown, "the lane's prompt was not observed")
	}
	// The successor: follow the claim's hand-ons while the recipient is a
	// coordinator; the first recipient that is not is the worker (session AND
	// incarnation, finding 9).
	cur := h
	for cur.Other.Coord == 1 {
		var next *store.CallRow
		for _, r := range sc.byClaim[h.SubjectClaim] {
			if r.ID > cur.ID && r.Kind == store.CallHandOn {
				r := r
				next = &r
				break
			}
		}
		if next == nil {
			if sc.isLive(cur.Other.Session, cur.Other.Incarnation) {
				return verdict(verdictPending, "with the coordinator; no successor yet")
			}
			return verdict(verdictUnknown, "no successor recorded")
		}
		s.Links = append(s.Links, "-> #"+strconv.FormatInt(next.ID, 10)+" handed on by "+fence.Field(labelOr(next.ByLabel, next.By.Session), 64))
		cur = *next
	}
	if cur.Other.Coord < 0 || cur.Other.Session == "" {
		return verdict(verdictUnknown, "a recipient's role was not read")
	}
	if sc.most <= 0 {
		return verdict(verdictUnknown, "no "+EnvHandoffMax+" declared here to judge an extension against")
	}
	room := sc.most - h.By.Prompt
	tS, tI := cur.Other.Session, cur.Other.Incarnation
	// T's finishing rows on X (a ready, an outcome) until T hands X on. The
	// size WITNESS is the last of them: with no dip a peak only grows, so it
	// bounds every earlier one, and a pass established through a later ready
	// is never judged on an earlier, smaller peak (the Codex code pass: a
	// withdrawn ready's 100k vouched for a completion that took 450k).
	//
	// T's hand-on decides even after a ready of T's, and T's LAST one does:
	// the COST judgement needs "T made no hand-on of X" (the Fable
	// cross-check: a break at the first ready let T's early 100k ready, its
	// run red, vouch for an item T then took to 300k and handed on; the Codex
	// re-verify: returning at T's FIRST hand-on judged a short one to U when
	// X came back and T later handed it on at its full size).
	var first, witness, lastHandOn *store.CallRow
	for _, r := range sc.byClaim[h.SubjectClaim] {
		if r.ID <= cur.ID || r.By.Session != tS || r.By.Incarnation != tI {
			continue
		}
		r := r
		if r.Kind == store.CallHandOn {
			lastHandOn = &r
		}
		if r.Kind == store.CallReady || r.Kind == store.CallOutcome {
			if first == nil {
				first = &r
			}
			witness = &r
		}
	}
	if r := lastHandOn; r != nil {
		if sizeGap(*r) == "" && r.Size > 0 && r.By.Peak >= r.Size {
			return verdict(verdictPaid, "the successor ran to its own size ("+tokens(r.By.Peak)+" of "+tokens(r.Size)+")")
		}
		return verdict(verdictUnknown, "the successor handed it on without reaching an observed size")
	}
	if first != nil {
		state := sc.success(h.SubjectClaim, first.ID)
		if room <= 0 {
			// No extension was possible, so the hand-on was the only call;
			// it is PAID once the item passed, like any other (the panel:
			// this returned PAID before success was read).
			switch state {
			case "pass":
				return verdict(verdictPaid, "no extension was possible: the lane was at or past the maximum "+tokens(sc.most))
			case "pending":
				return verdict(verdictPending, "successor ready; its run has not closed")
			}
			return verdict(verdictUnknown, "the item has no pass recorded")
		}
		if why := sizeGap(*witness); why != "" {
			return verdict(verdictUnknown, why)
		}
		if witness.By.Peak > room {
			return verdict(verdictUnknown, "successor peak "+tokens(witness.By.Peak)+" is above the room "+tokens(room)+": an extension may not have fit")
		}
		switch state {
		case "pass":
			return verdict(verdictCost, "would have fit an extension: successor peak "+tokens(witness.By.Peak)+" <= room "+tokens(room)+" ("+EnvHandoffMax+" "+tokens(sc.most)+")")
		case "pending":
			return verdict(verdictPending, "successor ready; its run has not closed")
		}
		return verdict(verdictUnknown, "the item has no pass recorded")
	}
	if sc.isLive(tS, tI) {
		return verdict(verdictPending, "the successor is still working")
	}
	return verdict(verdictUnknown, "the successor ended with nothing recorded on the item")
}

// decided scores a `buddy decide` row.
func (sc scorer) decided(d store.CallRow) scoredCall {
	s := scoredCall{Ref: "#" + strconv.FormatInt(d.ID, 10), order: d.ID, Created: d.Created, Kind: d.Kind, Subject: d.Subject,
		By: labelOr(d.ByLabel, d.By.Session), Note: d.Note}
	var in []string
	if d.LeftEst >= 0 {
		in = append(in, "left "+tokens(d.LeftEst))
	}
	if d.RidersReady >= 0 {
		in = append(in, fmt.Sprintf("riders %d ready %d waiting", d.RidersReady, d.RidersWaiting))
	}
	s.Inputs = strings.Join(in, " ")
	if s.Inputs == "" {
		s.Inputs = "-"
	}
	if d.SubjectClaim == "" {
		s.Verdict, s.Reason = verdictUnknown, "--for was not resolved to a claim when recorded"
		return s
	}
	switch d.Kind {
	case "hold-run", "land-now":
		s.Verdict, s.Reason = sc.runCall(d)
	default:
		s.Verdict = verdictUnknown
		switch sc.success(d.SubjectClaim, d.ID) {
		case "pass":
			s.Reason = "no rule for this kind yet; the item passed"
		case "fail":
			s.Reason = "no rule for this kind yet; the item went red"
		default:
			s.Reason = "no rule for this kind yet"
		}
	}
	return s
}

// runCall scores hold-run and land-now against the run's later states.
func (sc scorer) runCall(d store.CallRow) (string, string) {
	var firstRunning *store.CallRow
	running := 0
	end := ""
	isRun := false
	for _, r := range sc.byClaim[d.SubjectClaim] {
		if r.Kind != store.CallRunState {
			continue
		}
		isRun = true
		if r.ID <= d.ID {
			continue
		}
		switch r.State {
		case "running":
			running++
			if firstRunning == nil {
				r := r
				firstRunning = &r
			}
		case "pass", "fail", "aborted", "closed":
			if end == "" {
				end = r.State
			}
		}
	}
	if !isRun && d.RidersReady < 0 {
		return verdictUnknown, "not a run claim when recorded"
	}
	decl := fmt.Sprintf("RUNNING declared %dx", running)
	switch end {
	case "":
		return verdictPending, "the run has not closed; " + decl
	case "closed":
		return verdictUnknown, "the run closed with no outcome; " + decl
	case "fail", "aborted":
		return verdictCost, "the run closed " + end + "; " + decl
	}
	if d.Kind == "land-now" {
		return verdictPaid, "the run closed pass; " + decl
	}
	if d.RidersReady < 0 || firstRunning == nil || firstRunning.RidersReady < 0 {
		return verdictUnknown, "riders not observed at the call or at RUNNING; " + decl
	}
	if firstRunning.RidersReady > d.RidersReady {
		return verdictPaid, fmt.Sprintf("held for riders: %d ready at the call, %d at RUNNING, closed pass; %s", d.RidersReady, firstRunning.RidersReady, decl)
	}
	return verdictCost, fmt.Sprintf("held, and riders did not grow (%d at the call, %d at RUNNING); %s", d.RidersReady, firstRunning.RidersReady, decl)
}

// runs is one evidence line per closed run: no call, no verdict.
func (sc scorer) runs() []scoredCall {
	var out []scoredCall
	seen := map[string]bool{}
	for _, r := range sc.rows {
		if r.Kind != store.CallRunState || seen[r.SubjectClaim] {
			continue
		}
		seen[r.SubjectClaim] = true
		var formed, firstRun, lastRun, closed *store.CallRow
		running := 0
		for _, x := range sc.byClaim[r.SubjectClaim] {
			x := x
			if x.Kind != store.CallRunState {
				continue
			}
			switch x.State {
			case "forming", "pinned":
				if formed == nil {
					formed = &x
				}
			case "running":
				running++
				if firstRun == nil {
					firstRun = &x
				}
				lastRun = &x
			default:
				if closed == nil {
					closed = &x
				}
			}
		}
		if closed == nil {
			continue
		}
		s := scoredCall{Ref: "#" + strconv.FormatInt(closed.ID, 10), order: closed.ID, Created: closed.Created, Kind: "run", Subject: r.Subject,
			By: labelOr(closed.ByLabel, closed.By.Session), Verdict: verdictNone}
		parts := []string{fmt.Sprintf("RUNNING declared %dx", running)}
		if firstRun != nil && firstRun.RidersReady >= 0 {
			parts = append(parts, fmt.Sprintf("%d riders ready at first RUNNING", firstRun.RidersReady))
		}
		if formed != nil && firstRun != nil {
			parts = append(parts, "formed to running "+dur(firstRun.Created.Sub(formed.Created)))
		}
		if lastRun != nil {
			parts = append(parts, "last running to close "+dur(closed.Created.Sub(lastRun.Created)))
		}
		s.Inputs = "closed " + closed.State
		s.Reason = strings.Join(parts, ", ")
		out = append(out, s)
	}
	return out
}

// verdictCounts is the header's per-verdict count.
func verdictCounts(s []scoredCall) string {
	n := map[string]int{}
	for _, c := range s {
		n[c.Verdict]++
	}
	return fmt.Sprintf("%d paid, %d cost, %d pending, %d unknown", n[verdictPaid], n[verdictCost], n[verdictPending], n[verdictUnknown])
}

func labelOr(label, id string) string {
	if label != "" {
		return label
	}
	return id
}

// seenTokens renders an observed size, "?" for unobserved (-1; and 0 for a
// grant's prompt, which stores 0 for none).
func seenTokens(n int64, zeroIsNone bool) string {
	if n < 0 || (zeroIsNone && n == 0) {
		return "?"
	}
	return tokens(n)
}

func dur(d time.Duration) string {
	switch {
	case d < 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
