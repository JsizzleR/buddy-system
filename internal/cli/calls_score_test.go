package cli

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// #216: the scoring rules of `buddy calls`, as pure functions over fixture
// rows. One case per verdict of each rule; each COST or PAID sits beside the
// case one input away that is not, so a flipped sign or a dropped join fails.

var t0 = time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)

// rec builds a record row; at is minutes after t0.
type rec struct{ rows []store.CallRow }

func (r *rec) add(kind string, at int, f func(*store.CallRow)) store.CallRow {
	row := store.NewCallRow(kind, store.CallFacts{Coord: 0, Prompt: -1, Peak: -1, Dips: -1})
	row.ID = int64(len(r.rows) + 1)
	row.Created = t0.Add(time.Duration(at) * time.Minute)
	row.Auto = !store.IsDecideKind(kind)
	row.Subject = "fix-x"
	if f != nil {
		f(&row)
	}
	r.rows = append(r.rows, row)
	return row
}

func by(s, inc string, coord int, prompt, peak, dips int64) store.CallFacts {
	return store.CallFacts{Session: s, Incarnation: inc, Coord: coord, Prompt: prompt, Peak: peak, Dips: dips}
}

func other(s, inc string, coord int) store.CallFacts {
	return store.CallFacts{Session: s, Incarnation: inc, Coord: coord}
}

func find(t *testing.T, got []scoredCall, ref string) scoredCall {
	t.Helper()
	for _, s := range got {
		if s.Ref == ref {
			return s
		}
	}
	t.Fatalf("no scored call %s in %+v", ref, got)
	return scoredCall{}
}

// The lane hand-on rule. Lane L (prompt 300k) hands item X (claim c-x) to the
// coordinator C, who hands it to the worker T; M is 500k, so the room is 200k.
func TestScoreLaneHandOn(t *testing.T) {
	const most = 500_000
	type tcase struct {
		name    string
		most    int64
		build   func(r *rec)
		live    map[string]string
		verdict string
		reason  string
	}
	lane := func(r *rec, prompt int64) {
		r.add(store.CallHandOn, 0, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.Size = by("L", "l1", 0, prompt, prompt, 0), "c-x", 300_000
			x.Other = other("C", "c1", 1)
		})
		r.add(store.CallHandOn, 1, func(x *store.CallRow) {
			x.By, x.SubjectClaim = by("C", "c1", 1, 90_000, 90_000, 0), "c-x"
			x.Other = other("T", "t1", 0)
		})
	}
	tFinish := func(kind string, peak, dips int64) func(r *rec) {
		return func(r *rec) {
			lane(r, 300_000)
			r.add(kind, 30, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("T", "t1", 0, peak, peak, dips), "c-x"
				if kind == store.CallOutcome {
					x.State = "pass"
				}
			})
		}
	}
	for _, tc := range []tcase{
		{"the successor's whole peak fit the room: COST", most, tFinish(store.CallOutcome, 180_000, 0), nil, verdictCost, "would have fit an extension"},
		{"the peak exactly at the room still fits", most, tFinish(store.CallOutcome, 200_000, 0), nil, verdictCost, "<= room 200k"},
		{"one token past the room: UNKNOWN, not COST", most, tFinish(store.CallOutcome, 200_001, 0), nil, verdictUnknown, "above the room"},
		{"a compacted successor's peak bounds nothing (finding 3)", most, tFinish(store.CallOutcome, 50_000, 1), nil, verdictUnknown, "dipped"},
		{"an unread peak", most, tFinish(store.CallOutcome, -1, -1), nil, verdictUnknown, "no peak observed"},
		{"no maximum declared here", 0, tFinish(store.CallOutcome, 50_000, 0), nil, verdictUnknown, "BUDDY_HANDOFF_MAX"},
		{"parked in a run not yet closed: PENDING (finding 5)", most, func(r *rec) {
			tFinish(store.CallReady, 50_000, 0)(r)
			r.rows[len(r.rows)-1].RunClaim = "c-run"
		}, nil, verdictPending, "has not closed"},
		{"parked in a run that closed pass: COST", most, func(r *rec) {
			tFinish(store.CallReady, 50_000, 0)(r)
			r.rows[len(r.rows)-1].RunClaim = "c-run"
			r.add(store.CallRunState, 60, func(x *store.CallRow) { x.SubjectClaim, x.State, x.Subject = "c-run", "pass", "herm" })
		}, nil, verdictCost, "would have fit"},
		{"parked in a run that went red: no pass recorded", most, func(r *rec) {
			tFinish(store.CallReady, 50_000, 0)(r)
			r.rows[len(r.rows)-1].RunClaim = "c-run"
			r.add(store.CallRunState, 60, func(x *store.CallRow) { x.SubjectClaim, x.State, x.Subject = "c-run", "fail", "herm" })
		}, nil, verdictUnknown, "no pass"},
		{"the successor ran to its own size: PAID", most, func(r *rec) {
			lane(r, 300_000)
			r.add(store.CallHandOn, 40, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Size = by("T", "t1", 0, 310_000, 310_000, 0), "c-x", 300_000
				x.Other = other("C", "c1", 1)
			})
		}, nil, verdictPaid, "ran to its own size"},
		{"the successor handed on short of its size: UNKNOWN", most, func(r *rec) {
			lane(r, 300_000)
			r.add(store.CallHandOn, 40, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Size = by("T", "t1", 0, 50_000, 50_000, 0), "c-x", 300_000
				x.Other = other("C", "c1", 1)
			})
		}, nil, verdictUnknown, "without reaching"},
		{"the lane was at the maximum: no extension possible, PAID", most, func(r *rec) {
			lane(r, 500_000)
			r.add(store.CallOutcome, 30, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.State = by("T", "t1", 0, 40_000, 40_000, 0), "c-x", "pass"
			})
		}, nil, verdictPaid, "no extension was possible"},
		{"still with the coordinator, alive: PENDING", most, func(r *rec) {
			r.add(store.CallHandOn, 0, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("L", "l1", 0, 300_000, 300_000, 0), "c-x"
				x.Other = other("C", "c1", 1)
			})
		}, map[string]string{"C": "c1"}, verdictPending, "with the coordinator"},
		{"a successor still working: PENDING", most, func(r *rec) { lane(r, 300_000) }, map[string]string{"T": "t1"}, verdictPending, "still working"},
		{"another incarnation of the successor is not it (finding 9)", most, func(r *rec) {
			lane(r, 300_000)
			r.add(store.CallOutcome, 30, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.State = by("T", "t2", 0, 40_000, 40_000, 0), "c-x", "pass"
			})
		}, nil, verdictUnknown, "ended with nothing"},
		{"a chain through two coordinators reaches the worker", most, func(r *rec) {
			r.add(store.CallHandOn, 0, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("L", "l1", 0, 300_000, 300_000, 0), "c-x"
				x.Other = other("C", "c1", 1)
			})
			r.add(store.CallHandOn, 1, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("C", "c1", 1, 1, 1, 0), "c-x"
				x.Other = other("C2", "c2", 1)
			})
			r.add(store.CallHandOn, 2, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("C2", "c2", 1, 1, 1, 0), "c-x"
				x.Other = other("T", "t1", 0)
			})
			r.add(store.CallOutcome, 30, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.State = by("T", "t1", 0, 100_000, 100_000, 0), "c-x", "pass"
			})
		}, nil, verdictCost, "would have fit"},
		{"a recipient's role unread", most, func(r *rec) {
			r.add(store.CallHandOn, 0, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("L", "l1", 0, 300_000, 300_000, 0), "c-x"
				x.Other = other("T", "t1", -1)
			})
		}, nil, verdictUnknown, "role was not read"},
		{"the lane's prompt unread", most, func(r *rec) {
			r.add(store.CallHandOn, 0, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("L", "l1", 0, -1, -1, -1), "c-x"
				x.Other = other("T", "t1", 0)
			})
		}, nil, verdictUnknown, "not observed"},
		{"a reused slug on another claim id is not joined (finding 2)", most, func(r *rec) {
			lane(r, 300_000)
			r.add(store.CallOutcome, 30, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.State = by("T", "t1", 0, 40_000, 40_000, 0), "c-other", "pass"
			})
		}, nil, verdictUnknown, "ended with nothing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &rec{}
			tc.build(r)
			got := find(t, scoreCalls(r.rows, nil, tc.live, tc.most), "#1")
			if got.Verdict != tc.verdict || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("got %s %q, want %s containing %q", got.Verdict, got.Reason, tc.verdict, tc.reason)
			}
		})
	}
	// Coordinator hand-ons are links, never scored themselves.
	r := &rec{}
	lane(r, 300_000)
	for _, s := range scoreCalls(r.rows, nil, nil, most) {
		if s.Ref == "#2" {
			t.Fatal("a coordinator's hand-on is a link of the chain, not a scored call")
		}
	}
}

// A successor that parks X and THEN hands X on did not finish inside its early
// ready (the Fable cross-check: the hand-on after a ready was skipped as "a
// later chain of its own", so T's 100k ready vouched for an item T took to
// 300k before handing it on, and a 200k room read "would have fit"). The COST
// judgement needs "T made no hand-on of X". The control is the same rows less
// T's hand-on: the early ready, then the item's pass, still scores COST.
func TestScoreSuccessorHandsOnAfterReady(t *testing.T) {
	const most = 500_000
	build := func(handOn, shortFirst bool) []store.CallRow {
		r := &rec{}
		r.add(store.CallHandOn, 0, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.Size = by("L", "l1", 0, 300_000, 300_000, 0), "c-x", 300_000
			x.Other = other("C", "c1", 1)
		})
		r.add(store.CallHandOn, 1, func(x *store.CallRow) {
			x.By, x.SubjectClaim = by("C", "c1", 1, 90_000, 90_000, 0), "c-x"
			x.Other = other("T", "t1", 0)
		})
		r.add(store.CallReady, 30, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.RunClaim = by("T", "t1", 0, 100_000, 100_000, 0), "c-x", "c-run"
		})
		r.add(store.CallRunState, 40, func(x *store.CallRow) { x.SubjectClaim, x.State, x.Subject = "c-run", "fail", "herm" })
		r.add(store.CallUnpark, 41, func(x *store.CallRow) {
			x.By, x.SubjectClaim = by("T", "t1", 0, 100_000, 100_000, 0), "c-x"
		})
		if shortFirst {
			// T hands X to U short of its size, and U gives it back.
			r.add(store.CallHandOn, 60, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Size = by("T", "t1", 0, 100_000, 100_000, 0), "c-x", 300_000
				x.Other = other("U", "u1", 0)
			})
			r.add(store.CallHandOn, 70, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("U", "u1", 0, 20_000, 20_000, 0), "c-x"
				x.Other = other("T", "t1", 0)
			})
		}
		if handOn {
			r.add(store.CallHandOn, 90, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Size = by("T", "t1", 0, 300_000, 300_000, 0), "c-x", 300_000
				x.Other = other("U", "u1", 0)
			})
		}
		r.add(store.CallOutcome, 120, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.State = by("U", "u1", 0, 60_000, 60_000, 0), "c-x", "pass"
		})
		return r.rows
	}
	for _, tc := range []struct {
		name               string
		handOn, shortFirst bool
		verdict            string
		reason             string
	}{
		{"control: no later hand-on, the early ready and the pass score COST", false, false, verdictCost, "would have fit"},
		{"a hand-on after the ready: the successor ran to its own size", true, false, verdictPaid, "ran to its own size"},
		// The Codex re-verify: T's LAST hand-on decides, not its first.
		{"a short hand-on, X back, then one at size: PAID on the last", true, true, verdictPaid, "ran to its own size"},
		{"control: the short hand-on alone is UNKNOWN", false, true, verdictUnknown, "without reaching"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := find(t, scoreCalls(build(tc.handOn, tc.shortFirst), nil, nil, most), "#1")
			if got.Verdict != tc.verdict || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("got %s %q, want %s containing %q", got.Verdict, got.Reason, tc.verdict, tc.reason)
			}
		})
	}
}

// The extend rule over handoff_grants rows.
func TestScoreExtend(t *testing.T) {
	grant := func(id int64, at int, size int64) store.GrantRow {
		return store.GrantRow{ID: id, Session: "S", Incarnation: "s1", Size: size, Prompt: 280_000,
			Created: t0.Add(time.Duration(at) * time.Minute), Label: "bravo"}
	}
	finish := func(at int, peak, dips int64) func(r *rec) {
		return func(r *rec) {
			r.add(store.CallOutcome, at, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.State = by("S", "s1", 0, peak, peak, dips), "c-x", "pass"
			})
		}
	}
	for _, tc := range []struct {
		name    string
		grants  []store.GrantRow
		build   func(r *rec)
		live    map[string]string
		ref     string
		verdict string
		reason  string
	}{
		{"finished inside the grant: PAID", []store.GrantRow{grant(1, 0, 400_000)}, finish(10, 390_000, 0), nil, "g1", verdictPaid, "finished inside"},
		{"finished past the grant: UNKNOWN", []store.GrantRow{grant(1, 0, 400_000)}, finish(10, 410_000, 0), nil, "g1", verdictUnknown, "past the grant"},
		{"finished after a compaction: UNKNOWN", []store.GrantRow{grant(1, 0, 400_000)}, finish(10, 390_000, 2), nil, "g1", verdictUnknown, "dipped"},
		{"handed on anyway: COST", []store.GrantRow{grant(1, 0, 400_000)}, func(r *rec) {
			r.add(store.CallHandOn, 10, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("S", "s1", 0, 400_000, 400_000, 0), "c-x"
				x.Other = other("C", "c1", 1)
			})
		}, nil, "g1", verdictCost, "handed on anyway"},
		{"a hand-on BEFORE the grant is not after it", []store.GrantRow{grant(1, 10, 400_000)}, func(r *rec) {
			r.add(store.CallHandOn, 5, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("S", "s1", 0, 1, 1, 0), "c-x"
				x.Other = other("C", "c1", 1)
			})
		}, map[string]string{"S": "s1"}, "g1", verdictPending, "no ready"},
		{"a row in the grant's own second: UNKNOWN (finding 12)", []store.GrantRow{grant(1, 0, 400_000)}, finish(0, 390_000, 0), nil, "g1", verdictUnknown, "own second"},
		{"another incarnation's rows are not this grant's", []store.GrantRow{grant(1, 0, 400_000)}, func(r *rec) {
			r.add(store.CallHandOn, 10, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("S", "s2", 0, 1, 1, 0), "c-x"
				x.Other = other("C", "c1", 1)
			})
		}, nil, "g1", verdictUnknown, "ended with no"},
		{"an unread role in the grant's own second: UNKNOWN", []store.GrantRow{grant(1, 0, 400_000)}, func(r *rec) {
			r.add(store.CallHandOn, 0, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("S", "s1", -1, 1, 1, 0), "c-x"
				x.Other = other("C", "c1", 1)
			})
			finish(10, 390_000, 0)(r)
		}, nil, "g1", verdictUnknown, "was not read"},
		{"still live with nothing yet: PENDING", []store.GrantRow{grant(1, 0, 400_000)}, func(r *rec) {}, map[string]string{"S": "s1"}, "g1", verdictPending, "no ready"},
		{"the older of two grants is superseded (finding 4)", []store.GrantRow{grant(1, 0, 400_000), grant(2, 5, 480_000)}, finish(10, 450_000, 0), nil, "g1", verdictUnknown, "superseded"},
		{"the newer of two grants is the one scored", []store.GrantRow{grant(1, 0, 400_000), grant(2, 5, 480_000)}, finish(10, 450_000, 0), nil, "g2", verdictPaid, "of 480k"},
		{"ready in an open run: PENDING", []store.GrantRow{grant(1, 0, 400_000)}, func(r *rec) {
			r.add(store.CallReady, 10, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.RunClaim = by("S", "s1", 0, 390_000, 390_000, 0), "c-x", "c-run"
			})
		}, nil, "g1", verdictPending, "has not closed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &rec{}
			tc.build(r)
			got := find(t, scoreCalls(r.rows, tc.grants, tc.live, 500_000), tc.ref)
			if got.Verdict != tc.verdict || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("got %s %q, want %s containing %q", got.Verdict, got.Reason, tc.verdict, tc.reason)
			}
		})
	}
}

// hold-run and land-now against the run's later states.
func TestScoreRunCalls(t *testing.T) {
	decide := func(kind string, ready int64) func(r *rec) {
		return func(r *rec) {
			r.add(store.CallRunState, 0, func(x *store.CallRow) { x.SubjectClaim, x.State, x.RidersReady = "c-run", "forming", 1 })
			r.add(kind, 1, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Subject, x.RidersReady, x.Note = by("C", "c1", 1, 1, 1, 0), "c-run", "herm", ready, "why"
			})
		}
	}
	state := func(at int, s string, ready int64) func(r *rec) {
		return func(r *rec) {
			r.add(store.CallRunState, at, func(x *store.CallRow) { x.SubjectClaim, x.State, x.RidersReady, x.Subject = "c-run", s, ready, "herm" })
		}
	}
	all := func(fs ...func(r *rec)) func(r *rec) {
		return func(r *rec) {
			for _, f := range fs {
				f(r)
			}
		}
	}
	for _, tc := range []struct {
		name    string
		build   func(r *rec)
		verdict string
		reason  string
	}{
		{"held, riders grew, passed: PAID", all(decide("hold-run", 1), state(10, "running", 4), state(30, "pass", -1)), verdictPaid, "held for riders"},
		{"held, riders did not grow: COST", all(decide("hold-run", 4), state(10, "running", 4), state(30, "pass", -1)), verdictCost, "did not grow"},
		{"held, went red: COST", all(decide("hold-run", 1), state(10, "running", 4), state(30, "fail", -1)), verdictCost, "closed fail"},
		{"held, riders unread at the call: UNKNOWN (finding 10)", all(decide("hold-run", -1), state(10, "running", 0), state(30, "pass", -1)), verdictUnknown, "not observed"},
		{"held, still open: PENDING", all(decide("hold-run", 1), state(10, "running", 4)), verdictPending, "has not closed"},
		{"closed with no outcome: UNKNOWN", all(decide("land-now", 1), state(10, "running", 1), state(30, "closed", -1)), verdictUnknown, "no outcome"},
		{"landed now, passed: PAID", all(decide("land-now", 1), state(10, "running", 1), state(30, "pass", -1)), verdictPaid, "closed pass"},
		{"landed now, aborted: COST", all(decide("land-now", 1), state(10, "running", 1), state(30, "aborted", -1)), verdictCost, "closed aborted"},
		{"two RUNNING declarations are counted, never called tiers (finding 7)", all(decide("land-now", 1), state(10, "running", 1), state(20, "running", 1), state(30, "pass", -1)), verdictPaid, "RUNNING declared 2x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &rec{}
			tc.build(r)
			got := find(t, scoreCalls(r.rows, nil, nil, 0), "#2")
			if got.Verdict != tc.verdict || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("got %s %q, want %s containing %q", got.Verdict, got.Reason, tc.verdict, tc.reason)
			}
		})
	}
	// An unresolved --for is never joined by name.
	r := &rec{}
	r.add("hold-run", 0, func(x *store.CallRow) { x.Subject = "herm"; x.RidersReady = 1 })
	state(10, "running", 4)(r)
	state(30, "pass", -1)(r)
	if got := find(t, scoreCalls(r.rows, nil, nil, 0), "#1"); got.Verdict != verdictUnknown || !strings.Contains(got.Reason, "not resolved") {
		t.Fatalf("an unresolved decide must be UNKNOWN, got %+v", got)
	}
	// A closed run has one evidence line and no verdict.
	r = &rec{}
	all(state(0, "forming", 0), state(10, "running", 3), state(70, "pass", -1))(r)
	got := find(t, scoreCalls(r.rows, nil, nil, 0), "#3")
	if got.Kind != "run" || got.Verdict != verdictNone || !strings.Contains(got.Reason, "3 riders ready at first RUNNING") ||
		!strings.Contains(got.Reason, "formed to running 10m") || !strings.Contains(got.Reason, "last running to close 1h") {
		t.Fatalf("run evidence: %+v", got)
	}
}

func TestRedsOf(t *testing.T) {
	for _, tc := range []struct {
		note string
		want int64
	}{
		{"reds=0 abc123", 0}, {"reds=2", 2}, {"reds=999 x", 999},
		{"reds=1000", -1}, {"reds=01", -1}, {"reds=", -1}, {"reds=x", -1},
		{"sha reds=2", -1}, {"reds=2 then reds=3", -1}, {"", -1}, {"REDS=2", -1},
	} {
		if got := redsOf(tc.note); got != tc.want {
			t.Errorf("redsOf(%q) = %d, want %d", tc.note, got, tc.want)
		}
	}
}

func TestCallArgsReadAsTheVerbsReadThem(t *testing.T) {
	if got := callSlugs(callsRelease, []string{"a", "b", "--to", "c", "d"}); strings.Join(got, ",") != "a,b" {
		t.Fatalf("release slugs: %q", got)
	}
	if got := callSlugs(callsClaim, []string{"a", "b"}); strings.Join(got, ",") != "a" {
		t.Fatalf("claim slug: %q", got)
	}
	if got := callSlugs(callsClaim, []string{"--dry-run", "a"}); len(got) != 0 {
		t.Fatalf("a flag first names no slug: %q", got)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"x", "--session", "s1"}, "s1"}, {[]string{"x", "-session=s2"}, "s2"},
		{[]string{"x", "--session=s3", "--desc", "d"}, "s3"}, {[]string{"x", "--", "--session", "s4"}, ""},
		{[]string{"x"}, ""},
	} {
		if got := callSessionArg(tc.args); got != tc.want {
			t.Errorf("callSessionArg(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

// The panel's scoring lens, one case per finding and per mutant it named as
// surviving; each sits beside the existing case one input away.
func TestScorePanelCases(t *testing.T) {
	const most = 500_000
	lane := func(r *rec, prompt int64) {
		r.add(store.CallHandOn, 0, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.Size = by("L", "l1", 0, prompt, prompt, 0), "c-x", 300_000
			x.Other = other("T", "t1", 0)
		})
	}
	tReady := func(r *rec, peak int64) {
		r.add(store.CallReady, 30, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.RunClaim = by("T", "t1", 0, peak, peak, 0), "c-x", "c-run"
		})
	}
	runState := func(r *rec, at int, s string) {
		r.add(store.CallRunState, at, func(x *store.CallRow) { x.SubjectClaim, x.State, x.Subject = "c-run", s, "herm" })
	}
	outcome := func(r *rec, at int, s string) {
		r.add(store.CallOutcome, at, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.State = by("I", "i1", 1, 1, 1, 0), "c-x", s
		})
	}
	grant := func(size int64) []store.GrantRow {
		return []store.GrantRow{{ID: 1, Session: "S", Incarnation: "s1", Size: size, Prompt: 280_000, Created: t0, Label: "bravo"}}
	}
	sFinish := func(r *rec, at int, kind, claim string, peak, dips int64) {
		r.add(kind, at, func(x *store.CallRow) {
			x.By, x.SubjectClaim = by("S", "s1", 0, peak, peak, dips), claim
			if kind == store.CallOutcome {
				x.State = "pass"
			} else {
				x.RunClaim = "c-run"
			}
		})
	}
	for _, tc := range []struct {
		name    string
		grants  []store.GrantRow
		build   func(r *rec)
		live    map[string]string
		ref     string
		verdict string
		reason  string
	}{
		// Finding 1: a red rider dropped from a run that passed is red.
		{"a rider red after its ready, in a run that passed: not COST", nil, func(r *rec) {
			lane(r, 300_000)
			tReady(r, 50_000)
			outcome(r, 40, "fail")
			runState(r, 60, "pass")
		}, nil, "#1", verdictUnknown, "no pass"},
		{"control: the same rider, no red, run passed: COST", nil, func(r *rec) {
			lane(r, 300_000)
			tReady(r, 50_000)
			runState(r, 60, "pass")
		}, nil, "#1", verdictCost, "would have fit"},
		// Finding 2: an unpark withdraws the ready before the run passes.
		{"a ready withdrawn before its run passed: not COST", nil, func(r *rec) {
			lane(r, 300_000)
			tReady(r, 50_000)
			r.add(store.CallUnpark, 40, func(x *store.CallRow) { x.By, x.SubjectClaim, x.RunClaim = by("I", "i1", 1, 1, 1, 0), "c-x", "c-run" })
			runState(r, 60, "pass")
		}, nil, "#1", verdictUnknown, "no pass"},
		// Finding 3: no room is PAID only once the item passed.
		{"no room, the run still open: PENDING", nil, func(r *rec) {
			lane(r, 500_000)
			tReady(r, 40_000)
		}, nil, "#1", verdictPending, "has not closed"},
		{"no room, the item red: UNKNOWN", nil, func(r *rec) {
			lane(r, 500_000)
			tReady(r, 40_000)
			outcome(r, 40, "fail")
		}, nil, "#1", verdictUnknown, "no pass"},
		// Mutants: the lane's role unread; the successor's size unread; at-size.
		{"the lane's role unread", nil, func(r *rec) {
			r.add(store.CallHandOn, 0, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("L", "l1", -1, 300_000, 300_000, 0), "c-x"
				x.Other = other("T", "t1", 0)
			})
		}, nil, "#1", verdictUnknown, "role was not read"},
		{"the successor's own size unread: not PAID", nil, func(r *rec) {
			lane(r, 300_000)
			r.add(store.CallHandOn, 40, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Size = by("T", "t1", 0, 310_000, 310_000, 0), "c-x", -1
				x.Other = other("C", "c1", 1)
			})
		}, nil, "#1", verdictUnknown, "without reaching"},
		{"the successor exactly at its size ran to it: PAID", nil, func(r *rec) {
			lane(r, 300_000)
			r.add(store.CallHandOn, 40, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Size = by("T", "t1", 0, 300_000, 300_000, 0), "c-x", 300_000
				x.Other = other("C", "c1", 1)
			})
		}, nil, "#1", verdictPaid, "ran to its own size"},
		// Extend: finding 4 (coordinator routing), 5 (a later finish), 6 (cap).
		{"an extended coordinator's routing hand-on is no COST", grant(400_000), func(r *rec) {
			r.add(store.CallHandOn, 10, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("S", "s1", 1, 300_000, 300_000, 0), "c-x"
				x.Other = other("T", "t1", 0)
			})
		}, map[string]string{"S": "s1"}, "g1", verdictPending, "no ready"},
		{"a later finish that passed pays the grant", grant(400_000), func(r *rec) {
			sFinish(r, 10, store.CallReady, "c-a", 350_000, 0)
			runState(r, 20, "fail")
			sFinish(r, 30, store.CallOutcome, "c-b", 380_000, 0)
		}, nil, "g1", verdictPaid, "finished inside"},
		{"the peak exactly at the grant is inside it", grant(400_000), func(r *rec) {
			sFinish(r, 10, store.CallOutcome, "c-b", 400_000, 0)
		}, nil, "g1", verdictPaid, "of 400k"},
		{"a grant above the reader's maximum is in force at the maximum", grant(600_000), func(r *rec) {
			sFinish(r, 10, store.CallOutcome, "c-b", 550_000, 0)
		}, nil, "g1", verdictUnknown, "past the grant"},
		{"the extended item went red", grant(400_000), func(r *rec) {
			sFinish(r, 10, store.CallReady, "c-a", 350_000, 0)
			runState(r, 20, "pass")
			r.add(store.CallOutcome, 15, func(x *store.CallRow) { x.By, x.SubjectClaim, x.State = by("I", "i1", 1, 1, 1, 0), "c-a", "fail" })
		}, nil, "g1", verdictUnknown, "went red"},
		{"the extended item has no outcome", grant(400_000), func(r *rec) {
			sFinish(r, 10, store.CallReady, "c-a", 350_000, 0)
			runState(r, 20, "closed")
		}, nil, "g1", verdictUnknown, "no outcome recorded"},
		{"dips unread alone is UNKNOWN", grant(400_000), func(r *rec) {
			r.add(store.CallOutcome, 10, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.State = by("S", "s1", 0, 350_000, 350_000, -1), "c-b", "pass"
			})
		}, nil, "g1", verdictUnknown, "no peak observed"},
		{"a same-second run state is no tie", grant(400_000), func(r *rec) {
			r.add(store.CallRunState, 0, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.State = by("S", "s1", 1, 1, 1, 0), "c-run", "running"
			})
			sFinish(r, 10, store.CallOutcome, "c-b", 380_000, 0)
		}, nil, "g1", verdictPaid, "finished inside"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &rec{}
			tc.build(r)
			got := find(t, scoreCalls(r.rows, tc.grants, tc.live, most), tc.ref)
			if got.Verdict != tc.verdict || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("got %s %q, want %s containing %q", got.Verdict, got.Reason, tc.verdict, tc.reason)
			}
		})
	}
}

// hold-run: a RUNNING before the call is not the first after it; riders
// unread at RUNNING, or no RUNNING at all, are UNKNOWN.
func TestScoreHoldRunEdges(t *testing.T) {
	for _, tc := range []struct {
		name    string
		before  bool  // a running row before the decision
		after   int64 // riders at the RUNNING after it; -2 for none
		verdict string
		reason  string
	}{
		{"control: riders grew", false, 4, verdictPaid, "held for riders"},
		{"an earlier RUNNING is not the one after the call", true, 4, verdictPaid, "1 ready at the call, 4 at RUNNING"},
		{"riders unread at RUNNING", false, -1, verdictUnknown, "not observed"},
		{"no RUNNING after the call", false, -2, verdictUnknown, "not observed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &rec{}
			if tc.before {
				r.add(store.CallRunState, 0, func(x *store.CallRow) { x.SubjectClaim, x.State, x.RidersReady = "c-run", "running", 9 })
			}
			d := r.add("hold-run", 1, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Subject, x.RidersReady = by("C", "c1", 1, 1, 1, 0), "c-run", "herm", 1
			})
			if tc.after != -2 {
				r.add(store.CallRunState, 10, func(x *store.CallRow) { x.SubjectClaim, x.State, x.RidersReady = "c-run", "running", tc.after })
			}
			r.add(store.CallRunState, 30, func(x *store.CallRow) { x.SubjectClaim, x.State = "c-run", "pass" })
			got := find(t, scoreCalls(r.rows, nil, nil, 0), "#"+strconv.FormatInt(d.ID, 10))
			if got.Verdict != tc.verdict || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("got %s %q, want %s containing %q", got.Verdict, got.Reason, tc.verdict, tc.reason)
			}
		})
	}
}

// The Codex code pass's scoring findings, each beside its control.
func TestScoreCodexCases(t *testing.T) {
	const most = 500_000
	// (1) A withdrawn ready's small peak never vouches for a later, larger
	// completion: the last finish is the size witness.
	withdrawn := func(r *rec, laterPeak int64) {
		r.add(store.CallHandOn, 0, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.Size = by("L", "l1", 0, 300_000, 300_000, 0), "c-x", 300_000
			x.Other = other("T", "t1", 0)
		})
		r.add(store.CallReady, 10, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.RunClaim = by("T", "t1", 0, 100_000, 100_000, 0), "c-x", "r1"
		})
		r.add(store.CallRunState, 20, func(x *store.CallRow) { x.SubjectClaim, x.State = "r1", "fail" })
		r.add(store.CallUnpark, 21, func(x *store.CallRow) { x.By, x.SubjectClaim, x.RunClaim = by("I", "i1", 1, 1, 1, 0), "c-x", "r1" })
		r.add(store.CallReady, 30, func(x *store.CallRow) {
			x.By, x.SubjectClaim, x.RunClaim = by("T", "t1", 0, laterPeak, laterPeak, 0), "c-x", "r2"
		})
		r.add(store.CallRunState, 40, func(x *store.CallRow) { x.SubjectClaim, x.State = "r2", "pass" })
	}
	for _, tc := range []struct {
		name      string
		laterPeak int64
		verdict   string
		reason    string
	}{
		{"the completion took 450k: no COST on the early 100k", 450_000, verdictUnknown, "above the room"},
		{"control: the completion fit the room", 150_000, verdictCost, "successor peak 150k"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &rec{}
			withdrawn(r, tc.laterPeak)
			got := find(t, scoreCalls(r.rows, nil, nil, most), "#1")
			if got.Verdict != tc.verdict || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("got %s %q, want %s containing %q", got.Verdict, got.Reason, tc.verdict, tc.reason)
			}
		})
	}
	// The same rows for an extend of T: the grant is judged on 450k, not 100k.
	r := &rec{}
	withdrawn(r, 450_000)
	g := []store.GrantRow{{ID: 1, Session: "T", Incarnation: "t1", Size: 400_000, Created: t0.Add(5 * time.Minute)}}
	if got := find(t, scoreCalls(r.rows, g, nil, most), "g1"); got.Verdict != verdictUnknown || !strings.Contains(got.Reason, "past the grant") {
		t.Fatalf("extend judged on an early peak: %+v", got)
	}
	// (4) A hand-on whose recorder's role was not read is UNKNOWN, not COST.
	for _, coord := range []int{-1, 0} {
		r := &rec{}
		r.add(store.CallHandOn, 10, func(x *store.CallRow) {
			x.By, x.SubjectClaim = by("S", "s1", coord, 1, 1, 0), "c-x"
			x.Other = other("C", "c1", 1)
		})
		g := []store.GrantRow{{ID: 1, Session: "S", Incarnation: "s1", Size: 400_000, Created: t0}}
		got := find(t, scoreCalls(r.rows, g, nil, most), "g1")
		want := map[int]string{-1: verdictUnknown, 0: verdictCost}[coord]
		if got.Verdict != want {
			t.Fatalf("role %d: got %s %q, want %s", coord, got.Verdict, got.Reason, want)
		}
	}
	// (5) In one second, the later row is the newer.
	r = &rec{}
	r.add("extra-review", 0, func(x *store.CallRow) { x.Subject = "a" })
	r.add("extra-review", 0, func(x *store.CallRow) { x.Subject = "b" })
	if got := scoreCalls(r.rows, nil, nil, most); len(got) != 2 || got[0].Ref != "#2" {
		t.Fatalf("newest first within a second: %+v", got)
	}
}

// The join is by claim id, never by slug: a slug may spell another claim's id
// (a slug is free text; the battery's join-by-slug mutant, which keyed rows by
// both, survived every other case). Claim c-y, slugged "c-x", passes; c-x's
// hand-on must not read that as its own outcome.
func TestScoreJoinsByClaimIDNotSlug(t *testing.T) {
	const most = 500_000
	for _, tc := range []struct {
		name, claim, verdict string
	}{
		{"another claim slugged as this one's id", "c-y", verdictPending},
		{"control: this claim's own outcome", "c-x", verdictPaid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// L at the maximum hands c-x to C, C to T; T is still live.
			r := &rec{}
			r.add(store.CallHandOn, 0, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Size = by("L", "l1", 0, most, most, 0), "c-x", 300_000
				x.Other = other("C", "c1", 1)
			})
			r.add(store.CallHandOn, 1, func(x *store.CallRow) {
				x.By, x.SubjectClaim = by("C", "c1", 1, 90_000, 90_000, 0), "c-x"
				x.Other = other("T", "t1", 0)
			})
			r.add(store.CallOutcome, 30, func(x *store.CallRow) {
				x.By, x.SubjectClaim, x.Subject, x.State = by("T", "t1", 0, 40_000, 40_000, 0), tc.claim, "c-x", "pass"
			})
			got := find(t, scoreCalls(r.rows, nil, map[string]string{"T": "t1"}, most), "#1")
			if got.Verdict != tc.verdict {
				t.Fatalf("got %s %q, want %s", got.Verdict, got.Reason, tc.verdict)
			}
		})
	}
}
