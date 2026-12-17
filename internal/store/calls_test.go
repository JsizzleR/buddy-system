package store

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// #216: the coordination record's store half. Each refusal sits beside an
// accepted write (the positive control), so "it refused" and "it never ran"
// cannot look alike.

// callsLedger is a ledger with the record's table and columns, as schema 22
// leaves it.
func callsLedger(t *testing.T) (*Store, *pinnedClock) {
	t.Helper()
	st, clk := openTest(t)
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(callsSchema); err != nil {
		t.Fatal(err)
	}
	if err := addCallColumns(tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return st, clk
}

func TestClassifyCallClaim(t *testing.T) {
	for _, tc := range []struct {
		name      string
		slug      string
		scopes    []string
		item, run bool
	}{
		{"an item", "fix-x", []string{"internal/cli/x.go"}, true, false},
		{"an item over two scopes", "fix-x", []string{"docs", "internal"}, true, false},
		{"a run, the two slot scopes", "herm", []string{".buddy/slot/herm", ".buddy/slot/main"}, false, true},
		{"a run through a covering scope (finding 11)", "herm", []string{".buddy/slot"}, false, true},
		{"a run in another case", "Herm", []string{".BUDDY/slot/herm", ".buddy/SLOT/main"}, false, true},
		{"a slot claim is neither", "gh", []string{".buddy/slot/gh-stack"}, false, false},
		{"main's slot alone is no run", "herm", []string{".buddy/slot/main"}, false, false},
		{"its own slot alone is no run", "herm", []string{".buddy/slot/herm"}, false, false},
		{"the coordinator's claim", "orc-buddy", []string{".buddy/slot/orc-buddy"}, false, false},
		{"an orc- slug on a path is no item", "orc-x", []string{"docs"}, false, false},
		{"the legacy coordinator slug", "Orchestrator", []string{"docs"}, false, false},
		{"a coordinator's claim covering the slots is no run", "orc-p", []string{".buddy/slot"}, false, false},
		{"nor in another case", "ORC-p", []string{".buddy/slot/orc-p", ".buddy/slot/main"}, false, false},
		{"a run with an item path too is a run, not an item", "herm", []string{".buddy/slot/herm", ".buddy/slot/main", "docs"}, false, true},
		{"a prefix of .buddy is not .buddy", "x", []string{".buddyx/y"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item, run := ClassifyCallClaim(tc.slug, tc.scopes)
			if item != tc.item || run != tc.run {
				t.Fatalf("ClassifyCallClaim(%q, %q) = item %v run %v, want %v %v", tc.slug, tc.scopes, item, run, tc.item, tc.run)
			}
		})
	}
}

func TestRecordCallsRoundTrip(t *testing.T) {
	st, clk := callsLedger(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	by := st.CallFactsOf(a.SessionID, a.Incarnation, "orc-p")
	r := NewCallRow("hold-run", by)
	r.Subject, r.Note, r.LeftEst = "herm", "four riders due inside one tier", 40_000
	if err := st.RecordCalls([]CallRow{r}); err != nil {
		t.Fatal(err)
	}
	clk.advance(time.Minute)
	h := NewCallRow(CallHandOn, by)
	h.Auto, h.Subject, h.SubjectClaim = true, "fix-x", "c-1"
	h.Other = CallFacts{Session: "sess-b", Incarnation: "inc-b", Coord: 0}
	if err := st.RecordCalls([]CallRow{h}); err != nil {
		t.Fatal(err)
	}
	got, err := st.CallRows()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID >= got[1].ID {
		t.Fatalf("want two rows in id order, got %+v", got)
	}
	d := got[0]
	if d.Kind != "hold-run" || d.Auto || d.Subject != "herm" || d.Note != "four riders due inside one tier" ||
		d.LeftEst != 40_000 || d.ByLabel != "alpha" || d.By.Coord != 0 {
		t.Fatalf("decide row read back wrong: %+v", d)
	}
	// Nothing observed reads -1, never 0 (finding 10).
	if d.By.Prompt != -1 || d.By.Peak != -1 || d.By.Dips != -1 || d.Size != -1 || d.Reds != -1 ||
		d.RidersReady != -1 || d.RidersWaiting != -1 || d.Other.Coord != -1 {
		t.Fatalf("unobserved columns must read -1: %+v", d)
	}
	o := got[1]
	if !o.Auto || o.Kind != CallHandOn || o.SubjectClaim != "c-1" || o.Other.Session != "sess-b" ||
		o.Other.Incarnation != "inc-b" || o.Other.Coord != 0 || !o.Created.After(d.Created) {
		t.Fatalf("hand-on row read back wrong: %+v", o)
	}
}

// Each refused row is refused WHOLE, with nothing written; the control is the
// same set without the bad row.
func TestRecordCallsRefusesBadRowsWhole(t *testing.T) {
	good := func(st *Store) CallRow {
		r := NewCallRow("land-now", unobservedFacts("sess-a", "inc"))
		r.Subject, r.Note = "herm", "ok"
		return r
	}
	for _, tc := range []struct {
		name string
		bad  func(r CallRow) CallRow
	}{
		{"unknown kind", func(r CallRow) CallRow { r.Kind = "vibes"; return r }},
		{"empty subject", func(r CallRow) CallRow { r.Subject = ""; return r }},
		{"subject with a newline", func(r CallRow) CallRow { r.Subject = "a\nb"; return r }},
		{"subject past its cap", func(r CallRow) CallRow { r.Subject = strings.Repeat("s", CallSubjectMax+1); return r }},
		{"note with a carriage return", func(r CallRow) CallRow { r.Note = "a\rb"; return r }},
		{"note past its cap", func(r CallRow) CallRow { r.Note = strings.Repeat("n", CallNoteMax+1); return r }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, _ := callsLedger(t)
			if err := st.RecordCalls([]CallRow{good(st), tc.bad(good(st))}); err == nil {
				t.Fatal("want the set refused")
			}
			if rows, _ := st.CallRows(); len(rows) != 0 {
				t.Fatalf("a refused set wrote %d rows", len(rows))
			}
			if err := st.RecordCalls([]CallRow{good(st), good(st)}); err != nil {
				t.Fatalf("control: %v", err)
			}
			if rows, _ := st.CallRows(); len(rows) != 2 {
				t.Fatalf("control: want 2 rows, got %d", len(rows))
			}
		})
	}
	// The table's own CHECK, under the Go check: a state no rule reads.
	st, _ := callsLedger(t)
	r := good(st)
	r.State = "green"
	if err := st.RecordCalls([]CallRow{r}); err == nil {
		t.Fatal("a state outside the CHECK must be refused by the table")
	}
}

func TestCallFactsOf(t *testing.T) {
	st, clk := callsLedger(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	b := hello(t, st, "sess-b", "bravo", "/wt/b")
	if err := st.Claim(a.SessionID, a.Incarnation, "orc-p", "coordinator", []string{".buddy/slot/orc-p"}); err != nil {
		t.Fatal(err)
	}
	if f := st.CallFactsOf(a.SessionID, a.Incarnation, "orc-p"); f.Coord != 1 || f.Prompt != -1 || f.Peak != -1 {
		t.Fatalf("alpha holds orc-p and has no observation: %+v", f)
	}
	if f := st.CallFactsOf(b.SessionID, b.Incarnation, "orc-p"); f.Coord != 0 {
		t.Fatalf("bravo holds nothing: %+v", f)
	}
	if f := st.CallFactsOf(b.SessionID, "not-its-incarnation", "orc-p"); f.Coord != 0 || f.Prompt != -1 {
		t.Fatalf("another incarnation is not bravo's: %+v", f)
	}
	if err := st.RecordContext(b.SessionID, b.Incarnation, ContextSample{Observed: clk.now(), TurnAt: clk.now(),
		Model: "claude-opus-5-5", Prompt: 120_000}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE session_context SET peak_prompt=150000, dips=0 WHERE session_id=?`, b.SessionID); err != nil {
		t.Fatal(err)
	}
	f := st.CallFactsOf(b.SessionID, b.Incarnation, "orc-p")
	if f.Prompt != 120_000 || f.Peak != 150_000 || f.Dips != 0 || f.Model != "claude-opus-5-5" {
		t.Fatalf("bravo's observation: %+v", f)
	}
	// A model in no shape model-report accepts is dropped, never stored.
	if _, err := st.db.Exec(`UPDATE session_context SET model='a b' WHERE session_id=?`, b.SessionID); err != nil {
		t.Fatal(err)
	}
	if f := st.CallFactsOf(b.SessionID, b.Incarnation, "orc-p"); f.Model != "" {
		t.Fatalf("a model with a space must read empty, got %q", f.Model)
	}
}

func TestCallClaimsReadTheClaimBeforeAndAfter(t *testing.T) {
	st, _ := callsLedger(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	b := hello(t, st, "sess-b", "bravo", "/wt/b")
	if err := st.Claim(b.SessionID, b.Incarnation, "fix-x", "model=m class=code tier=lite x", []string{"internal/x"}); err != nil {
		t.Fatal(err)
	}
	pre, err := st.CallClaimsHeld(b.SessionID, b.Incarnation, []string{"fix-x", "not-held"})
	if err != nil || len(pre) != 1 || !pre[0].Item || pre[0].Run || pre[0].State != "open" {
		t.Fatalf("bravo's held claim: %+v %v", pre, err)
	}
	if held, _ := st.CallClaimsHeld(a.SessionID, a.Incarnation, []string{"fix-x"}); len(held) != 0 {
		t.Fatal("alpha does not hold fix-x")
	}
	if _, _, err := st.TransferClaimsInRun(b.SessionID, b.Incarnation, []string{"fix-x"}, mustResolve(t, st, "alpha"), ""); err != nil {
		t.Fatal(err)
	}
	post, ok, err := st.CallClaimByID(pre[0].ClaimID)
	if err != nil || !ok || post.Session != a.SessionID || post.Incarnation != a.Incarnation || post.ClaimID != pre[0].ClaimID {
		t.Fatalf("a transfer keeps the claim id and moves its holder: %+v %v", post, err)
	}
	if c, ok, _ := st.CallOpenClaim("fix-x"); !ok || c.ClaimID != pre[0].ClaimID {
		t.Fatal("the open claim by its exact slug, whoever holds it")
	}
	if _, ok, _ := st.CallOpenClaim("FIX-X"); ok {
		t.Fatal("decide resolves the exact slug, as release names one")
	}
}

func TestRunRiders(t *testing.T) {
	st, clk := callsLedger(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	b := hello(t, st, "sess-b", "bravo", "/wt/b")
	c := hello(t, st, "sess-c", "charlie", "/wt/c")
	d := hello(t, st, "sess-d", "delta", "/wt/d")
	if err := st.Claim(a.SessionID, a.Incarnation, "herm", "FORMING", []string{".buddy/slot/herm", ".buddy/slot/main"}); err != nil {
		t.Fatal(err)
	}
	run, _, _ := st.CallOpenClaim("herm")
	if r, w := st.RunRiders(run.ClaimID); r != 0 || w != 0 {
		t.Fatalf("control: an empty run has 0 and 0, got %d %d", r, w)
	}
	if err := st.Claim(b.SessionID, b.Incarnation, "fix-x", "x", []string{"internal/x"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.TransferClaimsInRun(b.SessionID, b.Incarnation, []string{"fix-x"}, mustResolve(t, st, "alpha"), "herm"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.DeclareWaitReady(c.SessionID, c.Incarnation, []string{"herm"}, time.Hour, "", strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.DeclareWait(d.SessionID, d.Incarnation, []string{"herm"}, time.Hour, "done in 10"); err != nil {
		t.Fatal(err)
	}
	if r, w := st.RunRiders(run.ClaimID); r != 2 || w != 1 {
		t.Fatalf("one parked and one ready wait are 2 ready, one plain wait is 1 waiting; got %d %d", r, w)
	}
	// A wait whose session ended is no rider, though nothing has cleared it
	// yet (clearEndedWaits runs at the next hello, claim, sweep or check).
	if err := st.Bye(c.SessionID, ""); err != nil {
		t.Fatal(err)
	}
	if r, w := st.RunRiders(run.ClaimID); r != 1 || w != 1 {
		t.Fatalf("charlie ended: its ready wait is no rider; got %d %d, want 1 1", r, w)
	}
	// Past its deadline a wait is no rider either, uncleared; the park stays.
	clk.advance(2 * time.Hour)
	if r, w := st.RunRiders(run.ClaimID); r != 1 || w != 0 {
		t.Fatalf("delta's wait expired: got %d %d, want 1 0", r, w)
	}
	if r, w := st.RunRiders("no-such-claim"); r != 0 || w != 0 {
		t.Fatalf("an unknown run has no riders, got %d %d", r, w)
	}
}

// One rider counts once (the Fable cross-check): a lane that declared `wait
// --on <run> --ready` and THEN parked its item in the run read 1 at a
// hold-run and 2 at RUNNING, growth that never happened. The control is two
// distinct riders, one parked and one waiting ready, still counting 2.
func TestRunRidersCountsOneRiderOnce(t *testing.T) {
	st, _ := callsLedger(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	b := hello(t, st, "sess-b", "bravo", "/wt/b")
	c := hello(t, st, "sess-c", "charlie", "/wt/c")
	if err := st.Claim(a.SessionID, a.Incarnation, "herm", "FORMING", []string{".buddy/slot/herm", ".buddy/slot/main"}); err != nil {
		t.Fatal(err)
	}
	run, _, _ := st.CallOpenClaim("herm")
	for _, s := range []struct {
		si   SessionInfo
		name string
	}{{b, "bravo"}, {c, "charlie"}} {
		if err := st.Claim(s.si.SessionID, s.si.Incarnation, "fix-"+s.name, "x", []string{"internal/" + s.name}); err != nil {
			t.Fatal(err)
		}
	}
	// bravo: waits ready first, then parks its item. One rider throughout.
	if _, _, err := st.DeclareWaitReady(b.SessionID, b.Incarnation, []string{"herm"}, time.Hour, "", strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.RunRiders(run.ClaimID); r != 1 {
		t.Fatalf("bravo's ready wait is one rider, got %d", r)
	}
	if _, _, err := st.TransferClaimsInRun(b.SessionID, b.Incarnation, []string{"fix-bravo"}, mustResolve(t, st, "alpha"), "herm"); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.RunRiders(run.ClaimID); r != 1 {
		t.Fatalf("bravo waited ready and then parked: still one rider, got %d", r)
	}
	// Control: charlie, a second lane, parks; two riders are 2.
	if _, _, err := st.TransferClaimsInRun(c.SessionID, c.Incarnation, []string{"fix-charlie"}, mustResolve(t, st, "alpha"), "herm"); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.RunRiders(run.ClaimID); r != 2 {
		t.Fatalf("control: bravo and charlie are two riders, got %d", r)
	}
	// bravo's NEXT incarnation waits ready for a new item: a third rider (the
	// Codex re-verify: the producer match ignored the incarnation, so the
	// parked fix-bravo of the ended one suppressed it).
	if err := st.Bye(b.SessionID, ""); err != nil {
		t.Fatal(err)
	}
	b2 := hello(t, st, "sess-b", "bravo", "/wt/b")
	if b2.Incarnation == b.Incarnation {
		t.Fatal("control: hello after bye mints a new incarnation")
	}
	if _, _, err := st.DeclareWaitReady(b2.SessionID, b2.Incarnation, []string{"herm"}, time.Hour, "", strings.Repeat("b", 40)); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.RunRiders(run.ClaimID); r != 3 {
		t.Fatalf("bravo's next incarnation's ready wait is a rider of its own: got %d, want 3", r)
	}
}

func TestGrantRowsListsEveryGrant(t *testing.T) {
	st, clk := callsLedger(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	b := hello(t, st, "sess-b", "bravo", "/wt/b")
	if err := st.Claim(a.SessionID, a.Incarnation, "orc-p", "c", []string{".buddy/slot/orc-p"}); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int64{400_000, 450_000} {
		if _, _, err := st.GrantHandoff(a.SessionID, a.Incarnation, "orc-p", mustResolve(t, st, "bravo"),
			HandoffGrant{Size: size, Max: 500_000, Note: "one fold"}); err != nil {
			t.Fatal(err)
		}
		clk.advance(time.Minute)
	}
	g, err := st.GrantRows()
	if err != nil || len(g) != 2 || g[0].Size != 400_000 || g[1].Size != 450_000 || g[0].Label != "bravo" ||
		g[0].Session != b.SessionID || g[0].Incarnation != b.Incarnation || !g[1].Created.After(g[0].Created) {
		t.Fatalf("both grants, oldest first: %+v %v", g, err)
	}
	live, err := st.CallLive()
	if err != nil || live[b.SessionID] != b.Incarnation {
		t.Fatalf("bravo is live at its incarnation: %v %v", live, err)
	}
}

// The peak and the dips RecordContext keeps (schema 22): a rising sample
// raises the peak; a newer turn more than 5% under the last is a dip, one 4%
// under is not; an older turn changes neither; a new incarnation starts both.
func TestRecordContextKeepsPeakAndDips(t *testing.T) {
	st, clk := openTest(t)
	b := hello(t, st, "sess-b", "bravo", "/wt/b")
	turn := 0
	sample := func(inc string, prompt int64, ago time.Duration) {
		t.Helper()
		turn++
		at := clk.now().Add(time.Duration(turn)*time.Second - ago)
		if err := st.RecordContext(b.SessionID, inc, ContextSample{Observed: clk.now(), TurnAt: at, Model: "m", Prompt: prompt}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() (prompt, peak, dips int64) {
		t.Helper()
		if err := st.db.QueryRow(`SELECT prompt, peak_prompt, dips FROM session_context WHERE session_id=?`, b.SessionID).
			Scan(&prompt, &peak, &dips); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, step := range []struct {
		name                     string
		prompt                   int64
		ago                      time.Duration
		wantPrompt, wantPeak, wd int64
	}{
		{"first sample", 100_000, 0, 100_000, 100_000, 0},
		{"rising", 200_000, 0, 200_000, 200_000, 0},
		// The threshold is 5%: 4.5% under is no dip (a 4% threshold would
		// count it; the mutant that moved it survived the 4% and 6% rows).
		{"4.5% under: no dip", 191_000, 0, 191_000, 200_000, 0},
		{"back to the peak", 200_000, 0, 200_000, 200_000, 0},
		{"4% under: no dip", 192_000, 0, 192_000, 200_000, 0},
		{"6% under the last: a dip", 180_000, 0, 180_000, 200_000, 1},
		{"an older turn changes nothing", 10_000, time.Hour, 180_000, 200_000, 1},
		{"a compaction: a second dip", 40_000, 0, 40_000, 200_000, 2},
		{"growing again keeps the peak", 150_000, 0, 150_000, 200_000, 2},
	} {
		sample(b.Incarnation, step.prompt, step.ago)
		p, pk, d := read()
		if p != step.wantPrompt || pk != step.wantPeak || d != step.wd {
			t.Fatalf("%s: prompt %d peak %d dips %d, want %d %d %d", step.name, p, pk, d, step.wantPrompt, step.wantPeak, step.wd)
		}
	}
	// The SAME turn re-read lower is no dip (the Fable cross-check: dropping
	// the newer-turn clause survived every step above). Its prompt is taken,
	// as the WHERE allows an equal turn; the "6% under" step is the control
	// that the dip arm fires on a newer turn.
	turn--
	sample(b.Incarnation, 100_000, 0)
	if p, pk, d := read(); p != 100_000 || pk != 200_000 || d != 2 {
		t.Fatalf("the same turn re-read 33%% lower: prompt %d peak %d dips %d, want 100000 200000 2", p, pk, d)
	}
	// A row from before schema 22 keeps dips -1 for its incarnation.
	if _, err := st.db.Exec(`UPDATE session_context SET peak_prompt=-1, dips=-1 WHERE session_id=?`, b.SessionID); err != nil {
		t.Fatal(err)
	}
	sample(b.Incarnation, 160_000, 0)
	if _, pk, d := read(); pk != 160_000 || d != -1 {
		t.Fatalf("a pre-22 row: peak %d dips %d, want 160000 -1 (its history is unseen)", pk, d)
	}
	// A new incarnation starts both. Hello on a live session keeps its
	// incarnation; one after bye mints the next.
	if err := st.Bye(b.SessionID, ""); err != nil {
		t.Fatal(err)
	}
	b2 := hello(t, st, "sess-b", "bravo", "/wt/b")
	if b2.Incarnation == b.Incarnation {
		t.Fatal("re-hello must mint a new incarnation")
	}
	sample(b2.Incarnation, 30_000, 0)
	if _, pk, d := read(); pk != 30_000 || d != 0 {
		t.Fatalf("a new incarnation: peak %d dips %d, want 30000 0", pk, d)
	}
}

// Schema 21 to 22 on an existing ledger: the table appears, the two columns
// read -1 on a row already there, and the stamp is 22.
func TestMigrate21To22(t *testing.T) {
	st, clk := openTest(t)
	b := hello(t, st, "sess-b", "bravo", "/wt/b")
	if err := st.RecordContext(b.SessionID, b.Incarnation, ContextSample{Observed: clk.now(), TurnAt: clk.now(), Model: "m", Prompt: 5}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE coord_calls`, `ALTER TABLE session_context DROP COLUMN peak_prompt`,
		`ALTER TABLE session_context DROP COLUMN dips`, `PRAGMA user_version = 21`} {
		if _, err := st.db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := migrate(st.db); err != nil {
		t.Fatal(err)
	}
	var ver, peak, dips int64
	if err := st.db.QueryRow(`PRAGMA user_version`).Scan(&ver); err != nil || ver != 22 {
		t.Fatalf("stamp %d %v, want 22", ver, err)
	}
	if err := st.db.QueryRow(`SELECT peak_prompt, dips FROM session_context WHERE session_id=?`, b.SessionID).Scan(&peak, &dips); err != nil || peak != -1 || dips != -1 {
		t.Fatalf("an old row reads -1 -1, got %d %d %v", peak, dips, err)
	}
	if err := st.RecordCalls([]CallRow{func() CallRow { r := NewCallRow("land-now", unobservedFacts("s", "i")); r.Subject = "x"; return r }()}); err != nil {
		t.Fatalf("the table is there: %v", err)
	}
	// The migrated shape IS a fresh 22 ledger's (the Fable cross-check: a
	// migration that lost the index, or a column the ALTER arm adds in another
	// order, type or default than the CREATE, passed every row-level check
	// above). The fresh ledger must hold the index, so an empty comparison
	// cannot pass.
	fresh, _ := openTest(t)
	want, got := schemaShape(t, fresh), schemaShape(t, st)
	if !strings.Contains(strings.Join(want, "\n"), "index|coord_calls_claim|coord_calls|") {
		t.Fatalf("control: a fresh 22 ledger has coord_calls_claim:\n%s", strings.Join(want, "\n"))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("migrated 21->22:\n%s\nfresh 22:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// schemaShape is sqlite_master's rows and PRAGMA table_info's columns for the
// two tables schema 22 creates or changes, one string each, in a fixed order.
// session_context's own CREATE text is left out: a fresh ledger's carries
// peak_prompt and dips inline with their comments, a migrated one's has them
// appended by the ALTER arm, and sqlite_master keeps the text as written. Its
// columns (order, type, NOT NULL, default, key) are compared instead.
func schemaShape(t *testing.T, st *Store) []string {
	t.Helper()
	var out []string
	rows, err := st.db.Query(`SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_master
		WHERE tbl_name IN ('coord_calls', 'session_context') ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var typ, name, tbl, sqlText string
		if err := rows.Scan(&typ, &name, &tbl, &sqlText); err != nil {
			t.Fatal(err)
		}
		if typ == "table" && name == "session_context" {
			sqlText = "(its columns below)"
		}
		out = append(out, typ+"|"+name+"|"+tbl+"|"+sqlText)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"coord_calls", "session_context"} {
		cols, err := st.db.Query(`SELECT cid, name, type, "notnull", COALESCE(dflt_value, ''), pk FROM pragma_table_info(?)`, tbl)
		if err != nil {
			t.Fatal(err)
		}
		for cols.Next() {
			var cid, notnull, pk int
			var name, typ, dflt string
			if err := cols.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("col|%s|%d|%s|%s|%d|%s|%d", tbl, cid, name, typ, notnull, dflt, pk))
		}
		if err := cols.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return out
}
