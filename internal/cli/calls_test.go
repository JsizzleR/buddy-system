package cli

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// #216: the rows claim and release write without anyone asking, `buddy
// decide`, and `buddy calls`, through the real dispatch table. In every
// fixture alpha (sess-a) holds orc-<repo>, bravo (sess-b) is a lane, and
// charlie (sess-c) a successor.

func callsFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.initAndHello(t)
	if _, errw, code := f.run(t, f.repo, hookJSON("sess-c", f.repo, "", ""), "hello", "--label", "charlie"); code != 0 {
		t.Fatalf("hello c: %s", errw)
	}
	f.env[EnvHandoffAt], f.env[EnvHandoffMax] = "300k", "500k"
	f.must(t, "sess-a", "claim", f.orcSlug(), "--desc", "coordinator", "--scope", ".buddy/slot/"+f.orcSlug())
	return f
}

// must runs a verb as session id and fails the test on a non-zero exit.
func (f *fixture) must(t *testing.T, session string, args ...string) string {
	t.Helper()
	out, errw, code := f.run(t, f.repo, "", append(args, "--session", session)...)
	if code != 0 {
		t.Fatalf("%v as %s: exit %d: %s%s", args, session, code, out, errw)
	}
	if strings.Contains(errw, "coordination record not written") {
		t.Fatalf("%v: the record failed: %s", args, errw)
	}
	return out
}

func (f *fixture) callRows(t *testing.T) []store.CallRow {
	t.Helper()
	st, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rows, err := st.CallRows()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (f *fixture) claimID(t *testing.T, slug string) string {
	t.Helper()
	st, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c, ok, err := st.CallOpenClaim(slug)
	if err != nil || !ok {
		t.Fatalf("no open claim %s: %v", slug, err)
	}
	return c.ClaimID
}

func kinds(rows []store.CallRow) string {
	var k []string
	for _, r := range rows {
		s := r.Kind
		if r.State != "" {
			s += ":" + r.State
		}
		k = append(k, s)
	}
	return strings.Join(k, ",")
}

// A lane's hand-on to the coordinator, then the coordinator's to the
// successor: two rows on ONE claim id, the lane's with its prompt and size,
// each recipient's role as it is after the move.
func TestReleaseToRecordsHandOns(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.must(t, "sess-b", "claim", "fix-x", "--desc", "model=m class=code tier=lite x", "--scope", "internal/x")
	id := f.claimID(t, "fix-x")
	f.observeB(t, 300_000)
	if rows := f.callRows(t); len(rows) != 0 {
		t.Fatalf("control: an item claim writes no row, got %s", kinds(rows))
	}
	f.must(t, "sess-b", "release", "fix-x", "--to", "alpha")
	f.must(t, "sess-a", "release", "fix-x", "--to", "charlie")
	rows := f.callRows(t)
	if kinds(rows) != "hand-on,hand-on" {
		t.Fatalf("want two hand-ons, got %s", kinds(rows))
	}
	l, c := rows[0], rows[1]
	if l.By.Session != "sess-b" || l.By.Coord != 0 || l.By.Prompt != 300_000 || l.Size != 300_000 ||
		l.SubjectClaim != id || l.Other.Session != "sess-a" || l.Other.Coord != 1 || l.Subject != "fix-x" || !l.Auto {
		t.Fatalf("the lane's hand-on: %+v", l)
	}
	if c.By.Session != "sess-a" || c.By.Coord != 1 || c.SubjectClaim != id || c.Other.Session != "sess-c" || c.Other.Coord != 0 {
		t.Fatalf("the coordinator's hand-on: %+v", c)
	}
}

// What is NOT a hand-on writes none, each beside the control above: a refused
// release, a park, a partial --scope release, a slot claim handed on.
func TestReleaseWritesNoHandOnWhereNoneHappened(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.must(t, "sess-b", "claim", "fix-x", "--desc", "x", "--scope", "internal/x", "--scope", "internal/y")
	if _, _, code := f.run(t, f.repo, "", "release", "fix-x", "--to", "nobody-here", "--session", "sess-b"); code == 0 {
		t.Fatal("control: a release to nobody is refused")
	}
	f.must(t, "sess-b", "release", "fix-x", "--scope", "internal/y")
	f.must(t, "sess-b", "claim", "slot-x", "--desc", "x", "--scope", ".buddy/slot/thing")
	f.must(t, "sess-b", "release", "slot-x", "--to", "alpha")
	if rows := f.callRows(t); len(rows) != 0 {
		t.Fatalf("a refused, partial or slot release must write nothing, got %s", kinds(rows))
	}
	// A park is a READY, with its run, never a hand-on.
	f.must(t, "sess-a", "claim", "herm", "--desc", "FORMING join", "--scope", ".buddy/slot/herm", "--scope", ".buddy/slot/main")
	run := f.claimID(t, "herm")
	f.must(t, "sess-b", "release", "fix-x", "--to", "alpha", "--in-run", "herm")
	rows := f.callRows(t)
	if kinds(rows) != "run-state:forming,ready" || rows[1].RunClaim != run || rows[1].By.Session != "sess-b" {
		t.Fatalf("want the run's forming and a ready in it, got %s %+v", kinds(rows), rows)
	}
}

// A coordinator who hands orc-<project> and an item in one call is recorded
// as the coordinator it was, and its recipient as the one it is now (the
// design pass, finding 8).
func TestHandingTheCoordinatorClaimOnKeepsTheRoles(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.must(t, "sess-a", "claim", "fix-z", "--desc", "x", "--scope", "internal/z")
	f.must(t, "sess-a", "release", f.orcSlug(), "fix-z", "--to", "bravo")
	rows := f.callRows(t)
	if kinds(rows) != "hand-on" || rows[0].By.Coord != 1 || rows[0].Other.Session != "sess-b" || rows[0].Other.Coord != 1 {
		t.Fatalf("want one hand-on by a coordinator to a coordinator, got %s %+v", kinds(rows), rows)
	}
}

func TestReleaseOutcomeRecordsReds(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	for _, tc := range []struct{ note, want string }{{"reds=1 abc123", "1"}, {"no reds word", "-1"}} {
		f.must(t, "sess-b", "claim", "fix-y", "--desc", "x", "--scope", "internal/y")
		f.must(t, "sess-b", "release", "fix-y", "--outcome", "pass", "--note", tc.note)
		rows := f.callRows(t)
		r := rows[len(rows)-1]
		if r.Kind != store.CallOutcome || r.State != "pass" || strconv.FormatInt(r.Reds, 10) != tc.want {
			t.Fatalf("%q: want an outcome pass with reds %s, got %+v", tc.note, tc.want, r)
		}
	}
	// A plain release reports no outcome and writes nothing.
	n := len(f.callRows(t))
	f.must(t, "sess-b", "claim", "fix-w", "--desc", "x", "--scope", "internal/w")
	f.must(t, "sess-b", "release", "fix-w")
	if len(f.callRows(t)) != n {
		t.Fatal("a plain release must write nothing")
	}
}

// A run claim's states: each new word once, a RUNNING with a changed
// description again (a new declaration), never an identical refresh; a claim
// that is no run never.
func TestRunClaimStates(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	runScopes := []string{"--scope", ".buddy/slot/herm", "--scope", ".buddy/slot/main"}
	claimRun := func(desc string) {
		f.must(t, "sess-a", append([]string{"claim", "herm", "--desc", desc}, runScopes...)...)
	}
	claimRun("FORMING join: buddy wait --on herm")
	claimRun("FORMING join: buddy wait --on herm")
	claimRun("PINNED on abc")
	claimRun("RUNNING tier on abc")
	claimRun("RUNNING tier on abc")
	claimRun("RUNNING tier on def")
	f.must(t, "sess-a", "release", "herm", "--outcome", "pass", "--note", "reds=0 def")
	if got := kinds(f.callRows(t)); got != "run-state:forming,run-state:pinned,run-state:running,run-state:running,run-state:pass" {
		t.Fatalf("run states: %s", got)
	}
	// Not runs: a lone slot claim, an item, a lower-case word.
	n := len(f.callRows(t))
	f.must(t, "sess-a", "claim", "gh", "--desc", "RUNNING x", "--scope", ".buddy/slot/gh")
	f.must(t, "sess-b", "claim", "fix-r", "--desc", "RUNNING x", "--scope", "internal/r")
	f.must(t, "sess-a", "claim", "herm2", "--desc", "running x", "--scope", ".buddy/slot/herm2", "--scope", ".buddy/slot/main")
	if rows := f.callRows(t); len(rows) != n {
		t.Fatalf("no run, no row: got %s", kinds(rows[n:]))
	}
	// A run closed with no outcome.
	f.must(t, "sess-a", "claim", "herm3", "--desc", "RUNNING x", "--scope", ".buddy/slot")
	f.must(t, "sess-a", "release", "herm3")
	rows := f.callRows(t)
	if got := kinds(rows[n:]); got != "run-state:running,run-state:closed" {
		t.Fatalf("a covering scope is a run, and a plain close is closed: %s", got)
	}
}

// THE RECORD NEVER COSTS THE VERB (invariant 10): with the table gone, the
// verb's stdout and exit are byte-identical to the control's, and stderr
// gains exactly one line.
func TestRecordFailureNeverChangesTheVerb(t *testing.T) {
	boundedParallel(t)
	var outs [2]string
	var codes [2]int
	for i, drop := range []bool{false, true} {
		f := callsFixture(t)
		f.must(t, "sess-b", "claim", "fix-x", "--desc", "x", "--scope", "internal/x")
		if drop {
			db, err := sql.Open("sqlite", "file:"+filepath.Join(f.repo, ".git", "buddy.db"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`DROP TABLE coord_calls`); err != nil {
				t.Fatal(err)
			}
			db.Close()
		}
		out, errw, code := f.run(t, f.repo, "", "release", "fix-x", "--to", "alpha", "--session", "sess-b")
		outs[i], codes[i] = out, code
		failed := strings.Count(errw, "buddy: coordination record not written")
		if (drop && failed != 1) || (!drop && failed != 0) {
			t.Fatalf("drop=%v: want %v record failures on stderr, got %q", drop, drop, errw)
		}
		if !drop && len(f.callRows(t)) != 1 {
			t.Fatal("control: the row lands")
		}
	}
	if codes[0] != 0 || codes[1] != 0 || outs[0] != outs[1] {
		t.Fatalf("the verb changed with the record failing:\ncontrol %d %q\ndropped %d %q", codes[0], outs[0], codes[1], outs[1])
	}
}

func TestDecideRefusalsWriteNothing(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	// Each refusal's own reason, not only a non-zero exit: a check that fired
	// for the wrong reason (two swapped, one shadowing the next) passes an
	// exit-code test (the Fable cross-check). "no kind" prints the usage
	// alone, as claim and release do with no positional.
	for _, tc := range []struct {
		name   string
		args   []string
		reason string
	}{
		{"an unknown kind", []string{"decide", "vibes", "--for", "x", "--why", "w"}, `refused: "vibes" is not a kind decide records`},
		{"a kind verbs write", []string{"decide", "hand-on", "--for", "x", "--why", "w"}, `refused: "hand-on" is not a kind decide records`},
		{"no --why", []string{"decide", "hold-run", "--for", "x"}, "refused: --why needs one line, 1 to 512 bytes, got 0"},
		{"an empty --for", []string{"decide", "hold-run", "--for", " ", "--why", "w"}, "refused: --for needs the item, run or session"},
		{"--why with a newline", []string{"decide", "hold-run", "--for", "x", "--why", "a\nb"}, "refused: --why needs one line, 1 to 512 bytes, got 3"},
		{"--why past its cap", []string{"decide", "hold-run", "--for", "x", "--why", strings.Repeat("w", 513)}, "refused: --why needs one line, 1 to 512 bytes, got 513"},
		{"--for past its cap", []string{"decide", "hold-run", "--for", strings.Repeat("f", 129), "--why", "w"}, "refused: --for needs the item, run or session, 1 to 128 bytes"},
		{"a bad --left", []string{"decide", "handoff", "--for", "x", "--why", "w", "--left", "lots"}, `refused: --left needs a size in tokens, as 40k, got "lots"`},
		{"a stray positional", []string{"decide", "hold-run", "extra", "--for", "x", "--why", "w"}, `refused: decide takes no further arguments, got "extra"`},
		{"an unknown flag", []string{"decide", "hold-run", "--for", "x", "--why", "w", "--force"}, "refused: flag provided but not defined: -force"},
		{"no kind", []string{"decide"}, "usage: buddy decide <kind>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errw, code := f.run(t, f.repo, "", append(tc.args, "--session", "sess-a")...)
			if code == 0 {
				t.Fatal("want a refusal")
			}
			if !strings.Contains(errw, tc.reason) {
				t.Fatalf("refused, but not for %q: %s", tc.reason, errw)
			}
			if rows := f.callRows(t); len(rows) != 0 {
				t.Fatalf("a refused decide wrote %s", kinds(rows))
			}
		})
	}
	// The control, and --for resolved three ways.
	f.must(t, "sess-a", "claim", "herm", "--desc", "FORMING", "--scope", ".buddy/slot/herm", "--scope", ".buddy/slot/main")
	out := f.must(t, "sess-a", "decide", "hold-run", "--for", "herm", "--why", "four riders due", "--left", "40k")
	if !strings.Contains(out, "the run herm") {
		t.Fatalf("decide on a run: %q", out)
	}
	f.must(t, "sess-a", "decide", "open-lane", "--for", "bravo", "--why", "new item")
	f.must(t, "sess-a", "decide", "model-pick", "--for", "no-such-thing", "--why", "x")
	rows := f.callRows(t)
	if kinds(rows) != "run-state:forming,hold-run,open-lane,model-pick" {
		t.Fatalf("rows: %s", kinds(rows))
	}
	h, o, m := rows[1], rows[2], rows[3]
	if h.SubjectClaim != f.claimID(t, "herm") || h.RidersReady != 0 || h.LeftEst != 40_000 || h.By.Coord != 1 || h.Auto || h.Note != "four riders due" {
		t.Fatalf("hold-run row: %+v", h)
	}
	if o.SubjectClaim != "" || o.Other.Session != "sess-b" || o.Other.Coord != 0 {
		t.Fatalf("open-lane resolved to bravo: %+v", o)
	}
	if m.SubjectClaim != "" || m.Other.Session != "" {
		t.Fatalf("an unresolved --for stays unresolved: %+v", m)
	}
}

// decide's own stdout line carries --for through the fence (the Fable
// cross-check: no test held it). A raw `\r\n` is refused before this, but an
// ESC and the Unicode line separators are not, and unfenced they would color
// the terminal and break the line. The control: a plain subject prints as typed.
func TestDecideEchoesItsSubjectFenced(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	out := f.must(t, "sess-a", "decide", "model-pick", "--for", "plain-x", "--why", "w")
	if out != "recorded model-pick for plain-x (not resolved: every verdict on it is UNKNOWN)\n" {
		t.Fatalf("control: a plain subject prints as typed: %q", out)
	}
	out = f.must(t, "sess-a", "decide", "model-pick", "--for", "x\x1b[31mred\u2028fake\u0085line", "--why", "w")
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") || strings.ContainsAny(out, "\x1b\u2028\u0085") {
		t.Fatalf("the subject left its one fenced line: %q", out)
	}
	if !strings.Contains(out, "for x[31mred⏎fake⏎line (") {
		t.Fatalf("the subject, fenced: %q", out)
	}
}

// `buddy calls`: the header, a fenced subject, --why only on request, the
// verb's own refusals.
func TestCallsListsAndFences(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	// calls reads; it names no caller, so it takes no --session.
	calls := func(args ...string) string {
		t.Helper()
		out, errw, code := f.run(t, f.repo, "", append([]string{"calls"}, args...)...)
		if code != 0 {
			t.Fatalf("calls %v: exit %d: %s%s", args, code, out, errw)
		}
		return out
	}
	out := calls()
	if !strings.Contains(out, "CALLS  0 shown") || !strings.Contains(out, "none recorded") {
		t.Fatalf("empty record: %q", out)
	}
	f.must(t, "sess-a", "decide", "extra-review", "--for", "evil\x1b[2Jname", "--why", "a second pass \x1b[31mred")
	out = calls()
	if strings.Contains(out, "\x1b") || !strings.Contains(out, "extra-review") || strings.Contains(out, "why:") {
		t.Fatalf("calls must fence, and print no why unasked: %q", out)
	}
	out = calls("--why")
	if strings.Contains(out, "\x1b") || !strings.Contains(out, "why: a second pass") {
		t.Fatalf("calls --why: %q", out)
	}
	// Each refusal for its OWN reason: the control above runs the same verb.
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--last", "0"}, "--last is 1 to 500"},
		{[]string{"--last", "501"}, "--last is 1 to 500"},
		{[]string{"--kind", "bogus"}, "is not one calls lists"},
		{[]string{"stray"}, "takes no further arguments"},
	} {
		_, errw, code := f.run(t, f.repo, "", append([]string{"calls"}, tc.args...)...)
		if code == 0 || !strings.Contains(errw, tc.want) {
			t.Fatalf("calls %v: want a refusal naming %q, got exit %d: %q", tc.args, tc.want, code, errw)
		}
	}
	if out := calls("--kind", "hold-run"); !strings.Contains(out, "CALLS  0 shown") {
		t.Fatalf("--kind filters: %q", out)
	}
	if out := calls("--kind", "extra-review"); !strings.Contains(out, "CALLS  1 shown") {
		t.Fatalf("--kind keeps its own: %q", out)
	}
}

// The two count lines when orc-<project> is TAKEN, never on a refresh, and
// never with an empty record.
func TestTakingTheCoordinatorClaimPrintsTheCounts(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.must(t, "sess-a", "release", f.orcSlug())
	if out := f.must(t, "sess-a", "claim", f.orcSlug(), "--desc", "c", "--scope", ".buddy/slot/"+f.orcSlug()); strings.Contains(out, "calls:") {
		t.Fatalf("control: an empty record prints nothing: %q", out)
	}
	f.must(t, "sess-a", "decide", "land-now", "--for", "x", "--why", "w")
	if out := f.must(t, "sess-a", "claim", f.orcSlug(), "--desc", "c2", "--scope", ".buddy/slot/"+f.orcSlug()); strings.Contains(out, "calls:") {
		t.Fatalf("a refresh prints nothing: %q", out)
	}
	f.must(t, "sess-a", "release", f.orcSlug())
	out := f.must(t, "sess-a", "claim", f.orcSlug(), "--desc", "c", "--scope", ".buddy/slot/"+f.orcSlug())
	if strings.Count(out, "\ncalls: ") != 2 || len(out) > 2000 {
		t.Fatalf("taking it prints the two lines: %q", out)
	}
	// With BUDDY_HANDOFF_MAX undeclared no hand-on is judged against an
	// extension, so the line says so rather than "0 would have fit" (the Fable
	// cross-check). The declared take above is the control.
	if !strings.Contains(out, "0 would have fit an extension") {
		t.Fatalf("control: with the maximum declared the hand-on line counts fits: %q", out)
	}
	f.must(t, "sess-a", "release", f.orcSlug())
	f.env[EnvHandoffMax] = ""
	out = f.must(t, "sess-a", "claim", f.orcSlug(), "--desc", "c", "--scope", ".buddy/slot/"+f.orcSlug())
	if strings.Count(out, "\ncalls: ") != 2 || strings.Contains(out, "would have fit") ||
		!strings.Contains(out, "none judged against an extension, no BUDDY_HANDOFF_MAX declared here") {
		t.Fatalf("undeclared: still two lines, and the hand-on line says nothing was judged: %q", out)
	}
}

// The record's own reads print nothing: a caller inferred from the directory
// is told "assuming you are" ONCE, by the verb, and the row still lands (the
// control). Before quietEnv the wrapper's whoAmI said it a second time.
func TestRecordAddsNoInferredIdentityLine(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	if _, errw, code := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "", ""), "bye"); code != 0 {
		t.Fatal(errw)
	}
	for _, args := range [][]string{
		{"claim", "a-work", "--desc", "x", "--scope", "pkg/a"},
		{"release", "a-work", "--outcome", "pass", "--note", "reds=0 abc"},
	} {
		_, errw, code := f.run(t, f.repo, "", args...)
		if code != 0 || strings.Count(errw, "assuming you are") != 1 {
			t.Fatalf("%v: exit %d, want ONE inferred-identity line: %q", args, code, errw)
		}
	}
	if rows := f.callRows(t); kinds(rows) != "outcome:pass" || rows[0].By.Session != "sess-a" {
		t.Fatalf("control: the inferred caller's outcome lands: %s", kinds(rows))
	}
}

// A coordinator handing its run and a PARKED rider on (the fleet skill's
// one-call handoff) moves the rider's holder, not its readiness: no hand-on
// row, since the park already stands as its ready; the control is the same
// item handed on unparked.
func TestHandingAParkedRiderOnIsNoHandOn(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.must(t, "sess-a", "claim", "herm", "--desc", "FORMING", "--scope", ".buddy/slot/herm", "--scope", ".buddy/slot/main")
	f.must(t, "sess-b", "claim", "fix-p", "--desc", "x", "--scope", "internal/p")
	f.must(t, "sess-b", "release", "fix-p", "--to", "alpha", "--in-run", "herm")
	n := len(f.callRows(t))
	f.must(t, "sess-a", "release", "herm", f.orcSlug(), "fix-p", "--to", "charlie")
	if rows := f.callRows(t); len(rows) != n {
		t.Fatalf("a parked rider handed on wrote %s", kinds(rows[n:]))
	}
	f.must(t, "sess-a", "claim", "fix-q", "--desc", "x", "--scope", "internal/q")
	f.must(t, "sess-a", "release", "fix-q", "--to", "charlie")
	if rows := f.callRows(t); kinds(rows[n:]) != "hand-on" {
		t.Fatalf("control: an unparked item handed on is a hand-on, got %s", kinds(rows[n:]))
	}
}

// Parking moves, each beside its control: a rider withdrawn (--unpark, or a
// re-claim) is an unpark row, so its earlier ready no longer stands; a rider
// moved from a closed run straight into the next is a ready in the NEW run
// (the store never clears in_run when a run closes; the panel's wrapper lens).
func TestParkMovesAreRecorded(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	runScopes := func(slug string) []string {
		return []string{"--scope", ".buddy/slot/" + slug, "--scope", ".buddy/slot/main"}
	}
	f.must(t, "sess-a", append([]string{"claim", "herm", "--desc", "FORMING"}, runScopes("herm")...)...)
	r1 := f.claimID(t, "herm")
	f.must(t, "sess-b", "claim", "fix-x", "--desc", "x", "--scope", "internal/x")
	f.must(t, "sess-b", "release", "fix-x", "--to", "alpha", "--in-run", "herm")
	n := len(f.callRows(t))
	f.must(t, "sess-a", "release", "fix-x", "--unpark")
	rows := f.callRows(t)
	if kinds(rows[n:]) != "unpark" || rows[n].RunClaim != r1 {
		t.Fatalf("--unpark: want one unpark from herm, got %s %+v", kinds(rows[n:]), rows[n:])
	}
	// Parked again, then the run closes red and the rider moves to the next.
	f.must(t, "sess-a", "release", "fix-x", "--in-run", "herm")
	f.must(t, "sess-a", "release", "herm", "--outcome", "fail", "--note", "reds=1 abc")
	f.must(t, "sess-a", append([]string{"claim", "herm2", "--desc", "FORMING"}, runScopes("herm2")...)...)
	r2 := f.claimID(t, "herm2")
	n = len(f.callRows(t))
	f.must(t, "sess-a", "release", "fix-x", "--in-run", "herm2")
	rows = f.callRows(t)
	if kinds(rows[n:]) != "ready" || rows[n].RunClaim != r2 {
		t.Fatalf("a move from a closed run to the next: want a ready in herm2, got %s %+v", kinds(rows[n:]), rows[n:])
	}
	// A re-claim withdraws it too.
	n = len(f.callRows(t))
	f.must(t, "sess-a", "claim", "fix-x", "--desc", "fixing", "--scope", "internal/x")
	rows = f.callRows(t)
	if kinds(rows[n:]) != "unpark" || rows[n].RunClaim != r2 {
		t.Fatalf("a re-claim of a parked rider: want an unpark from herm2, got %s", kinds(rows[n:]))
	}
}

// A slug named twice is one claim and one row; one slug past the subject's cap
// costs its own subject, never the other rows of the set (the panel's wrapper
// lens: RecordCalls refuses a whole set over one bad subject).
func TestReleaseSetRowsPerClaim(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	long := "fix-" + strings.Repeat("y", 140)
	f.must(t, "sess-b", "claim", "fix-x", "--desc", "x", "--scope", "internal/x")
	f.must(t, "sess-b", "claim", long, "--desc", "x", "--scope", "internal/y")
	f.must(t, "sess-b", "release", "fix-x", "fix-x", long, "--to", "alpha")
	rows := f.callRows(t)
	if kinds(rows) != "hand-on,hand-on" || rows[0].Subject != "fix-x" {
		t.Fatalf("want one hand-on per claim, got %s %+v", kinds(rows), rows)
	}
	if len(rows[1].Subject) > store.CallSubjectMax || !strings.HasPrefix(rows[1].Subject, "fix-yyy") || rows[1].SubjectClaim == "" {
		t.Fatalf("the long slug's row keeps its claim id under a shortened subject: %+v", rows[1])
	}
}

// The Codex code pass's row findings, each beside its control.
//
// (2) A peer's verb landing between this release's commit and its record is
// not recorded as this caller's: A hands x to bravo, bravo releases it with an
// outcome, and only then does A's record read the claim.
func TestRecordIsOnlyTheCallersOwnAct(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.must(t, "sess-a", "claim", "fix-x", "--desc", "x", "--scope", "internal/x")
	argsA := []string{"fix-x", "--to", "bravo", "--session", "sess-a"}
	var errw strings.Builder
	envA := Env{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}, Stderr: &errw, Cwd: f.repo,
		Now: func() time.Time { return f.clock }, Getenv: func(k string) string { return f.env[k] }}
	pre := callsBefore(callsRelease, argsA, envA)
	if pre == nil {
		t.Fatal("control: the pre-read ran")
	}
	f.must(t, "sess-a", append([]string{"release"}, argsA[:len(argsA)-2]...)...)
	f.must(t, "sess-b", "release", "fix-x", "--outcome", "pass", "--note", "reds=0 abc")
	n := len(f.callRows(t))
	callsAfter(pre, envA) // A's record, late
	if rows := f.callRows(t); len(rows) != n || errw.Len() != 0 {
		t.Fatalf("a late record wrote another's act as A's: %s %q", kinds(rows[n:]), errw.String())
	}
	if got := kinds(f.callRows(t)); got != "hand-on,outcome:pass" {
		t.Fatalf("control: A's hand-on and bravo's outcome, each once: %s", got)
	}
}

// (3) A run narrowed by a partial release is still the run whose close the
// record owes.
func TestNarrowedRunStillCloses(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.must(t, "sess-a", "claim", "herm", "--desc", "RUNNING tier", "--scope", ".buddy/slot/main", "--scope", ".buddy/slot/herm")
	f.must(t, "sess-a", "release", "herm", "--scope", ".buddy/slot/main")
	f.must(t, "sess-a", "release", "herm", "--outcome", "pass", "--note", "reds=0 abc")
	if got := kinds(f.callRows(t)); got != "run-state:running,run-state:pass" {
		t.Fatalf("want the run's running and its pass, got %s", got)
	}
	// Control: a claim never recorded as a run, narrowed the same way, is none.
	f.must(t, "sess-a", "claim", "herm2", "--desc", "FORMING", "--scope", ".buddy/slot/main", "--scope", ".buddy/slot/x")
	n := len(f.callRows(t))
	f.must(t, "sess-a", "release", "herm2", "--outcome", "pass")
	if rows := f.callRows(t); len(rows) != n {
		t.Fatalf("a claim that was never a run wrote %s", kinds(rows[n:]))
	}
}

// (6) decide's --for is resolved exactly as typed.
func TestDecideForIsExact(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	f.must(t, "sess-a", "claim", "x", "--desc", "first", "--scope", "internal/a")
	f.must(t, "sess-a", "claim", "x ", "--desc", "second", "--scope", "internal/b")
	f.must(t, "sess-a", "decide", "extra-review", "--for", "x ", "--why", "review")
	f.must(t, "sess-a", "decide", "extra-review", "--for", "x", "--why", "control")
	rows := f.callRows(t)
	if len(rows) != 2 || rows[0].SubjectClaim != f.claimID(t, "x ") || rows[1].SubjectClaim != f.claimID(t, "x") {
		t.Fatalf("want each --for joined to its own claim: %+v", rows)
	}
}

// Each guard of releaseCallRows ALONE (the battery: dropping any one of
// "--outcome named", "still mine" for an outcome, or "still mine" for a run's
// close survived TestRecordIsOnlyTheCallersOwnAct, whose case trips two at
// once). A's call is pre-read, other acts land, then A's record is written
// late: it must add nothing. The control is each case's rows before it.
func TestRecordEachGuardAlone(t *testing.T) {
	boundedParallel(t)
	run := []string{"herm", "--desc", "RUNNING tier", "--scope", ".buddy/slot/main", "--scope", ".buddy/slot/herm"}
	item := []string{"fix-x", "--desc", "x", "--scope", "internal/x"}
	type act struct {
		session string
		args    []string
	}
	for _, tc := range []struct {
		name    string
		claim   []string
		pre     []string // A's release, as pre-read
		between []act
		want    string // every row, after A's late record
	}{
		{"an outcome A named, on a claim no longer A's (outcome needs mine)", item,
			[]string{"fix-x", "--outcome", "pass"},
			[]act{{"sess-a", []string{"release", "fix-x", "--to", "bravo"}}, {"sess-b", []string{"release", "fix-x", "--outcome", "fail", "--note", "reds=1 abc"}}},
			"hand-on,outcome:fail"},
		{"an outcome A did not name, on A's own claim (outcome needs the flag)", item,
			[]string{"fix-x"},
			[]act{{"sess-a", []string{"release", "fix-x", "--outcome", "pass", "--note", "reds=0 abc"}}},
			"outcome:pass"},
		{"a run closed by another after A handed it on (close needs mine)", run,
			[]string{"herm", "--outcome", "pass"},
			[]act{{"sess-a", []string{"release", "herm", "--to", "bravo"}}, {"sess-b", []string{"release", "herm", "--outcome", "fail", "--note", "reds=1 abc"}}},
			"run-state:fail"},
		{"a run orphaned by A's exit after A narrowed it (close needs released, D-301)", run,
			[]string{"herm", "--scope", ".buddy/slot/main"},
			[]act{{"sess-a", []string{"release", "herm", "--scope", ".buddy/slot/main"}}, {"", []string{"bye", "sess-a", "--force"}}, {"", []string{"sweep"}}},
			""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := callsFixture(t)
			f.must(t, "sess-a", append([]string{"claim"}, tc.claim...)...)
			var errw strings.Builder
			envA := Env{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}, Stderr: &errw, Cwd: f.repo,
				Now: func() time.Time { return f.clock }, Getenv: func(k string) string { return f.env[k] }}
			pre := callsBefore(callsRelease, append(append([]string{}, tc.pre...), "--session", "sess-a"), envA)
			if pre == nil || len(pre.claims) != 1 {
				t.Fatalf("control: the pre-read ran and saw A's claim: %+v", pre)
			}
			base := kinds(f.callRows(t))
			for _, a := range tc.between {
				if a.session == "" { // the operator's: no --session
					if _, errw, code := f.run(t, f.repo, "", a.args...); code != 0 {
						t.Fatalf("%v: %s", a.args, errw)
					}
					continue
				}
				f.must(t, a.session, a.args...)
			}
			n := len(f.callRows(t))
			callsAfter(pre, envA)
			if rows := f.callRows(t); len(rows) != n || errw.Len() != 0 {
				t.Fatalf("A's late record wrote %s %q", kinds(rows[n:]), errw.String())
			}
			got := strings.TrimPrefix(strings.TrimPrefix(kinds(f.callRows(t)), base), ",")
			if got != tc.want {
				t.Fatalf("control: the acts between recorded %q, want %q", got, tc.want)
			}
		})
	}
}

// An extend's subject is the grantee's label, peer text, fenced exactly ONCE
// where calls prints every subject (the r1217b tier's check-fence red moved it
// off the Ref's Sprintf; fencing it there too would turn fence.Field's own ␣
// into \u2423 on the second pass). Labels are validated at hello, so the
// hostile one is planted in the temp ledger; the control is the label as
// hello took it.
func TestCallsFencesAGrantLabelOnce(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	if _, errw, code := f.run(t, f.repo, "", "extend", "bravo", "--at", "400k", "--for", "one round", "--session", "sess-a"); code != 0 {
		t.Fatalf("extend: exit %d: %s", code, errw)
	}
	calls := func() string {
		t.Helper()
		out, errw, code := f.run(t, f.repo, "", "calls")
		if code != 0 {
			t.Fatalf("calls: exit %d: %s", code, errw)
		}
		return out
	}
	if out := calls(); !strings.Contains(out, "extend") || !strings.Contains(out, "bravo") {
		t.Fatalf("control: the grant listed under its label: %q", out)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(f.repo, ".git", "buddy.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sessions SET label=? WHERE session_id='sess-b'`, "b ob\x1b[2J"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	out := calls()
	if strings.Contains(out, "\x1b") || !strings.Contains(out, "b␣ob[2J") || strings.Contains(out, `\u2423`) {
		t.Fatalf("the grant's label must be fenced once: %q", out)
	}
}
