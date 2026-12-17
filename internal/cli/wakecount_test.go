package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// #218 Do 3: one mail wait at a time. A coordinator pays a whole turn for
// every notice, and a second `wait --for-mail` declared while a block runs
// ends that block with exit 4: a notice that brings nothing. These pin the
// behaviour that makes a re-arm cost a wake, and that nothing buddy prints or
// teaches asks for one while a block can still be running. The Stop's
// owed-mail line has its own rows (TestStopReadsBackgroundTasksForAMailWait,
// TestStopDeadMailWaitThenTheJobSample); msg's clause and the skill's rule are
// here.

// Today's behaviour, and the reason the rule exists: a second mail wait
// declared by the same session replaces the first, and the first's block
// exits 4 (REPLACED). The control beside it: mail landing the same block
// exits 0, so exit 4 is the re-declaration's and not the fixture's.
func TestSecondMailWaitReplacesTheRunningBlock(t *testing.T) {
	boundedParallel(t)
	for _, tc := range []struct {
		name  string
		act   func(t *testing.T, b *batchFx)
		code  int
		first string
	}{
		{"mail lands it: exit 0 (control)", func(t *testing.T, b *batchFx) {
			b.ok(t, "sess-a", "msg", "charlie", "READY")
		}, blockLanded, "MAIL: #"},
		{"a second mail wait declared: exit 4", func(t *testing.T, b *batchFx) {
			b.ok(t, "sess-c", "wait", "--for-mail", "--until", "2h")
		}, blockCleared, "REPLACED: a newer declaration"},
		{"the fleet's spelling of the rule's re-arm is the same declaration: exit 4", func(t *testing.T, b *batchFx) {
			b.ok(t, "sess-c", "wait", "--for-mail", "--until", "30m", "--note", "re-armed")
		}, blockCleared, "REPLACED: a newer declaration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBatchFx(t)
			out, code := b.runBlocking(t, "sess-c", time.Minute, func(n int) {
				if n == 2 {
					tc.act(t, b)
				}
			}, "wait", "--for-mail", "--block", "--until", "1h")
			if code != tc.code {
				t.Fatalf("exit %d, want %d:\n%s", code, tc.code, out)
			}
			if !strings.Contains(out, "\n"+tc.first) {
				t.Fatalf("want a verdict line beginning %q:\n%s", tc.first, out)
			}
		})
	}
}

// msg's owed clause never asks for a mail wait while the session's mail wait
// row is still open. A coordinator drains its mail inside a turn (the wait
// LANDS at once, its block sees that only at its next poll) and answers a
// lane in the same turn: the clause said "no wait declared ... run `buddy
// wait --for-mail --block`", and the re-declaration exited the running block
// 4 (#218; the Stop's half was D-276's). msg cannot see the block, so an open
// row silences it whatever its verdict, and the Stop judges again.
//
// Each quiet row stands beside the row that tells: no wait at all, and the
// same landed wait once a check has closed it (its block's own poll does the
// same), so "quiet" is the open row's and not a clause that never prints.
func TestMsgNeverAsksASecondMailWaitWhileOneIsOpen(t *testing.T) {
	for _, tc := range []struct {
		name        string
		coordinator bool
		wait        bool // bravo declares `wait --for-mail --until 2h`
		land        bool // alpha replies and bravo drains it: LANDED, row open
		check       bool // then `wait check` closes the landed row
		expire      bool // no mail; the clock passes the deadline: EXPIRED, row open
		told        bool
	}{
		{"a coordinator, no wait: told (control)", true, false, false, false, false, true},
		{"a coordinator, a pending mail wait: quiet", true, true, false, false, false, false},
		{"a coordinator, the wait landed, its row open: quiet", true, true, true, false, false, false},
		{"a coordinator, the landed row closed by a check: told", true, true, true, true, false, true},
		// Only LANDED: an expired row left open by a wait with no block is a
		// session nothing will wake (Codex code pass).
		{"a coordinator, the wait expired, its row open: told", true, true, false, false, true, true},
		{"a lane, no wait: told (control)", false, false, false, false, false, true},
		{"a lane, the wait landed, its row open: quiet", false, true, true, false, false, false},
		{"a lane, the landed row closed by a check: told", false, true, true, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
			// No job of bravo's: a lane with one is silenced by the sample,
			// which is not the question here.
			f.procs = []procEntry{{PID: 500, PPID: 1, Comm: "claude", Born: 1}}
			slug, scope := "item", "pkg"
			if tc.coordinator {
				slug, scope = "orc-proj", ".buddy/slot/orc-proj"
			}
			f.asSession("sess-b", func() {
				if _, errw, code := f.run(t, f.wtB, "", "claim", slug, "--desc", "d", "--scope", scope); code != 0 {
					t.Fatal(errw)
				}
				if _, errw, code := f.run(t, f.wtB, "", "msg", "alpha", "GO"); code != 0 {
					t.Fatal(errw)
				}
				if tc.wait {
					if _, errw, code := f.run(t, f.wtB, "", "wait", "--for-mail", "--until", "2h"); code != 0 {
						t.Fatal(errw)
					}
				}
			})
			if tc.land {
				landMailWait(t, f)
			}
			if tc.expire {
				f.clock = f.clock.Add(3 * time.Hour)
			}
			if tc.check {
				f.asSession("sess-b", func() {
					out, errw, _ := f.run(t, f.wtB, "", "wait", "check")
					if !strings.HasPrefix(out, "MAIL: #") {
						t.Fatalf("want the check to read the mail and close the row:\n%s%s", out, errw)
					}
					who, _, _ := f.run(t, f.wtB, "", "who", "sess-b")
					if strings.Contains(who, "LANDED: mail #") {
						t.Fatalf("the check left the landed row open:\n%s", who)
					}
				})
			}
			var out, errw string
			var code int
			f.asSession("sess-b", func() {
				out, errw, code = f.run(t, f.wtB, "", "msg", "alpha", "the answer")
			})
			if code != 0 {
				t.Fatalf("msg: exit %d: %s", code, errw)
			}
			want := fmt.Sprintf(owedSendNote, "buddy wait")
			if tc.coordinator {
				want = fmt.Sprintf(owedSendNoteCoordinator, "buddy wait")
			}
			if tc.told && !strings.HasSuffix(out, "; "+want+"\n") {
				t.Fatalf("want the clause %q, got:\n%s", want, out)
			}
			if !tc.told && strings.Contains(out, "no wait declared") {
				t.Fatalf("asked for a second mail wait while one is open:\n%s", out)
			}
		})
	}
}

// The rule as the fleet skill teaches it: arm the mail wait only when none of
// yours can still be running, and never a second launch script beside one.
// Read whole (fleetSkill), so a rule moved to a reference file still counts;
// each sentence is the one a coordinator acts on.
func TestFleetSkillArmsOneMailWaitAtATime(t *testing.T) {
	body := strings.Join(strings.Fields(fleetSkill(readSkills(t))), " ")
	for _, want := range []string{
		"rest on ONE mail wait",
		"arm `buddy wait --for-mail --block` only in the turn its own exit opened, when no block of yours runs",
		"A WAITING row reading LANDED is a block still exiting: its notice is your next turn.",
		"rest on your one mail wait",
		"Never a second copy of the script while one runs.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the fleet skill no longer says %q (#218: a second mail wait ends the first with exit 4, a wake for nothing)", want)
		}
	}
}
