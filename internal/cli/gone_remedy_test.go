package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// Issue #75. A lane killed with no bye (a herdr crash, a pane closed without
// SessionEnd: 68 of 119 closes on one fleet, D-091) leaves its claims open, and
// every remedy the refusals named did nothing for a day: `sweep --force`
// orphans only sessions silent past ForceAfter (24h), and a bare `buddy release`
// from a shared checkout cannot tell who is calling. What does work is a plain
// `buddy bye <id>` (every process it registered is gone, so nothing refuses
// it) and then a plain `buddy sweep`, which orphans ended sessions' claims.
//
// So every view that judges the holder GONE names exactly that, and the test
// then RUNS what it named and watches the claim go. A live holder and a silent
// one (its process still running) are the controls: neither is named for bye,
// because a bye there would end a session that may still be working, and the
// GONE arm must be the only one that says it.
func TestAGoneHolderIsNamedForByeAndThatFreesIt(t *testing.T) {
	boundedParallel(t)
	f := newFixture(t)
	f.initAndHello(t)
	f.asProcess(300, 3, func() {
		if _, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "hello"); code != 0 {
			t.Fatalf("hello: %s", errw)
		}
	})
	f.claimFor(t, "sess-a", "held", "holding", "internal/api")
	f.stage(t, f.wtB, "internal/api/x.go")

	views := func() map[string]string {
		v := map[string]string{}
		out, _, _ := f.run(t, f.wtB, hookJSON("sess-b", f.wtB, "Edit", filepath.Join(f.wtB, "internal/api/x.go")), "gate")
		reason, denied := decodeDeny(t, out)
		if !denied {
			t.Fatalf("the gate must deny whatever the words say:\n%s", out)
		}
		v["gate"] = reason
		out, _, code := f.run(t, f.wtB, "", "claim", "wants", "--session", "sess-b", "--desc", "w", "--scope", "internal/api")
		if code == 0 {
			t.Fatal("the claim must refuse whatever the words say (D-022)")
		}
		v["refusal"] = out
		v["dry run"], _, _ = f.run(t, f.wtB, "", "claim", "wants", "--dry-run", "--session", "sess-b", "--scope", "internal/api")
		whose, _, _ := f.run(t, f.repo, "", "whose", "internal/api/x.go")
		v["whose"] = rowWith(t, whose, "held")
		who, _, _ := f.run(t, f.repo, "", "who", "sess-a")
		v["who"] = rowWith(t, who, "held")
		f.asSession("sess-b", func() { _, v["commit gate"], _ = f.run(t, f.wtB, "", "commit-gate") })
		return v
	}
	const bye = "buddy bye sess-a"
	const resume = "but first, it may be a background lane: if claude agents lists it, claude attach <the first 8 hex of its id> may resume it, claims held"
	noBye := func(phase string, v map[string]string) {
		t.Helper()
		for name, out := range v {
			if strings.Contains(out, "buddy bye") {
				t.Fatalf("%s, %s: a holder whose process runs is never named for bye:\n%s", phase, name, out)
			}
			if strings.Contains(out, "claude attach") {
				t.Fatalf("%s, %s: a holder whose process runs is not a stopped lane to resume:\n%s", phase, name, out)
			}
		}
	}

	noBye("live", views())
	// Silent: past StaleAfter with no beat, its process still running. The
	// STALE arm fires (the control that the views below are armed at all) and
	// still says nothing of bye.
	f.clock = f.clock.Add(store.StaleAfter + time.Minute)
	v := views()
	if !strings.Contains(v["refusal"], "STALE") || !strings.Contains(v["commit gate"], "SILENT") {
		t.Fatalf("silent control: the STALE arms must fire:\n%s\n%s", v["refusal"], v["commit gate"])
	}
	noBye("silent", v)

	f.kill(300)
	v = views()
	for _, name := range []string{"gate", "refusal", "dry run", "whose", "who", "commit gate"} {
		if !strings.Contains(v[name], bye) || !strings.Contains(v[name], "buddy sweep") {
			t.Fatalf("GONE, %s: want %q and then a sweep in:\n%s", name, bye, v[name])
		}
		// D-261 R2(a): the resumable clause rides every GONE view, BEFORE
		// the bye is acted on ("but first"), whatever the row's pane.
		if !strings.Contains(v[name], resume) {
			t.Fatalf("GONE, %s: want the resumable-lane clause %q in:\n%s", name, resume, v[name])
		}
		if strings.Contains(v[name], "--force") {
			t.Fatalf("GONE, %s: the remedy needs no --force, and naming it would teach the form that ends a live session:\n%s", name, v[name])
		}
	}

	// The remedy, exactly as named, from a terminal (no hook input).
	if _, errw, code := f.run(t, f.repo, "", "bye", "sess-a"); code != 0 {
		t.Fatalf("the named bye: %s", errw)
	}
	if _, errw, code := f.run(t, f.repo, "", "sweep"); code != 0 {
		t.Fatalf("the named sweep: %s", errw)
	}
	if out, errw, code := f.run(t, f.wtB, "", "claim", "wants", "--session", "sess-b", "--desc", "w", "--scope", "internal/api"); code != 0 {
		t.Fatalf("after the named remedy the scope must be free:\n%s%s", out, errw)
	}
}

// An id the reader cannot paste back as a command is named, not printed as
// one: a newline the fence would alter, and a leading dash `bye` would read as
// a flag (`buddy bye --help` prints the usage and ends nothing). The plain id
// is the positive control that the command form is still written.
func TestByeRemedyWritesACommandOnlyWhenItPastesBack(t *testing.T) {
	if got := byeRemedy("sess-a"); !strings.HasPrefix(got, "buddy bye sess-a, then a plain buddy sweep; but first,") {
		t.Fatalf("control: a plain id is written as the command: %q", got)
	}
	for _, id := range []string{"--help", "-x", "a\nb", ""} {
		if got := byeRemedy(id); !strings.Contains(got, "<the holder's id>") {
			t.Fatalf("id %q must be named, not written as a command: %q", id, got)
		}
	}
}

// The resume byeRemedy names (D-261 R2(a)) writes `claude attach <8hex>` only
// from eight lowercase hex characters, the short id `claude --bg` prints: a
// Claude session id is the control, and every other shape is named, so nothing
// but [0-9a-f] from the id reaches the line beside the bye (invariant 9).
func TestByeRemedyNamesTheResumeBeforeTheBye(t *testing.T) {
	for _, c := range []struct{ id, attach string }{
		{"861bb621-0c5e-4f7a-9d1b-2b3c4d5e6f70", "claude attach 861bb621 "},
		{"deadbeef", "claude attach deadbeef "},
		{"deadbeef\nfake row", "claude attach deadbeef "},
		{"861BB621-0c5e-4f7a-9d1b-2b3c4d5e6f70", "claude attach <the first 8 hex of its id> "},
		{"861bb62", "claude attach <the first 8 hex of its id> "},
		{"861bb62;-rf", "claude attach <the first 8 hex of its id> "},
		{"sess-a", "claude attach <the first 8 hex of its id> "},
		{"", "claude attach <the first 8 hex of its id> "},
	} {
		got := byeRemedy(c.id)
		if !strings.Contains(got, c.attach) || !strings.Contains(got, "if claude agents lists it") {
			t.Errorf("byeRemedy(%q): want %q in %q", c.id, c.attach, got)
		}
		if strings.ContainsAny(got, "\n\r") {
			t.Errorf("byeRemedy(%q) spans lines: %q", c.id, got)
		}
		if i, j := strings.Index(got, "but first"), strings.Index(got, "claude attach"); i < 0 || j < i {
			t.Errorf("byeRemedy(%q): the resume must be said as the step before the bye: %q", c.id, got)
		}
	}
}
