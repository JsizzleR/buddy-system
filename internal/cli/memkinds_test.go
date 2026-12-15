package cli

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What the core skill teaches about the memory slot, held to the slot
// (#196, #197; D-238's note of 2026-12-15). Text only: these tests change
// nothing the gate does, they fail when the text stops being true of it.

// The table in skills/buddy/memory.md, command -> kinds -> GB, read back
// through the classifier.
//
// THE FAILURE (#197). 82 calls of one fleet were refused because the admit in
// front named `gotest` or `check` and the chain behind it was judged `goall`
// or `race`. A table that drifts from memclassify.go teaches the same wasted
// call, so each row is priced here, and each is put behind the admit it names.
func TestMemKindsTableIsTheClassifiers(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../skills/buddy/memory.md")
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile(`(?m)^\| (.*\x60.*) \| ([a-z ]+) \| ([0-9.]+) \|$`)
	span := regexp.MustCompile("`([^`]+)`")
	taught := map[string]bool{}
	commands := 0
	for _, m := range row.FindAllStringSubmatch(string(b), -1) {
		// What a row says in parentheses is a remark, and may name a file.
		cell, _, _ := strings.Cut(m[1], " (")
		kinds := strings.Fields(m[2])
		want, err := strconv.ParseFloat(m[3], 64)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range kinds {
			taught[k] = true
		}
		if rest := strings.Trim(span.ReplaceAllString(cell, ""), ", "); rest != "" {
			t.Errorf("memory.md's row %q holds text no span covers, so nothing prices it: %q", cell, rest)
		}
		for _, s := range span.FindAllStringSubmatch(cell, -1) {
			commands++
			c, _ := classifyMem(s[1])
			if !slices.Equal(c.kinds(), kinds) || c.total() != want {
				t.Errorf("memory.md says `%s` is %v, %v GB; the gate books %v, %v GB", s[1], kinds, want, c.kinds(), c.total())
			}
			_, w := classifyMem("buddy mem admit " + m[2] + " --wait 900 && { " + s[1] + "; }")
			if w.under != "" {
				t.Errorf("memory.md's admit does not cover `%s`: %s", s[1], w.under)
			}
		}
	}
	// The control that the pattern still meets the table: every line of it
	// that is not the header or the rule was read, and every kind is there.
	lines := strings.Count(string(b), "\n|") - 2
	if n := len(row.FindAllString(string(b), -1)); n != lines || commands < lines {
		t.Errorf("read %d rows and %d commands of a table of %d rows", n, commands, lines)
	}
	for _, k := range memKinds {
		if !taught[k] {
			t.Errorf("memory.md has no row for the kind %s", k)
		}
	}
}

// review.md's two steps for a review under a full queue (#196): the admit
// alone in the background, then the review in the foreground. The review is
// judged afresh, on top of the admit's own fading booking and of everyone
// waiting in line, so it can be refused again, and waiting the same way can
// repeat that for ever; `&& sleep 90` lets the booking go first.
func TestMemReviewAfterABareAdmit(t *testing.T) {
	boundedParallel(t)
	dir := t.TempDir()
	const (
		admit  = "buddy mem admit codex --wait 900"
		again  = admit + " && sleep 90"
		review = "sh scripts/codex-review.sh prompt.md out.md > log 2>&1"
	)
	b, err := os.ReadFile("../../skills/buddy/review.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{admit, again} {
		if !strings.Contains(string(b), "`"+s+"`") {
			t.Errorf("review.md no longer teaches `%s`", s)
		}
	}
	setup := func(level int) *fixture {
		f, m := memSlotFixture(t, 30)
		m.Level = level // percent of 32 GB; the floor is 4
		f.env[EnvClaudeSession] = "lane"
		return f
	}
	// Either step 1 is a light call, so a full slot never refuses the wait.
	step1 := func(f *fixture, cmd string) {
		t.Helper()
		n := len(memRows(t, f))
		if reason, denied := gateVerdict(t, f, dir, bashHook("lane", dir, cmd, cmd, map[string]any{"run_in_background": true})); denied {
			t.Fatalf("`%s` is refused: %s", cmd, reason)
		}
		if got := len(memRows(t, f)); got != n {
			t.Fatalf("the gate booked `%s` itself: %d rows, then %d", cmd, n, got)
		}
		if _, errw, code := f.run(t, dir, "", "mem", "admit", "codex"); code != 0 {
			t.Fatalf("the admit: exit %d: %s", code, errw)
		}
	}
	step2 := func(f *fixture) bool {
		t.Helper()
		_, denied := gateVerdict(t, f, dir, bashHook("lane", dir, review, "r", nil))
		return !denied
	}

	// Room for both bookings: the review runs, and is booked on top.
	f := setup(50)
	step1(f, admit)
	if !step2(f) || len(memRows(t, f)) != 2 {
		t.Fatalf("with room the review runs, booked beside the admit: %+v", memRows(t, f))
	}

	// 4.8 GB free: room for one 0.5 GB booking over the floor, not for two.
	f = setup(15)
	for i := range 3 {
		step1(f, admit)
		if step2(f) {
			t.Fatalf("round %d: the review fits beside its own admit, so review.md's reason for `sleep 90` is gone", i)
		}
		f.clock = f.clock.Add(memTTL)
	}
	step1(f, again)
	f.clock = f.clock.Add(90 * time.Second) // the sleep
	if !step2(f) {
		t.Fatal("after `&& sleep 90` the review runs")
	}
	// Gone, not merely small enough: a longer fade could still let it run.
	if rows := memRows(t, f); len(rows) != 1 || rows[0].Call != "r" {
		t.Fatalf("after `&& sleep 90` only the review is booked: %+v", rows)
	}

	// A waiter that queued BEHIND the admit counts against the review, which
	// is a newcomer; without it (the control) the same review runs.
	for _, waiter := range []bool{false, true} {
		f = setup(22) // 7.04 GB
		step1(f, admit)
		if waiter {
			book, err := readMemBook(memDir(f))
			if err != nil {
				t.Fatal(err)
			}
			book.Seq++
			book.Rows = append(book.Rows, memRow{Owner: "peer", Call: "w", Kind: "gotest", GB: 3, Pending: true,
				T: unixSec(f.clock), Until: unixSec(f.clock) + 900, Seq: book.Seq})
			if err := writeMemBook(memDir(f), book); err != nil {
				t.Fatal(err)
			}
		}
		if ran := step2(f); ran == waiter {
			t.Errorf("a waiter in line %v: the review ran %v", waiter, ran)
		}
	}
}
