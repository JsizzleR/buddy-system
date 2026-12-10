package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The handoff notice's one-shot mark (D-096, amending D-055).
//
// busy used to say "your prompt was N, at or past the size you hand off at"
// on EVERY turn-opening prompt past it. On one fleet of 87 sessions that was
// 442 lines, up to 27 in one session, including on task notifications,
// subagent hand-backs and /loop keep-alives of a lane already parked after
// its handoff, and twice when two queued prompts opened together. The notice
// now speaks once per STEP: at the declared size, and again at each further
// step past it (internal/cli decides the step and the grid).
//
// ONE COLUMN, session_context.handoff_step (schema 16): the highest step this
// incarnation has been told. It lives on the context row because the step is
// computed from that row's prompt and belongs to the same incarnation; a new
// incarnation's first RecordContext resets it to -1 in the same upsert. The
// first shape stored each step as a row of authority_warned under a reserved
// key, to avoid the bump; the operator chose the column (2026-10-20), and the
// reuse had already needed a second key once a backslash-spelled authority
// path was found to normalize onto the first.

// HandoffTell claims the notice for step on this incarnation: true when step
// is higher than any step told to it so far, false otherwise (told already,
// a lower step, no context row, another incarnation's row, or a row that no
// longer holds the prompt the step was computed from).
//
// ONE conditional UPDATE, so the claim is its own compare-and-set: two prompts
// queued together run two busy hooks, and exactly one of them moves the column
// and prints. The claim is taken BEFORE the line is written, not after (the
// reverse of the inbox's write-then-mark), because mark-after let both print.
// The cost is the other direction: a write that fails after the claim loses
// that step's line, and the next step says it again.
//
// THE HIGHEST STEP, never a set, so a stale sample cannot undo a newer one: a
// busy that read 300k (step 0) and stalled while another told step 1 at 325k
// changes nothing when it lands, because 0 is not above 1 (Codex code pass on
// the first shape, which forgot steps above any lower one and printed step 1
// twice).
//
// THE FALL UNDER THE SIZE IS RecordContext's, not this function's. A sample
// under the declared size (c.HandoffAt) resets the column to -1 inside the
// upsert, which already applies only a sample at least as new as the row's
// turn, so the NEWEST observation decides. A first fix reset here instead,
// from the step < 0 a busy computed, guarded on the row still holding the
// sample: that stopped a late reset re-arming a step told after it (Codex
// design pass), but a reset that lost its race to a newer over-size sample
// also lost a real dip under the size, and the re-crossing after it was never
// told (Codex re-verify). Ordered by the turn's time, a dip that was the
// newest sample when written resets, and one written late does not.
//
// AND ONLY AGAINST THE PROMPT THE STEP WAS COMPUTED FROM: the claim matches
// the row's prompt, so a claim whose sample has since been replaced moves
// nothing. Without it, step 2 read at 350k and landing after a newer 290k
// sample had reset the column left 2 standing, and the next crossing at 300k
// was never told (Codex design pass). The prompt and not the turn's time,
// because the step is a function of the prompt alone: a call whose prompt is
// the row's computes exactly what a fresh call would. The cost is the
// accepted direction: a busy whose sample went stale says nothing, and the
// next one, reading the newer row, decides.
//
// What it does not cover (Codex code pass and re-verify): RecordContext
// replaces a row on an EQUAL turn_ms, so a busy holding a different prompt for
// the same millisecond could write it back after a newer one. A higher prompt
// written back that way can claim its step and hold the steps below it untold
// until the next higher one; an under-size one re-arms a told step. And every
// hook of one session must carry the same declared size: a sample from a
// process that declared none resets nothing, so a dip only it observed is
// lost (Codex re-verify). The hooks share the session's environment, so it
// holds wherever the size is declared in settings or by the launcher. One turn_ms is
// one assistant record's usage, so one prompt: it needs two API responses
// stamped in the same millisecond.
func (s *Store) HandoffTell(sessionID, incarnation string, prompt, step int64) (bool, error) {
	if step < 0 {
		return false, nil // under the size: RecordContext has already reset
	}
	res, err := s.db.Exec(`UPDATE session_context SET handoff_step=?
		WHERE session_id=? AND incarnation=? AND prompt=? AND handoff_step<?`,
		step, sessionID, incarnation, prompt, step)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// HandoffGrant is one finish-up allowance (D-270): the size its session's
// coordinator recorded it may hand off at. Size is the recorded one; what it
// comes to is the READER's arithmetic (internal/cli grantedSize), under the
// maximum the reader's own process declares.
type HandoffGrant struct {
	Incarnation string
	Size        int64
	Max         int64  // the declared maximum it was judged against
	Prompt      int64  // the session's last observed prompt then, 0 for none
	Note        string // what was left, the granter's words: data, fenced by every reader
	Granter     string // the granter's label as it reads now; its session id when the row has none
	Created     time.Time
}

// ErrGrantRefused is a handoff grant that was not recorded, with why.
type ErrGrantRefused struct{ Why string }

func (e ErrGrantRefused) Error() string { return e.Why }

// GrantHandoff records that to's current incarnation may hand off at
// g.Size (#192). Only g's Size, Max and Note are read.
//
// WHO: a live session, at the incarnation the caller resolved, holding the open
// claim coordSlug (`orc-<project>`, D-101). It may name ITSELF (the operator,
// 2026-12-10: a coordinator too, nearly wrapped up); a session without that
// claim can grant to nobody, itself included. Whether the work IS nearly done
// is judgement, the skill's, and not checked here. Cooperative like every
// claim: the ledger trusts the machine user (invariant 6).
//
// ONE WRITE TRANSACTION, so the holder, the target's word and both
// incarnations are what the row says they are: a target that byes and
// re-hellos between the resolution and here is another incarnation, whose work
// nobody judged, and is refused (TransferClaimsInRun's rule).
//
// IT RE-ARMS THE NOTICE (handoff_step to -1). The step is the highest told, on
// a grid from the declared size, so a grant SMALLER than one already told past
// (500k told, a compaction, then 400k) would otherwise be silent until a new
// high (Codex design pass). A busy that read "no grant" just before may claim
// its step just after, and say the declared size's line once more: told again,
// not told wrong for long, since the next busy reads the grant, and the step it
// claimed is below the granted size's.
func (s *Store) GrantHandoff(sessionID, incarnation, coordSlug string, to Target, g HandoffGrant) (Target, HandoffGrant, error) {
	if err := to.check(); err != nil {
		return Target{}, HandoffGrant{}, err
	}
	if to.ID == AllTarget {
		return Target{}, HandoffGrant{}, ErrGrantRefused{Why: "a grant names one session, never all of them"}
	}
	err := s.tx(func(tx *sql.Tx) error {
		var held int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM claims c JOIN sessions s
			ON s.session_id=c.session_id AND s.incarnation=c.incarnation AND s.ended IS NULL
			WHERE c.slug=? AND c.state='open' AND c.session_id=? AND c.incarnation=?`,
			coordSlug, sessionID, incarnation).Scan(&held); err != nil {
			return err
		}
		if held == 0 {
			return ErrGrantRefused{Why: fmt.Sprintf("only the coordinator extends a session's handoff size, and you do not hold the claim %q", coordSlug)}
		}
		now, err := reresolve(tx, to)
		if err != nil {
			return err
		}
		if !now.Live {
			return ErrGrantRefused{Why: fmt.Sprintf("%s has ended, so it has nothing to finish", now.Label)}
		}
		if now.Incarnation != to.Incarnation {
			return ErrGrantRefused{Why: fmt.Sprintf("%s re-registered after it was resolved (it is a new incarnation, not the one you named); look again and run it again", now.Label)}
		}
		to = now
		g.Incarnation, g.Created, g.Prompt = now.Incarnation, s.now(), 0
		if err := tx.QueryRow(`SELECT prompt FROM session_context WHERE session_id=? AND incarnation=?`,
			now.ID, now.Incarnation).Scan(&g.Prompt); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO handoff_grants
			(session_id, incarnation, size, max, prompt, note, granter_session, granter_incarnation, created)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			now.ID, now.Incarnation, g.Size, g.Max, g.Prompt, g.Note, sessionID, incarnation, g.Created.Unix()); err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE session_context SET handoff_step=-1 WHERE session_id=? AND incarnation=?`,
			now.ID, now.Incarnation)
		return err
	})
	if err != nil {
		return Target{}, HandoffGrant{}, err
	}
	return to, g, nil
}

// HandoffGrants is every session's grant: the newest row of its CURRENT
// incarnation, by session id. A superseded incarnation's is not listed, the
// read side ContextSamples' join is. Each carries its incarnation, for the
// reason ContextSamples gives: compare it before you print.
func (s *Store) HandoffGrants() (map[string]HandoffGrant, error) { return s.handoffGrants("") }

// HandoffGrantOf is one incarnation's grant, if it has one.
func (s *Store) HandoffGrantOf(sessionID, incarnation string) (HandoffGrant, bool, error) {
	all, err := s.handoffGrants(sessionID)
	if err != nil {
		return HandoffGrant{}, false, err
	}
	g, ok := all[sessionID]
	if !ok || g.Incarnation != incarnation {
		return HandoffGrant{}, false, nil
	}
	return g, true, nil
}

// handoffGrants reads the grants, sessionID's alone when it is not "".
func (s *Store) handoffGrants(sessionID string) (map[string]HandoffGrant, error) {
	rows, err := s.db.Query(`SELECT g.session_id, g.incarnation, g.size, g.max, g.prompt, g.note,
			COALESCE(p.label, g.granter_session), g.created
		FROM handoff_grants g
		JOIN sessions s ON s.session_id=g.session_id AND s.incarnation=g.incarnation
		LEFT JOIN sessions p ON p.session_id=g.granter_session
		WHERE (?1='' OR g.session_id=?1) AND g.id=(SELECT MAX(n.id) FROM handoff_grants n
			WHERE n.session_id=g.session_id AND n.incarnation=g.incarnation)`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]HandoffGrant{}
	for rows.Next() {
		var id string
		var g HandoffGrant
		if err := rows.Scan(&id, &g.Incarnation, &g.Size, &g.Max, &g.Prompt, &g.Note, &g.Granter, unixScan{&g.Created}); err != nil {
			return nil, err
		}
		out[id] = g
	}
	return out, rows.Err()
}
