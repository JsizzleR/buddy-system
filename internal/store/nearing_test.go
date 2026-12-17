package store

import (
	"sync"
	"testing"
	"time"
)

// D-274, #215: the NEARING notice and the coordinator's list ride the D-096
// step register, session_context.handoff_step, on values below zero.

// nearTurn is the lane busy's NEARING half as internal/cli runs it: record its
// own read, read the row back, and claim only in the band [85%, the size).
func nearTurn(t *testing.T, st *Store, a SessionInfo, at time.Time, prompt int64) bool {
	t.Helper()
	observeAt(t, st, a, at, prompt)
	c := readRow(t, st, a)
	if c.Prompt < NearHandoff(testAt) || c.Prompt >= testAt {
		return false
	}
	got, err := st.NearingTell(a.SessionID, a.Incarnation, c.Prompt, 0)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func stepOf(t *testing.T, st *Store, a SessionInfo) int64 {
	t.Helper()
	var step int64
	if err := st.db.QueryRow(`SELECT handoff_step FROM session_context WHERE session_id=?`, a.SessionID).Scan(&step); err != nil {
		t.Fatal(err)
	}
	return step
}

func setStep(t *testing.T, st *Store, a SessionInfo, step int64) {
	t.Helper()
	if _, err := st.db.Exec(`UPDATE session_context SET handoff_step=? WHERE session_id=?`, step, a.SessionID); err != nil {
		t.Fatal(err)
	}
}

func TestNearHandoff(t *testing.T) {
	for _, tc := range []struct{ size, want int64 }{
		{0, 0}, {-5, 0}, {300_000, 255_000}, {400_000, 340_000}, {500_000, 425_000},
		{1, 0}, {99, 84}, {101, 85}, // rounded down, never up
		{1 << 40, (1<<40)/100*85 + (1<<40)%100*85/100}, {1<<62 + 7, (1<<62+7)/100*85 + (1<<62+7)%100*85/100},
	} {
		if got := NearHandoff(tc.size); got != tc.want || got < 0 || (tc.size > 0 && got > tc.size) {
			t.Errorf("NearHandoff(%d) = %d, want %d", tc.size, got, tc.want)
		}
	}
}

// One session's life: told once per crossing of 85%, never again in the band
// after the handoff notice, and D-096's own steps exactly as before. Each
// "false" sits beside a "true" one input away.
func TestNearingTellOncePerCrossing(t *testing.T) {
	st, clk := openTest(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	if got, _ := st.NearingTell(a.SessionID, a.Incarnation, 260_000, 0); got {
		t.Fatal("no observation, no claim")
	}
	for i, tc := range []struct {
		prompt     int64
		near, step bool
	}{
		{254_999, false, false}, // under 85%
		{255_000, true, false},  // the crossing
		{270_000, false, false}, // once
		{254_000, false, false}, // under 85% again: resets
		{260_000, true, false},  // the next crossing is told
		{300_000, false, true},  // the size: the handoff notice, step 0
		{280_000, false, false}, // back in the band: no NEARING after the handoff notice
		{300_000, false, true},  // and D-096's re-crossing still told
		{325_000, false, true},  // its next step
		{200_000, false, false}, // under 85%: resets
		{256_000, true, false},  // told again
		{300_000, false, true},  // the size after a NEARING: step 0 is owed (-3 < 0)
	} {
		clk.advance(time.Minute)
		near := nearTurn(t, st, a, clk.t, tc.prompt)
		step := tc.prompt >= testAt && tellFrom(t, st, a, readRow(t, st, a))
		if near != tc.near || step != tc.step {
			t.Fatalf("turn %d (%d): near=%v step=%v, want %v %v", i, tc.prompt, near, step, tc.near, tc.step)
		}
	}
	// A sample whose process declared no size resets nothing (D-096's rule,
	// unchanged): told, then an undeclared 100k, then 260k is still told.
	clk.advance(time.Minute)
	nearTurn(t, st, a, clk.t, 200_000)
	clk.advance(time.Minute)
	if !nearTurn(t, st, a, clk.t, 260_000) {
		t.Fatal("control: told at the crossing")
	}
	clk.advance(time.Minute)
	if err := st.RecordContext(a.SessionID, a.Incarnation, sample(clk.t, 100_000)); err != nil {
		t.Fatal(err)
	}
	clk.advance(time.Minute)
	if nearTurn(t, st, a, clk.t, 260_000) {
		t.Fatal("an undeclared sample re-armed the NEARING notice")
	}
	// A claim whose sample was replaced moves nothing (HandoffTell's rule).
	clk.advance(time.Minute)
	observeAt(t, st, a, clk.t, 100_000) // under: -1
	clk.advance(time.Minute)
	observeAt(t, st, a, clk.t, 270_000)
	if got, _ := st.NearingTell(a.SessionID, a.Incarnation, 265_000, 0); got {
		t.Fatal("a stale prompt claimed")
	}
	if got, _ := st.NearingTell(a.SessionID, a.Incarnation, 270_000, 0); !got {
		t.Fatal("control: the row's own prompt claims")
	}
	// A new incarnation is told its own crossing; the old one claims nothing.
	clk.advance(time.Hour)
	if err := st.Bye(a.SessionID, a.Incarnation); err != nil {
		t.Fatal(err)
	}
	b := hello(t, st, "sess-a", "alpha", "/wt/a")
	if !nearTurn(t, st, b, clk.t, 270_000) {
		t.Fatal("the new incarnation is told its own crossing")
	}
	setStep(t, st, b, handoffNone)
	if got, _ := st.NearingTell(a.SessionID, a.Incarnation, 270_000, 0); got {
		t.Fatal("a superseded incarnation claimed on its successor's row")
	}
}

// The values an older binary meets, and the rows it left (the orchestrator's
// condition on the plan): a legacy -1 is "nothing told", a legacy k is a told
// step, and from -3 or -2 HandoffTell claims step 0 exactly as from -1.
func TestHandoffRegisterLegacyValues(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start int64
		tell  int64 // the step claimed at 300k
		want  bool
	}{
		{"none", handoffNone, 0, true},
		{"NEARING told", handoffNearTold, 0, true},
		{"NEARING listed", handoffNearListed, 0, true},
		{"step 0 told", 0, 0, false},
		{"step 0 told, control: step 1", 0, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, clk := openTest(t)
			a := hello(t, st, "sess-a", "alpha", "/wt/a")
			observeAt(t, st, a, clk.t, 300_000+tc.tell*25_000)
			setStep(t, st, a, tc.start)
			got, err := st.HandoffTell(a.SessionID, a.Incarnation, 300_000+tc.tell*25_000, tc.tell)
			if err != nil || got != tc.want {
				t.Fatalf("from %d, step %d: told=%v (%v), want %v", tc.start, tc.tell, got, err, tc.want)
			}
		})
	}
	// A legacy told step (k) falling into the band folds to -2, where no
	// NEARING is owed; one falling under 85% goes to -1, where it is.
	st, clk := openTest(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	observeAt(t, st, a, clk.t, 330_000)
	setStep(t, st, a, 1)
	clk.advance(time.Minute)
	observeAt(t, st, a, clk.t, 290_000)
	if got := stepOf(t, st, a); got != handoffNearListed {
		t.Fatalf("a told step back in the band: %d, want -2", got)
	}
	clk.advance(time.Minute)
	observeAt(t, st, a, clk.t, 250_000)
	if got := stepOf(t, st, a); got != handoffNone {
		t.Fatalf("under 85%%: %d, want -1", got)
	}
	// And a NEARING told stays told in the band (no fold from -3).
	clk.advance(time.Minute)
	observeAt(t, st, a, clk.t, 260_000)
	setStep(t, st, a, handoffNearTold)
	clk.advance(time.Minute)
	observeAt(t, st, a, clk.t, 280_000)
	if got := stepOf(t, st, a); got != handoffNearTold {
		t.Fatalf("NEARING told, still in the band: %d, want -3", got)
	}
}

// The coordinator's list: the holder of the claim alone, every other live
// session told NEARING, each once, at most limit a call.
func TestNearingListOncePerLane(t *testing.T) {
	st, orc, lane := grantFixture(t)
	now := time.Now()
	other := hello(t, st, "sess-c", "lane-2", "/wt/c")
	list := func(by SessionInfo, slug string, limit int) []NearingLane {
		t.Helper()
		got, err := st.NearingList(by.SessionID, by.Incarnation, slug, limit)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := list(orc, "orc-proj", 12); len(got) != 0 {
		t.Fatalf("nobody told, nobody listed: %v", got)
	}
	// Observed past 85% but not yet told (its busy has not run): not listed.
	observeAt(t, st, lane, now, 260_000)
	if got := list(orc, "orc-proj", 12); len(got) != 0 {
		t.Fatalf("not told, not listed: %v", got)
	}
	if !nearTurn(t, st, lane, now.Add(time.Second), 262_000) {
		t.Fatal("control: the lane is told")
	}
	// Not the coordinator: nothing listed, nothing moved.
	if got := list(other, "orc-proj", 12); len(got) != 0 {
		t.Fatalf("a session without the claim was given the list: %v", got)
	}
	if got := list(orc, "orc-other", 12); len(got) != 0 {
		t.Fatalf("a claim of another name is no coordinator's: %v", got)
	}
	got := list(orc, "orc-proj", 12)
	if len(got) != 1 || got[0].Label != "lane-1" || got[0].Prompt != 262_000 || got[0].SessionID != lane.SessionID {
		t.Fatalf("the coordinator lists the lane told: %+v", got)
	}
	if got := list(orc, "orc-proj", 12); len(got) != 0 {
		t.Fatalf("listed once: %v", got)
	}
	if s := stepOf(t, st, lane); s != handoffNearListed {
		t.Fatalf("listed is -2, got %d", s)
	}
	// The coordinator's own NEARING is its own line, never its list.
	if !nearTurn(t, st, orc, now.Add(2*time.Second), 270_000) {
		t.Fatal("control: the coordinator is told about itself")
	}
	observeAt(t, st, other, now.Add(2*time.Second), 280_000)
	if !nearTurn(t, st, other, now.Add(3*time.Second), 281_000) {
		t.Fatal("control: the second lane is told")
	}
	if got := list(orc, "orc-proj", 12); len(got) != 1 || got[0].Label != "lane-2" {
		t.Fatalf("itself left out, the other listed: %+v", got)
	}
	// An ended lane is not listed.
	third := hello(t, st, "sess-d", "lane-3", "/wt/d")
	if !nearTurn(t, st, third, now.Add(4*time.Second), 290_000) {
		t.Fatal("control: told")
	}
	if err := st.Bye(third.SessionID, third.Incarnation); err != nil {
		t.Fatal(err)
	}
	if got := list(orc, "orc-proj", 12); len(got) != 0 {
		t.Fatalf("an ended session listed: %+v", got)
	}
	// The limit: two of three a call, the third at the next, highest first.
	var lanes []SessionInfo
	for i, id := range []string{"sess-e", "sess-f", "sess-g"} {
		l := hello(t, st, id, "x"+id[5:], "/wt/"+id)
		if !nearTurn(t, st, l, now.Add(time.Duration(5+i)*time.Second), int64(256_000+i*1_000)) {
			t.Fatal("control: told")
		}
		lanes = append(lanes, l)
	}
	first := list(orc, "orc-proj", 2)
	if len(first) != 2 || first[0].Prompt != 258_000 || first[1].Prompt != 257_000 {
		t.Fatalf("two, highest first: %+v", first)
	}
	if rest := list(orc, "orc-proj", 2); len(rest) != 1 || rest[0].SessionID != lanes[0].SessionID {
		t.Fatalf("the rest at the next call: %+v", rest)
	}
}

// Two queued prompts run two busy hooks: one NEARING line, and one listing.
func TestNearingConcurrentHasOneWinner(t *testing.T) {
	st, orc, lane := grantFixture(t)
	observeAt(t, st, lane, time.Now(), 260_000)
	var mu sync.Mutex
	told, listed := 0, 0
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := st.NearingTell(lane.SessionID, lane.Incarnation, 260_000, 0)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			if ok {
				told++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := st.NearingList(orc.SessionID, orc.Incarnation, "orc-proj", 12)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			listed += len(got)
			mu.Unlock()
		}()
	}
	wg.Wait()
	if told != 1 || listed != 1 {
		t.Fatalf("told %d, listed %d; want 1 and 1", told, listed)
	}
}

// A grant re-arms the NEARING notice for its session: told at 85% of 300k,
// granted 400k, told again at 85% of it (the cli judges the line; here the
// register).
func TestGrantRearmsNearing(t *testing.T) {
	st, orc, lane := grantFixture(t)
	now := time.Now()
	if !nearTurn(t, st, lane, now, 260_000) {
		t.Fatal("control: told")
	}
	observeAt(t, st, lane, now.Add(time.Second), 262_000)
	if got, _ := st.NearingTell(lane.SessionID, lane.Incarnation, 262_000, 0); got {
		t.Fatal("control: once")
	}
	if err := grant400(st, orc, target(t, st, "lane-1"), 400_000); err != nil {
		t.Fatal(err)
	}
	g, ok, err := st.HandoffGrantOf(lane.SessionID, lane.Incarnation)
	if err != nil || !ok || g.ID <= 0 {
		t.Fatalf("the grant and its id: %+v %v %v", g, ok, err)
	}
	// A busy judged before the grant ("no grant", 0) claims nothing of the
	// re-arm (Codex code pass): the line it would say is the declared size's.
	if got, _ := st.NearingTell(lane.SessionID, lane.Incarnation, 262_000, 0); got {
		t.Fatal("a stale busy consumed the grant's re-arm")
	}
	if got, _ := st.NearingTell(lane.SessionID, lane.Incarnation, 262_000, g.ID+1); got {
		t.Fatal("a grant that is not the newest claimed")
	}
	// A process that counts no grant (-1) checks none: the control that the
	// re-arm is there, on a copy of the state.
	if got, _ := st.NearingTell(lane.SessionID, lane.Incarnation, 262_000, g.ID); !got {
		t.Fatal("a grant re-arms the NEARING notice for a busy judged under it")
	}
	setStep(t, st, lane, handoffNone)
	if got, _ := st.NearingTell(lane.SessionID, lane.Incarnation, 262_000, -1); !got {
		t.Fatal("-1 checks no grant")
	}
}
