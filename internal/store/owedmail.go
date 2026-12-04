package store

import "time"

// owedmail.go — the two reads behind the Stop hook's owed-mail hint
// (D-242, amending D-099 and D-208).
//
// THE GAP. A session others will report to ends a turn with no wait
// declared, and nothing wakes it when their mail arrives while it rests: the
// Stop hook hands mail over only at the turn's end (D-099), and a
// `wait --for-mail` lands once and must be declared again (D-208). Seen on
// orc-13, 2026-11-20 ~21:10Z: it let a mail wait land, did not declare
// another, and a lane's READY could have sat unread while it idled.
//
// WHAT "OWED" IS, every clause a column already in the ledger, no text read:
//  1. the session holds at least one open claim. ANY claim: nothing in buddy
//     reads the name `orc-` (D-101, D-030), so there is no name test; a lane
//     that finished and released everything is never told;
//  2. a LIVE other session exchanged a DIRECT message with it this
//     incarnation: an inbox row to its id or from its id, created at or after
//     its `started`, whose other end is a session row with no `ended`. Never
//     a broadcast (`target<>'all'`, said outright: a legacy session row named
//     `all` would otherwise join one; Codex code pass), never the operator at a bare
//     terminal (sender_session '' joins none either), never adapter mail
//     (D-076: its own register), never a message to itself;
//  3. (WaitArmed, below) no wait of its current incarnation is open and
//     PENDING. Pending is not "will wake it": a mail wait declared without
//     `--block`, or one whose blocking process died, still silences the line;
//     the ledger has no column that could tell (Fable cross-check). A Claude
//     Stop's own input can, and owedOf reads it (D-261 R3, ArmedWait).
//
// Two functions, not one, because a session on two ledgers (D-193) is owed
// if EITHER owes and armed if EITHER holds a live wait (stopBoth): a fleet
// mail wait answers fleet mail, and the home's predicate alone cannot say so.
//
// CONSIDERED AND CUT. A message count or a "lanes not DONE" test: DONE is
// message text, which buddy never reads. A clause on claims parked in a run:
// a lane that parks its item hands it to the integrator (D-133), so it holds
// nothing and clause 1 already says so. An index on claims(session_id): the
// claim read measured 0.30 ms and the correspondent 0.43 ms on a copy of this
// repository's ledger (421 claims, 1294 messages, 426 sessions), against
// idle's 26 ms p50 and a 100 ms budget.

// OwesMail reports whether the session holds an open claim and a live peer
// has exchanged a direct message with it this incarnation (clauses 1 and 2).
// An unknown or ended session owes nothing. The claim read runs first and
// short-circuits: most sessions at a Stop hold nothing.
func (s *Store) OwesMail(sessionID string) (bool, error) {
	var holds bool
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM claims c JOIN sessions s ON s.session_id=c.session_id
			WHERE c.session_id=? AND c.state='open' AND s.ended IS NULL)`, sessionID).Scan(&holds); err != nil || !holds {
		return false, err
	}
	var peer bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM inbox i
			JOIN sessions p ON p.session_id = CASE WHEN i.target=?1 THEN i.sender_session ELSE i.target END
			WHERE (i.target=?1 OR i.sender_session=?1) AND i.target<>'all'
			AND p.session_id<>?1 AND p.ended IS NULL
			AND i.created >= (SELECT started FROM sessions WHERE session_id=?1)
			AND NOT EXISTS (SELECT 1 FROM adapter_messages a WHERE a.msg_id=i.msg_id))`, sessionID).Scan(&peer)
	return peer, err
}

// WaitArmed reports whether the session's CURRENT incarnation has a wait
// open and PENDING by the verdict every view prints (Wait.Verdict): neither
// LANDED nor past its deadline. A landed mail wait is spent (D-208:
// it lands once), so it arms nothing; a timer (`--until`) arms until its
// deadline, which is how a coordinator idle on purpose silences the hint.
func (s *Store) WaitArmed(sessionID string, now time.Time) (bool, error) {
	_, armed, err := s.ArmedWait(sessionID, now)
	return armed, err
}

// ArmedWait is WaitArmed with the wait it found, so the Stop can ask what
// kind it is: a PENDING mail wait silences the owed-mail line only while its
// block is still running, which the Stop's own input says and the ledger
// cannot (D-261 R3, internal/cli/idlewait.go owedOf).
func (s *Store) ArmedWait(sessionID string, now time.Time) (Wait, bool, error) {
	got, err := waitsWhere(s.db, `JOIN sessions ws ON ws.session_id=w.session_id AND ws.incarnation=w.incarnation
		WHERE w.session_id=? AND w.cleared IS NULL AND ws.ended IS NULL`, sessionID)
	if err != nil || len(got) == 0 {
		return Wait{}, false, err
	}
	return got[0], got[0].Verdict(now) == WaitPending, nil
}
