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

// What the refusal for memory that is short NOW tells a session to do (#199).
//
// THE FAILURE. review.md had the two steps for a Codex pass and the refusal
// still said, for every kind, to put the admit and the command in one
// backgrounded call. A session that had not loaded the skill had only the
// refusal, and it contradicted the foreground rule (D-157).
//
// oneCall is the text every other kind keeps, written out here and compared
// whole: it was copied from the code before #199 and must not be built from it.
func TestMemRefusalNeverBackgroundsACodexPass(t *testing.T) {
	const (
		oneCall = "To wait your turn (it holds your place, so smaller starts cannot starve you), send `buddy mem admit KINDS --wait 900 && { <the same command>; }` and HOW (the braces keep every statement of it behind the admit). Or lower the cost: one package, not ./...; no -race until the plain run is green."
		monitor = "send that as the Monitor's command with timeout_ms past the wait and the run (a Monitor runs in the background already; its timeout_ms defaults to 300000, at most 1800000)"
		review  = "sh scripts/codex-review.sh prompt.md out.md"
		steps   = "(1) `buddy mem admit codex --wait 900` and nothing after it, STEP1 (it holds your place, so smaller starts cannot starve you); (2) once that exits 0, the pass by itself, one to a call, no `&` and no admit in front, STEP2, as the first call of the turn its notice opens. Refused again at (2)? Make (1) `buddy mem admit codex --wait 900 && sleep 90`, so that the admit's own booking is gone."
		alone   = "A Codex pass is never run in the background, so wait in two steps: " + steps
		split   = "This call mixes a Codex pass, never run in the background, with other heavy work: split it. The pass waits in two steps: " + steps + " The rest goes in a call of its own; refused too, it is told its own wait."
	)
	for _, tc := range []struct {
		name, cmd string
		starts    string // "It starts <this>"
		want      string // the advice
	}{
		// The control: every kind but codex, and several at once.
		{"tier", "sh scripts/check.sh", "tier (8.0 GB)", strings.ReplaceAll(oneCall, "KINDS", "tier")},
		{"goall", "go test ./...", "goall (6.0 GB)", strings.ReplaceAll(oneCall, "KINDS", "goall")},
		{"race", "go test -race ./x", "race (5.0 GB)", strings.ReplaceAll(oneCall, "KINDS", "race")},
		{"vm", "podman machine start", "vm (4.0 GB)", strings.ReplaceAll(oneCall, "KINDS", "vm")},
		{"gotest", "go test ./x", "gotest (3.0 GB)", strings.ReplaceAll(oneCall, "KINDS", "gotest")},
		{"check", "sh scripts/check-docs.sh", "check (3.0 GB)", strings.ReplaceAll(oneCall, "KINDS", "check")},
		{"lane", "herdr agent start lane-a", "lane (1.0 GB)", strings.ReplaceAll(oneCall, "KINDS", "lane")},
		{"two at once", "go test ./x & herdr agent start a & wait", "gotest, lane (4.0 GB)", strings.ReplaceAll(oneCall, "KINDS", "gotest lane")},

		{"the review script", review + " > log 2>&1", "codex (0.5 GB)", alone},
		{"codex exec", "codex exec 'look at it'", "codex (0.5 GB)", alone},
		{"detached", "nohup " + review + " &", "codex (0.5 GB)", alone},
		{"one admitted, one not", "buddy mem admit codex --wait 900 && codex exec a; codex exec b", "codex (0.5 GB)", alone},
		{"two passes at once", review + " & codex exec x & wait", "codex, codex (1.0 GB)", alone},

		{"mixed, at once", "go test ./x & " + review + " & wait", "gotest, codex (3.5 GB)",
			split},
		// One after the other, the cost is the larger part's alone and names no
		// codex: the walk's own count is what finds the pass.
		{"mixed, in turn", "go test ./... && " + review, "goall (6.0 GB)",
			split},
		{"mixed, the rest already admitted", "buddy mem admit gotest --wait 900 && go test ./x; " + review, "codex (0.5 GB)",
			split},
		// Its first part keeps the cost, race codex codex: an admit made of what
		// is left without the passes, race, would not cover the goall behind it.
		{"mixed, the rest hidden in the cost", "{ go test -race ./x & codex exec a & codex exec b & wait; }; go test ./...", "race, codex, codex (6.0 GB)", split},
	} {
		for _, tool := range shellTools {
			t.Run(tc.name+"/"+tool, func(t *testing.T) {
				boundedParallel(t)
				dir := t.TempDir()
				f, m := memSlotFixture(t, 30)
				m.Level = 13 // 4.2 GB of 32; the floor is 4, so no kind fits
				reason, denied := gateVerdict(t, f, dir, toolHookJSON(tool, "lane", dir, tc.cmd))
				if !denied {
					t.Fatalf("`%s` fits under the floor", tc.cmd)
				}
				fill := strings.NewReplacer("HOW", "run it with run_in_background",
					"STEP1", "with run_in_background", "STEP2", "in the foreground with a long tool timeout")
				if tool == "Monitor" {
					fill = strings.NewReplacer("HOW", monitor,
						"STEP1", "as the Monitor's command with timeout_ms past the wait (it defaults to 300000)",
						"STEP2", "in the foreground with the Bash tool and a long timeout, never a Monitor")
				}
				head := "MEMORY GATE: nothing in this call ran. It starts " + tc.starts + " and the machine cannot hold that now: "
				tail := ". Two hard freezes came from starts that each looked fine, landing together. " + fill.Replace(tc.want) +
					" `buddy mem status` shows what is booked. Do not retry the bare command in a loop; an override is the operator's word only."
				// Between the two stand the measured figures.
				why, ok := strings.CutPrefix(reason, head)
				why, ok2 := strings.CutSuffix(why, tail)
				if !ok || !ok2 || !strings.HasPrefix(why, "free 4.2 GB - ") || !strings.HasSuffix(why, "under the 4.0 GB floor") {
					t.Errorf("the refusal of `%s`:\n got %s\nwant %s<figures>%s", tc.cmd, reason, head, tail)
				}
				if rows := memRows(t, f); len(rows) != 0 {
					t.Errorf("a refusal books nothing: %+v", rows)
				}
			})
		}
	}
}

// An admit that does not cover what follows it is refused with the admit that
// does, waiting up to 900 s in front of it: longer than a foreground call may
// last, so a Codex pass is kept out of that form too (#199).
func TestMemUncoveredAdmitKeepsACodexPassOut(t *testing.T) {
	boundedParallel(t)
	f, _ := memSlotFixture(t, 30)
	dir := t.TempDir()
	const (
		ends  = ", or split the call."
		added = " Leave the Codex pass out of that: it is never run in the background, so send it in a call of its own, bare, in the foreground."
	)
	for cmd, want := range map[string]string{
		"buddy mem admit lane --wait 900 && go test ./x":                                            ends, // the control: as before
		"buddy mem admit lane --wait 900 && { go test ./x; sh scripts/codex-review.sh p.md o.md; }": ends + added,
		"buddy mem admit codex && { codex exec a & codex exec b & wait; }":                          ends + added,
		// The pass stands behind a later admit, which the pricing does not reach.
		"buddy mem admit lane && go test ./x && buddy mem admit codex && codex exec a": ends + added,
	} {
		reason, denied := gateVerdict(t, f, dir, bashHook("lane", dir, cmd, cmd, nil))
		if !denied || !strings.HasSuffix(reason, want) {
			t.Errorf("`%s`: denied %v, want it to end %q: %s", cmd, denied, want, reason)
		}
	}
}
