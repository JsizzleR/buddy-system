package cli

import (
	"strings"
	"testing"
)

// D-294: two coordinators in one project, through the verbs and hooks. alpha
// (sess-a) holds orc-<repo>, charlie (sess-c) orc-<repo>-2, bravo is a lane.

func twoCoordinators(t *testing.T) *fixture {
	t.Helper()
	f := callsFixture(t)
	f.takeSecond(t)
	return f
}

func (f *fixture) takeSecond(t *testing.T) string {
	t.Helper()
	return f.must(t, "sess-c", "claim", f.orcSlug()+"-2", "--desc", "d", "--scope", ".buddy/slot/"+f.orcSlug()+"-2")
}

// The failure itself: the second coordinator extends its lane, and the lane is
// told. Without its claim, or with the name one character off, it is refused,
// told both names, and the lane hears nothing.
func TestASecondCoordinatorExtendsItsLane(t *testing.T) {
	boundedParallel(t)
	f := callsFixture(t)
	args := []string{"extend", "bravo", "--at", "400k", "--for", "one round", "--session", "sess-c"}
	refused := func(why string) {
		t.Helper()
		out, errw, code := f.run(t, f.repo, "", args...)
		if code != 1 || out != "" || !strings.Contains(errw, `"`+f.orcSlug()+`"`) || !strings.Contains(errw, `"`+f.orcSlug()+`-<n>"`) {
			t.Fatalf("%s: exit %d, out %q, err %q", why, code, out, errw)
		}
		if n := f.undeliveredTo(t, "sess-b", "bravo"); n != 0 {
			t.Fatalf("%s: a refusal told the lane, %d queued", why, n)
		}
	}
	refused("no claim")
	f.must(t, "sess-c", "claim", f.orcSlug()+"x", "--desc", "d", "--scope", ".buddy/slot/"+f.orcSlug()+"x")
	refused("a near miss")
	f.takeSecond(t)
	out, errw, code := f.run(t, f.repo, "", args...)
	if code != 0 || !strings.HasPrefix(out, "bravo hands off at 400k") {
		t.Fatalf("the second coordinator: exit %d, %q %q", code, out, errw)
	}
	if n := f.undeliveredTo(t, "sess-b", "bravo"); n != 1 {
		t.Fatalf("the lane is told once, got %d", n)
	}
	if out := f.must(t, "sess-a", "extend", "bravo", "--at", "450k", "--for", "x"); !strings.HasPrefix(out, "bravo hands off at 450k") {
		t.Fatalf("control: the first: %q", out)
	}
}

// The busy hook: the second's prompt does not use up the first's one line.
func TestASecondCoordinatorsPromptLeavesTheNearingLine(t *testing.T) {
	boundedParallel(t)
	f := twoCoordinators(t)
	f.observeB(t, 262_000)
	if !strings.HasPrefix(f.busyLine(t), nearingMark) {
		t.Fatal("control: bravo is told")
	}
	out, errw, code := f.run(t, f.repo, hookJSON("sess-c", f.repo, "", ""), "busy")
	if code != 0 || strings.Contains(out, "NEARING") {
		t.Fatalf("the second was listed to: exit %d %q %q", code, out, errw)
	}
	if got := f.busyA(t); !strings.Contains(got, "NEARING their handoff size") || !strings.Contains(got, "bravo (262k") {
		t.Fatalf("the first lost its line: %q", got)
	}
}

// The record: a second coordinator's hand-on is a coordinator's, a lane's
// hand-on to it goes to a coordinator, and its claim prints the count lines.
func TestTheRecordKnowsASecondCoordinator(t *testing.T) {
	boundedParallel(t)
	f := twoCoordinators(t)
	f.must(t, "sess-b", "claim", "fix-x", "--desc", "x", "--scope", "internal/x")
	f.must(t, "sess-b", "release", "fix-x", "--to", "charlie")
	f.must(t, "sess-c", "release", "fix-x", "--to", "bravo")
	rows := f.callRows(t)
	if len(rows) != 2 {
		t.Fatalf("want two hand-ons, got %s", kinds(rows))
	}
	for _, r := range rows {
		lane := r.By.Session == "sess-b"
		if lane && (r.By.Coord != 0 || r.Other.Coord != 1) || !lane && (r.By.Coord != 1 || r.Other.Coord != 0) {
			t.Errorf("by %s: roles %d -> %d", r.By.Session, r.By.Coord, r.Other.Coord)
		}
	}
	f.must(t, "sess-c", "release", f.orcSlug()+"-2")
	if out := f.takeSecond(t); strings.Count(out, "\ncalls: ") != 2 {
		t.Fatalf("taking it prints the two lines: %q", out)
	}
	if out := f.must(t, "sess-c", "claim", f.orcSlug()+"x", "--desc", "d", "--scope", ".buddy/slot/x"); strings.Contains(out, "calls:") {
		t.Fatalf("a near miss prints none: %q", out)
	}
}

// Neither coordinator is a lane to the other: the second runs the newer model
// and holds an item, and both are still told that the lanes do not. The answer
// of the second is a coordinator's; a lane's is not, and says who may.
func TestASecondCoordinatorIsNoLane(t *testing.T) {
	boundedParallel(t)
	f := twoCoordinators(t)
	f.observeModel(t, "sess-b", f.wtB, "acme-big-5-5")
	f.observeModel(t, "sess-c", f.repo, "acme-big-5-6")
	f.must(t, "sess-b", "claim", "item", "--desc", "d", "--scope", "pkg/b")
	f.must(t, "sess-c", "claim", "own", "--desc", "d", "--scope", "pkg/c")
	first := func() []string {
		return modelLines(f.must(t, "sess-a", "claim", f.orcSlug(), "--desc", "r", "--scope", ".buddy/slot/"+f.orcSlug()))
	}
	if got := first(); len(got) != 1 {
		t.Fatalf("the second's model was counted as a lane's: %q", got)
	}
	if got := modelLines(f.takeSecond(t)); len(got) != 1 {
		t.Fatalf("the second is told at its own claim: %q", got)
	}
	f.observeModel(t, "sess-c", f.repo, "acme-big-5-7")
	out := f.must(t, "sess-b", "decide", "model-pick", "--for", "acme-big-5-7", "--why", "w")
	if !strings.Contains(out, "answered only by the session holding "+f.orcSlug()+" or "+f.orcSlug()+"-<n>") {
		t.Fatalf("a lane's answer: %q", out)
	}
	if out := f.must(t, "sess-c", "decide", "model-pick", "--for", "acme-big-5-7", "--why", "stay"); !strings.Contains(out, "is answered here until") {
		t.Fatalf("the second's answer: %q", out)
	}
	if got := first(); got != nil {
		t.Fatalf("answered, and told again: %q", got)
	}
}
