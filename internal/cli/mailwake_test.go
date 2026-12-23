package cli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// D-249 (issue #169): a send that the recipient's RUNNING mail block exits on
// names no wake; every other send's line is today's. charlie (sess-c) is the
// recipient, quiet at its prompt with one live harness process and its
// socket, so the address arm is armed in every row; alpha (sess-a) sends.

// quietC registers charlie's harness process 500, its socket, and an idle
// report: wakeAddr's three conditions, the positive control's ground.
func quietC(t *testing.T, b *batchFx) {
	t.Helper()
	b.sockDir = shortSockDir(t)
	b.asProcess(500, 7, func() {
		if _, errw, code := b.run(t, b.wtC, hookJSON("sess-c", b.wtC, "Bash", ""), "beat"); code != 0 {
			t.Fatalf("beat: %s", errw)
		}
	})
	listenSock(t, b.sockDir, 500)
	if _, errw, code := b.run(t, b.wtC, hookJSON("sess-c", b.wtC, "", ""), "idle"); code != 0 {
		t.Fatalf("idle: %s", errw)
	}
}

func TestMsgNamesNoWakeWhenTheRecipientsBlockExitsOnIt(t *testing.T) {
	boundedParallel(t)
	const wakeMark = "to wake it now: SendMessage to \"uds:"
	type sent struct {
		out, errw string
		at        time.Time
	}
	send := func(t *testing.T, b *batchFx, got *sent) {
		t.Helper()
		out, errw, code := b.as(t, "sess-a", "msg", "charlie", "GO")
		if code != 0 || !strings.HasPrefix(out, "queued for charlie") {
			t.Fatalf("control: the send itself must succeed: %s %s", out, errw)
		}
		*got = sent{out, errw, b.clock}
	}
	for _, tc := range []struct {
		name string
		// run sends the message (into got) and returns the block's output
		// and exit, or "" and -1 when nothing blocks.
		run    func(t *testing.T, b *batchFx, got *sent) (string, int)
		noWake bool
	}{
		// The positive control for the address: nothing waits.
		{"no wait: the address, as today", func(t *testing.T, b *batchFx, got *sent) (string, int) {
			send(t, b, got)
			return "", -1
		}, false},
		// The arm: the block is running when the message lands it, and
		// exits LANDED on it, which is the harness's wake.
		{"a running mail block this message lands: no address", func(t *testing.T, b *batchFx, got *sent) (string, int) {
			return b.runBlocking(t, "sess-c", time.Minute, func(n int) {
				if n == 1 {
					send(t, b, got)
				}
			}, "wait", "--for-mail", "--block", "--until", "1h")
		}, true},
		// The same open mail wait, its predicate true, and NO block: nothing
		// would wake charlie, so the wake is named.
		{"a mail wait without --block: the address", func(t *testing.T, b *batchFx, got *sent) (string, int) {
			b.ok(t, "sess-c", "wait", "--for-mail", "--until", "1h")
			send(t, b, got)
			return "", -1
		}, false},
		// A block that was killed leaves its file, unlocked: no block.
		{"a mail wait whose block died, its lock file left: the address", func(t *testing.T, b *batchFx, got *sent) (string, int) {
			b.ok(t, "sess-c", "wait", "--for-mail", "--until", "1h")
			w := waitRow(t, b)
			p := blockLockPath(b.env2(), w.Decl)
			if p == "" {
				t.Fatal("control: the lock path must exist for this declaration")
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			send(t, b, got)
			return "", -1
		}, false},
		// A running block this message does NOT land: a wait on a claim.
		{"a running claim block the message does not land: the address", func(t *testing.T, b *batchFx, got *sent) (string, int) {
			b.form(t)
			return b.runBlocking(t, "sess-c", time.Minute, func(n int) {
				switch n {
				case 1:
					send(t, b, got)
				case 2:
					b.ok(t, "sess-a", "release", "herm", "--outcome", "pass")
				}
			}, "wait", "--on", "herm", "--block", "--until", "1h")
		}, false},
		// A running mail block of charlie's, but the sender and the waiter
		// do not share a HOME: no lock file is found, so the wake is named.
		{"the block's lock is under another HOME: the address", func(t *testing.T, b *batchFx, got *sent) (string, int) {
			return b.runBlocking(t, "sess-c", time.Minute, func(n int) {
				if n == 1 {
					home := b.env["HOME"]
					b.env["HOME"] = t.TempDir()
					send(t, b, got)
					b.env["HOME"] = home
				}
			}, "wait", "--for-mail", "--block", "--until", "1h")
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBatchFx(t)
			b.env["HOME"] = t.TempDir()
			quietC(t, b)
			var got sent
			bout, bcode := tc.run(t, b, &got)
			if got.out == "" {
				t.Fatal("the message was never sent")
			}
			if bcode != -1 && bcode != blockLanded {
				t.Fatalf("the block must land: exit %d\n%s", bcode, bout)
			}
			if n := strings.Count(got.out, "\n"); n != 1 {
				t.Fatalf("msg answers on one line, got %d:\n%s", n, got.out)
			}
			hasAddr := strings.Contains(got.out, wakeMark)
			hasNote := strings.Contains(got.out, "; "+noWakeNote)
			if tc.noWake {
				if hasAddr || !hasNote || !strings.HasSuffix(got.out, "; "+noWakeNote+"\n") {
					t.Fatalf("want the no-wake note and no address:\n%s", got.out)
				}
				if got.errw != "" {
					t.Fatalf("no wake, so nothing on stderr:\n%s", got.errw)
				}
				if !strings.Contains(bout, "\nMAIL: #") {
					t.Fatalf("the block exits on this very message:\n%s", bout)
				}
				return
			}
			// Today's clause, byte for byte: the same text TestMsgNamesTheWake
			// AddressOfAQuietRecipient spells, for this socket and message.
			clause := `to wake it now: SendMessage to "uds:` + filepath.Join(b.sockDir, "500.sock") +
				`" with the text "buddy mail #` + msgIDOf(got.out) + ` is queued for you (` + got.at.UTC().Format("15:04:05") +
				`Z): run buddy inbox" (D-039; a different permission mode holds it for its user); this copy stays queued either way`
			if hasNote || !strings.Contains(got.out, "; "+clause) {
				t.Fatalf("want today's wake clause, byte-identical:\n%s\nin:\n%s", clause, got.out)
			}
			if !strings.Contains(got.errw, clause) {
				t.Fatalf("the wake's stderr copy stays:\n%s", got.errw)
			}
		})
	}
}

// The store's half: MailWaitLandedBy is mailCounts over one message, so a
// broadcast, the waiter's own send and a closed wait answer false, each beside
// a direct message that answers true.
func TestMailWaitLandedByIsTheWaitsOwnPredicate(t *testing.T) {
	boundedParallel(t)
	b := newBatchFx(t)
	st := func() *store.Store {
		s, _, err := openRepo(b.repo, Env{Getenv: func(string) string { return "" }})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}()
	lands := func(id int64) bool {
		t.Helper()
		_, ok, err := st.MailWaitLandedBy("sess-c", id)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	idOf := func(sid string, args ...string) int64 {
		t.Helper()
		out := b.ok(t, sid, append([]string{"msg"}, args...)...)
		var id int64
		for _, c := range msgIDOf(out) {
			id = id*10 + int64(c-'0')
		}
		return id
	}
	// Queued and drained before the wait: below its watermark, delivered
	// before its since, so it does not land it. (One still queued would.)
	early := idOf("sess-a", "charlie", "before the wait")
	b.ok(t, "sess-c", "inbox")
	b.clock = b.clock.Add(time.Second) // delivered strictly before since
	b.ok(t, "sess-c", "wait", "--for-mail", "--until", "1h")
	if lands(early) {
		t.Fatal("a message drained before the wait was declared must not land it")
	}
	direct := idOf("sess-a", "charlie", "GO")
	if !lands(direct) {
		t.Fatal("control: a direct message from a peer lands the mail wait")
	}
	if lands(idOf("sess-a", "all", "main moved")) {
		t.Fatal("a broadcast never lands a mail wait")
	}
	if lands(idOf("sess-c", "charlie", "own send")) {
		t.Fatal("the waiter's own send never lands its wait")
	}
	b.ok(t, "sess-c", "wait", "clear")
	if lands(direct) {
		t.Fatal("a closed wait is landed by nothing")
	}
	// A new incarnation does not inherit its predecessor's mail wait.
	b.ok(t, "sess-c", "wait", "--for-mail", "--until", "1h")
	ctl := idOf("sess-a", "charlie", "control")
	if !lands(ctl) {
		t.Fatal("control: the re-declared mail wait lands")
	}
	if _, errw, code := b.run(t, b.wtC, hookJSON("sess-c", b.wtC, "", ""), "bye"); code != 0 {
		t.Fatalf("bye: %s", errw)
	}
	// a bye that confirms no exit touches no wait (D-301): the row stays open until a hello,
	// check or sweep closes it, and an ended session's wait lands nothing.
	if w := waitRow(t, b); !w.IsOpen() {
		t.Fatal("control: the row is still open after bye")
	}
	if lands(ctl) {
		t.Fatal("an ended session's mail wait is landed by nothing")
	}
	if _, errw, code := b.run(t, b.wtC, hookJSON("sess-c", b.wtC, "", ""), "hello", "--label", "charlie"); code != 0 {
		t.Fatalf("hello: %s", errw)
	}
	if lands(idOf("sess-a", "charlie", "to the new incarnation")) {
		t.Fatal("an earlier incarnation's mail wait is landed by nothing")
	}
	// A timer is no mail wait, open or not: mail never lands it.
	b.ok(t, "sess-c", "wait", "--until", "1h")
	if lands(idOf("sess-a", "charlie", "to a timer")) {
		t.Fatal("a direct message never lands a timer")
	}
}

// waitRow reads charlie's current wait row.
func waitRow(t *testing.T, b *batchFx) store.Wait {
	t.Helper()
	st, _, err := openRepo(b.repo, Env{Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w, ok, err := st.WaitOf("sess-c")
	if err != nil || !ok {
		t.Fatalf("no wait row: %v", err)
	}
	return w
}

// env2 is an Env whose getenv is the fixture's, for helpers that take one.
func (b *batchFx) env2() Env { return Env{Getenv: func(k string) string { return b.env[k] }} }

// msgIDOf is the "message #N" a result line names.
func msgIDOf(out string) string {
	i := strings.Index(out, "; message #")
	if i < 0 {
		return ""
	}
	s := out[i+len("; message #"):]
	j := 0
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	return s[:j]
}

// A FIFO where the lock file would be must neither hang a send nor read as a
// running block; the control is a real held lock, which does.
func TestBlockRunningOnAFIFOAndAHeldLock(t *testing.T) {
	boundedParallel(t)
	home := t.TempDir()
	env := Env{Getenv: func(k string) string {
		if k == "HOME" {
			return home
		}
		return ""
	}}
	const fifo, held = "00000000000000aa", "00000000000000bb"
	p := blockLockPath(env, fifo)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- blockRunning(env, fifo) }()
	select {
	case got := <-done:
		if got {
			t.Fatal("a FIFO is no running block")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blockRunning hung opening a FIFO")
	}
	release := holdBlockLock(env, held)
	if !blockRunning(env, held) {
		t.Fatal("control: a held lock is a running block")
	}
	release()
	if blockRunning(env, held) {
		t.Fatal("a released lock is no block")
	}
	if _, err := os.Stat(blockLockPath(env, held)); !os.IsNotExist(err) {
		t.Fatalf("the block removes its file: %v", err)
	}
	if blockLockPath(env, "../../etc/passwd") != "" || blockLockPath(Env{Getenv: func(string) string { return "" }}, held) != "" {
		t.Fatal("no path for a token the store does not mint, or with no HOME")
	}
}
