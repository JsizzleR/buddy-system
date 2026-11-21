package store

import (
	"testing"
	"time"
)

// D-242: the two reads behind the Stop's owed-mail hint. Each refusal has a
// positive control beside it: the same fixture, one ingredient supplied,
// reads owed, so "not owed" is the clause and not a dead read.

func TestOwesMailOnlyAClaimHolderWithALivePeer(t *testing.T) {
	type fx struct {
		st  *Store
		clk *pinnedClock
		a   SessionInfo // the session judged
		b   SessionInfo // its peer
	}
	claimA := func(t *testing.T, f *fx) {
		t.Helper()
		if err := f.st.Claim(f.a.SessionID, f.a.Incarnation, "item", "d", []string{"pkg"}); err != nil {
			t.Fatal(err)
		}
	}
	fromB := func(t *testing.T, f *fx) { t.Helper(); sendTo(t, f.st, f.a.SessionID, f.b.SessionID, "GO") }
	cases := []struct {
		name  string
		setup func(t *testing.T, f *fx)
		want  bool
		// control supplies the one missing ingredient: owed afterwards.
		control func(t *testing.T, f *fx)
	}{
		{"claim held, a peer wrote to it", func(t *testing.T, f *fx) { claimA(t, f); fromB(t, f) }, true, nil},
		{"claim held, it wrote to a peer", func(t *testing.T, f *fx) {
			claimA(t, f)
			sendTo(t, f.st, f.b.SessionID, f.a.SessionID, "READY")
		}, true, nil},
		{"mail but no claim", fromB, false, claimA},
		{"its claim released", func(t *testing.T, f *fx) {
			claimA(t, f)
			fromB(t, f)
			if err := f.st.Release(f.a.SessionID, f.a.Incarnation, "item"); err != nil {
				t.Fatal(err)
			}
		}, false, func(t *testing.T, f *fx) {
			if err := f.st.Claim(f.a.SessionID, f.a.Incarnation, "item2", "d", []string{"pkg2"}); err != nil {
				t.Fatal(err)
			}
		}},
		{"claim but no mail", claimA, false, fromB},
		{"the peer has ended", func(t *testing.T, f *fx) {
			claimA(t, f)
			fromB(t, f)
			if err := f.st.Bye(f.b.SessionID, f.b.Incarnation); err != nil {
				t.Fatal(err)
			}
		}, false, func(t *testing.T, f *fx) {
			c := hello(t, f.st, "sess-c", "charlie", "/wt/c")
			sendTo(t, f.st, f.a.SessionID, c.SessionID, "GO")
		}},
		{"operator mail (no session)", func(t *testing.T, f *fx) {
			claimA(t, f)
			sendTo(t, f.st, f.a.SessionID, "", "operator says GO")
		}, false, fromB},
		{"an unresolved sender (NULL)", func(t *testing.T, f *fx) {
			claimA(t, f)
			sendTo(t, f.st, f.a.SessionID, "?", "who knows")
		}, false, fromB},
		{"a broadcast from the peer", func(t *testing.T, f *fx) {
			claimA(t, f)
			sendTo(t, f.st, "all", f.b.SessionID, "everyone stop")
		}, false, fromB},
		{"its broadcast, beside a legacy session row named all", func(t *testing.T, f *fx) {
			claimA(t, f)
			if _, err := f.st.db.Exec(`INSERT INTO sessions (session_id, incarnation, label, worktree, started, last_seen) VALUES ('all','i','all','/wt/all',?,?)`,
				f.clk.now().Unix(), f.clk.now().Unix()); err != nil {
				t.Fatal(err)
			}
			if _, err := f.st.db.Exec(`INSERT INTO inbox (target, sender, body, created, sender_session) VALUES ('all','alpha','everyone',?,?)`,
				f.clk.now().Unix(), f.a.SessionID); err != nil {
				t.Fatal(err)
			}
		}, false, fromB},
		{"a message to itself", func(t *testing.T, f *fx) {
			claimA(t, f)
			sendTo(t, f.st, f.a.SessionID, f.a.SessionID, "note to self")
		}, false, fromB},
		{"adapter mail", func(t *testing.T, f *fx) {
			claimA(t, f)
			id := sendTo(t, f.st, f.a.SessionID, f.b.SessionID, "adapter work")
			if _, err := f.st.db.Exec(`INSERT INTO adapter_messages (msg_id, sender_incarnation, recipient_incarnation) VALUES (?,?,?)`,
				id, f.b.Incarnation, f.a.Incarnation); err != nil {
				t.Fatal(err)
			}
		}, false, fromB},
		{"mail from before this incarnation", func(t *testing.T, f *fx) {
			fromB(t, f)
			f.clk.advance(time.Minute)
			if err := f.st.Bye(f.a.SessionID, f.a.Incarnation); err != nil {
				t.Fatal(err)
			}
			f.a = hello(t, f.st, "sess-a", "alpha", "/wt/a")
			claimA(t, f)
		}, false, fromB},
		{"the judged session has ended", func(t *testing.T, f *fx) {
			claimA(t, f)
			fromB(t, f)
			if _, err := f.st.db.Exec(`UPDATE sessions SET ended=? WHERE session_id=?`, f.clk.now().Unix(), f.a.SessionID); err != nil {
				t.Fatal(err)
			}
		}, false, func(t *testing.T, f *fx) {
			if _, err := f.st.db.Exec(`UPDATE sessions SET ended=NULL WHERE session_id=?`, f.a.SessionID); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, clk := openTest(t)
			f := &fx{st: st, clk: clk, a: hello(t, st, "sess-a", "alpha", "/wt/a"), b: hello(t, st, "sess-b", "bravo", "/wt/b")}
			tc.setup(t, f)
			got, err := st.OwesMail(f.a.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("OwesMail=%v, want %v", got, tc.want)
			}
			if tc.control == nil {
				return
			}
			tc.control(t, f)
			if got, err := st.OwesMail(f.a.SessionID); err != nil || !got {
				t.Fatalf("control: the missing ingredient supplied, want owed, got %v %v", got, err)
			}
		})
	}
	t.Run("an unknown session", func(t *testing.T) {
		st, _ := openTest(t)
		if got, err := st.OwesMail("nobody"); err != nil || got {
			t.Fatalf("an unknown session owes nothing: %v %v", got, err)
		}
	})
}

func TestWaitArmedOnlyWhileAWaitCanStillWake(t *testing.T) {
	type fx struct {
		st   *Store
		clk  *pinnedClock
		a, b SessionInfo
	}
	timer := func(t *testing.T, f *fx) {
		t.Helper()
		if _, _, err := f.st.DeclareWait(f.a.SessionID, f.a.Incarnation, nil, time.Hour, ""); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name  string
		setup func(t *testing.T, f *fx)
		want  bool
	}{
		{"no wait declared", func(t *testing.T, f *fx) {}, false},
		{"a timer before its deadline", timer, true},
		{"a timer past its deadline", func(t *testing.T, f *fx) { timer(t, f); f.clk.advance(time.Hour) }, false},
		{"a claim wait still pending", func(t *testing.T, f *fx) {
			if err := f.st.Claim(f.b.SessionID, f.b.Incarnation, "item", "d", []string{"pkg"}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.st.DeclareWait(f.a.SessionID, f.a.Incarnation, []string{"item"}, time.Hour, ""); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"a claim wait that landed", func(t *testing.T, f *fx) {
			if err := f.st.Claim(f.b.SessionID, f.b.Incarnation, "item", "d", []string{"pkg"}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.st.DeclareWait(f.a.SessionID, f.a.Incarnation, []string{"item"}, time.Hour, ""); err != nil {
				t.Fatal(err)
			}
			if err := f.st.Release(f.b.SessionID, f.b.Incarnation, "item"); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"a mail wait with nothing arrived", func(t *testing.T, f *fx) { mailWait(t, f.st, f.a) }, true},
		{"a mail wait that landed (D-208: once)", func(t *testing.T, f *fx) {
			mailWait(t, f.st, f.a)
			sendTo(t, f.st, f.a.SessionID, f.b.SessionID, "READY")
		}, false},
		{"a wait cleared", func(t *testing.T, f *fx) {
			timer(t, f)
			if _, err := f.st.ClearWait(f.a.SessionID, f.a.Incarnation); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"another session's timer", func(t *testing.T, f *fx) {
			if _, _, err := f.st.DeclareWait(f.b.SessionID, f.b.Incarnation, nil, time.Hour, ""); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"a predecessor incarnation's timer", func(t *testing.T, f *fx) {
			timer(t, f)
			// The row is left OPEN on purpose (no hello housekeeping): the
			// incarnation join alone must refuse it.
			if _, err := f.st.db.Exec(`UPDATE sessions SET incarnation='successor' WHERE session_id=?`, f.a.SessionID); err != nil {
				t.Fatal(err)
			}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, clk := openTest(t)
			f := &fx{st: st, clk: clk, a: hello(t, st, "sess-a", "alpha", "/wt/a"), b: hello(t, st, "sess-b", "bravo", "/wt/b")}
			tc.setup(t, f)
			got, err := st.WaitArmed(f.a.SessionID, clk.now())
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("WaitArmed=%v, want %v", got, tc.want)
			}
		})
	}
}
