package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// runBlocking runs one command as sid with a Sleep seam: each pause advances
// the fixture clock by step and then calls between(n), n counting pauses from
// 1, which plays the world moving on while the block sleeps. A block that
// sleeps past maxPauses fails the test rather than hanging it.
func (b *batchFx) runBlocking(t *testing.T, sid string, step time.Duration, between func(n int), args ...string) (out string, code int) {
	t.Helper()
	const maxPauses = 50
	var stdout, stderr bytes.Buffer
	pauses := 0
	b.asSession(sid, func() {
		code = Run(args, Env{
			Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Cwd: b.cwdOf(sid),
			Now:    func() time.Time { return b.clock },
			Getenv: func(k string) string { return b.env[k] },
			Sleep: func(d time.Duration) {
				if d != waitBlockPoll {
					t.Errorf("slept %s, want the poll %s", d, waitBlockPoll)
				}
				pauses++
				if pauses > maxPauses {
					t.Fatalf("still blocking after %d pauses:\n%s", maxPauses, stdout.String())
				}
				b.clock = b.clock.Add(step)
				prev := b.env[EnvClaudeSession]
				between(pauses)
				b.env[EnvClaudeSession] = prev
			},
		})
	})
	return stdout.String() + stderr.String(), code
}

// D-095: `wait --on <slug> --block` declares, re-reads, and exits with the
// verdict, printing the line `wait check` prints.
func TestWaitBlockExitsWithTheVerdict(t *testing.T) {
	boundedParallel(t)
	for _, tc := range []struct {
		name  string
		args  []string
		act   func(t *testing.T, b *batchFx, n int)
		code  int
		first string // the verdict line begins so
	}{
		{name: "released with an outcome: LANDED, exit 0", args: []string{"--until", "1h"},
			act: func(t *testing.T, b *batchFx, n int) {
				if n == 3 {
					b.ok(t, "sess-a", "release", "herm", "--outcome", "pass")
				}
			}, code: blockLanded, first: `LANDED: claim "herm" released`},
		{name: "handed to the waiter: LANDED, exit 0", args: []string{"--until", "1h"},
			act: func(t *testing.T, b *batchFx, n int) {
				if n == 2 {
					b.ok(t, "sess-a", "release", "herm", "--to", "charlie")
				}
			}, code: blockLanded, first: `LANDED: claim "herm" (handed to charlie`},
		{name: "the holder said bye: settled like a check, LANDED", args: []string{"--until", "1h"},
			act: func(t *testing.T, b *batchFx, n int) {
				if n == 2 {
					if _, errw, code := b.run(t, b.repo, hookJSON("sess-a", b.repo, "", ""), "bye"); code != 0 {
						t.Fatalf("bye: %s", errw)
					}
				}
			}, code: blockLanded, first: `LANDED: claim "herm" orphaned`},
		{name: "nothing happens: EXPIRED, exit 3", args: []string{"--until", "2m"},
			act: func(*testing.T, *batchFx, int) {}, code: blockExpired, first: "EXPIRED: the deadline passed"},
		{name: "cleared: exit 4", args: []string{"--until", "1h"},
			act: func(t *testing.T, b *batchFx, n int) {
				if n == 2 {
					b.ok(t, "sess-c", "wait", "clear")
				}
			}, code: blockCleared, first: "CLEARED: the wait was withdrawn"},
		{name: "replaced by a newer declaration: exit 4", args: []string{"--until", "1h"},
			act: func(t *testing.T, b *batchFx, n int) {
				if n == 2 {
					b.ok(t, "sess-c", "wait", "--on", "herm", "--until", "2h")
				}
			}, code: blockCleared, first: "REPLACED: a newer declaration"},
		{name: "the session ended: exit 5", args: []string{"--until", "1h"},
			act: func(t *testing.T, b *batchFx, n int) {
				if n == 2 {
					if _, errw, code := b.run(t, b.wtC, hookJSON("sess-c", b.wtC, "", ""), "bye"); code != 0 {
						t.Fatalf("bye: %s", errw)
					}
				}
			}, code: blockEnded, first: "ENDED: session charlie ended"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBatchFx(t)
			b.form(t)
			args := append([]string{"wait", "--on", "herm", "--block"}, tc.args...)
			out, code := b.runBlocking(t, "sess-c", time.Minute, func(n int) { tc.act(t, b, n) }, args...)
			if code != tc.code {
				t.Fatalf("exit %d, want %d:\n%s", code, tc.code, out)
			}
			if !strings.HasPrefix(out, `WAITING on claim "herm"`) || !strings.Contains(out, "\nBLOCKING until it lands") {
				t.Fatalf("the declaration prints as today, then says it blocks:\n%s", out)
			}
			if !strings.Contains(out, "\n"+tc.first) {
				t.Fatalf("want a verdict line beginning %q:\n%s", tc.first, out)
			}
			// Not a keep-alive check: the block never bumped the counters.
			st, _, err := openRepo(b.repo, Env{Getenv: func(string) string { return "" }})
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if w, ok, _ := st.WaitOf("sess-c"); ok && w.Checks != 0 {
				t.Fatalf("a block's reads must not count as checks: %d", w.Checks)
			}
			// A verdict it printed is closed, as a check closes it.
			if tc.code == blockLanded || tc.code == blockExpired {
				if w, _, _ := st.WaitOf("sess-c"); w.IsOpen() {
					t.Fatalf("the verdict was written, so the row closes: %+v", w)
				}
			}
		})
	}
}

// An expired READY wait is declared again unasked (the core skill's lane step
// 3), so its line must not say to ask, in `wait check` and at --block's exit
// alike; every other wait's line still does. Each READY case stands beside
// the same wait without --ready. A READY with no commit is the documented note
// (#202): the rider still working beside it is the same wait, its note aside.
func TestExpiredSaysAskExceptOfAReadyWait(t *testing.T) {
	boundedParallel(t)
	const (
		ask   = "(schedule no further check), and ask before waiting longer"
		again = "(schedule no further check), and declare --ready again on what is still open, without asking"
		noted = "(schedule no further check), and declare it again, with its READY note, on what is still open, without asking"
		ready = "READY: notes/q3.md draft 2"
	)
	for _, tc := range []struct {
		name  string
		args  []string
		tail  string
		close bool   // the run closes once a check has closed the wait EXPIRED
		open  string // what that check said, the run still open
	}{
		{name: "ready", args: []string{"--on", "herm", "--ready", "HEAD"}, tail: again},
		{name: "a claim wait", args: []string{"--on", "herm"}, tail: ask},
		{name: "a mail wait", args: []string{"--for-mail"}, tail: ask},
		{name: "ready, its run closed since", args: []string{"--on", "herm", "--ready", "HEAD"}, tail: ask, close: true, open: again},
		{name: "ready by its note", args: []string{"--on", "herm", "--note", ready}, tail: noted},
		{name: "ready by its note, its run closed since", args: []string{"--on", "herm", "--note", ready}, tail: ask, close: true, open: noted},
		{name: "ready at a commit, with the note too", args: []string{"--on", "herm", "--ready", "HEAD", "--note", ready}, tail: again},
		{name: "a rider not done yet", args: []string{"--on", "herm", "--note", "done in 10"}, tail: ask},
		{name: "a note that only speaks of READY", args: []string{"--on", "herm", "--note", "not READY: two sections left"}, tail: ask},
		{name: "a note with the word and no colon", args: []string{"--on", "herm", "--note", "READY soon"}, tail: ask},
		{name: "a timer with the note", args: []string{"--note", ready}, tail: ask},
		{name: "a mail wait with the note", args: []string{"--for-mail", "--note", ready}, tail: ask},
	} {
		args := append([]string{"wait", "--until", "2m"}, tc.args...)
		verdict := func(t *testing.T, out string) {
			t.Helper()
			for _, l := range lines(out) {
				if strings.HasPrefix(l, "EXPIRED: ") {
					if !strings.HasSuffix(l, tc.tail) {
						t.Fatalf("got  %q\nwant it to end %q", l, tc.tail)
					}
					return
				}
			}
			t.Fatalf("no EXPIRED line:\n%s", out)
		}
		if !tc.close { // a check says a wait's verdict once, so it never sees the run close later
			t.Run("check/"+tc.name, func(t *testing.T) {
				b := newBatchFx(t)
				b.form(t)
				b.ok(t, "sess-c", args...)
				b.clock = b.clock.Add(3 * time.Minute)
				verdict(t, b.ok(t, "sess-c", "wait", "check"))
			})
		}
		if tc.args[0] == "--note" {
			continue // a timer: --block refuses one
		}
		t.Run("block/"+tc.name, func(t *testing.T) {
			b := newBatchFx(t)
			b.form(t)
			out, code := b.runBlocking(t, "sess-c", time.Minute, func(n int) {
				if tc.close && n == 2 {
					got := b.ok(t, "sess-c", "wait", "check")
					if !strings.Contains(got, tc.open+"\n") { // the control: while it was open
						t.Fatalf("the check, the run still open:\n%s", got)
					}
					b.ok(t, "sess-a", "release", "herm")
				}
			}, append(args[:len(args):len(args)], "--block")...)
			if code != blockExpired {
				t.Fatalf("exit %d, want %d:\n%s", code, blockExpired, out)
			}
			verdict(t, out)
		})
	}
}

// A timer never lands, so --block on one is refused before anything is
// written; the control is the same timer declared without --block.
func TestWaitBlockRefusesATimer(t *testing.T) {
	boundedParallel(t)
	b := newBatchFx(t)
	errw := b.refused(t, "sess-c", "a blocked timer is a sleep", "wait", "--until", "1h", "--block")
	// On the LAST line, the reason: the usage block above it names every flag
	// already, and nine refusals surveyed did not get that read (#198).
	lines := strings.Split(strings.TrimSpace(errw), "\n")
	last := lines[len(lines)-1]
	for _, w := range []string{"refused: ", "add --for-mail to rest for a message", "--on <slug> to wait for a claim", "nothing was recorded"} {
		if !strings.Contains(last, w) {
			t.Fatalf("the refusal's last line does not say %q:\n%s", w, errw)
		}
	}
	st, _, err := openRepo(b.repo, Env{Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, ok, _ := st.WaitOf("sess-c"); ok {
		t.Fatal("a refused --block wrote a wait")
	}
	b.ok(t, "sess-c", "wait", "--until", "1h")
	if w, ok, _ := st.WaitOf("sess-c"); !ok || len(w.Targets) != 0 {
		t.Fatalf("control: the timer declares without --block: %+v %v", w, ok)
	}
}
