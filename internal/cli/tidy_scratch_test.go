//go:build darwin

package cli

// Moving, giving back and deleting (D-300), on a machine of the test's own
// (tidy_test.go). Each test that something is KEPT or COMES BACK also shows, in
// the same machine or beside it, that the same folder goes when the one thing
// it is about is taken away.

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

func (m *tidyMachine) aside() string { return filepath.Join(m.h.asideDir(tidySess), "tree") }
func (m *tidyMachine) trash() string { return filepath.Join(m.h.dir, "trash", tidySess) }

func (m *tidyMachine) log() string {
	b, _ := os.ReadFile(filepath.Join(m.h.dir, "log"))
	return string(b)
}

func (m *tidyMachine) comesBack() string {
	return m.h.start(tidySess, m.pad, m.transcript(tidySess), m.repo, harnessProc{Ref: store.ProcRef{PID: 4200, Born: 88}})
}

// setAside is a finished session whose folder one pass has moved.
func (m *tidyMachine) setAside() {
	m.t.Helper()
	m.finished(true)
	if d := m.clear(); len(d.Aside) != 1 || len(d.Deleted) != 0 || len(d.Failed) != 0 {
		m.t.Fatalf("the first pass did %+v", d)
	}
	if exists(m.folder) || !exists(filepath.Join(m.aside(), "scratchpad", "notes", "a.txt")) {
		m.t.Fatal("the folder was not moved whole")
	}
}

func (m *tidyMachine) read(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func TestTidySetsAsideAndDeletesAnHourLater(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	for _, wait := range []time.Duration{0, 59 * time.Minute} {
		m.pass(wait)
		if d := m.clear(); len(d.Deleted) != 0 || !exists(m.aside()) {
			t.Fatalf("deleted %s after the move: %+v", wait, d)
		}
	}
	m.pass(2 * time.Minute)
	d := m.clear()
	if len(d.Deleted) != 1 || len(d.Failed) != 0 || exists(m.h.asideDir(tidySess)) || exists(m.trash()) || exists(m.folder) {
		t.Fatalf("not deleted: %+v", d)
	}
	for _, act := range []string{"set-aside session=" + tidySess, "delete session=" + tidySess, m.folder} {
		if !strings.Contains(m.log(), act) {
			t.Fatalf("the log lacks %q:\n%s", act, m.log())
		}
	}
	for _, p := range []string{m.transcript(tidySess), filepath.Join(m.repo, "f"), m.ledger(), m.h.recordPath(tidySess)} {
		if !exists(p) {
			t.Fatalf("%s went with it", p)
		}
	}
}

// Nothing in the tree leads the deletion out of it, and read-only directories,
// as a module cache has, do not stop it.
func TestTidyDeletesOnlyWhatIsInTheFolder(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	outside := filepath.Join(m.h.home, "mine")
	m.write(filepath.Join(outside, "keep.txt"), "mine")
	for from, to := range map[string]string{"dir": outside, "file": filepath.Join(outside, "keep.txt"), "up": "../../../../home/mine"} {
		if err := os.Symlink(to, filepath.Join(m.pad, from)); err != nil {
			t.Fatal(err)
		}
	}
	ro := filepath.Join(m.pad, "mod", "x@v1")
	m.write(filepath.Join(ro, "x.go"), "package x")
	os.Chmod(ro, 0o500) //nolint:errcheck
	t.Cleanup(func() {
		for _, r := range []string{m.folder, m.aside(), filepath.Join(m.trash(), "tree")} {
			os.Chmod(filepath.Join(r, "scratchpad", "mod", "x@v1"), 0o700) //nolint:errcheck
		}
	})
	m.clear()
	m.pass(2 * time.Hour)
	if d := m.clear(); len(d.Deleted) != 1 || len(d.Failed) != 0 || exists(m.trash()) {
		t.Fatalf("control: not deleted: %+v", d)
	}
	if got := m.read(filepath.Join(outside, "keep.txt")); got != "mine" {
		t.Fatalf("a link led the deletion out: %s", got)
	}
}

func TestTidyGivesAReturningSessionItsFolder(t *testing.T) {
	boundedParallel(t)
	notes := func(m *tidyMachine) string { return filepath.Join(m.pad, "notes", "a.txt") }
	for _, c := range []struct {
		name  string
		now   func(m *tidyMachine) // what stands at s/<n> when it is back
		whole bool
	}{
		{"nothing stands there", func(*tidyMachine) {}, true},
		{"Claude Code made it again, empty", func(m *tidyMachine) { m.mkdir(m.pad) }, true},
		{"and something else is in it already", func(m *tidyMachine) {
			m.write(filepath.Join(m.pad, "new.txt"), "new")
			m.write(filepath.Join(m.pad, "notes", "b.txt"), "new")
		}, true},
		{"a file of the same name is in it", func(m *tidyMachine) { m.write(notes(m), "new") }, false},
		{"a link stands where a directory was", func(m *tidyMachine) {
			m.mkdir(m.pad)
			m.mkdir(filepath.Join(m.h.home, "elsewhere"))
			os.Symlink(filepath.Join(m.h.home, "elsewhere"), filepath.Join(m.pad, "notes")) //nolint:errcheck
		}, false},
	} {
		for _, how := range []string{"hello", "a tool call"} {
			t.Run(c.name+", by "+how, func(t *testing.T) {
				m := newTidyMachine(t)
				m.setAside()
				old := m.read(filepath.Join(m.aside(), "scratchpad", "notes", "a.txt"))
				c.now(m)
				said := ""
				if how == "hello" {
					said = m.comesBack()
				} else {
					m.h.wake(tidySess, tidySess)
				}
				if c.whole {
					if m.read(notes(m)) != old || exists(m.h.asideDir(tidySess)) {
						t.Fatalf("not given back: %s", m.read(notes(m)))
					}
				} else if m.read(filepath.Join(m.aside(), "scratchpad", "notes", "a.txt")) != old {
					t.Fatal("what could not go back was lost")
				}
				if exists(filepath.Join(m.h.home, "elsewhere", "a.txt")) {
					t.Fatal("it went through a link")
				}
				for _, n := range []string{"new.txt", "notes/b.txt"} {
					if p := filepath.Join(m.pad, n); strings.Contains(c.name, "something else") && m.read(p) != "new" {
						t.Fatalf("%s was overwritten", p)
					}
				}
				if how == "hello" && (!strings.Contains(said, "BUDDY: this session's scratch folder had been set aside") || strings.Contains(said, m.aside()) == c.whole) {
					t.Fatalf("said %q", said)
				}
				// However long it waits: kept while the session is back, and
				// what could not be given back is never deleted at all.
				for range 3 {
					m.pass(20 * time.Hour)
					m.clear()
				}
				if c.whole && m.read(notes(m)) != old {
					t.Fatal("a session that came back lost its files")
				}
				if !c.whole && !exists(filepath.Join(m.aside(), "scratchpad", "notes", "a.txt")) {
					t.Fatal("what could not be given back was deleted")
				}
			})
		}
	}
}

// A session whose folder came back and that ends again is a finished session.
func TestTidyClearsAFolderThatCameBackOnceItsSessionEndsAgain(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	m.mkdir(m.pad)
	m.comesBack()
	m.at(m.now, func(st *store.Store) { st.HelloFrom(tidySess, "", m.repo, store.ProcRef{}, "") }) //nolint:errcheck
	m.pass(time.Minute)
	m.h.scan(tidySess, harnessProc{}, true)
	m.at(m.now, func(st *store.Store) {
		st.ByeFrom(tidySess, store.ProcRef{}, func(store.ProcRef) bool { return false }, true) //nolint:errcheck
	})
	m.pass(5 * time.Hour)
	if why := m.keep(); !strings.Contains(why, "ended only") {
		t.Fatalf("kept because %q", why)
	}
	m.pass(2 * time.Hour)
	if d := m.clear(); len(d.Aside) != 1 {
		t.Fatalf("it stays for good: %q %+v", m.keep(), d)
	}
}

func TestTidyWaitsTheHourOnTheClockNobodySets(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	m.now = m.now.Add(48 * time.Hour) // the wall clock steps; no time has passed
	if d := m.clear(); len(d.Deleted) != 0 || !exists(m.aside()) {
		t.Fatalf("a stepped clock deleted it: %+v", d)
	}
	// A restart: the clock starts over, and so does the hour. A list says so and
	// writes nothing: the note may say more by then than when it was read.
	m.boot, m.mono = "boot-2", int64(30*time.Minute)
	m.now = m.now.Add(2 * time.Hour)
	note := filepath.Join(m.h.asideDir(tidySess), "meta.json")
	was := m.read(note)
	if l := m.h.look(m.config(nil)).asides(); len(l) != 1 || !strings.Contains(l[0].Keep, "restarted") || m.read(note) != was {
		t.Fatalf("a list: %+v, and the note is\n%s\nwas\n%s", l, m.read(note), was)
	}
	m.clear()
	m.pass(59 * time.Minute)
	if d := m.clear(); len(d.Deleted) != 0 || !exists(m.aside()) {
		t.Fatalf("deleted within an hour of a restart: %+v", d)
	}
	m.pass(2 * time.Minute)
	if d := m.clear(); len(d.Deleted) != 1 {
		t.Fatalf("control: an hour after the restart it goes: %+v", d)
	}
}

// What comes between the first look and the move shows in the second look, and
// what comes after that finds the lock, waits for it, and is given its folder.
func TestTidySeesWhatHappensWhileItMoves(t *testing.T) {
	boundedParallel(t)
	const during, after = 1, 2 // the first look's lsof, and the second's
	for _, c := range []struct {
		name string
		at   int
		do   func(m *tidyMachine, done chan<- string)
	}{
		{"it starts between the look and the move", during, func(m *tidyMachine, done chan<- string) { done <- m.comesBack() }},
		{"it starts while the second look is taken", after, func(m *tidyMachine, done chan<- string) { go func() { done <- m.comesBack() }() }},
		{"a file is opened between the look and the move", during, func(m *tidyMachine, done chan<- string) {
			m.onOpen = func(n int) { m.open.Paths = []tidyOpen{{55, filepath.Join(m.aside(), "scratchpad", "notes", "a.txt")}} }
			done <- ""
		}},
		{"the operator keeps it meanwhile", during, func(m *tidyMachine, done chan<- string) {
			if err := m.h.keepPath(m.config(nil), true, m.pad); err != nil {
				m.t.Error(err)
			}
			done <- ""
		}},
		{"the operator turns tidy off meanwhile", during, func(m *tidyMachine, done chan<- string) {
			m.h.init(0, 0, map[string]bool{"off": true}, true) //nolint:errcheck
			done <- ""
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			m.finished(true)
			done := make(chan string, 1)
			m.onOpen = func(n int) {
				if n == c.at {
					c.do(m, done)
				}
			}
			m.clear()
			if m.opens < c.at {
				t.Fatalf("the moment never came: %d looks", m.opens)
			}
			<-done
			if !exists(filepath.Join(m.pad, "notes", "a.txt")) || exists(m.h.asideDir(tidySess)) {
				t.Fatalf("the folder is not in its place; log:\n%s", m.log())
			}
		})
	}
}

// The decision to delete is asked again too, under the lock.
func TestTidySeesWhatHappensBeforeItDeletes(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	m.pass(2 * time.Hour)
	base := m.opens
	m.onOpen = func(n int) {
		if n == base+1 { // after the first look read the notes, before the second does
			m.write(filepath.Join(m.h.home, ".buddy", "briefs", "next.md"), "read "+m.pad+"/notes/a.txt")
		}
	}
	if d := m.clear(); len(d.Deleted) != 0 || !exists(m.aside()) {
		t.Fatalf("deleted although a brief names it now: %+v", d)
	}
	// And the next pass puts it where the brief says it is.
	if m.clear(); !exists(filepath.Join(m.pad, "notes", "a.txt")) || exists(m.h.asideDir(tidySess)) {
		t.Fatalf("not put back:\n%s", m.log())
	}
	// Control: the brief gone, it goes.
	os.Remove(filepath.Join(m.h.home, ".buddy", "briefs", "next.md")) //nolint:errcheck
	m.clear()
	m.pass(2 * time.Hour)
	if d := m.clear(); len(d.Deleted) != 1 {
		t.Fatalf("control: %+v, kept because %q", d, m.keep())
	}
}

func TestTidyFinishesWhatAKilledPassBegan(t *testing.T) {
	boundedParallel(t)
	t.Run("before the note was written", func(t *testing.T) {
		m := newTidyMachine(t)
		m.finished(true)
		m.mkdir(m.h.asideDir(tidySess))
		m.write(filepath.Join(m.h.asideDir(tidySess), ".tidy-1.tmp"), "")
		if d := m.clear(); len(d.Aside) != 1 && len(m.clear().Aside) != 1 {
			t.Fatalf("an empty place keeps it for good: %q %+v", m.keep(), d)
		}
	})
	t.Run("between the note and the move", func(t *testing.T) {
		m := newTidyMachine(t)
		m.finished(true)
		m.write(filepath.Join(m.h.asideDir(tidySess), "meta.json"), `{"session":"`+tidySess+`","from":"`+m.folder+`"}`)
		if d := m.clear(); len(d.Aside) != 1 && len(m.clear().Aside) != 1 {
			t.Fatalf("a note with nothing beside it keeps it for good: %q %+v", m.keep(), d)
		}
	})
	trashed := func(t *testing.T) *tidyMachine {
		m := newTidyMachine(t)
		m.setAside()
		m.pass(2 * time.Hour)
		if err := os.Rename(m.h.asideDir(tidySess), m.trash()); err != nil {
			t.Fatal(err)
		}
		return m
	}
	t.Run("CONTROL: between the decision and the end of the deletion", func(t *testing.T) {
		m := trashed(t)
		if m.clear(); exists(m.trash()) {
			t.Fatal("left there for good")
		}
	})
	for name, back := range map[string]func(m *tidyMachine){
		"its session is live": func(m *tidyMachine) {
			m.at(m.now, func(st *store.Store) { st.HelloFrom(tidySess, "", m.repo, store.ProcRef{}, "") }) //nolint:errcheck
		},
		"it has no note": func(m *tidyMachine) { os.Remove(filepath.Join(m.trash(), "meta.json")) }, //nolint:errcheck
		"its note is another session's": func(m *tidyMachine) {
			m.write(filepath.Join(m.trash(), "meta.json"), `{"session":"`+tidyPeer+`","from":"`+m.folder+`"}`)
		},
		"no ledger has a row of its session": func(m *tidyMachine) { m.sql(`DELETE FROM sessions`) },
		"neither a ledger nor a record knows its session": func(m *tidyMachine) {
			m.sql(`DELETE FROM sessions`)
			os.Remove(m.h.recordPath(tidySess)) //nolint:errcheck
		},
		"its tree is a link now": func(m *tidyMachine) {
			tree := filepath.Join(m.trash(), "tree")
			os.Rename(tree, filepath.Join(m.h.home, "x"))  //nolint:errcheck
			os.Symlink(filepath.Join(m.h.home, "x"), tree) //nolint:errcheck
		},
		"a process holds a file in it": func(m *tidyMachine) {
			m.open.Paths = []tidyOpen{{55, filepath.Join(m.trash(), "tree", "scratchpad", "notes", "a.txt")}}
		},
		"a directory in it cannot be read": func(m *tidyMachine) { m.shut(filepath.Join(m.trash(), "tree", "scratchpad", "more")) },
		"another folder stands where its tree was": func(m *tidyMachine) {
			os.Rename(filepath.Join(m.trash(), "tree"), filepath.Join(m.h.home, "x")) //nolint:errcheck
			m.write(filepath.Join(m.trash(), "tree", "scratchpad", "notes", "a.txt"), "somebody's")
		},
		"its session is live, and its record is gone": func(m *tidyMachine) {
			m.h.env.Cwd = m.repo
			m.at(m.now, func(st *store.Store) { m.hello(st, tidySess, m.repo, store.ProcRef{}) })
			os.Remove(m.h.recordPath(tidySess)) //nolint:errcheck
		},
		"it started where no ledger is":         func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Started = m.now.Unix() }) },
		"a folder stands in its place":          func(m *tidyMachine) { m.mkdir(m.pad) },
		"a check cannot be made":                func(m *tidyMachine) { m.noProcs = true },
		"a note about its session was not kept": func(m *tidyMachine) { m.write(m.h.unsurePath(tidySess), "") },
		"Claude Code lists it as running": func(m *tidyMachine) {
			m.table = []tidyProcRow{{PID: 61, PPID: 9, UID: m.h.uid, Born: 9, Comm: "claude"}}
			m.write(filepath.Join(m.h.home, ".claude", "sessions", "61.json"), `{"pid":61,"sessionId":"`+tidySess+`"}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := trashed(t)
			m.mkdir(filepath.Join(m.trash(), "tree", "scratchpad", "more"))
			back(m)
			if m.clear(); !exists(filepath.Join(m.trash(), "tree", "scratchpad", "notes", "a.txt")) {
				t.Fatal("deleted")
			}
		})
	}
}

// A log that cannot be written stops the act it would have been about.
func TestTidyDoesNothingItCannotWriteDown(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	log := filepath.Join(m.h.dir, "log")
	m.mkdir(log)
	if d := m.clear(); len(d.Failed) == 0 || !exists(m.folder) || exists(m.h.asideDir(tidySess)) {
		t.Fatalf("moved without a line in the log: %+v", d)
	}
	os.Remove(log) //nolint:errcheck
	if d := m.clear(); len(d.Aside) != 1 {
		t.Fatalf("control: %+v", d)
	}
	os.Remove(log) //nolint:errcheck
	m.mkdir(log)
	m.pass(2 * time.Hour)
	if d := m.clear(); len(d.Failed) == 0 || !exists(m.aside()) {
		t.Fatalf("deleted without a line in the log: %+v", d)
	}
}

func (m *tidyMachine) sql(q string, args ...any) {
	m.t.Helper()
	db, err := sql.Open("sqlite", m.ledger())
	if err != nil {
		m.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		m.t.Fatal(err)
	}
}

// A folder from before `tidy init`: no record, so the number ties it and the
// rest is told from what is alive now.
func TestTidyOlderFolders(t *testing.T) {
	boundedParallel(t)
	claude := func(m *tidyMachine, pid int, born time.Time) {
		m.table = append(m.table, tidyProcRow{PID: pid, PPID: 9, UID: m.h.uid, Born: born.UnixMicro(), Comm: "claude"})
	}
	runTidyCases(t, false, []tidyCase{
		{"ended too short a while ago", func(m *tidyMachine) { m.pass(-2 * time.Hour) }, "ended only"},
		{"two sessions give its number", func(m *tidyMachine) {
			// As good as impossible by the sum, so it is asked of a record's path.
			for _, id := range []string{tidySess, tidyPeer} {
				m.h.updateRecord(id, func(r *tidyRecord) { r.Scratch = m.pad }) //nolint:errcheck
			}
		}, "more than one session could own it"},
		{"a brief too large to read", func(m *tidyMachine) {
			p := filepath.Join(m.h.home, ".buddy", "briefs", "big.md")
			m.write(p, "x")
			os.Truncate(p, tidyNoteMax+1) //nolint:errcheck
		}, "a check cannot be made"},
		{"CONTROL: a listing that is not a note, and a note below where notes are", func(m *tidyMachine) {
			m.write(filepath.Join(m.h.home, ".buddy", "work", "sizes.log"), tidyNumber(tidySess))
			m.write(filepath.Join(m.h.home, ".buddy", "work", "a", "b", "c", "d", "x.md"), tidyNumber(tidySess))
		}, ""},
		{"the fleets cannot be listed", func(m *tidyMachine) {
			p := filepath.Join(m.h.home, fleetHomeRel)
			m.mkdir(p)
			os.Chmod(p, 0)                             //nolint:errcheck
			m.t.Cleanup(func() { os.Chmod(p, 0o700) }) //nolint:errcheck
		}, "a check cannot be made"},
		{"CONTROL: an orphan whose environment names nobody", func(m *tidyMachine) {
			m.table = []tidyProcRow{{PID: 900, PPID: 1, UID: m.h.uid, Born: m.born.Add(time.Second).UnixMicro(), Comm: "node"}}
			m.texts[900] = tidyProcText{EnvKnown: true, Env: []string{"A=b"}}
		}, ""},
		{"an orphan in its own worktree, which another session shares", func(m *tidyMachine) {
			m.table = []tidyProcRow{{PID: 900, PPID: 1, UID: m.h.uid, Born: m.born.Add(time.Second).UnixMicro(), Comm: "sh"}}
			m.open.Cwd = map[int]string{900: m.repo}
			m.at(m.born, func(st *store.Store) { st.HelloFrom(tidyPeer, "", m.repo, store.ProcRef{}, "") }) //nolint:errcheck
		}, "nobody can place"},
		{"CONTROL: this process's own arguments name it", func(m *tidyMachine) {
			m.table = []tidyProcRow{{PID: m.h.self, PPID: 9, UID: m.h.uid, Born: 9, Comm: "buddy"}}
			m.texts[m.h.self] = tidyProcText{EnvKnown: true, Args: []string{m.pad}}
		}, ""},
		{"made after tidy was switched on", func(m *tidyMachine) { m.config(func(c *tidyConfig) { c.Since = m.born.Unix() - 1 }) }, "made after tidy was switched on"},
		{"made before its session", func(m *tidyMachine) {
			m.sql(`UPDATE sessions SET started=started+100, ended=ended+100`)
			m.said(tidySess, m.repo, m.born.Add(100*time.Second))
		}, "not made during its session"},
		{"made after its session", func(m *tidyMachine) { m.sql(`UPDATE sessions SET started=started-100, ended=ended-100`) }, "not made during its session"},
		{"a Claude process that is still on the row of a session now over", func(m *tidyMachine) {
			claude(m, 60, m.born.Add(-time.Hour))
			m.at(m.born.Add(-30*time.Minute), func(st *store.Store) {
				m.hello(st, tidyPeer, m.repo, store.ProcRef{PID: 60, Born: m.born.Add(-time.Hour).UnixMicro()})
			})
			m.sql(`UPDATE sessions SET ended=started+60 WHERE session_id=?`, tidyPeer)
		}, "may be the one its session ran in"},
		{"a directory of transcripts cannot be read", func(m *tidyMachine) {
			m.h.env.Cwd = m.repo
			p := filepath.Join(m.h.home, ".claude", "projects", "q")
			m.mkdir(p)
			m.shut(p)
		}, "a check cannot be made"},
		{"no ledger knows its session", func(m *tidyMachine) { m.sql(`DELETE FROM sessions`) }, "where no ledger is"},
		{"nothing knows its session", func(m *tidyMachine) {
			m.sql(`DELETE FROM sessions`)
			os.Remove(m.transcript(tidySess)) //nolint:errcheck
		}, "no transcript here knows whose it is"},
		{"its transcript is not found", func(m *tidyMachine) {
			m.h.env.Cwd = m.repo              // where its ledger is found all the same
			os.Remove(m.transcript(tidySess)) //nolint:errcheck
		}, "was not found"},
		{"its transcript went on", func(m *tidyMachine) { os.Chtimes(m.transcript(tidySess), m.now, m.now) }, "transcript was written"}, //nolint:errcheck
		{"/clear: a Claude process from then is in its worktree", func(m *tidyMachine) {
			claude(m, 60, m.born.Add(-time.Hour))
			m.open.Cwd = map[int]string{60: m.repo}
		}, "may be the one its session ran in"},
		{"a Claude process from then, no telling where", func(m *tidyMachine) { claude(m, 60, m.born.Add(-time.Hour)) }, "may be the one its session ran in"},
		{"CONTROL: a Claude process from then, elsewhere", func(m *tidyMachine) {
			claude(m, 60, m.born.Add(-time.Hour))
			m.open.Cwd = map[int]string{60: "/elsewhere"}
		}, ""},
		{"CONTROL: a Claude process from after", func(m *tidyMachine) { claude(m, 60, m.now.Add(-time.Minute)) }, ""},
		{"CONTROL: a Claude process that was another session's then", func(m *tidyMachine) {
			claude(m, 60, m.born.Add(-time.Hour))
			m.at(m.born.Add(-30*time.Minute), func(st *store.Store) {
				if _, err := st.HelloFrom(tidyPeer, "", m.repo, store.ProcRef{PID: 60, Born: m.born.Add(-time.Hour).UnixMicro()}, ""); err != nil {
					m.t.Fatal(err)
				}
			})
		}, ""},
		{"a Claude process that became another session's as it ended", func(m *tidyMachine) {
			claude(m, 60, m.born.Add(-time.Hour))
			m.at(m.born.Add(2*time.Second), func(st *store.Store) {
				st.HelloFrom(tidyPeer, "", m.repo, store.ProcRef{PID: 60, Born: m.born.Add(-time.Hour).UnixMicro()}, "") //nolint:errcheck
			})
		}, "may be the one its session ran in"},
	})
}

func TestTidyKeepsARepositoryThatHoldsSomething(t *testing.T) {
	boundedParallel(t)
	clone := func(m *tidyMachine) string {
		c := filepath.Join(m.pad, "copy [1]") // a name a glob would read as a pattern
		m.git(m.pad, "clone", "-q", "--no-hardlinks", m.repo, c)
		return c
	}
	commit := func(m *tidyMachine, dir string) {
		m.write(filepath.Join(dir, "f"), "two\n")
		m.git(dir, "commit", "-qam", "two")
	}
	runTidyCases(t, true, []tidyCase{
		{"CONTROL: a clone", func(m *tidyMachine) { clone(m) }, ""},
		{"CONTROL: a clone with edits nobody committed", func(m *tidyMachine) { m.write(filepath.Join(clone(m), "f"), "mutant\n") }, ""},
		{"CONTROL: a clone whose commit is a branch of its own repository", func(m *tidyMachine) {
			c := clone(m)
			commit(m, c)
			m.git(c, "push", "-q", "origin", "HEAD:refs/heads/kept")
		}, ""},
		{"a commit of its own", func(m *tidyMachine) { commit(m, clone(m)) }, "holds commits that are not in"},
		{"a commit that reached one of the two repositories it worked in", func(m *tidyMachine) {
			c := clone(m)
			commit(m, c)
			two := filepath.Join(m.h.home, "two")
			m.git(m.h.home, "clone", "-q", c, two)
			p := m.ledgerAt(two, m.born, func(st *store.Store) { m.hello(st, tidySess, two, store.ProcRef{}) })
			m.ledgerAt(two, m.born.Add(2*time.Second), func(st *store.Store) { st.Bye(tidySess, "") }) //nolint:errcheck
			m.record(func(r *tidyRecord) { r.Ledgers = append(r.Ledgers, p) })
		}, "holds commits that are not in"},
		{"its refs are in a table", func(m *tidyMachine) {
			m.git(m.pad, "init", "-q", "--ref-format=reftable", "copy")
			commit := filepath.Join(m.pad, "copy")
			m.write(filepath.Join(commit, "g"), "x")
			m.git(commit, "add", "g")
			m.git(commit, "commit", "-qm", "mine")
			m.git(commit, "checkout", "-q", "--detach")
			m.git(commit, "branch", "-qD", "main")
		}, "in a form this does not read"},
		{"a commit on no branch", func(m *tidyMachine) {
			c := clone(m)
			m.git(c, "checkout", "-q", "--detach")
			commit(m, c)
		}, "holds commits that are not in"},
		{"a commit only its reflog names", func(m *tidyMachine) {
			c := clone(m)
			commit(m, c)
			m.git(c, "reset", "-q", "--hard", "HEAD~1")
		}, "holds commits that are not in"},
		{"a stash", func(m *tidyMachine) {
			c := clone(m)
			m.write(filepath.Join(c, "f"), "stashed\n")
			m.git(c, "stash", "-q")
		}, "holds commits that are not in"},
		{"a commit its own repository has and lets go", func(m *tidyMachine) {
			c := clone(m)
			commit(m, c)
			m.git(m.repo, "fetch", "-q", c, "HEAD") // the object arrives; nothing but FETCH_HEAD names it
		}, "no branch"},
		{"a bare one by another name", func(m *tidyMachine) {
			c := clone(m)
			commit(m, c)
			m.git(m.pad, "clone", "-q", "--bare", c, filepath.Join(m.pad, "store"))
			os.RemoveAll(c) //nolint:errcheck
		}, "(scratchpad/store) holds commits"},
		{"CONTROL: a clone, while others work in its own repository", func(m *tidyMachine) {
			clone(m)
			m.at(m.born, func(st *store.Store) { m.hello(st, tidyPeer, m.repo, store.ProcRef{}) })
		}, ""},
		{"its worktrees cannot be listed", func(m *tidyMachine) {
			m.write(filepath.Join(clone(m), ".git", "worktrees"), "a file")
		}, "worktrees that could not be listed"},
		{"its reflog cannot be read", func(m *tidyMachine) {
			os.Chmod(filepath.Join(clone(m), ".git", "logs", "HEAD"), 0) //nolint:errcheck
		}, "could not be compared"},
		{"a .git file that says nothing", func(m *tidyMachine) { m.write(filepath.Join(m.pad, "c", ".git"), "nonsense\n") }, "(scratchpad/c/.git) could not be read"},
		{"CONTROL: a .git file whose repository is gone", func(m *tidyMachine) {
			m.write(filepath.Join(m.pad, "c", ".git"), "gitdir: "+filepath.Join(m.h.home, "gone", ".git", "worktrees", "c")+"\n")
		}, ""},
		{"a .git file whose repository does not say where its worktree is", func(m *tidyMachine) {
			at := filepath.Join(m.h.home, "apart", ".git", "worktrees", "c")
			m.mkdir(filepath.Join(at, "gitdir"))
			m.write(filepath.Join(m.pad, "c", ".git"), "gitdir: "+at+"\n")
		}, "could not be compared with the repository it belongs to"},
		{"a commit nothing names but the last fetch", func(m *tidyMachine) {
			c := clone(m)
			commit(m, c)
			m.git(m.pad, "init", "-q", "--bare", "store")
			m.git(filepath.Join(m.pad, "store"), "fetch", "-q", c, "HEAD")
			os.RemoveAll(c) //nolint:errcheck
		}, "(scratchpad/store) holds commits that are not in"},
		{"a commit pushed over in a bare one, which keeps no reflog", func(m *tidyMachine) {
			c := clone(m)
			m.git(m.pad, "clone", "-q", "--bare", m.repo, filepath.Join(m.pad, "store"))
			commit(m, c)
			m.git(c, "push", "-q", filepath.Join(m.pad, "store"), "HEAD:main")
			m.git(c, "push", "-q", "-f", filepath.Join(m.pad, "store"), "HEAD~1:main")
			os.RemoveAll(c) //nolint:errcheck
		}, "(scratchpad/store) holds commits that are not in"},
		{"one that will not be read", func(m *tidyMachine) {
			m.write(filepath.Join(clone(m), ".git", "HEAD"), "nonsense")
		}, "could not be compared"},
		{"a worktree of its own repository", func(m *tidyMachine) {
			m.git(m.repo, "worktree", "add", "-q", "--detach", filepath.Join(m.pad, "wt"))
		}, "`git worktree remove`"},
		{"CONTROL: a copy of a worktree", func(m *tidyMachine) {
			wt := filepath.Join(m.h.home, "wt")
			m.git(m.repo, "worktree", "add", "-q", "--detach", wt)
			m.write(filepath.Join(m.pad, "c", ".git"), m.read(filepath.Join(wt, ".git")))
			m.write(filepath.Join(m.pad, "c", "f"), "mutant\n")
		}, ""},
		{"the working tree of a repository elsewhere", func(m *tidyMachine) {
			m.git(m.h.home, "init", "-q", "--separate-git-dir", filepath.Join(m.h.home, "apart"), filepath.Join(m.pad, "w"))
		}, "kept elsewhere"},
		{"a worktree of it outside the folder", func(m *tidyMachine) {
			m.git(clone(m), "worktree", "add", "-q", "--detach", filepath.Join(m.h.home, "out"))
		}, "has a worktree outside"},
		{"a worktree of it outside the folder, linked by relative paths", func(m *tidyMachine) {
			m.git(clone(m), "worktree", "add", "-q", "--relative-paths", "--detach", filepath.Join(m.h.home, "out"))
		}, "has a worktree outside"},
		{"a worktree of its own repository, linked by relative paths", func(m *tidyMachine) {
			m.git(m.repo, "worktree", "add", "-q", "--relative-paths", "--detach", filepath.Join(m.pad, "wt"))
		}, "`git worktree remove`"},
		{"a worktree of a repository in another scratch folder, linked by relative paths", func(m *tidyMachine) {
			r := m.newRepo(filepath.Join(m.h.tmp, "s", "notes", "r"))
			m.git(r, "worktree", "add", "-q", "--relative-paths", "--detach", filepath.Join(m.pad, "wt"))
		}, "`git worktree remove`"},
		{"CONTROL: a worktree of it inside the folder", func(m *tidyMachine) {
			m.git(clone(m), "worktree", "add", "-q", "--detach", filepath.Join(m.pad, "in"))
		}, ""},
		{"its own repository borrows its objects", func(m *tidyMachine) {
			m.write(filepath.Join(m.repo, ".git", "objects", "info", "alternates"), filepath.Join(clone(m), ".git", "objects")+"\n")
		}, "lending its objects"},
		{"it borrows them by a path from where it stands", func(m *tidyMachine) {
			// Through a link, so that no part of the line spells the folder.
			m.write(filepath.Join(m.repo, ".git", "objects", "info", "alternates"), "../../../way/objects\n")
			if err := os.Symlink(filepath.Join(clone(m), ".git"), filepath.Join(m.h.home, "way")); err != nil {
				m.t.Fatal(err)
			}
		}, "lending its objects"},
		{"one it borrows from cannot be found", func(m *tidyMachine) {
			clone(m)
			m.write(filepath.Join(m.repo, ".git", "objects", "info", "alternates"), "../../../nowhere/objects\n")
		}, "lending its objects"},
		{"a ledger in it that a live session uses", func(m *tidyMachine) {
			c := clone(m)
			st, err := store.Open(filepath.Join(c, ".git", ledgerName), m.h.now)
			if err != nil {
				m.t.Fatal(err)
			}
			st.HelloFrom(tidyPeer, "", c, store.ProcRef{}, "") //nolint:errcheck
			st.Close()
			m.h.start(tidyPeer, "", "", c, harnessProc{})
			m.h.updateRecord(tidyPeer, func(r *tidyRecord) { r.Ledgers = []string{filepath.Join(c, ".git", ledgerName)} }) //nolint:errcheck
			m.pass(8 * time.Hour)
		}, "holds a ledger a live session uses"},
		{"a ledger its record names is in it, and has no row of it", func(m *tidyMachine) {
			dir := clone(m)
			p := m.ledgerAt(dir, m.born, func(*store.Store) {})
			m.record(func(r *tidyRecord) { r.Ledgers = append(r.Ledgers, p) })
		}, "a ledger its session was in lies in it"},
		{"its session's own ledger is in it", func(m *tidyMachine) {
			p := filepath.Join(clone(m), ".git", ledgerName)
			b, err := os.ReadFile(m.ledger())
			if err != nil {
				m.t.Fatal(err)
			}
			m.write(p, string(b))
			m.record(func(r *tidyRecord) { r.Ledgers = append(r.Ledgers, p) })
		}, "lies in it"},
	})
}

func TestTidyRunsByItselfOnceAnHour(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	auto := func() {
		if err := m.h.carryOut(tidyFlags{auto: true}); err != nil || m.out.Len() != 0 {
			t.Fatalf("the hook's arm said %q, %v", m.out, err)
		}
	}
	m.write(filepath.Join(m.h.dir, "last-auto"), "")
	stamp := func(at time.Time) { os.Chtimes(filepath.Join(m.h.dir, "last-auto"), at, at) } //nolint:errcheck
	stamp(m.now.Add(-59 * time.Minute))
	if auto(); !exists(m.folder) {
		t.Fatal("two passes in one hour")
	}
	stamp(m.now.Add(-61 * time.Minute))
	release, ok := m.h.lock("lock", 10*time.Second)
	if !ok {
		t.Fatal("no lock")
	}
	if auto(); !exists(m.folder) {
		t.Fatal("a pass ran beside another")
	}
	release()
	// Asked for more than once: a child another test has forked and not yet
	// exec'd holds a copy of every descriptor, this lock's too, and the hook's
	// arm does not wait for it.
	for i := 0; i < 200 && exists(m.folder); i++ {
		auto()
		time.Sleep(10 * time.Millisecond)
	}
	if exists(m.folder) {
		t.Fatalf("control: the hour was over: %q", m.keep())
	}
	// A pass that could not finish says so in the log, since nobody reads it.
	m.mkdir(filepath.Join(m.h.dir, "trash", tidySess))
	m.pass(2 * time.Hour)
	auto()
	// And off is off.
	n := len(m.log())
	os.Remove(filepath.Join(m.h.dir, "config.json")) //nolint:errcheck
	m.pass(2 * time.Hour)
	if auto(); len(m.log()) != n {
		t.Fatalf("it acted while off:\n%s", m.log())
	}
}

func TestTidyDropsRecordsThatSayNothingMore(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	m.config(func(c *tidyConfig) { c.Keep = []string{m.folder} })
	m.pass(40 * 24 * time.Hour)
	if m.clear(); !exists(m.h.recordPath(tidySess)) {
		t.Fatal("dropped while its folder is there")
	}
	if err := os.Rename(m.folder, filepath.Join(m.h.home, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	m.record(func(r *tidyRecord) { r.Procs = []tidyProc{{PID: 800, Born: 5}} })
	m.table = []tidyProcRow{{PID: 800, PPID: 1, UID: m.h.uid, Born: 5, Comm: "node", Launchd: true}}
	if m.clear(); !exists(m.h.recordPath(tidySess)) {
		t.Fatal("dropped while a process it names is alive")
	}
	m.table = nil
	if m.clear(); exists(m.h.recordPath(tidySess)) {
		t.Fatal("control: kept for good")
	}
}

// What the two looks before a deletion ask of the set-aside folder's own note,
// each arm by itself: in life one often stands behind another, and a test of the
// whole then passes with either of them gone.
func TestTidyAsideReady(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	m.pass(2 * time.Hour)
	for _, c := range []struct {
		name, want string
		change     func(a *tidyAside)
	}{
		{"CONTROL: two hours on", "", func(*tidyAside) {}},
		{"its session came back and could not be given it", "could not be given it", func(a *tidyAside) { a.Returned = true }},
		{"a folder stands in its place", "stands in its place again", func(a *tidyAside) { a.From = m.repo }},
		{"under an hour by the wall clock", "less than an hour ago", func(a *tidyAside) { a.Wall = m.now.Unix() - 3599 }},
		{"under an hour by the other", "the clock that is never set", func(a *tidyAside) { a.Mono = m.mono - int64(tidyHold) + 1 }},
		{"another boot", "restarted", func(a *tidyAside) { a.Boot = "boot-0" }},
	} {
		a, err := m.h.readAside(tidySess)
		if err != nil {
			t.Fatal(err)
		}
		c.change(&a)
		if got := m.h.look(m.config(nil)).asideReady(a); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Between the first look at what lies aside and the deletion, everything is
// asked again, the note's own part too.
func TestTidyAsksTheNoteAgainBeforeItDeletes(t *testing.T) {
	boundedParallel(t)
	for _, c := range []struct {
		name string
		do   func(m *tidyMachine)
		gone bool
	}{
		{"CONTROL: nothing happens", func(*tidyMachine) {}, true},
		{"a folder is made in its place", func(m *tidyMachine) { m.mkdir(m.pad) }, false},
		{"it is found that it could not be given back", func(m *tidyMachine) {
			a, err := m.h.readAside(tidySess)
			if err != nil {
				m.t.Fatal(err)
			}
			a.Returned = true
			tidyWriteFile(filepath.Join(m.h.asideDir(tidySess), "meta.json"), a) //nolint:errcheck
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			m.setAside()
			m.pass(2 * time.Hour)
			base := m.opens
			m.onOpen = func(n int) {
				if n == base+2 { // the second look, taken under the lock
					c.do(m)
				}
			}
			if d := m.clear(); (len(d.Deleted) == 1) != c.gone || m.opens < base+2 {
				t.Fatalf("%d looks, %+v", m.opens-base, d)
			}
			if there := exists(filepath.Join(m.aside(), "scratchpad", "notes", "a.txt")); there == c.gone {
				t.Fatalf("there = %v", there)
			}
		})
	}
}

// An aside whose note does not parse, or that lies under a name not its
// session's, is nobody's to delete.
func TestTidyKeepsAnAsideItCannotPlace(t *testing.T) {
	boundedParallel(t)
	for _, c := range []struct {
		name, want string
		do         func(m *tidyMachine) string // where it then lies
	}{
		{"its note does not parse", "does not say where it came from", func(m *tidyMachine) string {
			m.write(filepath.Join(m.h.asideDir(tidySess), "meta.json"), "{")
			return m.aside()
		}},
		{"its note says it came from somewhere else", "does not say where it came from", func(m *tidyMachine) string {
			a, err := m.h.readAside(tidySess)
			if err != nil {
				m.t.Fatal(err)
			}
			a.From = filepath.Join(m.h.home, "mine")
			tidyWriteFile(filepath.Join(m.h.asideDir(tidySess), "meta.json"), a) //nolint:errcheck
			return m.aside()
		}},
		{"it lies under another session's name", "filed under another session", func(m *tidyMachine) string {
			if err := os.Rename(m.h.asideDir(tidySess), m.h.asideDir(tidyPeer)); err != nil {
				m.t.Fatal(err)
			}
			return filepath.Join(m.h.asideDir(tidyPeer), "tree")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			m.setAside()
			m.pass(2 * time.Hour)
			if l := m.h.look(m.config(nil)).asides(); len(l) != 1 || l[0].Keep != "" {
				t.Fatalf("control: %+v", l)
			}
			at := c.do(m)
			if l := m.h.look(m.config(nil)).asides(); len(l) != 1 || !strings.Contains(l[0].Keep, c.want) {
				t.Fatalf("%+v, want %q", l, c.want)
			}
			// Put back and set aside again under its own name is as good as kept.
			d := m.clear()
			if len(d.Deleted) != 0 || !(exists(filepath.Join(at, "scratchpad")) || exists(filepath.Join(m.aside(), "scratchpad"))) {
				t.Fatalf("deleted: %+v", d)
			}
		})
	}
}

// A deletion that cannot be finished says so, and leaves the note that says whose
// it was: without one nobody can judge what is left.
func TestTidyKeepsTheNoteOfWhatItCouldNotDelete(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	m.pass(2 * time.Hour)
	fixed := filepath.Join("tree", "scratchpad", "notes", "a.txt")
	if err := syscall.Chflags(filepath.Join(m.h.asideDir(tidySess), fixed), 2); err != nil { // UF_IMMUTABLE
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, d := range []string{m.h.asideDir(tidySess), m.trash()} {
			syscall.Chflags(filepath.Join(d, fixed), 0) //nolint:errcheck
		}
	})
	d := m.clear()
	if len(d.Failed) != 1 || len(d.Deleted) != 0 || !exists(filepath.Join(m.trash(), "meta.json")) {
		t.Fatalf("%+v; its note is there = %v", d, exists(filepath.Join(m.trash(), "meta.json")))
	}
	syscall.Chflags(filepath.Join(m.trash(), fixed), 0) //nolint:errcheck
	if d := m.clear(); len(d.Failed) != 0 || exists(m.trash()) {
		t.Fatalf("control: %+v", d)
	}
}

// Another disk in a folder cannot be made in a test, so the verdict is told the
// folder is on a disk it is not on.
func TestTidyVerdictKeepsWhatAnotherDiskIsMountedIn(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	w := m.h.look(m.config(nil))
	in, err := tidyStat(m.folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dev  int64
		uid  int
		want string
	}{{0, 0, ""}, {1, 0, "another disk is mounted in it"}, {0, 1, "it holds a file of another user's"}} {
		f := tidyFolder{Path: m.folder, From: m.folder, Num: filepath.Base(m.folder)}
		as := in
		as.Dev, as.UID = in.Dev+c.dev, in.UID+c.uid
		if got := w.verdict(&f, as); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
	// And a repository in it with none of its session's to be compared with.
	m.git(m.pad, "clone", "-q", m.repo, "copy")
	f := tidyFolder{Path: m.folder, From: m.folder, Num: filepath.Base(m.folder)}
	g := filepath.Join(m.pad, "copy", ".git")
	if got := w.repoSafe(g, &f, w.rows[tidySess]); got != "" {
		t.Fatalf("control: %q", got)
	}
	if got := w.repoSafe(g, &f, nil); !strings.Contains(got, "own repository was not found") {
		t.Fatalf("compared with nothing: %q", got)
	}
}

// Judging takes seconds, and a session can come back in them: its hello writes
// its record and then waits for the lock the deletion holds. What is asked last
// is asked after everything else.
func TestTidyAsksTheSessionLastOfAll(t *testing.T) {
	boundedParallel(t)
	for _, c := range []struct {
		name string
		do   func(m *tidyMachine)
		gone bool
	}{
		{"CONTROL: nothing happens", func(*tidyMachine) {}, true},
		{"its record says that it started", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Started = m.now.Unix() }) }, false},
		{"Claude Code made its folder again", func(m *tidyMachine) { m.mkdir(m.pad) }, false},
		{"its start could not be recorded", func(m *tidyMachine) { m.write(m.h.unsurePath(tidySess), "") }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			m.setAside()
			m.pass(2 * time.Hour)
			did := false
			m.next(m.opens+2, func() { did = true; c.do(m) })
			if d := m.clear(); !did || (len(d.Deleted) == 1) != c.gone || exists(m.aside()) == c.gone {
				t.Fatalf("did = %v, there = %v, %+v\n%s", did, exists(m.aside()), d, m.log())
			}
			if strings.Contains(m.log(), "not-deleted session="+tidySess) == c.gone {
				t.Fatalf("the log:\n%s", m.log())
			}
		})
	}
}

func TestTidyCameBack(t *testing.T) {
	boundedParallel(t)
	for _, c := range []struct {
		name string
		do   func(m *tidyMachine)
		want bool
	}{
		{"CONTROL: nothing happens", func(*tidyMachine) {}, false},
		{"it started", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Started++ }) }, true},
		{"it is in another process", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Harness = append(r.Harness, tidyProc{PID: 7, Born: 7}) })
		}, true},
		{"its record has gone", func(m *tidyMachine) { os.Remove(m.h.recordPath(tidySess)) }, true}, //nolint:errcheck
		{"its record does not parse", func(m *tidyMachine) { m.write(m.h.recordPath(tidySess), "{") }, true},
		{"an update was lost", func(m *tidyMachine) { m.write(m.h.unsurePath(tidySess), "") }, true},
	} {
		m := newTidyMachine(t)
		m.finished(true)
		w := m.h.look(m.config(nil))
		c.do(m)
		if got := w.cameBack(tidySess, ""); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
		if !w.cameBack(tidySess, m.folder) {
			t.Errorf("%s: with its folder there", c.name)
		}
	}
	// With no record, before and after; and one written since.
	m := newTidyMachine(t)
	m.finished(false)
	w := m.h.look(m.config(nil))
	if w.cameBack(tidySess, "") {
		t.Error("control: no record then or now")
	}
	m.record(func(r *tidyRecord) { r.Started = 1 })
	if !w.cameBack(tidySess, "") {
		t.Error("a first record was written since")
	}
}

// What stood at the path when it was moved is what was judged, or it goes back.
func TestTidyMovesTheFolderItJudged(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	m.next(1, func() {
		os.Rename(m.folder, filepath.Join(m.h.home, "judged")) //nolint:errcheck
		m.write(filepath.Join(m.folder, "scratchpad", "other.txt"), "somebody's")
	})
	if d := m.clear(); len(d.Aside) != 0 || !exists(filepath.Join(m.pad, "other.txt")) || exists(m.h.asideDir(tidySess)) {
		t.Fatalf("%+v\n%s", d, m.log())
	}
	if !strings.Contains(m.log(), "it is not the folder that was judged") {
		t.Fatalf("the log:\n%s", m.log())
	}
}

// Nothing is moved, put back, switched on or off, or kept without the lock, and
// between its batches a pass lets go of it.
func TestTidyWaitsForTheLockAndLetsOthersHaveIt(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	m.write(filepath.Join(m.h.home, ".buddy", "briefs", "next.md"), "read "+m.pad+"/notes/a.txt")
	m.pass(2 * time.Hour) // before its hour is over nobody asks whether it is wanted
	if l := m.h.look(m.config(nil)).asides(); len(l) != 1 || !l[0].Wanted {
		t.Fatalf("control: it is wanted back: %+v", l)
	}
	m.h.wait = 20 * time.Millisecond
	release, ok := m.h.lock("lock", 10*time.Second)
	if !ok {
		t.Fatal("no lock")
	}
	config := m.read(filepath.Join(m.h.dir, "config.json"))
	if m.clear(); !exists(m.aside()) {
		t.Fatal("put back without the lock")
	}
	if err := m.h.init(9, 0, map[string]bool{"grace-hours": true}, false); err == nil || m.read(filepath.Join(m.h.dir, "config.json")) != config {
		t.Fatalf("the config was written without the lock: %v", err)
	}
	if err := m.h.keepPath(m.config(nil), true, m.repo); err == nil || m.read(filepath.Join(m.h.dir, "config.json")) != config {
		t.Fatalf("kept without the lock: %v", err)
	}
	// One that wrote the config back while the lock was held is answered as well.
	go func() {
		for i := 0; i < 1000 && exists(filepath.Join(m.h.dir, "config.json")); i++ {
			time.Sleep(time.Millisecond)
		}
		os.WriteFile(filepath.Join(m.h.dir, "config.json"), []byte(config), 0o600) //nolint:errcheck
	}()
	m.h.wait = 2 * time.Second
	if err := m.h.init(0, 0, nil, true); err != nil || exists(filepath.Join(m.h.dir, "config.json")) {
		t.Fatalf("on again: %v", err)
	}
	m.h.wait = 20 * time.Millisecond
	m.write(filepath.Join(m.h.dir, "config.json"), config)
	// Off needs no lock, and is off at once: the pass that holds it reads the
	// config before its next folders.
	m.out.Reset()
	if err := m.h.init(0, 0, nil, true); err != nil || exists(filepath.Join(m.h.dir, "config.json")) || !strings.Contains(m.out.String(), "ends with the folders it has in hand") {
		t.Fatalf("not switched off while a pass runs: %v\n%s", err, m.out)
	}
	m.write(filepath.Join(m.h.dir, "config.json"), config)
	os.Remove(filepath.Join(m.h.home, ".buddy", "briefs", "next.md")) //nolint:errcheck
	m.pass(2 * time.Hour)
	if d := m.clear(); !exists(m.aside()) || len(d.Failed) != 1 || !strings.Contains(d.Failed[0], "another pass holds the lock") {
		t.Fatalf("deleted without the lock: %+v", d)
	}
	release()
	m.h.wait = 10 * time.Second
	free := 0
	m.h.env.Sleep = func(time.Duration) {
		if release, ok := m.h.lock("lock", time.Second); ok {
			free++
			release()
		}
	}
	if d := m.clear(); len(d.Deleted) != 1 || free == 0 {
		t.Fatalf("control: %+v; the lock was free %d times", d, free)
	}
	if err := m.h.init(9, 0, map[string]bool{"grace-hours": true}, false); err != nil || m.config(nil).GraceHours != 9 {
		t.Fatalf("control: %v", err)
	}
	// The same for a folder still in its place.
	n := newTidyMachine(t)
	n.finished(true)
	n.h.wait = 20 * time.Millisecond
	release, _ = n.h.lock("lock", 10*time.Second)
	if d := n.clear(); !exists(n.folder) || len(d.Failed) != 1 {
		t.Fatalf("moved without the lock: %+v", d)
	}
	release()
	n.h.wait = 10 * time.Second
	if d := n.clear(); len(d.Aside) != 1 {
		t.Fatalf("control: %+v", d)
	}
}

// A session taken up again by something that runs no hooks asks for nothing. Its
// new folder standing there is what says that it is back.
func TestTidyGivesTheFolderBackToASessionWithoutHooks(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	m.write(filepath.Join(m.pad, "new.txt"), "new")
	if m.clear(); !exists(filepath.Join(m.pad, "notes", "a.txt")) || m.read(filepath.Join(m.pad, "new.txt")) != "new" || exists(m.h.asideDir(tidySess)) {
		t.Fatalf("not given back:\n%s", m.log())
	}
}

// A session that started since the first look is not moved at all: put back a look
// later, it would have been without its folder for the length of one.
func TestTidyDoesNotMoveASessionThatStarted(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	m.next(1, func() { m.record(func(r *tidyRecord) { r.Started = m.now.Unix() }) })
	if d := m.clear(); len(d.Aside) != 0 || !exists(m.pad) || exists(m.h.asideDir(tidySess)) {
		t.Fatalf("%+v", d)
	}
	if l := m.log(); !strings.Contains(l, "not-moved session="+tidySess) || strings.Contains(l, "put-back") {
		t.Fatalf("the log:\n%s", l)
	}
	// What lies in trash/ beside no tree is removed only if tidy put it there.
	m.write(filepath.Join(m.trash(), "mine.txt"), "mine")
	if m.clear(); !exists(filepath.Join(m.trash(), "mine.txt")) {
		t.Fatal("something else in trash/ was deleted")
	}
	os.Remove(filepath.Join(m.trash(), "mine.txt")) //nolint:errcheck
	// A name of tidy's own shape makes nothing tidy's: that was removed whole.
	m.write(filepath.Join(m.trash(), ".tidy-project", "only-copy"), "mine")
	if m.clear(); !exists(filepath.Join(m.trash(), ".tidy-project", "only-copy")) {
		t.Fatal("a directory called .tidy-project in trash/ was deleted")
	}
	if why := m.h.look(m.config(nil)).trashKept(tidySess); !strings.Contains(why, "something tidy did not put there") {
		t.Fatalf("it is not said why it stays: %q", why)
	}
	os.RemoveAll(filepath.Join(m.trash(), ".tidy-project")) //nolint:errcheck
	m.write(filepath.Join(m.trash(), ".tidy-1.tmp"), "")
	if m.clear(); exists(m.trash()) {
		t.Fatal("control: an empty entry stays")
	}
}

// What lies beside a tree in trash/ was never judged. The tree goes, and that
// stays with its place.
func TestTidyDeletesNothingBesideTheTree(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	m.write(filepath.Join(m.h.asideDir(tidySess), "mine.txt"), "mine")
	m.pass(2 * time.Hour)
	if d := m.clear(); len(d.Deleted) != 1 || len(d.Failed) != 0 || exists(filepath.Join(m.trash(), "tree")) || !exists(filepath.Join(m.trash(), "mine.txt")) {
		t.Fatalf("the tree there: %v; %+v", exists(filepath.Join(m.trash(), "tree")), d)
	}
}

// The list prints where a folder lies aside, and somebody who wants it keeps it by
// that name, or by the one it had: both keep it, and it is put back.
func TestTidyKeepsWhatLiesAside(t *testing.T) {
	boundedParallel(t)
	for name, by := range map[string]func(m *tidyMachine) string{
		"by where it lies": func(m *tidyMachine) string { return m.aside() },
		"by a file in it":  func(m *tidyMachine) string { return filepath.Join(m.aside(), "scratchpad", "notes", "a.txt") },
		"by where it was":  func(m *tidyMachine) string { return m.folder },
	} {
		t.Run(name, func(t *testing.T) {
			m := newTidyMachine(t)
			m.setAside()
			m.out.Reset()
			if err := m.h.keepPath(m.config(nil), true, by(m)); err != nil {
				t.Fatal(err)
			}
			if k := m.config(nil).Keep; !slices.Equal(k, []string{m.folder}) || !strings.Contains(m.out.String(), "it lies aside") {
				t.Fatalf("kept %v\n%s", k, m.out)
			}
			m.pass(2 * time.Hour)
			if d := m.clear(); len(d.Deleted) != 0 || !exists(filepath.Join(m.pad, "notes", "a.txt")) {
				t.Fatalf("not put back: %+v\n%s", d, m.log())
			}
		})
	}
	m := newTidyMachine(t)
	m.setAside()
	for _, p := range []string{m.h.dir, filepath.Join(m.h.dir, "aside"), filepath.Join(m.h.home, "nothing")} {
		if err := m.h.keepPath(m.config(nil), true, p); err == nil || len(m.config(nil).Keep) != 0 {
			t.Fatalf("kept %s: %v", p, m.config(nil).Keep)
		}
	}
}

// A pass killed after the move and before its second look: what is wanted goes
// back at the next pass, not an hour on. One that was judged waits its hour.
func TestTidyAsksAtOnceWhatAKilledPassDidNot(t *testing.T) {
	boundedParallel(t)
	for _, killed := range []bool{true, false} {
		m := newTidyMachine(t)
		m.setAside()
		a, err := m.h.readAside(tidySess)
		if err != nil || !a.Judged {
			t.Fatalf("%+v %v", a, err)
		}
		a.Judged = !killed
		if err := tidyWriteFile(filepath.Join(m.h.asideDir(tidySess), "meta.json"), a); err != nil {
			t.Fatal(err)
		}
		m.pass(time.Minute)
		if m.clear(); !exists(m.aside()) {
			t.Fatalf("killed %v: control: nobody wants it: %s", killed, m.log())
		}
		m.write(filepath.Join(m.h.home, ".buddy", "briefs", "next.md"), "read "+m.pad+"/notes/a.txt")
		if m.clear(); exists(filepath.Join(m.pad, "notes", "a.txt")) != killed {
			t.Fatalf("killed %v: put back %v\n%s", killed, !killed, m.log())
		}
	}
}

// A tree put where a judged one lay is not the pass's to move; one the pass took
// for the judged one is put back.
func TestTidyLeavesAReplacedAsideAlone(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.setAside()
	os.Rename(m.aside(), filepath.Join(m.h.home, "judged")) //nolint:errcheck
	m.write(filepath.Join(m.aside(), "other.txt"), "somebody's")
	m.pass(2 * time.Hour)
	if m.clear(); !exists(filepath.Join(m.aside(), "other.txt")) {
		t.Fatalf("moved or deleted:\n%s", m.log())
	}
	a, _ := m.h.readAside(tidySess)
	a.Judged = false
	tidyWriteFile(filepath.Join(m.h.asideDir(tidySess), "meta.json"), a) //nolint:errcheck
	if m.clear(); !exists(filepath.Join(m.folder, "other.txt")) {
		t.Fatalf("control: not put back:\n%s", m.log())
	}
}

// Given back through a link, the files would go wherever it leads.
func TestTidyGivesNothingBackThroughALink(t *testing.T) {
	boundedParallel(t)
	for _, linked := range []bool{true, false} {
		m := newTidyMachine(t)
		m.setAside()
		s, away := filepath.Dir(m.folder), filepath.Join(m.h.home, "away")
		if linked {
			if err := os.Rename(s, away); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(away, s); err != nil {
				t.Fatal(err)
			}
		}
		m.h.giveBack(tidySess, time.Second)
		if there := exists(m.aside()); there != linked {
			t.Fatalf("linked %v: still aside %v", linked, there)
		}
	}
}

// Two passes of the hook line never run side by side, however old the first is.
func TestTidyAutoRunsOneAtATime(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.finished(true)
	release, ok := m.h.lock("auto.lock", 10*time.Second)
	if !ok {
		t.Fatal("no lock")
	}
	m.h.env.Stdin = strings.NewReader("")
	if err := m.h.carryOut(tidyFlags{auto: true}); err != nil || !exists(m.folder) || exists(m.h.stampPath()) {
		t.Fatalf("a second pass ran beside the first: %v", err)
	}
	release()
	if m.auto(); exists(m.folder) {
		t.Fatalf("control: no pass ran:\n%s", m.log())
	}
}
