//go:build darwin

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// lane is a finished lane's worktree: a branch with two commits, landed on main
// as one, its session over. The worktree may go.
func (m *tidyMachine) lane() string {
	m.t.Helper()
	m.repo = m.newRepo(filepath.Join(m.h.home, "proj"))
	wt := filepath.Join(m.h.home, "proj.lane")
	m.git(m.repo, "worktree", "add", "-q", "-b", "lane", wt)
	m.write(filepath.Join(m.repo, ".git", "info", "exclude"), "out/\n")
	m.write(filepath.Join(wt, "a b"), "print(\"a b\")\n")
	m.git(wt, "add", ".")
	m.git(wt, "commit", "-qm", "WIP one")
	m.write(filepath.Join(wt, "f"), "one\ntwo\n")
	m.git(wt, "commit", "-qam", "WIP two")
	m.land("print(\"a b\")\n")
	m.at(m.now, func(st *store.Store) { st.HelloFrom(tidySess, "lane", wt, store.ProcRef{}, "") }) //nolint:errcheck
	m.h.start(tidySess, "", "", wt, harnessProc{Ref: store.ProcRef{PID: tidyHarnessPID, Born: tidyHarnessBorn}})
	m.now = m.now.Add(2 * time.Second)
	m.at(m.now, func(st *store.Store) {
		st.ByeFrom(tidySess, store.ProcRef{}, func(store.ProcRef) bool { return false }, true) //nolint:errcheck
	})
	m.pass(time.Hour)
	m.h.env.Cwd = m.repo
	return wt
}

// land squashes what the lane made onto main, with text in its first file.
func (m *tidyMachine) land(text string) {
	m.write(filepath.Join(m.repo, "a b"), text)
	m.write(filepath.Join(m.repo, "f"), "one\ntwo\n")
	m.git(m.repo, "add", ".")
	m.git(m.repo, "commit", "-qm", "the lane, squashed")
}

func TestTidyRemovesOnlyAFinishedWorktree(t *testing.T) {
	boundedParallel(t)
	for _, c := range []struct {
		name   string
		change func(m *tidyMachine, wt string)
		want   string // "" is: removed
	}{
		{"CONTROL: landed as one commit", func(*tidyMachine, string) {}, ""},
		{"CONTROL: landed as it was", func(m *tidyMachine, wt string) {
			m.git(m.repo, "reset", "-q", "--hard", "HEAD~1")
			m.git(m.repo, "merge", "-q", "--ff-only", "lane")
		}, ""},
		{"CONTROL: a commit amended away, which its branch's reflog keeps", func(m *tidyMachine, wt string) {
			m.git(wt, "commit", "-q", "--amend", "-m", "WIP two, again")
		}, ""},
		{"not landed", func(m *tidyMachine, wt string) { m.git(m.repo, "reset", "-q", "--hard", "HEAD~1") }, "not on main"},
		{"landed with one space changed", func(m *tidyMachine, wt string) {
			m.git(m.repo, "reset", "-q", "--hard", "HEAD~1")
			m.land("print(\"ab\")\n")
		}, "landed changed"},
		{"an edit nobody committed", func(m *tidyMachine, wt string) { m.write(filepath.Join(wt, "f"), "mine\n") }, "not committed"},
		{"a file git does not know", func(m *tidyMachine, wt string) { m.write(filepath.Join(wt, "new"), "mine\n") }, "not committed"},
		{"and one the repository's configuration hides", func(m *tidyMachine, wt string) {
			m.git(m.repo, "config", "status.showUntrackedFiles", "no")
			m.write(filepath.Join(wt, "new"), "mine\n")
		}, "not committed"},
		{"an edit git was told not to look at", func(m *tidyMachine, wt string) {
			m.git(wt, "update-index", "--assume-unchanged", "f")
			m.write(filepath.Join(wt, "f"), "mine\n")
		}, "told not to look at changes in f"},
		{"an edit behind skip-worktree", func(m *tidyMachine, wt string) {
			m.git(wt, "update-index", "--skip-worktree", "f")
			m.write(filepath.Join(wt, "f"), "mine\n")
		}, "told not to look at changes in f"},
		{"locked", func(m *tidyMachine, wt string) { m.git(m.repo, "worktree", "lock", wt) }, "locked"},
		{"a merge under way", func(m *tidyMachine, wt string) {
			m.write(filepath.Join(m.repo, ".git", "worktrees", "proj.lane", "MERGE_HEAD"), "")
		}, "under way"},
		{"its session is live", func(m *tidyMachine, wt string) {
			m.at(m.now, func(st *store.Store) { st.HelloFrom(tidySess, "", wt, store.ProcRef{}, "") }) //nolint:errcheck
		}, "has not ended"},
		{"its session started where no ledger is", func(m *tidyMachine, wt string) { m.record(func(r *tidyRecord) { r.Started = m.now.Unix() }) }, "may have started again"},
		{"another session is in it", func(m *tidyMachine, wt string) {
			m.at(m.now, func(st *store.Store) { st.HelloFrom(tidyPeer, "", wt, store.ProcRef{}, "") }) //nolint:errcheck
		}, "has not ended"},
		{"another session is in it, by another spelling of its path", func(m *tidyMachine, wt string) {
			as := filepath.Join(filepath.Dir(m.h.home), "alias")
			os.Symlink(m.h.home, as) //nolint:errcheck
			m.at(m.now, func(st *store.Store) { m.hello(st, tidyPeer, filepath.Join(as, "proj.lane"), store.ProcRef{}) })
		}, "has not ended"},
		{"CONTROL: a session is in a directory now gone", func(m *tidyMachine, wt string) {
			m.at(m.now, func(st *store.Store) { m.hello(st, tidyPeer, wt+".gone", store.ProcRef{}) })
		}, ""},
		{"an edit of the same length with its date put back, where git is told to trust that", func(m *tidyMachine, wt string) {
			f, old := filepath.Join(wt, "f"), time.Now().Add(-2*time.Hour)
			os.Chtimes(f, old, old) //nolint:errcheck
			m.git(m.repo, "config", "core.trustctime", "false")
			m.git(m.repo, "config", "core.checkStat", "minimal")
			m.git(wt, "status")
			time.Sleep(1100 * time.Millisecond) // git compares change times by the second
			m.write(f, "one\nTWO\n")
			os.Chtimes(f, old, old) //nolint:errcheck
			if s := m.git(wt, "status", "--porcelain"); s != "" {
				m.t.Fatalf("git sees it by itself, so this proves nothing: %s", s)
			}
		}, "not committed"},
		{"those who worked at its path had ended before it was made", func(m *tidyMachine, wt string) {
			m.sql(`UPDATE sessions SET started=started-100, ended=ended-100`)
			m.record(func(r *tidyRecord) { r.Started -= 100 })
		}, "no session is known"},
		{"nobody is known to have worked in it", func(m *tidyMachine, wt string) { m.sql(`DELETE FROM sessions`) }, "no session is known"},
		{"an open claim has its branch's name", func(m *tidyMachine, wt string) {
			m.at(m.now, func(st *store.Store) {
				si, _ := st.HelloFrom(tidyPeer, "", m.repo, store.ProcRef{}, "")
				if err := st.Claim(tidyPeer, si.Incarnation, "lane", "parked", []string{"f"}); err != nil {
					m.t.Fatal(err)
				}
			})
		}, "an open claim is about it"},
		{"a process is in it", func(m *tidyMachine, wt string) { m.open.Paths = []tidyOpen{{66, wt}} }, "working directory in it (66)"},
		{"lsof could not be asked", func(m *tidyMachine, wt string) { m.openErr = errTidyTest }, "a check cannot be made"},
		{"the operator keeps it", func(m *tidyMachine, wt string) { m.h.keepPath(m.config(nil), true, wt) }, "asked to keep it"}, //nolint:errcheck
		{"a repository under an ignored directory", func(m *tidyMachine, wt string) { m.newRepo(filepath.Join(wt, "out", "r")) }, "another repository is inside it"},
		{"a worktree under an ignored directory", func(m *tidyMachine, wt string) {
			m.git(m.repo, "worktree", "add", "-q", "--detach", filepath.Join(wt, "out", "sub"))
		}, "another worktree is inside it"},
		{"it is a link now", func(m *tidyMachine, wt string) {
			os.Rename(wt, wt+"x")  //nolint:errcheck
			os.Symlink(wt+"x", wt) //nolint:errcheck
		}, "not a plain directory"},
		{"its .git says nothing", func(m *tidyMachine, wt string) { m.write(filepath.Join(wt, ".git"), "nonsense") }, "git could not read it"},
		{"its .git names another repository's worktree", func(m *tidyMachine, wt string) {
			two := m.newRepo(filepath.Join(m.h.home, "two"))
			m.git(two, "worktree", "add", "-q", "--detach", filepath.Join(m.h.home, "two.x"))
			m.write(filepath.Join(wt, ".git"), m.read(filepath.Join(m.h.home, "two.x", ".git")))
		}, "does not belong to this repository"},
		{"its index cannot be read", func(m *tidyMachine, wt string) {
			m.write(filepath.Join(m.repo, ".git", "worktrees", "proj.lane", "index"), "nonsense")
		}, "git could not list its files"},
		{"its repository keeps its refs in a table", func(m *tidyMachine, wt string) { m.mkdir(filepath.Join(m.repo, ".git", "reftable")) }, "in a form this does not read"},
		{"detached, at a commit whose change landed as another", func(m *tidyMachine, wt string) { m.git(wt, "checkout", "-q", "--detach") }, "on no branch and not on main"},
		{"CONTROL: detached, at a commit of main's", func(m *tidyMachine, wt string) { m.git(wt, "checkout", "-q", "--detach", "main") }, ""},
		{"detached, at one of nobody's", func(m *tidyMachine, wt string) {
			m.git(wt, "checkout", "-q", "--detach")
			m.write(filepath.Join(wt, "f"), "alone\n")
			m.git(wt, "commit", "-qam", "alone")
		}, "is on no branch"},
		{"back on its branch, from a commit of nobody's", func(m *tidyMachine, wt string) {
			m.git(wt, "checkout", "-q", "--detach")
			m.write(filepath.Join(wt, "f"), "alone\n")
			m.git(wt, "commit", "-qam", "alone")
			m.git(wt, "checkout", "-q", "lane")
		}, "is on no branch"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			wt := m.lane()
			c.change(m, wt)
			run := func(yes bool) {
				m.out.Reset()
				m.h.worktreesVerb(m.config(nil), tidyFlags{worktrees: true, yes: yes}) //nolint:errcheck // its words are read
			}
			run(false)
			if !exists(wt) {
				t.Fatal("a listing removed it")
			}
			// Without its path, which has this case's name in it.
			said := strings.ReplaceAll(m.out.String(), filepath.Dir(m.h.home), "")
			if c.want != "" && !strings.Contains(said, c.want) {
				t.Fatalf("want %q in\n%s", c.want, said)
			}
			if strings.Contains(said, "/home/proj: ") {
				t.Fatalf("the main checkout is listed as a worktree:\n%s", said)
			}
			run(true)
			if exists(wt) != (c.want != "") {
				t.Fatalf("there = %v:\n%s", exists(wt), m.out)
			}
			if got := m.git(m.repo, "branch", "--list", "lane"); got == "" {
				t.Fatal("its branch went with it")
			}
			if c.want == "" && !strings.Contains(m.log(), "remove-worktree session="+tidySess) {
				t.Fatalf("no line in the log:\n%s", m.log())
			}
		})
	}
}

// Files git ignores go with a worktree and are in nobody's commit, so they are
// listed first, and what goes is what was listed.
func TestTidyRemovesIgnoredFilesOnlyAsListed(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	wt := m.lane()
	m.write(filepath.Join(wt, "out", "report.txt"), "one")
	run := func(yes bool) string {
		m.out.Reset()
		m.h.worktreesVerb(m.config(nil), tidyFlags{worktrees: true, yes: yes, session: strings.ToUpper(tidySess)}) //nolint:errcheck
		return m.out.String()
	}
	if got := run(true); !exists(wt) || !strings.Contains(got, "have not been listed") || !strings.Contains(got, "1 ignored file(s) would go with it:\n              out/report.txt\n") {
		t.Fatalf("removed unlisted files:\n%s", got)
	}
	m.write(filepath.Join(wt, "out", "report.txt"), "two")
	if got := run(true); !exists(wt) || !strings.Contains(got, "have not been listed") {
		t.Fatalf("a file written since was removed:\n%s", got)
	}
	m.pass(25 * time.Hour)
	if got := run(true); !exists(wt) || !strings.Contains(got, "over a day old") {
		t.Fatalf("an old listing was taken for an answer:\n%s", got)
	}
	if got := run(true); exists(wt) {
		t.Fatalf("control: listed and unchanged, it goes:\n%s", got)
	}
}

func TestTidyAsksAboutOneSessionsWorktrees(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	wt := m.lane()
	if err := m.h.worktreesVerb(m.config(nil), tidyFlags{worktrees: true, yes: true, session: tidyPeer}); err != nil || !exists(wt) {
		t.Fatalf("another session's was removed: %v\n%s", err, m.out)
	}
	// What changes between the list and the removal is asked again.
	base := m.opens
	m.onOpen = func(n int) {
		if n == base+2 {
			os.WriteFile(filepath.Join(wt, "f"), []byte("mine\n"), 0o600) //nolint:errcheck
		}
	}
	if err := m.h.worktreesVerb(m.config(nil), tidyFlags{worktrees: true, yes: true}); err == nil || !exists(wt) {
		t.Fatalf("an edit made while it ran was removed: %v\n%s", err, m.out)
	}
}

// Between the list and the removal everything is asked again. Git looks again
// itself, but only for changes: what it does not ask about must stop it here.
func TestTidyAsksAgainBeforeItRemovesAWorktree(t *testing.T) {
	boundedParallel(t)
	for _, c := range []struct {
		name, want string
		do         func(m *tidyMachine, wt string)
	}{
		{"CONTROL: nothing happens", "", func(*tidyMachine, string) {}},
		{"a session starts in it", "has not ended", func(m *tidyMachine, wt string) {
			m.at(m.now, func(st *store.Store) { m.hello(st, tidyPeer, wt, store.ProcRef{}) })
		}},
		{"an ignored file in it is written", "it changed while this ran", func(m *tidyMachine, wt string) {
			m.write(filepath.Join(wt, "out", "report.txt"), "two")
		}},
		{"a commit on no branch is made in it, once it was judged", "a commit was made in it", func(m *tidyMachine, wt string) {
			m.git(wt, "checkout", "-q", "--detach")
			m.write(filepath.Join(wt, "f"), "alone\n")
			m.git(wt, "commit", "-qam", "alone")
		}},
		{"the log cannot be written", "the log could not be written", func(m *tidyMachine, wt string) {
			os.Remove(filepath.Join(m.h.dir, "log")) //nolint:errcheck
			m.mkdir(filepath.Join(m.h.dir, "log"))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			wt := m.lane()
			m.write(filepath.Join(wt, "out", "report.txt"), "one")
			run := func(yes bool) error {
				return m.h.worktreesVerb(m.config(nil), tidyFlags{worktrees: true, yes: yes})
			}
			if err := run(false); err != nil {
				t.Fatal(err)
			}
			// A look reads the ledgers before lsof, so a session is made to start in
			// the first look's lsof: the second look is the first to see it.
			base := m.opens
			if strings.HasPrefix(c.want, "a commit was made") {
				m.next(base+2, func() { c.do(m, wt) })
			}
			m.onOpen = func(n int) {
				if strings.HasPrefix(c.want, "a commit was made") {
					return
				}
				if n == base+1 && c.want == "has not ended" || n == base+2 && c.want != "has not ended" {
					c.do(m, wt)
				}
			}
			m.out.Reset()
			err := run(true)
			said := strings.ReplaceAll(m.out.String(), filepath.Dir(m.h.home), "")
			if (err == nil) != (c.want == "") || exists(wt) != (c.want != "") || strings.Contains(said, "not removed: ") != (c.want != "") || !strings.Contains(said, c.want) {
				t.Fatalf("there = %v, %v:\n%s", exists(wt), err, said)
			}
		})
	}
}

// Of two worktrees that may go, one is taken up meanwhile: what is found out
// about the one must not speak for the other.
func TestTidyAsksEachWorktreeAboutItself(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	first := m.lane()
	second := filepath.Join(m.h.home, "proj.second")
	m.git(m.repo, "worktree", "add", "-q", "--detach", second, "main")
	m.at(m.now, func(st *store.Store) { m.hello(st, tidyPeer, second, store.ProcRef{}) })
	m.at(m.now.Add(time.Second), func(st *store.Store) { st.Bye(tidyPeer, "") }) //nolint:errcheck
	m.pass(time.Hour)
	looks := 0
	m.onOpen = func(int) {
		if looks++; looks == 2 { // the first's second look; the next is this one's own
			m.at(m.now, func(st *store.Store) { m.hello(st, tidyPeer, second, store.ProcRef{}) })
		}
	}
	m.h.worktreesVerb(m.config(nil), tidyFlags{worktrees: true, yes: true}) //nolint:errcheck
	if exists(first) || !exists(second) || looks != 3 {
		t.Fatalf("first there = %v, second there = %v after %d looks\n%s", exists(first), exists(second), looks, m.out)
	}
}

func TestTidyKeepsAWorktreeItCannotSpeakFor(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	wt := m.lane()
	in, err := tidyStat(wt)
	if err != nil {
		t.Fatal(err)
	}
	w := m.h.look(m.config(nil))
	for _, c := range []struct {
		dev  int64
		uid  int
		want string
	}{{0, 0, ""}, {1, 0, "another disk is mounted in it"}, {0, 1, "it holds a file of another user's"}} {
		as := in
		as.Dev, as.UID = in.Dev+c.dev, in.UID+c.uid
		if got := w.worktreeClean(&tidyWorktree{Path: wt}, as); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
	// Asked about one, it judges that one and nothing after it.
	m.git(m.repo, "worktree", "add", "-q", "--detach", filepath.Join(m.h.home, "proj.other"), "main")
	all, err := w.worktrees(filepath.Join(m.repo, ".git"), wt)
	if err != nil || len(all) != 2 || all[0].Keep != "" || all[1].Keep != "it was not asked about" {
		t.Fatalf("%+v %v", all, err)
	}
	m.git(m.repo, "branch", "-m", "main", "trunk")
	if err := m.h.worktreesVerb(m.config(nil), tidyFlags{worktrees: true, yes: true}); err == nil || !strings.Contains(err.Error(), "no branch called main") || !exists(wt) {
		t.Fatalf("with nothing to have landed on: %v", err)
	}
}

// An ended session speaks for a worktree by the name it worked under. A link that
// leads there now may have led elsewhere then; a live session keeps it by either.
func TestTidyWorktreeOfASessionUnderAnotherName(t *testing.T) {
	boundedParallel(t)
	for _, c := range []struct{ name, want, sql string }{
		{"ended, by a link", "no session is known to have worked in it", ``},
		{"live, by a link", "a session in it has not ended", `UPDATE sessions SET ended = NULL`},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			wt := m.lane()
			if l, err := m.h.look(m.config(nil)).worktrees(filepath.Join(m.repo, ".git"), wt); err != nil || l[0].Keep != "" {
				t.Fatalf("control: %+v %v", l, err)
			}
			link := filepath.Join(m.h.home, "way")
			if err := os.Symlink(wt, link); err != nil {
				t.Fatal(err)
			}
			m.sql(`UPDATE sessions SET worktree = ?`, link)
			if c.sql != "" {
				m.sql(c.sql)
			}
			if l, err := m.h.look(m.config(nil)).worktrees(filepath.Join(m.repo, ".git"), wt); err != nil || !strings.Contains(l[0].Keep, c.want) {
				t.Fatalf("%+v %v, want %q", l, err, c.want)
			}
		})
	}
}

// A session of the worktree that stood here before, resumed since, is asked about
// before its row is put aside as an old one's.
func TestTidyWorktreeOfAnEarlierSessionThatCameBack(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	wt := m.lane()
	in, err := tidyStat(wt)
	if err != nil {
		t.Fatal(err)
	}
	m.at(time.Unix(in.Born/1e9-7200, 0), func(st *store.Store) {
		st.HelloFrom(tidyPeer, "earlier", wt, store.ProcRef{}, "") //nolint:errcheck
	})
	m.at(time.Unix(in.Born/1e9-3600, 0), func(st *store.Store) {
		st.ByeFrom(tidyPeer, store.ProcRef{}, func(store.ProcRef) bool { return false }, true) //nolint:errcheck
	})
	look := func() string {
		l, err := m.h.look(m.config(nil)).worktrees(filepath.Join(m.repo, ".git"), wt)
		if err != nil {
			t.Fatal(err)
		}
		return l[0].Keep
	}
	if got := look(); got != "" {
		t.Fatalf("control: %q", got)
	}
	m.h.updateRecord(tidyPeer, func(r *tidyRecord) { r.Started = m.now.Unix() }) //nolint:errcheck
	if got := look(); !strings.Contains(got, "may have started again (earlier)") {
		t.Fatalf("%q", got)
	}
}

// What --yes will remove is on the screen before it: no file is left to a count
// that its own directory does not carry, and no line is cut.
func TestTidyNamesTheIgnoredFiles(t *testing.T) {
	files := []string{".env", "docs/a.md", "docs/deep/b.md"}
	for i := 0; i < 6; i++ {
		files = append(files, fmt.Sprintf("node_modules/m%d/x.js", i))
	}
	if got := tidyTops(files); !slices.Equal(got, []string{".env", "docs/a.md", "docs/deep/b.md", "node_modules/ (6 files)"}) {
		t.Fatalf("%q", got)
	}
	m := newTidyMachine(t)
	long := strings.Repeat("x", 200)
	var many []string
	for i := 0; i < 40; i++ {
		many = append(many, fmt.Sprintf("%s-%d", long, i))
	}
	m.h.printWorktree(tidyWorktree{Path: m.h.home, Ignored: many})
	for _, f := range many {
		if !strings.Contains(m.out.String(), f+"\n") {
			t.Fatalf("%s is not listed", f)
		}
	}
}
