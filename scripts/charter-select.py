#!/usr/bin/env python3
"""charter-select.py: which core GIVENs a named CODEX_DIFF brings in full (D-250, #171).

WHY. docs/review-charter.md rides every Codex pass and is about a third of a pass's
uncached input (#155's token split): it is never cached on a pass's first request.
D-128, D-147 and D-158 moved whole GIVENs to part files; the core's ~140 GIVENs still
rode whole whatever the diff touched. With CODEX_DIFF named, codex-review.sh now sends
each core GIVEN in full only when the diff is in one of its areas
(scripts/charter-areas.tsv) and every other one as a ONE-LINE stub cut from its own
words: its number, its lead bold rule, its other bold rules and `Do not`/`Never`
sentences (the fences), and every D-number its full text names. The GIVENs' text is
never rewritten: a stub is a selection of it, and a pass that stubs nothing sends the
charter byte for byte.

FAILS OPEN, to more context and never less. Every GIVEN rides in full when: a changed
path is in no area and under no fallback (a new directory is reviewed against the whole
charter until the table names it); the GIVEN has no table row; its row names `all` or an
area no row defines; a changed line of the charter falls inside it (an edited GIVEN is
judged against its own full text); a changed line anywhere names one of its D-numbers (a
decision being amended brings the GIVENs that cite it). Any fault here (a table that does
not parse, a charter with no GIVEN section, git failing on the content read) exits 2 with
one stderr line, and codex-review.sh then sends the whole charter: the path read that
named the diff already succeeded there, so the diff is readable and only this selection
is lost. An unreadable CODEX_DIFF never gets here: D-158 refuses it first.

Rejected: rewriting the charter into a core and a per-area part file (D-128's shape):
140 GIVENs would move, every stub would be hand-kept, and an area is a property of a
diff, not of a file; a stub with its own hand-written text column in the table (a
second copy of each rule to drift); areas by GIVEN-number range (D-128 rule 1's reason:
neighbours rest on different code); README/USAGE/CLAUDE.md as code areas (D-158 rule 4:
they would bring everything on most passes; their changed lines' D-numbers do instead).

Usage (paths files are NUL-separated, as `git diff --name-only -z` writes them):
  charter-select.py select <charter> <areas> <paths-file> <rev>   selected charter on stdout
  charter-select.py measure <charter> <areas> [<n> [<rev>]]        bytes over the last n receipts
  charter-select.py check <charter> <areas>                        the table against the charter
Reads git only (diff, log); launches no codex. Run it with python3 -I.
"""

import fnmatch
import re
import subprocess
import sys

SECTION = "## Settled decisions (GIVENs)"
GIVEN_RE = re.compile(r"^(\d+[a-z]?)\. ")
DNUM_RE = re.compile(r"\bD-\d{3}\b")
BOLD_RE = re.compile(r"\*\*(.+?)\*\*")
SENT_SPLIT = re.compile(r"(?<=[.!?])\s+(?=[A-Z*`(\"])")
FENCE_START = re.compile(r"^(\*\*)?(Do not|Never|Not |No |NO |There is (no|NO) |There are no |Nothing |None )")
# A fence whose object is a pronoun ("Do not propose them") keeps the sentence before it,
# the one that names what "them" is (GIVEN 5's glob scopes).
FENCE_PRONOUN = re.compile(r"^(\*\*)?(Do not|Never)( \w+)? (them|it|this|that|these|those|either|both|so)\b")
STUB_MARK = "(stub)"
NOTE = ("{k} GIVENs below end `(stub)`: the diff this pass reviews (CODEX_DIFF) is in none "
        "of their areas (D-250), so each is cut to its rule, its bold rules, its `Do not` "
        "fences and its D-numbers, which bind as written. If a finding needs a stubbed "
        "GIVEN's detail, say so; do not re-derive it.")
GIT = ["git", "-c", "diff.relative=false", "-c", "core.fsmonitor=false", "-c", "color.ui=false"]
DIFF_FLAGS = ["--no-color", "--text", "--no-renames", "--no-ext-diff", "--no-textconv"]


class Fault(Exception):
    """A reason the selection cannot be made; the caller sends the whole charter."""


def read_table(path):
    areas, also, fallback, given = {}, {}, [], {}
    try:
        with open(path, encoding="utf-8") as f:
            lines = f.read().split("\n")
    except OSError as e:
        raise Fault("cannot read the area table: %s" % e.strerror)
    for i, line in enumerate(lines, 1):
        if not line or line.startswith("#"):
            continue
        f = line.split("\t")
        kind = f[0]
        if kind in ("area", "also") and len(f) >= 3 and f[1] and all(f[2:]):
            (areas if kind == "area" else also).setdefault(f[1], []).extend(f[2:])
        elif kind == "fallback" and len(f) >= 3 and f[1] and all(f[2:]):
            fallback.append((i, f[1], f[2:]))
        elif kind == "given" and len(f) >= 3 and GIVEN_RE.match(f[1] + ". "):
            names = [x for x in f[2:] if not x.startswith("#")]
            if not names or not all(names) or f[1] in given:
                raise Fault("area table line %d: a given row needs one area and one row per GIVEN" % i)
            given[f[1]] = names
        else:
            raise Fault("area table line %d does not parse" % i)
    # A fallback into an area no row defines would put a path in an area no GIVEN can
    # name, stubbing what it should bring (Codex code pass): a fault, so all rides whole.
    for i, _, names in fallback:
        for a in names:
            if a not in areas and a not in also and a != "all":
                raise Fault("area table line %d: fallback into %r, which no row defines" % (i, a))
    return areas, also, [(p, n) for _, p, n in fallback], given


def path_areas(path, areas, also, fallback):
    """The areas one changed path is in; None means it is in none (send everything)."""
    hit = {a for a, pats in areas.items() if any(fnmatch.fnmatchcase(path, p) for p in pats)}
    if not hit:
        for pat, names in fallback:
            if fnmatch.fnmatchcase(path, pat):
                hit.update(names)
    if not hit:
        return None
    hit.update(a for a, pats in also.items() if any(fnmatch.fnmatchcase(path, p) for p in pats))
    return hit


def split_charter(text):
    """(head, pre, [(number, block)], tail): the parts hold every byte, so joining them
    back gives the file exactly; pre is the section's lines before its first GIVEN."""
    lines = text.split("\n")
    try:
        start = lines.index(SECTION) + 1
    except ValueError:
        raise Fault("the charter has no %r section" % SECTION)
    end = next((i for i in range(start, len(lines)) if lines[i].startswith("## ")), len(lines))
    head, body, tail = lines[:start], lines[start:end], lines[end:]
    blocks, cur = [], None
    pre = []
    for line in body:
        m = GIVEN_RE.match(line)
        if m:
            cur = [m.group(1), [line]]
            blocks.append(cur)
        elif cur is None:
            pre.append(line)
        else:
            cur[1].append(line)
    if not blocks:
        raise Fault("the charter's GIVEN section parses to no GIVEN")
    return head, pre, [(n, ls) for n, ls in blocks], tail


def stub_of(num, lines):
    """One line from the GIVEN's own words, or None when it would not be shorter."""
    body = [l for l in lines if l.strip()]
    text = re.sub(r"\s+", " ", " ".join(l.strip() for l in body)).strip()
    rest = text[len(num) + 2:]
    if rest.startswith("**"):
        e = rest.find("**", 2)
        lead = rest[: e + 2] if e > 0 else rest
    else:
        lead = SENT_SPLIT.split(rest, 1)[0]
    after = rest[len(lead):]
    picked = []  # (position, text)
    sents = SENT_SPLIT.split(after)
    for i, s in enumerate(sents):
        if FENCE_START.match(s.strip()):
            if i and FENCE_PRONOUN.match(s.strip()):
                s = sents[i - 1] + " " + s
            picked.append((after.find(s), s.strip()))
    for m in BOLD_RE.finditer(after):
        span = m.group(0)
        if not any(span in t for _, t in picked):
            picked.append((m.start(), span))
    picked.sort()
    parts = [num + ".", lead] + [t for _, t in picked]
    have = " ".join(parts)
    ds = [d for d in dict.fromkeys(DNUM_RE.findall(text)) if d not in have]
    if ds:
        parts.append("(" + ", ".join(ds) + ")")
    parts.append(STUB_MARK)
    stub = " ".join(parts)
    return stub if len(stub) < len("\n".join(body)) else None


def git_out(args):
    try:
        r = subprocess.run(GIT + args, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    except OSError as e:
        raise Fault("cannot run git: %s" % e.strerror)
    if r.returncode != 0:
        raise Fault("git %s exited %d" % (args[0], r.returncode))
    return r.stdout.decode("utf-8", "replace")


def diff_content(rev, untracked=True):
    """(D-numbers on any changed line, GIVEN numbers a charter change falls inside)."""
    revs = rev.split("..", 1) if ".." in rev else [rev]
    if any(r.startswith("-") for r in revs):
        raise Fault("a revision starting with '-'")
    dnums = set()
    # A file's header (`diff --git` to its first `@@`) is skipped by state, not by prefix:
    # an added line `++ D-090` reads `+++ D-090` in the diff and is content (Codex).
    inhunk = False
    for line in git_out(["diff", "-U0"] + DIFF_FLAGS + [rev, "--"]).split("\n"):
        if line.startswith("diff --git "):
            inhunk = False
        elif line.startswith("@@"):
            inhunk = True
        elif inhunk and line[:1] in "+-":
            dnums.update(DNUM_RE.findall(line))
    # Untracked files are in the paths (D-158: they only add), so their text is changed
    # lines too; read whole, up to 1 MiB each. Not for `measure`: a past commit's diff has
    # no untracked files, and this worktree's are not its.
    top = git_out(["rev-parse", "--show-toplevel"]).rstrip("\n") if untracked else ""
    for p in (git_out(["ls-files", "-z", "--others", "--exclude-standard", "--full-name", "--", top]).split("\0") if untracked else []):
        if p:
            try:
                with open(top + "/" + p, "rb") as f:
                    dnums.update(DNUM_RE.findall(f.read(1 << 20).decode("utf-8", "replace")))
            except OSError:
                raise Fault("cannot read the untracked file %r" % p)
    touched, cur, seen = set(), None, False
    for line in git_out(["diff", "-U99999999"] + DIFF_FLAGS + [rev, "--", ":/docs/review-charter.md"]).split("\n"):
        if line.startswith("@@"):
            seen = True
            continue
        if not seen or not line or line[0] not in " +-":
            continue
        content = line[1:]
        m = GIVEN_RE.match(content)
        if m:
            cur = m.group(1)
        elif content.startswith("## "):
            cur = None
        if line[0] in "+-" and cur:
            touched.add(cur)
    return dnums, touched


def select(charter_text, table, paths, rev, untracked=True):
    """(selected text, summary): every GIVEN in full unless all of the rules say stub."""
    areas, also, fallback, given = table
    head, pre, blocks, tail = split_charter(charter_text)
    hit, everything = set(), None
    for p in paths:
        a = path_areas(p, areas, also, fallback)
        if a is None:
            everything = p
            break
        hit |= a
    # `all` counts as defined, so it rides by its own rule, not the undefined-area one
    # (a mutant dropping the `all` rule was equivalent while both held it).
    defined = set(areas) | set(also) | {"all"}
    dnums, touched = (set(), set()) if everything is not None else diff_content(rev, untracked)
    out, stubs = [], 0
    for num, lines in blocks:
        names = given.get(num)
        full = (everything is not None or names is None or "all" in names
                or any(n not in defined for n in names) or hit.intersection(names)
                or num in touched or dnums.intersection(DNUM_RE.findall("\n".join(lines))))
        s = None if full else stub_of(num, lines)
        if s is None:
            out.extend(lines)
            continue
        stubs += 1
        trail = len(lines) - len("\n".join(lines).rstrip("\n").split("\n"))
        out.append(s)
        out.extend([""] * trail)
    if stubs:
        pre = pre + [NOTE.format(k=stubs), ""]
    text = "\n".join(head + pre + out + tail)
    if everything is not None:
        why = "path %r is in no area: every GIVEN in full" % everything
    else:
        why = "areas: %s" % (" ".join(sorted(hit)) or "none")
    return text, "%d of %d core GIVENs in full, %d stubbed; %s" % (len(blocks) - stubs, len(blocks), stubs, why)


def read(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read()
    except OSError as e:
        raise Fault("cannot read %s: %s" % (path, e.strerror))


def cmd_select(charter, table_path, paths_file, rev):
    text = read(charter)
    try:
        with open(paths_file, "rb") as f:
            raw = f.read().decode("utf-8", "surrogateescape")
    except OSError as e:
        raise Fault("cannot read the paths file: %s" % e.strerror)
    # A name with a newline was split by the shell's read in codex-review.sh; here the
    # NUL list is whole, so no fragment can match an area it is not in.
    paths = [p for p in raw.split("\0") if p]
    sel, summary = select(text, read_table(table_path), paths, rev)
    sys.stdout.write(sel)
    sys.stderr.write("codex-review: %s (D-250)\n" % summary)


def cmd_measure(charter, table_path, n, rev):
    text = read(charter)
    table = read_table(table_path)
    shas = git_out(["log", "-E", "--format=%H", "--grep=^review: (chore|lite|full)", "-n", str(n), rev, "--"]).split()
    full_b = len(text.encode("utf-8"))
    rows, total = [], 0
    for sha in shas:
        rng = "%s^..%s" % (sha, sha)
        paths = [p for p in git_out(["diff", "--name-only", "-z", "--no-renames", rng, "--"]).split("\0") if p]
        sel, summary = select(text, table, paths, rng, untracked=False)
        b = len(sel.encode("utf-8"))
        total += full_b - b
        rows.append((sha[:7], len(paths), b, full_b - b, summary.split(";")[0]))
    print("commit\tpaths\tcore_bytes\tsaved\tgivens")
    for r in rows:
        print("%s\t%d\t%d\t%d\t%s" % r)
    saved = sorted(r[3] for r in rows)
    if rows:
        med = saved[len(saved) // 2] if len(saved) % 2 else (saved[len(saved) // 2 - 1] + saved[len(saved) // 2]) // 2
        print("receipts=%d core_full=%d mean_saved=%d median_saved=%d min=%d max=%d total=%d"
              % (len(rows), full_b, total // len(rows), med, saved[0], saved[-1], total))


def cmd_check(charter, table_path):
    """Every table row names a GIVEN the charter has and only defined areas; prints the
    GIVENs with no row (they ride in full, which is allowed and counted)."""
    areas, also, fallback, given = read_table(table_path)
    _, _, blocks, _ = split_charter(read(charter))
    nums = [n for n, _ in blocks]
    defined = set(areas) | set(also) | {"all"}
    bad = 0
    for n, names in given.items():
        if n not in nums:
            print("charter-select: table row for GIVEN %s, which the charter does not have" % n)
            bad += 1
        for a in names:
            if a not in defined:
                print("charter-select: GIVEN %s names area %r, which no row defines" % (n, a))
                bad += 1
    for pat, names in fallback:
        for a in names:
            if a not in defined:
                print("charter-select: fallback %s names area %r, which no row defines" % (pat, a))
                bad += 1
    untabled = [n for n in nums if n not in given]
    print("charter-select: %d GIVENs, %d tabled, %d with no row (in full): %s"
          % (len(nums), len(nums) - len(untabled), len(untabled), " ".join(untabled) or "none"))
    return 1 if bad else 0


def main(argv):
    try:
        if len(argv) == 5 and argv[0] == "select":
            cmd_select(*argv[1:])
            return 0
        if 3 <= len(argv) <= 5 and argv[0] == "measure" and (len(argv) < 4 or argv[3].isdigit()):
            cmd_measure(argv[1], argv[2], int(argv[3]) if len(argv) > 3 else 20, argv[4] if len(argv) > 4 else "HEAD")
            return 0
        if len(argv) == 3 and argv[0] == "check":
            return cmd_check(*argv[1:])
    except Fault as e:
        sys.stderr.write("charter-select: %s\n" % e)
        return 2
    sys.stderr.write((__doc__ or "").split("Usage", 1)[-1].split("Reads git", 1)[0])
    sys.stderr.write("refused: usage\n")
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
