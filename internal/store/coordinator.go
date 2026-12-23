package store

import "strings"

// coordinator.go: the ONE rule for "is this session a coordinator of this
// project" (D-294).
//
// THE FAILURE. A project can run two coordinators at once. The open claim
// `orc-<project>` (D-101) has one holder, so the second claims
// `orc-<project>-<n>` on a slot of its own. `buddy extend`, the call record and
// the newer-model line each compared the exact name, so the second was refused
// `extend` for its own lane (2026-12-22, on a real ledger) after it had told the
// lane it was extended, and the record had it down as a lane.
//
// A NAME IS ALL IT READS. It says a session coordinates here, never WHOSE a
// lane is: no row records who launched one, and the coordinator a lane takes
// its word from is the one its brief names. So whatever may be said once, to
// one coordinator, asks for the first one (NearingList).

// CoordRole is what a claim's name makes its holder.
type CoordRole int

const (
	CoordNone   CoordRole = iota
	CoordSecond           // orc-<project>-<suffix>, or orc-<project> in another spelling
	CoordFirst            // orc-<project> itself, byte for byte: at most one holder
)

// CoordRoleOf reads slug against coordSlug, the project's `orc-<project>`.
// Under fold (invariant 13): a directory's name can be spelled two ways on a
// volume that ignores case. Compared in Go and never by LIKE, where the `_` and
// `%` a project's name may hold are wildcards. The suffix is not empty, and
// `orc-<project>x` is another name.
//
// FIRST IS BYTE-EXACT. Open slugs are unique by their bytes, so `orc-p` and
// `ORC-P` can be two sessions' at once; were both first, either one's prompt
// would use up the line NearingList gives once (Codex code pass).
func CoordRoleOf(slug, coordSlug string) CoordRole {
	if coordSlug == "" {
		return CoordNone
	}
	if slug == coordSlug {
		return CoordFirst
	}
	s, c := fold(slug), fold(coordSlug)
	if rest, ok := strings.CutPrefix(s, c+"-"); s == c || ok && rest != "" {
		return CoordSecond
	}
	return CoordNone
}

// coordRole is the highest role one incarnation's OPEN claims give it; a
// released, orphaned or handed-on one gives none. It does not ask whether the
// session is still live: a claim can stay open past its session's end (any but
// a confirmed exit, D-301), and the record's facts about a hand-on's recipient are about the role
// it had. Whoever acts on the strength of it asks that too (liveCoordRole).
func coordRole(q querier, sessionID, incarnation, coordSlug string) (CoordRole, error) {
	rows, err := q.Query(`SELECT slug FROM claims WHERE state='open' AND session_id=? AND incarnation=?`,
		sessionID, incarnation)
	if err != nil {
		return CoordNone, err
	}
	defer rows.Close()
	role := CoordNone
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return CoordNone, err
		}
		role = max(role, CoordRoleOf(slug, coordSlug))
	}
	return role, rows.Err()
}

// liveCoordRole is coordRole for an incarnation that has not ended, CoordNone
// for one that has.
func liveCoordRole(q querier, sessionID, incarnation, coordSlug string) (CoordRole, error) {
	var live int
	if err := q.QueryRow(`SELECT COUNT(*) FROM sessions WHERE session_id=? AND incarnation=? AND ended IS NULL`,
		sessionID, incarnation).Scan(&live); err != nil || live == 0 {
		return CoordNone, err
	}
	return coordRole(q, sessionID, incarnation, coordSlug)
}
