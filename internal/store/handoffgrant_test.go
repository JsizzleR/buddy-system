package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// D-270: the finish-up allowance. grantFixture is a coordinator holding
// orc-proj and a lane, both live.
func grantFixture(t *testing.T) (st *Store, orc, lane SessionInfo) {
	t.Helper()
	st, _ = openTest(t)
	orc = hello(t, st, "sess-orc", "orc-1", "/wt/a")
	lane = hello(t, st, "sess-lane", "lane-1", "/wt/b")
	if err := st.Claim(orc.SessionID, orc.Incarnation, "orc-proj", "d", []string{".buddy/slot/orc-proj"}); err != nil {
		t.Fatal(err)
	}
	return st, orc, lane
}

func target(t *testing.T, st *Store, word string) Target {
	t.Helper()
	tgt, err := st.ResolveTarget(word)
	if err != nil {
		t.Fatal(err)
	}
	return tgt
}

func grant400(st *Store, by SessionInfo, to Target, size int64) error {
	_, _, err := st.GrantHandoff(by.SessionID, by.Incarnation, "orc-proj", to, HandoffGrant{Size: size, Max: 500_000, Note: "one review round"})
	return err
}

// The grant as recorded and read back, the newest winning, and a coordinator's
// own (the operator's ruling: it may name itself).
func TestGrantHandoffRecordsAndReadsBack(t *testing.T) {
	st, orc, lane := grantFixture(t)
	if _, ok, err := st.HandoffGrantOf(lane.SessionID, lane.Incarnation); ok || err != nil {
		t.Fatalf("control: nothing granted yet, got %v %v", ok, err)
	}
	if err := st.RecordContext(lane.SessionID, lane.Incarnation, sample(time.Now(), 312_000)); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int64{450_000, 400_000} { // the newest, not the largest
		if err := grant400(st, orc, target(t, st, "lane-1"), size); err != nil {
			t.Fatal(err)
		}
	}
	g, ok, err := st.HandoffGrantOf(lane.SessionID, lane.Incarnation)
	if err != nil || !ok {
		t.Fatalf("want the grant: %v %v", ok, err)
	}
	if g.Size != 400_000 || g.Max != 500_000 || g.Prompt != 312_000 || g.Note != "one review round" || g.Granter != "orc-1" || g.Created.IsZero() {
		t.Fatalf("read back %+v", g)
	}
	if _, ok, _ := st.HandoffGrantOf(orc.SessionID, orc.Incarnation); ok {
		t.Fatal("the lane's grant is nobody else's")
	}
	if err := grant400(st, orc, target(t, st, "orc-1"), 400_000); err != nil {
		t.Fatalf("a coordinator may extend itself: %v", err)
	}
	all, err := st.HandoffGrants()
	if err != nil || len(all) != 2 || all[lane.SessionID].Size != 400_000 || all[orc.SessionID].Size != 400_000 {
		t.Fatalf("want both sessions' newest, got %v %v", all, err)
	}
	var rows int
	if err := st.db.QueryRow(`SELECT count(*) FROM handoff_grants`).Scan(&rows); err != nil || rows != 3 {
		t.Fatalf("append-only: want 3 rows, got %d %v", rows, err)
	}
}

// Every refusal writes nothing; the same call from the holder is the control.
func TestGrantHandoffRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(t *testing.T, st *Store, orc, lane SessionInfo) error
		want string
	}{
		{"a lane to itself", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			return grant400(st, lane, target(t, st, "lane-1"), 400_000)
		}, "do not hold the claim"},
		{"a lane to the coordinator", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			return grant400(st, lane, target(t, st, "orc-1"), 400_000)
		}, "do not hold the claim"},
		{"the claim released", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			tgt := target(t, st, "lane-1")
			if err := st.Release(orc.SessionID, orc.Incarnation, "orc-proj"); err != nil {
				t.Fatal(err)
			}
			return grant400(st, orc, tgt, 400_000)
		}, "do not hold the claim"},
		{"the claim handed on", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			tgt := target(t, st, "lane-1")
			if _, _, err := st.TransferClaim(orc.SessionID, orc.Incarnation, "orc-proj", tgt); err != nil {
				t.Fatal(err)
			}
			return grant400(st, orc, tgt, 400_000)
		}, "do not hold the claim"},
		{"another coordinator's claim", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			if err := st.Claim(lane.SessionID, lane.Incarnation, "orc-other", "d", []string{".buddy/slot/orc-other"}); err != nil {
				t.Fatal(err)
			}
			return grant400(st, lane, target(t, st, "lane-1"), 400_000)
		}, "do not hold the claim"},
		{"the caller's superseded incarnation", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			orc.Incarnation = "gone"
			return grant400(st, orc, target(t, st, "lane-1"), 400_000)
		}, "do not hold the claim"},
		{"the caller has ended, its claim not yet swept", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			tgt := target(t, st, "lane-1")
			if err := st.Bye(orc.SessionID, orc.Incarnation); err != nil {
				t.Fatal(err)
			}
			return grant400(st, orc, tgt, 400_000)
		}, "do not hold the claim"},
		{"the target has ended", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			if err := st.Bye(lane.SessionID, lane.Incarnation); err != nil {
				t.Fatal(err)
			}
			return grant400(st, orc, target(t, st, "sess-lane"), 400_000)
		}, "has ended"},
		{"the target revived after it was resolved", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			tgt := target(t, st, "lane-1")
			if err := st.Bye(lane.SessionID, lane.Incarnation); err != nil {
				t.Fatal(err)
			}
			if again := hello(t, st, "sess-lane", "lane-1", "/wt/b"); again.Incarnation == lane.Incarnation {
				t.Fatal("control: a new incarnation")
			}
			return grant400(st, orc, tgt, 400_000)
		}, "new incarnation"},
		{"the label moved after it was resolved", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			tgt := target(t, st, "lane-1")
			if err := st.Bye(lane.SessionID, lane.Incarnation); err != nil {
				t.Fatal(err)
			}
			hello(t, st, "sess-other", "lane-1", "/wt/c")
			return grant400(st, orc, tgt, 400_000)
		}, "names sess-other"},
		{"all", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			return grant400(st, orc, target(t, st, "all"), 400_000)
		}, "one session"},
		{"a target nobody resolved", func(t *testing.T, st *Store, orc, lane SessionInfo) error {
			return grant400(st, orc, Target{ID: lane.SessionID, Incarnation: lane.Incarnation, Live: true}, 400_000)
		}, "not resolved"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, orc, lane := grantFixture(t)
			err := tc.call(t, st, orc, lane)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal saying %q, got %v", tc.want, err)
			}
			var rows int
			if err := st.db.QueryRow(`SELECT count(*) FROM handoff_grants`).Scan(&rows); err != nil || rows != 0 {
				t.Fatalf("a refusal writes nothing: %d rows %v", rows, err)
			}
			// The control: the holder, on a fresh fixture, is not refused.
			st, orc, _ = grantFixture(t)
			if err := grant400(st, orc, target(t, st, "lane-1"), 400_000); err != nil {
				t.Fatalf("control: %v", err)
			}
		})
	}
	if !errors.As(error(ErrGrantRefused{Why: "x"}), new(ErrGrantRefused)) {
		t.Fatal("the refusal is typed")
	}
}

// A grant is its incarnation's: a revived session has none, and the history
// stays.
func TestGrantHandoffEndsWithTheIncarnation(t *testing.T) {
	st, orc, lane := grantFixture(t)
	if err := grant400(st, orc, target(t, st, "lane-1"), 400_000); err != nil {
		t.Fatal(err)
	}
	if err := st.Bye(lane.SessionID, lane.Incarnation); err != nil {
		t.Fatal(err)
	}
	again := hello(t, st, "sess-lane", "lane-1", "/wt/b")
	for _, inc := range []string{again.Incarnation, lane.Incarnation} {
		if g, ok, err := st.HandoffGrantOf("sess-lane", inc); ok || err != nil {
			t.Fatalf("incarnation %s: want no grant, got %+v %v", inc, g, err)
		}
	}
	if all, err := st.HandoffGrants(); err != nil || len(all) != 0 {
		t.Fatalf("the list too: %v %v", all, err)
	}
	if err := grant400(st, orc, target(t, st, "lane-1"), 350_000); err != nil {
		t.Fatal(err)
	}
	if g, ok, _ := st.HandoffGrantOf("sess-lane", again.Incarnation); !ok || g.Size != 350_000 {
		t.Fatalf("control: the new incarnation's own, got %+v %v", g, ok)
	}
	if g, ok, _ := st.HandoffGrantOf("sess-lane", lane.Incarnation); ok {
		t.Fatalf("which is not the ended one's: %+v", g)
	}
}

// The step register is re-armed by the grant, for the granted session alone:
// told past 500k, compacted over the size, then granted 400k, the line is owed
// at 400k again (Codex design pass).
func TestGrantHandoffRearmsTheNotice(t *testing.T) {
	st, orc, lane := grantFixture(t)
	now := time.Now()
	for _, si := range []SessionInfo{orc, lane} {
		if !busyTurn(t, st, si, now, 500_000) {
			t.Fatal("control: step 8 is told")
		}
		if busyTurn(t, st, si, now.Add(time.Second), 400_000) {
			t.Fatal("control: step 4 is under the step told")
		}
	}
	if err := grant400(st, orc, target(t, st, "lane-1"), 400_000); err != nil {
		t.Fatal(err)
	}
	if !busyTurn(t, st, lane, now.Add(2*time.Second), 400_000) {
		t.Fatal("a grant re-arms the line")
	}
	if busyTurn(t, st, orc, now.Add(2*time.Second), 400_000) {
		t.Fatal("and only the granted session's")
	}
}

// Schema 21's table reaches a ledger from 20, and takes a grant there.
func TestMigrationToSchema21(t *testing.T) {
	st, orc, lane := grantFixture(t)
	for _, q := range []string{`DROP TABLE handoff_grants`, `PRAGMA user_version = 20`} {
		if _, err := st.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := grant400(st, orc, target(t, st, "lane-1"), 400_000); err == nil {
		t.Fatal("control: the table must be gone before the migration")
	}
	if err := migrate(st.db); err != nil {
		t.Fatal(err)
	}
	var ver int
	if err := st.db.QueryRow(`PRAGMA user_version`).Scan(&ver); err != nil || ver != schemaVersion || schemaVersion < 21 {
		t.Fatalf("user_version %d, want %d (>=21): %v", ver, schemaVersion, err)
	}
	if err := grant400(st, orc, target(t, st, "lane-1"), 400_000); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := st.HandoffGrantOf(lane.SessionID, lane.Incarnation); !ok || err != nil {
		t.Fatalf("the migrated table does not hold a grant: %v %v", ok, err)
	}
}
