package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// calls.go — the coordination record (#216): what a coordinator or a lane did
// at a moment a later outcome can be joined to, kept per project because a
// ledger IS one project (D-001).
//
// THE FAILURE. A coordinator makes the same calls in every fleet (extend a
// lane or let it hand on, hold a run for riders or land it, open a lane or
// fold the work into one) and each has a cost that shows up later: a
// successor's cold start, a red tier, a rider that missed. Nothing joined the
// call to its consequence, so the next coordinator in the same project made
// the same call blind. The operator: "those last two calls i made were great,
// but this one call i made, was bad, and actually cost us."
//
// AN OBSERVATION, NEVER A LOCK (invariant 10). Rows are written by verbs that
// already run at the moment (release --to, --in-run, --outcome, a run claim's
// claim and release) AFTER the verb committed, in their own transaction, by a
// caller that swallows every error: a record that failed costs a row, never
// the verb (the Codex design pass, question 1). No verb and no gate reads a
// row to refuse or allow anything.
//
// APPEND-ONLY, and nothing here updates or deletes, sweep included. Released
// claims ARE swept after a day (SweepTTL), so a row carries what its join
// needs (the claim id, the run it was parked in, the recorder's sizes) rather
// than pointing at a claims row that may be gone.
//
// JOINED BY CLAIM ID, NEVER BY NAME. A slug is reused (a re-claim after a red
// is a new claim id, model-report's nth), and a folded name would merge `Fix`
// with `fix` (the design pass, finding 2). subject is for display only.
//
// -1 MEANS NOT OBSERVED, everywhere, so a reader can never do arithmetic on a
// number nobody saw (finding 10): 0 riders is a count, -1 is "not read".
//
// COUNTS AND IDS ONLY. prompt, peak and dips are the integers transcript.go
// already writes to session_context; note is `buddy decide --why`, the
// caller's own words, data (invariant 9) and fenced by every reader.

// callsSchema is appended to the schema script (migrateTx runs it after
// `schema`): a new table, so IF NOT EXISTS creates it on an older ledger and
// no ALTER arm is needed for it.
const callsSchema = `
CREATE TABLE IF NOT EXISTS coord_calls (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	kind              TEXT NOT NULL CHECK (kind IN (
	                    'hand-on','ready','unpark','outcome','run-state',
	                    'handoff','hold-run','land-now','open-lane','fold-into-lane',
	                    'model-pick','extra-review','early-stack')),
	auto              INTEGER NOT NULL,
	session_id        TEXT NOT NULL,
	incarnation       TEXT NOT NULL,
	coord             INTEGER NOT NULL,
	subject           TEXT NOT NULL,
	subject_claim     TEXT NOT NULL DEFAULT '',
	run_claim         TEXT NOT NULL DEFAULT '',
	other_session     TEXT NOT NULL DEFAULT '',
	other_incarnation TEXT NOT NULL DEFAULT '',
	other_coord       INTEGER NOT NULL DEFAULT -1,
	state             TEXT NOT NULL DEFAULT '' CHECK (state IN
	                    ('','forming','pinned','running','closed','pass','fail','aborted')),
	reds              INTEGER NOT NULL DEFAULT -1,
	prompt            INTEGER NOT NULL DEFAULT -1,
	peak              INTEGER NOT NULL DEFAULT -1,
	dips              INTEGER NOT NULL DEFAULT -1,
	size              INTEGER NOT NULL DEFAULT -1,
	left_est          INTEGER NOT NULL DEFAULT -1,
	riders_ready      INTEGER NOT NULL DEFAULT -1,
	riders_waiting    INTEGER NOT NULL DEFAULT -1,
	model             TEXT NOT NULL DEFAULT '',
	note              TEXT NOT NULL DEFAULT '',
	created           INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS coord_calls_claim ON coord_calls(subject_claim, id);
`

// addCallColumns is schema 22's ALTER arm on session_context: the
// incarnation's PEAK observed prompt and its DIPS, a count of samples more
// than 5% under the one before (a compaction or a rewind). -1 on every
// existing row: not observed, which is what they are.
//
// WHY THEY EXIST (the design pass, finding 3). The last observed prompt is not
// an upper bound on what a session did: a successor that grew to 500k,
// compacted, and finished at 50k reads as 50k. The peak bounds everything the
// session's context ever held only while nothing dropped it, so a size verdict
// is given only on a row with dips = 0.
func addCallColumns(tx *sql.Tx) error {
	if err := addColumnIfMissing(tx, "session_context", "peak_prompt", "INTEGER NOT NULL DEFAULT -1"); err != nil {
		return err
	}
	return addColumnIfMissing(tx, "session_context", "dips", "INTEGER NOT NULL DEFAULT -1")
}

// The kinds a verb writes, and the kinds `buddy decide` writes.
const (
	CallHandOn   = "hand-on"
	CallReady    = "ready"
	CallUnpark   = "unpark" // a rider withdrawn from its run: its earlier ready no longer stands
	CallOutcome  = "outcome"
	CallRunState = "run-state"
)

// DecideKinds are the calls no verb sees, in the order usage lists them.
var DecideKinds = []string{"handoff", "hold-run", "land-now", "open-lane", "fold-into-lane",
	"model-pick", "extra-review", "early-stack"}

// IsDecideKind reports whether kind is one `buddy decide` may record.
func IsDecideKind(kind string) bool {
	for _, k := range DecideKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// Caps on the two free-text columns, enforced on write; readers fence.
const (
	CallSubjectMax = 128
	CallNoteMax    = 512
)

// CallFacts is what the record knows about one session at a moment: its role
// and its last observed sizes. Every number -1 and Coord -1 when not read.
type CallFacts struct {
	Session, Incarnation string
	Coord                int // 1 held open orc-<project>, 0 did not, -1 not read
	Prompt, Peak, Dips   int64
	Model                string // "" unless 1-64 of [A-Za-z0-9._-]
}

// unobservedFacts is a session nothing was read about.
func unobservedFacts(sessionID, incarnation string) CallFacts {
	return CallFacts{Session: sessionID, Incarnation: incarnation, Coord: -1, Prompt: -1, Peak: -1, Dips: -1}
}

// CallFactsOf reads one incarnation's role (does it hold the open claim
// coordSlug) and its context observation. It never fails: what it cannot read
// stays -1, because the caller is a verb that must not.
func (s *Store) CallFactsOf(sessionID, incarnation, coordSlug string) CallFacts {
	f := unobservedFacts(sessionID, incarnation)
	if sessionID == "" || incarnation == "" {
		return f
	}
	if coordSlug != "" {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM claims WHERE slug=? AND state='open' AND session_id=? AND incarnation=?`,
			coordSlug, sessionID, incarnation).Scan(&n); err == nil {
			f.Coord = 0
			if n > 0 {
				f.Coord = 1
			}
		}
	}
	var model string
	var prompt, peak, dips int64
	err := s.db.QueryRow(`SELECT model, prompt, peak_prompt, dips FROM session_context WHERE session_id=? AND incarnation=?`,
		sessionID, incarnation).Scan(&model, &prompt, &peak, &dips)
	if err == nil {
		f.Prompt, f.Peak, f.Dips, f.Model = prompt, peak, dips, CallModel(model)
	}
	return f
}

// CallModel is a recorded model id kept only in the shape model-report
// accepts: 1-64 of [A-Za-z0-9._-], else "".
func CallModel(m string) string {
	if len(m) == 0 || len(m) > 64 {
		return ""
	}
	for _, r := range m {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return ""
		}
	}
	return m
}

// CallClaim is one claim as the record reads it, before or after a verb.
type CallClaim struct {
	ClaimID, Slug, Descr, State string
	Session, Incarnation        string
	InRun, Outcome, OutcomeNote string
	Item, Run                   bool // the two classes the record scores; a slot or orc-* claim is neither
}

// CallClaimsHeld is the caller's OPEN claims with these exact slugs (as
// release and claim name them), read before the verb's mutation.
func (s *Store) CallClaimsHeld(sessionID, incarnation string, slugs []string) ([]CallClaim, error) {
	var out []CallClaim
	for _, slug := range slugs {
		c, ok, err := s.callClaim(`slug=? AND state='open' AND session_id=? AND incarnation=?`, slug, sessionID, incarnation)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, c)
		}
	}
	return out, nil
}

// CallClaimByID is one claim, in any state, read after the verb committed.
func (s *Store) CallClaimByID(claimID string) (CallClaim, bool, error) {
	return s.callClaim(`claim_id=?`, claimID)
}

// CallOpenClaim is the open claim with this exact slug, whoever holds it
// (`buddy decide --for`).
func (s *Store) CallOpenClaim(slug string) (CallClaim, bool, error) {
	return s.callClaim(`slug=? AND state='open'`, slug)
}

func (s *Store) callClaim(where string, args ...any) (CallClaim, bool, error) {
	var c CallClaim
	err := s.db.QueryRow(`SELECT claim_id, slug, descr, state, session_id, incarnation, in_run, outcome, outcome_note
		FROM claims WHERE `+where, args...).Scan(&c.ClaimID, &c.Slug, &c.Descr, &c.State, &c.Session, &c.Incarnation,
		&c.InRun, &c.Outcome, &c.OutcomeNote)
	if errors.Is(err, sql.ErrNoRows) {
		return CallClaim{}, false, nil
	}
	if err != nil {
		return CallClaim{}, false, err
	}
	rows, err := s.db.Query(`SELECT scope FROM claim_scopes WHERE claim_id=?`, c.ClaimID)
	if err != nil {
		return CallClaim{}, false, err
	}
	defer rows.Close()
	var scopes []string
	for rows.Next() {
		var sc string
		if err := rows.Scan(&sc); err != nil {
			return CallClaim{}, false, err
		}
		scopes = append(scopes, sc)
	}
	if err := rows.Err(); err != nil {
		return CallClaim{}, false, err
	}
	c.Item, c.Run = ClassifyCallClaim(c.Slug, scopes)
	return c, true, nil
}

// ClassifyCallClaim says whether a claim is an ITEM (the unit model-report
// scores: no scope under `.buddy/`, a slug neither `orc-*` nor the legacy
// `orchestrator`) or a RUN (its scopes COVER `.buddy/slot/main` and
// `.buddy/slot/<its slug>`, by invariant 14's containment under the one fold:
// a claim on `.buddy/slot` covers both, the design pass's finding 11). Never
// both: a run's scopes are under `.buddy/`. Every comparison folds the stored
// spelling (D-222), never the folded column.
func ClassifyCallClaim(slug string, scopes []string) (item, run bool) {
	fs := fold(slug)
	underBuddy := false
	main, own := false, false
	wantMain, wantOwn := fold(".buddy/slot/main"), fold(".buddy/slot/"+slug)
	for _, sc := range scopes {
		f := fold(sc)
		if f == fold(".buddy") || strings.HasPrefix(f, fold(".buddy")+"/") {
			underBuddy = true
		}
		main = main || scopeCovers(f, wantMain)
		own = own || scopeCovers(f, wantOwn)
	}
	coordinator := strings.HasPrefix(fs, "orc-") || fs == "orchestrator"
	item = !underBuddy && len(scopes) > 0 && !coordinator
	run = main && own && fs != "main" && !coordinator
	return item, run
}

// CallWasRun reports whether the record already holds a run-state row for
// this claim: a run narrowed by a partial release (`release <run> --scope
// .buddy/slot/main`) no longer covers both slots, and is still the run whose
// close the record owes (the Codex code pass: its close was lost). false on
// any error, read as "not known to be one".
func (s *Store) CallWasRun(claimID string) bool {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM coord_calls WHERE subject_claim=? AND kind=?`, claimID, CallRunState).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// RunRiders counts a run's riders at this moment: ready = item claims parked
// in it plus live waits on it declared --ready; waiting = live waits on it
// without --ready. Both -1 when not read. A LIVE wait is one not cleared,
// not past its deadline, and declared by its session's current, unended
// incarnation: `cleared` is set lazily (expired at the waiter's own check,
// ended at the next hello, claim, sweep or check: clearEndedWaits), so it
// alone counted a dead lane's wait as a rider (the panel's schema lens). One
// rider counts once: a ready wait is not counted when its session is the
// producer of an open claim parked in the run, since parking hands the claim
// to the integrator and only producer_session still names the lane; its
// incarnation too (the Codex re-verify: B parked X, ended, and B's next
// incarnation's wait for Y was suppressed by X). Counting
// rows was said to be sound because a lane counted twice "the same way at
// every read"; it is not (the Fable cross-check: a lane that waited --ready
// and THEN parked read 1 at a hold-run and 2 at RUNNING, growth that never
// happened, and the hold-run scored PAID). A lane with two items parked is
// still two: each is an item the run carries.
func (s *Store) RunRiders(runClaimID string) (ready, waiting int64) {
	var parked, readyW, notReady int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM claims WHERE in_run=? AND state='open'`, runClaimID).Scan(&parked); err != nil {
		return -1, -1
	}
	if err := s.db.QueryRow(`SELECT
			COALESCE(SUM(CASE WHEN w.ready_sha<>'' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN w.ready_sha='' THEN 1 ELSE 0 END), 0)
		FROM session_wait_targets t JOIN session_waits w
			ON w.session_id=t.session_id AND w.decl=t.decl AND w.cleared IS NULL AND w.deadline>?
		JOIN sessions s ON s.session_id=w.session_id AND s.incarnation=w.incarnation AND s.ended IS NULL
		WHERE t.claim_id=? AND NOT (w.ready_sha<>'' AND EXISTS (SELECT 1 FROM claims c
			WHERE c.in_run=t.claim_id AND c.state='open' AND c.producer_session=w.session_id AND c.producer_incarnation=w.incarnation))`, s.now().Unix(), runClaimID).Scan(&readyW, &notReady); err != nil {
		return -1, -1
	}
	return parked + readyW, notReady
}

// CallRow is one coord_calls row. Labels are read back by the reader's join
// and are peer text: fence them.
type CallRow struct {
	ID            int64
	Kind          string
	Auto          bool
	By            CallFacts // the recorder
	Size          int64
	Subject       string
	SubjectClaim  string
	RunClaim      string
	Other         CallFacts // only Session, Incarnation and Coord are stored
	State         string
	Reds          int64
	LeftEst       int64
	RidersReady   int64
	RidersWaiting int64
	Note          string
	Created       time.Time

	ByLabel, OtherLabel string // read side only
}

// NewCallRow is a row with every observation unset (-1).
func NewCallRow(kind string, by CallFacts) CallRow {
	return CallRow{Kind: kind, By: by, Size: -1, Other: CallFacts{Coord: -1}, Reds: -1, LeftEst: -1,
		RidersReady: -1, RidersWaiting: -1}
}

// RecordCalls appends rows in one transaction, stamped now. The record's
// caps are checked here as well as by its callers: a subject or note past
// its cap, a newline in either, or an unknown kind refuses the whole set.
func (s *Store) RecordCalls(rows []CallRow) error {
	if len(rows) == 0 {
		return nil
	}
	for _, r := range rows {
		if !IsDecideKind(r.Kind) && r.Kind != CallHandOn && r.Kind != CallReady && r.Kind != CallUnpark && r.Kind != CallOutcome && r.Kind != CallRunState {
			return fmt.Errorf("coordination record: unknown kind %q", r.Kind)
		}
		if len(r.Subject) == 0 || len(r.Subject) > CallSubjectMax || strings.ContainsAny(r.Subject, "\r\n") {
			return fmt.Errorf("coordination record: a subject is 1 to %d bytes on one line", CallSubjectMax)
		}
		if len(r.Note) > CallNoteMax || strings.ContainsAny(r.Note, "\r\n") {
			return fmt.Errorf("coordination record: a note is at most %d bytes on one line", CallNoteMax)
		}
	}
	now := s.now().Unix()
	return s.tx(func(tx *sql.Tx) error {
		for _, r := range rows {
			auto := 0
			if r.Auto {
				auto = 1
			}
			if _, err := tx.Exec(`INSERT INTO coord_calls (kind, auto, session_id, incarnation, coord, subject,
					subject_claim, run_claim, other_session, other_incarnation, other_coord, state, reds,
					prompt, peak, dips, size, left_est, riders_ready, riders_waiting, model, note, created)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				r.Kind, auto, r.By.Session, r.By.Incarnation, r.By.Coord, r.Subject,
				r.SubjectClaim, r.RunClaim, r.Other.Session, r.Other.Incarnation, r.Other.Coord, r.State, r.Reds,
				r.By.Prompt, r.By.Peak, r.By.Dips, r.Size, r.LeftEst, r.RidersReady, r.RidersWaiting,
				CallModel(r.By.Model), r.Note, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// CallRows is every row, oldest first (id order is the record's order), with
// the recorder's and the other session's labels as they read now.
func (s *Store) CallRows() ([]CallRow, error) {
	rows, err := s.db.Query(`SELECT c.id, c.kind, c.auto, c.session_id, c.incarnation, c.coord, c.subject,
			c.subject_claim, c.run_claim, c.other_session, c.other_incarnation, c.other_coord, c.state, c.reds,
			c.prompt, c.peak, c.dips, c.size, c.left_est, c.riders_ready, c.riders_waiting, c.model, c.note, c.created,
			COALESCE(b.label, ''), COALESCE(o.label, '')
		FROM coord_calls c
		LEFT JOIN sessions b ON b.session_id=c.session_id
		LEFT JOIN sessions o ON o.session_id=c.other_session AND c.other_session<>''
		ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CallRow
	for rows.Next() {
		var r CallRow
		var auto int
		if err := rows.Scan(&r.ID, &r.Kind, &auto, &r.By.Session, &r.By.Incarnation, &r.By.Coord, &r.Subject,
			&r.SubjectClaim, &r.RunClaim, &r.Other.Session, &r.Other.Incarnation, &r.Other.Coord, &r.State, &r.Reds,
			&r.By.Prompt, &r.By.Peak, &r.By.Dips, &r.Size, &r.LeftEst, &r.RidersReady, &r.RidersWaiting,
			&r.By.Model, &r.Note, unixScan{&r.Created}, &r.ByLabel, &r.OtherLabel); err != nil {
			return nil, err
		}
		r.Auto = auto == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// GrantRow is one handoff_grants row (D-270), every one, oldest first: the
// extend source. extend writes no coord_calls row; its grant is the record.
type GrantRow struct {
	ID                   int64
	Session, Incarnation string
	Size                 int64
	Prompt               int64 // 0 when none was observed (the grant's own convention)
	Created              time.Time
	Label                string // read side, peer text
}

// GrantRows is every grant ever recorded, oldest first.
func (s *Store) GrantRows() ([]GrantRow, error) {
	rows, err := s.db.Query(`SELECT g.id, g.session_id, g.incarnation, g.size, g.prompt, g.created, COALESCE(s.label, '')
		FROM handoff_grants g LEFT JOIN sessions s ON s.session_id=g.session_id ORDER BY g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GrantRow
	for rows.Next() {
		var g GrantRow
		if err := rows.Scan(&g.ID, &g.Session, &g.Incarnation, &g.Size, &g.Prompt, unixScan{&g.Created}, &g.Label); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// CallLive is every session's current incarnation and whether it is live, by
// session id: the scorer's PENDING test ("S/I still live").
func (s *Store) CallLive() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT session_id, incarnation FROM sessions WHERE ended IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, inc string
		if err := rows.Scan(&id, &inc); err != nil {
			return nil, err
		}
		out[id] = inc
	}
	return out, rows.Err()
}
