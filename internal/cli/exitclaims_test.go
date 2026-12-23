package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// A session that exits leaves no claims behind (D-301), end to end: what the
// SessionEnd hook's payload has to say before `bye` frees anything, and the
// words for a claim whose holder ended without that.

// sessionEnd is a SessionEnd payload with these fields over the documented
// ones; a nil value drops the field.
func sessionEnd(session, cwd string, over map[string]any) string {
	in := map[string]any{"session_id": session, "cwd": cwd, "hook_event_name": "SessionEnd",
		"transcript_path": "/nowhere.jsonl", "reason": "prompt_input_exit"}
	for k, v := range over {
		if v == nil {
			delete(in, k)
			continue
		}
		in[k] = v
	}
	b, _ := json.Marshal(in)
	return string(b)
}

// exitFixture has sess-a holding internal/api from harness process 100, and
// sess-b, a peer with no claim of its own.
func exitFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.initAndHello(t)
	f.asProcess(100, 1, func() {
		if _, errw, code := f.run(t, f.repo, hookJSON("sess-a", f.repo, "", ""), "hello", "--label", "alpha"); code != 0 {
			t.Fatal(errw)
		}
	})
	if _, errw, code := f.run(t, f.repo, "", "claim", "api-work", "--session", "sess-a", "--desc", "x", "--scope", "internal/api"); code != 0 {
		t.Fatal(errw)
	}
	return f
}

func (f *fixture) peerDenied(t *testing.T) bool {
	t.Helper()
	out, _, _ := f.run(t, f.repo, hookJSON("sess-b", f.repo, "Edit", f.repo+"/internal/api/x.go"), "gate")
	_, denied := decodeDeny(t, out)
	return denied
}

func TestASessionEndFreesClaimsOnlyWhenItSaysTheProcessExits(t *testing.T) {
	for _, tc := range []struct {
		name  string
		over  map[string]any
		freed bool
	}{
		{"prompt_input_exit", nil, true}, // the positive control of every row below
		{"clear", map[string]any{"reason": "clear"}, false},
		{"resume", map[string]any{"reason": "resume"}, false},
		{"logout", map[string]any{"reason": "logout"}, false},
		{"other", map[string]any{"reason": "other"}, false},
		{"a reason nobody knows yet", map[string]any{"reason": "moved_to_background"}, false},
		{"no reason", map[string]any{"reason": nil}, false},
		{"a reason that is no string", map[string]any{"reason": map[string]any{"why": "prompt_input_exit"}}, false},
		{"another event", map[string]any{"hook_event_name": "Stop"}, false},
		{"no event", map[string]any{"hook_event_name": nil}, false},
		{"a subagent's", map[string]any{"agent_id": "agent-1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			boundedParallel(t)
			f := exitFixture(t)
			if !f.peerDenied(t) {
				t.Fatal("premise: the claim refuses the peer while its holder lives")
			}
			f.asProcess(100, 1, func() {
				if out, errw, code := f.run(t, f.repo, sessionEnd("sess-a", f.repo, tc.over), "bye"); code != 0 || out != "" || errw != "" {
					t.Fatalf("bye: %d %q %q", code, out, errw)
				}
			})
			roster, _, _ := f.run(t, f.repo, "", "sessions", "--all")
			if !strings.Contains(rowFor(roster, "alpha"), "ended") {
				t.Fatalf("the session ends either way:\n%s", roster)
			}
			// Nothing but the gate has run since: no hello, claim or sweep.
			if denied := f.peerDenied(t); denied == tc.freed {
				t.Fatalf("peer denied %v, claims freed %v", denied, tc.freed)
			}
		})
	}
}

// What the payload cannot vouch for, with a reason that is an exit in every
// row: a live second process, an unbound session, and a typed bye.
func TestAnExitTheProcessesDoNotConfirmKeepsTheClaims(t *testing.T) {
	boundedParallel(t)
	f := exitFixture(t)
	f.asProcess(200, 2, func() {
		f.run(t, f.repo, hookJSON("sess-a", f.repo, "Read", ""), "beat")
	})
	f.asProcess(100, 1, func() {
		if _, errw, _ := f.run(t, f.repo, sessionEnd("sess-a", f.repo, nil), "bye"); !strings.Contains(errw, "stays live") {
			t.Fatalf("process 200 keeps the session: %q", errw)
		}
	})
	if !f.peerDenied(t) {
		t.Fatal("process 200 is still working under the claim")
	}
	f.kill(100)
	f.asProcess(200, 2, func() { f.run(t, f.repo, sessionEnd("sess-a", f.repo, nil), "bye") })
	if f.peerDenied(t) {
		t.Fatal("control: the last process's exit frees them")
	}

	for name, end := range map[string]func(f *fixture){
		// Leaving the prompt of an attached background lane may only detach.
		"a --bg worker": func(f *fixture) {
			f.retitled = true
			f.asProcess(100, 1, func() { f.run(t, f.repo, sessionEnd("sess-a", f.repo, nil), "bye") })
			f.retitled = false
		},
		// No anchor (off darwin, an npm-installed harness): nothing to match.
		"no anchor": func(f *fixture) { f.kill(100); f.run(t, f.repo, sessionEnd("sess-a", f.repo, nil), "bye") },
		"typed":     func(f *fixture) { f.kill(100); f.run(t, f.repo, "", "bye", "sess-a") },
		"forced":    func(f *fixture) { f.run(t, f.repo, "", "bye", "sess-a", "--force") },
	} {
		f := exitFixture(t)
		end(f)
		roster, _, _ := f.run(t, f.repo, "", "sessions", "--all")
		if !strings.Contains(rowFor(roster, "alpha"), "ended") || !f.peerDenied(t) {
			t.Fatalf("%s: must end the session and leave its claims:\n%s", name, roster)
		}
	}
}

// Both ledgers (D-193): each frees by its own registrations, and the fleet
// never against a live process only the home knows of.
func TestBothLedgersFreeAConfirmedExit(t *testing.T) {
	fleetOpen := func(t *testing.T, fe *fleetEnv) bool {
		out, _, _ := fe.as(t, "orc-1", fe.repo, "fleet", "ls", "item-1")
		return strings.Contains(out, "item-1") && strings.Contains(out, "open")
	}
	setup := func(t *testing.T) *fleetEnv {
		fe, _ := bothEnv(t)
		fe.asProcess(100, 1, func() { fe.hook(t, "hello", "sess-x", fe.repo) })
		if _, errw, code := fe.as(t, "sess-x", fe.repo, "fleet", "claim", "item-1", "--desc", "x", "--scope", ".buddy/slot/item-1"); code != 0 {
			t.Fatal(errw)
		}
		return fe
	}
	exit := func(t *testing.T, fe *fleetEnv, reason string) {
		fe.asProcess(100, 1, func() {
			fe.run(t, fe.repo, sessionEnd("sess-x", fe.repo, map[string]any{"reason": reason}), "bye")
		})
	}
	t.Run("confirmed", func(t *testing.T) {
		boundedParallel(t)
		fe := setup(t)
		if !fleetOpen(t, fe) {
			t.Fatal("premise: the fleet claim is open")
		}
		exit(t, fe, "prompt_input_exit")
		if fleetOpen(t, fe) {
			t.Fatal("a confirmed exit frees the fleet's claims too")
		}
	})
	t.Run("not an exit", func(t *testing.T) {
		boundedParallel(t)
		fe := setup(t)
		exit(t, fe, "clear")
		if !fleetOpen(t, fe) {
			t.Fatal("/clear keeps the process: the fleet's claims stay")
		}
	})
	t.Run("a second process only the home knows", func(t *testing.T) {
		boundedParallel(t)
		fe := setup(t)
		delete(fe.env, EnvFleet) // process 200 reaches the home ledger alone
		fe.asProcess(200, 2, func() { fe.hook(t, "beat", "sess-x", fe.repo) })
		fe.env[EnvFleet] = "inv"
		exit(t, fe, "prompt_input_exit")
		if row := homeRow(t, fe, "sess-x"); strings.Contains(row, "ended") {
			t.Fatalf("premise: the home knows process 200: %q", row)
		}
		if !fleetOpen(t, fe) {
			t.Fatal("the home knows a live process, so the fleet must not free")
		}
	})
}

// The home never frees against a live process only the fleet knows of (a
// session resumed from another repository), nor beside a fleet it cannot read;
// and the fleet never frees on the word of a home that does not know the
// session. The control is the same exit with process 200 gone.
func TestTheHomeFreesOnlyWhatTheFleetDoesNotContradict(t *testing.T) {
	boundedParallel(t)
	setup := func(t *testing.T) *fleetEnv {
		fe, _ := bothEnv(t)
		fe.asProcess(100, 1, func() { fe.hook(t, "hello", "sess-x", fe.repo) })
		if _, errw, code := fe.as(t, "sess-x", fe.repo, "claim", "api-work", "--desc", "x", "--scope", "internal/api"); code != 0 {
			t.Fatal(errw)
		}
		return fe
	}
	exit := func(t *testing.T, fe *fleetEnv) {
		fe.asProcess(100, 1, func() { fe.run(t, fe.repo, sessionEnd("sess-x", fe.repo, nil), "bye") })
	}
	for _, tc := range []struct {
		name  string
		alive bool
		freed bool
	}{{"process 200 alive", true, false}, {"control: process 200 gone", false, true}} {
		fe := setup(t)
		lane := fe.mkdirPlain(t, "elsewhere") // no home ledger: the fleet alone
		fe.asProcess(200, 2, func() { fe.hook(t, "beat", "sess-x", lane) })
		if !tc.alive {
			fe.kill(200)
		}
		exit(t, fe)
		if fe.peerDenied(t) == tc.freed {
			t.Fatalf("%s: want freed %v", tc.name, tc.freed)
		}
	}
	// Registered in the fleet alone, and its exit fires in the repository.
	fe, _ := bothEnv(t)
	lane := fe.mkdirPlain(t, "lane")
	fe.asProcess(100, 1, func() { fe.hook(t, "hello", "sess-x", lane) })
	if _, errw, code := fe.as(t, "sess-x", lane, "claim", "item-1", "--desc", "x", "--scope", ".buddy/slot/item-1"); code != 0 {
		t.Fatal(errw)
	}
	exit(t, fe)
	if row := fleetRow(t, fe, "sess-x"); !strings.Contains(row, "ended") {
		t.Fatalf("premise: the exit ends the fleet row: %q", row)
	}
	if out, _, _ := fe.as(t, "orc-1", fe.repo, "fleet", "ls", "item-1"); !strings.Contains(out, "open ENDED") {
		t.Fatalf("a home that does not know the session vouches for nothing:\n%s", out)
	}

	fe = setup(t)
	fe.env[EnvFleet] = "no-such-fleet"
	exit(t, fe)
	if row := homeRow(t, fe, "sess-x"); !strings.Contains(row, "ended") || !fe.peerDenied(t) {
		t.Fatalf("a fleet that cannot be read confirms nothing, and the session still ends: %q", row)
	}
}

// A holder that ended without a confirmed exit: every view says so at any age
// and names what frees the claim, and what each names does free it.
func TestAnEndedHoldersClaimNamesWhatFreesIt(t *testing.T) {
	boundedParallel(t)
	const remedy = "a plain `buddy sweep` frees it, and so does any successful `buddy claim`"
	f := exitFixture(t)
	if ls, _, _ := f.run(t, f.repo, "", "ls", "api-work"); strings.Contains(ls, "ENDED") {
		t.Fatalf("control: a live holder's row:\n%s", ls)
	}
	f.asProcess(100, 1, func() {
		f.run(t, f.repo, sessionEnd("sess-a", f.repo, map[string]any{"reason": "other"}), "bye")
	})
	for _, age := range []time.Duration{time.Minute, 2 * time.Hour} {
		f.clock = f.clock.Add(age)
		for _, args := range [][]string{{"who", "sess-a"}, {"who", "sess-a", "--exit"}, {"whose", "internal/api/x.go"}} {
			out, _, _ := f.run(t, f.repo, "", args...)
			if !strings.Contains(out, remedy) || strings.Contains(out, "ask the operator") {
				t.Fatalf("%v at %v:\n%s", args, age, out)
			}
		}
		if ls, _, _ := f.run(t, f.repo, "", "ls", "api-work"); !strings.Contains(ls, "open ENDED") {
			t.Fatalf("ls at %v:\n%s", age, ls)
		}
	}
	// The failed release: the holder's own id, then a peer's.
	_, errw, code := f.run(t, f.repo, "", "release", "api-work", "--session", "sess-a")
	if code != 1 || !strings.Contains(errw, `"api-work" is still open: `) || !strings.Contains(errw, remedy) {
		t.Fatalf("release as the ended session: %d\n%s", code, errw)
	}
	_, errw, code = f.run(t, f.repo, "", "release", "api-work", "--session", "sess-b")
	if code != 1 || !strings.Contains(errw, "which has ENDED") || !strings.Contains(errw, "a plain `sweep` of this ledger") || strings.Contains(errw, "--force") {
		t.Fatalf("release as a peer: %d\n%s", code, errw)
	}
	// What they name, run as printed.
	if out, errw, code := f.run(t, f.repo, "", "sweep"); code != 0 {
		t.Fatalf("%s%s", out, errw)
	}
	if f.peerDenied(t) {
		t.Fatal("a plain sweep must free it")
	}
	_, errw, _ = f.run(t, f.repo, "", "release", "api-work", "--session", "sess-a")
	if !strings.Contains(errw, `"api-work" is already orphaned`) || strings.Contains(errw, "still open") {
		t.Fatalf("release of a freed claim:\n%s", errw)
	}
	// Taken since by a peer: its own is closed, and the slug is not free.
	if _, errw, code := f.run(t, f.repo, "", "claim", "api-work", "--session", "sess-b", "--desc", "x", "--scope", "internal/api"); code != 0 {
		t.Fatal(errw)
	}
	_, errw, _ = f.run(t, f.repo, "", "release", "api-work", "--session", "sess-a")
	if !strings.Contains(errw, "already orphaned (the slug is open, held by bravo)") {
		t.Fatalf("release of a slug a peer holds now:\n%s", errw)
	}
	f.run(t, f.repo, "", "bye", "sess-b", "--force")
	_, errw, _ = f.run(t, f.repo, "", "release", "api-work", "--session", "sess-a")
	if !strings.Contains(errw, "held by bravo, which has ENDED too: "+remedy) {
		t.Fatalf("release of a slug an ended peer still holds:\n%s", errw)
	}
	f.run(t, f.repo, "", "sweep")
	f.run(t, f.repo, "", "hello", "--session", "sess-b")
	// The ended session is back and holds the slug itself: no sweep frees that.
	err := endedRelease(nil, Env{}, errors.New("other"), nil)
	if err == nil || err.Error() != "other" {
		t.Fatalf("control: another refusal passes untouched: %v", err)
	}
	f.run(t, f.repo, "", "hello", "--session", "sess-a")
	f.run(t, f.repo, "", "claim", "api-work", "--session", "sess-a", "--desc", "x", "--scope", "internal/api")
	st, _, oerr := openRepo(f.repo, Env{Getenv: func(string) string { return "" }})
	if oerr != nil {
		t.Fatal(oerr)
	}
	err = endedRelease(st, Env{}, errEnded{"it had ended", "sess-a"}, []string{"api-work"})
	st.Close()
	if strings.Contains(err.Error(), "still open") || !strings.Contains(err.Error(), "is open, held by alpha") {
		t.Fatalf("a claim taken after the refusal read as the ended one's: %v", err)
	}
	f.run(t, f.repo, "", "bye", "sess-a", "--force")
	f.run(t, f.repo, "", "claim", "handed-on", "--session", "sess-b", "--desc", "x", "--scope", "docs")
	_, errw, _ = f.run(t, f.repo, "", "release", "handed-on", "--session", "sess-a")
	if !strings.Contains(errw, `"handed-on" is not this session's (the slug is open, held by bravo)`) {
		t.Fatalf("release of a claim that is a peer's:\n%s", errw)
	}
	// Control: an ended session naming a claim it never held is told only that
	// it ended.
	_, errw, _ = f.run(t, f.repo, "", "release", "no-such", "--session", "sess-a")
	if !strings.Contains(errw, "has ended") || strings.Contains(errw, "nothing") {
		t.Fatalf("control:\n%s", errw)
	}
}

// The remedy's other half: any successful claim, of another path entirely.
func TestAnySuccessfulClaimFreesAnEndedHolders(t *testing.T) {
	boundedParallel(t)
	f := exitFixture(t)
	f.run(t, f.repo, "", "bye", "sess-a", "--force")
	if !f.peerDenied(t) {
		t.Fatal("premise: still open after a forced bye")
	}
	if _, errw, code := f.run(t, f.repo, "", "claim", "docs", "--session", "sess-b", "--desc", "x", "--scope", "docs"); code != 0 {
		t.Fatal(errw)
	}
	if f.peerDenied(t) {
		t.Fatal("a successful claim must free it")
	}
}

// The remedy names the ledger the verb is forced to (buddyCmd): a bare sweep
// from a repository acts in the repository's.
func TestEndedRemedyNamesTheForcedFleet(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	c := store.ClaimInfo{Slug: "item-1", State: "open", Renewed: now, Scopes: []string{".buddy/slot/item-1"},
		Owner: store.SessionInfo{SessionID: "s", LastSeen: now, Ended: now}}
	for _, tc := range []struct {
		env  Env
		want string
	}{{Env{}, "`buddy sweep`"}, {Env{fleetOnly: true}, "`buddy fleet sweep`"}} {
		if got := (holders{env: tc.env}).judge(now, c).rowNote(now); !strings.Contains(got, tc.want) {
			t.Fatalf("want %s in %q", tc.want, got)
		}
	}
}
