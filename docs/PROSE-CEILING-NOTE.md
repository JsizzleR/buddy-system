# Prose ceilings: when raising stops and a fold is owed

Status: a research note, 2026-12-01, for issue #168. **Nothing here is ruled.** The stop
rule is the operator's: section 6 is a PROPOSAL, with the header and check wording it
would take. No table line, check, decision entry or `CLAUDE.md` line changes until the
operator rules.

**Where the figures come from.** One measurement, re-run by the two scripts in the
appendix:
- *Measured over*: every commit on this branch's first-parent history from `3d2bbf0`
  (D-116, 2026-10-28, when `docs/prose-budget.tsv` landed) to `0b9e336` (2026-12-01),
  231 commits, linear. At each commit, in a throwaway `git clone` under a scratchpad,
  THAT commit's own `sh scripts/check-prose-budget.sh --sizes` gave each key's bytes,
  and THAT commit's table gave each ceiling and its `set` column. So a size is what the
  check of the day measured, by its own rules of the day.
- *Re-run*: `sh measure.sh <clone> 3d2bbf0 0b9e336 > sizes.tsv` (about four minutes
  here), then `python3 -I analyze.py sizes.tsv <clone>`, which prints sections E
  (ceiling changes), A, B, C (the three options) and S (the split). Each table below
  names its section. A single ceiling is checked by hand with
  `git show <sha>:docs/prose-budget.tsv | grep '^<key>'`.
- Dates are committer dates in UTC. "Who" is the `set` column of the line at that
  commit. Every raise's `set` column names the operator. That is what was recorded; this
  measurement does not check who actually spoke (Codex pass, finding 4).
- A size in the table's `why` column was written by the lane that set it. It can
  differ from the re-measure: D-165's line says 33,146 and 31,448, but `--sizes` at
  `c3c18b7` gives 33,270 and 31,572. The issue's 33,146 is the `why` column's number.
  The tables below use the re-measure.

## 1. Every raise (section E)

Thirteen raises in 34 days, on nine keys. "Bytes" is the key's size at the raising
commit.

| Date | Commit | Key | From → to | Bytes | Who (`set`) | Since |
|---|---|---|---|---|---|---|
| 10-29 | `9ff1800` | `docs/decisions.md` | 700,416 → 761,856 | 687,561 | operator (D-116) | report-only, D-169 |
| 11-06 | `5a8fff9` | `read-first` | 1,085,440 → 1,196,032 | 1,085,400 | operator (D-116) | report-only, D-169 |
| 11-10 | `7b17cc2` | `per-session` | 90,112 → 94,208 | 90,108 | operator, relayed by orc-17 | lowered next day, D-171 |
| 11-10 | `7b17cc2` | `skills/buddy-fleet/SKILL.md` | 57,344 → 61,440 | 57,318 | operator, relayed by orc-17 | lowered next day, D-171 |
| 11-10 | `7b17cc2` | `docs/decisions.md` | 761,856 → 839,680 | 761,786 | operator, relayed by orc-17 | report-only, D-169 |
| 11-10 | `2689e07` | `docs/USAGE.md` | 188,416 → 192,512 | 189,243 | operator, relayed by orc-17 | report-only, D-169 |
| 11-10 | `c569ce0` | `read-first` | 1,196,032 → 1,212,416 | 1,198,170 | operator, relayed by orc-19 | report-only, D-169 |
| 11-10 | `f98cafc` | `read-first` | 1,212,416 → 1,228,800 | 1,214,455 | operator, relayed by orc-19 | report-only, D-169 |
| 11-11 | `1b0e87f` | `codex-pass` | 114,688 → 118,784 | 114,969 | operator, relayed by orc-19 | still raised |
| 11-12 | `f25e9f7` | `codex-pass` | 118,784 → 131,072 | 118,903 | operator ("okay", D-180) | still raised; 125,304 now |
| 11-30 | `28bc2b0` | `every-request` | 36,864 → 40,960 | 36,503 | operator (orc-16's pane) | still raised; 36,478 now |
| 11-30 | `28bc2b0` | `CLAUDE.md` | 36,864 → 40,960 | 34,410 | operator (orc-16's pane) | still raised; 34,385 now |
| 11-30 | `28bc2b0` | `docs/README.md` | 4,096 → 8,192 | 4,560 | operator (orc-16's pane) | still raised |

Every lower that was not a landing (section E): `CLAUDE.md` 45,056 → 40,960 (`a7e95bd`,
10-28, D-118, at 36,423) and → 36,864 (`c3c18b7`, 11-11, D-165, at 31,572);
`CLAUDE.md#Decisions` 16,384 → 12,288 (`a7e95bd`, at 8,223); `every-request`
45,056 → 40,960 (`f448ad6`, 10-29, D-122, at 35,975) and → 36,864 (`c3c18b7`, at 33,270);
`docs/review-charter.md` 118,784 → 114,688 → 110,592 (`f2137b1`, `a0d819a`, 11-02, at
103,594 and 99,183); `codex-pass` 122,880 → 114,688 (`a0d819a`, at 103,933); `per-session`
94,208 → 81,920 (`c7499b4`, 11-11, D-171, at 73,768); `skills/buddy-fleet/SKILL.md`
65,536 → 57,344 (`f448ad6`, at 49,649) and 61,440 → 45,056 (`c7499b4`, at 38,813);
`skills/buddy/SKILL.md` 28,672 → 20,480 (`d149043`, 11-30, #151, at 18,608). Twelve
lowers. Every lower was a lane's, in the commit that trimmed. Three keys went to
`report` at D-169 (`93c613b`). Ten keys were added after D-116's 17.

What the list shows:
- **Six of the 13 raises were on bytes no request carries.** These are
  `docs/decisions.md` ×2, `read-first` ×3 and `docs/USAGE.md`. D-169 made all six keys
  report-only. Today only the 7 others could recur: `per-session`, the fleet skill,
  `codex-pass` ×2, `every-request`, `CLAUDE.md` and `docs/README.md`.
- **Four raises landed one commit after the text that needed them.** The commit before
  each was already over its ceiling: `ee4e42d`→`2689e07` (USAGE, 189,243 over 188,416),
  `2553ee6`→`c569ce0`, `db84853`→`f98cafc` (read-first) and `310391f`→`1b0e87f`
  (codex-pass, 114,969 over 114,688; `every-request` too, 40,984 over 40,960).
  `fec864f` left the charter 3 bytes over, and the next commit trimmed it. A run's tier
  judges its tip. Whether any check ran on these intermediate trees is not in this
  measurement, which records sizes and ceilings, not check runs. Either way, the raise
  landed after the text, not in the same commit.
- **D-165's give-back was reissued in 19 days.** It lowered `every-request` to 36,864
  on 11-11. On 11-30 the ceiling went back to 40,960, the pre-D-165 value. The bytes
  did not come back: 40,971 the commit before the fold, 33,270 after it (−7,701), and
  36,478 now (+3,208, 42% of the fold).

## 2. `every-request` and `CLAUDE.md` since D-165: index versus rules (section S)

Measured over the 150 commits from `c3c18b7` (D-165, 2026-11-11) to `0b9e336`. Each of the
75 that changed `every-request` is a row of section S, measured against the commit before it. "Index" is `CLAUDE.md#Decisions` as the check
counts it; the script stops if its own section count differs from the check's. It is
split into its `(D-…)` number lists and everything else ("clauses": subject names
and must-obey rules). "CLAUDE.md rest" is every other section: invariants, gotchas,
Commands, style. "Other" is the rest of `every-request`, the skill descriptions.

| Period | Commits | every-request | Index: numbers | Index: clauses | CLAUDE.md rest | Other |
|---|---|---|---|---|---|---|
| 11-11 to 11-17 | 38 | +2,112 | +294 | +1,148 | +275 | +395 |
| 11-18 to 12-01 | 37 | +1,096 | +245 | +487 | +364 | 0 |
| **Total** | 75 | **+3,208** | **+539** | **+1,635** | **+639** | **+395** |

- **About two thirds of the growth is the index (+2,174, 68%).** Most of that is
  clauses (+1,635, 51% of all growth). The numbers themselves cost +539 (17%): 82 more
  distinct D-numbers on index lines (156 → 238), about 6.6 bytes each. The rule
  sections outside the index grew +639 (20%). One new skill description,
  model-router's (`e362853`), grew +395 (12%).
- **The biggest clause additions in the index** (per-commit S rows): the memory slot
  `b7caada` (+288 in the index, +321 outside it: +609 in all), `81d9ae9` (D-228, +236),
  `9c840e9` (D-191, +230), `0bc858c` (D-194, +207), `7d514a2` (D-193, +183) and
  `9b05258` (+147). Six commits made +1,612, half of all growth.
- **Growth stopped once the headroom was small.** After `b7caada` (11-19 05:40Z), 348
  bytes of headroom were left. From there to `0b9e336`, `every-request` went 36,516 →
  36,478 (−38). Decisions kept landing, and each lane paid for its number by trimming
  its own subject's words: most S rows after 11-18 are −1 to −15. Why it held is
  inferred, not measured. Until 11-30 the ceiling itself left no room. After the 11-30
  raise, lanes kept paying under the run briefs' rule (r1201d's common brief: net ≤ 0
  on `CLAUDE.md` and the charter, paid by trimming the lane's own subject). None of the
  4,096 bytes the raise added has been spent as of `0b9e336` (36,503 → 36,478).

## 3. What each option would have triggered (sections A, B, C)

**(a) A hard cap per key, past which a fold is owed before any raise.** Two ways to
set the cap were simulated (section A):

| Cap | Raises that end above it | Raises it allows |
|---|---|---|
| The key's first ceiling (D-116's landing or its creation) | 9 of 13: decisions ×2, read-first ×3, USAGE, per-session, codex-pass 11-12, docs/README | fleet skill 11-10, codex-pass 11-11, **every-request and CLAUDE.md 11-30** |
| A ratchet: the lowest ceiling the key had before | 13 of 13 | none |
| The issue's example, `every-request` ≤ 40,960 | none so far (11-30 lands exactly on it) | the next raise is the first refused |

With the cap at the first ceiling, the raise that opened #168 would have passed:
D-122 and D-165 had lowered `every-request` under its D-116 ceiling of 45,056. **A cap
that does not move down lets a fold's give-back be spent again**, as the 11-30 raise
did. That is acceptable if the cap is the bound that matters. The cost is size times
requests, so the cap bounds the cost and the ceiling below it is only headroom. A
ratchet makes every raise owe a fold first, so it amounts to "no raises".

**(b) Each raise paired with a fold that gives back at least as much within N days.**
"Met" means the key's ceiling came back to or under its pre-raise value within N days
(section B). A bytes-only test (size down by at least the raise) gives the same answers
except where noted. Commits after a raise are taken in commit order, not by timestamp.
On the Codex pass, a timestamp test missed a repayment landed in the same second. The
re-run gave the same output for this history.

| Raise | N = 7 | N = 14 | N = 30 |
|---|---|---|---|
| per-session, fleet skill (11-10) | met (D-171, the next day) | met | met |
| codex-pass ×2 (11-11, 11-12) | missed | missed | not yet known (window open) |
| every-request, CLAUDE.md, docs/README (11-30) | not yet known | not yet known | not yet known |
| decisions ×2, read-first ×3, USAGE (now report-only) | missed (bytes met for read-first ×2, by the 46 KB trim D-169 says bought nothing) | missed | missed or open |

Over the 7 raises still possible today: 2 met, 2 missed, 3 open. Neither "met" was a
fold paired with its raise. D-171 was planned work that landed the next day.

**(c) A growth budget per month, counted from the table's history** (section C;
history is 10-28 to 12-01, so only November is a full month):

| November, per key | Gross raises | Net ceiling change |
|---|---|---|
| `read-first` | 143,360 | (to report) |
| `docs/decisions.md` | 77,824 (and 61,440 in October) | (to report) |
| `codex-pass` | 16,384 | +8,192 |
| `every-request`, `CLAUDE.md` | 4,096 each | 0 (lowered 11-11, raised 11-30) |
| `docs/README.md` | 4,096 | +4,096 |
| `per-session` | 4,096 | −8,192 |
| `skills/buddy-fleet/SKILL.md` | 4,096 | −12,288 |
| `docs/USAGE.md` | 4,096 | (to report) |

- A budget of one formula step (4,096 gross per key per month) is exceeded by
  `read-first`, `decisions.md` and `codex-pass`. It allows the 11-30 raise.
- A net budget of 0 per month is exceeded by `codex-pass` and `docs/README.md`. It
  also allows the 11-30 raise, because the D-165 fold in the same month paid for it.
  That is the same re-spend as an unratcheted cap, counted by the calendar.
- A budget of 0 gross is a ban on raises.

## 4. What enforcing each would cost

- **(a)** needs no history. The check reads a cap and compares it with the ceiling in
  the tree, at the same cost as today's judge (section 6 has the wording). It fires
  only in the commit that raises past the cap, so it blames that commit.
- **(b)** needs the table's history in the check. CI cannot give it as wired: the
  workflow checks out with `actions/checkout@v4` and no `fetch-depth`
  (`.github/workflows/check.yml:24`), which is depth 1. The check would have to report
  CANNOT-ASSESS there, or the workflow would need `fetch-depth: 0`. Worse, it fails on
  the calendar: N days after an unpaid raise, the tier goes red on whatever lane runs
  next. That is the commit gate's "fires on everything" trap (D-116's plan, section 2)
  pointed at an innocent commit. A planted fixture needs a planted git history with
  dates. Committer dates also move on a rebase or restack, which every run does.
- **(c)** needs the same history and the same CI change. It fires at the raising
  commit, so it blames the right one, but its window is counted in committer dates,
  which a restack moves. The cost is about (b)'s, without the time bomb.

## 5. Could an option as worded let a ceiling rise without the operator's word?

- **(a)**: no new permission. A cap only refuses. A raise under it still needs the
  operator's word on the key's line, as today. That word is cooperative, as now: a
  commit that changes only a ceiling back up to its cap passes the comparison, and
  nothing mechanical checks who authorized it (Codex pass).
- **(b)**: yes, if read as a permission. "A raise paired with a fold" could be read as
  "a lane may raise when it folds", and a fold on another key would trade bytes between
  keys. It needs "the operator's word still raises; the give-back is on the same key or
  its class".
- **(c)**: yes, as worded. A monthly budget reads as pre-authorized room a lane could
  spend without asking. It needs "the budget limits the operator's raises; it
  authorizes none".

## 6. Recommendation (PROPOSAL, for the operator to rule)

**Take (a): a cap on each request-riding total and on `CLAUDE.md`, set at today's
ceiling. The cap moves only through a decision entry, and the newest entry naming a
key's cap is the one that holds. It does not ratchet down when a
fold lowers the ceiling.** Lanes keep paying per commit as they do now.

- *Why (a).* It is the only option the history shows biting where the cost is:
  size × requests needs a bound on size, and a cap is that bound. (b) and (c) bound the
  rate of raises, not the size. They need git history on a depth-1 CI clone, and (b)
  goes red on an innocent lane.
- *Why at today's ceiling.* That is the operator's own example for `every-request`
  (40,960). It makes the next raise of any capped key a fold first or a recorded
  decision, never a pane remark alone. That is the stop the issue asks for.
- *Why no ratchet.* A ratchet bans raises (13 of 13 refused). Re-spending a fold's
  give-back up to the cap keeps the cost under the same bound.
- *Why the per-commit rule stays.* `every-request` stayed flat under it for 12 days
  (section 2; the cause is inferred). The cap is the backstop when that rule is waived.
- *Not capped:* `read-first` and the files only it carries (`README.md`,
  `docs/README.md`, `docs/DESIGN.md`). D-169 measured those reads at 7 sessions in 86.
  Raising them stays an operator's word on the key's line, as today.

Proposed caps: `every-request` 40,960, `CLAUDE.md` 40,960, `per-session` 81,920,
`codex-pass` 131,072 (each the current ceiling).

**Proposed header lines for `docs/prose-budget.tsv`** (comment lines, so `cost-report.sh`
and the judge's table parse skip them unchanged):

```
# CAP (#168, D-NNN): a `#cap<TAB>key<TAB>bytes<TAB>D-NNN` line bounds that key's ceiling. A ceiling
# above its cap FAILS; past the cap a fold (as D-165) is owed before any raise. A cap moves only with
# a new decision entry saying "cap <key> <bytes>", on the operator's word; the line cites the NEWEST
# entry naming that key's cap, with its bytes. A lane never edits one. Lowering a ceiling never
# lowers its cap. The four keys below must each have one.
#cap	every-request	40960	D-NNN
#cap	CLAUDE.md	40960	D-NNN
#cap	per-session	81920	D-NNN
#cap	codex-pass	131072	D-NNN
```

**Proposed check, in `check-prose-budget.sh`'s `judge`**, three failures and their
planted cases (the second and third tightened on the Codex pass):
- `FAIL cap <key>`: the key's ceiling is above its cap. It prints the ceiling, the cap
  and the D-number, then "fold first, as D-165; a cap moves only with a decision entry
  naming it". Planted: a ceiling one step over its cap. Control: a ceiling equal to its
  cap passes.
- `FAIL cap-unrecorded <key>`: the cap's D-number has no `## D-NNN` heading in
  `docs/decisions.md`; or that entry does not contain `cap <key> <bytes>`; or a later
  entry names `cap <key>` with other bytes. The newest ruling holds, so a cap cannot
  be put back to a superseded entry's figure by citing it again (Codex pass, finding
  1). Planted: a cap naming a missing entry, one whose entry names another figure, and
  one citing an entry a later entry supersedes.
- `FAIL uncapped <key>`: one of the four keys the check itself lists (`every-request`,
  `CLAUDE.md`, `per-session`, `codex-pass`) has no `#cap` line. The list is the
  check's, not the table's, so respelling a line (`#disabled-cap`) or deleting it
  fails (Codex pass, finding 2). Planted: a class cap removed and the `CLAUDE.md` cap
  respelled.

**What enforcing it costs.** About 30 lines of `sh` in `judge`, plus the planted tree
growing from 18 failures to 24 with the controls asserted. There is one header
paragraph and one decision entry. The `CLAUDE.md` "This file" line gains the number
(about 7 bytes, inside the 4,482 bytes of headroom under 40,960), and charter GIVEN 113
is amended. The tier is lite: a done-check's verdict, not the gate's. It reads no git
history, needs no CI change and adds milliseconds. Its limit is D-005's: a cap line is
as editable as a ceiling, and a lane could write a decision entry as easily as a cap
line. What the check adds is that moving a cap also takes a NEW decision entry with
matching words, visible as a diff at landing. Whether the operator said it stays a
landing-review question, as every raise is today.

**Alternatives, if the operator prefers.** (a) with a ratchet (every raise owes a fold
first: the strictest rule, and 13 of 13 past raises refused). Or no new check, with
the stop rule as prose only: the header paragraph without `#cap` lines, cooperative as
the raise rule is today.

## Appendix: the two scripts

`measure.sh` (run with git's local environment unset, from anywhere; `<clone>` is a
`git clone --no-checkout` of this repository that nothing else uses):

```sh
#!/bin/sh
# measure.sh <clone> <first> <last> > sizes.tsv
# Every commit in <first>^..<last> (first-parent; this history is linear): check out
# the commit in a throwaway clone and run THAT commit's own check-prose-budget.sh
# --sizes, and read THAT commit's docs/prose-budget.tsv. Prints
#   sha  committer-date(UTC)  key  bytes  ceiling  set
# one row per key; bytes is "-" when the commit's --sizes did not print the key.
set -eu
clone=$1 first=$2 last=$3
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR
for sha in $(git -C "$clone" rev-list --reverse --first-parent "$first^..$last"); do
  git -C "$clone" checkout -q --force --detach "$sha"
  d=$(TZ=UTC git -C "$clone" log -1 --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ "$sha")
  ( cd "$clone" && sh scripts/check-prose-budget.sh --sizes 2>/dev/null || true ) |
    awk -F'\t' 'NF>=2{print $1"\t"$2}' > "$clone.sizes"
  grep -v '^#' "$clone/docs/prose-budget.tsv" | awk -F'\t' 'NF>=3{print $1"\t"$2"\t"$3}' > "$clone.table"
  awk -F'\t' -v sha="$sha" -v d="$d" '
    FNR==NR {size[$1]=$2; next}
    {s = ($1 in size) ? size[$1] : "-"; print sha"\t"d"\t"$1"\t"s"\t"$2"\t"$3}
  ' "$clone.sizes" "$clone.table"
done
```

`analyze.py`:

```python
"""analyze.py <sizes.tsv> <repo> — the figures of docs/PROSE-CEILING-NOTE.md.

sizes.tsv is measure.sh's output: sha, date, key, bytes, ceiling, set; one row per
key per commit, oldest commit first. Prints sections E (events), A, B, C, S (split).
"""
import collections, datetime, re, subprocess, sys

rows = [l.rstrip("\n").split("\t") for l in open(sys.argv[1])]
repo = sys.argv[2]
commits = []  # (sha, date) in order
per = collections.OrderedDict()  # sha -> {key: (bytes, ceiling, set)}
for sha, d, key, b, c, s in rows:
    if sha not in per:
        per[sha] = {}
        commits.append((sha, d))
    per[sha][key] = (b, c, s)

END = datetime.datetime.strptime(commits[-1][1], "%Y-%m-%dT%H:%M:%SZ")
def dt(d): return datetime.datetime.strptime(d, "%Y-%m-%dT%H:%M:%SZ")
def num(x):
    try: return int(x)
    except ValueError: return None

# ---- E: every ceiling change, per key -------------------------------------------
events = []  # (key, i, sha, date, kind, frm, to, size_before, size_after, set)
prev = {}
for i, (sha, d) in enumerate(commits):
    for key, (b, c, s) in per[sha].items():
        if key not in prev:
            events.append((key, i, sha, d, "new", None, c, None, b, s))
        elif prev[key][1] != c:
            f, t = num(prev[key][1]), num(c)
            kind = "raise" if (f is not None and t is not None and t > f) else \
                   "lower" if (f is not None and t is not None and t < f) else "form"
            events.append((key, i, sha, d, kind, prev[key][1], c, prev[key][0], b, s))
    for key in prev:
        if key not in per[sha]:
            events.append((key, i, sha, d, "gone", prev[key][1], None, prev[key][0], None, ""))
    prev = per[sha]

print("## E  ceiling changes (key, date, sha, kind, from -> to, bytes before -> after, set)")
for e in sorted(events, key=lambda e: (e[0], e[1])):
    key, i, sha, d, kind, f, t, sb, sa, s = e
    if kind == "new" and i == 0:
        kind = "landed"
    print(f"E\t{key}\t{d[:10]}\t{sha[:7]}\t{kind}\t{f}->{t}\t{sb}->{sa}\t{s}")

raises = [e for e in events if e[4] == "raise"]

def series(key, after=-1):  # [(datetime, bytes, ceiling)] at every commit after index `after`
    out = []
    for sha, d in commits[after + 1:]:
        if key in per[sha]:
            b, c, _ = per[sha][key]
            out.append((dt(d), num(b), num(c)))
    return out

# ---- A: hard cap per key ---------------------------------------------------------
print("\n## A  hard cap: which raises end above the cap")
first = {}
for e in sorted(events, key=lambda e: e[1]):
    if e[0] not in first and num(e[6]) is not None:
        first[e[0]] = num(e[6])
for e in raises:
    key, i, sha, d, kind, f, t, sb, sa, s = e
    lows = [num(x[6]) for x in events if x[0] == key and x[1] < i and num(x[6]) is not None]
    floor = min(lows) if lows else None
    print(f"A\t{key}\t{d[:10]}\t{f}->{t}\tcap=first({first[key]}):{'TRIGGER' if num(t) > first[key] else 'allowed'}"
          f"\tcap=lowest-before({floor}):{'TRIGGER' if num(t) > floor else 'allowed'}")

# ---- B: each raise paired with a fold within N days ------------------------------
print("\n## B  raise paired with a give-back within N days (ceiling back to <= from; bytes down by >= the raise)")
for e in raises:
    key, i, sha, d, kind, f, t, sb, sa, s = e
    f, t, t0 = num(f), num(t), dt(d)
    r = t - f
    ser = series(key, i)  # by commit order, not timestamp: two commits can share a second
    base = num(sa)
    cells = []
    for n in (7, 14, 30):
        win = [x for x in ser if x[0] <= t0 + datetime.timedelta(days=n)]
        ceil_back = any(x[2] is not None and x[2] <= f for x in win)
        bytes_back = base is not None and any(x[1] is not None and x[1] <= base - r for x in win)
        censored = END < t0 + datetime.timedelta(days=n)
        cells.append(f"N={n}:ceiling={'met' if ceil_back else 'MISSED'},bytes={'met' if bytes_back else 'MISSED'}"
                     + ("(censored)" if censored and not ceil_back else ""))
    print(f"B\t{key}\t{d[:10]}\t+{r}\t" + "\t".join(cells))

# ---- C: growth budget per calendar month -----------------------------------------
print("\n## C  per key per calendar month: sum of raises, net ceiling change, bytes first->last commit of month")
months = collections.OrderedDict()
for sha, d in commits:
    months.setdefault(d[:7], []).append(sha)
keys = sorted({k for sha in per for k in per[sha]})
for k in keys:
    for m, shas in months.items():
        ups = sum(num(e[6]) - num(e[5]) for e in raises if e[0] == k and e[3][:7] == m)
        have = [per[s][k] for s in shas if k in per[s]]
        if not have:
            continue
        # ceiling and bytes at the month's start = the last commit before it, if any
        idx = [i for i, (s, d) in enumerate(commits) if s == shas[0]][0]
        before = per[commits[idx - 1][0]].get(k) if idx > 0 else None
        c0 = num(before[1]) if before else None
        b0 = num(before[0]) if before else num(have[0][0])
        c1, b1 = num(have[-1][1]), num(have[-1][0])
        net = (c1 - c0) if (c0 is not None and c1 is not None) else None
        if ups or (net not in (0, None)):
            print(f"C\t{k}\t{m}\traises={ups}\tnet_ceiling={net}\tbytes={b0}->{b1}")

# ---- S: every-request and CLAUDE.md growth since D-165, by commit ----------------
print("\n## S  since D-165 (c3c18b7): per commit, delta of index section / CLAUDE.md rest / other every-request members;"
      " index split into its (D-...) number lists and the rest")
def section(text):
    m = re.search(r"^## Decisions.*?(?=^## |\Z)", text, re.S | re.M)
    return m.group(0) if m else ""
def numbers_bytes(sec):
    return sum(len(x.encode()) for x in re.findall(r"\(D-[0-9][^)]*\)", sec))
start = [i for i, (s, d) in enumerate(commits) if s.startswith("c3c18b7")][0]
tot = collections.Counter()
per_tot = collections.defaultdict(collections.Counter)
last = None
for sha, d in commits[start:]:
    k = per[sha]
    text = subprocess.run(["git", "-C", repo, "show", f"{sha}:CLAUDE.md"], capture_output=True, text=True).stdout
    sec = section(text)
    nb = numbers_bytes(sec)
    cur = dict(er=num(k["every-request"][0]), cm=num(k["CLAUDE.md"][0]), dec=num(k["CLAUDE.md#Decisions"][0]), nums=nb)
    if len(sec.encode()) != cur["dec"]:  # this split must count the section as the check does
        sys.exit(f"section mismatch at {sha}: {len(sec.encode())} != {cur['dec']}")
    if last is not None and cur["er"] != last["er"]:
        dd = cur["dec"] - last["dec"]; dn = cur["nums"] - last["nums"]
        rest = (cur["cm"] - cur["dec"]) - (last["cm"] - last["dec"])
        oth = (cur["er"] - cur["cm"]) - (last["er"] - last["cm"])
        subj = subprocess.run(["git", "-C", repo, "log", "-1", "--format=%s", sha], capture_output=True, text=True).stdout.strip()
        print(f"S\t{d[:10]}\t{sha[:7]}\ter={cur['er']-last['er']:+d}\tindex={dd:+d}(numbers={dn:+d},clauses={dd-dn:+d})"
              f"\tclaude_rest={rest:+d}\tother={oth:+d}\t{subj[:90]}")
        tot.update(er=cur["er"] - last["er"], index=dd, numbers=dn, clauses=dd - dn, rest=rest, other=oth)
        per_tot["to 11-17" if d < "2026-11-18" else "from 11-18"].update(er=cur["er"] - last["er"], index=dd, numbers=dn, clauses=dd - dn, rest=rest, other=oth, commits=1)
    last = cur
print("S-TOTAL\t" + "\t".join(f"{a}={tot[a]:+d}" for a in ("er", "index", "numbers", "clauses", "rest", "other")))
print(f"S-END\tevery-request={last['er']}\tCLAUDE.md={last['cm']}\tindex={last['dec']}\tnumbers={last['nums']}")
for p_, c_ in per_tot.items():
    print(f"S-PERIOD\t{p_}\t" + "\t".join(f"{a}={c_[a]:+d}" for a in ("commits", "er", "index", "numbers", "clauses", "rest", "other")))
```

The D-number counts in section 2 (156 → 238) are re-run by:
`for r in c3c18b7 0b9e336; do git show $r:CLAUDE.md | awk '/^## Decisions/{on=1} on&&/^## /&&!/^## Decisions/{on=0} on' | grep -oE 'D-[0-9]+' | sort -u | wc -l; done`
