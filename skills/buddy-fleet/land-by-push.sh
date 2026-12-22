#!/bin/sh
# land-by-push.sh: land one run with ONE tier, the pre-push hook's (D-295).
#
#   sh land-by-push.sh <integration worktree> <commit>
#
# For a repository whose pre-push hook runs the whole shared tier on the pushed
# commit, and whose operator allowed this order. Read land-by-push.md beside
# this file first: when to use it, and what to do at each stop.
#
# WHY. The old order ran the tier twice for one commit: in the integration
# tree, then again in the hook. On one repository at least 32 of 36 pushes
# re-tested a commit already green and found no fault, and the second run was
# about 45 of the 113 minutes from the first READY to installed. The hook's is
# the stricter of the two (a clean copy of the exact commit), so it is kept.
#
# WHAT THE ORDER COSTS, and so what is checked. The push now comes BEFORE local
# main moves, so everything that can refuse is asked before the tier starts,
# and what can still go wrong after the push is named, never repaired: this
# script does not retry, reset, stash, force or skip the hook.
#
# THE HOOK IS THE ONLY TEST, so it is not taken on trust:
#   - it exists, is executable and, where it is a file of this repository, is
#     the commit's own copy. An absolute core.hooksPath runs the MAIN checkout's,
#     so a run that changes the hook's directory would be judged by the old
#     hook: refused, and landed the old way;
#   - no variable that skips or replaces its tier is set;
#   - after the push, its own last verdict line in the push's output must be
#     `pre-push: hermetic gate GREEN`, word for word. git push exits 1 for a
#     red tier and for a lost connection alike, and exits 0 for a hook that
#     tested nothing.
#
# Exit: 0 done; 2 refused before the push; 1 the hook did not pass, nothing
# pushed; 3 the transfer failed, or cannot be told; 4 pushed, not landed;
# 5 pushed and landed, not installed. The LAST line says which, always: a job
# gone without one is a failed run (D-131).
set -u

say() { printf 'land-by-push: %s\n' "$*"; }
load() {
	printf '%s on %s CPUs' "$(LC_ALL=C uptime | sed 's/.*load average[s]*: *//')" \
		"$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo '?')"
}
ci=
# finish <exit> <the last line>: the load and a CI verdict that is not green
# are said again here, because the end is what the coordinator reads.
finish() {
	say "load at the end: $(load)"
	case $ci in "" | success*) ;; *) say "CI on main, as read at the start: $ci" ;; esac
	say "$2"
	exit "$1"
}
refuse() { finish 2 "REFUSED: $*. Nothing was tested, pushed or landed."; }

[ $# -eq 2 ] || { echo "usage: sh land-by-push.sh <integration worktree> <commit>" >&2; refuse "it takes an integration worktree and a commit"; }

# Git's local environment would aim every -C below at another repository (D-057).
for v in $(git rev-parse --local-env-vars 2>/dev/null); do unset "$v"; done

say "pid $$; load at the start: $(load)"
tree=$(CDPATH= cd -- "$1" 2>/dev/null && git rev-parse --show-toplevel 2>/dev/null) && [ -n "$tree" ] ||
	refuse "$1 is not a git worktree"
sha=$(git -C "$tree" rev-parse -q --verify "$2^{commit}") || refuse "$2 names no commit in $tree"
main=$(git -C "$tree" worktree list --porcelain | sed -n '1s/^worktree //p')
main=$(git -C "$main" rev-parse --show-toplevel 2>/dev/null) && [ -n "$main" ] || refuse "the main checkout cannot be found from $tree"

# The last CI verdict: printed, never a stop. Red runs once sat unseen for
# hours while more runs were pushed. perl's alarm, because macOS has no
# timeout(1) and a hung read must not hold the landing.
ci=$(cd "$tree" && perl -e 'alarm 60; exec @ARGV or exit 127' gh run list --branch main --event push --limit 10 \
	--json status,conclusion,headSha,createdAt,workflowName \
	--jq '([.[] | select(.status == "completed")][0] | if . then "\(.conclusion) at \(.headSha[0:9]) (\(.workflowName), started \(.createdAt))" else "no finished run" end) + ([.[] | select(.status != "completed")] | if length > 0 then "; \(length) not finished" else "" end)' \
	2>/dev/null </dev/null) && [ -n "$ci" ] || ci="not read (gh gave no answer)"
say "CI on main: $ci"

# ---- before the tier: everything that can refuse
[ -z "${BUDDY_PREPUSH_SKIP:-}${BUDDY_PREPUSH_CHECK:-}" ] ||
	refuse "BUDDY_PREPUSH_SKIP or BUDDY_PREPUSH_CHECK is set, so the hook would not run the tier"
! [ "$tree" -ef "$main" ] || refuse "$tree is the main checkout, not an integration worktree"
[ "$(git -C "$tree" rev-parse HEAD)" = "$sha" ] || refuse "$tree is at $(git -C "$tree" rev-parse HEAD), not at $sha"
dirty=$(git -C "$tree" status --porcelain --untracked-files=normal) || refuse "git status failed in $tree"
[ -z "$dirty" ] || { printf '%s\n' "$dirty"; refuse "$tree is not clean (above)"; }

on_main() { [ "$(git -C "$main" symbolic-ref -q HEAD)" = refs/heads/main ]; }
fetch() { git -C "$tree" fetch -q origin +refs/heads/main:refs/remotes/origin/main </dev/null; }
at() { git -C "$tree" rev-parse -q --verify "$1^{commit}"; }
under() { git -C "$tree" merge-base --is-ancestor "$1" "$sha"; }
arrived() { git -C "$tree" merge-base --is-ancestor "$sha" $O; }
O=refs/remotes/origin/main
M=refs/heads/main

on_main || refuse "the main checkout $main is not on branch main"
fetch || refuse "origin's main could not be fetched"
[ "$(at $O)" != "$sha" ] || refuse "origin/main is already $sha, so a push would test nothing; what is left is by hand (land-by-push.md)"
[ "$(at $M)" != "$sha" ] || refuse "local main is already $sha: that is the old order, so push it the old way"
# One push URL: with two, the first repository can take the commit and the
# second's hook run still go red, so no verdict line would speak for both.
[ "$(git -C "$tree" remote get-url --push --all origin | wc -l | tr -d ' ')" = 1 ] || refuse "origin has more than one push URL"
under $O || refuse "origin/main ($(at $O)) is not an ancestor of $sha"
under $M || refuse "local main ($(at $M)) is not an ancestor of $sha"

# The hook git will run for a push from this tree, and the commit's own copy.
hook=$(cd "$tree" && git rev-parse --git-path hooks/pre-push)
case $hook in /*) ;; *) hook=$tree/$hook ;; esac
[ -f "$hook" ] && [ -x "$hook" ] || refuse "there is no executable pre-push hook at $hook, so a push would test nothing"
grep -q 'pre-push: hermetic gate GREEN' "$hook" || refuse "$hook prints no 'pre-push: hermetic gate GREEN' line, so a push could not show that its tier passed"
hdir=$(CDPATH= cd -- "$(dirname -- "$hook")" && pwd -P)
# A hook in any checkout of this repository is a tracked file a run can change;
# one in .git/hooks has no work tree and one elsewhere is not the run's. By
# inode, not by spelling: a path has several on a case-insensitive volume, and
# a mismatch here would drop the check without a word.
common() { git -C "$1" rev-parse --path-format=absolute --git-common-dir 2>/dev/null; }
if [ "$(git -C "$hdir" rev-parse --is-inside-work-tree 2>/dev/null)" = true ] && [ "$(common "$hdir")" -ef "$(common "$tree")" ]; then
	rel=$(git -C "$hdir" rev-parse --show-prefix)
	# The directory, not the one file: what the hook reads before its tier
	# would sit beside it, and a deleted hook is a change too.
	git -C "$tree" diff --quiet --no-ext-diff $M "$sha" -- "./$rel" ||
		refuse "this run changes $rel, where the hook that would judge it is kept: land this run the old way"
	git -C "$tree" show "$sha:${rel}pre-push" 2>/dev/null | cmp -s - "$hook" ||
		refuse "$hook differs from the commit's ${rel}pre-push, so it is not the hook this repository ships"
fi

# Would the fast-forward be refused by what lies in the main checkout? Git's own
# answer, without writing; asked now because after the tier it costs a stop.
# git status first: a stale stat in the index reads as a change.
git -C "$main" status >/dev/null 2>&1
git -C "$main" read-tree -n -m -u $M "$sha" ||
	refuse "the main checkout $main holds uncommitted work where $sha writes (above)"

# ---- the push, whose hook is the tier
dir=$(mktemp -d "${TMPDIR:-/tmp}/land-by-push.XXXXXX") || refuse "no temporary directory could be made"
log=$dir/push.log
say "$sha carries these commits origin/main lacks:"
git -C "$tree" --no-pager log --oneline --no-decorate "$O..$sha"
say "pushing it to origin main; the hook's run is the tier; its output: $log"
git -C "$tree" push --no-follow-tags origin "$sha:$M" >"$log" 2>&1 </dev/null
rc=$?
# The LAST verdict line is the hook's own: a red tier can print another hook
# run's GREEN on its way (the check that drives the hook does), and git prefixes
# what the server says with "remote: ".
verdict=$(LC_ALL=C grep -E '^pre-push: (hermetic gate GREEN|BLOCKED)' "$log" | tail -1)
case $verdict in "pre-push: hermetic gate GREEN"*) green=1 ;; *) green= ;; esac
# What is left, as ONE command to copy: it checks what the steps below check.
q="'$(printf '%s' "$main" | sed "s/'/'\\\\''/g")'"
by_hand="[ \"\$(git -C $q symbolic-ref HEAD)\" = refs/heads/main ] && git -C $q merge --ff-only --no-autostash --no-overwrite-ignore $sha && [ \"\$(git -C $q rev-parse main)\" = $sha ] && (cd $q && sh scripts/install.sh)"

if [ $rc -ne 0 ] && [ -z "$green" ]; then
	LC_ALL=C grep -nE 'FAIL|panic: |timed out|^pre-push: ' "$log" | tail -20
	say "the end of $log:"
	tail -15 "$log"
	[ -z "$verdict" ] || finish 1 "HOOK RED: the pre-push hook refused $sha (above). Nothing was pushed, nothing landed."
	# A hook that said nothing may have let the push through, so "nothing was
	# pushed" is asked of origin, not inferred from the exit status.
	fetch || finish 3 "TRANSFER UNKNOWN: git push exited $rc, the hook gave no verdict (above), and origin could not be read back. Not landed. Read git ls-remote origin main before a rerun: if it is $sha, it is there UNTESTED."
	arrived || finish 1 "NO TIER: the push failed and the hook gave no verdict (above). Nothing was pushed, nothing landed."
elif [ $rc -ne 0 ]; then
	tail -3 "$log"
	# A connection lost after the server took the ref also exits non-zero, so
	# origin is asked before a green tier is called wasted.
	fetch || finish 3 "TRANSFER FAILED: the hook was GREEN on $sha, git push exited $rc, and origin could not be read back. Not landed. Read origin's main (git ls-remote origin main) before anything else: if it is $sha, finish by hand: $by_hand ; if not, a retry runs the whole tier again."
	arrived || finish 3 "TRANSFER FAILED: the hook was GREEN on $sha, but git push exited $rc and origin/main is $(at $O). Not landed. A retry runs the whole tier again, so settle why it failed first ($log)."
	say "git push exited $rc, yet origin/main holds $sha: it arrived"
else
	tail -3 "$log"
fi

# ---- pushed; now local main
[ -n "$green" ] || finish 4 "PUSHED UNTESTED, NOT LANDED: git push exited $rc with no GREEN from the hook. Origin holds $sha. Run the tier in $tree now; red, tell the operator; green, finish by hand: $by_hand"
fetch || finish 4 "PUSHED, NOT LANDED: the push succeeded, but origin could not be read back. Check that git ls-remote origin main says $sha, then finish by hand: $by_hand"
[ "$(at $O)" = "$sha" ] || finish 4 "PUSHED, NOT LANDED: origin/main is now $(at $O), not $sha: somebody pushed after this run, or origin pushes elsewhere than it fetches. Find out which before moving local main."
moved() { finish 4 "PUSHED, NOT LANDED: origin/main is $sha, but local main moved to $(at $M) meanwhile. Do not reset it, push it or install. git log $sha..main lists what origin lacks: its owner rides the next run on top of $sha, and the operator says when local main is moved off it."; }
switched() { finish 4 "PUSHED, NOT LANDED: origin/main is $sha, but the main checkout $main is no longer on branch main. Once whoever switched it has put it back: $by_hand"; }
on_main || switched
under $M || moved
# --no-autostash: merge.autoStash would stash and re-apply a peer's files.
# --no-overwrite-ignore: by default merge writes over an ignored file.
git -C "$main" merge --ff-only --no-autostash --no-overwrite-ignore "$sha" ||
	finish 4 "PUSHED, NOT LANDED: origin/main is $sha, but git would not fast-forward the main checkout $main (above), as when it is dirty where the commit writes. Have the files' owner commit or move them, never stash or discard them yourself, then: $by_hand"
[ "$(at $M)" = "$sha" ] || moved
on_main || switched
say "local main is $sha"

# ---- install
# Whether there is one is the commit's to say, and the one run is the commit's:
# the fast-forward leaves a peer's edit of an unchanged file in place.
git -C "$main" cat-file -e "$sha:scripts/install.sh" 2>/dev/null || finish 0 "DONE: $sha is pushed and landed; this repository has no scripts/install.sh, so nothing was installed."
git -C "$main" show "$sha:scripts/install.sh" | cmp -s - "$main/scripts/install.sh" ||
	finish 5 "NOT INSTALLED: $sha is pushed and landed, but $main/scripts/install.sh is not the commit's (somebody edited or removed it). Settle that with its owner, then run sh scripts/install.sh there; the tier is not owed again."
( CDPATH= cd -- "$main" && sh scripts/install.sh ) >"$dir/install.log" 2>&1 </dev/null
rc=$?
cat "$dir/install.log"
[ $rc -eq 0 ] || finish 5 "NOT INSTALLED: $sha is pushed and landed, but scripts/install.sh exited $rc (above). Fix what it names and run sh scripts/install.sh in $main again; the tier is not owed again."
need=
! grep -q 'ACTION NEEDED' "$dir/install.log" || need=" The install says ACTION NEEDED (above)."
[ -z "$(git -C "$main" status --porcelain --untracked-files=no)" ] || need="$need The main checkout holds uncommitted changes, and the install built over them."
finish 0 "DONE: $sha is pushed, landed on local main and installed.$need"
