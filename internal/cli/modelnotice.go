package cli

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/JsizzleR/buddy-system/internal/fence"
	"github.com/JsizzleR/buddy-system/internal/store"
)

// modelnotice.go — the newer-model line (#220, D-281): one line per
// family, to the coordinator, when a model newer than any this project's lanes ran on, of the
// same family, has been seen in this ledger.
//
// THE FAILURE. A harness alias moved to a new release and the coordinator's own
// session followed it; its lanes did not, because the operator's standing lane
// default names an exact id. Nothing said so, and the operator noticed by eye:
// "it would be nice if buddy system auto detected and used the latest or
// warned, or made it more visible in some way without being nanoying".
//
// WARN, NEVER SWITCH. The default is the operator's decision, and what it costs
// and how it behaves was measured on the old model.
//
// WHAT IT COMPARES. The default itself is in the operator's own instructions,
// which buddy does not read. The ledger holds its effect: the models lanes RAN
// on (store.LaneModels) against every model any session here was seen on. So
// the line also comes when the default was just changed and no lane has started
// since; it says "if", and the first lane on the new model ends it for good.
// ANY lane on the newer model ends it, not the newest lane by start time: a
// resumed old lane gets a new start time and would have brought the line back.
//
// WHEN. As a coordinator claims (or re-claims) orc-<project> (a second one's is
// orc-<project>-<n>, store.CoordRoleOf) or a run: the moments it is about to
// open lanes. Both, because a successor is HANDED orc-<project> and may never
// claim it fresh. Once per coordinator session and
// model id: a `model-pick` row, auto, is written as it is told. `buddy decide
// model-pick --for <that id>` by the coordinator answers it for every
// coordinator after, whichever way the operator decided, until a still newer
// one is seen. A lane is never told, and its decide answers nothing.
//
// NO MODEL IS NAMED HERE. Family and version are read from the ids, and an id
// of another shape says nothing: a wrong line is worse than none.

// modelID is a parsed id: family `<word>-<word>...`, then its version.
type modelID struct {
	family  string
	version []int
}

// <lowercase words>-<1 to 3 numbers of 1-2 digits, by - or .>[-<8-digit date>]. The
// date is not compared: two dated builds of one version are one model here.
// A number before the last word (`x-3-5-word`) or a word after the version is
// another shape, unparsed.
var modelShape = regexp.MustCompile(`^([a-z]+(?:-[a-z]+)*)-((?:0|[1-9][0-9]?)(?:[-.](?:0|[1-9][0-9]?)){0,2})(?:-[0-9]{8})?$`)

func parseModelID(s string) (modelID, bool) {
	if store.CallModel(s) == "" {
		return modelID{}, false
	}
	m := modelShape.FindStringSubmatch(s)
	if m == nil {
		return modelID{}, false
	}
	id := modelID{family: m[1]}
	for _, p := range strings.FieldsFunc(m[2], func(r rune) bool { return r == '-' || r == '.' }) {
		n, err := strconv.Atoi(p)
		if err != nil {
			return modelID{}, false
		}
		id.version = append(id.version, n)
	}
	return id, true
}

// newerThan compares versions number by number, a missing one read as 0. The
// caller has matched the families.
func (a modelID) newerThan(b modelID) bool {
	for i := 0; i < len(a.version) || i < len(b.version); i++ {
		var x, y int
		if i < len(a.version) {
			x = a.version[i]
		}
		if i < len(b.version) {
			y = b.version[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// newerModel is one family whose lanes are behind.
type newerModel struct {
	New, SeenOn, Lanes string
}

// newerModels is the rule, over what the store read: per family the lanes ran
// on, the newest id seen anywhere against the newest a lane ran on, less what
// session me was told or a coordinator answered.
func newerModels(seen []store.ModelSighting, lanes []string, picks []store.ModelPick, me string) []newerModel {
	type best struct {
		id    modelID
		model string
		label string
	}
	lane, top := map[string]best{}, map[string]best{}
	put := func(m map[string]best, model, label string) {
		id, ok := parseModelID(model)
		if !ok {
			return
		}
		if had, ok := m[id.family]; !ok || id.newerThan(had.id) {
			m[id.family] = best{id, model, label}
		}
	}
	for _, l := range lanes {
		put(lane, l, "")
	}
	for _, s := range seen {
		put(top, s.Model, s.Label)
	}
	var out []newerModel
	for family, l := range lane {
		t, ok := top[family]
		if !ok || !t.id.newerThan(l.id) {
			continue
		}
		quiet, known := false, map[string]bool{}
		for _, p := range picks {
			known[p.Subject] = known[p.Subject] || p.Told
			id, ok := parseModelID(p.Subject)
			if !ok || !known[p.Subject] || id.family != family || t.id.newerThan(id) {
				continue // decided before anyone here knew the id: decide said "not resolved"
			}
			if p.Told && p.Session == me || !p.Told && p.Coord {
				quiet = true
			}
		}
		if !quiet {
			out = append(out, newerModel{New: t.model, SeenOn: t.label, Lanes: l.model})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].New < out[j].New })
	return out
}

// modelSeen reports whether id is a model id some session here ran on.
func modelSeen(st *store.Store, id string) bool {
	if _, ok := parseModelID(id); !ok {
		return false
	}
	seen, err := st.ModelsSeen()
	if err != nil {
		return false
	}
	for _, m := range seen {
		if m.Model == id {
			return true
		}
	}
	return false
}

// modelNotice prints the line when the claim just made is a moment for it. It
// runs after the claim's own rows are written, and an error says nothing: an
// observation, never at the claim's cost (invariant 10).
//
// The role is read NOW, not from pre: orc-<project> can be handed on while the
// claim runs. The row is written BEFORE the line, by one conditional insert: two
// claims of one session at once both read "not told", and only the insert tells
// them apart. Cost: output that fails after it loses the line for this session;
// the next coordinator is told. A --dry-run is a forecast and says nothing.
func modelNotice(st *store.Store, pre *callsPre, env Env) {
	if pre.flags["dry-run"] {
		return
	}
	me := st.CallFactsOf(pre.me.Session, pre.me.Incarnation, pre.coordSlug)
	if me.Coord != 1 {
		return
	}
	held, err := st.CallClaimsHeld(me.Session, me.Incarnation, pre.slugs[:1])
	if err != nil || len(held) == 0 || store.CoordRoleOf(held[0].Slug, pre.coordSlug) == store.CoordNone && !held[0].Run {
		return
	}
	seen, err := st.ModelsSeen()
	if err != nil {
		return
	}
	lanes, err := st.LaneModels(pre.coordSlug)
	if err != nil {
		return
	}
	picks, err := st.ModelPicks()
	if err != nil {
		return
	}
	for _, n := range newerModels(seen, lanes, picks, me.Session) {
		if first, err := st.TellModel(me, n.New); err != nil || !first {
			continue
		}
		fmt.Fprintf(env.Stdout, "model: lanes here have run on %s at the newest; %s is in use (seen on %s). Nothing was switched. If the operator's own instructions still name the old one for lanes, ask the operator once; to record the answer, either way: buddy decide model-pick --for %s --why \"<the operator's word>\"\n",
			fence.Line(n.Lanes, 64), fence.Line(n.New, 64), fence.Line(n.SeenOn, 64), fence.Line(n.New, 64))
	}
}
