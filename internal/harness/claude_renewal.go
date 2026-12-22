package harness

// Which Claude completions renew a claim (F-26, D-078).
//
// A renewal needs a COMPLETED write naming a path, on this worker's main
// thread, in this launch. An assistant tool_use or a can_use_tool request is
// only an attempt: it is recorded here as a correlation, never renewed. Only
// the matching non-replay main-thread tool_result renews, and only when it
// establishes success:
//
//   - `is_error: false`, explicitly: success, on every admitted version.
//   - `is_error: true`: nothing. A gate denial and an operator denial both look
//     like this natively, and so does a failed edit. On 2.1.291 BOTH denials
//     also carry a tool_result_meta entry {id, non_execution_kind:
//     "permission-rule"}; 2.1.299 adds a permission_decision to it.
//   - `is_error` OMITTED: this is what native 2.1.291 sends for a SUCCESSFUL
//     Write (receipts of the 2026-10-13 rerun, claude-interrupted-compaction:
//     the Bash result carries `is_error:false`, the Write result carries none).
//     The adopted design said "explicit false only" until a version's omission
//     semantics were qualified; it is qualified for Write only on the versions
//     claudeWriteOmissionVersions names, and only with a positive witness: the
//     frame's structured tool_use_result is an object whose type is create or
//     update and whose filePath is byte-for-byte the recorded input path, the
//     frame carries exactly one tool_result, and its tool_result_meta reading
//     (below) is "proceed".
//     Anything else with is_error omitted renews nothing and reports renewal
//     coverage unknown, because a write may have succeeded unseen. A
//     successful Edit was measured on 2.1.291 and 2.1.299 (2026-10-13,
//     qualify-claude.py): is_error OMITTED, and a tool_use_result with no
//     `type` (filePath, oldString, newString, originalFile, structuredPatch,
//     replaceAll, userModified). One sample per version and no failed-Edit
//     control, so Edit omission stays unqualified: an Edit renews only on an
//     explicit false, which no measured version sends. A successful
//     NotebookEdit was measured once, on 2.1.354: is_error OMITTED and no
//     `type` or `filePath` either, so it stays unqualified the same way.
//
// tool_result_meta (D-078 addendum, 2026-10-14). The field is @internal in
// the native schema; relying on it is acceptable only because admission is
// per exact build (D-079), and every version's measured frames are replayed
// in renewal_claude_meta_test.go. 2.1.291 sent it only on results that did not
// run. 2.1.299 also sends it on EXECUTED results ({id, permission_decision:
// {decision:"accept", source:"user_temporary"}}), and its own schema says
// whether a call ran is read from non_execution_kind, never from an entry's
// presence. Reading every entry as "not executed" (the first rule) skipped a
// completed 2.1.299 Write SILENTLY: no renewal, and no coverage gap either.
// The rule now (R', agreed by Fable and Codex):
//
//   - the frame's list must hold objects with a string id, each naming a
//     tool_result of THIS frame; otherwise the whole frame is unexpected
//     (renew nothing, coverage unknown while a use is outstanding);
//   - no entry for the result: proceed to the is_error / witness rule;
//   - one entry, holding only id, non_execution_kind and permission_decision
//     (and 2.1.354's keys, on their own conditions below), whose permission_decision (when present) holds a string decision and
//     optionally a string source and reason_type and nothing else:
//     non_execution_kind "permission-rule" or "user-rejected", with no
//     decision or a "reject", on a result that carries no completion signal,
//     is UNEXECUTED (renews nothing, and nothing was missed); no
//     non_execution_kind and decision "accept" PROCEEDS (meta never renews by
//     itself: acceptance permits a run, it does not complete one);
//   - anything else (two entries, another kind, a kind with "accept", an
//     id-only entry, a `remedy`, a kind beside a completion signal) renews
//     nothing and reports coverage unknown.
//
// 2.1.354 (2026-12-22, #225) sends three keys more, each read only in the
// company it was measured in (47 entries, six suites, one build):
//
//   - `refused_by`, only "hook", and inside permission_decision
//     `hook_framing`, only an object holding exactly a string `lead`: only on a
//     hook's refusal, which is kind "permission-rule", decision "reject",
//     source "hook" and an explicit is_error:true, in a frame with no success
//     witness. Before this, a Write the gate had REFUSED was reported as one
//     that may have completed unseen.
//     They always came together; either alone is read too, because the same
//     entry with neither is already unexecuted.
//   - `write_kind`, only "create" or "update": only beside decision "accept",
//     no kind, an OMITTED is_error and the Write success witness of that same
//     type. It is no witness itself, and with is_error omitted the version still decides
//     (claudeWriteOmissionVersions, which 2.1.354 is not in), so this key can
//     renew nothing on a build whose omission is unqualified. Beside
//     is_error:true it must not proceed: that would drop, without a word, a
//     write its own entry says was made.
//
// A fourth, `call_ended` ("stopped_before_run", beside "user-rejected"), came
// once, on a Bash an interrupt cancelled. It stays unknown: a Bash result is
// never judged here, and a Write cancelled that way costs a report.
//
// A completion signal is an explicit is_error:false, or an OMITTED is_error
// beside the Write success witness (create/update naming the recorded path,
// one result in the frame). Either one contradicts "did not run", and
// contradictory evidence is unknown, never a silent skip. The witness arm was
// the last silent one (Codex code pass on R'; the orchestrator's decision,
// 2026-10-14): R' as agreed read it unexecuted. No measured frame takes it,
// and the replay fails if one does, so no measured outcome moved.
//
// "unknown" is the fallback because its cost is a report, never a renewal of
// a write that did not run, and never a silent skip of one that did. Measured
// shapes: 2.1.291 {id, kind permission-rule} on the gate's and the operator's
// denials, {id, kind user-rejected} on a Bash whose pending approval an
// interrupt cancelled; 2.1.299 adds {decision reject, source hook, reason_type
// hook} and {decision reject, source user_reject} to the denials, and {decision
// accept, source user_temporary | source hook, reason_type hook} on executed
// Write, Edit and Bash results.
//
// Bash renews nothing, `sed -i` included: no qualified path extraction. A
// subagent's result (non-null parent_tool_use_id) renews nothing. A result
// whose provenance field is ABSENT is an unexpected shape: nothing renews and
// coverage is reported unknown. An unknown tool_use_id renews nothing; it may
// be history replayed into a resumed stream, which is why correlations live
// in this backend and die with it: nothing pairs a tool_use with a tool_result
// across a resume.

import (
	"encoding/json"
	"slices"
	"strings"
)

type claudeFileTool struct {
	name, path, turn string
}

// claudeWriteOmissionVersions names the versions on which a successful Write
// was measured to omit is_error and carry the structured create/update
// witness. A new version joins only after its own native measurement, and
// WRITE_RENEWAL_QUALIFIED in qualify-claude.py and check-claude-gate.py must
// name the same set (TestClaudeWriteOmissionVersionsMatchThePythonMirrors).
// 2.1.291: the D-078 receipts. 2.1.299 (2026-10-14): 11 traced Writes in the
// replay fixture, each with is_error omitted, a create or update
// tool_use_result naming the input path, one block, and an accept entry.
var claudeWriteOmissionVersions = []string{"2.1.291", "2.1.299"}

func claudeWriteOmissionQualified(version string) bool {
	return slices.Contains(claudeWriteOmissionVersions, version)
}

func (c *claudeBackend) observeRenewals(m *renewalMailbox) {
	c.mu.Lock()
	c.renewals = m
	c.mu.Unlock()
}

// claudeFilePath extracts the one path a file tool names, or "" when the tool
// renews nothing or its input does not name a usable path.
func claudeFilePath(name string, input json.RawMessage) (string, bool) {
	key := ""
	switch name {
	case "Write", "Edit":
		key = "file_path"
	case "NotebookEdit":
		key = "notebook_path"
	default:
		return "", false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(input, &fields) != nil {
		return "", true
	}
	p, ok := jsonString(fields[key])
	if !ok || p == "" || len(p) > renewPathMax || strings.ContainsRune(p, 0) {
		return "", true
	}
	return p, true
}

// recordFileToolLocked notes an attempted main-thread file-tool use of the
// active turn. Callers hold c.mu. A second sighting of the same id (the
// assistant block and then its can_use_tool request) must name the same tool
// and path; a disagreement drops the correlation rather than choose one.
//
// A non-file sighting of a recorded id disagrees too (Codex review of the code
// pass, finding 1): an assistant Write and a Bash can_use_tool sharing an id
// used to leave the Write correlated, and the Bash result renewed a file that
// nothing wrote.
func (c *claudeBackend) recordFileToolLocked(id, name string, input json.RawMessage) (lost string) {
	if id == "" {
		return ""
	}
	p, fileTool := claudeFilePath(name, input)
	old, seen := c.fileTools[id]
	drop := func(reason string) string {
		if seen {
			delete(c.fileTools, id)
			c.fileBytes -= len(old.path)
		}
		return reason
	}
	if !fileTool {
		if seen {
			return drop("a tool_use_id named a file tool and another tool")
		}
		return ""
	}
	if p == "" {
		return drop("a file tool's input named no usable path")
	}
	if c.fileTools == nil {
		c.fileTools = map[string]claudeFileTool{}
	}
	entry := claudeFileTool{name: name, path: p, turn: c.active}
	if seen {
		if old != entry {
			return drop("a tool_use_id named two different file-tool inputs")
		}
		return ""
	}
	if len(c.fileTools) >= correlationMax || c.fileBytes+len(p) > correlationMaxBytes {
		return "the file-tool correlation bound was reached"
	}
	c.fileTools[id] = entry
	c.fileBytes += len(p)
	return ""
}

// assistantToolUses records the main-thread file-tool uses of an assistant
// frame. Subagent frames and frames outside an active input record nothing.
func (c *claudeBackend) assistantToolUses(raw json.RawMessage) {
	var f struct {
		ParentToolUseID json.RawMessage `json:"parent_tool_use_id"`
		Message         struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &f) != nil || string(f.ParentToolUseID) != "null" {
		return
	}
	var blocks []struct {
		Type  string          `json:"type"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(f.Message.Content, &blocks) != nil {
		return
	}
	var lost string
	c.mu.Lock()
	if c.active != "" && !c.closed {
		for _, b := range blocks {
			if b.Type == "tool_use" {
				if l := c.recordFileToolLocked(b.ID, b.Name, b.Input); l != "" && lost == "" {
					lost = l
				}
			}
		}
	}
	m := c.renewals
	c.mu.Unlock()
	if lost != "" {
		m.unknown(lost)
	}
}

// toolResults classifies the tool_result blocks of one non-replay user frame
// and offers the paths of the writes it establishes as completed.
func (c *claudeBackend) toolResults(raw json.RawMessage) {
	var f struct {
		SessionID       string          `json:"session_id"`
		ParentToolUseID json.RawMessage `json:"parent_tool_use_id"`
		IsSynthetic     bool            `json:"isSynthetic"`
		Message         struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		ToolUseResult  json.RawMessage `json:"tool_use_result"`
		ToolResultMeta json.RawMessage `json:"tool_result_meta"`
	}
	// A frame this function cannot read is lost coverage while any use
	// awaits its result, never a silent return (Codex review, finding 6): the
	// turn's end would discard the use and nothing would say a write may
	// have completed unseen. A text input (content a string) is not a result.
	unexpected := func(reason string) {
		c.mu.Lock()
		outstanding, m := len(c.fileTools) > 0, c.renewals
		c.mu.Unlock()
		if outstanding {
			m.unknown(reason)
		}
	}
	if json.Unmarshal(raw, &f) != nil {
		unexpected("a user frame could not be read")
		return
	}
	if f.IsSynthetic {
		return
	}
	content := strings.TrimLeft(string(f.Message.Content), " \t\r\n")
	if strings.HasPrefix(content, `"`) {
		return
	}
	var blocks []struct {
		Type      string          `json:"type"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   json.RawMessage `json:"is_error"`
	}
	if !strings.HasPrefix(content, "[") || json.Unmarshal(f.Message.Content, &blocks) != nil {
		unexpected("a user frame's content was neither text nor a list of blocks")
		return
	}
	results := 0
	ids, twice := map[string]bool{}, map[string]bool{}
	for _, b := range blocks {
		if b.Type == "tool_result" {
			results++
			if b.ToolUseID != "" {
				twice[b.ToolUseID] = ids[b.ToolUseID]
				ids[b.ToolUseID] = true
			}
		}
	}
	meta, bad := readClaudeResultMeta(f.ToolResultMeta, ids)
	if bad != "" {
		unexpected(bad)
		return
	}
	var paths []string
	var lost string
	note := func(reason string) {
		if lost == "" {
			lost = reason
		}
	}
	c.mu.Lock()
	version, generation, m := c.version, c.generation, c.renewals
	for _, b := range blocks {
		if b.Type != "tool_result" {
			continue
		}
		tool, ok := c.fileTools[b.ToolUseID]
		if !ok {
			continue // not a recorded main-thread file tool: renews nothing
		}
		// Provenance BEFORE the correlation is consumed (Codex review,
		// finding 2): a rejected result naming the id used to delete it, and
		// the genuine main-thread result that followed renewed nothing.
		switch {
		case c.closed:
			continue
		case f.ParentToolUseID == nil:
			note("a file tool's result arrived without parent_tool_use_id provenance")
			continue
		case string(f.ParentToolUseID) != "null":
			continue // a subagent's result
		case f.SessionID != c.nativeID:
			note("a file tool's result arrived without its session identity")
			continue
		}
		delete(c.fileTools, b.ToolUseID)
		c.fileBytes -= len(tool.path)
		// The first of two results consumed the correlation and the second went
		// unread: a refusal, then a success under the same id, was silent (Codex
		// code pass on #225). Both are spent here, so no later frame renews on
		// the id either. No measured frame repeats an id.
		if twice[b.ToolUseID] {
			note("a user frame held two results for one tool use")
			continue
		}
		witness := ""
		if tool.name == "Write" && results == 1 {
			witness = claudeWriteWitness(f.ToolUseResult, tool.path)
		}
		switch verdict, why := meta.verdict(b.ToolUseID, b.IsError, witness); verdict {
		case claudeMetaUnexecuted:
			continue // native says it did not run: nothing to renew, nothing missed
		case claudeMetaUnknown:
			note(why)
			continue
		}
		if b.IsError != nil {
			isError, ok := jsonBool(b.IsError)
			if !ok {
				note("a file tool's result carried a non-boolean is_error")
			} else if !isError {
				paths = append(paths, tool.path)
			}
			continue
		}
		if witness != "" && claudeWriteOmissionQualified(version) {
			paths = append(paths, tool.path)
			continue
		}
		note("a file tool's result omitted is_error without a qualified success witness")
	}
	c.mu.Unlock()
	m.offer(generation, paths)
	if lost != "" {
		m.unknown(lost)
	}
}

// claudeMetaVerdict is what one result's tool_result_meta says (R', in the
// header): proceed to the is_error / witness rule, unexecuted, or unknown.
type claudeMetaVerdict int

const (
	claudeMetaProceed claudeMetaVerdict = iota
	claudeMetaUnexecuted
	claudeMetaUnknown
)

// claudeResultMeta is one frame's tool_result_meta entries, by the id each
// names. Empty when the frame carries none.
type claudeResultMeta map[string][]map[string]json.RawMessage

// readClaudeResultMeta reads a frame's tool_result_meta against the frame's
// tool_result ids. A non-empty reason means the frame as a whole cannot be
// classified (R' rules 0 and 1): not a list, an entry that is not an object or
// names no string id, or an id naming no tool_result of this frame. Absent and
// JSON null are no metadata, as before.
func readClaudeResultMeta(raw json.RawMessage, results map[string]bool) (claudeResultMeta, string) {
	if len(raw) == 0 {
		return nil, ""
	}
	// `null` reads as an empty list, and a `null` entry as an empty map that
	// names no id: neither needs a case of its own.
	var list []map[string]json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil, "a user frame's tool_result_meta was not a list of objects"
	}
	meta := claudeResultMeta{}
	for _, entry := range list {
		id, ok := jsonString(entry["id"])
		if !ok || !results[id] {
			return nil, "a user frame's tool_result_meta held an entry naming no tool_result of its frame"
		}
		meta[id] = append(meta[id], entry)
	}
	return meta, ""
}

// verdict applies R' rule 2 to the result with tool_use_id id, whose block
// carried isError (nil when omitted), in a frame that carried the Write
// success witness for it when witness, its type, is not "". The witness counts on every
// version: what it would prove depends on the version's qualification, but
// that it contradicts a non-execution kind does not.
func (m claudeResultMeta) verdict(id string, isError json.RawMessage, witness string) (claudeMetaVerdict, string) {
	const (
		shape   = "a file tool's tool_result_meta entry had an unmeasured shape"
		unclear = "a file tool's tool_result_meta entry did not establish whether it ran"
	)
	entries := m[id]
	switch {
	case len(entries) == 0:
		return claudeMetaProceed, ""
	case len(entries) > 1:
		return claudeMetaUnknown, "a file tool's result had more than one tool_result_meta entry"
	}
	entry := entries[0]
	for k := range entry {
		if k != "id" && k != "non_execution_kind" && k != "permission_decision" && k != "refused_by" && k != "write_kind" {
			return claudeMetaUnknown, shape // e.g. `remedy`, which a result that ran may carry
		}
	}
	kind, _ := jsonString(entry["non_execution_kind"])
	failed, isBool := jsonBool(isError)
	decision, source, framed := "", "", false
	raw, decided := entry["permission_decision"]
	if decided {
		// A `null` reads as an empty map, with no decision.
		var pd map[string]json.RawMessage
		if json.Unmarshal(raw, &pd) != nil {
			return claudeMetaUnknown, shape
		}
		for k, v := range pd {
			if k == "hook_framing" {
				var framing map[string]json.RawMessage
				if json.Unmarshal(v, &framing) != nil || len(framing) != 1 {
					return claudeMetaUnknown, shape
				}
				if _, ok := jsonString(framing["lead"]); !ok {
					return claudeMetaUnknown, shape
				}
				framed = true
				continue
			}
			if _, ok := jsonString(v); !ok || (k != "decision" && k != "source" && k != "reason_type") {
				return claudeMetaUnknown, shape
			}
		}
		// A missing or non-string decision reads as "", which is neither
		// "reject" nor "accept" and so lands in unknown below.
		decision, _ = jsonString(pd["decision"])
		source, _ = jsonString(pd["source"])
	}
	// 2.1.354's keys, each only in its measured company (the header).
	hookRefusal := kind == "permission-rule" && decision == "reject" && source == "hook" && isBool && failed && witness == ""
	if framed && !hookRefusal {
		return claudeMetaUnknown, shape
	}
	if raw, ok := entry["refused_by"]; ok {
		if by, _ := jsonString(raw); by != "hook" || !hookRefusal {
			return claudeMetaUnknown, shape
		}
	}
	if raw, ok := entry["write_kind"]; ok {
		// A kind or a decision other than "accept" beside it is unknown below.
		if wrote, _ := jsonString(raw); wrote == "" || wrote != witness || isError != nil {
			return claudeMetaUnknown, shape
		}
	}
	if _, ok := entry["non_execution_kind"]; ok {
		// A completion signal contradicts "did not run" (the header): an
		// explicit false, or an omitted is_error beside the success witness.
		completed := isBool && !failed || isError == nil && witness != ""
		if (kind == "permission-rule" || kind == "user-rejected") && (!decided || decision == "reject") && !completed {
			return claudeMetaUnexecuted, ""
		}
		return claudeMetaUnknown, unclear
	}
	if decided && decision == "accept" {
		return claudeMetaProceed, ""
	}
	return claudeMetaUnknown, unclear
}

// claudeWriteWitness is the measured 2.1.291 and 2.1.299 success shape of a
// Write's tool_use_result: {"type":"create"|"update","filePath":<the input
// path>,...}, and 2.1.354's. It returns that type, or "" for no witness.
// A denial's tool_use_result is a string ("Error: ...") and never matches.
func claudeWriteWitness(raw json.RawMessage, path string) string {
	var w map[string]json.RawMessage
	if json.Unmarshal(raw, &w) != nil || w == nil {
		return ""
	}
	kind, ok := jsonString(w["type"])
	if !ok || kind != "create" && kind != "update" {
		return ""
	}
	if got, ok := jsonString(w["filePath"]); !ok || got != path {
		return ""
	}
	return kind
}
