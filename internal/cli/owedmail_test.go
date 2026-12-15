package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// D-242: the Stop hook's owed-mail hint. bravo is the session judged, alpha
// its live peer. Each silence has its positive control: the first case, the
// same fixture with every ingredient present, holds the turn.

func TestStopHoldsOnceForOwedMail(t *testing.T) {
	hint := fmt.Sprintf(owedHint, "buddy wait")
	claimB := func(t *testing.T, f *fixture) {
		t.Helper()
		if _, errw, code := f.run(t, f.wtB, "", "claim", "item", "--session", "sess-b", "--desc", "d", "--scope", "pkg"); code != 0 {
			t.Fatal(errw)
		}
	}
	fromA := func(t *testing.T, f *fixture, body string) {
		t.Helper()
		f.asSession("sess-a", func() {
			if _, errw, code := f.run(t, f.repo, "", "msg", "bravo", body); code != 0 {
				t.Fatal(errw)
			}
		})
	}
	// toA is bravo writing to alpha (its READY), then the beat that would
	// follow, so nothing of bravo's own is queued at its Stop.
	toA := func(t *testing.T, f *fixture) {
		t.Helper()
		f.asSession("sess-b", func() {
			if _, errw, code := f.run(t, f.wtB, "", "msg", "alpha", "READY"); code != 0 {
				t.Fatal(errw)
			}
		})
	}
	waitB := func(t *testing.T, f *fixture, args ...string) {
		t.Helper()
		f.asSession("sess-b", func() {
			if _, errw, code := f.run(t, f.wtB, "", append([]string{"wait"}, args...)...); code != 0 {
				t.Fatal(errw)
			}
		})
	}
	cases := []struct {
		name   string
		setup  func(t *testing.T, f *fixture)
		active bool // stop_hook_active
		// want: "" nothing printed; "hint" the hint alone; "mail" the
		// hint between stopLead and the mail; "mail-only" mail, no hint.
		want string
		idle bool // the roster reports bravo idle afterwards
	}{
		// The incident's shape and the positive control for every silence
		// below: a claim, a READY sent, no wait. Held for the hint alone,
		// and the idle mark is written exactly as without it.
		{"claim, a READY sent, no wait", func(t *testing.T, f *fixture) { claimB(t, f); toA(t, f) }, false, "hint", true},
		{"claim, a ruling received and drained, no wait", func(t *testing.T, f *fixture) {
			claimB(t, f)
			fromA(t, f, "GO")
			f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "Bash", ""), "beat")
		}, false, "hint", true},
		// Mail queued at the Stop: ONE document, the line between stopLead
		// and the inbox block, no second step.
		{"claim, mail queued at the Stop", func(t *testing.T, f *fixture) { claimB(t, f); fromA(t, f, "take the router bundle") }, false, "mail", false},
		// Never twice in a row.
		{"already continued once", func(t *testing.T, f *fixture) { claimB(t, f); toA(t, f) }, true, "", true},
		// Any declared wait silences it.
		{"a timer declared", func(t *testing.T, f *fixture) { claimB(t, f); toA(t, f); waitB(t, f, "--until", "2h") }, false, "", true},
		{"a mail wait declared", func(t *testing.T, f *fixture) { claimB(t, f); toA(t, f); waitB(t, f, "--for-mail", "--until", "2h") }, false, "", true},
		// A mail wait that LANDED is spent (D-208): the mail is handed over
		// and the line says to arm another.
		{"a mail wait landed by the mail queued now", func(t *testing.T, f *fixture) {
			claimB(t, f)
			toA(t, f)
			waitB(t, f, "--for-mail", "--until", "2h")
			fromA(t, f, "LANDED")
		}, false, "mail", false},
		{"no claim held", func(t *testing.T, f *fixture) { toA(t, f) }, false, "", true},
		{"no mail exchanged", claimB, false, "", true},
		{"the peer said bye", func(t *testing.T, f *fixture) {
			claimB(t, f)
			toA(t, f)
			if _, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "bye"); code != 0 {
				t.Fatal(errw)
			}
		}, false, "", true},
		{"mail queued but no claim", func(t *testing.T, f *fixture) { fromA(t, f, "hello") }, false, "mail-only", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			f.initAndHello(t)
			tc.setup(t, f)
			out, errw, code := f.run(t, f.wtB, stopPayload("sess-b", f.wtB, tc.active, ""), "idle")
			if code != 0 {
				t.Fatalf("idle: exit %d: %s", code, errw)
			}
			reason, blocked := stopBlock(t, out)
			switch tc.want {
			case "":
				if blocked {
					t.Fatalf("want no hold, got:\n%s", reason)
				}
			case "hint":
				if reason != hint {
					t.Fatalf("want the hint alone as the reason, got:\n%q", reason)
				}
			case "mail":
				i, j := strings.Index(reason, stopLead), strings.Index(reason, hint)
				k := strings.Index(reason, "BUDDY MESSAGES")
				if i != 0 || j != len(stopLead) || k < j+len(hint) {
					t.Fatalf("want stopLead, then the hint, then the inbox block (%d %d %d):\n%s", i, j, k, reason)
				}
			case "mail-only":
				if !strings.HasPrefix(reason, stopLead) || strings.Contains(reason, "no wait is declared") {
					t.Fatalf("want the mail without the hint:\n%s", reason)
				}
			}
			row := sessionRow(t, f, "bravo")
			if got := strings.Contains(row, " idle "); got != tc.idle {
				t.Fatalf("idle on the roster=%v, want %v:\n  %s", got, tc.idle, row)
			}
		})
	}
}

// The hint costs the drain its bytes: the room beatDrain leaves for mail
// shrinks by exactly the line's length, so a held turn's reason stays under
// the budget a Stop without it keeps (D-099, D-224). Two messages are sized
// so their lines fill the room a Stop WITHOUT the hint leaves, to the byte:
// with the hint the second stays queued for the next drain.
func TestOwedHintComesOffTheDrainRoom(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	if _, errw, code := f.run(t, f.wtB, "", "claim", "item", "--session", "sess-b", "--desc", "d", "--scope", "pkg"); code != 0 {
		t.Fatal(errw)
	}
	send := func(body string) {
		f.asSession("sess-a", func() {
			if _, errw, code := f.run(t, f.repo, "", "msg", "bravo", body); code != 0 {
				t.Fatal(errw)
			}
		})
	}
	hint := fmt.Sprintf(owedHint, "buddy wait")
	without := helloBudget - len(stopLead) - len(inboxHeader)
	with := without - len(hint)
	target := min(without, maxDrainBytes) // what boundDrain would also pass
	if target <= with {
		t.Fatalf("no window between the two rooms (%d, %d): the budgets moved; resize this test", with, without)
	}
	body1 := "ONE" + strings.Repeat("x", 4087) // both bodies under the 4096 cap
	send(body1)
	st, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), func() time.Time { return f.clock })
	if err != nil {
		t.Fatal(err)
	}
	q, err := st.Undelivered("sess-b", "bravo")
	st.Close()
	if err != nil || len(q) != 1 {
		t.Fatalf("one queued message, got %d %v", len(q), err)
	}
	line1 := len(inboxLine(q[0], nil, f.clock))
	overhead := line1 - len(body1)
	body2 := "TWO" + strings.Repeat("y", target-line1-overhead-3)
	send(body2)
	out, errw, code := f.run(t, f.wtB, stopPayload("sess-b", f.wtB, false, ""), "idle")
	if code != 0 {
		t.Fatalf("idle: %d %s", code, errw)
	}
	reason, blocked := stopBlock(t, out)
	if !blocked || !strings.Contains(reason, hint) || !strings.Contains(reason, "ONE") {
		t.Fatalf("want the hint and the first message held:\n%.400s", reason)
	}
	if strings.Contains(reason, "TWO") {
		t.Fatalf("the hint's bytes must come off the drain's room: the second message rode along (%d bytes)", len(reason))
	}
	if next, _, _ := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "Bash", ""), "beat"); !strings.Contains(next, "TWO") {
		t.Fatalf("the message that did not fit stays queued for the next drain:\n%.300s", next)
	}
}

// The line's size: 329 bytes as the design (#2050) put it, 433 since D-262
// put the session's own running job first (#185). Pinned because every held
// turn carries it and the drain gives up its bytes (reserve).
func TestOwedHintFitsTheStopBudget(t *testing.T) {
	hint := fmt.Sprintf(owedHint, "buddy fleet wait")
	if n := len(hint); n != 445 {
		t.Fatalf("the fleet's form is %d bytes; it is 433 plus `fleet ` twice (445)", n)
	}
	if n := len(fmt.Sprintf(owedHint, "buddy wait")); n != 433 {
		t.Fatalf("the hint is %d bytes, D-262 says 433", n)
	}
}

// D-262 (#185): what the line says first. In the week measured, the turn
// after 141 of 151 holds on sessions that coordinate nobody was opened by the
// session's own job or subagent, and 53 armed a wait anyway: so "arm
// nothing" for that case comes BEFORE either wait is named, and the line asks
// for ONE wait. And its first sentence is the literal the overhead report
// counts the hold by (scripts/overhead-report.py, HOOK_KINDS wait-owed;
// check-overhead-report.sh greps it in the source, where a comment would
// satisfy it): reworded, every later week's F and V4 would read zero holds.
func TestOwedHintNamesTheRunningJobFirst(t *testing.T) {
	for _, verb := range []string{"buddy wait", "buddy fleet wait"} {
		hint := fmt.Sprintf(owedHint, verb)
		const counted = "no wait is declared, so a reply sent while you rest wakes nothing"
		c := strings.Index(hint, counted)
		job := strings.Index(hint, "A background job or subagent of yours still running will wake you")
		nothing := strings.Index(hint, "arm nothing")
		one := strings.Index(hint, "arm ONE wait")
		mail := strings.Index(hint, "`"+verb+" --for-mail --block` under run_in_background")
		timer := strings.Index(hint, "`"+verb+" --until 2h`")
		if c < 0 || job < c || nothing < job || one < nothing || mail < one || timer < mail {
			t.Fatalf("want the counted sentence, the running job and \"arm nothing\", then ONE wait, the mail wait, the timer (%d %d %d %d %d %d):\n%s",
				c, job, nothing, one, mail, timer, hint)
		}
		if strings.Count(hint, "\n") != 1 || !strings.HasSuffix(hint, "(D-242).\n") {
			t.Fatalf("one line, ending in its decision:\n%q", hint)
		}
	}
}

// #193: the coordinator's form. The first sentence is owedHint's to the byte
// (the overhead report counts by it), nothing in it says a running job needs
// no wait, and it names ONE wait, the mail one: a timer would silence the line
// and leave a lane's READY where it was. Sizes pinned as owedHint's are.
func TestOwedHintCoordinatorFormArmsUnderItsOwnJob(t *testing.T) {
	for verb, size := range map[string]int{"buddy wait": 415, "buddy fleet wait": 421} {
		hint, std := fmt.Sprintf(owedHintCoordinator, verb), fmt.Sprintf(owedHint, verb)
		const counted = "no wait is declared, so a reply sent while you rest wakes nothing."
		c := strings.Index(hint, counted)
		if c < 0 || !strings.HasPrefix(std, hint[:c+len(counted)]) {
			t.Fatalf("the first sentence is owedHint's to the byte:\n%s", hint)
		}
		arm := strings.Index(hint, "arm ONE mail wait now")
		job := strings.Index(hint, "even with a job or subagent of yours still running")
		wait := strings.Index(hint, "`"+verb+" --for-mail --block` under run_in_background")
		if arm < c || job < arm || wait < job {
			t.Fatalf("want the arm, the running job, then the mail wait (%d %d %d):\n%s", arm, job, wait, hint)
		}
		for _, not := range []string{"arm nothing", "will wake you", "--until"} {
			if strings.Contains(hint, not) {
				t.Fatalf("a coordinator is told %q:\n%s", not, hint)
			}
		}
		if strings.Count(hint, "\n") != 1 || !strings.HasSuffix(hint, "(D-242, D-263).\n") {
			t.Fatalf("one line, ending in its decisions:\n%q", hint)
		}
		if len(hint) != size {
			t.Fatalf("the coordinator's form is %d bytes with %q, want %d", len(hint), verb, size)
		}
	}
}

// #193 on both ledgers: the coordination claim in EITHER one picks the form,
// whichever owes, and the verb stays the owing ledger's; and it keeps the line
// with a job of the session's own running (Codex code pass: a guard that read
// the home's claims alone passed every test). Control: the same mail and
// claims with an ordinary slot in its place get owedHint, or with the job
// nothing.
func TestStopBothCoordinatorForm(t *testing.T) {
	for _, tc := range []struct {
		name, slot           string
		slotFleet, fleetOwes bool
		form, verb           string
	}{
		{"coordinates in the fleet, the home owes", "orc-proj", true, false, owedHintCoordinator, "buddy wait"},
		{"coordinates in the home, only the fleet owes", "orc-proj", false, true, owedHintCoordinator, "buddy fleet wait"},
		{"another slot in the fleet, the home owes", "main", true, false, owedHint, "buddy wait"},
		{"another slot in the home, only the fleet owes", "main", false, true, owedHint, "buddy fleet wait"},
	} {
		for _, job := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s,job=%v", tc.name, job), func(t *testing.T) {
				boundedParallel(t)
				fe, _ := bothEnv(t)
				fe.asProcess(500, 1, func() {
					if _, errw, code := fe.hook(t, "hello", "sess-x", fe.repo); code != 0 {
						t.Fatal(errw)
					}
				})
				fe.procs = []procEntry{{PID: 500, PPID: 1, Comm: "claude", Born: 1}}
				if job {
					fe.procs = append(fe.procs, procEntry{PID: 20, PPID: 500, Comm: "zsh", Born: fe.clock.Add(-time.Hour).UnixMicro()})
				}
				in := func(fleet bool, args ...string) {
					t.Helper()
					if fleet {
						args = append([]string{"fleet"}, args...)
					}
					if _, errw, code := fe.as(t, "sess-x", fe.repo, args...); code != 0 {
						t.Fatalf("%v: %s", args, errw)
					}
				}
				in(tc.slotFleet, "claim", tc.slot, "--desc", "d", "--scope", ".buddy/slot/"+tc.slot)
				in(tc.fleetOwes, "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item")
				peer := "alpha"
				if tc.fleetOwes {
					peer = "orc-1"
				}
				in(tc.fleetOwes, "msg", peer, "GO")
				out, errw, code := fe.run(t, fe.repo, stopPayload("sess-x", fe.repo, false, ""), "idle")
				if code != 0 {
					t.Fatalf("idle: %d %s", code, errw)
				}
				want := fmt.Sprintf(tc.form, tc.verb)
				if job && tc.form == owedHint {
					want = ""
				}
				if reason, _ := stopBlock(t, out); reason != want {
					t.Fatalf("want %q, got:\n%q", want, reason)
				}
			})
		}
	}
}

// A session on both ledgers (D-193): owed if either owes, silenced by a live
// wait in either, and the line names `buddy fleet wait` when only the fleet
// owes, since a home mail wait would not wake it for fleet mail.
func TestStopBothOwedMail(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, fe *fleetEnv)
		want  string // "" none, else the verb the hint names
		mail  bool   // mail queued too: stopLead, the hint, then the inbox
		// active is stop_hook_active: never twice in a row, on two ledgers too.
		active bool
	}{
		{"only the fleet owes", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item")
			fe.as(t, "sess-x", fe.repo, "fleet", "msg", "orc-1", "READY")
		}, "buddy fleet wait", false, false},
		{"the home owes", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg")
			fe.as(t, "sess-x", fe.repo, "msg", "alpha", "READY")
		}, "buddy wait", false, false},
		{"the home owes, home mail queued at the Stop", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg")
			fe.as(t, "sess-x", fe.repo, "msg", "alpha", "READY")
			fe.as(t, "sess-a", fe.repo, "msg", "sess-x", "GO on the next item")
		}, "buddy wait", true, false},
		{"the home owes, already continued once", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg")
			fe.as(t, "sess-x", fe.repo, "msg", "alpha", "READY")
		}, "", false, true},
		{"the fleet owes, a home timer silences it", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item")
			fe.as(t, "sess-x", fe.repo, "fleet", "msg", "orc-1", "READY")
			fe.as(t, "sess-x", fe.repo, "wait", "--until", "2h")
		}, "", false, false},
		{"the home owes, a fleet mail wait silences it", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg")
			fe.as(t, "sess-x", fe.repo, "msg", "alpha", "READY")
			fe.as(t, "sess-x", fe.repo, "fleet", "wait", "--for-mail", "--until", "2h")
		}, "", false, false},
		{"neither owes", func(t *testing.T, fe *fleetEnv) {
			fe.as(t, "sess-x", fe.repo, "fleet", "msg", "orc-1", "READY")
		}, "", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			fe, _ := bothEnv(t)
			if _, errw, code := fe.hook(t, "hello", "sess-x", fe.repo); code != 0 {
				t.Fatal(errw)
			}
			tc.setup(t, fe)
			out, errw, code := fe.run(t, fe.repo, stopPayload("sess-x", fe.repo, tc.active, ""), "idle")
			if code != 0 {
				t.Fatalf("idle: %d %s", code, errw)
			}
			reason, blocked := stopBlock(t, out)
			if tc.want == "" {
				if blocked {
					t.Fatalf("want no hold:\n%s", reason)
				}
				return
			}
			want := fmt.Sprintf(owedHint, tc.want)
			if tc.mail {
				if !strings.HasPrefix(reason, stopLead+want) || !strings.Contains(reason, "GO on the next item") {
					t.Fatalf("want stopLead, the hint, then the mail:\n%s", reason)
				}
				return
			}
			if reason != want {
				t.Fatalf("want the hint naming %q:\n%q", tc.want, reason)
			}
		})
	}
}

// stopBoth's room loses the line's bytes too: two home messages sized to fill,
// to the byte, the room a two-ledger Stop WITHOUT the hint leaves; with it the
// second stays queued.
func TestStopBothOwedHintComesOffTheDrainRoom(t *testing.T) {
	boundedParallel(t)
	fe, _ := bothEnv(t)
	if _, errw, code := fe.hook(t, "hello", "sess-x", fe.repo); code != 0 {
		t.Fatal(errw)
	}
	if _, errw, code := fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg"); code != 0 {
		t.Fatal(errw)
	}
	send := func(body string) {
		if _, errw, code := fe.as(t, "sess-a", fe.repo, "msg", "sess-x", body); code != 0 {
			t.Fatal(errw)
		}
	}
	hint := fmt.Sprintf(owedHint, "buddy wait")
	without := helloBudget - len(stopLead) - len(inboxHeader) - fleetLeadMax
	with := without - len(hint)
	target := min(without, maxDrainBytes)
	if target <= with {
		t.Fatalf("no window between the two rooms (%d, %d): the budgets moved; resize this test", with, without)
	}
	body1 := "ONE" + strings.Repeat("x", 4000)
	send(body1)
	st, err := store.Open(filepath.Join(fe.repo, ".git", "buddy.db"), func() time.Time { return fe.clock })
	if err != nil {
		t.Fatal(err)
	}
	q, err := st.Undelivered("sess-x", "")
	st.Close()
	if err != nil || len(q) != 1 {
		t.Fatalf("one queued message, got %d %v", len(q), err)
	}
	line1 := len(inboxLine(q[0], nil, fe.clock))
	body2 := "TWO" + strings.Repeat("y", target-line1-(line1-len(body1))-3)
	send(body2)
	out, errw, code := fe.run(t, fe.repo, stopPayload("sess-x", fe.repo, false, ""), "idle")
	if code != 0 {
		t.Fatalf("idle: %d %s", code, errw)
	}
	reason, blocked := stopBlock(t, out)
	if !blocked || !strings.HasPrefix(reason, stopLead+hint) || !strings.Contains(reason, "ONE") {
		t.Fatalf("want stopLead, the hint and the first message:\n%.500s", reason)
	}
	if strings.Contains(reason, "TWO") {
		t.Fatalf("the hint's bytes must come off stopBoth's room: the second message rode along (%d bytes)", len(reason))
	}
}

// The line is printed over the ledgers whose fence ADMITTED the Stop (Codex
// code pass): a refused ledger's owing never makes it, and a wait anywhere or
// a read error keeps it quiet.
func TestOwedLineCountsOnlyAdmittedLedgers(t *testing.T) {
	home, fleet := fmt.Sprintf(owedHint, "buddy wait"), fmt.Sprintf(owedHint, "buddy fleet wait")
	cases := []struct {
		o          owedState
		hAdm, fAdm bool
		want       string
	}{
		{owedState{home: true}, true, true, home},
		{owedState{fleet: true}, true, true, fleet},
		{owedState{home: true, fleet: true}, true, true, home},
		{owedState{fleet: true}, true, false, ""},                // the fleet refused: its owing does not count
		{owedState{home: true, fleet: true}, false, true, fleet}, // the home refused: the fleet's form
		{owedState{home: true}, false, true, ""},
		{owedState{home: true, quiet: true}, true, true, ""},
		{owedState{}, true, true, ""},
		{owedState{home: true, coordinator: true}, true, true, fmt.Sprintf(owedHintCoordinator, "buddy wait")},
		{owedState{home: true, fleet: true, coordinator: true}, false, true, fmt.Sprintf(owedHintCoordinator, "buddy fleet wait")},
		{owedState{home: true, coordinator: true}, false, true, ""},
		{owedState{home: true, coordinator: true, quiet: true}, true, true, ""},
	}
	for i, tc := range cases {
		if got := tc.o.line(tc.hAdm, tc.fAdm); got != tc.want {
			t.Errorf("case %d %+v admitted(%v,%v): got %q, want %q", i, tc.o, tc.hAdm, tc.fAdm, got, tc.want)
		}
	}
	if (owedState{home: true}).reserve() != len(fleet) || (owedState{}).reserve() != 0 || (owedState{fleet: true, quiet: true}).reserve() != 0 {
		t.Fatal("reserve is the longer form whenever a form can print, else 0")
	}
	// The drain gives up the bytes of the form that prints (#193).
	if n := (owedState{home: true, coordinator: true}).reserve(); n != len(fmt.Sprintf(owedHintCoordinator, "buddy fleet wait")) {
		t.Fatalf("a coordinator's reserve is its own form's length, got %d", n)
	}
}

// End to end: the session's fleet registration is NEWER than the turn the
// Stop reports (a late predecessor's Stop for the fleet; the home admits it),
// and only the fleet owes. The fleet's fence refuses, so nothing holds the
// turn. Control: the same ledgers, a turn after the fleet registration, hold
// it naming `buddy fleet wait`.
func TestStopBothRefusedFleetMakesNoOwedLine(t *testing.T) {
	for _, c := range []struct{ late, mail bool }{{true, false}, {false, false}, {true, true}, {false, true}} {
		late, mail := c.late, c.mail
		t.Run(fmt.Sprintf("late=%v,mail=%v", late, mail), func(t *testing.T) {
			boundedParallel(t)
			fe, _ := bothEnv(t)
			t0 := fe.clock
			delete(fe.env, EnvFleet)
			fe.hook(t, "hello", "sess-x", fe.repo)
			fe.env[EnvFleet] = "inv"
			fe.clock = t0.Add(10 * time.Minute)
			fe.hook(t, "hello", "sess-x", fe.mkdirPlain(t, "lane"))
			fe.clock = fe.clock.Add(time.Minute)
			if _, errw, code := fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item", "--desc", "d", "--scope", ".buddy/slot/item"); code != 0 {
				t.Fatal(errw)
			}
			if _, errw, code := fe.as(t, "sess-x", fe.repo, "fleet", "msg", "orc-1", "READY"); code != 0 {
				t.Fatal(errw)
			}
			if mail {
				// Home mail the home admits holds the turn either way; the
				// line inside its document is the fence's question.
				if _, errw, code := fe.as(t, "sess-a", fe.repo, "msg", "sess-x", "home ruling"); code != 0 {
					t.Fatal(errw)
				}
			}
			turn := fe.clock
			if late {
				turn = t0.Add(5 * time.Minute)
			}
			out, errw, code := fe.run(t, fe.repo, stopTranscript(t, fe, "sess-x", turn), "idle")
			if code != 0 {
				t.Fatalf("idle: %d %s", code, errw)
			}
			reason, blocked := stopBlock(t, out)
			if mail {
				hint := fmt.Sprintf(owedHint, "buddy fleet wait")
				if !strings.Contains(reason, "home ruling") || strings.Contains(reason, hint) == late {
					t.Fatalf("home mail held; the fleet's line only when its fence admits (late=%v):\n%s", late, reason)
				}
				return
			}
			if late && blocked {
				t.Fatalf("the fleet refused this Stop, so its owing must not hold the turn:\n%s", reason)
			}
			if !late && reason != fmt.Sprintf(owedHint, "buddy fleet wait") {
				t.Fatalf("control: an admitted fleet that owes holds the turn naming `buddy fleet wait`:\n%q", reason)
			}
		})
	}
}

// One ledger: a Stop whose fence refuses it (a turn that ended before this
// incarnation registered: a late predecessor's Stop) prints no line, however
// the incarnation owes. Control: the same ledger, a turn after it registered.
func TestStopRefusedFenceMakesNoOwedLine(t *testing.T) {
	for _, late := range []bool{true, false} {
		t.Run(fmt.Sprintf("late=%v", late), func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			t0 := f.clock
			f.clock = t0.Add(10 * time.Minute)
			f.initAndHello(t)
			f.clock = f.clock.Add(time.Minute)
			if _, errw, code := f.run(t, f.wtB, "", "claim", "item", "--session", "sess-b", "--desc", "d", "--scope", "pkg"); code != 0 {
				t.Fatal(errw)
			}
			f.asSession("sess-b", func() {
				if _, errw, code := f.run(t, f.wtB, "", "msg", "alpha", "READY"); code != 0 {
					t.Fatal(errw)
				}
			})
			turn := f.clock
			if late {
				turn = t0.Add(5 * time.Minute)
			}
			tr := filepath.Join(t.TempDir(), "b.jsonl")
			writeLines(t, tr, userRecord(turn.Add(-time.Second), false), reply(turn, 1000))
			b, _ := json.Marshal(map[string]any{"session_id": "sess-b", "cwd": f.wtB, "hook_event_name": "Stop", "transcript_path": tr})
			out, errw, code := f.run(t, f.wtB, string(b), "idle")
			if code != 0 {
				t.Fatalf("idle: %d %s", code, errw)
			}
			reason, blocked := stopBlock(t, out)
			if late && blocked {
				t.Fatalf("the fence refused this Stop: no line:\n%s", reason)
			}
			if !late && reason != fmt.Sprintf(owedHint, "buddy wait") {
				t.Fatalf("control: an admitted Stop that owes holds the turn:\n%q", reason)
			}
		})
	}
}

// stopBoth's fallback (the fleet's transaction never began: its write lock
// held past busy_timeout) keeps the line it read over BOTH ledgers: a pending
// fleet mail wait silences the home's owing. Control: no fleet wait, the
// fallback holds the turn for the home's owing. Each case waits out the
// fleet's 5 s busy_timeout.
func TestStopBothContendedFleetKeepsTheTwoLedgerLine(t *testing.T) {
	for _, fleetWait := range []bool{true, false} {
		t.Run(fmt.Sprintf("fleetWait=%v", fleetWait), func(t *testing.T) {
			boundedParallel(t)
			fe, _ := bothEnv(t)
			fe.hook(t, "hello", "sess-x", fe.repo)
			fe.clock = fe.clock.Add(time.Minute)
			if _, errw, code := fe.as(t, "sess-x", fe.repo, "claim", "item", "--desc", "d", "--scope", "pkg"); code != 0 {
				t.Fatal(errw)
			}
			if _, errw, code := fe.as(t, "sess-x", fe.repo, "msg", "alpha", "READY"); code != 0 {
				t.Fatal(errw)
			}
			if fleetWait {
				if _, errw, code := fe.as(t, "sess-x", fe.repo, "fleet", "wait", "--for-mail", "--until", "2h"); code != 0 {
					t.Fatal(errw)
				}
			}
			var out bytes.Buffer
			env := Env{Stdout: &out, Stderr: io.Discard, Cwd: fe.repo, Now: func() time.Time { return fe.clock },
				Getenv: func(k string) string { return fe.env[k] }}
			home, _, err := openRepo(fe.repo, env)
			if err != nil {
				t.Fatal(err)
			}
			defer home.Close()
			fst, frc, err := openFleetLedger(env)
			if err != nil {
				t.Fatal(err)
			}
			fb := &fleetBeside{st: fst, rc: frc}
			defer fb.close()
			release := holdWriteLock(t, filepath.Join(fe.home, ".buddy", "fleets", "inv", "buddy.db"))
			defer release()
			if err := stopBoth(home, fb, hookInput{SessionID: "sess-x", Cwd: fe.repo}, env, fe.clock, fe.clock); err != nil {
				t.Fatal(err)
			}
			reason, blocked := stopBlock(t, out.String())
			if fleetWait && blocked {
				t.Fatalf("a pending fleet mail wait silences the line, in the fallback too:\n%s", reason)
			}
			if !fleetWait && reason != fmt.Sprintf(owedHint, "buddy wait") {
				t.Fatalf("control: the fallback holds the turn for the home's owing:\n%q", reason)
			}
		})
	}
}

// D-263 (#186, amending D-242): the owed-wait line is skipped only when the
// sample of bravo's OWN registered harness process (pid 500) positively names
// a shell at least jobMinAge old, and never for a holder of the coordination
// claim. The first case is the positive control for every skip and for every
// arm that keeps the hold: the same fixture, no job running, holds.
func TestStopSkipsTheOwedLineOnlyForAJobOfItsOwn(t *testing.T) {
	hint := fmt.Sprintf(owedHint, "buddy wait")
	const unbound = "no harness process registered: held" // bravo's hello registers none
	cases := []struct {
		name string
		// table is the process table beyond the anchor and this hook's own
		// chain (pid 30 a shell five minutes old, pid 31 the hook's buddy),
		// given the fixture's clock.
		table func(now time.Time) []procEntry
		setup func(t *testing.T, f *fixture)
		held  bool
	}{
		{"no job running: held", nil, nil, true},
		{"its own background job, five minutes old: skipped", func(now time.Time) []procEntry {
			return []procEntry{{PID: 20, PPID: 500, Comm: "zsh", Born: now.Add(-5 * time.Minute).UnixMicro()}}
		}, nil, false},
		// Literal ages, not jobMinAge's: a test computed from the constant
		// moves with it (a mutant setting it to 0 survived that way).
		{"its own job exactly 1 s old: skipped", func(now time.Time) []procEntry {
			return []procEntry{{PID: 20, PPID: 500, Comm: "/bin/bash", Born: now.Add(-time.Second).UnixMicro()}}
		}, nil, false},
		// A sibling hook or the status line: a shell under the same process,
		// milliseconds old.
		{"a shell 999 ms old: held", func(now time.Time) []procEntry {
			return []procEntry{{PID: 20, PPID: 500, Comm: "sh", Born: now.Add(-999 * time.Millisecond).UnixMicro()}}
		}, nil, true},
		{"another process's old shell: held", func(now time.Time) []procEntry {
			return []procEntry{{PID: 40, PPID: 999, Comm: "zsh", Born: now.Add(-time.Hour).UnixMicro()}}
		}, nil, true},
		// A subagent runs inside the harness; what it leaves under the
		// process is no shell, and a shell's own child is not a direct one.
		{"only non-shell children and a grandchild shell: held", func(now time.Time) []procEntry {
			old := now.Add(-time.Hour).UnixMicro()
			return []procEntry{{PID: 12, PPID: 500, Comm: "gopls", Born: old}, {PID: 13, PPID: 12, Comm: "zsh", Born: old}}
		}, nil, true},
		{"the anchor's pid reused by another process: held", func(now time.Time) []procEntry {
			return []procEntry{{PID: 20, PPID: 500, Comm: "zsh", Born: now.Add(-time.Hour).UnixMicro()}}
		}, func(t *testing.T, f *fixture) { f.procs[0].Born = 2 }, true},
		{"its harness process gone: held", func(now time.Time) []procEntry {
			return []procEntry{{PID: 20, PPID: 500, Comm: "zsh", Born: now.Add(-time.Hour).UnixMicro()}}
		}, func(t *testing.T, f *fixture) { f.kill(500) }, true},
		{unbound, func(now time.Time) []procEntry {
			return []procEntry{{PID: 20, PPID: 500, Comm: "zsh", Born: now.Add(-time.Hour).UnixMicro()}}
		}, nil, true},
		{"a coordinator with no job: held", nil, func(t *testing.T, f *fixture) {
			if _, errw, code := f.run(t, f.wtB, "", "claim", "orc-proj", "--session", "sess-b", "--desc", "d", "--scope", ".buddy/slot/orc-proj"); code != 0 {
				t.Fatal(errw)
			}
		}, true},
		{"a coordinator with its own job: held", func(now time.Time) []procEntry {
			return []procEntry{{PID: 20, PPID: 500, Comm: "zsh", Born: now.Add(-time.Hour).UnixMicro()}}
		}, func(t *testing.T, f *fixture) {
			if _, errw, code := f.run(t, f.wtB, "", "claim", "orc-proj", "--session", "sess-b", "--desc", "d", "--scope", ".buddy/slot/orc-proj"); code != 0 {
				t.Fatal(errw)
			}
		}, true},
		// The same slot in another case (Codex code pass): store.Fold.
		{"a coordinator whose slot is spelled in upper case: held", func(now time.Time) []procEntry {
			return []procEntry{{PID: 20, PPID: 500, Comm: "zsh", Born: now.Add(-time.Hour).UnixMicro()}}
		}, func(t *testing.T, f *fixture) {
			if _, errw, code := f.run(t, f.wtB, "", "claim", "orc-proj", "--session", "sess-b", "--desc", "d", "--scope", ".buddy/slot/ORC-proj"); code != 0 {
				t.Fatal(errw)
			}
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			f := newFixture(t)
			if _, errw, code := f.run(t, f.repo, "", "init"); code != 0 {
				t.Fatal(errw)
			}
			if _, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "hello", "--label", "alpha"); code != 0 {
				t.Fatal(errw)
			}
			helloB := func() {
				if _, errw, code := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "", ""), "hello", "--label", "bravo"); code != 0 {
					t.Fatal(errw)
				}
			}
			if tc.name == unbound {
				helloB()
			} else {
				f.asProcess(500, 1, helloB)
			}
			if _, errw, code := f.run(t, f.wtB, "", "claim", "item", "--session", "sess-b", "--desc", "d", "--scope", "pkg"); code != 0 {
				t.Fatal(errw)
			}
			f.asSession("sess-b", func() {
				if _, errw, code := f.run(t, f.wtB, "", "msg", "alpha", "READY"); code != 0 {
					t.Fatal(errw)
				}
			})
			f.procs = []procEntry{
				{PID: 500, PPID: 1, Comm: "claude", Born: 1},
				{PID: 30, PPID: 500, Comm: "zsh", Born: f.clock.Add(-5 * time.Minute).UnixMicro()},
				{PID: 31, PPID: 30, Comm: "buddy", Born: f.clock.UnixMicro()},
			}
			f.self = 31
			if tc.table != nil {
				f.procs = append(f.procs, tc.table(f.clock)...)
			}
			if tc.setup != nil {
				tc.setup(t, f)
			}
			out, errw, code := f.run(t, f.wtB, stopPayload("sess-b", f.wtB, false, ""), "idle")
			if code != 0 {
				t.Fatalf("idle: exit %d: %s", code, errw)
			}
			reason, blocked := stopBlock(t, out)
			want := hint
			if strings.HasPrefix(tc.name, "a coordinator") {
				want = fmt.Sprintf(owedHintCoordinator, "buddy wait") // #193
			}
			if tc.held && reason != want {
				t.Fatalf("want the hint alone as the reason, got blocked=%v:\n%q", blocked, reason)
			}
			if !tc.held && blocked {
				t.Fatalf("want no hold, got:\n%s", reason)
			}
			// --all: the roster hides a session whose registered processes
			// are all gone (the "gone" arm).
			all, _, _ := f.run(t, f.repo, "", "sessions", "--all")
			var row string
			for _, ln := range strings.Split(all, "\n") {
				if fs := strings.Fields(ln); len(fs) > 1 && fs[1] == "bravo" {
					row = ln
				}
			}
			if !strings.Contains(row, " idle ") {
				t.Fatalf("the idle mark is written either way:\n%s", all)
			}
		})
	}
}

// A process table this platform cannot read is "cannot say", never "no job":
// the hold stays. Control: the same ledger and table, read, skips.
func TestJobWillWakeNeedsAReadTable(t *testing.T) {
	f := newFixture(t)
	f.initAndHello(t)
	f.asProcess(500, 1, func() {
		if _, errw, code := f.run(t, f.repo, hookJSON("sess-c", f.repo, "", ""), "hello", "--label", "charlie"); code != 0 {
			t.Fatal(errw)
		}
	})
	st, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), func() time.Time { return f.clock })
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	table := []procEntry{{PID: 500, PPID: 1, Comm: "claude", Born: 1}, {PID: 20, PPID: 500, Comm: "zsh", Born: f.clock.Add(-time.Hour).UnixMicro()}}
	env := func(read bool) Env {
		return Env{Now: func() time.Time { return f.clock }, ProcAlive: func(store.ProcRef) bool { return true },
			ProcTable: func() ([]procEntry, int, bool) { return table, 0, read }}
	}
	if !jobWillWake(env(true), "sess-c", st) {
		t.Fatal("control: a read table naming its own old shell must say the job will wake it")
	}
	if jobWillWake(env(false), "sess-c", st) {
		t.Fatal("an unread table must keep the hold")
	}
	// A session the ledger does not know is not one whose job was seen,
	// whatever the table holds (owedOf never asks for one: it owes nothing).
	if jobWillWake(env(true), "sess-nobody", st) {
		t.Fatal("an unknown session must keep the hold")
	}

	// The coordination claim held only in the OTHER ledger (a fleet beside
	// the home) makes it a coordinator too (Codex code pass, D-263). Control:
	// that ledger read before the claim exists does not.
	g := newFixture(t)
	if _, errw, code := g.run(t, g.repo, "", "init"); code != 0 {
		t.Fatal(errw)
	}
	if _, errw, code := g.run(t, g.repo, hookJSON("sess-c", g.repo, "", ""), "hello", "--label", "charlie"); code != 0 {
		t.Fatal(errw)
	}
	other, err := store.Open(filepath.Join(g.repo, ".git", "buddy.db"), func() time.Time { return g.clock })
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if coordinates("sess-c", st, other) || coordinates("sess-c", st, nil) {
		t.Fatal("control: no coordination claim in either ledger")
	}
	if _, errw, code := g.run(t, g.repo, "", "claim", "orc-proj", "--session", "sess-c", "--desc", "d", "--scope", ".buddy/slot/orc-proj"); code != 0 {
		t.Fatal(errw)
	}
	if !coordinates("sess-c", st, other) {
		t.Fatal("a coordination claim in the other ledger makes the session a coordinator")
	}

	// A claim list that cannot be read counts as holding the claim: the
	// answer that keeps the line. Control: the same ledger open answers no.
	if holdsCoordination(st, "sess-c") {
		t.Fatal("control: charlie holds no coordination claim in the home ledger")
	}
	closed, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), func() time.Time { return f.clock })
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	if !holdsCoordination(closed, "sess-c") {
		t.Fatal("an unreadable claim list must count as holding the coordination claim")
	}
}
