package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

// tidyListing is everything about a directory a reader could have changed.
func tidyListing(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		fi, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, e.Name()+" "+fi.ModTime().String())
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// openTidyTest is openTest with its path: a Store does not say where it is.
func openTidyTest(t *testing.T) (*Store, *pinnedClock, string) {
	t.Helper()
	clk := &pinnedClock{t: time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "fleet.db")
	st, err := Open(path, clk.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk, path
}

func TestReadTidyLedger(t *testing.T) {
	st, clk, path := openTidyTest(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	hello(t, st, "sess-b", "bravo", "/wt/b")
	if err := st.Claim(a.SessionID, a.Incarnation, "item", "read /tmp/x", []string{"f"}); err != nil {
		t.Fatal(err)
	}
	send := func(body string) {
		if _, err := st.Send(mustResolve(t, st, "sess-a"), "op", body, SendOpts{SenderKnown: true}); err != nil {
			t.Fatal(err)
		}
	}
	send("old and read")
	msgs, err := st.Undelivered("sess-a", "alpha")
	if err != nil || len(msgs) != 1 {
		t.Fatalf("%v %v", msgs, err)
	}
	if err := st.MarkDelivered("sess-a", []int64{msgs[0].ID}); err != nil {
		t.Fatal(err)
	}
	clk.advance(48 * time.Hour)
	since := clk.t.Add(-24 * time.Hour)
	send("new and read")
	msgs, _ = st.Undelivered("sess-a", "alpha")
	if err := st.MarkDelivered("sess-a", []int64{msgs[0].ID}); err != nil {
		t.Fatal(err)
	}
	send("unread")
	if _, err := st.ByeFrom("sess-b", ProcRef{}, func(ProcRef) bool { return false }, true); err != nil {
		t.Fatal(err)
	}

	// The rows are in the -wal alone: the store is open and nothing has
	// checkpointed. A reader of the database file by itself sees none of them.
	if fi, err := os.Stat(path + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatalf("this fixture has no -wal, so it proves nothing: %v", err)
	}
	dir, tmp := filepath.Dir(path), t.TempDir()
	before := tidyListing(t, dir)
	l, err := ReadTidyLedger(path, tmp, since)
	if err != nil {
		t.Fatal(err)
	}
	if after := tidyListing(t, dir); after != before {
		t.Fatalf("reading changed the ledger's directory:\n%s\nwas\n%s", after, before)
	}
	if left := tidyListing(t, tmp); left != "" {
		t.Fatalf("it left a copy behind: %s", left)
	}
	got := map[string]TidySession{}
	for _, s := range l.Sessions {
		got[s.ID] = s
	}
	if len(got) != 2 || got["sess-a"].Ended != 0 || got["sess-b"].Ended != clk.t.Unix() || got["sess-a"].Worktree != "/wt/a" || got["sess-a"].Label != "alpha" {
		t.Fatalf("sessions: %+v", l.Sessions)
	}
	if len(l.Texts) == 0 || !strings.HasSuffix(l.Texts[0].Text, "\nitem") {
		t.Fatalf("a claim's own name is not searched: %+v", l.Texts)
	}
	if len(l.Claims) != 1 || l.Claims[0] != (TidyClaim{"item", "sess-a", "read /tmp/x"}) {
		t.Fatalf("claims: %+v", l.Claims)
	}
	var texts []string
	for _, x := range l.Texts {
		texts = append(texts, x.Kind+": "+x.Text)
	}
	all := strings.Join(texts, "|")
	for _, want := range []string{"the open claim item: read /tmp/x\nsess-a", "mail: new and read", "mail: unread"} {
		if !strings.Contains(all, want) {
			t.Fatalf("no %q in %q", want, all)
		}
	}
	if strings.Contains(all, "old and read") {
		t.Fatalf("read mail of two days ago counts: %q", all)
	}
}

// An item parked in a run is named by who made it: a red reopens it, and the
// fixer starts from its maker's files.
func TestReadTidyLedgerNamesTheMakerOfAParkedItem(t *testing.T) {
	st, _, path := openTidyTest(t)
	a := hello(t, st, "sess-a", "alpha", "/wt/a")
	if err := st.Claim(a.SessionID, a.Incarnation, "item", "x", []string{"f"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE claims SET producer_session='sess-maker'`); err != nil {
		t.Fatal(err)
	}
	l, err := ReadTidyLedger(path, t.TempDir(), time.Time{})
	if err != nil || len(l.Texts) != 1 || !strings.Contains(l.Texts[0].Text, "sess-maker") {
		t.Fatalf("%+v %v", l.Texts, err)
	}
}

// A ledger of another age is read for what it has, and never migrated.
func TestReadTidyLedgerOfAnOlderSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE sessions (session_id TEXT PRIMARY KEY, label TEXT, worktree TEXT, pid INTEGER, started INTEGER, ended INTEGER)`,
		`CREATE TABLE claims (slug TEXT, session_id TEXT, descr TEXT, state TEXT)`,
		`CREATE TABLE inbox (msg_id INTEGER PRIMARY KEY, body TEXT, created INTEGER)`,
		`CREATE TABLE inbox_delivery (msg_id INTEGER, session_id TEXT)`,
		`INSERT INTO sessions VALUES ('s','l','/w',1,10,20)`,
		`INSERT INTO claims VALUES ('c','s','d','open')`,
		`PRAGMA user_version = 3`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	l, err := ReadTidyLedger(path, t.TempDir(), time.Time{})
	if err != nil || len(l.Sessions) != 1 || l.Sessions[0].Ended != 20 || len(l.Claims) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 3 {
		t.Fatalf("migrated to %d: %v", v, err)
	}
}

// "There is none" and "it cannot be read" are two answers (invariant 3): the
// second keeps everything.
func TestReadTidyLedgerTellsAbsentFromUnread(t *testing.T) {
	st, _, path := openTidyTest(t)
	hello(t, st, "sess-a", "alpha", "/wt/a")
	dir := t.TempDir()
	at := func(n string) string { return filepath.Join(dir, n) }
	if _, err := ReadTidyLedger(at("none.db"), dir, time.Time{}); !errors.Is(err, ErrNoTidyLedger) {
		t.Fatalf("absent: %v", err)
	}
	os.WriteFile(at("junk.db"), []byte(strings.Repeat("junk ", 100)), 0o600) //nolint:errcheck
	os.WriteFile(at("empty.db"), nil, 0o600)                                 //nolint:errcheck
	os.Symlink(path, at("link.db"))                                          //nolint:errcheck
	os.Mkdir(at("dir.db"), 0o700)                                            //nolint:errcheck
	if err := syscall.Mkfifo(at("fifo.db"), 0o600); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open("sqlite", at("other.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(`CREATE TABLE t (x)`); err != nil {
		t.Fatal(err)
	}
	other.Close()
	for _, n := range []string{"junk.db", "empty.db", "link.db", "dir.db", "fifo.db", "other.db"} {
		if l, err := ReadTidyLedger(at(n), dir, time.Time{}); err == nil || errors.Is(err, ErrNoTidyLedger) {
			t.Fatalf("%s read as %+v, %v", n, l, err)
		}
	}
	// A ledger that never stands still is unread, not read in part. Each of its
	// two files is asked for twice a try, so a change in either shows.
	for _, moving := range []string{"", "-wal"} {
		n := 0
		_, err := readTidyLedger(path, dir, time.Time{}, func(p string) ([]byte, os.FileInfo, error) {
			b, fi, err := tidyRead(p)
			if p == path+moving {
				n++
				b = append(append([]byte{}, b...), byte(n))
			}
			return b, fi, err
		})
		if err == nil || n != 2*tidyReads {
			t.Fatalf("%q moving: %v after %d reads", moving, err, n)
		}
	}
	if _, err := readTidyLedger(path, dir, time.Time{}, tidyRead); err != nil {
		t.Fatalf("control: %v", err)
	}
}

// A read that fails at any of its four moments, and a table that is not as it
// should be, leave the ledger UNREAD: half of it is not an answer.
func TestReadTidyLedgerIsWholeOrNotAtAll(t *testing.T) {
	st, _, path := openTidyTest(t)
	hello(t, st, "sess-a", "alpha", "/wt/a")
	dir := t.TempDir()
	for at := 1; at <= 5; at++ {
		n := 0
		_, err := readTidyLedger(path, dir, time.Time{}, func(p string) ([]byte, os.FileInfo, error) {
			if n++; n == at {
				return nil, nil, syscall.EIO
			}
			return tidyRead(p)
		})
		if want := at <= 4; (err != nil) != want || (want && !errors.Is(err, syscall.EIO)) {
			t.Errorf("read %d failing: %v (5 is the control: there is no fifth)", at, err)
		}
	}
	for _, q := range []string{
		"", // the control
		`ALTER TABLE sessions RENAME COLUMN ended TO x`,
		`ALTER TABLE session_procs RENAME COLUMN born TO x`,
		`ALTER TABLE claims RENAME COLUMN descr TO x`,
		`ALTER TABLE session_waits RENAME COLUMN note TO x`,
		`ALTER TABLE inbox RENAME COLUMN body TO x`,
	} {
		p := filepath.Join(t.TempDir(), "l.db")
		one, err := Open(p, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := one.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		one.Close()
		if l, err := ReadTidyLedger(p, dir, time.Time{}); (err != nil) != (q != "") {
			t.Errorf("%q: read as %+v, %v", q, l, err)
		}
	}
}
