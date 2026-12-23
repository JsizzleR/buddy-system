//go:build darwin

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JsizzleR/buddy-system/internal/store"
)

// left is a finished session with one recorded process still running, an orphan
// in the session's own scratch folder: it may be asked to quit.
func (m *tidyMachine) left() {
	m.t.Helper()
	m.finished(true)
	m.record(func(r *tidyRecord) { r.Procs = []tidyProc{{PID: 800, Born: 5, Name: "node", Via: "env"}} })
	m.table = []tidyProcRow{
		{PID: 800, PPID: 1, UID: m.h.uid, Born: 5, Comm: "node"},
		{PID: 801, PPID: 800, UID: m.h.uid, Born: 6, Comm: "node"},
	}
	m.texts[800] = tidyProcText{Names: []string{"/usr/local/bin/node", "node"}, EnvKnown: true, Env: []string{tidyEnvSession + tidySess}}
	m.open.Cwd = map[int]string{800: m.pad}
}

func TestTidySignalsOnlyAProvenLeftover(t *testing.T) {
	boundedParallel(t)
	listen := func(m *tidyMachine) {
		m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Name: "127.0.0.1:5432", Internet: true, Listens: true})
	}
	unix := func(m *tidyMachine) {
		m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Dev: "0xa", Name: "/tmp/s", Listens: true})
	}
	cases := []struct {
		name   string
		change func(m *tidyMachine)
		flags  tidyFlags
		want   string // in the output; "" is: signalled
	}{
		{"CONTROL: it is asked to quit", func(*tidyMachine) {}, tidyFlags{}, ""},
		{"CONTROL: and by a coordinator, in its own folder", func(*tidyMachine) {}, tidyFlags{own: true, session: strings.ToUpper(tidySess)}, ""},
		{"another session was asked about", func(*tidyMachine) {}, tidyFlags{session: tidyPeer}, "no leftover process"},
		{"another pid was asked about", func(*tidyMachine) {}, tidyFlags{pid: 801}, "no leftover process"},
		{"a lost update of its session's record", func(m *tidyMachine) { m.write(m.h.unsurePath(tidySess), "") }, tidyFlags{}, "a note about its session was lost"},
		{"no ledger has a row of its session", func(m *tidyMachine) { m.sql(`DELETE FROM sessions`) }, tidyFlags{}, "no ledger knows its session"},
		{"another session recorded it too", func(m *tidyMachine) {
			m.h.updateRecord(tidyPeer, func(r *tidyRecord) { r.Boot, r.Procs = "boot-0", []tidyProc{{PID: 800, Born: 5}} }) //nolint:errcheck
		}, tidyFlags{}, "another session recorded it too"},
		{"CONTROL: a harness runs beside it", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: 70, PPID: 9, UID: m.h.uid, Born: 8, Comm: "claude"})
		}, tidyFlags{}, ""},
		{"a coordinator, and it runs elsewhere", func(m *tidyMachine) { m.open.Cwd[800] = "/" }, tidyFlags{own: true}, "no leftover process"},
		{"a coordinator, and it runs in a checkout others are in", func(m *tidyMachine) {
			m.open.Cwd[800] = m.repo
			m.at(m.now, func(st *store.Store) { st.HelloFrom(tidyPeer, "", m.repo, store.ProcRef{}, "") }) //nolint:errcheck
		}, tidyFlags{own: true}, "no leftover process"},
		{"CONTROL: a coordinator, and it runs in a worktree only it had", func(m *tidyMachine) { m.open.Cwd[800] = m.repo }, tidyFlags{own: true}, ""},
		{"its parent is alive", func(m *tidyMachine) { m.table[0].PPID = 77 }, tidyFlags{}, "no leftover process"},
		{"the pid is another process now", func(m *tidyMachine) { m.table[0].Born = 7 }, tidyFlags{}, "no leftover process"},
		{"another boot", func(m *tidyMachine) { m.boot = "boot-2" }, tidyFlags{}, "no leftover process"},
		{"its session came back", func(m *tidyMachine) {
			m.at(m.now, func(st *store.Store) { st.HelloFrom(tidySess, "", m.repo, store.ProcRef{}, "") }) //nolint:errcheck
		}, tidyFlags{}, "has not ended"},
		{"its session came back where no ledger is", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Started = m.now.Unix() }) }, tidyFlags{}, "started again"},
		{"/clear: its Claude process goes on", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: tidyHarnessPID, PPID: 1, UID: m.h.uid, Born: tidyHarnessBorn, Comm: "claude"})
		}, tidyFlags{}, "still running"},
		{"it is a harness now", func(m *tidyMachine) { m.texts[800] = tidyProcText{Names: []string{"/x/claude", "claude"}} }, tidyFlags{}, "harness"},
		{"a harness is beneath it", func(m *tidyMachine) { m.table[1].Comm = "codex" }, tidyFlags{}, "harness"},
		{"another session's process is beneath it", func(m *tidyMachine) {
			m.texts[801] = tidyProcText{EnvKnown: true, Env: []string{tidyEnvSession + tidyPeer}}
		}, tidyFlags{}, "another session"},
		{"a session is registered to it", func(m *tidyMachine) {
			m.at(m.now, func(st *store.Store) {
				st.HelloFrom(tidyPeer, "", m.repo, store.ProcRef{PID: 801, Born: 6}, "") //nolint:errcheck
			})
		}, tidyFlags{}, "registered to it"},
		{"launchd started it", func(m *tidyMachine) { m.table[0].Launchd = true }, tidyFlags{}, "not an orphan"},
		{"whether launchd started it cannot be read", func(m *tidyMachine) { m.table[0].Unsure = true }, tidyFlags{}, "could not be told"},
		{"Claude Code lists its session as running, where no ledger is", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: 61, PPID: 9, UID: m.h.uid, Born: 8, Comm: "claude"})
			m.write(filepath.Join(m.h.home, ".claude", "sessions", "61.json"), `{"pid":61,"sessionId":"`+tidySess+`"}`)
		}, tidyFlags{}, "lists its session as running (61)"},
		{"it is a Codex worker's, started from the session", func(m *tidyMachine) {
			m.texts[800] = tidyProcText{Names: []string{"node"}, EnvKnown: true, Env: []string{tidyEnvSession + tidySess, EnvCodexThread + "=t"}}
		}, tidyFlags{}, "a process of a Codex session is in it (800)"},
		{"a harness the session started goes on", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: 71, PPID: 9, UID: m.h.uid, Born: 8, Comm: "codex"})
			m.texts[71] = tidyProcText{Names: []string{"/x/codex", "codex"}, EnvKnown: true, Env: []string{tidyEnvSession + tidySess}}
		}, tidyFlags{}, "a harness its session started is still running (71)"},
		{"CONTROL: another session's harness goes on", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: 71, PPID: 9, UID: m.h.uid, Born: 8, Comm: "codex"})
			m.texts[71] = tidyProcText{Names: []string{"/x/codex", "codex"}, EnvKnown: true, Env: []string{tidyEnvSession + tidyPeer}}
		}, tidyFlags{}, ""},
		{"its Claude process was never recorded", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Harness = nil }) }, tidyFlags{}, "never recorded"},
		{"a ledger its session was in is not there", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Ledgers = append(r.Ledgers, filepath.Join(m.h.home, "gone", "buddy.db")) })
		}, tidyFlags{}, "a ledger its session was in is gone"},
		{"lsof could not be asked", func(m *tidyMachine) { m.openErr = errTidyTest }, tidyFlags{}, "a check cannot be made"},
		{"CONTROL: a server in its own scratch, nobody connected", listen, tidyFlags{}, ""},
		{"a server in a folder two sessions were given", func(m *tidyMachine) {
			listen(m)
			m.h.updateRecord(tidyPeer, func(r *tidyRecord) { r.Scratch = m.pad }) //nolint:errcheck
		}, tidyFlags{}, "--pid"},
		{"its ledger knows of a later start", func(m *tidyMachine) { m.lateStart(tidyStartSlack + 1) }, tidyFlags{}, "started once more than was recorded"},
		{"buddy runs beneath it", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: 802, PPID: 801, UID: m.h.uid, Born: 7, Comm: "buddy"})
		}, tidyFlags{}, "a harness or a tool that hosts sessions is in it (802)"},
		{"a server elsewhere", func(m *tidyMachine) { listen(m); m.open.Cwd[800] = m.repo }, tidyFlags{}, "--pid"},
		{"CONTROL: that server, named", func(m *tidyMachine) { listen(m); m.open.Cwd[800] = m.repo }, tidyFlags{pid: 800}, ""},
		{"a server somebody is connected to", func(m *tidyMachine) {
			listen(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 66, Name: "127.0.0.1:60001->127.0.0.1:5432", Internet: true, State: "ESTABLISHED"})
		}, tidyFlags{}, "connected"},
		{"CONTROL: only its own child is connected", func(m *tidyMachine) {
			listen(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 801, Name: "127.0.0.1:60001->127.0.0.1:5432", Internet: true, State: "ESTABLISHED"},
				tidySock{PID: 800, Name: "127.0.0.1:5432->127.0.0.1:60001", Internet: true, State: "ESTABLISHED"})
		}, tidyFlags{}, ""},
		{"a server whose client is not among this user's processes", func(m *tidyMachine) {
			listen(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Name: "127.0.0.1:5432->127.0.0.1:60001", Internet: true, State: "ESTABLISHED"})
		}, tidyFlags{}, "connected"},
		{"a server whose client on another machine dialled from the server's own number", func(m *tidyMachine) {
			listen(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Name: "10.0.0.1:5432->10.0.0.2:5432", Internet: true, State: "ESTABLISHED"})
		}, tidyFlags{}, "connected"},
		{"a server with a connection that cannot be read", func(m *tidyMachine) {
			listen(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Name: "a->b", Internet: true})
		}, tidyFlags{}, "connected"},
		{"CONTROL: and one of somebody else's", func(m *tidyMachine) {
			listen(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 66, Name: "a->b", Internet: true})
		}, tidyFlags{}, ""},
		{"one of its sockets has no name", func(m *tidyMachine) {
			listen(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Internet: true, State: "ESTABLISHED"})
		}, tidyFlags{}, "somebody is connected to"},
		{"its session is running with a pid of its own", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: 4242, PPID: 9, UID: m.h.uid, Born: 8, Comm: "claude"})
			m.sql(`UPDATE sessions SET pid = 4242`)
		}, tidyFlags{}, "is still running (4242)"},
		{"CONTROL: another Claude process has the number now", func(m *tidyMachine) {
			m.table = append(m.table, tidyProcRow{PID: 4242, PPID: 9, UID: m.h.uid, Born: m.now.UnixMicro(), Comm: "claude"})
			m.sql(`UPDATE sessions SET pid = 4242`)
		}, tidyFlags{}, ""},
		{"CONTROL: it ran already when tidy was switched on", func(m *tidyMachine) { m.record(func(r *tidyRecord) { r.Started = 0 }) }, tidyFlags{}, ""},
		{"it ran already then, and started once more while tidy was off", func(m *tidyMachine) {
			m.record(func(r *tidyRecord) { r.Started = 0 })
			r, err := m.h.readRecord(tidySess)
			if err != nil {
				m.t.Fatal(err)
			}
			m.sql(`UPDATE sessions SET started = ?, ended = ?, pid = 0`, r.EndWall+61, r.EndWall+62)
			at := time.Unix(r.EndWall+62, 0)
			os.Chtimes(m.transcript(tidySess), at, at) //nolint:errcheck
		}, tidyFlags{}, "started once more than was recorded"},
		{"its session took a turn after it ended", func(m *tidyMachine) {
			os.Chtimes(m.transcript(tidySess), m.now, m.now) //nolint:errcheck
		}, tidyFlags{}, "transcript was written after it ended"},
		{"a unix socket joined to a stranger", func(m *tidyMachine) {
			unix(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Dev: "0xb", Name: "->0xc"}, tidySock{PID: 66, Dev: "0xc", Name: "->0xb"})
		}, tidyFlags{}, "connected"},
		{"one joined to an end nobody here holds", func(m *tidyMachine) {
			unix(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Dev: "0xb", Name: "->0xc"})
		}, tidyFlags{}, "connected"},
		{"one a stranger's end names", func(m *tidyMachine) {
			unix(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 66, Dev: "0xc", Name: "->0xa"})
		}, tidyFlags{}, "connected"},
		{"CONTROL: one joined to its own child", func(m *tidyMachine) {
			unix(m)
			m.open.Socks = append(m.open.Socks, tidySock{PID: 800, Dev: "0xb", Name: "->0xc"}, tidySock{PID: 801, Dev: "0xc", Name: "->0xb"})
		}, tidyFlags{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newTidyMachine(t)
			m.left()
			c.change(m)
			c.flags.processes = true
			if err := m.h.processesVerb(m.config(nil), c.flags); err != nil {
				t.Fatal(err)
			}
			if len(m.signals) != 0 {
				t.Fatalf("a listing signalled %v", m.signals)
			}
			c.flags.yes = true
			if err := m.h.processesVerb(m.config(nil), c.flags); err != nil {
				t.Fatal(err)
			}
			if got := slices.Equal(m.signals, []int{800}); got != (c.want == "") || (!got && len(m.signals) != 0) {
				t.Fatalf("signalled %v\n%s", m.signals, m.out)
			}
			if !strings.Contains(m.out.String(), c.want) {
				t.Fatalf("want %q in\n%s", c.want, m.out)
			}
		})
	}
}

type tidyTestErr string

func (e tidyTestErr) Error() string { return string(e) }

const errTidyTest = tidyTestErr("lsof did not list this process")

// Between the list and the signal the process is read again.
func TestTidyLooksAgainBeforeTheSignal(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.left()
	w := m.h.look(m.config(nil))
	l := w.leftovers(0)
	if len(l) != 1 || l[0].Keep != "" {
		t.Fatalf("control: %+v", l)
	}
	m.texts[800] = tidyProcText{Names: []string{"/x/claude", "claude"}} // it exec'd a harness
	if err := m.h.quit(w, l); err != nil || len(m.signals) != 0 {
		t.Fatalf("signalled %v, %v", m.signals, err)
	}
	delete(m.texts, 800) // what it is now cannot be read
	if err := m.h.quit(w, l); err != nil || len(m.signals) != 0 {
		t.Fatalf("signalled %v, %v", m.signals, err)
	}
	m.texts[800] = tidyProcText{Names: []string{"/usr/bin/node"}}
	m.table[0].Born = 99 // the number is another's
	if err := m.h.quit(w, l); err != nil || len(m.signals) != 0 {
		t.Fatalf("signalled %v, %v", m.signals, err)
	}
	m.table[0].Born = 5
	for _, p := range []*bool{&m.table[0].Launchd, &m.table[0].Unsure} {
		*p = true // it is launchd's own, or nobody can say that it is not
		if err := m.h.quit(w, l); err != nil || len(m.signals) != 0 {
			t.Fatalf("signalled %v, %v", m.signals, err)
		}
		*p = false
	}
	m.record(func(r *tidyRecord) { r.Started++ }) // its session came back
	if err := m.h.quit(w, l); err != nil || len(m.signals) != 0 || !strings.Contains(m.out.String(), "its session came back") {
		t.Fatalf("signalled %v, %v\n%s", m.signals, err, m.out)
	}
	m.record(func(r *tidyRecord) { r.Started-- })
	// Taken up again where no hook runs: only Claude Code's own list says so.
	list := filepath.Join(m.h.home, ".claude", "sessions", "61.json")
	m.table = append(m.table, tidyProcRow{PID: 61, PPID: 9, UID: m.h.uid, Born: 9, Comm: "claude"})
	m.write(list, `{"pid":61,"sessionId":"`+tidySess+`"}`)
	if err := m.h.quit(w, l); err != nil || len(m.signals) != 0 || !strings.Contains(m.out.String(), "its session is running again") {
		t.Fatalf("signalled %v, %v\n%s", m.signals, err, m.out)
	}
	os.Remove(list)  //nolint:errcheck
	m.noProcs = true // what it is now cannot be asked at all
	if err := m.h.quit(w, l); err == nil || len(m.signals) != 0 {
		t.Fatalf("signalled %v, %v", m.signals, err)
	}
	m.noProcs = false
	log := filepath.Join(m.h.dir, "log")
	os.Remove(log) //nolint:errcheck
	m.mkdir(log)   // and it cannot be written down
	if err := m.h.quit(w, l); err == nil || len(m.signals) != 0 {
		t.Fatalf("signalled %v, %v", m.signals, err)
	}
	os.Remove(log) //nolint:errcheck
	if err := m.h.quit(w, l); err != nil || !slices.Equal(m.signals, []int{800}) {
		t.Fatalf("control: signalled %v, %v", m.signals, err)
	}
	m.h.signal = func(int) error { return errTidyTest }
	m.out.Reset()
	if err := m.h.quit(w, l); err == nil || !strings.Contains(m.out.String(), "asked 0 process(es)") {
		t.Fatalf("a signal that failed was reported as sent: %v\n%s", err, m.out)
	}
}

func TestTidyRecordsWhatCameFromTheSession(t *testing.T) {
	boundedParallel(t)
	m := newTidyMachine(t)
	m.repo = m.h.home
	anchor := harnessProc{Ref: store.ProcRef{PID: 50, Born: 1}}
	m.h.start(tidySess, "", "", m.h.home, anchor)
	born := m.now.Add(time.Minute).UnixMicro()
	row := func(pid, ppid int, comm string) tidyProcRow {
		return tidyProcRow{PID: pid, PPID: ppid, UID: m.h.uid, Born: born, Comm: comm}
	}
	mine := tidyProcText{EnvKnown: true, Env: []string{"A=b", tidyEnvSession + tidySess}}
	m.table = []tidyProcRow{
		{PID: 50, PPID: 40, UID: m.h.uid, Born: 1, Comm: "claude"},
		row(60, 50, "zsh"), row(61, 60, "node"), // its tree
		row(70, 50, "claude"), row(71, 70, "node"), // a lane it launched, and the lane's own
		row(80, 1, "postgres"), row(81, 1, "sleep"), row(82, 1, "node"), // orphans: its, unknown, a peer's
		row(62, 60, "buddy"), row(63, 62, "sh"), // buddy is not asked to quit, and is on the record
		row(90, 50, "zsh"), {PID: m.h.self, PPID: 90, UID: m.h.uid, Born: born, Comm: "buddy"}, // this hook
	}
	m.texts[80], m.texts[71], m.texts[m.h.self] = mine, mine, mine
	m.texts[82] = tidyProcText{EnvKnown: true, Env: []string{tidyEnvSession + tidyPeer}}
	m.h.scan(tidySess, anchor, false)
	r, err := m.h.readRecord(tidySess)
	if err != nil {
		t.Fatal(err)
	}
	var got []int
	for _, p := range r.Procs {
		got = append(got, p.PID)
	}
	slices.Sort(got)
	if !slices.Equal(got, []int{60, 61, 62, 63, 80}) || r.Scans != 1 {
		t.Fatalf("recorded %v, scans %d", got, r.Scans)
	}
	// Its shell gone and the server orphaned to launchd: still on the record.
	m.table = []tidyProcRow{row(61, 1, "node"), row(80, 1, "postgres")}
	m.h.scan(tidySess, anchor, true)
	if r, _ = m.h.readRecord(tidySess); len(r.Procs) != 2 || r.EndWall == 0 {
		t.Fatalf("after the end: %+v", r)
	}
	// A table that would not come is not a scan.
	m.noProcs = true
	m.h.scan(tidySess, anchor, true)
	if r, _ = m.h.readRecord(tidySess); r.Scans != 2 || len(r.Procs) != 2 {
		t.Fatalf("a scan that did not happen was counted: %+v", r)
	}
}

func TestTidyParsesWhatTheKernelSays(t *testing.T) {
	boundedParallel(t)
	raw := append([]byte{2, 0, 0, 0}, "/bin/x\x00\x00\x00x\x00-c\x00A=1\x00"+tidyEnvSession+"s\x00\x00ptr=junk\x00"...)
	p, ok := parseProcArgs(raw)
	if !ok || !slices.Equal(p.Args, []string{"x", "-c"}) || !slices.Equal(p.Env, []string{"A=1", tidyEnvSession + "s"}) || !p.EnvKnown {
		t.Fatalf("%+v %v", p, ok)
	}
	if p, ok := parseProcArgs(append([]byte{1, 0, 0, 0}, "/bin/sh\x00\x00sh\x00\x00\x00"...)); !ok || p.EnvKnown {
		t.Fatalf("a withheld environment read as known: %+v", p)
	}
	o := parseLsof("p7\nfcwd\nn/a/b\nf3\nn/a/c d\nf4\nd0xaa\nn/tmp/s\nf5\nPTCP\nn127.0.0.1:80\nTST=LISTEN\nTQR=0\nf6\nd0xbb\nn->0xcc\np8\nfcwd\nn/\n")
	if o.Cwd[7] != "/a/b" || o.Cwd[8] != "/" || len(o.Paths) != 4 || o.Paths[1].Path != "/a/c d" {
		t.Fatalf("%+v", o)
	}
	for in, want := range map[string]string{
		`/tmp/s/x.sock`: "/private/tmp/s/x.sock", `/tmpfile`: "/tmpfile", `/var/x`: "/private/var/x", `/private/tmp/y`: "/private/tmp/y",
		`/h/caf\xc3\xa9/r`: "/h/caf\u00e9/r", `/h/\xzz`: `/h/\xzz`, `->0xcc`: "->0xcc",
	} {
		if got := parseLsof("p7\nf3\nn" + in + "\nf4\nd0x1\nn" + in + "\n"); tidyLsofName(in) != want || (strings.HasPrefix(in, "/") && got.Paths[0].Path != want) {
			t.Fatalf("%s: %q, %+v", in, tidyLsofName(in), got)
		}
	}
	if len(o.Socks) != 3 || !o.Socks[0].Listens || !o.Socks[1].Listens || !o.Socks[1].Internet || o.Socks[2].Listens {
		t.Fatalf("%+v", o.Socks)
	}
	// The real readers, on this very process: read only.
	real, err := readOpenFiles(os.Getuid(), os.Getpid())
	if err != nil || real.Cwd[os.Getpid()] == "" {
		t.Fatalf("lsof: %v", err)
	}
	// One that a signal ended has said what it had come to, and no more.
	for _, c := range []struct {
		end string
		ok  bool
	}{{"exit 1", true}, {"kill -9 $$", false}} {
		p := filepath.Join(t.TempDir(), "lsof")
		if err := os.WriteFile(p, []byte("#!/bin/sh\nprintf 'p7\\nfcwd\\nn/a\\n'\n"+c.end+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if o, err := runLsof(p, os.Getuid(), 7); (err == nil) != c.ok {
			t.Fatalf("%s: %+v %v", c.end, o, err)
		}
		if _, err := runLsof(p, os.Getuid(), 8); err == nil {
			t.Fatal("an answer without this process in it was believed")
		}
	}
	if boot, mono, ok := readTidyClock(); !ok || boot == "" || mono <= 0 {
		t.Fatal("no clock")
	}
	table, ok := readTidyProcs()
	found, started := false, false
	for _, q := range table {
		found = found || (q.PID == os.Getpid() && q.UID == os.Getuid() && !q.Launchd)
		started = started || q.Launchd
	}
	if !ok || !found || !started {
		t.Fatal("this process is not in the table")
	}
}

// Whatever a name holds, a leftover is one line of the list (invariant 9).
func TestTidyListsALeftoverOnOneLine(t *testing.T) {
	m := newTidyMachine(t)
	l := tidyLeft{tidyProc: tidyProc{PID: 800, Born: 5, Name: "a\n  pid 1 launchd"}, Session: tidySess, Label: "b\nc", Keep: "its name is x\ny"}
	if got := m.h.look(m.config(nil)).leftLine(l); strings.ContainsAny(got, "\n\r") || !strings.Contains(got, "launchd") {
		t.Fatalf("%q", got)
	}
}
