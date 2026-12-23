//go:build darwin

package cli

// `buddy tidy init --dry-run`, --dry-run on the lists, and the hook line's arm
// (D-300). Two things are owed of a dry run and each is asked on whole trees:
// that it changes nothing at all, and that the pass it speaks of then does
// exactly what it said. The second is the control for the first: a preview that
// printed nothing and touched nothing would pass alone.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

func tidyID(n int) string { return fmt.Sprintf("%08d-7c1e-4b7a-9d53-0a1b2c3d4e5f", n) }

// crowd is the machine after finished(false), with more on it: sessions 1 to n
// ended seven hours ago, 101 three hours ago, 102 still at work, 103 named in a
// note, and a folder of nobody's. No session here wrote a record.
func (m *tidyMachine) crowd(n int) {
	m.t.Helper()
	ends := map[int]time.Duration{101: 3 * time.Hour, 102: 0, 103: 7 * time.Hour}
	for i := 1; i <= n; i++ {
		ends[i] = 7 * time.Hour
	}
	// Every folder first, for the reason finished gives: made one by one between
	// the ledger's rows, the last ones were born after their sessions had ended.
	for i := range ends {
		m.scratch(tidyID(i))
	}
	m.finished(false)
	began := m.now.Add(-7*time.Hour - 10*time.Minute)
	for i, ago := range ends {
		ref := store.ProcRef{PID: 5000 + i, Born: 7}
		m.at(began, func(st *store.Store) {
			if _, err := st.HelloFrom(tidyID(i), "", m.repo, ref, ""); err != nil {
				m.t.Fatal(err)
			}
		})
		if ago > 0 {
			m.at(m.now.Add(-ago), func(st *store.Store) {
				if _, err := st.ByeFrom(tidyID(i), ref, func(store.ProcRef) bool { return false }, false); err != nil {
					m.t.Fatal(err)
				}
			})
		}
		_, pad := m.scratch(tidyID(i))
		m.write(filepath.Join(pad, "x"), strings.Repeat("x", 5000*(1+i%3)))
		m.said(tidyID(i), m.repo, began)
	}
	m.write(filepath.Join(m.h.home, ".buddy", "briefs", "b.md"), "read "+tidyNumber(tidyID(103))+"/scratchpad/x\n")
	m.mkdir(filepath.Join(m.h.tmp, "s", "000000000001"))
}

func (m *tidyMachine) dirs(p string) (out []string) {
	ents, err := os.ReadDir(p)
	if err != nil && !os.IsNotExist(err) {
		m.t.Fatal(err)
	}
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

var tidyNamedRow = regexp.MustCompile(`(?m)^ +[0-9.]+ [KMG]B  (\d{12}), session (\S+) \(`)

// listed is the folder numbers and the sessions a dry run names as going.
func (m *tidyMachine) listed() (nums, ids []string) {
	m.t.Helper()
	_, after, ok := strings.Cut(m.out.String(), "THE FIRST PASS would set aside")
	part, _, ok2 := strings.Cut(after, "WHAT STAYS")
	if !ok || !ok2 {
		m.t.Fatalf("no list in\n%s", m.out)
	}
	for _, r := range tidyNamedRow.FindAllStringSubmatch(part, -1) {
		nums, ids = append(nums, r[1]), append(ids, r[2])
	}
	slices.Sort(nums)
	slices.Sort(ids)
	if want := fmt.Sprintf(" %d folder(s), ", len(nums)); !strings.HasPrefix(part, want) {
		m.t.Fatalf("it names %d and says%.40s", len(nums), part)
	}
	return nums, ids
}

// auto is the hook's pass, run until it had the lock: a child another test has
// forked and not yet exec'd holds a copy of it, and this arm does not wait. Each
// try is a process of its own and reads its input afresh.
func (m *tidyMachine) auto() { m.t.Helper(); m.autoFor("") }

func (m *tidyMachine) autoFor(payload string) {
	m.t.Helper()
	stamp := func() time.Time {
		fi, err := os.Stat(m.h.stampPath())
		if err != nil {
			return time.Time{}
		}
		return fi.ModTime()
	}
	for i := 0; i < 400; i++ {
		m.h.env.Stdin = strings.NewReader(payload)
		if err := m.h.carryOut(tidyFlags{auto: true}); err != nil {
			m.t.Fatal(err)
		}
		if d := m.now.Sub(stamp()); d > -time.Second && d < time.Second {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.t.Fatal("the pass never had the lock")
}

func TestTidyInitDryRunSaysWhatThePassThenDoes(t *testing.T) {
	boundedParallel(t)
	never := func(m *tidyMachine) {
		if err := os.RemoveAll(m.h.dir); err != nil {
			m.t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		given map[string]bool
		grace float64
		ready func(*tidyMachine)
		more  []string // sessions beside the seven-hour ones
		on    bool
		says  []string
	}{
		{"it was never on", nil, 0, never, nil, false, []string{"tidy is OFF and stays off", "is set aside 6 hours after",
			"DISK: 500.0 GB free of 1000.0 GB: not under that", "TO SWITCH IT ON: first the hook line", "then `buddy tidy init`.", "1 stay: its session ended too short a while ago",
			" 8 KB  1 stay: its session has not ended", "1 stay: named in a note", "1 stay: no ledger and no transcript"}},
		{"never on, a shorter grace", map[string]bool{"grace-hours": true}, 2.5, never, []string{tidyID(101)}, false,
			[]string{"is set aside 2.5 hours after", "then `buddy tidy init --grace-hours 2.5`."}},
		{"it was switched off", nil, 0, func(m *tidyMachine) {
			if err := m.h.init(0, 0, nil, true); err != nil {
				m.t.Fatal(err)
			}
		}, nil, false, []string{"tidy is OFF and stays off"}},
		{"it is on, with other settings", map[string]bool{"grace-hours": true}, 2, func(m *tidyMachine) {
			m.write(m.h.stampPath(), "")
			at := m.now.Add(-30 * time.Minute)
			os.Chtimes(m.h.stampPath(), at, at) //nolint:errcheck
		}, []string{tidyID(101)}, true, []string{"tidy is ON and keeps the settings it has: 6 hours, 40 GB", "is set aside 2 hours after",
			"WITH THE 6 HOURS IN FORCE it would be 23 folder(s)", "TO SET IT: `buddy tidy init --grace-hours 2`."}},
		{"it is on, with these", nil, 0, func(*tidyMachine) {}, nil, true, []string{"NOTHING TO SET"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			m.crowd(22) // past the 20 the bare list stops at
			c.ready(m)
			want := []string{tidySess}
			for i := 1; i <= 22; i++ {
				want = append(want, tidyID(i))
			}
			want = append(want, c.more...)
			slices.Sort(want)
			base := filepath.Dir(m.h.home)
			before, was := tidyTreeOf(t, base), m.dirs(filepath.Join(m.h.tmp, "s"))
			m.out.Reset()
			if err := m.h.preview(c.grace, 0, c.given); err != nil {
				t.Fatal(err)
			}
			said := m.out.String()
			if after := tidyTreeOf(t, base); after != before {
				t.Fatalf("the dry run changed something:\n%s\nwas\n%s", after, before)
			}
			if _, on, err := m.h.config(); on != c.on || err != nil || len(m.signals) != 0 {
				t.Fatalf("after a dry run: on=%v %v, signalled %v", on, err, m.signals)
			}
			nums, ids := m.listed()
			if !slices.Equal(ids, want) {
				t.Fatalf("it names\n%v\nwant\n%v\nin\n%s", ids, want, said)
			}
			for _, s := range append(c.says, "DRY RUN: nothing is changed") {
				if !strings.Contains(said, s) {
					t.Errorf("no %q in\n%s", s, said)
				}
			}
			// WHEN: an hour for the pass after the last one, an hour aside.
			first := m.now
			if c.on && len(c.given) > 0 {
				first = m.now.Add(30 * time.Minute)
			}
			if s := fmt.Sprintf("not before %s. What it sets aside is deleted by a later pass: not before %s.", first.Format(tidyMinute), first.Add(time.Hour).Format(tidyMinute)); !strings.Contains(said, s) {
				t.Errorf("no %q in\n%s", s, said)
			}

			// THE CONTROL: the same tree, really switched on, and its first pass.
			if err := m.h.init(c.grace, 0, c.given, false); err != nil {
				t.Fatal(err)
			}
			m.pass(first.Sub(m.now))
			m.auto()
			got := m.dirs(filepath.Join(m.h.dir, "aside"))
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Fatalf("the pass set aside\n%v\nand the dry run named\n%v", got, want)
			}
			var left []string
			for _, n := range was {
				if !slices.Contains(nums, n) {
					left = append(left, n)
				}
			}
			if now := m.dirs(filepath.Join(m.h.tmp, "s")); !slices.Equal(now, left) {
				t.Fatalf("left in place: %v, want %v", now, left)
			}
		})
	}
}

// Switched off with a folder lying aside, the first pass after it is on again
// deletes that folder: the dry run owes that line more than any other.
func TestTidyInitDryRunNamesWhatTheFirstPassDeletes(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	if err := m.h.init(0, 0, nil, true); err != nil {
		t.Fatal(err)
	}
	m.pass(2 * time.Hour)
	base := filepath.Dir(m.h.home)
	before := tidyTreeOf(t, base)
	m.out.Reset()
	if err := m.h.preview(0, 0, nil); err != nil || tidyTreeOf(t, base) != before {
		t.Fatalf("%v, or it changed something", err)
	}
	if !regexp.MustCompile(`set aside, session ` + tidySess + ` \([^)]*\): the next pass deletes it \(none runs while tidy is off\)`).MatchString(m.out.String()) {
		t.Fatalf("not said:\n%s", m.out)
	}
	if err := m.h.init(0, 0, nil, false); err != nil {
		t.Fatal(err)
	}
	if m.auto(); exists(m.aside()) || exists(m.trash()) {
		t.Fatal("control: the first pass did not delete it")
	}
}

// Through the verb itself, where the flag is read: a switch that let init run
// would write the config here, and every hook would find tidy on.
func TestTidyInitDryRunThroughTheVerb(t *testing.T) {
	boundedParallel(t)
	k := newTidyHooks(t)
	base := filepath.Dir(k.home)
	before := tidyTreeOf(t, base)
	out := k.run("tidy", "init", "--dry-run", "--grace-hours", "12", "--low-gb", "5.50")
	for _, v := range []string{"hello", "beat", "busy", "idle", "bye"} {
		if said := k.run(v); said != "" {
			t.Fatalf("%s said %q: it is on", v, said)
		}
	}
	if after := tidyTreeOf(t, base); after != before {
		t.Fatalf("changed:\n%s\nwas\n%s", after, before)
	}
	if !strings.Contains(out, "then `buddy tidy init --grace-hours 12 --low-gb 5.5`.") || !strings.Contains(out, "THE FIRST PASS would set aside 0 folder(s)") {
		t.Fatalf("%s", out)
	}
	// Control: the command it names, typed.
	k.run("tidy", "init", "--grace-hours", "12", "--low-gb", "5.5")
	if tidyTreeOf(t, base) == before {
		t.Fatal("control: init wrote nothing")
	}
}

// What cannot be answered is not answered with "nothing would go".
func TestTidyInitDryRunSaysWhatItCannotSee(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.crowd(1)
	m.openErr, m.free = errors.New("lsof: gone"), 39e9
	if err := m.h.preview(0, 0, nil); err != nil || !strings.Contains(m.out.String(), "stay: nothing is cleared while a check cannot be made: lsof: gone") ||
		!strings.Contains(m.out.String(), "DISK: 39.0 GB free of 1000.0 GB: LOW, so each session start would say it") {
		t.Fatalf("%v\n%s", err, m.out)
	}
	m.openErr = nil
	m.shut(filepath.Join(m.h.tmp, "s"))
	if err := m.h.preview(0, 0, nil); err == nil || !strings.Contains(err.Error(), "cannot say what would go") {
		t.Fatalf("%v\n%s", err, m.out)
	}
	m.write(filepath.Join(m.h.dir, "config.json"), `{"version":1}`)
	if err := m.h.preview(0, 0, nil); err == nil || !strings.Contains(err.Error(), "not one this buddy wrote") {
		t.Fatalf("over a broken config: %v", err)
	}
}

// --dry-run on a list is --yes left out, and leaves no trace: not the note of
// the ignored files either, which is what a later --yes asks for.
func TestTidyDryRunOfAListLeavesNoTrace(t *testing.T) {
	boundedParallel(t)
	for _, on := range []bool{true, false} {
		m := newTidyMachine(t)
		wt := m.lane()
		m.write(filepath.Join(wt, "out", "report.txt"), "one")
		m.h.env.Cwd = m.repo
		if !on {
			if err := m.h.init(0, 0, nil, true); err != nil {
				t.Fatal(err)
			}
		}
		base := filepath.Dir(m.h.home)
		before := tidyTreeOf(t, base)
		for _, f := range []tidyFlags{{scratch: true, dry: true}, {processes: true, dry: true}, {worktrees: true, dry: true}, {dry: true}} {
			if err := m.h.carryOut(f); err != nil {
				t.Fatal(err)
			}
			if after := tidyTreeOf(t, base); after != before {
				t.Fatalf("on=%v: %+v changed something:\n%s\nwas\n%s", on, f, after, before)
			}
		}
		if !strings.Contains(m.out.String(), "nor were the ignored files above noted down") {
			t.Fatalf("not said:\n%s", m.out)
		}
		// Control: the list as it is typed notes them, and only while tidy is on.
		if err := m.h.carryOut(tidyFlags{worktrees: true}); err != nil {
			t.Fatal(err)
		}
		if noted := tidyTreeOf(t, base) != before; noted != on {
			t.Fatalf("on=%v: noted=%v", on, noted)
		}
	}
}

func TestTidyListsEveryFolderWhenAskedForThem(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.crowd(22)
	count := func(f tidyFlags) int {
		m.out.Reset()
		if err := m.h.carryOut(f); err != nil {
			t.Fatal(err)
		}
		return len(tidyNamedRow.FindAllString(m.out.String(), -1))
	}
	if n := count(tidyFlags{scratch: true}); n != 23 || strings.Contains(m.out.String(), "more:") {
		t.Fatalf("--scratch names %d of 23:\n%s", n, m.out)
	}
	if n := count(tidyFlags{}); n != tidyListMost || !strings.Contains(m.out.String(), "and 3 more: `buddy tidy --scratch` names them all") {
		t.Fatalf("control: the bare list names %d:\n%s", n, m.out)
	}
}

// The hook line runs beside its own start's `buddy hello`, which may not have
// written yet that the session is back: the pass leaves that one's folder alone,
// in its place and aside, and no other's.
func TestTidyAutoSparesTheSessionThatIsStarting(t *testing.T) {
	boundedParallel(t)
	start := func(m *tidyMachine, id string) {
		m.autoFor(`{"session_id":"` + id + `","hook_event_name":"SessionStart","source":"resume"}`)
	}
	for _, c := range []struct {
		name, id string
		spared   bool
	}{{"its own start", strings.ToUpper(tidySess), true}, {"another's", tidyPeer, false}, {"a payload with no session", "", false}} {
		m := newTidyMachine(t)
		m.finished(true)
		if start(m, c.id); exists(m.folder) != c.spared {
			t.Fatalf("%s: the folder is there: %v", c.name, exists(m.folder))
		}
		m = newTidyMachine(t)
		m.setAside()
		m.pass(2 * time.Hour)
		if start(m, c.id); exists(m.aside()) != c.spared {
			t.Fatalf("%s: what lies aside is there: %v", c.name, exists(m.aside()))
		}
		m = newTidyMachine(t)
		m.setAside()
		if err := os.Rename(filepath.Dir(m.aside()), m.trash()); err != nil {
			t.Fatal(err)
		}
		if start(m, c.id); exists(m.trash()) != c.spared {
			t.Fatalf("%s: what a killed pass left is there: %v", c.name, exists(m.trash()))
		}
	}
	// Off, the hook's input is not even read.
	m := newTidyMachine(t)
	if err := m.h.init(0, 0, nil, true); err != nil {
		t.Fatal(err)
	}
	in := bytes.NewReader([]byte("{}"))
	m.h.env.Stdin = in
	if err := m.h.carryOut(tidyFlags{auto: true}); err != nil || in.Len() != 2 {
		t.Fatalf("off: %v, %d bytes left", err, in.Len())
	}
}

// A pass Claude Code killed, as it does when a `claude -p` ends, is not taken for
// one that ran: the next start may try again in a quarter of an hour.
func TestTidyAutoTriesAgainSoonAfterAKilledPass(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	during := time.Duration(-1)
	m.onOpen = func(n int) {
		if during < 0 {
			during = m.h.nextPass().Sub(m.now)
		}
	}
	m.auto()
	if during != tidyRetry || m.h.nextPass().Sub(m.now) != tidyEvery {
		t.Fatalf("the next one may run %v after this began and %v after it ended", during, m.h.nextPass().Sub(m.now))
	}
}

// What somebody asked to keep is still kept after --off and on again, and the
// dry run between the two says so.
func TestTidyOffRemembersWhatWasKept(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	if err := m.h.keepPath(m.config(nil), true, m.folder); err != nil {
		t.Fatal(err)
	}
	if err := m.h.init(0, 0, nil, true); err != nil {
		t.Fatal(err)
	}
	if _, on, err := m.h.config(); on || err != nil {
		t.Fatalf("control: off: %v %v", on, err)
	}
	m.out.Reset()
	if err := m.h.preview(0, 0, nil); err != nil || !strings.Contains(m.out.String(), "1 stay: you asked to keep it") {
		t.Fatalf("%v\n%s", err, m.out)
	}
	if err := m.h.init(0, 0, nil, false); err != nil {
		t.Fatal(err)
	}
	if m.auto(); !exists(m.folder) || !slices.Equal(m.config(nil).Keep, []string{m.folder}) {
		t.Fatalf("kept: %v, there: %v", m.config(nil).Keep, exists(m.folder))
	}
	// What cannot be read may name something, so nothing is switched on over it.
	if err := m.h.init(0, 0, nil, true); err != nil {
		t.Fatal(err)
	}
	m.write(m.h.offPath(), "{")
	if err := m.h.init(0, 0, nil, false); err == nil || !strings.Contains(err.Error(), "may name what you asked to keep") || exists(filepath.Join(m.h.dir, "config.json")) {
		t.Fatalf("switched on over it: %v", err)
	}
}

// The pass is a child of the Claude process that started it, and lives longer
// than any other hook: never asked to quit.
func TestTidyDoesNotTakeItsOwnPassForALeftover(t *testing.T) {
	for _, c := range []struct {
		comm          string
		names         []string
		spared, alien bool
	}{
		{"buddy", nil, true, false},
		{"", []string{"buddy worker"}, true, false},
		{"", []string{"/Users/x/bin/buddy"}, true, false},
		{"claude", nil, true, true},
		{"buddyhelper", nil, false, false},
	} {
		// Spared, and still on the record: a program may carry the name, and
		// while it runs its session's folder stays.
		if tidySpared(c.comm, c.names) != c.spared || tidyForeign(c.comm, c.names) != c.alien {
			t.Errorf("%q %v", c.comm, c.names)
		}
	}
}

// Off and on again is not back to the first settings: 24 hours came back as 6.
func TestTidyOffRemembersTheSettings(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	if err := m.h.init(24, 7, map[string]bool{"grace-hours": true, "low-gb": true}, false); err != nil {
		t.Fatal(err)
	}
	if err := m.h.init(0, 0, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := m.h.init(0, 9, map[string]bool{"low-gb": true}, false); err != nil {
		t.Fatal(err)
	}
	if c := m.config(nil); c.GraceHours != 24 || c.LowGB != 9 {
		t.Fatalf("%+v", c)
	}
	// What --off made of a config is init's to read and never to remove: one typed
	// while init was at its end had just made it.
	if !exists(m.h.offPath()) {
		t.Fatal("config.off.json was removed")
	}
}

// A --keep that had read "on" before --off writes the config back behind it: off
// looks once more when it has the lock.
func TestTidyOffIsNotUndoneByAKeepUnderWay(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	path := filepath.Join(m.h.dir, "config.json")
	config := m.read(path)
	release, ok := m.h.lock("lock", 10*time.Second)
	if !ok {
		t.Fatal("no lock")
	}
	back := make(chan bool, 1)
	go func() {
		defer release()
		for i := 0; i < 1000 && exists(path); i++ {
			time.Sleep(5 * time.Millisecond)
		}
		back <- !exists(path) && os.WriteFile(path, []byte(config), 0o600) == nil
	}()
	m.h.wait = 10 * time.Second
	if err := m.h.init(0, 0, nil, true); err != nil || !<-back || exists(path) || !exists(m.h.offPath()) {
		t.Fatalf("%v: on again: %v", err, exists(path))
	}
}
