package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// modelnotice.go — what the ledger already knows about models, read for the
// coordinator's newer-model line (#220, D-281; the rule and the failure are
// internal/cli/modelnotice.go's header). Reads only: no table and no column
// was added for it. Its two records, "told" and "answered", are coord_calls
// rows of the kind `model-pick`.

// ModelSighting is one model id some session of this ledger was observed
// running, with the label of the session that ran it last.
type ModelSighting struct {
	Model, Label string
}

// ModelsSeen is every model id on a session's context row, one each.
func (s *Store) ModelsSeen() ([]ModelSighting, error) {
	// SQLite fills a bare column from the row that holds the one MAX().
	rows, err := s.db.Query(`SELECT c.model, s.label, MAX(c.observed)
		FROM session_context c JOIN sessions s ON s.session_id=c.session_id
		GROUP BY c.model ORDER BY c.model`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelSighting
	for rows.Next() {
		var m ModelSighting
		var at int64
		if err := rows.Scan(&m.Model, &m.Label, &at); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// LaneModels is every model id a LANE of this project ran on, from two places,
// since released claims are swept after a day:
//
//   - the record's `ready` and `hand-on` rows. NOT `outcome` rows: a
//     coordinator that has already let go of orc-<project> closes its parked
//     riders with coord=0, and nothing else on its rows says what it was
//     (measured on this repo's ledger: 6 outcomes of 2026-12-21 by a session
//     with no other row). Counted as a lane, a coordinator on the newer model
//     would have silenced the line it is for;
//   - the sessions that HOLD the open item claims, as last observed (a parked
//     one's holder is the coordinator; its lane is a `ready` row above).
//
// A session the record ever saw as a coordinator, or that is one now by an open
// claim (CoordRoleOf: the first, or a second), is no lane in either.
func (s *Store) LaneModels(coordSlug string) ([]string, error) {
	coords := map[string]bool{}
	seen := map[string]bool{}
	var out []string
	add := func(session, model string) {
		if model != "" && !coords[session] && !seen[model] {
			seen[model] = true
			out = append(out, model)
		}
	}
	// One statement, so one snapshot: read apart, a coordinator that hands its
	// claim on between the two is in neither (Codex code pass). The record's
	// rows carry coordSlug itself, the first coordinator's name.
	if err := s.eachPair(func(session, slug string) {
		if CoordRoleOf(slug, coordSlug) != CoordNone {
			coords[session] = true
		}
	}, `SELECT session_id, ?1 FROM coord_calls WHERE coord=1
		UNION SELECT other_session, ?1 FROM coord_calls WHERE other_coord=1
		UNION SELECT session_id, slug FROM claims WHERE state='open'`, coordSlug); err != nil {
		return nil, err
	}
	if err := s.eachPair(add, `SELECT DISTINCT session_id, model FROM coord_calls
		WHERE kind IN (?,?)`, CallReady, CallHandOn); err != nil {
		return nil, err
	}
	// Classified in Go, by the one classifier the record uses (an item has a
	// scope, and none under .buddy/).
	rows, err := s.db.Query(`SELECT c.slug, x.session_id, x.model,
			(SELECT group_concat(p.scope, char(10)) FROM claim_scopes p WHERE p.claim_id=c.claim_id)
		FROM claims c JOIN session_context x
			ON x.session_id=c.session_id AND x.incarnation=c.incarnation
		WHERE c.state='open'
			AND EXISTS (SELECT 1 FROM claim_scopes p WHERE p.claim_id=c.claim_id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var slug, session, model, scopes string
		if err := rows.Scan(&slug, &session, &model, &scopes); err != nil {
			return nil, err
		}
		if item, _ := ClassifyCallClaim(slug, strings.Split(scopes, "\n")); item {
			add(session, model)
		}
	}
	return out, rows.Err()
}

// eachPair runs fn over a query's two text columns.
func (s *Store) eachPair(fn func(a, b string), query string, args ...any) error {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return err
		}
		fn(a, b)
	}
	return rows.Err()
}

// ModelPick is one `model-pick` row that names no claim and no session.
type ModelPick struct {
	Subject string
	Session string
	Told    bool // auto: Session knows of the model. Else someone's decide
	Coord   bool // the recorder was a coordinator (CallFacts.Coord)
}

// TellModel records that session by knows of model, unless a row already says
// so, and reports whether this call wrote it: the once of "once per session".
func (s *Store) TellModel(by CallFacts, model string) (first bool, err error) {
	if CallModel(model) == "" {
		return false, fmt.Errorf("coordination record: not a model id")
	}
	err = s.tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO coord_calls (kind, auto, session_id, incarnation, coord, subject, created)
			SELECT 'model-pick', 1, ?1, ?2, ?3, ?4, ?5
			WHERE NOT EXISTS (SELECT 1 FROM coord_calls
				WHERE kind='model-pick' AND auto=1 AND session_id=?1 AND subject=?4)`,
			by.Session, by.Incarnation, by.Coord, model, s.now().Unix())
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		first = n == 1
		return err
	})
	return first && err == nil, err
}

// ModelPicks is every such row, oldest first.
func (s *Store) ModelPicks() ([]ModelPick, error) {
	rows, err := s.db.Query(`SELECT subject, session_id, auto, coord FROM coord_calls
		WHERE kind='model-pick' AND subject_claim='' AND other_session='' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelPick
	for rows.Next() {
		var p ModelPick
		var auto, coord int
		if err := rows.Scan(&p.Subject, &p.Session, &auto, &coord); err != nil {
			return nil, err
		}
		p.Told, p.Coord = auto == 1, coord == 1
		out = append(out, p)
	}
	return out, rows.Err()
}
