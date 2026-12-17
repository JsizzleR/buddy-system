package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// D-274, #215: a lane nearing its handoff size is told once to tell its
// coordinator, and the coordinator's own prompt lists it once. In every
// fixture alpha holds orc-<repo> (extendFixture) and bravo is the lane; sizes
// 300k declared, 500k the maximum.

const nearingMark = "BUDDY: NEARING your handoff size: "

// busyA is alpha's (the coordinator's) busy, its additionalContext or "".
func (f *fixture) busyA(t *testing.T) string {
	t.Helper()
	out, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "busy")
	if code != 0 {
		t.Fatalf("busy a: %s", errw)
	}
	return additionalContext(t, out)
}

// The lane's line: once per crossing of 85%, never in the band once the size
// line was said, and again after a fall under 85%. Each silent row sits
// beside a speaking one an input away.
func TestBusySaysNearingOncePerCrossing(t *testing.T) {
	boundedParallel(t)
	f := extendFixture(t)
	for i, tc := range []struct {
		prompt int64
		want   string // a prefix of the line, "" for none
	}{
		{254_999, ""}, // one token under 85% of 300k
		{255_000, nearingMark + "your prompt was 255k at your last observed request (turn 3m ago), past 85% of the 300k you hand off at (BUDDY_HANDOFF_AT) — a lane sends its coordinator ONE message beginning NEARING SIZE"},
		{255_000, ""},                            // the same prompt again: once
		{299_999, ""},                            // still once, one token under the size
		{300_000, "BUDDY: your prompt was 300k"}, // the size: the handoff line, not this one
		{280_000, ""},                            // back in the band after the handoff line: nothing
		{300_000, "BUDDY: your prompt was 300k"}, // D-096's re-crossing, unchanged
		{254_000, ""},                            // under 85%: re-armed
		{262_000, nearingMark + "your prompt was 262k"},
		{200_000, ""},                            // under 85%: re-armed
		{310_000, "BUDDY: your prompt was 310k"}, // over the band in one turn: the size line alone
		{280_000, ""},                            // and nothing on the way back down
	} {
		f.observeB(t, tc.prompt)
		got := f.busyLine(t)
		if tc.want == "" && got != "" || !strings.HasPrefix(got, tc.want) {
			t.Fatalf("row %d (%d): said %q, want prefix %q", i, tc.prompt, got, tc.want)
		}
		if strings.Contains(got, nearingMark) && strings.Count(got, "\n") != 1 {
			t.Fatalf("one line: %q", got)
		}
	}
}

// Undeclared, no line, whatever the prompt (control: declared, the line).
func TestBusyNearingNeedsADeclaredSize(t *testing.T) {
	boundedParallel(t)
	for _, declared := range []string{"", "lots", "300k"} {
		f := extendFixture(t)
		f.env[EnvHandoffAt] = declared
		f.observeB(t, 270_000)
		got := f.busyLine(t)
		if (got != "") != (declared == "300k") {
			t.Fatalf("declared %q: said %q", declared, got)
		}
	}
}

// With mail queued: ONE document, the NEARING line ahead of the inbox header,
// the mail delivered.
func TestBusyNearingRidesBeforeTheInbox(t *testing.T) {
	boundedParallel(t)
	f := extendFixture(t)
	f.observeB(t, 270_000)
	if _, errw, code := f.run(t, f.repo, "", "msg", "bravo", "ping"); code != 0 {
		t.Fatal(errw)
	}
	ctx := f.busyLine(t)
	n, m := strings.Index(ctx, nearingMark), strings.Index(ctx, "] ping\n")
	if n != 0 || m < n {
		t.Fatalf("the line first, then the mail:\n%s", ctx)
	}
	if q := f.undeliveredTo(t, "sess-b", "bravo"); q != 0 {
		t.Fatalf("delivered, so marked; %d still queued", q)
	}
}

// The coordinator's prompt lists a lane once it was told, once; a session
// that is not the coordinator never gets the list, and the lane stays owed to
// the coordinator until it reads it.
func TestCoordinatorListsNearingLanesOnce(t *testing.T) {
	boundedParallel(t)
	f := extendFixture(t)
	f.observeB(t, 262_000)
	if got := f.busyA(t); got != "" {
		t.Fatalf("observed but not yet told (bravo's busy has not run): %q", got)
	}
	// Not the coordinator: alpha hands its claim away, so the list waits.
	if _, errw, code := f.run(t, f.repo, "", "release", f.orcSlug(), "--session", "sess-a"); code != 0 {
		t.Fatal(errw)
	}
	if !strings.HasPrefix(f.busyLine(t), nearingMark) {
		t.Fatal("control: bravo is told")
	}
	if got := f.busyA(t); got != "" {
		t.Fatalf("a session without orc-<project> got the list: %q", got)
	}
	if _, errw, code := f.run(t, f.repo, "", "claim", f.orcSlug(), "--session", "sess-a", "--desc", "d",
		"--scope", ".buddy/slot/"+f.orcSlug()); code != 0 {
		t.Fatal(errw)
	}
	got := f.busyA(t)
	want := "BUDDY: NEARING their handoff size (each told past 85% of it): bravo (262k, turn 3m ago) — answer each in this turn: `buddy extend <label> --at <size> --for \"<what is left>\"` (up to 500k)"
	if !strings.HasPrefix(got, want) || strings.Count(got, "\n") != 1 {
		t.Fatalf("the coordinator's list:\n got %q\nwant %q", got, want)
	}
	if got := f.busyA(t); got != "" {
		t.Fatalf("listed once: %q", got)
	}
	// No maximum declared: the hint says extend is refused, the list stands.
	f2 := extendFixture(t)
	f2.env[EnvHandoffMax] = ""
	f2.observeB(t, 262_000)
	f2.busyLine(t)
	if got := f2.busyA(t); !strings.Contains(got, "bravo (262k") || !strings.Contains(got, "no BUDDY_HANDOFF_MAX is declared here above 300k, so extend is refused") {
		t.Fatalf("no maximum: %q", got)
	}
}

// #215 Ask 5: the coordinator's extension is honored by the lane's hooks.
// Told at 255k, extended to 400k: silent at the declared size, told NEARING
// again at 85% of 400k naming the grant, then the size line at 400k.
func TestAnExtensionMovesTheNearingLine(t *testing.T) {
	boundedParallel(t)
	f := extendFixture(t)
	f.observeB(t, 256_000)
	if !strings.HasPrefix(f.busyLine(t), nearingMark) {
		t.Fatal("control: told at 85% of 300k")
	}
	f.mustExtend(t, "bravo", "400k")
	for i, tc := range []struct {
		prompt int64
		want   string
	}{
		{300_000, ""}, // the declared size, extended: nothing
		{339_999, ""}, // one under 85% of 400k
		{340_000, nearingMark + "your prompt was 340k at your last observed request (turn 3m ago), past 85% of the 400k you hand off at (extended by alpha; BUDDY_HANDOFF_AT is 300k)"},
		{360_000, ""},
		{400_000, "BUDDY: your prompt was 400k"},
	} {
		f.observeB(t, tc.prompt)
		got := f.busyLine(t)
		if tc.want == "" && got != "" || !strings.HasPrefix(got, tc.want) {
			t.Fatalf("row %d (%d): said %q, want prefix %q", i, tc.prompt, got, tc.want)
		}
	}
}

// A grant that finds the lane already past 85% of its new size is not
// answered by the same report again; one made lower down is (the control).
func TestAGrantPastItsOwnNearLineIsNotToldAtOnce(t *testing.T) {
	boundedParallel(t)
	for _, tc := range []struct {
		at     int64
		speaks bool
	}{
		{350_000, false}, // granted 400k at 350k: 85% (340k) already behind it
		{320_000, true},  // granted at 320k, grown to 350k: told
	} {
		f := extendFixture(t)
		f.observeB(t, tc.at)
		f.busyLine(t)
		f.mustExtend(t, "bravo", "400k")
		f.observeB(t, 350_000)
		got := f.busyLine(t)
		if strings.HasPrefix(got, nearingMark) != tc.speaks {
			t.Fatalf("granted at %d: said %q", tc.at, got)
		}
	}
}

// #215 Ask 3, the roster's words around a grant: `granted` below 85% of it,
// wherever the prompt is; `NEAR granted` from there; `OVER handoff` at it.
// Each beside the same prompt with no grant.
func TestContextNoteSaysNearAndGranted(t *testing.T) {
	boundedParallel(t)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		prompt, granted int64
		want            string
	}{
		{200_000, 400_000, "prompt 200k granted 400k turn"},
		{200_000, 300_000, "prompt 200k turn"},
		{320_000, 400_000, "prompt 320k granted 400k turn"},
		{320_000, 300_000, "prompt 320k OVER handoff 300k turn"},
		{340_000, 400_000, "prompt 340k NEAR granted 400k turn"},
		{260_000, 300_000, "prompt 260k NEAR handoff 300k turn"},
		{400_000, 400_000, "prompt 400k OVER handoff 400k turn"},
	} {
		c := store.ContextSample{Prompt: tc.prompt, TurnAt: now.Add(-time.Minute)}
		if got := contextNote(now, c, 300_000, tc.granted); !strings.Contains(got, tc.want) {
			t.Errorf("%d under %d: %q, want %q", tc.prompt, tc.granted, got, tc.want)
		}
	}
}

// The coordinator's list needs a size declared in ITS process (the common
// prompt costs no ledger read): undeclared, nothing listed and nothing moved,
// so the same coordinator declaring it then lists the lane (the control).
func TestCoordinatorListNeedsADeclaredSize(t *testing.T) {
	boundedParallel(t)
	f := extendFixture(t)
	f.observeB(t, 262_000)
	if !strings.HasPrefix(f.busyLine(t), nearingMark) {
		t.Fatal("control: bravo is told")
	}
	f.env[EnvHandoffAt] = ""
	if got := f.busyA(t); got != "" {
		t.Fatalf("undeclared, the coordinator got a list: %q", got)
	}
	f.env[EnvHandoffAt] = "300k"
	if got := f.busyA(t); !strings.Contains(got, "bravo (262k") {
		t.Fatalf("declared, the lane is listed, never moved by the undeclared prompt: %q", got)
	}
}
