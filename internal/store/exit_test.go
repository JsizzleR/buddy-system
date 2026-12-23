package store

import (
	"testing"
	"time"
)

// ExitFrom, the end that frees (D-301). Every row but the first is a case the
// operator's word leaves alone ("anything less certain keeps today's
// behaviour"), so the first is each one's positive control: same fixture, same
// claim, same waits, and there they go.
//
// sess-b is an ended session whose own claim is still open in every row: an
// exit must not run its peers' housekeeping for them.
func TestExitFromFreesOnlyAConfirmedExit(t *testing.T) {
	me := ProcRef{PID: 100, Born: 1}
	for _, tc := range []struct {
		name  string
		regs  []ProcRef // sess-a's registered processes, in order
		alive map[int]int64
		end   func(st *Store, a SessionInfo, alive func(ProcRef) bool) (ByeResult, error)
		ended bool // the session ends
		freed bool // and its claims go with it
	}{
		{"its own process exits", []ProcRef{me}, map[int]int64{100: 1}, nil, true, true},
		{"its own process is gone already", []ProcRef{me}, nil, nil, true, true},
		{"beside a dead second process", []ProcRef{me, {200, 2}}, map[int]int64{100: 1}, nil, true, true},
		{"a second process is alive", []ProcRef{me, {200, 2}}, map[int]int64{100: 1, 200: 2}, nil, false, false},
		{"beside a second process whose pid is another by now", []ProcRef{me, {200, 2}}, map[int]int64{100: 1, 200: 3}, nil, true, false},
		{"unbound: nothing registered", nil, map[int]int64{100: 1}, nil, true, false},
		{"a stranger, the registered process dead", []ProcRef{{200, 2}}, map[int]int64{100: 1}, nil, true, false},
		{"the same pid, another birth", []ProcRef{{100, 2}}, map[int]int64{100: 1}, nil, true, false},
		{"no birth time registered", []ProcRef{{100, 0}}, map[int]int64{100: 1}, nil, true, false},
		{"the pid is another process by now", []ProcRef{me}, map[int]int64{100: 2}, nil, true, false},
		{"no birth time on the exit", []ProcRef{me}, map[int]int64{100: 1},
			func(st *Store, _ SessionInfo, alive func(ProcRef) bool) (ByeResult, error) {
				return st.ExitFrom("sess-a", ProcRef{PID: 100}, alive)
			}, true, false},
		{"no process at all", []ProcRef{me}, nil,
			func(st *Store, _ SessionInfo, alive func(ProcRef) bool) (ByeResult, error) {
				return st.ExitFrom("sess-a", ProcRef{}, alive)
			}, true, false},
		{"a plain bye of the same process", []ProcRef{me}, map[int]int64{100: 1},
			func(st *Store, _ SessionInfo, alive func(ProcRef) bool) (ByeResult, error) {
				return st.ByeFrom("sess-a", me, alive, false)
			}, true, false},
		{"a forced bye", []ProcRef{me}, map[int]int64{100: 1},
			func(st *Store, _ SessionInfo, alive func(ProcRef) bool) (ByeResult, error) {
				return st.ByeFrom("sess-a", me, alive, true)
			}, true, false},
		{"the incarnation-fenced Bye", []ProcRef{me}, map[int]int64{100: 1},
			func(st *Store, a SessionInfo, _ func(ProcRef) bool) (ByeResult, error) {
				return ByeResult{Ended: true}, st.Bye(a.SessionID, a.Incarnation)
			}, true, false},
		{"a logical session's end", nil, nil,
			func(st *Store, a SessionInfo, _ func(ProcRef) bool) (ByeResult, error) {
				return ByeResult{Ended: true}, st.EndLogical(a.SessionID, a.Incarnation)
			}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, _ := openTest(t)
			a := hello(t, st, "sess-a", "alpha", "/wt/a")
			b := hello(t, st, "sess-b", "bravo", "/wt/b")
			c := hello(t, st, "sess-c", "charlie", "/wt/c")
			for _, p := range tc.regs {
				if err := st.BeatFrom("sess-a", "", p); err != nil {
					t.Fatal(err)
				}
			}
			for _, cl := range []struct {
				si         SessionInfo
				slug, path string
			}{{a, "mine", "pkg"}, {b, "peers", "lib"}, {c, "live", "cmd"}} {
				if err := st.Claim(cl.si.SessionID, cl.si.Incarnation, cl.slug, "x", []string{cl.path}); err != nil {
					t.Fatal(err)
				}
			}
			for _, w := range []SessionInfo{a, b} {
				if _, _, err := st.DeclareWait(w.SessionID, w.Incarnation, []string{"live"}, time.Hour, ""); err != nil {
					t.Fatal(err)
				}
			}
			if err := st.Bye(b.SessionID, b.Incarnation); err != nil {
				t.Fatal(err)
			}
			end := tc.end
			if end == nil {
				end = func(st *Store, _ SessionInfo, alive func(ProcRef) bool) (ByeResult, error) {
					return st.ExitFrom("sess-a", me, alive)
				}
			}
			res, err := end(st, a, aliveSet(tc.alive))
			if err != nil {
				t.Fatal(err)
			}
			if res.Ended != tc.ended || res.Confirmed != tc.freed {
				t.Fatalf("ended %v confirmed %v, want %v %v", res.Ended, res.Confirmed, tc.ended, tc.freed)
			}
			if si, _, _ := st.Session("sess-a"); si.Live() == tc.ended {
				t.Fatalf("the row's own word: live %v", si.Live())
			}
			states := map[string]string{}
			all, err := st.Claims(true)
			if err != nil {
				t.Fatal(err)
			}
			for _, cl := range all {
				states[cl.Slug] = cl.State
			}
			want := "open"
			if tc.freed {
				want = "orphaned"
			}
			if states["mine"] != want {
				t.Fatalf("the session's claim is %s, want %s", states["mine"], want)
			}
			if _, held, _ := st.OwnerOf("pkg/f.go", "sess-c"); held == tc.freed {
				t.Fatalf("what the gate reads: held %v, freed %v", held, tc.freed)
			}
			if states["peers"] != "open" || states["live"] != "open" {
				t.Fatalf("another session's claim moved: %v", states)
			}
			if w, ok, _ := st.WaitOf("sess-a"); !ok || w.IsOpen() == tc.freed {
				t.Fatalf("the session's wait: found %v, open %v", ok, w.IsOpen())
			}
			if w, ok, _ := st.WaitOf("sess-b"); !ok || !w.IsOpen() {
				t.Fatal("another ended session's wait was closed by this exit")
			}
		})
	}
}

// The end and the freeing are one transaction: when the freeing fails the
// session is not ended either, so a hook that dies there leaves today's row for
// the next event, never an ended session that half gave up its claims.
func TestExitFromEndsAndFreesTogether(t *testing.T) {
	st, _ := openTest(t)
	me := ProcRef{PID: 100, Born: 1}
	a, err := st.HelloFrom("sess-a", "alpha", "/wt/a", me, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Claim(a.SessionID, a.Incarnation, "mine", "x", []string{"pkg"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`CREATE TRIGGER stop BEFORE UPDATE OF state ON claims BEGIN SELECT RAISE(ABORT, 'stop'); END`); err != nil {
		t.Fatal(err)
	}
	alive := aliveSet(map[int]int64{100: 1})
	if _, err := st.ExitFrom("sess-a", me, alive); err == nil {
		t.Fatal("premise: the freeing must fail here")
	}
	if si, _, _ := st.Session("sess-a"); !si.Live() {
		t.Fatal("the end was kept without the freeing")
	}
	if procs, _ := st.SessionProcs(); len(procs["sess-a"]) != 1 {
		t.Fatalf("the registration went without the end: %v", procs)
	}
	if _, err := st.db.Exec(`DROP TRIGGER stop`); err != nil {
		t.Fatal(err)
	}
	if res, err := st.ExitFrom("sess-a", me, alive); err != nil || !res.Confirmed {
		t.Fatalf("control: %+v %v", res, err)
	}
}

// Late and duplicate exits, and the resume that has not said hello yet.
func TestExitFromAgainstARevivedSession(t *testing.T) {
	st, _ := openTest(t)
	one, two := ProcRef{PID: 100, Born: 1}, ProcRef{PID: 200, Born: 2}
	live := map[int]int64{100: 1}
	a, err := st.HelloFrom("sess-a", "alpha", "/wt/a", one, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Claim(a.SessionID, a.Incarnation, "first", "x", []string{"pkg"}); err != nil {
		t.Fatal(err)
	}
	// Process 200 is up under the same id and has not said hello: nothing in
	// the ledger names it, and its hello would orphan "first" itself.
	live[200] = 2
	if res, err := st.ExitFrom("sess-a", one, aliveSet(live)); err != nil || !res.Confirmed {
		t.Fatalf("the first exit: %+v %v", res, err)
	}
	if open, _ := st.Claims(false); len(open) != 0 { // before the revival, which would orphan it too
		t.Fatalf("the exit itself must orphan it: %+v", open)
	}
	if res, err := st.ExitFrom("sess-a", one, aliveSet(live)); err != nil || res.Known || res.Confirmed {
		t.Fatalf("a duplicate exit finds nothing to end: %+v %v", res, err)
	}
	a2, err := st.HelloFrom("sess-a", "alpha", "/wt/a", two, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Claim(a2.SessionID, a2.Incarnation, "second", "x", []string{"pkg"}); err != nil {
		t.Fatal(err)
	}
	// The dead incarnation's exit, late, while 200 works.
	if res, err := st.ExitFrom("sess-a", one, aliveSet(live)); err != nil || res.Ended || res.Confirmed || !res.Stranger {
		t.Fatalf("a late exit must not touch the live incarnation: %+v %v", res, err)
	}
	if o, held, _ := st.OwnerOf("pkg/f.go", "sess-z"); !held || o.Slug != "second" {
		t.Fatalf("the live incarnation's claim must stand: %v %q", held, o.Slug)
	}
}

// A coordinator that exits holding a run, its slots and a parked rider: all
// three are its claims, so all three go, and a waiter reads ORPHANED, never an
// outcome.
func TestExitFromOrphansARunItsRidersAndSlots(t *testing.T) {
	st, _ := openTest(t)
	me := ProcRef{PID: 100, Born: 1}
	orc, err := st.HelloFrom("sess-o", "orc", "/wt/o", me, "")
	if err != nil {
		t.Fatal(err)
	}
	w := hello(t, st, "sess-w", "waiter", "/wt/w")
	for slug, scopes := range map[string][]string{
		"run1": {".buddy/slot/run1", ".buddy/slot/main"}, "item": {"pkg"},
	} {
		if err := st.Claim(orc.SessionID, orc.Incarnation, slug, "x", scopes); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.db.Exec(`UPDATE claims SET in_run=(SELECT claim_id FROM claims WHERE slug='run1') WHERE slug='item'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.DeclareWait(w.SessionID, w.Incarnation, []string{"run1"}, time.Hour, ""); err != nil {
		t.Fatal(err)
	}
	if res, err := st.ExitFrom("sess-o", me, aliveSet(map[int]int64{100: 1})); err != nil || !res.Confirmed {
		t.Fatalf("%+v %v", res, err)
	}
	if open, _ := st.Claims(false); len(open) != 0 {
		t.Fatalf("still open: %+v", open)
	}
	got, ok, err := st.WaitOf("sess-w")
	if err != nil || !ok || !got.IsOpen() || len(got.Targets) != 1 || got.Targets[0].State != "orphaned" || got.Targets[0].Outcome != "" {
		t.Fatalf("the waiter's own row stays, its target orphaned with no outcome: %+v %v", got, err)
	}
}
