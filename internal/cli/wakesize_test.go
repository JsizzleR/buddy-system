package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// D-252 (issue #178): when msg names a wake, the result line also names the
// recipient's last observed prompt size, in the roster's words; nothing
// observed adds nothing, and the wake clause itself is byte-identical.

// observeAs records a context observation for sid the way a live session gets
// one: a beat reads the prompt size off its own transcript. The turn is dated
// three minutes before the clock, so the note's age is a fact about the
// record. (observeB's shape, for any session.)
func observeAs(t *testing.T, f *fixture, sid, cwd string, prompt int64) {
	t.Helper()
	ts := f.clock.Add(-3 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	tr := filepath.Join(t.TempDir(), sid+".jsonl")
	line := turnLine(ts, "claude-opus-5", "high", 2, prompt-1_002, 1_000, 10, false, 0)
	if err := os.WriteFile(tr, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"session_id": sid, "cwd": cwd, "tool_name": "Read",
		"transcript_path": tr, "tool_input": map[string]any{}})
	if _, errw, code := f.run(t, cwd, string(in), "beat"); code != 0 {
		t.Fatalf("beat: %s", errw)
	}
}

func TestMsgWakeNamesTheRecipientsLastObservedPrompt(t *testing.T) {
	boundedParallel(t)
	const note = "; its prompt was 276k (turn 13m ago)"
	// quiet is the D-039 positive control's ground: bravo's one live harness
	// process, its socket, an idle report, ten minutes at its prompt.
	quiet := func(t *testing.T, f *fixture) {
		beatAs(t, f, 400)
		listenSock(t, f.sockDir, 400)
		idleB(t, f)
		f.clock = f.clock.Add(10 * time.Minute)
	}
	for _, tc := range []struct {
		name     string
		setup    func(t *testing.T, f *fixture)
		wake     bool
		wantNote bool
	}{
		// The arm: a wake, and an observation of this incarnation.
		{"a wake, its prompt observed: the size follows the clause", func(t *testing.T, f *fixture) {
			observeAs(t, f, "sess-b", f.wtB, 276_400)
			quiet(t, f)
		}, true, true},
		// The other arm: a wake, nothing observed. The line is D-039's.
		{"a wake, nothing observed: nothing added", func(t *testing.T, f *fixture) {
			quiet(t, f)
		}, true, false},
		// Observed by an incarnation that has since ended: not this
		// session's prompt (sampleOf's rule, which `who` reads too).
		{"a wake, observed only by an ended incarnation: nothing added", func(t *testing.T, f *fixture) {
			observeAs(t, f, "sess-b", f.wtB, 276_400)
			if _, errw, code := f.run(t, f.repo, "", "bye", "sess-b", "--force"); code != 0 {
				t.Fatalf("bye: %s", errw)
			}
			if _, errw, code := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "", ""), "hello", "--label", "bravo"); code != 0 {
				t.Fatalf("hello: %s", errw)
			}
			quiet(t, f)
		}, true, false},
		// The control: observed, and no wake (seen four seconds ago, so it
		// drains on its own). The size rides only a wake.
		{"no wake, its prompt observed: nothing added", func(t *testing.T, f *fixture) {
			f.clock = f.clock.Add(time.Second)
			observeAs(t, f, "sess-b", f.wtB, 276_400)
			beatAs(t, f, 400)
			listenSock(t, f.sockDir, 400)
			f.clock = f.clock.Add(4 * time.Second)
		}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.sockDir = shortSockDir(t)
			f.initAndHello(t)
			tc.setup(t, f)
			out, errw, code := f.run(t, f.repo, "", "msg", "bravo", "GO")
			if code != 0 || !strings.HasPrefix(out, "queued for bravo") {
				t.Fatalf("control: the send itself must succeed: %s %s", out, errw)
			}
			if n := strings.Count(out, "\n"); n != 1 {
				t.Fatalf("msg answers on one line (D-041), got %d:\n%s", n, out)
			}
			if !tc.wake {
				if strings.Contains(out, "to wake it now:") || strings.Contains(out, "its prompt was") || errw != "" {
					t.Fatalf("no wake, so no address and no size:\n%s\nstderr:\n%s", out, errw)
				}
				return
			}
			// D-039's clause, spelled out as wake_test.go spells it: its bytes
			// are unchanged, and the size, when there is one, comes after it.
			clause := `to wake it now: SendMessage to "uds:` + filepath.Join(f.sockDir, "400.sock") +
				`" with the text "buddy mail #1 is queued for you (` + f.clock.UTC().Format("15:04:05") +
				`Z): run buddy inbox" (D-039; a different permission mode holds it for its user); this copy stays queued either way`
			tail := clause
			if tc.wantNote {
				tail += note
			}
			if !strings.HasSuffix(out, "; "+tail+"\n") {
				t.Fatalf("want the line to end:\n; %s\ngot:\n%s", tail, out)
			}
			if !tc.wantNote && strings.Contains(out, "its prompt was") {
				t.Fatalf("nothing observed, so no size:\n%s", out)
			}
			// The stderr copy is the same clause, whole (D-052).
			if want := "buddy: message #1 to bravo is queued; " + tail + "\n"; errw != want {
				t.Fatalf("stderr:\nwant %s\ngot  %s", want, errw)
			}
		})
	}
}

// D-249's arm names no wake, so it carries no size either: the note says the
// sender sends nothing, and the size is for a sender deciding whether to wake.
func TestMsgNoWakeNoteCarriesNoPromptSize(t *testing.T) {
	boundedParallel(t)
	b := newBatchFx(t)
	b.env["HOME"] = t.TempDir()
	observeAs(t, b.fixture, "sess-c", b.wtC, 276_400)
	quietC(t, b)
	var out string
	bout, bcode := b.runBlocking(t, "sess-c", time.Minute, func(n int) {
		if n == 1 {
			var errw string
			var code int
			out, errw, code = b.as(t, "sess-a", "msg", "charlie", "GO")
			if code != 0 || errw != "" {
				t.Fatalf("send: exit %d, stderr %q", code, errw)
			}
		}
	}, "wait", "--for-mail", "--block", "--until", "1h")
	if bcode != blockLanded {
		t.Fatalf("control: the block must land on the message: exit %d\n%s", bcode, bout)
	}
	if !strings.HasSuffix(out, "; "+noWakeNote+"\n") || strings.Contains(out, "its prompt was") {
		t.Fatalf("want D-249's note ending the line and no size:\n%s", out)
	}
	// The positive control: the same observation reaches a wake once no
	// block is running.
	b.clock = b.clock.Add(time.Minute)
	out2, _, _ := b.as(t, "sess-a", "msg", "charlie", "GO again")
	if !strings.Contains(out2, "to wake it now:") || !strings.Contains(out2, "; its prompt was 276k (turn ") {
		t.Fatalf("control: with no block the wake names the size:\n%s", out2)
	}
}

// The size is the recipient msg OBSERVED, not whoever holds the id when the
// sample is read: observe and sampleOf are two queries, and a revival between
// them (bye, hello) leaves r.si naming the old incarnation while the store
// already holds the new one's sample. The store's join cannot catch that
// (the new sample is self-consistent), so sampleOf's comparison is the guard.
func TestWakePromptNoteIsTheObservedIncarnations(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	st, err := store.Open(filepath.Join(f.repo, ".git", "buddy.db"), func() time.Time { return f.clock })
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	observeAs(t, f, "sess-b", f.wtB, 276_400)
	old := observe(st, f.envWith(nil, nil), "sess-b")
	if !old.ok {
		t.Fatal("control: bravo must be observed")
	}
	// The positive control: the same recipient, nothing revived.
	if got := wakePromptNote(st, old, f.clock); got != "; its prompt was 276k (turn 3m ago)" {
		t.Fatalf("control: want bravo's size, got %q", got)
	}
	if _, errw, code := f.run(t, f.repo, "", "bye", "sess-b", "--force"); code != 0 {
		t.Fatalf("bye: %s", errw)
	}
	if _, errw, code := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "", ""), "hello", "--label", "bravo"); code != 0 {
		t.Fatalf("hello: %s", errw)
	}
	observeAs(t, f, "sess-b", f.wtB, 512_000)
	if got := wakePromptNote(st, old, f.clock); got != "" {
		t.Fatalf("a revived session's size was attributed to the incarnation msg observed: %q", got)
	}
}
