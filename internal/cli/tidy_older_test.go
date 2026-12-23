//go:build darwin

package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// ledgerAt makes dir a repository with a ledger and runs f on it.
func (m *tidyMachine) ledgerAt(dir string, now time.Time, f func(*store.Store)) string {
	m.t.Helper()
	if !exists(filepath.Join(dir, ".git")) {
		m.newRepo(dir)
	}
	p := filepath.Join(dir, ".git", ledgerName)
	st, err := store.Open(p, func() time.Time { return now })
	if err != nil {
		m.t.Fatal(err)
	}
	defer st.Close()
	f(st)
	return p
}

func (m *tidyMachine) hello(st *store.Store, id, dir string, p store.ProcRef) {
	m.t.Helper()
	if _, err := st.HelloFrom(id, "", dir, p, ""); err != nil {
		m.t.Fatal(err)
	}
}

// Whose process, which ledger, and since when, for a session with no record.
// Each keep has beside it the change that lets the folder go.
func TestTidyOlderFolderIsTiedByWhatItsSessionLeft(t *testing.T) {
	boundedParallel(t)
	claude := func(m *tidyMachine, pid int, born time.Time, cwd string) store.ProcRef {
		m.table = append(m.table, tidyProcRow{PID: pid, PPID: 9, UID: m.h.uid, Born: born.UnixMicro(), Comm: "claude"})
		if m.open.Cwd == nil {
			m.open.Cwd = map[int]string{}
		}
		m.open.Cwd[pid] = cwd
		return store.ProcRef{PID: pid, Born: born.UnixMicro()}
	}
	hourBefore := func(m *tidyMachine) time.Time { return m.born.Add(-time.Hour) }
	gone := func(m *tidyMachine) string { return filepath.Join(m.h.home, "proj.lane") }
	resumed := func(m *tidyMachine) { m.sql(`UPDATE sessions SET started=started+1800, ended=ended+1800`) }
	listed := func(m *tidyMachine, pid int, body string) {
		m.write(filepath.Join(m.h.home, ".claude", "sessions", strconv.Itoa(pid)+".json"), body)
	}
	elsewhere := func(m *tidyMachine, pid int) {
		listed(m, pid, `{"pid":`+strconv.Itoa(pid)+`,"sessionId":"`+tidyPeer+`"}`)
	}
	// copyOf is the session's repository copied whole, ledger and all, with a
	// session of its own in it.
	copyOf := func(m *tidyMachine) string {
		c := filepath.Join(m.h.home, "copied")
		m.sql(`PRAGMA wal_checkpoint(TRUNCATE)`)
		if err := os.CopyFS(c, os.DirFS(m.repo)); err != nil {
			m.t.Fatal(err)
		}
		m.said(tidyPeer, c, m.born)
		return c
	}
	runTidyCases(t, false, []tidyCase{
		// Which process.
		{"/clear: the process its row names runs on, wherever it sits", func(m *tidyMachine) {
			claude(m, tidyHarnessPID, hourBefore(m), "/elsewhere")
		}, "ran in is still running (4100)"},
		{"CONTROL: that pid is a later process", func(m *tidyMachine) {
			claude(m, tidyHarnessPID, m.now.Add(-time.Minute), "/elsewhere")
		}, ""},
		{"CONTROL: a Claude process above its worktree that runs another session", func(m *tidyMachine) {
			claude(m, 60, hourBefore(m), m.h.home)
			elsewhere(m, 60)
		}, ""},
		{"one above it that Claude Code does not list", func(m *tidyMachine) {
			claude(m, 60, hourBefore(m), m.h.home)
		}, "(60) may be the one its session ran in"},
		{"one above it, and the row names no process", func(m *tidyMachine) {
			m.sql(`UPDATE sessions SET pid=0`)
			claude(m, 60, hourBefore(m), m.h.home)
			elsewhere(m, 60)
		}, "(60) may be the one its session ran in"},
		{"one above it that went on under a new session as it ended", func(m *tidyMachine) {
			p := claude(m, 60, hourBefore(m), m.h.home)
			elsewhere(m, 60)
			m.at(m.born.Add(2*time.Second), func(st *store.Store) { m.hello(st, tidyPeer, m.repo, p) })
		}, "(60) may be the one its session ran in"},
		{"CONTROL: one above it that was another session's long before", func(m *tidyMachine) {
			p := claude(m, 60, hourBefore(m), m.h.home)
			m.at(m.born.Add(-30*time.Minute), func(st *store.Store) { m.hello(st, tidyPeer, m.repo, p) })
		}, ""},
		{"Claude Code lists it as running, somewhere no ledger is", func(m *tidyMachine) {
			claude(m, 61, m.now.Add(-time.Minute), "/elsewhere")
			listed(m, 61, `{"pid":61,"sessionId":"`+strings.ToUpper(tidySess)+`","cwd":"/elsewhere"}`)
		}, "lists its session as running (61)"},
		{"the same, asked from a session under another configuration", func(m *tidyMachine) {
			m.env["CLAUDE_CONFIG_DIR"] = filepath.Join(m.h.home, "other-config")
			claude(m, 61, m.now.Add(-time.Minute), "/elsewhere")
			listed(m, 61, `{"pid":61,"sessionId":"`+tidySess+`"}`)
		}, "lists its session as running (61)"},
		{"and listed under that other configuration alone", func(m *tidyMachine) {
			m.env["CLAUDE_CONFIG_DIR"] = filepath.Join(m.h.home, "other-config")
			claude(m, 61, m.now.Add(-time.Minute), "/elsewhere")
			m.write(filepath.Join(m.h.home, "other-config", "sessions", "61.json"), `{"pid":61,"sessionId":"`+tidySess+`"}`)
		}, "lists its session as running (61)"},
		{"CONTROL: asked from there, and nothing is against it", func(m *tidyMachine) {
			m.env["CLAUDE_CONFIG_DIR"] = filepath.Join(m.h.home, "other-config")
		}, ""},
		{"CONTROL: Claude Code's list names a process that has gone", func(m *tidyMachine) {
			listed(m, 61, `{"pid":61,"sessionId":"`+tidySess+`"}`)
		}, ""},
		{"CONTROL: Claude Code's list says something else", func(m *tidyMachine) {
			claude(m, 61, m.now.Add(-time.Minute), "/elsewhere")
			listed(m, 61, `[61]`)
		}, ""},

		// Which ledger.
		{"a second ledger, where its transcript ends, says it is live", func(m *tidyMachine) {
			other := filepath.Join(m.h.home, "other")
			m.ledgerAt(other, m.born, func(st *store.Store) { m.hello(st, tidySess, other, store.ProcRef{}) })
			b := m.read(m.transcript(tidySess))
			m.said(tidySess, other, m.born)
			m.write(m.transcript(tidySess), b+m.read(m.transcript(tidySess)))
		}, "has not ended"},
		{"its directory is gone, and nobody else ran where its ledger is", func(m *tidyMachine) {
			m.said(tidySess, gone(m), m.born)
		}, "where no ledger is"},
		{"CONTROL: its directory is gone, and another session ran where its ledger is", func(m *tidyMachine) {
			m.said(tidySess, gone(m), m.born)
			m.said(tidyPeer, m.repo, m.born)
		}, ""},
		{"its ledger is away, and a copy of it says that it has ended", func(m *tidyMachine) {
			copyOf(m)
			if err := os.Rename(m.ledger(), m.ledger()+".away"); err != nil {
				m.t.Fatal(err)
			}
		}, "only a copy of its ledger"},
		{"CONTROL: a copy of its ledger beside its own", func(m *tidyMachine) { copyOf(m) }, ""},
		{"all that is left is a copy in a scratch folder", func(m *tidyMachine) {
			at := filepath.Join(m.h.tmp, "s", "notes", "copied")
			if err := os.Rename(copyOf(m), m.h.home+"/x"); err != nil {
				m.t.Fatal(err)
			}
			m.mkdir(filepath.Dir(at))
			for from, to := range map[string]string{m.h.home + "/x": at, m.repo: m.repo + ".away"} {
				if err := os.Rename(from, to); err != nil {
					m.t.Fatal(err)
				}
			}
			m.said(tidyPeer, at, m.born)
		}, "only a copy of its ledger"},
		{"its row does not say where it ran", func(m *tidyMachine) { m.sql(`UPDATE sessions SET worktree=''`) }, "only a copy of its ledger"},
		{"it came back after its ledger was copied", func(m *tidyMachine) {
			copyOf(m)
			m.at(m.now, func(st *store.Store) { m.hello(st, tidySess, m.repo, store.ProcRef{}) })
		}, "has not ended"},
		{"one end of its transcript names no directory", func(m *tidyMachine) {
			m.write(m.transcript(tidySess), m.read(m.transcript(tidySess))+strings.Repeat(`{"type":"x"}`+"\n", 60<<10))
		}, "does not say where its session ran"},
		{"its transcript names no directory", func(m *tidyMachine) {
			m.said(tidyPeer, m.repo, m.born)
			m.write(m.transcript(tidySess), `{"message":{"content":"{\"cwd\":\"/x\"}","cwd":"/x"},"toolUseResult":{"cwd":"/x"}}`+"\n")
		}, "does not say where its session ran"},
		{"what is over its directory cannot be told", func(m *tidyMachine) {
			m.said(tidyPeer, m.repo, m.born)
			odd := filepath.Join(m.h.home, "odd")
			m.write(filepath.Join(odd, ".git"), "nonsense\n")
			m.said(tidySess, odd, m.born)
		}, "could not be told"},
		{"its transcript cannot be read", func(m *tidyMachine) {
			m.said(tidyPeer, m.repo, m.born)
			os.Chmod(m.transcript(tidySess), 0) //nolint:errcheck
		}, "could not be read"},
		{"a ledger found through a transcript cannot be read", func(m *tidyMachine) {
			odd := filepath.Join(m.h.home, "odd")
			m.write(filepath.Join(odd, ".git", ledgerName), "not a ledger")
			m.said(tidyPeer, odd, m.born)
		}, "a check cannot be made"},
		{"the transcripts cannot be listed", func(m *tidyMachine) {
			m.h.env.Cwd = m.repo
			p := filepath.Join(m.h.home, ".claude", "projects")
			os.Chmod(p, 0)                             //nolint:errcheck
			m.t.Cleanup(func() { os.Chmod(p, 0o700) }) //nolint:errcheck
		}, "a check cannot be made"},
		{"its ledger lies in it", func(m *tidyMachine) {
			dir := filepath.Join(m.pad, "copy")
			m.ledgerAt(dir, m.born, func(st *store.Store) { m.hello(st, tidySess, dir, store.ProcRef{PID: 5, Born: 5}) })
			m.ledgerAt(dir, m.born.Add(2*time.Second), func(st *store.Store) { st.Bye(tidySess, "") }) //nolint:errcheck
			m.said(tidyPeer, dir, m.born)
		}, "a ledger its session was in lies in it"},
		{"a repository in it holds a ledger a live session uses", func(m *tidyMachine) {
			dir := filepath.Join(m.pad, "copy")
			m.git(m.repo, "clone", "-q", m.repo, dir)
			m.ledgerAt(dir, m.born, func(st *store.Store) { m.hello(st, tidyPeer, dir, store.ProcRef{PID: 5, Born: 5}) })
			m.said(tidyPeer, dir, m.born)
		}, "holds a ledger a live session uses"},

		// Since when.
		{"CONTROL: it came back after an end, so its row is younger than its folder", resumed, ""},
		{"its row is younger than its folder and its transcript says so too", func(m *tidyMachine) {
			resumed(m)
			m.said(tidySess, m.repo, m.born.Add(30*time.Minute))
		}, "not made during its session"},
		{"an orphan nobody can place, from before it came back", func(m *tidyMachine) {
			resumed(m)
			m.table = append(m.table, tidyProcRow{PID: 900, PPID: 1, UID: m.h.uid, Born: m.born.Add(time.Second).UnixMicro(), Comm: "sh"})
		}, "nobody can place"},
	})
}

// A fork's file opens with the records it was copied from, dated before the
// session was: they say nothing of when it began.
func TestTidyTranscriptPlaces(t *testing.T) {
	const id = tidySess
	rec := func(dir, sess, at, more string) string {
		return `{"parentUuid":null,"cwd":"` + dir + `","sessionId":"` + sess + `","timestamp":"` + at + `"` + more + "}\n"
	}
	long := `,"message":{"content":"` + strings.Repeat("x", 100<<10) + `"}`
	middle := strings.Repeat(rec("/mid", id, "2026-12-01T12:00:00.000Z", ""), 2000)
	unix := func(s string) int64 { at, _ := time.Parse(time.RFC3339, s); return at.Unix() }
	for _, c := range []struct {
		name, body string
		dirs       []string
		first      int64
		blind      bool
	}{
		{"empty", "", nil, 0, true},
		{"both ends", rec("/a", id, "2026-12-01T10:00:00.500Z", "") + rec("/b", id, "2026-12-01T11:00:00Z", ""), []string{"/a", "/b"}, unix("2026-12-01T10:00:00Z"), false},
		{"the ends and not the middle", rec("/a", id, "2026-12-01T10:00:00Z", "") + strings.Repeat("{}\n", 200<<10) + middle + strings.Repeat("{}\n", 200<<10) + rec("/b", id, "2026-12-01T13:00:00Z", ""),
			[]string{"/a", "/b"}, unix("2026-12-01T10:00:00Z"), false},
		{"a first record longer than the window", rec("/a", id, "2026-12-01T10:00:00Z", long) + strings.Repeat("{}\n", 200<<10) + rec("/b", id, "2026-12-01T13:00:00Z", long),
			[]string{"/a", "/b"}, unix("2026-12-01T10:00:00Z"), false},
		{"a fork's first records are another's", rec("/a", tidyPeer, "2026-11-01T10:00:00Z", "") + rec("/a", strings.ToUpper(id), "2026-12-01T10:00:00Z", ""), []string{"/a"}, unix("2026-12-01T10:00:00Z"), false},
		{"somebody's text is not a record", `{"type":"user","message":{"content":"\"cwd\":\"/text\"","cwd":"/deep"}}` + "\n", nil, 0, true},
		{"nothing at its end says where", rec("/a", id, "2026-12-01T10:00:00Z", "") + strings.Repeat("{}\n", 200<<10), []string{"/a"}, unix("2026-12-01T10:00:00Z"), true},
		{"cut off mid-write", rec("/a", id, "2026-12-01T10:00:00Z", "") + `{"cwd":"/b","sess`, []string{"/a"}, unix("2026-12-01T10:00:00Z"), false},
	} {
		p := filepath.Join(t.TempDir(), id+".jsonl")
		if err := os.WriteFile(p, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := transcriptPlaces(p, id)
		if err != nil || !reflect.DeepEqual(got.Dirs, c.dirs) || got.First != c.first || got.Blind != c.blind {
			t.Errorf("%s: %+v %v, want %v first=%d blind=%v", c.name, got, err, c.dirs, c.first, c.blind)
		}
	}
	if _, err := transcriptPlaces(t.TempDir(), id); err == nil {
		t.Error("a directory was read as a transcript")
	}
}

func TestTidyLedgersOver(t *testing.T) {
	m := newTidyMachine(t)
	none := func(*store.Store) {}
	home := m.h.home
	outer := m.ledgerAt(filepath.Join(home, "outer"), m.now, none)
	inner := m.ledgerAt(filepath.Join(home, "outer", "sub", "inner"), m.now, none)
	m.git(filepath.Join(home, "outer"), "worktree", "add", "-q", "--detach", filepath.Join(home, "lane"))
	bare := filepath.Join(home, "bare.git")
	m.git(home, "init", "-q", "--bare", bare)
	m.write(filepath.Join(bare, ledgerName), "x")
	m.newRepo(filepath.Join(home, "noledger"))
	os.Symlink(filepath.Join(home, "outer"), filepath.Join(home, "alias")) //nolint:errcheck
	m.write(filepath.Join(home, "odd", ".git"), "nonsense")
	m.mkdir(filepath.Join(home, "shut", "in"))
	os.Chmod(filepath.Join(home, "shut"), 0)                           //nolint:errcheck
	t.Cleanup(func() { os.Chmod(filepath.Join(home, "shut"), 0o700) }) //nolint:errcheck

	for _, c := range []struct {
		dir  string
		want []string
		err  bool
	}{
		{"outer", []string{outer}, false},
		{"outer/sub", []string{outer}, false},
		{"outer/sub/inner", []string{inner, outer}, false},
		{"alias/sub", []string{outer}, false},
		{"lane", []string{outer}, false},
		{"outer/removed/deeper", []string{outer}, false},
		{"bare.git", []string{filepath.Join(bare, ledgerName)}, false},
		{"noledger", nil, false},
		{"nowhere", nil, false},
		{"odd", nil, true},
		{"shut/in", nil, true},
	} {
		got, err := tidyLedgersOver(filepath.Join(home, c.dir))
		sort.Strings(got)
		sort.Strings(c.want)
		if !reflect.DeepEqual(got, c.want) || (err != nil) != c.err {
			t.Errorf("%s: %v %v, want %v (error %v)", c.dir, got, err, c.want, c.err)
		}
	}
	if _, err := tidyLedgersOver("outer"); err == nil {
		t.Error("a relative directory was placed")
	}
}

func TestTidyReasonsAreCountedTogether(t *testing.T) {
	for in, want := range map[string]string{
		"a running Claude process (7935) may be the one its session ran in":             "a running Claude process may be the one its session ran in",
		"a process its session started is still running (800, node)":                    "a process its session started is still running",
		"its session ended only 3h ago":                                                 "its session ended too short a while ago",
		"its session ended only a short while ago by the clock that is never set":       "its session ended too short a while ago",
		"something in it changed 5h ago":                                                "something in it changed too short a while ago",
		"named in the note /h/.buddy/work/x (1).md":                                     "named in a note",
		"named in the open claim next":                                                  "named in an open claim",
		"named in recent or unread mail":                                                "named in recent or unread mail",
		"the git repository in it (scratchpad/a) has a worktree outside this folder":    "the git repository in it has a worktree outside this folder",
		"its session ran where no ledger is, so nothing says whether it has ended":      "its session ran where no ledger is, so nothing says whether it has ended",
		"nothing is cleared while a check cannot be made: the process table (x) failed": "nothing is cleared while a check cannot be made: the process table failed",
	} {
		if got := tidyReason(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

// The list is what a person runs before they have agreed to anything: it
// writes, moves, deletes and signals nothing, switched on or not, with
// something it could act on in front of it and a ledger in use beside it.
func TestTidyListChangesNothingItCouldClear(t *testing.T) {
	boundedParallel(t)
	for _, on := range []bool{true, false} {
		m := newTidyMachine(t)
		m.finished(on)
		m.h.env.Cwd = m.repo // so the worktrees are listed too
		m.git(m.repo, "worktree", "add", "-q", "--detach", filepath.Join(m.h.home, "proj.lane"))
		if on {
			m.record(func(r *tidyRecord) { r.Procs = []tidyProc{{PID: 800, Born: 5, Name: "node"}} })
			m.table = []tidyProcRow{{PID: 800, PPID: 1, UID: m.h.uid, Born: 5, Comm: "node"}}
			m.texts[800] = tidyProcText{EnvKnown: true, Env: []string{"A=b"}}
		} else if err := os.RemoveAll(m.h.dir); err != nil {
			t.Fatal(err)
		}
		// A ledger in use: its -wal is there to be read, and not to be folded in.
		st, err := store.Open(m.ledger(), func() time.Time { return m.now })
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		m.hello(st, tidyPeer, m.repo, store.ProcRef{})
		base := filepath.Dir(m.h.home)
		before := tidyTreeOf(t, base)
		for _, f := range []tidyFlags{{}, {scratch: true}, {processes: true}} {
			m.out.Reset()
			if err := m.h.carryOut(f); err != nil {
				t.Fatalf("on=%v %+v: %v", on, f, err)
			}
			want := "1 may go"
			switch {
			case f.processes && !on:
				want = "no leftover process is recorded"
			case on && f.scratch:
				want = "1 stay: a process its session started is still running"
			case on:
				want = "pid 800 node"
			}
			if !strings.Contains(m.out.String(), want) {
				t.Fatalf("on=%v %+v: no %q in\n%s", on, f, want, m.out)
			}
			if after := tidyTreeOf(t, base); after != before {
				t.Fatalf("on=%v %+v changed something:\n%s\nwas\n%s", on, f, after, before)
			}
		}
		if len(m.signals) != 0 {
			t.Fatalf("signalled %v", m.signals)
		}
		// Control: the same machine, acted on.
		if on {
			if m.h.carryOut(tidyFlags{processes: true, yes: true}); len(m.signals) != 1 || tidyTreeOf(t, base) == before { //nolint:errcheck
				t.Fatalf("control: signals %v\n%s", m.signals, m.out)
			}
		}
	}
}

// Another disk under a folder, and a root that is a link: neither can be built
// in a test without a mount, so the walk is told the device and the root is one.
func TestTidyStaysOnItsOwnDisk(t *testing.T) {
	m := newTidyMachine(t)
	m.finished(true)
	in, err := tidyStat(m.folder)
	if err != nil {
		t.Fatal(err)
	}
	if w, err := tidyWalk(m.folder, in); err != nil || w.mount != "" || w.foreign != "" {
		t.Fatalf("control: %+v %v", w, err)
	}
	in.UID++
	if w, err := tidyWalk(m.folder, in); err != nil || w.mount != "" || w.foreign == "" {
		t.Fatalf("a tree with another user's files: %+v %v", w, err)
	}
	in.Dev++
	if w, err := tidyWalk(m.folder, in); err != nil || w.mount == "" {
		t.Fatalf("a tree on another device: %+v %v", w, err)
	}
	m.mkdir(filepath.Join(m.h.tmp, "s", "notes")) // not a number: nobody's folder
	if fs, err := m.h.look(m.config(nil)).folders(); err != nil || len(fs) != 1 {
		t.Fatalf("control: %v %v", fs, err)
	}
	s := filepath.Join(m.h.tmp, "s")
	if err := os.Rename(s, s+"x"); err != nil {
		t.Fatal(err)
	}
	os.Symlink(s+"x", s) //nolint:errcheck
	if fs, err := m.h.look(m.config(nil)).folders(); err == nil {
		t.Fatalf("folders read through a link: %v", fs)
	}
}
