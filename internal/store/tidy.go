package store

// What `buddy tidy` reads of a ledger, from a PRIVATE COPY (D-300).
//
// Tidy decides whether a finished session's files may be deleted, over every
// ledger on the machine that a session ever registered in, not only the one it
// was typed in. So it must not go through Open: Open migrates an older ledger
// (D-037, D-136), a typed verb's Heard moves a row's last_seen (D-086), and a
// report that writes to nine other projects' ledgers is not a dry run (the
// Codex design pass, 10). mode=ro is not enough either: SQLite makes -wal and
// -shm beside the source (diagnostic.go).
//
// THE WAL IS READ TOO, which diagnostic.go refuses to do. A session that ended
// a second ago, or came back a second ago, may be in the -wal alone, and a
// reader that called that "uncertain" would answer nothing on a machine with
// live sessions. Both files are read twice and compared; anything that moved
// is read again, three times at most, and then the ledger is reported unread.
// The caller treats unread as "keep everything" (invariant 3's shape: a ledger
// that exists and cannot be read is never "no sessions").

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// TidySession is one row of sessions. Ended is 0 while the row is live.
type TidySession struct {
	ID, Label, Worktree string
	PID                 int
	Started, Ended      int64
}

// TidyText is one piece of text in a ledger that may NAME a folder or a
// session somebody still needs: an open claim (a run is one, and so is an item
// parked in it) with its holder and its maker, a standing wait's note, or mail
// nobody has read or sent in the last day. Kind says which, for the reason a
// folder was kept.
type TidyText struct{ Kind, Text string }

// TidyClaim is one open claim: who holds it and what it calls itself.
type TidyClaim struct {
	Slug, SessionID, Desc string
}

// TidyLedger is what one ledger said when it was copied.
type TidyLedger struct {
	Path     string
	Sessions []TidySession
	Procs    map[string][]ProcRef
	Claims   []TidyClaim
	Texts    []TidyText
}

// ErrNoTidyLedger: there is no ledger at the path. A ledger that exists and
// could not be read is any other error.
var ErrNoTidyLedger = errors.New("no ledger there")

const tidyReads = 3

// ReadTidyLedger copies the ledger at path into a private directory under tmp
// ("" is the system's) and reads the copy. mailSince bounds the mail that is
// kept although it was delivered.
func ReadTidyLedger(path, tmp string, mailSince time.Time) (TidyLedger, error) {
	return readTidyLedger(path, tmp, mailSince, tidyRead)
}

// tidyLimit is how large a ledger is read. Past it the ledger is unread, by
// name, and everything is kept.
const tidyLimit = 512 << 20

// tidyRead is a whole file, never through a link nor from a pipe: a ledger is
// a plain file of a sane size, or it is not read.
func tidyRead(path string) ([]byte, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > tidyLimit {
		return nil, nil, errors.New("not a plain file of a size tidy reads")
	}
	b, err := io.ReadAll(io.LimitReader(f, tidyLimit+1))
	if len(b) > tidyLimit {
		return nil, nil, errors.New("not a plain file of a size tidy reads")
	}
	return b, fi, err
}

func readTidyLedger(path, tmp string, mailSince time.Time, read func(string) ([]byte, os.FileInfo, error)) (TidyLedger, error) {
	out := TidyLedger{Path: path, Procs: map[string][]ProcRef{}}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return out, ErrNoTidyLedger
	}
	db, wal, err := tidyImage(path, read)
	if err != nil {
		return out, err
	}
	dir, err := os.MkdirTemp(tmp, "buddy-tidy-")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(dir)
	cp := filepath.Join(dir, "copy.db")
	if err := os.WriteFile(cp, db, 0o600); err != nil {
		return out, err
	}
	if len(wal) > 0 {
		if err := os.WriteFile(cp+"-wal", wal, 0o600); err != nil {
			return out, err
		}
	}
	uri := url.URL{Scheme: "file", Path: cp}
	h, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return out, err
	}
	defer h.Close()
	h.SetMaxOpenConns(1)
	if err := out.fill(h, mailSince.Unix()); err != nil {
		return out, fmt.Errorf("read the copy: %w", err)
	}
	return out, nil
}

// tidyImage reads the database and its -wal until two readings agree.
func tidyImage(path string, read func(string) ([]byte, os.FileInfo, error)) (db, wal []byte, err error) {
	readWal := func() ([]byte, error) {
		b, _, err := read(path + "-wal")
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return b, err
	}
	for i := 0; i < tidyReads; i++ {
		a, _, err := read(path)
		if err != nil {
			return nil, nil, err
		}
		w, err := readWal()
		if err != nil {
			return nil, nil, err
		}
		// The database AGAIN after the -wal: a checkpoint between the two reads
		// moves frames from the one to the other, and a copy that took the old
		// database with the new -wal has lost them.
		b, _, err := read(path)
		if err != nil {
			return nil, nil, err
		}
		w2, err := readWal()
		if err != nil {
			return nil, nil, err
		}
		if bytes.Equal(a, b) && bytes.Equal(w, w2) {
			if len(a) < 100 || string(a[:16]) != "SQLite format 3\x00" {
				return nil, nil, errors.New("not a ledger")
			}
			return a, w, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil, nil, errors.New("it kept changing while it was read")
}

func (l *TidyLedger) fill(h *sql.DB, mailSince int64) error {
	// A ledger of an older schema is read for what it has (it is never
	// migrated here). sessions, claims and inbox are in every schema this
	// project shipped; a file without them is not a ledger, and an error.
	rows, err := h.Query(`SELECT session_id, label, worktree, pid, started, COALESCE(ended,0) FROM sessions`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var s TidySession
		if err := rows.Scan(&s.ID, &s.Label, &s.Worktree, &s.PID, &s.Started, &s.Ended); err != nil {
			rows.Close()
			return err
		}
		l.Sessions = append(l.Sessions, s)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	if ok, err := tidyHasTable(h, "session_procs"); err != nil {
		return err
	} else if ok {
		rows, err := h.Query(`SELECT session_id, pid, born FROM session_procs`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var p ProcRef
			if err := rows.Scan(&id, &p.PID, &p.Born); err != nil {
				rows.Close()
				return err
			}
			l.Procs[id] = append(l.Procs[id], p)
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	// Who holds a claim, and who made an item now parked in a run, are named by
	// it as surely as its text names them: a red reopens a parked item, and the
	// fixer starts from its maker's files.
	maker := `''`
	if ok, err := tidyHasColumn(h, "claims", "producer_session"); err != nil {
		return err
	} else if ok {
		maker = "producer_session"
	}
	rows, err = h.Query(`SELECT slug, session_id, descr, ` + maker + ` FROM claims WHERE state='open'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c TidyClaim
		var made string
		if err := rows.Scan(&c.Slug, &c.SessionID, &c.Desc, &made); err != nil {
			rows.Close()
			return err
		}
		l.Claims = append(l.Claims, c)
		l.Texts = append(l.Texts, TidyText{"the open claim " + c.Slug, c.Desc + "\n" + c.SessionID + "\n" + made + "\n" + c.Slug})
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	if ok, err := tidyHasTable(h, "session_waits"); err != nil {
		return err
	} else if ok {
		if err := l.texts(h, "a standing wait", `SELECT note FROM session_waits WHERE cleared IS NULL`); err != nil {
			return err
		}
	}
	// Undelivered mail at any age, and all mail of the last day: a handoff
	// names its predecessor's files in a message the successor has read and is
	// still working from.
	return l.texts(h, "recent or unread mail", `SELECT body FROM inbox WHERE created >= ? OR msg_id NOT IN
		(SELECT msg_id FROM inbox_delivery)`, mailSince)
}

func (l *TidyLedger) texts(h *sql.DB, kind, q string, args ...any) error {
	rows, err := h.Query(q, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return err
		}
		if t != "" {
			l.Texts = append(l.Texts, TidyText{kind, t})
		}
	}
	return closeRows(rows)
}

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	return err
}

func tidyHasTable(h *sql.DB, name string) (bool, error) {
	var n int
	err := h.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
	return n > 0, err
}

func tidyHasColumn(h *sql.DB, table, column string) (bool, error) {
	var n int
	err := h.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?`, table, column).Scan(&n)
	return n > 0, err
}
