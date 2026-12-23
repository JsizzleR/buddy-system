//go:build darwin

package cli

// The tests of buddy tidy build a machine of their own under t.TempDir: a home,
// a temporary root, a ledger, a process table, an lsof answer, a clock. Nothing
// here reads or moves anything of the machine it runs on, and signal records
// instead of signalling.
//
// THE SHAPE: one machine on which the folder MAY go, checked first in every
// table (the positive control), and one change to it per case, each of which
// must keep it for its own reason. A keep without the control would pass just
// as well on a tidy that never deletes anything.

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

const (
	tidySess = "5f0c2a11-7c1e-4b7a-9d53-0a1b2c3d4e5f"
	tidyPeer = "9a9a9a9a-1111-4222-8333-444455556666"
)

type tidyMachine struct {
	t       *testing.T
	h       tidyHost
	out     *bytes.Buffer
	env     map[string]string
	now     time.Time
	mono    int64
	boot    string
	table   []tidyProcRow
	texts   map[int]tidyProcText
	open    tidyOpenFiles
	openErr error
	noProcs bool
	signals []int
	onOpen  func(n int) // called at each lsof, with its count
	opens   int
	free    uint64
	repo    string // the session's repository
	folder  string // its s/<n>
	pad     string // and scratchpad
	born    time.Time
}

const tidyHarnessPID, tidyHarnessBorn = 4100, int64(77_000_000)

// newTidyMachine is a machine on which nothing has happened yet: tidy is on.
func newTidyMachine(t *testing.T) *tidyMachine {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &tidyMachine{t: t, out: &bytes.Buffer{}, env: map[string]string{}, now: time.Now(), mono: int64(100 * time.Hour), boot: "boot-1",
		texts: map[int]tidyProcText{}, free: 500e9, born: time.Now()}
	home := filepath.Join(base, "home")
	m.env["HOME"] = home
	m.h = tidyHost{
		home: home, dir: filepath.Join(home, tidyDirRel), tmp: filepath.Join(base, "tmp", "claude-501"), uid: os.Getuid(),
		now:   func() time.Time { return m.now },
		clock: func() (string, int64, bool) { return m.boot, m.mono, m.boot != "" },
		procs: func() ([]tidyProcRow, bool) { return m.table, !m.noProcs },
		text:  func(pid int) (tidyProcText, bool) { x, ok := m.texts[pid]; return x, ok },
		open: func() (tidyOpenFiles, error) {
			m.opens++
			if m.onOpen != nil {
				m.onOpen(m.opens)
			}
			o := m.open
			if o.Cwd == nil {
				o.Cwd = map[int]string{}
			}
			return o, m.openErr
		},
		signal: func(pid int) error { m.signals = append(m.signals, pid); return nil },
		free:   func(string) (uint64, uint64, error) { return m.free, 1000e9, nil },
		wait:   10 * time.Second,
		self:   os.Getpid(),
	}
	m.h.env = Env{Stdin: strings.NewReader(""), Stdout: m.out, Stderr: m.out, Cwd: base,
		Now: m.h.now, Getenv: func(k string) string { return m.env[k] }, Sleep: func(time.Duration) {},
		ProcAlive: func(p store.ProcRef) bool {
			for _, q := range m.table {
				if q.PID == p.PID && q.Born == p.Born {
					return true
				}
			}
			return false
		}}
	m.mkdir(filepath.Join(m.h.tmp, "s"))
	m.mkdir(home)
	if err := m.h.init(0, 0, nil, false); err != nil {
		t.Fatal(err)
	}
	m.out.Reset()
	return m
}

func (m *tidyMachine) mkdir(p string) {
	m.t.Helper()
	if err := os.MkdirAll(p, 0o700); err != nil {
		m.t.Fatal(err)
	}
}

func (m *tidyMachine) write(p, text string) {
	m.t.Helper()
	m.mkdir(filepath.Dir(p))
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		m.t.Fatal(err)
	}
}

func (m *tidyMachine) git(dir string, args ...string) string {
	m.t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, args...)...)
	b, err := c.CombinedOutput()
	if err != nil {
		m.t.Fatalf("git %v: %v\n%s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}

func (m *tidyMachine) newRepo(dir string) string {
	m.mkdir(dir)
	m.git(dir, "init", "-q")
	m.write(filepath.Join(dir, "f"), "one\n")
	m.git(dir, "add", "f")
	m.git(dir, "commit", "-qm", "one")
	return dir
}

func (m *tidyMachine) ledger() string { return filepath.Join(m.repo, ".git", ledgerName) }

// at runs f on the repository's ledger with the clock standing at now.
func (m *tidyMachine) at(now time.Time, f func(*store.Store)) {
	m.t.Helper()
	st, err := store.Open(m.ledger(), func() time.Time { return now })
	if err != nil {
		m.t.Fatal(err)
	}
	defer st.Close()
	f(st)
}

func (m *tidyMachine) scratch(id string) (folder, pad string) {
	folder = filepath.Join(m.h.tmp, "s", tidyNumber(id))
	pad = filepath.Join(folder, "scratchpad")
	m.mkdir(pad)
	return folder, pad
}

func (m *tidyMachine) transcript(id string) string {
	return filepath.Join(m.h.home, ".claude", "projects", "p", id+".jsonl")
}

// said is a transcript whose one record names a directory and a time.
func (m *tidyMachine) said(id, dir string, at time.Time) {
	m.t.Helper()
	b, err := json.Marshal(map[string]string{"type": "user", "cwd": dir, "sessionId": id, "timestamp": at.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		m.t.Fatal(err)
	}
	m.write(m.transcript(id), string(b)+"\n")
}

// finished is a session that ran as they do, hooks and all, and ended; the clock
// then stands seven hours later. recorded false leaves no record behind, as a
// session from before `tidy init` does.
func (m *tidyMachine) finished(recorded bool) {
	m.t.Helper()
	m.repo = m.newRepo(filepath.Join(m.h.home, "proj"))
	m.folder, m.pad = m.scratch(tidySess)
	// Its folder is born at the disk's own time, and must be born before the
	// session ends: on a busy machine the repository alone took longer than that.
	if n := time.Now(); n.After(m.now) {
		m.now = n
	}
	m.write(filepath.Join(m.pad, "notes", "a.txt"), strings.Repeat("x", 9000))
	m.said(tidySess, m.repo, m.now)
	harness := harnessProc{Ref: store.ProcRef{PID: tidyHarnessPID, Born: tidyHarnessBorn}}
	end := m.now.Add(2 * time.Second)
	m.table = []tidyProcRow{{PID: tidyHarnessPID, PPID: 1, UID: m.h.uid, Born: tidyHarnessBorn, Comm: "claude"}}
	m.at(m.now, func(st *store.Store) {
		if _, err := st.HelloFrom(tidySess, "", m.repo, harness.Ref, ""); err != nil {
			m.t.Fatal(err)
		}
	})
	if recorded {
		m.h.start(tidySess, m.pad, m.transcript(tidySess), m.repo, harness)
		m.h.updateRecord(tidySess, func(r *tidyRecord) { r.Ledgers = []string{m.ledger()} }) //nolint:errcheck
	} else {
		m.config(func(c *tidyConfig) { c.Since = end.Unix() + 60 })
	}
	m.now = end
	if recorded {
		m.h.scan(tidySess, harness, true)
	}
	m.at(end, func(st *store.Store) {
		if _, err := st.ByeFrom(tidySess, harness.Ref, func(store.ProcRef) bool { return false }, false); err != nil {
			m.t.Fatal(err)
		}
	})
	m.table = nil
	m.pass(7 * time.Hour)
}

func (m *tidyMachine) pass(d time.Duration) { m.now, m.mono = m.now.Add(d), m.mono+int64(d) }

func (m *tidyMachine) config(change func(*tidyConfig)) tidyConfig {
	m.t.Helper()
	c, on, err := m.h.config()
	if err != nil || !on {
		m.t.Fatalf("config: on=%v %v", on, err)
	}
	if change != nil {
		change(&c)
		if err := tidyWriteFile(filepath.Join(m.h.dir, "config.json"), c); err != nil {
			m.t.Fatal(err)
		}
	}
	return c
}

func (m *tidyMachine) record(change func(*tidyRecord)) {
	m.t.Helper()
	if err := m.h.updateRecord(tidySess, change); err != nil {
		m.t.Fatal(err)
	}
}

// keep is why the one folder stays, "" when it may go.
func (m *tidyMachine) keep() string {
	m.t.Helper()
	w := m.h.look(m.config(nil))
	fs, err := w.folders()
	if err != nil {
		return "folders: " + err.Error()
	}
	for _, f := range fs {
		if f.Path == m.folder {
			return f.Keep
		}
	}
	m.t.Fatalf("the folder was not seen among %v", fs)
	return ""
}

func (m *tidyMachine) clear() tidyDone { return m.h.clearFolders(m.config(nil), "", nil) }

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

type tidyCase struct {
	name   string
	change func(m *tidyMachine)
	want   string
}

func runTidyCases(t *testing.T, recorded bool, cases []tidyCase) {
	t.Helper()
	for _, c := range append([]tidyCase{{"CONTROL: it may go", func(*tidyMachine) {}, ""}}, cases...) {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			m.finished(recorded)
			c.change(m)
			got := m.keep()
			if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
				t.Fatalf("kept because %q, want %q", got, c.want)
			}
			// The verdict and the act agree: nothing kept is moved.
			m.clear()
			if moved := !exists(m.folder); moved != (c.want == "") {
				t.Fatalf("moved = %v with verdict %q", moved, got)
			}
		})
	}
}

func TestTidyKeepsAFolderUnlessEverythingIsProved(t *testing.T) {
	boundedParallel(t)
	orphan := func(m *tidyMachine, born time.Time) {
		m.table = append(m.table, tidyProcRow{PID: 900, PPID: 1, UID: m.h.uid, Born: born.UnixMicro(), Comm: "sh"})
	}
	runTidyCases(t, true, []tidyCase{
		{"the session has not ended", func(m *tidyMachine) {
			m.at(m.now, func(st *store.Store) { st.HelloFrom(tidySess, "", m.repo, store.ProcRef{}, "") }) //nolint:errcheck
		}, "has not ended"},
		{"ended too short a while ago", func(m *tidyMachine) { m.pass(-2 * time.Hour) }, "ended only"},
		{"only the wall clock says it was long ago", func(m *tidyMachine) { m.mono -= int64(6 * time.Hour) }, "clock that is never set"},
		{"started again where no ledger is", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Started = m.now.Unix() }) }, "started again"},
		{"started again in the second it ended", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Started = r.EndWall }) }, "started again"},
		{"its record does not parse", func(m *tidyMachine) { m.write(m.h.recordPath(tidySess), "{") }, "does not parse"},
		{"its ledger knows of a later start", func(m *tidyMachine) { m.lateStart(tidyStartSlack + 1) }, "started once more than was recorded"},
		{"CONTROL: a start the hook was slow to record", func(m *tidyMachine) { m.lateStart(tidyStartSlack) }, ""},
		{"the Claude process of its last start still runs", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: 4242, PPID: 9, UID: m.h.uid, Born: 8, Comm: "claude"})
			m.sql(`UPDATE sessions SET pid = 4242`)
		}, "4242"},
		{"its record is of another version", func(m *tidyMachine) {
			m.write(m.h.recordPath(tidySess), strings.Replace(m.read(m.h.recordPath(tidySess)), `"version":1`, `"version":9`, 1))
		}, "does not parse"},
		{"its record names another session", func(m *tidyMachine) {
			m.write(m.h.recordPath(tidySess), strings.Replace(m.read(m.h.recordPath(tidySess)), tidySess, tidyPeer, 1))
		}, "does not parse"},
		{"a lost update", func(m *tidyMachine) { m.write(filepath.Join(m.h.dir, "sessions", tidySess+".unsure"), "") }, "lost"},
		{"no harness was recorded", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Harness = nil }) }, "never recorded"},
		{"when its harness started was not recorded", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Harness[0].Born = 0 }) }, "started was never recorded"},
		{"its record names no boot", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Boot = "" }) }, "names no boot"},
		{"which folder it was given was not recorded", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.ScratchIno = 0 }) }, "did not say which folder"},
		{"CONTROL: a recorded pid is taken, in another boot", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Boot, r.EndBoot = "boot-0", "boot-0" })
			m.table = []tidyProcRow{{PID: tidyHarnessPID, PPID: 1, UID: m.h.uid, Born: tidyHarnessBorn, Comm: "launched", Launchd: true}}
		}, ""},
		{"CONTROL: cut off in its first turn, in another boot", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Boot, r.EndBoot, r.Scans = "boot-0", "boot-0", 0 })
		}, ""},
		{"an earlier copy lies aside", func(m *tidyMachine) {
			m.write(filepath.Join(m.h.asideDir(tidySess), "tree", "x"), "x")
		}, "still lies aside"},
		{"a ledger its record names lies in it", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Ledgers = append(r.Ledgers, filepath.Join(m.pad, "r", ".git", ledgerName)) })
			m.write(filepath.Join(m.pad, "r", ".git", ledgerName), "")
			os.Remove(filepath.Join(m.pad, "r", ".git", ledgerName)) //nolint:errcheck
		}, "gone"},
		{"no process scan ever finished", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Scans = 0 }) }, "never looked at"},
		{"too many processes to record", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Overflow = true }) }, "more processes"},
		{"/clear: the Claude process goes on", func(m *tidyMachine) {
			m.table = []tidyProcRow{{PID: tidyHarnessPID, PPID: 1, UID: m.h.uid, Born: tidyHarnessBorn, Comm: "claude"}}
		}, "still running (4100)"},
		{"a recorded process goes on", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Procs = []tidyProc{{PID: 800, Born: 5, Name: "node"}} })
			m.table = []tidyProcRow{{PID: 800, PPID: 1, UID: m.h.uid, Born: 5, Comm: "node", Launchd: true}}
		}, "still running (800"},
		{"CONTROL: the recorded pid is another process now", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Procs = []tidyProc{{PID: 800, Born: 5, Name: "node"}} })
			m.table = []tidyProcRow{{PID: 800, PPID: 1, UID: m.h.uid, Born: 6, Comm: "node", Launchd: true}}
		}, ""},
		{"the folder is a new one under the old name", func(m *tidyMachine) {
			os.Rename(m.folder, m.folder+"x") //nolint:errcheck
			m.scratch(tidySess)
		}, "something made a new one"},
		{"the transcript went on", func(m *tidyMachine) {
			os.Chtimes(m.transcript(tidySess), m.now, m.now) //nolint:errcheck
		}, "transcript was written"},
		{"the transcript is gone", func(m *tidyMachine) { os.Remove(m.transcript(tidySess)) }, "transcript could not"},
		{"a file is open in it", func(m *tidyMachine) {
			m.open.Paths = []tidyOpen{{55, filepath.Join(m.pad, "notes", "a.txt")}}
		}, "working directory in it (55)"},
		{"CONTROL: a file is open beside it", func(m *tidyMachine) { m.open.Paths = []tidyOpen{{55, m.folder + "0/a.txt"}} }, ""},
		{"lsof could not be asked", func(m *tidyMachine) { m.openErr = errors.New("lsof did not list this process") }, "a check cannot be made"},
		{"the process table would not come", func(m *tidyMachine) { m.noProcs = true }, "process table"},
		{"the boot could not be read", func(m *tidyMachine) { m.boot = "" }, "clock could not"},
		{"a process's environment names it", func(m *tidyMachine) {
			m.table = []tidyProcRow{{PID: 70, PPID: 60, UID: m.h.uid, Born: 9, Comm: "node"}}
			m.texts[70] = tidyProcText{EnvKnown: true, Env: []string{"TMPDIR=/tmp/claude-501/s/" + tidyNumber(tidySess) + "/scratchpad/t/"}}
		}, "names it (70)"},
		{"a process of the session at any depth", func(m *tidyMachine) {
			m.table = []tidyProcRow{{PID: 70, PPID: 60, UID: m.h.uid, Born: 9, Comm: "node"}}
			m.texts[70] = tidyProcText{EnvKnown: true, Env: []string{tidyEnvSession + strings.ToUpper(tidySess)}}
		}, "of its session is still running (70)"},
		{"an orphan nobody can place, from its lifetime", func(m *tidyMachine) { orphan(m, m.born.Add(time.Second)) }, "nobody can place"},
		{"CONTROL: such an orphan from after it", func(m *tidyMachine) { orphan(m, m.now) }, ""},
		{"CONTROL: such an orphan that launchd started", func(m *tidyMachine) { orphan(m, m.born.Add(time.Second)); m.table[0].Launchd = true }, ""},
		{"CONTROL: such an orphan whose child names another session", func(m *tidyMachine) {
			orphan(m, m.born.Add(time.Second))
			m.table = append(m.table, tidyProcRow{PID: 901, PPID: 900, UID: m.h.uid, Born: 9, Comm: "node"})
			m.texts[901] = tidyProcText{EnvKnown: true, Env: []string{tidyEnvSession + tidyPeer}}
		}, ""},
		{"an open claim names the folder", func(m *tidyMachine) {
			m.at(m.now, func(st *store.Store) {
				si, _ := st.HelloFrom(tidyPeer, "", m.repo, store.ProcRef{}, "")
				if err := st.Claim(tidyPeer, si.Incarnation, "next", "read "+m.pad, []string{"f"}); err != nil {
					m.t.Fatal(err)
				}
			})
		}, "named in the open claim next"},
		{"mail of the last day names the session", func(m *tidyMachine) {
			m.at(m.now, func(st *store.Store) {
				st.HelloFrom(tidyPeer, "", m.repo, store.ProcRef{}, "") //nolint:errcheck
				tg, err := st.ResolveTarget(tidyPeer)
				if err != nil {
					m.t.Fatal(err)
				}
				if _, err := st.Send(tg, "op", "your predecessor is "+tidySess, store.SendOpts{SenderKnown: true}); err != nil {
					m.t.Fatal(err)
				}
			})
		}, "mail"},
		{"a brief names the folder's number", func(m *tidyMachine) {
			m.write(filepath.Join(m.h.home, ".buddy", "briefs", "next.md"), "see s/"+tidyNumber(tidySess)+"/scratchpad/out")
		}, "named in the note"},
		{"a note that cannot be read", func(m *tidyMachine) {
			p := filepath.Join(m.h.home, ".buddy", "work", "x.md")
			m.write(p, "?")
			os.Chmod(p, 0) //nolint:errcheck
		}, "a check cannot be made"},
		{"the operator keeps something in it", func(m *tidyMachine) {
			if err := m.h.keepPath(m.config(nil), true, filepath.Join(m.pad, "notes")); err != nil {
				m.t.Fatal(err)
			}
		}, "asked to keep it"},
		{"something in it changed, with an old date on it", func(m *tidyMachine) {
			// ctime cannot be set, so the clock is moved: the session was over
			// eight hours ago, and the copy was made five hours ago.
			p := filepath.Join(m.pad, "notes", "copied.txt")
			m.write(p, "new")
			old := m.now.Add(-1000 * time.Hour)
			os.Chtimes(p, old, old) //nolint:errcheck
			m.back(3 * time.Hour)
			m.pass(-2 * time.Hour)
		}, "changed"},
		{"the folder is a link", func(m *tidyMachine) {
			os.Rename(m.folder, m.folder+"x")  //nolint:errcheck
			os.Symlink(m.folder+"x", m.folder) //nolint:errcheck
		}, "not a plain directory"},
		{"a ledger that exists and is not one", func(m *tidyMachine) {
			m.write(filepath.Join(m.h.home, fleetHomeRel, "f", "buddy.db"), "not a ledger")
		}, "a check cannot be made"},
		{"the session records cannot be listed", func(m *tidyMachine) { m.shut(filepath.Join(m.h.dir, "sessions")) }, "a check cannot be made"},
		{"the notes are behind a link that leads nowhere", func(m *tidyMachine) {
			m.mkdir(filepath.Join(m.h.home, ".buddy"))
			os.Symlink("work", filepath.Join(m.h.home, ".buddy", "work")) //nolint:errcheck
		}, "a check cannot be made"},
		{"CONTROL: a note that is a link to a file now gone", func(m *tidyMachine) {
			m.mkdir(filepath.Join(m.h.home, ".buddy", "work"))
			os.Symlink("gone.md", filepath.Join(m.h.home, ".buddy", "work", "x.md")) //nolint:errcheck
		}, ""},
		{"no ledger has a row of it", func(m *tidyMachine) { m.sql(`DELETE FROM sessions`) }, "no ledger knows its session"},
		{"its row has ended and names a process that runs", func(m *tidyMachine) {
			m.sql(`INSERT INTO session_procs (session_id, pid, born, registered) SELECT session_id, 4300, 7, started FROM sessions`)
			m.table = []tidyProcRow{{PID: 4300, PPID: 9, UID: m.h.uid, Born: 7, Comm: "launcher"}}
		}, "registered to a running process (4300)"},
		{"it went on in a second transcript, of another directory", func(m *tidyMachine) {
			p := filepath.Join(m.h.home, ".claude", "projects", "q", tidySess+".jsonl")
			m.write(p, m.read(m.transcript(tidySess)))
			os.Chtimes(p, m.now, m.now) //nolint:errcheck
		}, "transcript was written"},
		{"it came back, and no scan was made since", func(m *tidyMachine) {
			var was tidyRecord
			m.record(func(r *tidyRecord) { was = *r })
			m.comesBack()
			m.record(func(r *tidyRecord) {
				r.Started, r.EndWall, r.EndMono, r.EndBoot, r.Harness = was.Started, was.EndWall, was.EndMono, was.EndBoot, was.Harness
			})
			m.open.Paths = nil
			os.RemoveAll(filepath.Join(m.pad, "t")) //nolint:errcheck
		}, "never looked at"},
		{"no transcript is known", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Transcript = "" })
			os.Remove(m.transcript(tidySess)) //nolint:errcheck
		}, "transcript was not found"},
		{"a directory in it cannot be read", func(m *tidyMachine) { m.shut(filepath.Join(m.pad, "notes")) }, "could not be read through"},
		{"its ledger is gone", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Ledgers = append(r.Ledgers, filepath.Join(m.h.home, "gone", "buddy.db")) })
		}, "is gone"},
	})
}

// shut makes a directory one that cannot be read, until the test is over.
func (m *tidyMachine) shut(p string) {
	m.t.Helper()
	if err := os.Chmod(p, 0); err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() {
		filepath.WalkDir(filepath.Dir(m.h.home), func(q string, e os.DirEntry, err error) error { //nolint:errcheck
			if e != nil && e.IsDir() {
				os.Chmod(q, 0o700) //nolint:errcheck // wherever it was moved to since
			}
			return nil
		})
	})
}

// next runs do once, at the first look at the clock after the n-th look at the
// machine: judging is over then, and the log's line is being written.
func (m *tidyMachine) next(n int, do func()) {
	m.h.now = func() time.Time {
		if m.opens >= n && do != nil {
			f := do
			do = nil
			f()
		}
		return m.now
	}
}

// back moves everything that says when the session was, d into the past.
func (m *tidyMachine) back(d time.Duration) {
	m.t.Helper()
	db, err := sql.Open("sqlite", m.ledger())
	if err != nil {
		m.t.Fatal(err)
	}
	defer db.Close()
	n := int64(d.Seconds())
	if _, err := db.Exec(`UPDATE sessions SET started=started-?, ended=ended-?, last_seen=last_seen-?`, n, n, n); err != nil {
		m.t.Fatal(err)
	}
	m.record(func(r *tidyRecord) { r.First -= n; r.Started -= n; r.EndWall -= n; r.EndMono = 0 })
	fi, err := os.Stat(m.transcript(tidySess))
	if err != nil {
		m.t.Fatal(err)
	}
	at := fi.ModTime().Add(-d)
	os.Chtimes(m.transcript(tidySess), at, at) //nolint:errcheck
}

// lateStart is a start of the session, s seconds after the one on its record, that
// only its ledger knows of: tidy was off.
func (m *tidyMachine) lateStart(s int64) {
	r, err := m.h.readRecord(tidySess)
	if err != nil {
		m.t.Fatal(err)
	}
	m.sql(`UPDATE sessions SET started = ?, ended = ?`, r.Started+s, r.Started+s+1)
}
