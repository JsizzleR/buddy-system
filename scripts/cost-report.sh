#!/bin/sh
# Privacy-preserving Buddy cost report. It reads aggregate counts and byte
# lengths only: no inbox body, chat text, prompt, or tool result is printed.
#
# The last two sections (docs/PROSE-BUDGET-PLAN.md section 5) are about the
# checkout THIS SCRIPT lives in, not the cwd's: its prose budget, and the
# transcripts whose recorded cwd is that checkout or one of its worktrees.
#   Fixed prose      every class of docs/prose-budget.tsv with its members,
#                    bytes, ceiling and headroom. The members come from
#                    `check-prose-budget.sh --members`, the check's own
#                    enumeration: a second list here would drift from it, and
#                    a file the tier budgets that the report never counts is
#                    the miss this exists to prevent. A class total is the sum
#                    of its members, as the check sums it; a SECTION key
#                    (`CLAUDE.md#Decisions`) is printed under its file and
#                    labelled, never added; a member of two classes (CLAUDE.md
#                    is every-request and, through AGENTS.md, read-first) is
#                    labelled in the second. No grand total: one would count
#                    those bytes twice.
#   Context billed   one deduplicated request set: an assistant record with
#                    usage, in the window, never `<synthetic>`, keyed by
#                    message.id else requestId (measured 2026-10-28 over this
#                    repo's 14,076 records: 6,861 unique either way, the two
#                    ids 1:1, usage identical across a message's records, so
#                    the plan's two counts were a fallback rule, not two
#                    populations). Subagent requests count (they are billed);
#                    `sessions` is main-thread session ids.
#   Codex passes recorded  codex-review.sh's per-pass record (D-146): passes,
#                    their verdicts, elapsed, tokens, commands and charter
#                    re-reads, the token split (input, cached, output,
#                    reasoning; #155), how many name the tree they reviewed
#                    (#191), aggregates only, from the git common dir of
#                    the checkout this script lives in (its worktrees share it).
# Skill exposure is computed over that same set: a request carries a skill
# body when ITS TRANSCRIPT FILE loaded it earlier (a Skill call naming it, a
# `/name` command, or a whole-file Read of its SKILL.md), so a subagent's file
# never inherits its parent's load and a resumed file carries the copied one.
# Residuals, named rather than estimated: a body re-attached after /compact is
# not seen; a request first seen in a file without the load (resume order) is
# not carried. Where a number is not in the transcripts at all (what a
# startup read cost the requests after it) the report says NOT MEASURED.
set -eu

days=${BUDDY_COST_DAYS:-7}
# Decimal: `$((days + 1))` below read `010` as octal eight while SQLite's cutoff
# read ten, so the age test dropped files the window admits (Codex code pass,
# D-217); `09` was an arithmetic error. Leading zeros go first, so `00` is the
# zero the case refuses.
while :; do case $days in 0?*) days=${days#0} ;; *) break ;; esac; done
case "$days" in
	''|*[!0-9]*) echo "BUDDY_COST_DAYS must be a positive integer" >&2; exit 2 ;;
	0) echo "BUDDY_COST_DAYS must be greater than zero" >&2; exit 2 ;;
esac

need() {
	command -v "$1" >/dev/null 2>&1 || { echo "cost-report: missing required command: $1" >&2; exit 2; }
}
need sqlite3
need jq
need awk

# macOS sqlite3 -readonly cannot open some live WAL databases because SQLite
# still needs to coordinate through the shared-memory file. Open normally but
# make every reporting connection query-only before it evaluates SQL.

root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
journal=${BUDDYLIST_JOURNAL:-"$HOME/.buddylist/journal.db"}
claude_projects=${CLAUDE_PROJECTS_DIR:-"$HOME/.claude/projects"}
if [ -n "${BUDDYLIST_BIN:-}" ]; then
	buddylist_bin=$BUDDYLIST_BIN
elif [ -x "$HOME/bin/buddylist" ]; then
	buddylist_bin="$HOME/bin/buddylist"
else
	buddylist_bin="$root/bin/buddylist"
fi

if [ -n "${BUDDY_LEDGER:-}" ]; then
	ledger=$BUDDY_LEDGER
else
	common=$(git -C "$PWD" rev-parse --git-common-dir 2>/dev/null || true)
	case "$common" in
		/*) ledger="$common/buddy.db" ;;
		'') ledger= ;;
		*) ledger="$PWD/$common/buddy.db" ;;
	esac
fi

cutoff_iso=$(sqlite3 :memory: "SELECT strftime('%Y-%m-%dT%H:%M:%SZ','now','-$days days');")
window="-$days days"

echo "Buddy cost report: last $days day(s)"
echo "All values are counts/bytes only; message and prompt content is never printed."

if [ -x "$buddylist_bin" ]; then
	echo
	echo "MCP schema"
	for profile in core full; do
		bytes=$(
			printf '%s\n' \
				'{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' \
				'{"jsonrpc":"2.0","method":"notifications/initialized"}' \
				'{"jsonrpc":"2.0","id":2,"method":"tools/list"}' |
				"$buddylist_bin" mcp --profile "$profile" 2>/dev/null |
				tail -n 1 | awk '{print length($0)}'
		)
		[ -n "$bytes" ] && awk -v p="$profile" -v b="$bytes" 'BEGIN {printf "%s\tbytes=%d\trough_token_equiv=%d\n",p,b,int((b+3)/4)}'
	done
fi

if [ -f "$journal" ]; then
	echo
	echo "Journal traffic"
	if journal_rows=$(sqlite3 -cmd 'PRAGMA query_only=ON;' -separator ' ' "$journal" "
		SELECT 'sent', count(*), coalesce(sum(length(CAST(body AS BLOB))),0),
			coalesce(round(avg(length(CAST(body AS BLOB))),1),0)
		FROM messages WHERE room='@sent' AND at>=strftime('%s','now','$window');
		SELECT 'room_chat', count(*), coalesce(sum(length(CAST(body AS BLOB))),0),
			coalesce(round(avg(length(CAST(body AS BLOB))),1),0)
		FROM messages WHERE kind='chat' AND at>=strftime('%s','now','$window');
	" 2>/dev/null); then
		printf '%s\n' "$journal_rows" | awk '{printf "%s\tcount=%s\tbytes=%s\tavg_bytes=%s\n",$1,$2,$3,$4}'
	else
		echo "Journal traffic: unavailable (could not read $journal)"
	fi
else
	echo
	echo "Journal traffic: unavailable ($journal not found)"
fi

if [ -n "$ledger" ] && [ -f "$ledger" ]; then
	echo
	echo "Ledger context fan-out"
	if ledger_rows=$(sqlite3 -cmd 'PRAGMA query_only=ON;' -separator ' ' "$ledger" "
		SELECT CASE WHEN m.target='all' THEN 'broadcast' ELSE 'targeted' END,
			count(*), coalesce(sum(min(length(CAST(m.body AS BLOB)),4096)),0)
		FROM inbox_delivery d JOIN inbox m ON m.msg_id=d.msg_id
		WHERE d.delivered>=strftime('%s','now','$window') GROUP BY 1 ORDER BY 1;
	" 2>/dev/null); then
		printf '%s\n' "$ledger_rows" | awk 'NF {printf "%s\tdeliveries=%s\tinjected_body_bytes=%s\n",$1,$2,$3}'
		if [ "$(sqlite3 -cmd 'PRAGMA query_only=ON;' "$ledger" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='inbox_recipient';" 2>/dev/null)" = 1 ]; then
			recipient_rows=$(sqlite3 -cmd 'PRAGMA query_only=ON;' -separator ' ' "$ledger" "
				SELECT 'broadcast_audience', count(*) FROM inbox_recipient r JOIN inbox m ON m.msg_id=r.msg_id
				WHERE m.created>=strftime('%s','now','$window');
			" 2>/dev/null)
			printf '%s\n' "$recipient_rows" | awk '{printf "%s\trecipients=%s\n",$1,$2}'
		else
			echo "broadcast_audience\tlegacy ledger: recipient snapshots not migrated yet"
		fi
	else
		echo "Ledger context fan-out: unavailable (could not read $ledger)"
	fi
else
	echo
	# The git COMMON dir, not `.git`: in a `git worktree` checkout `.git` is a
	# FILE, so the obvious spelling names a path that does not exist and the
	# reader gets this same line back with no hint why.
	echo "Ledger context fan-out: unavailable (set BUDDY_LEDGER=<git-common-dir>/buddy.db; in a worktree the common dir is NOT .git)"
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/buddy-cost.XXXXXX")
trap 'rm -rf "$work"' EXIT INT TERM
events="$work/events"; transcripts="$work/transcripts"; jqerr="$work/jqerr"; stats="$work/stats"
: >"$events"; : >"$stats"
# The prose classes, from the check (header). Empty when this checkout has no
# table or the check cannot run: the section then says unavailable.
: >"$work/members"
prose_ok=
if [ -f "$root/docs/prose-budget.tsv" ] && [ -f "$root/scripts/check-prose-budget.sh" ] &&
	sh "$root/scripts/check-prose-budget.sh" --members >"$work/members" 2>/dev/null; then
	prose_ok=1
fi
# This checkout's worktree paths (the main one first): a transcript record is
# this repo's when its cwd is one of them or under one, which also covers a
# lane's worktree under .claude/worktrees after it was removed.
# NUL-delimited: without -z git quotes a path holding a tab or a newline, and
# the quoted spelling matches no recorded cwd (Codex code pass).
git -C "$root" worktree list --porcelain -z 2>/dev/null >"$work/roots" || : >"$work/roots"
roots_json=$(jq -Rsc 'split("\u0000") | map(select(startswith("worktree ")) | ltrimstr("worktree "))' <"$work/roots")
# Plus a cwd under a SIBLING named `<root>-<anything>` or `<root>.<anything>`
# that no longer exists: a lane worktree beside the checkout
# (`buddy-system-wt-<label>`, `buddy-system.<label>`) is removed once its work
# lands, and git then forgets it. Reading registered worktrees alone, this
# report saw 6 of 25 sessions and 104M of 433M cache reads in the week to
# 2026-11-09, nearly every lane missing (#77); with the dash alone, it dropped
# the 31 removed `buddy-system.<label>` lanes of the week to 2026-11-17, 782M
# of 2.4G cache reads (#136, D-217). startup-report.sh's
# rule, for the same reason: an EXISTING sibling counts only through git
# (a registered worktree is a root already), so one that is another
# repository, or no repository, is named here to be left out. Prefixes from
# every root as git lists it (resolved), mapped back through this checkout's
# parent as the operator spells it (git lists /private/var where the harness,
# started in /var, recorded /var: startup-report.sh's mapping; Codex code
# pass), and from this checkout as spelled. A removed sibling
# is taken on its name alone: a removed `<repo>-x` that was some other
# repository is counted as ours, as startup-report.sh counts it.
# The exclusion compares ASCII-folded (D-143): macOS's default volume is
# case-insensitive, so `<repo>-FOREIGN/sub` IS an existing foreign
# `<repo>-foreign` and was counted (Codex code pass on #77). On a
# case-sensitive volume this over-excludes a removed lane differing only in
# case, the residual D-002 accepts for scopes; a non-ASCII case variant
# (no NFC or Unicode fold in jq) stays open.
common=$(git -C "$root" rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || common=
rcommon=$( (CDPATH= cd -- "$common" 2>/dev/null && pwd -P) || :)
{
	printf '%s\0' "$root"
	r=$(CDPATH= cd -- "$root" && pwd -P) && printf '%s\0' "$r"
	sp=$(dirname -- "$root"); srp=$(CDPATH= cd -- "$sp" && pwd -P) || srp=$sp
	jq -j --arg p "$sp" --arg rp "$srp" '.[] | (., (select(startswith($rp + "/")) | $p + "/" + ltrimstr($rp + "/"))) | . + "\u0000"' <<EOF
$roots_json
EOF
} >"$work/sibroots"
sibs_json=$(jq -Rsc 'split("\u0000") | map(select(length > 0) | (. + "-"), (. + ".")) | unique' <"$work/sibroots")
# Not a checkout: no root, so no sibling of one either.
[ "$roots_json" != "[]" ] || sibs_json="[]"
# sh's `read` has no NUL delimiter, so the prefixes reach the glob as a
# jq-quoted argument list (@sh), which a tab or a newline in a path survives.
eval "set -- $(printf '%s' "$sibs_json" | jq -r 'map(@sh) | join(" ")')"
for s in "$@"; do
	for d in "$s"*; do
		[ -d "$d" ] || continue
		c=$(git -C "$d" rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || c=
		[ -z "$c" ] || c=$( (CDPATH= cd -- "$c" 2>/dev/null && pwd -P) || :)
		[ -n "$rcommon" ] && [ "$c" = "$rcommon" ] && continue
		printf '%s\0' "$d"
		# The `x` keeps a name's own trailing newline: command substitution
		# strips every one, and `repo-nl<newline>` then left out the removed
		# lane `repo-nl` too (Codex code pass on #77, D-143). Only pwd's own
		# newline is cut, by the `?`.
		r=$(CDPATH= cd -- "$d" && pwd -P && printf x) && printf '%s\0' "${r%?x}" || :
	done
done >"$work/excl"
excl_json=$(jq -Rsc 'split("\u0000") | map(select(length > 0)) | unique' <"$work/excl")
rf_json=$(awk -F '\t' '$1 == "read-first" { print $2 }' "$work/members" | jq -R . | jq -cs .)
stat_of() { sed -n "s/^$1=//p" "$stats"; }

if [ -d "$claude_projects" ]; then
	# `-mtime -(days+1)`: only a file written in the window can hold a record
	# stamped in it, and every windowed row needs one. Without it a 7-day report
	# parsed every transcript ever written, 3,272 files and 6.2 GB in 369 s, where
	# 999 files and 1.74 GB were modified in the window (#137, D-217). The extra
	# day is slack: find's -mtime is whole days, truncated on BSD and GNU alike
	# (a 162-hour-old file passed `-mtime -7`), and the cutoff above was taken
	# before this find started. What it costs, named: a skill load (K) or a tool
	# call (T) found ONLY in an older file of a session with requests in the
	# window no longer counts for that session (a resumed file carries the
	# copied history, so it is found there too); and `seen` counts the
	# transcripts written in the window, no longer every one on disk.
	find "$claude_projects" -type f -name '*.jsonl' -size +0c -mtime "-$((days + 1))" -print0 2>/dev/null >"$transcripts"
	seen=$(tr -cd '\000' < "$transcripts" | wc -c | tr -d ' ')
	# NO `-n 1`, NO PIPELINE, `-size +0c`, `<= 1` RATHER THAN `== 1`, AND THE FLOOR
	# VERDICT KEYED ON JQ'S OWN STDERR. Five lessons: four measured on one fixture
	# — a handful of transcripts, one holding a line that is not JSON — and the
	# fifth only visible against the real 1448-transcript corpus.
	#
	# `-n 1` was one jq process per transcript, hundreds of them on a working
	# machine. Worse, the old shape was `find … | xargs …`: a transcript jq cannot
	# parse makes xargs exit 123, that is the PIPELINE's status, and `set -e` then
	# killed the whole report — measured, rc=1 with this entire section missing and
	# not one word about why, after the sections above had already printed. One
	# malformed line in one transcript silently deleted the numbers.
	#
	# Batched and un-piped, that failure degrades instead of aborting, but it does
	# cost more: measured on jq 1.7.1, a parse error ABANDONS the rest of that
	# invocation's file list (rc=5, remaining files never opened). The report has
	# to say so when it happens — and the FILE COUNT IS THE WRONG WITNESS for it,
	# wrong in BOTH directions. Refuted by measurement, not by argument:
	#
	#   It misses the loss. The `F` row lands when a file yields its FIRST value,
	#   so every file jq had already opened counts as parsed even if jq then died
	#   partway through the last of them. Measured, three transcripts in find's
	#   order b, c, a with the bad line third inside a: `seen=3 parsed=3`, no note
	#   of any kind, and 4 of the fixture's 5 tool_use records presented as the
	#   whole truth. $jqerr was one line long the entire time and nothing looked
	#   at it.
	#
	#   It invents a loss. A file that yields no first-line value is opened, read
	#   to the end, and still counted unparsed. Measured by dropping one empty
	#   .jsonl into that fixture: `seen=4 parsed=3`, "1 transcript(s) were not
	#   read", "(0 jq error line(s))" — a warning that declares data missing in
	#   the same breath as reporting that jq complained about nothing. Permanent
	#   noise once it starts, which is the failure mode D-012 already rules
	#   against. `-size +0c` drops the empty ones before they are ever counted.
	#
	# So `-s "$jqerr"` — jq's own evidence that it stopped early — decides the
	# FLOOR verdict, and seen/parsed stay what they always were: reported numbers,
	# the ones that distinguish "1200 transcripts, all read" from "1200
	# transcripts, jq opened 40".
	#
	# `<= 1`, NOT `== 1`, and this is the one that says the count could never have
	# been the verdict. input_line_number counts NEWLINES CONSUMED so far, not the
	# line a value sits on, and jq refills from the file 4095 bytes at a time — so
	# when a first line ends exactly on that boundary its closing brace is the
	# last byte of one block and its newline the first byte of the next, and the
	# first value reports 0. Measured on jq 1.7.1, first line sized to the byte:
	# 4094 -> 1, 4095 -> 1, 4096 -> 0, 4097 -> 1, 8191 -> 0.
	#
	# It hides well, which is why it survived the review that found the two above.
	# Whether it costs the file its `F` row depends on the SECOND line too: a
	# 4096-byte first line followed by a ~4095-byte one gives 0, 1, … and the row
	# still lands, while the same first line followed by a SHORT one gives
	# 0, 2, 3, … and `== 1` matches nothing in that file at all. Found by running
	# this report against the real corpus rather than by reading jq: 1447 of 1448,
	# and the odd one out was a 136-line 873 KB subagent transcript with a
	# 4096-byte first line and short lines after it — reported unread forever, on
	# a file jq had read cover to cover, at a rate of about one file in every
	# 4095. `<= 1` restores 1448/1448 and cannot double count: the analysis awk
	# keys the row on the filename.
	#
	# A transcript whose FIRST line is blank or not JSON was once a residual here
	# (its first value came at line 2, so it read as unparsed); since lines are
	# read raw (below, D-169) the `F` row comes from the first line itself,
	# whatever it holds.
	#
	# The `F` row costs one line per file and the analysis awk below ignores it.
	#
	# The prose sections' rows ride the same pass (U request, T tool call, K
	# skill load), only for a record whose cwd is this checkout's; every field
	# is a number, a fixed flag, or a key the awk below matches and never
	# prints (an id, a file name, a skill name). A tool name is printed by the
	# MCP section, so a name that is not one of the server's tools
	# (internal/buddylist/mcp.go's mcpToolTable) is folded into `(other)`: a
	# model-written name is transcript text like any other, and a SHAPE test
	# still passed `mcp__buddylist__<any lowercase words>` (Codex code pass).
	# The window compares at second precision: `…00.500Z` sorts before
	# `…00Z` as a string (Codex code pass).
	#
	# ONE LINE AT A TIME, RAW (D-169). Parsed as a JSON stream, a line that is not
	# JSON was a parse error, and that abandoned the rest of jq's file list (the
	# FLOOR arm's own measurement above). The line that is not JSON is ordinary
	# while a fleet is live: a transcript being written ends mid-line, and a 7-day
	# run during one read 2,534 of 3,024 transcripts and said only FLOOR (the
	# token-overhead report). So jq reads raw lines (-R) and parses each with
	# `try fromjson`: a bad line is one `X` row, counted by kind and never printed,
	# and the next line and the next file are read as before. Raw mode joins an
	# UNTERMINATED last line to the next file's first, which would cost that line
	# and credit the wrong file, so each transcript is followed in the list by
	# $sep, a file holding one newline: a non-empty line jq attributes to $sep is
	# exactly a transcript's unterminated last line: skipped and counted as one
	# when it is not JSON (being written), and credited to its own file when it
	# is a complete record. A torn line at the END of an xargs batch has no $sep
	# after it in that jq, so it is counted `elsewhere`: the kind can be off
	# there, the count cannot.
	# `-n` and `inputs`, not jq's own main loop: measured on jq 1.7.1, after a file
	# it cannot open (an error on stderr, rc=2) the main loop reads ONE more file
	# and stops, raw or not, so an unreadable transcript cost every file after
	# the next; `inputs` reads them all. That error still draws the FLOOR note.
	# Refuted: --seq (a parse failure discards the input up to the next RS, and
	# transcripts have none); one jq per file (`-n 1`, refuted above).
	sep="$work/sep"; printf '\n' >"$sep"
	xargs -0 sh -c 'for f; do printf "%s\0%s\0" "$f" "$0"; done' "$sep" <"$transcripts" >"$work/tlist"
	xargs -0 jq -n -R -r --arg sep "$sep" --arg cutoff "$cutoff_iso" --argjson roots "$roots_json" --argjson sibs "$sibs_json" \
		--argjson excl "$excl_json" --argjson rf "$rf_json" '
			def num: if type == "number" then floor else 0 end;
			def at($r): . == $r or startswith($r + "/");
			def sibling: . as $c | ($c | test("/\\.\\.(/|$)") | not)
				and any($sibs[]; . as $s | $c | startswith($s))
				and (($c | ascii_downcase) as $lc | any($excl[]; ascii_downcase as $x | $lc | at($x)) | not);
			def ours: . as $c | any($roots[]; . as $r | $c | at($r)) or sibling;
			def inwin: type == "string" and .[0:19] >= ($cutoff | .[0:19]);
			def known: IN("chat_send", "chat_read", "chat_status", "chat_ack", "chat_who", "dm", "set_status");
			def path_is($p): type == "string" and (. == $p or endswith("/" + $p));
			def ranged: (.input.offset // null) != null or (.input.limit // null) != null;
			def reads($p): (.name == "Read" and (.input.file_path | path_is($p)))
				or (.name == "Bash" and (.input.command | type == "string" and
					any(splits("[|;&\n]"); test("^\\s*cat\\s") and (contains(" " + $p) or contains("/" + $p)))));
			def whole($p): (.name == "Read" and (ranged | not) and (.input.file_path | path_is($p)))
				or (.name == "Bash" and (.input.command | type == "string" and (test("[|;&<>\\n]") | not) and
					test("^\\s*cat(\\s+\\S+)*\\s+(\\S*/)?" + ($p | gsub("\\."; "\\.")) + "(\\s+\\S+)*\\s*$")));
			def skill: if .name == "Skill" then (.input.skill | strings)
				elif .name == "Read" and (ranged | not) then
					(.input.file_path | strings | capture("(^|/)skills/(?<s>[^/]+)/SKILL\\.md$")? | .s)
				else empty end;
			# The state names the transcript a line belongs to ($fn), so a line jq
			# attributes to $sep is credited to the file it ended: a complete record
			# with no final newline still counts, as it does at an xargs boundary
			# (Codex code pass). The list is strictly <file> $sep <file> $sep, so a
			# $sep line belongs to the last file read UNLESS a $sep already closed
			# that one: then it is a file whose only line had no newline, never read
			# under its own name, and it gets a key of its own (`F`/`U`/`K` key on the
			# name, and none is printed; it names the last file read, so the key
			# stays unique across xargs batches). Its `F` row comes from there too.
			foreach inputs as $l ({fn: null, last: null, closed: true, n: 0};
				if input_filename == $sep then
					(if .closed then .n += 1 | .fn = ("unnamed " + (.n | tostring) + " after " + (.last // "a batch start")) else . end) | .closed = true
				else .fn = input_filename | .last = input_filename | .closed = false end;
				[.fn, $l, input_filename == $sep, input_line_number])
			| . as [$fn, $l, $atsep, $ln]
			| (if (($atsep | not) and $ln <= 1) or ($atsep and ($l | length) > 0) then (["F", $fn] | @tsv) else empty end),
			(if ($l | length) == 0 then empty
			else (try ($l | fromjson | [.]) catch []) as $p
			| if ($p | length) == 0 then (["X", (if $atsep then "end" else "mid" end)] | @tsv) else $p[0] | (
			(if .type=="assistant" then .timestamp as $ts | .message.content[]? |
				select(.type=="tool_use" and ((.name // "")|startswith("mcp__buddylist__")) and ($ts | inwin)) |
				["C",.id,(if (.name | ltrimstr("mcp__buddylist__") | known) then .name else "mcp__buddylist__(other)" end),(.input|tojson|utf8bytelength),
					(if .name=="mcp__buddylist__chat_read" then
						(if (.input.since_last // false) then "since_last"
						 elif (.input.mentions_me // false) or (((.input.mentions // [])|length)>0) then "mentions"
						 elif ((.input.tail // 0)>0) then "tail"
						 elif ((.input.after // 0)>0) then "after" else "bare" end)
					 else "-" end)] | @tsv
			elif .type=="user" then .message.content[]? | select(.type=="tool_result") |
				["R",.tool_use_id,(.content|if type=="string" then utf8bytelength else (tojson|utf8bytelength) end)] | @tsv
			else empty end),
			((.cwd | if type == "string" then . else "" end) as $cwd
			 | if $cwd == "" or ($cwd | ours | not) then empty else
				(.sessionId | if type == "string" then . else "" end) as $sid
				| (if .isSidechain == true then 1 else 0 end) as $sc
				| (.timestamp | inwin) as $in
				| if .type == "assistant" and (.message | type) == "object" and .message.model != "<synthetic>" then
					(if $in and (.message.usage | type) == "object" then
						(.message.usage) as $u
						| ["U", $fn, ((.message.id // .requestId // "") | tostring), $sid, $sc,
							($u.input_tokens | num), ($u.cache_read_input_tokens | num),
							($u.cache_creation_input_tokens | num), ($u.output_tokens | num)] | @tsv
					 else empty end),
					(.message.content[]? | select(type == "object" and .type == "tool_use" and (.id | type) == "string"
						and (.input | type) == "object") | . as $t
						| (["T", $fn, .id, $sid, $sc, (if $in then 1 else 0 end),
							(if any($rf[]; . as $p | $t | reads($p)) then 1 else 0 end),
							(if (.input | tojson | contains("decisions.md")) then 1 else 0 end),
							(if whole("docs/decisions.md") then 1 else 0 end)] | @tsv),
						(skill | ["K", $fn, $sid, $sc, ., $t.id] | @tsv))
				  elif .type == "user" and (.message | type) == "object" then
					((.message.content | strings | capture("<command-name>/?(?<c>[^<]{1,64})</command-name>")? | .c)
					 | ["K", $fn, $sid, $sc, ., "-"] | @tsv),
					(.message.content[]? | select(type == "object" and .type == "tool_result" and .is_error == true
						and (.tool_use_id | type) == "string") | ["E", .tool_use_id] | @tsv)
				  else empty end
			 end)
			) end end)
		' <"$work/tlist" 2>"$jqerr" >"$events" || true
	parsed=$(awk -F '\t' '$1=="F" && !f[$2]++ {n++} END {print n+0}' "$events")

	echo
	echo "Claude Buddy MCP usage"
	printf 'transcripts\tseen=%s\tparsed=%s\n' "$seen" "$parsed"
	# Counts only, and only when there is something to count (D-169).
	awk -F '\t' '$1 == "X" { n++; k[$2]++ } END { if (n) printf "transcript_lines_not_json\tskipped=%d\tunterminated_last_line=%d\telsewhere=%d\t(each skipped alone; every other line read)\n", n, k["end"], k["mid"] }' "$events"
	if [ -s "$jqerr" ]; then
		echo "  NOTE: jq reported an error on at least one transcript (one it could not open, or worse); every number below is a FLOOR."
		# The COUNT of jq's complaints, never their text: a parse error message
		# can quote the bytes it choked on (jq 1.6 appends "while parsing '…'"),
		# and this report promises in its own header to print no transcript
		# content. Re-run jq by hand on a transcript if the reason matters.
		echo "  ($(wc -l < "$jqerr" | tr -d ' ') jq error line(s), not shown: they can quote transcript bytes.)"
	elif [ "$parsed" -lt "$seen" ]; then
		# Not a jq failure — jq said nothing — so this arm reports only what it
		# can actually see: a transcript that yielded no value on its first line.
		# Still a FLOOR, because from here "read and empty" and "opened and
		# skipped" look the same.
		echo "  NOTE: $((seen - parsed)) transcript(s) yielded no first-line value and jq reported nothing; every number below is a FLOOR."
	fi
	awk -F '\t' '
		$1=="C" && !seen[$2]++ {name[$2]=$3; mode[$2]=$5; calls[$3]++; args[$3]+=$4; if($3=="mcp__buddylist__chat_read") reads[$5]++}
		$1=="R" && name[$2]!="" && !rseen[$2]++ {results[name[$2]]++; bytes[name[$2]]+=$3; if(name[$2]=="mcp__buddylist__chat_read") {rresults[mode[$2]]++; rbytes[mode[$2]]+=$3}}
		END {
			for(k in calls) printf "%s\tcalls=%d\targ_bytes=%d\tresult_bytes=%d\tavg_result_bytes=%.1f\n",k,calls[k],args[k],bytes[k],results[k]?bytes[k]/results[k]:0
			for(k in reads) printf "chat_read_mode:%s\tcalls=%d\tresult_bytes=%d\tavg_result_bytes=%.1f\n",k,reads[k],rbytes[k],rresults[k]?rbytes[k]/rresults[k]:0
		}' "$events" | sort

	# The prose sections' numbers, from the U/T/K rows, in file order (jq keeps
	# it, so a load precedes the requests after it). One request is counted
	# once, at its first sight; a tool call likewise, by its id. A skill load
	# counts only for a per-session member's skill name. Only numbers leave.
	: >"$work/prompts"
	LC_ALL=C awk -F '\t' -v members="$work/members" -v prompts="$work/prompts" '
		BEGIN {
			while ((getline l < members) > 0) {
				split(l, f, "\t")
				if (f[1] == "per-session") { n = f[2]; sub(/\/SKILL\.md$/, "", n); sub(/.*\//, "", n); sp[n] = f[2]; sb[n] = f[3] + 0 }
			}
		}
		# A load is a call; its failed result (is_error) retracts it, before
		# any request can follow, unless the file had already loaded that
		# skill (Codex code pass). A slash command has no result to fail.
		$1 == "K" && ($5 in sp) {
			if (!(($2, $5) in ld)) { ld[$2, $5] = 1; lst[$2] = lst[$2] "\t" $5; if ($6 != "-") kid[$6] = $2 "\t" $5 "\t" $3 "\t" $4 }
			if ($4 == 0) ls[$3]++
			next
		}
		$1 == "E" && ($2 in kid) {
			split(kid[$2], e, "\t"); delete kid[$2]; delete ld[e[1], e[2]]
			lst[e[1]] = ""; for (k2 in ld) { split(k2, f2, SUBSEP); if (f2[1] == e[1]) lst[e[1]] = lst[e[1]] "\t" f2[2] }
			if (e[4] == 0 && --ls[e[3]] <= 0) delete ls[e[3]]
			next
		}
		$1 == "U" && $3 != "" && !useen[$3]++ {
			q++; if ($5 == 0) ss[$4] = 1; else sq++
			ti += $6; cr += $7; cw += $8; out += $9
			print $6 + $7 + $8 > prompts
			nl = split(lst[$2], a, "\t"); any = 0
			for (i = 2; i <= nl; i++) { rode[a[i]]++; any = 1 }
			r += any
			next
		}
		$1 == "T" && !tseen[$3]++ {
			if ($6 == 1 && $8 == 1) { dm++; if ($9 == 1) dw++ }
			if ($5 == 0 && ++ord[$4] <= 10 && $7 == 1) ob[$4] = 1
		}
		END {
			for (s in ss) { m++; if (s in ls) nload++; if (s in ob) nobey++ }
			ps = 0
			for (n in rode) ps += int((sb[n] + 3) / 4) * rode[n]
			printf "sessions=%d\nrequests=%d\nsubagent_requests=%d\ncache_read=%.0f\ncache_write=%.0f\ninput=%.0f\noutput=%.0f\n", m, q, sq, cr, cw, ti, out
			printf "loaded=%d\nrode=%d\nobeyed=%d\nps_tokens=%.0f\n", nload, r, nobey, ps
			printf "dec_mentions=%d\ndec_whole=%d\n", dm, dw
		}' "$events" >"$stats"
else
	echo
	echo "Claude Buddy MCP usage: unavailable ($claude_projects not found)"
fi

# Codex passes in the window: every `codex@` from a commit's review receipt
# (`review:` or `Review:`, last in the body, sometimes wrapped) to the body's
# end, over what HEAD reaches. A pass no receipt names is not counted.
if git -C "$root" rev-parse --git-dir >/dev/null 2>&1; then
	passes=$(git -C "$root" log --since="$cutoff_iso" --format='@@@commit%n%B' 2>/dev/null |
		awk '/^@@@commit$/ { on = 0 } tolower($0) ~ /^review:/ { on = 1 } on { n += gsub(/codex@/, "") } END { print n + 0 }')
	passes="passes in window: $passes, from receipts naming codex@"
else
	passes="passes NOT MEASURED: not a git checkout"
fi
q=$(stat_of requests); m=$(stat_of sessions)
if [ -n "$q" ]; then
	ann_ps="loaded in $(stat_of loaded) of $m sessions; rode $(stat_of rode) of $q requests"
	ann_rf="obeyed in $(stat_of obeyed) of $m sessions, by a Read/cat of a listed file in the first 10 tool calls"
else
	ann_ps="loads NOT MEASURED: no transcripts read"
	ann_rf="obedience NOT MEASURED: no transcripts read"
fi

echo
if [ -n "$prose_ok" ]; then
	echo "Fixed prose (docs/prose-budget.tsv)"
	LC_ALL=C awk -F '\t' -v table="$root/docs/prose-budget.tsv" \
		-v a1="" -v a2="$ann_ps" -v a3="$ann_rf" -v a4="$passes" '
		function row(ind, k, b, note,   s, c) {
			s = sprintf("%s%-" (44 - length(ind)) "s bytes=%-8d", ind, k, b)
			# `report` (D-169): the bytes print, no ceiling; read as a number it was 0,
			# and the headroom a division by zero that ended the whole section.
			if (k in rep) s = s " ceiling=report-only"
			else if (k in ceil) {
				c = ceil[k]
				s = s sprintf(" ceiling=%-8d headroom=%d%%", c, int((c - b) * 100 / c))
				if (b > c) s = s " OVER"
			} else s = s " ceiling=none"
			s = s sprintf("  est_tokens=%d", int((b + 3) / 4))
			if (note != "") s = s "  (" note ")"
			print s
		}
		BEGIN {
			while ((getline l < table) > 0) {
				if (l ~ /^#/ || l ~ /^[[:space:]]*$/) continue
				split(l, f, "\t")
				if (f[2] == "report") rep[f[1]] = 1; else ceil[f[1]] = f[2] + 0
			}
		}
		{ cl[NR] = $1; k[NR] = $2; b[NR] = $3; n = NR }
		END {
			split("every-request per-session read-first codex-pass", C, " ")
			ann[1] = a1; ann[2] = a2; ann[3] = a3; ann[4] = a4
			for (i = 1; i <= 4; i++) {
				t = 0
				for (j = 1; j <= n; j++) if (cl[j] == C[i]) t += b[j]
				row("", C[i], t, ann[i])
				for (j = 1; j <= n; j++) {
					if (cl[j] != C[i]) continue
					row("  ", k[j], b[j], (k[j] in first) ? "also in " first[k[j]] ", counted in each" : "")
					if (!(k[j] in first)) first[k[j]] = C[i]
					for (x = 1; x <= n; x++) {
						if (cl[x] != "-" || done[x] || index(k[x], k[j] "#") != 1) continue
						row("    ", k[x], b[x], (k[x] == k[j] "#*") ? "its largest entry: each section of " k[j] " on its own, not added" : "a section: inside " k[j] ", not added"); done[x] = 1
					}
				}
			}
			for (x = 1; x <= n; x++) {
				if (cl[x] != "-" || done[x]) continue
				if (!hdr++) print "in no class (budgeted, not added to any total)"
				if (b[x] == "") print "  " k[x] "  GONE"; else row("  ", k[x], b[x], "")
			}
		}' "$work/members"
else
	echo "Fixed prose: unavailable (no docs/prose-budget.tsv beside this script, or its check could not enumerate)"
fi

echo
if [ -n "$q" ] && [ "$roots_json" != "[]" ]; then
	echo "Context billed (transcripts whose cwd is this checkout, a worktree of it, or a removed sibling named after one, last $days day(s))"
	printf 'sessions=%s  requests=%s  subagent_requests=%s  cache_read=%s  cache_write=%s  input=%s  output=%s\n' \
		"$m" "$q" "$(stat_of subagent_requests)" "$(stat_of cache_read)" "$(stat_of cache_write)" "$(stat_of input)" "$(stat_of output)"
	sort -n "$work/prompts" | awk '{ v[NR] = $1; s += $1 }
		END { if (NR) printf "prompt mean=%.0f p50=%d p90=%d\n", s / NR, v[int((NR * 50 + 99) / 100)], v[int((NR * 90 + 99) / 100)]
			else print "prompt mean=0 p50=0 p90=0" }'
	er=$(awk -F '\t' '$1 == "every-request" { t += $3 } END { print t + 0 }' "$work/members")
	awk -v er="$er" -v q="$q" -v ps="$(stat_of ps_tokens)" -v cr="$(stat_of cache_read)" -v ok="$prose_ok" 'BEGIN {
		printf "est_share_of_cache_reads (estimates: bytes/4 x requests carrying it / cache_read): "
		if (!ok) print "NOT MEASURED: no prose table"
		else if (cr == 0) print "every-request=n/a  per-session=n/a  read-first=NOT MEASURED"
		else printf "every-request=%.1f%%  per-session=%.1f%%  read-first=NOT MEASURED\n", int((er + 3) / 4) * q * 100 / cr, ps * 100 / cr }'
	dm=$(stat_of dec_mentions); dw=$(stat_of dec_whole)
	echo "docs/decisions.md tool calls: mentions=$dm whole_file=$dw ranged_or_search=$((dm - dw))"
elif [ "$roots_json" = "[]" ]; then
	echo "Context billed: unavailable ($root is not a git checkout, so no transcript is this repo's)"
else
	echo "Context billed: unavailable ($claude_projects not found)"
fi

# Codex passes as codex-review.sh RECORDED them (Codex report A3): one row per pass
# that ran or found every slot busy, in the git common dir's codex-passes.tsv, so the
# passes no receipt names (dead, rerun, never committed) are counted too. The rows'
# layout is codex-review.sh's header's. Only aggregates are printed, never a field: a
# row whose fields are not the shapes that script writes (14 tab-separated fields, 18
# with the token split, 20 with the reviewed range, or 21 with the recorded tier, a UTC
# time, numbers where numbers go, a range field an object id, `-` or the writer's
# `other`, the tier a word) counts as malformed and is otherwise skipped,
# so a hand-edited or torn row cannot put text on a line here (invariant 9). The split
# (#155) is summed over the ran passes that carry all four numbers; an older 14-field
# row or a `-` split is counted as missing, never as zero, so `of` says how many passes
# the sums rest on. The range (#191) is only counted: how many ran passes name the tree
# they reviewed, the share a receipt could be tied to; an id itself is never printed.
# The recorded tier (#209) is counted by name, `fast` and `default` (the two the script
# requests) and every other word as `else`, so no field's text is printed.
echo
rec=${common:+$common/codex-passes.tsv}
if [ -z "$rec" ]; then
	echo "Codex passes recorded: unavailable (not a git checkout)"
elif [ ! -f "$rec" ]; then
	echo "Codex passes recorded: none (no codex-passes.tsv in the git common dir yet)"
else
	echo "Codex passes recorded (codex-review.sh's pass record in the git common dir, last $days day(s))"
	LC_ALL=C awk -F '\t' -v cutoff="$cutoff_iso" '
		function num(v) { return v ~ /^[0-9]+$/ }
		function opt(v) { return v == "-" || num(v) }
		function oid(v) { return v ~ /^[0-9a-f]+$/ && (length(v) == 40 || length(v) == 64) }
		function rng(v) { return v == "-" || v == "other" || oid(v) }
		function wrd(v) { return v ~ /^[A-Za-z0-9._+-]+$/ && length(v) <= 64 }
		function pct(a, n, p) { return n ? a[int((n * p + 99) / 100)] : 0 }
		function isort(a, n,   i, j, t) { for (i = 2; i <= n; i++) { t = a[i]; for (j = i - 1; j > 0 && a[j] > t; j--) a[j + 1] = a[j]; a[j + 1] = t } }
		{
			if ((NF != 14 && NF != 18 && NF != 20 && NF != 21) || (NF >= 18 && (!opt($15) || !opt($16) || !opt($17) || !opt($18))) ||
			    (NF >= 20 && (!rng($19) || !rng($20))) || (NF == 21 && !wrd($21)) || $1 !~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z$/ ||
			    !opt($2) || !num($3) || !opt($4) || !opt($9) || !opt($10) || !opt($11) || !opt($12) || !opt($13) ||
			    ($7 != "ok" && $7 != "MISMATCH" && $7 != "-") || $5 == "" || $6 == "" || $8 == "" || $14 == "" ||
			    ($2 != "-" && !num($4))) { bad++; next }
			if ($1 < cutoff) next
			n++
			# NOT RUN is a busy refusal: no codex rc. A codex that itself exited 75 ran.
			if ($2 == "-") { notrun++; next }
			if ($3 == 0) ok++
			else if ($7 == "MISMATCH") mm++
			else nv++
			el[++ne] = $4 + 0
			if (num($11)) { tk[++nt] = $11 + 0; ts += $11 }
			if (num($12)) { cm[++nc] = $12 + 0 }
			if (num($13) && $13 > 0) { rp++; rs += $13 }
			if (NF >= 20 && oid($20)) tr++
			if (NF == 21 && $21 != "-") { rt++; if ($21 == "fast") rf++; else if ($21 == "default") rd++; else re++ }
			if (NF >= 18 && num($15) && num($16) && num($17) && num($18)) { sp++; si += $15; sc += $16; so += $17; sr += $18; fr[++nf] = $15 - $16 }
		}
		END {
			isort(el, ne); isort(tk, nt); isort(cm, nc); isort(fr, nf)
			printf "passes=%d verdict=%d header_mismatch=%d no_verdict=%d not_run=%d malformed_rows=%d\n", n, ok, mm, nv, notrun, bad
			printf "elapsed_s p50=%d p90=%d  tokens sum=%.0f p50=%d  commands p50=%d p90=%d  charter_rereads passes=%d of %d total=%d\n",
				pct(el, ne, 50), pct(el, ne, 90), ts, pct(tk, nt, 50), pct(cm, nc, 50), pct(cm, nc, 90), rp, ne, rs
			printf "token_split passes=%d of %d  input sum=%.0f  cached sum=%.0f (%s of input)  fresh_input sum=%.0f p50=%d  output sum=%.0f  reasoning sum=%.0f\n",
				sp, ne, si, sc, (si > 0 ? sprintf("%.1f%%", 100 * sc / si) : "-"), si - sc, pct(fr, nf, 50), so, sr
			printf "reviewed_tree passes=%d of %d\n", tr, ne
			printf "recorded_tier passes=%d of %d  fast=%d default=%d else=%d\n", rt, ne, rf, rd, re
		}' "$rec"
fi
