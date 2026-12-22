package store

import (
	"strings"
	"testing"
	"time"
)

// D-294: which claim names make a coordinator, each near miss a character away
// from one that does. `_` and `%` are in the project's name because a LIKE
// would read them as wildcards.
func TestCoordRoleOf(t *testing.T) {
	for _, tc := range []struct {
		slug, coord string
		want        CoordRole
	}{
		{"orc-proj", "orc-proj", CoordFirst},
		{"ORC-Proj", "orc-proj", CoordSecond}, // a coordinator, and never a second first
		{"orc-proj-2", "orc-proj", CoordSecond},
		{"orc-proj-13", "orc-proj", CoordSecond},
		{"orc-proj-x-y", "orc-proj", CoordSecond},
		{"orc-PROJ-2", "orc-proj", CoordSecond},
		{"orc-proj-", "orc-proj", CoordNone},
		{"orc-projx", "orc-proj", CoordNone},
		{"orc-projx-2", "orc-proj", CoordNone},
		{"orc-pro", "orc-proj", CoordNone},
		{"orc-other", "orc-proj", CoordNone},
		{"orc-other-2", "orc-proj", CoordNone},
		{"orc-", "orc-proj", CoordNone},
		{"x-orc-proj-2", "orc-proj", CoordNone},
		{"proj-2", "orc-proj", CoordNone},
		{"orc-my_app-2", "orc-my_app", CoordSecond},
		{"orc-myXapp-2", "orc-my_app", CoordNone},
		{"orc-a%b-2", "orc-a%b", CoordSecond},
		{"orc-aZZb-2", "orc-a%b", CoordNone},
		{"orc-proj", "", CoordNone},
		{"-2", "", CoordNone},
	} {
		if got := CoordRoleOf(tc.slug, tc.coord); got != tc.want {
			t.Errorf("CoordRoleOf(%q, %q) = %d, want %d", tc.slug, tc.coord, got, tc.want)
		}
	}
}

// secondFixture is grantFixture with a second coordinator beside the first.
func secondFixture(t *testing.T) (st *Store, orc, second, lane SessionInfo) {
	t.Helper()
	st, orc, lane = grantFixture(t)
	second = hello(t, st, "sess-second", "orc-2", "/wt/s")
	claimSlot(t, st, second, "orc-proj-2")
	return st, orc, second, lane
}

func claimSlot(t *testing.T, st *Store, by SessionInfo, slug string) {
	t.Helper()
	if err := st.Claim(by.SessionID, by.Incarnation, slug, "d", []string{".buddy/slot/" + slug}); err != nil {
		t.Fatal(err)
	}
}

// Either coordinator grants, the second one also where nobody holds the first
// name; and its grant is a grant.
func TestASecondCoordinatorGrants(t *testing.T) {
	st, orc, second, lane := secondFixture(t)
	if err := grant400(st, orc, target(t, st, "lane-1"), 350_000); err != nil {
		t.Fatalf("control: the first: %v", err)
	}
	if err := grant400(st, second, target(t, st, "lane-1"), 400_000); err != nil {
		t.Fatalf("the second: %v", err)
	}
	if g, ok, err := st.HandoffGrantOf(lane.SessionID, lane.Incarnation); err != nil || !ok || g.Size != 400_000 || g.Granter != "orc-2" {
		t.Fatalf("read back %+v %v %v", g, ok, err)
	}
	if err := st.Release(orc.SessionID, orc.Incarnation, "orc-proj"); err != nil {
		t.Fatal(err)
	}
	if err := grant400(st, second, target(t, st, "orc-2"), 400_000); err != nil {
		t.Fatalf("itself, alone: %v", err)
	}
}

// What makes no second coordinator. Each case starts from one that may grant
// (the control inside the loop) and is one act away.
func TestGrantHandoffRefusesNoSecondCoordinator(t *testing.T) {
	for _, tc := range []struct {
		name string
		act  func(t *testing.T, st *Store, second *SessionInfo)
	}{
		{"its claim released", func(t *testing.T, st *Store, second *SessionInfo) {
			if err := st.Release(second.SessionID, second.Incarnation, "orc-proj-2"); err != nil {
				t.Fatal(err)
			}
		}},
		{"its claim handed on", func(t *testing.T, st *Store, second *SessionInfo) {
			if _, _, err := st.TransferClaim(second.SessionID, second.Incarnation, "orc-proj-2", target(t, st, "orc-1")); err != nil {
				t.Fatal(err)
			}
		}},
		{"it ended, its claim not yet swept", func(t *testing.T, st *Store, second *SessionInfo) {
			if err := st.Bye(second.SessionID, second.Incarnation); err != nil {
				t.Fatal(err)
			}
		}},
		{"its claim orphaned by a new incarnation", func(t *testing.T, st *Store, second *SessionInfo) {
			if err := st.Bye(second.SessionID, second.Incarnation); err != nil {
				t.Fatal(err)
			}
			*second = hello(t, st, second.SessionID, "orc-2", "/wt/s")
			var state string
			if err := st.db.QueryRow(`SELECT state FROM claims WHERE slug='orc-proj-2'`).Scan(&state); err != nil || state != "orphaned" {
				t.Fatalf("control: the claim is %q %v", state, err)
			}
		}},
		{"near misses and the label alone", func(t *testing.T, st *Store, second *SessionInfo) {
			if err := st.Release(second.SessionID, second.Incarnation, "orc-proj-2"); err != nil {
				t.Fatal(err)
			}
			*second = hello(t, st, "sess-label", "orc-proj-3", "/wt/l")
			for _, slug := range []string{"orc-projx", "orc-other-2", "orc-other"} {
				claimSlot(t, st, *second, slug)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, _, second, _ := secondFixture(t)
			tgt := target(t, st, "lane-1")
			if err := grant400(st, second, tgt, 400_000); err != nil {
				t.Fatalf("control: %v", err)
			}
			tc.act(t, st, &second)
			err := grant400(st, second, tgt, 450_000)
			if err == nil || !strings.Contains(err.Error(), `"orc-proj"`) || !strings.Contains(err.Error(), `"orc-proj-<n>"`) {
				t.Fatalf("want a refusal naming both forms, got %v", err)
			}
			var rows int
			if err := st.db.QueryRow(`SELECT count(*) FROM handoff_grants`).Scan(&rows); err != nil || rows != 1 {
				t.Fatalf("a refusal writes nothing: %d rows %v", rows, err)
			}
		})
	}
}

// The one line about a lane is the first coordinator's: a second one's prompt
// neither gets it nor uses it up, also where nobody holds the first name.
func TestNearingListIsTheFirstCoordinators(t *testing.T) {
	st, orc, second, lane := secondFixture(t)
	if !nearTurn(t, st, lane, time.Now(), 262_000) {
		t.Fatal("control: the lane is told")
	}
	list := func(by SessionInfo) int {
		t.Helper()
		got, err := st.NearingList(by.SessionID, by.Incarnation, "orc-proj", 12)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if n := list(second); n != 0 || stepOf(t, st, lane) != handoffNearTold {
		t.Fatalf("the second was listed %d, the mark is %d", n, stepOf(t, st, lane))
	}
	if err := st.Release(orc.SessionID, orc.Incarnation, "orc-proj"); err != nil {
		t.Fatal(err)
	}
	if n := list(second); n != 0 || stepOf(t, st, lane) != handoffNearTold {
		t.Fatalf("alone, the second was listed %d, the mark is %d", n, stepOf(t, st, lane))
	}
	claimSlot(t, st, orc, "orc-proj")
	// The first name in another spelling is a claim beside it, and no first.
	if err := st.Claim(second.SessionID, second.Incarnation, "ORC-PROJ", "d", []string{".buddy/slot/alternate"}); err != nil {
		t.Fatal(err)
	}
	if err := grant400(st, second, target(t, st, "orc-2"), 400_000); err != nil {
		t.Fatalf("control: that spelling coordinates: %v", err)
	}
	if n := list(second); n != 0 || stepOf(t, st, lane) != handoffNearTold {
		t.Fatalf("another spelling was listed %d, the mark is %d", n, stepOf(t, st, lane))
	}
	if n := list(orc); n != 1 || stepOf(t, st, lane) != handoffNearListed {
		t.Fatalf("the first is listed %d, the mark is %d", n, stepOf(t, st, lane))
	}
}

// The role the record keeps: 1 for either coordinator, 0 for a lane.
func TestCallFactsOfASecondCoordinator(t *testing.T) {
	st, orc, second, lane := secondFixture(t)
	claimSlot(t, st, lane, "orc-projx")
	for _, tc := range []struct {
		si   SessionInfo
		want int
	}{{orc, 1}, {second, 1}, {lane, 0}} {
		if f := st.CallFactsOf(tc.si.SessionID, tc.si.Incarnation, "orc-proj"); f.Coord != tc.want {
			t.Errorf("%s: coord %d, want %d", tc.si.Label, f.Coord, tc.want)
		}
	}
	if f := st.CallFactsOf(second.SessionID, "not-its-incarnation", "orc-proj"); f.Coord != 0 {
		t.Errorf("another incarnation's claim: %d", f.Coord)
	}
}
