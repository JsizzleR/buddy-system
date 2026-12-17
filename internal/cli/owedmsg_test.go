package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// D-247: msg's result line names the wait the Stop would hold the turn to ask
// for (D-242), exactly when it would. Each case sends ONE judged message as
// bravo, then runs bravo's Stop with nothing declared in between: the clause
// is on the send's line if and only if the Stop holds for owedHint. The first
// case is the positive control for every silence after it.
//
// ONE EXCEPTION (#194), and these cases send none of it: the Stop reads its
// input's background_tasks and a send has no such input, so under a running
// subagent the send still carries the clause and a lane's Stop does not hold
// (TestMsgOwedClauseCannotSeeASubagent). D-261 R3's dead mail wait is the same
// gap the other way: the send is silent and the Stop holds.

// D-262 (#185): the clause is conditional. It said "in this same response run
// ... --for-mail --block" outright; a lane reads it on its STARTED, and a mail
// wait armed under work is cleared at DONE, exiting its running block 4: a
// wake for nothing. So the wait is for a response that ENDS the turn, and a
// session that works on is told to arm nothing. Short still (D-244): 169
// bytes with `buddy wait`, 107 before.
func TestOwedSendNoteArmsNothingUnderWork(t *testing.T) {
	for verb, size := range map[string]int{"buddy wait": 169, "buddy fleet wait": 175} {
		note := fmt.Sprintf(owedSendNote, verb)
		ends := strings.Index(note, "if this response ends your turn")
		wait := strings.Index(note, "`"+verb+" --for-mail --block` under run_in_background")
		work := strings.Index(note, "working on, arm nothing")
		if !strings.HasPrefix(note, "no wait declared: ") || ends < 0 || wait < ends || work < wait {
			t.Fatalf("want the turn-ending condition, the mail wait, then \"working on, arm nothing\" (%d %d %d):\n%s", ends, wait, work, note)
		}
		if len(note) != size || strings.Contains(note, "\n") || !strings.HasSuffix(note, "(D-247)") {
			t.Fatalf("one clause of %d bytes ending in its decision, got %d:\n%q", size, len(note), note)
		}
	}
}

// #193: a coordinator's clause. "To rest for a reply" reads as another case
// than resting on its own tier, so its form drops that and names the job; the
// rest is owedSendNote's. End to end: the same send, with and without a job
// running, carries it for a holder of the coordination claim, where a session
// holding any other slot gets owedSendNote or, with the job, nothing.
func TestMsgOwedClauseForACoordinator(t *testing.T) {
	for verb, size := range map[string]int{"buddy wait": 180, "buddy fleet wait": 186} {
		note := fmt.Sprintf(owedSendNoteCoordinator, verb)
		if !strings.HasPrefix(note, "no wait declared: if this response ends your turn, a job of yours running or not, run `"+verb+" --for-mail --block` under run_in_background") ||
			!strings.HasSuffix(note, "working on, arm nothing (D-247)") || strings.Contains(note, "\n") || len(note) != size {
			t.Fatalf("one clause of %d bytes, got %d:\n%q", size, len(note), note)
		}
	}
	for _, slot := range []string{"orc-proj", "main"} {
		for _, job := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s,job=%v", slot, job), func(t *testing.T) {
				boundedParallel(t)
				f := newFixture(t)
				if _, errw, code := f.run(t, f.repo, "", "init"); code != 0 {
					t.Fatal(errw)
				}
				if _, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "hello", "--label", "alpha"); code != 0 {
					t.Fatal(errw)
				}
				f.asProcess(500, 1, func() {
					if _, errw, code := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "", ""), "hello", "--label", "bravo"); code != 0 {
						t.Fatal(errw)
					}
				})
				f.procs = []procEntry{{PID: 500, PPID: 1, Comm: "claude", Born: 1}}
				if job {
					f.procs = append(f.procs, procEntry{PID: 20, PPID: 500, Comm: "zsh", Born: f.clock.Add(-time.Hour).UnixMicro()})
				}
				var out, errw string
				var code int
				f.asSession("sess-b", func() {
					if _, errw, code = f.run(t, f.wtB, "", "claim", slot, "--desc", "d", "--scope", ".buddy/slot/"+slot); code != 0 {
						t.Fatal(errw)
					}
					out, errw, code = f.run(t, f.wtB, "", "msg", "alpha", "GO")
				})
				if code != 0 {
					t.Fatalf("msg: exit %d: %s", code, errw)
				}
				want := ""
				switch {
				case slot == "orc-proj":
					want = "; " + fmt.Sprintf(owedSendNoteCoordinator, "buddy wait") + "\n"
				case !job:
					want = "; " + fmt.Sprintf(owedSendNote, "buddy wait") + "\n"
				}
				if (want == "" && strings.Contains(out, "no wait declared")) || !strings.HasSuffix(out, want) {
					t.Fatalf("want the clause %q, got:\n%s", want, out)
				}
			})
		}
	}
}

func TestMsgNamesTheOwedWaitExactlyWhenTheStopWouldHold(t *testing.T) {
	note := "; " + fmt.Sprintf(owedSendNote, "buddy wait")
	hint := fmt.Sprintf(owedHint, "buddy wait")
	as := func(t *testing.T, f *fixture, id, cwd string, args ...string) string {
		t.Helper()
		var out, errw string
		var code int
		f.asSession(id, func() { out, errw, code = f.run(t, cwd, "", args...) })
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, errw)
		}
		return out
	}
	claimB := func(t *testing.T, f *fixture) {
		t.Helper()
		as(t, f, "sess-b", f.wtB, "claim", "item", "--desc", "d", "--scope", "pkg")
	}
	ruling := func(t *testing.T, f *fixture) {
		t.Helper()
		as(t, f, "sess-a", f.repo, "msg", "bravo", "GO")
		f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "Bash", ""), "beat")
	}
	cases := []struct {
		name  string
		setup func(t *testing.T, f *fixture)
		to    string // the judged send's target
		codex bool   // the sender runs under Codex (no Stop holds there)
		owed  bool
		// stop: the Stop holds where the send is quiet. Only an open mail
		// row whose verdict is in: the send cannot see whether its block
		// still runs, and this Stop has no list to say (#218).
		stop bool
	}{
		{"a claim, a READY to a live peer, no wait", claimB, "alpha", false, true, false},
		{"a ruling received earlier, a reply sent", func(t *testing.T, f *fixture) { claimB(t, f); ruling(t, f) }, "alpha", false, true, false},
		{"no claim held", func(*testing.T, *fixture) {}, "alpha", false, false, false},
		{"a timer declared first", func(t *testing.T, f *fixture) {
			claimB(t, f)
			as(t, f, "sess-b", f.wtB, "wait", "--until", "2h")
		}, "alpha", false, false, false},
		{"a mail wait declared first", func(t *testing.T, f *fixture) {
			claimB(t, f)
			as(t, f, "sess-b", f.wtB, "wait", "--for-mail", "--until", "2h")
		}, "alpha", false, false, false},
		// A landed mail wait is spent (D-208): owed again, at the Stop. While
		// its row is open its block may not have polled yet, and a send that
		// said to arm made the session replace it, exit 4 (#218): the send is
		// quiet, as for a PENDING wait whose block it cannot see either.
		{"a mail wait that landed, its row open", func(t *testing.T, f *fixture) {
			claimB(t, f)
			as(t, f, "sess-b", f.wtB, "msg", "alpha", "READY")
			as(t, f, "sess-b", f.wtB, "wait", "--for-mail", "--until", "2h")
			ruling(t, f)
		}, "alpha", false, false, true},
		{"a mail wait that landed, its row closed by a check", func(t *testing.T, f *fixture) {
			claimB(t, f)
			as(t, f, "sess-b", f.wtB, "msg", "alpha", "READY")
			as(t, f, "sess-b", f.wtB, "wait", "--for-mail", "--until", "2h")
			ruling(t, f)
			as(t, f, "sess-b", f.wtB, "wait", "check")
		}, "alpha", false, true, false},
		{"a send to itself", claimB, "bravo", false, false, false},
		{"a broadcast, no direct exchange", claimB, "all", false, false, false},
		{"a broadcast after a direct exchange", func(t *testing.T, f *fixture) { claimB(t, f); ruling(t, f) }, "all", false, true, false},
		{"a send to an ended peer", func(t *testing.T, f *fixture) {
			claimB(t, f)
			if _, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "bye"); code != 0 {
				t.Fatal(errw)
			}
		}, "sess-a", false, false, false},
		// Owed by every clause, but Codex's idle is unsupported: no Stop
		// would hold, so the clause would promise what nothing does.
		{"under Codex", claimB, "alpha", true, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			f.initAndHello(t)
			tc.setup(t, f)
			if tc.codex {
				f.env[EnvCodexThread] = "sess-b"
			}
			out := as(t, f, "sess-b", f.wtB, "msg", tc.to, "READY: the item")
			delete(f.env, EnvCodexThread)
			if got := strings.Contains(out, note); got != tc.owed {
				t.Fatalf("clause on msg=%v, want %v:\n%s", got, tc.owed, out)
			}
			if tc.owed && !strings.HasSuffix(out, note+"\n") {
				t.Fatalf("the clause ends the result line, after any wake:\n%s", out)
			}
			if strings.Count(out, "\n") != 1 {
				t.Fatalf("the result is ONE line (D-041):\n%s", out)
			}
			if tc.codex {
				return // a Codex Stop is refused before it judges anything
			}
			sout, errw, code := f.run(t, f.wtB, stopPayload("sess-b", f.wtB, false, ""), "idle")
			if code != 0 {
				t.Fatalf("idle: exit %d: %s", code, errw)
			}
			reason, _ := stopBlock(t, sout)
			if held := strings.Contains(reason, hint); held != (tc.owed || tc.stop) {
				t.Fatalf("Stop held for the line=%v, the send said %v:\n%s", held, tc.owed, reason)
			}
		})
	}
}

// On two ledgers (D-193) the send judges what the Stop judges: owed if either
// owes, silenced by a live wait in either, naming `buddy fleet wait` when only
// the fleet owes, whichever ledger the send itself went to.
func TestMsgOwedWaitOnBothLedgers(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, fe *fleetEnv)
		send  []string
		want  string // "" no clause, else the verb it names
	}{
		{"only the fleet owes, a fleet send", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item")
		}, []string{"fleet", "msg", "orc-1", "READY"}, "buddy fleet wait"},
		{"the home owes, a home send", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg")
		}, []string{"msg", "alpha", "READY"}, "buddy wait"},
		// The fleet send must open the home the Stop opens to see its timer.
		{"the fleet owes, a home timer silences a fleet send", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item")
			fe.as(t, "sess-x", fe.repo, "wait", "--until", "2h")
		}, []string{"fleet", "msg", "orc-1", "READY"}, ""},
		// The home send must open the fleet beside it to see its mail wait.
		{"the home owes, a fleet mail wait silences a home send", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg")
			fe.as(t, "sess-x", fe.repo, "fleet", "wait", "--for-mail", "--until", "2h")
		}, []string{"msg", "alpha", "READY"}, ""},
		// A home send that leaves only the fleet owing names the fleet's verb.
		{"the fleet owes, a home send", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item")
			fe.as(t, "sess-x", fe.repo, "fleet", "msg", "orc-1", "READY")
		}, []string{"msg", "alpha", "hello"}, "buddy fleet wait"},
		{"neither owes", func(*testing.T, *fleetEnv) {}, []string{"fleet", "msg", "orc-1", "READY"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			fe, _ := bothEnv(t)
			if _, errw, code := fe.hook(t, "hello", "sess-x", fe.repo); code != 0 {
				t.Fatal(errw)
			}
			tc.setup(t, fe)
			out, errw, code := fe.as(t, "sess-x", fe.repo, tc.send...)
			if code != 0 {
				t.Fatalf("%v: %d %s", tc.send, code, errw)
			}
			gotNote := strings.Contains(out, "no wait declared")
			if (tc.want != "") != gotNote || (tc.want != "" && !strings.Contains(out, "; "+fmt.Sprintf(owedSendNote, tc.want))) {
				t.Fatalf("want the clause naming %q:\n%s", tc.want, out)
			}
			sout, errw, code := fe.run(t, fe.repo, stopPayload("sess-x", fe.repo, false, ""), "idle")
			if code != 0 {
				t.Fatalf("idle: %d %s", code, errw)
			}
			reason, _ := stopBlock(t, sout)
			if tc.want == "" {
				if strings.Contains(reason, "no wait is declared") {
					t.Fatalf("the send was silent and the Stop held for the line:\n%s", reason)
				}
				return
			}
			if !strings.Contains(reason, fmt.Sprintf(owedHint, tc.want)) {
				t.Fatalf("the send named %q and the Stop did not hold naming it:\n%s", tc.want, reason)
			}
		})
	}
}

// Git's local environment names another repository (Codex code pass). The
// Stop discovers from the filesystem with it unset (D-137); a `buddy fleet
// msg`, which Run never scrubs, and a plain msg with BUDDY_FLEET unset found
// their ledger through it, and judged that one: a timer in repository B
// silenced the clause while the Stop in A held. Not parallel: t.Setenv.
func TestMsgOwedWaitJudgesTheStopsRepositoryNotGitDir(t *testing.T) {
	for _, fleetSend := range []bool{true, false} {
		name := map[bool]string{true: "buddy fleet msg", false: "plain msg"}[fleetSend]
		t.Run(name, func(t *testing.T) {
			fe, _ := bothEnv(t)
			b := newFixture(t).repo // repository B, its own ledger
			if _, errw, code := fe.run(t, b, "", "init"); code != 0 {
				t.Fatal(errw)
			}
			if _, errw, code := fe.hook(t, "hello", "sess-x", fe.repo); code != 0 {
				t.Fatal(errw)
			}
			if _, errw, code := fe.hook(t, "hello", "sess-x", b); code != 0 {
				t.Fatal(errw)
			}
			// B holds a timer for sess-x; A holds none.
			if _, errw, code := fe.as(t, "sess-x", b, "wait", "--until", "2h"); code != 0 {
				t.Fatal(errw)
			}
			want := "buddy wait"
			send := []string{"msg", "sess-x", "note to self"}
			if fleetSend {
				// Only the fleet owes: a fleet claim; the send makes clause 2.
				fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item")
				want, send = "buddy fleet wait", []string{"fleet", "msg", "orc-1", "READY"}
			} else {
				// A owes already: a claim and a READY to alpha. The judged
				// send goes, through GIT_DIR, to B's ledger.
				delete(fe.env, EnvFleet)
				fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg")
				fe.as(t, "sess-x", fe.repo, "msg", "alpha", "READY")
			}
			t.Setenv("GIT_DIR", filepath.Join(b, ".git"))
			t.Setenv("GIT_WORK_TREE", b)
			out, errw, code := fe.as(t, "sess-x", fe.repo, send...)
			if code != 0 {
				t.Fatalf("%v: %d %s", send, code, errw)
			}
			os.Unsetenv("GIT_DIR")
			os.Unsetenv("GIT_WORK_TREE")
			if !strings.Contains(out, "; "+fmt.Sprintf(owedSendNote, want)) {
				t.Fatalf("want the clause naming %q, judged over A as the Stop judges:\n%s", want, out)
			}
			sout, errw, code := fe.run(t, fe.repo, stopPayload("sess-x", fe.repo, false, ""), "idle")
			if code != 0 {
				t.Fatalf("idle: %d %s", code, errw)
			}
			if reason, _ := stopBlock(t, sout); !strings.Contains(reason, fmt.Sprintf(owedHint, want)) {
				t.Fatalf("the Stop in A did not hold naming %q:\n%s", want, reason)
			}
		})
	}
}

// D-263: msg's clause is owedOf's, so a sender whose own job will wake it is
// not told to arm a wait the Stop would not ask for. Control: the same send
// with no job running carries the clause.
func TestMsgOwedClauseSkipsForAJobOfItsOwn(t *testing.T) {
	note := "; " + fmt.Sprintf(owedSendNote, "buddy wait")
	for _, job := range []bool{false, true} {
		f := newFixture(t)
		if _, errw, code := f.run(t, f.repo, "", "init"); code != 0 {
			t.Fatal(errw)
		}
		if _, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "hello", "--label", "alpha"); code != 0 {
			t.Fatal(errw)
		}
		f.asProcess(500, 1, func() {
			if _, errw, code := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "", ""), "hello", "--label", "bravo"); code != 0 {
				t.Fatal(errw)
			}
		})
		f.procs = []procEntry{
			{PID: 500, PPID: 1, Comm: "claude", Born: 1},
			{PID: 30, PPID: 500, Comm: "zsh", Born: f.clock.Add(-time.Minute).UnixMicro()}, // the msg call's own shell
			{PID: 31, PPID: 30, Comm: "buddy", Born: f.clock.UnixMicro()},
		}
		f.self = 31
		if job {
			f.procs = append(f.procs, procEntry{PID: 20, PPID: 500, Comm: "zsh", Born: f.clock.Add(-time.Hour).UnixMicro()})
		}
		var out, errw string
		var code int
		f.asSession("sess-b", func() {
			if _, errw, code = f.run(t, f.wtB, "", "claim", "item", "--desc", "d", "--scope", "pkg"); code != 0 {
				t.Fatal(errw)
			}
			out, errw, code = f.run(t, f.wtB, "", "msg", "alpha", "READY")
		})
		if code != 0 {
			t.Fatalf("msg: exit %d: %s", code, errw)
		}
		if got := strings.Contains(out, note); got == job {
			t.Fatalf("job running=%v: want the clause %v, got:\n%s", job, !job, out)
		}
	}
}

// #194's exception to "if and only if", held so a change of either side is
// seen: the same lane, the same moment, told by msg and not held by a Stop
// whose input lists its running subagent. Control: the Stop with `[]` holds.
func TestMsgOwedClauseCannotSeeASubagent(t *testing.T) {
	for tasks, held := range map[string]bool{"[]": true, "[" + runningSubagent + "]": false} {
		f := newFixture(t)
		f.initAndHello(t)
		f.asSession("sess-b", func() {
			if _, errw, code := f.run(t, f.wtB, "", "claim", "item", "--desc", "d", "--scope", "pkg"); code != 0 {
				t.Fatal(errw)
			}
			out, errw, code := f.run(t, f.wtB, "", "msg", "alpha", "READY")
			if code != 0 || !strings.HasSuffix(out, "; "+fmt.Sprintf(owedSendNote, "buddy wait")+"\n") {
				t.Fatalf("msg: exit %d, want the clause: %s\n%s", code, errw, out)
			}
		})
		out, errw, code := f.run(t, f.wtB, stopPayloadTasks("sess-b", f.wtB, tasks), "idle")
		if code != 0 {
			t.Fatalf("idle: exit %d: %s", code, errw)
		}
		if _, blocked := stopBlock(t, out); blocked != held {
			t.Fatalf("background_tasks %s: held=%v, want %v:\n%s", tasks, blocked, held, out)
		}
	}
}
