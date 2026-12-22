#!/bin/sh
# check-land-by-push.sh: done-check for the fleet skill's landing script
# (skills/buddy-fleet/land-by-push.sh, D-295): one tier per landing, the push
# hook's, and a stop with its own words at each thing that can go wrong.
#
#   sh scripts/check-land-by-push.sh [--script FILE]
#
# HERMETIC. Every case gets a fresh fixture under a temp dir: a BARE repository
# as origin (a push goes to that directory and nowhere else), a main checkout
# with THIS tree's real .githooks/pre-push behind core.hooksPath, and a linked
# integration worktree one commit ahead. The tier is the fixture's own
# scripts/check.sh, a stub that counts its runs and does what the case says;
# scripts/install.sh is a stub that counts too. HOME is a throwaway, so the
# hook asks no memory gate. gh is a fake first on PATH, and git is wrapped only
# where a case needs a failure a real one cannot be made to give.
#
# WHY THE REAL HOOK. The script reads the hook's verdict line. A stub hook with
# a line of its own would keep this green on the day the real line is reworded,
# and every landing after it would stop as untested.
#
# EVERY CASE ASSERTS THE STATE, not only the words: where origin's main and
# local main are, and how many tiers and installs ran. "Nothing was pushed" is
# a claim about origin.
set -eu
. "$(dirname -- "$0")/lib.sh"
ROOT=$(repo_root "$0")
CDPATH= cd -- "$ROOT"

fail() { echo "check-land-by-push: FAIL — $*" >&2; exit 1; }

SCRIPT=$ROOT/skills/buddy-fleet/land-by-push.sh
case "${1-}" in
	"") [ $# -eq 0 ] || fail "an argument this check does not take" ;;
	--script) [ $# -eq 2 ] && [ -f "$2" ] || fail "--script takes one file"
		SCRIPT=$2 ;;
	*) echo "usage: check-land-by-push.sh [--script FILE]" >&2; echo "refused: an argument this check does not take" >&2; exit 2 ;;
esac

WORK=$(mktemp -d) || fail "mktemp failed"
trap 'rm -rf "$WORK"' EXIT INT TERM
WORK=$(CDPATH= cd -- "$WORK" && pwd -P)
HOME=$WORK/home; TMPDIR=$WORK/tmp
export HOME TMPDIR
mkdir "$HOME" "$TMPDIR" "$WORK/bin" "$WORK/wrap"
unset BUDDY_PREPUSH_SKIP BUDDY_PREPUSH_CHECK BUDDY_PREPUSH_MEMGATE
GIT=$(command -v git)
export GIT

printf '#!/bin/sh\n[ -z "${GH_SAYS-}" ] || { echo "$GH_SAYS"; exit 0; }\nexit 1\n' >"$WORK/bin/gh"
# The wrapper: PUSH_RACE, somebody pushes between the script's fetch and its
# push; PUSH_LOST, the server takes the ref and the client still fails;
# FETCH_FAILS=<n>, the n-th fetch and later ones fail. A push's hook runs git's
# own exec path first, so the hook's git is the real one.
cat >"$WORK/wrap/git" <<'WRAP'
#!/bin/sh
case " $* " in
*" push "*)
	if [ -n "${PUSH_RACE-}" ]; then
		c=$("$GIT" -C "$FX/origin.git" -c user.name=t -c user.email=t@t commit-tree -p main -m raced 'main^{tree}') &&
			"$GIT" -C "$FX/origin.git" update-ref refs/heads/main "$c" || exit 99
	fi
	"$GIT" "$@" || exit $?
	[ -z "${PUSH_LOST-}" ] || { echo "fatal: the remote end hung up unexpectedly" >&2; exit 128; }
	exit 0 ;;
*" fetch "*)
	n=$(($(cat "$FX/fetches" 2>/dev/null || echo 0) + 1)); echo $n >"$FX/fetches"
	[ -z "${FETCH_FAILS-}" ] || [ $n -lt "$FETCH_FAILS" ] || { echo "fatal: unable to access" >&2; exit 128; } ;;
esac
exec "$GIT" "$@"
WRAP
chmod +x "$WORK/bin/gh" "$WORK/wrap/git"

# fixture: FX (its directory), OLD (main's commit), NEW (the run's), and the
# case's knobs cleared.
n=0
fixture() {
	n=$((n + 1)); FX=$WORK/$G$n; export FX
	unset TIER_DO INSTALL_RC INSTALL_SAYS PUSH_LOST PUSH_RACE FETCH_FAILS WRAP
	GH_SAYS="success at 0123456 (check)"; export GH_SAYS
	mkdir "$FX"; : >"$FX/tiers"; : >"$FX/installs"
	git init -q --bare "$FX/origin.git"
	mkrepo "$FX/main"
	git -C "$FX/main" symbolic-ref HEAD refs/heads/main
	mkdir "$FX/main/.githooks" "$FX/main/scripts"
	cp .githooks/pre-push "$FX/main/.githooks/pre-push"; chmod +x "$FX/main/.githooks/pre-push"
	printf '#!/bin/sh\necho "$*" >>"$FX/tiers"\n[ -z "${TIER_DO-}" ] || eval "$TIER_DO"\n' >"$FX/main/scripts/check.sh"
	printf '#!/bin/sh\necho "args=[$*] in=$(pwd -P) at=$(git rev-parse HEAD)" >>"$FX/installs"\necho "install: ${INSTALL_SAYS-done}"\nexit "${INSTALL_RC-0}"\n' >"$FX/main/scripts/install.sh"
	echo one >"$FX/main/f.txt"
	commit main base
	OLD=$(git -C "$FX/main" rev-parse HEAD)
	git -C "$FX/main" config core.hooksPath "$FX/main/.githooks"
	git -C "$FX/main" remote add origin "$FX/origin.git"
	git -C "$FX/main" push -q --no-verify origin main
	git -C "$FX/main" worktree add -q --detach "$FX/int" main
	echo two >"$FX/int/f.txt"
	commit int run
	NEW=$(git -C "$FX/int" rev-parse HEAD)
}
commit() { git -C "$FX/$1" add -A && git -C "$FX/$1" -c core.hooksPath=/dev/null commit -q -m "$2"; }
new() { NEW=$(git -C "$FX/int" rev-parse HEAD); }

land() { go "$FX/int" "${1-$NEW}"; } # [commit]: what the coordinator runs
go() { # <arg>...: runs the script; OUT, RC, LAST
	p=$WORK/bin:$PATH; [ -z "${WRAP-}" ] || p=$WORK/wrap:$p
	set +e
	OUT=$(PATH=$p sh "$SCRIPT" "$@" 2>&1); RC=$?
	set -e
	LAST=$(printf '%s\n' "$OUT" | tail -1)
}
name() { case $1 in "$OLD") echo old ;; "$NEW") echo new ;; *) echo other ;; esac; }
count() { wc -l <"$1" | tr -d ' '; }
# want <case> <exit> <last line holds> <origin> <local main> <tiers> <installs>
want() {
	o=$(name "$(git -C "$FX/origin.git" rev-parse main)"); l=$(name "$(git -C "$FX/main" rev-parse refs/heads/main)")
	got="exit $RC origin=$o local=$l tiers=$(count "$FX/tiers") installs=$(count "$FX/installs")"
	[ "$got" = "exit $2 origin=$4 local=$5 tiers=$6 installs=$7" ] || fail "$1: $got, want exit $2 origin=$4 local=$5 tiers=$6 installs=$7:
$OUT"
	case $LAST in "land-by-push: "*"$3"*) ;; *) fail "$1: the last line does not say '$3':
$OUT" ;; esac
	printf '%s\n' "$OUT" | grep -q '^land-by-push: load at the end: .* on [0-9?]* CPUs' || fail "$1: no load at the end:
$OUT"
	echo "$1" >>"$WORK/$G.cases"
}
has() { printf '%s\n' "$OUT" | grep -qF -- "$2" || fail "$1: the output does not say '$2':
$OUT"; }
hasnt() { ! printf '%s\n' "$OUT" | grep -qF -- "$2" || fail "$1: the output says '$2':
$OUT"; }

# Each group below is a function and runs beside the others, in a subshell of
# its own: no case reads another's fixture, and one after another they took
# minutes where a mutant of the script costs a whole run.
# ---------------------------------------------------------------- it lands
lands() {
# Under settings that would push a tag beside the commit and land a merge of it.
fixture; git -C "$FX/main" config push.followTags true; git -C "$FX/main" config merge.ff false
git -C "$FX/int" tag -a -m t v1 "$NEW"; land
want "a green run" 0 "DONE: $NEW is pushed, landed on local main and installed." new new 1 1
[ "$(cat "$FX/tiers")" = hermetic ] || fail "a green run: the tier ran as '$(cat "$FX/tiers")', want the hook's own 'hermetic'"
[ "$(cat "$FX/installs")" = "args=[] in=$FX/main at=$NEW" ] || fail "a green run: install.sh ran as $(cat "$FX/installs"), want no flags, in the main checkout, at the commit"
[ "$(cat "$FX/main/f.txt")" = two ] || fail "a green run: the main checkout's files did not move with main"
[ -z "$(git -C "$FX/origin.git" tag)" ] || fail "a green run: a tag was pushed beside the commit"
has "a green run" "CI on main: success at 0123456"
has "a green run" "; load at the start: "
[ "$(printf '%s\n' "$OUT" | grep -c 'CI on main')" = 1 ] || fail "a green run: a green CI is said twice"

# A red CI is said at the start AND beside the last line, and stops nothing.
fixture; GH_SAYS="failure at 7654321 (check)"; INSTALL_SAYS="done, but ACTION NEEDED (1 below)"; export INSTALL_SAYS; land
want "a red CI" 0 "installed. The install says ACTION NEEDED (above)." new new 1 1
[ "$(printf '%s\n' "$OUT" | tail -2 | head -1)" = "land-by-push: CI on main, as read at the start: failure at 7654321 (check)" ] || fail "a red CI: not repeated beside the last line:
$OUT"
fixture; GH_SAYS=; land
want "no CI answer" 0 "DONE" new new 1 1
has "no CI answer" "CI on main: not read"

fixture; git -C "$FX/int" rm -q scripts/install.sh; commit int noinstall; new; land
want "no install.sh" 0 "has no scripts/install.sh, so nothing was installed" new new 1 0

}

# ---------------------------------------------------------------- refused before the tier
refuses() {
fixture; BUDDY_PREPUSH_SKIP=1; export BUDDY_PREPUSH_SKIP; land; unset BUDDY_PREPUSH_SKIP
want "the hook's skip set" 2 "REFUSED: BUDDY_PREPUSH_SKIP" old old 0 0
fixture; BUDDY_PREPUSH_CHECK=true; export BUDDY_PREPUSH_CHECK; land; unset BUDDY_PREPUSH_CHECK
want "the hook's tier replaced" 2 "REFUSED: BUDDY_PREPUSH_SKIP or BUDDY_PREPUSH_CHECK" old old 0 0

fixture; echo stray >"$FX/int/untracked"; land
want "a dirty tree" 2 "is not clean" old old 0 0
fixture; land "$OLD"
want "a tree at another commit" 2 "REFUSED: $FX/int is at $NEW, not at $OLD" old old 0 0
fixture; go "$FX/int"
want "one argument" 2 "it takes an integration worktree and a commit" old old 0 0
fixture; go "$FX" "$NEW"
want "a directory that is no worktree" 2 "is not a git worktree" old old 0 0
fixture; git clone -q --bare "$FX/main" "$FX/bare.git" 2>/dev/null; git -C "$FX/bare.git" worktree add -q --detach "$FX/bareint" "$OLD"; go "$FX/bareint" "$OLD"
want "a repository with no main checkout" 2 "the main checkout cannot be found" old old 0 0
fixture; T=$TMPDIR; TMPDIR=$FX/none; land; TMPDIR=$T
want "no temp directory" 2 "no temporary directory could be made" old old 0 0
fixture; git init -q --bare "$FX/second.git"; git -C "$FX/main" remote set-url --add --push origin "$FX/origin.git"; git -C "$FX/main" remote set-url --add --push origin "$FX/second.git"; land
want "two push URLs" 2 "origin has more than one push URL" old old 0 0
fixture; land nosuch
want "no such commit" 2 "names no commit" old old 0 0
fixture; go "$FX/main" "$OLD"
want "the main checkout as the tree" 2 "is the main checkout, not an integration worktree" old old 0 0
# Git's local environment naming another repository, as in a hook's child.
fixture; GIT_DIR=$FX/origin.git; export GIT_DIR; land; unset GIT_DIR
want "an inherited GIT_DIR" 0 "DONE" new new 1 1
fixture; git -C "$FX/main" checkout -q -b side; land
want "the main checkout on a branch" 2 "is not on branch main" old old 0 0

fixture; echo x >"$FX/main/g.txt"; commit main landed; land
want "local main not under the commit" 2 "REFUSED: local main (" old other 0 0
# Origin moved from elsewhere, and this checkout has not fetched it.
fixture; git clone -q "$FX/origin.git" "$FX/else" -b main 2>/dev/null; git -C "$FX/else" config user.email t@t; git -C "$FX/else" config user.name t
echo y >"$FX/else/h.txt"; commit else elsewhere; git -C "$FX/else" push -q origin main; land
want "origin main not under the commit" 2 "REFUSED: origin/main (" other old 0 0
fixture; WRAP=1; FETCH_FAILS=1; export FETCH_FAILS; land
want "no fetch at the start" 2 "origin's main could not be fetched" old old 0 0
fixture; git -C "$FX/main" push -q --no-verify origin "$NEW:refs/heads/main"; land
want "already pushed" 2 "origin/main is already $NEW" new old 0 0
fixture; git -C "$FX/main" merge -q --ff-only "$NEW"; land
want "already landed" 2 "local main is already $NEW: that is the old order" old new 0 0

}

hooks() {
# The hook: gone, not executable, without the line, changed by the run, its
# directory changed by the run, deleted by the run, edited in the checkout.
fixture; git -C "$FX/main" config core.hooksPath "$FX/none"; land
want "no hook" 2 "there is no executable pre-push hook" old old 0 0
fixture; chmod -x "$FX/main/.githooks/pre-push"; land
want "a hook git would not run" 2 "there is no executable pre-push hook" old old 0 0
fixture; printf '#!/bin/sh\nexit 0\n' >"$FX/main/.githooks/pre-push"; land
want "a hook with no verdict line" 2 "prints no 'pre-push: hermetic gate GREEN' line" old old 0 0
fixture; echo '# a change' >>"$FX/int/.githooks/pre-push"; commit int hook; new; land
want "a run that changes the hook" 2 "this run changes .githooks/, where the hook that would judge it is kept: land this run the old way" old old 0 0
# The hook in a third checkout of the repository, and one outside it: only the
# first is a file a run can change.
fixture; git -C "$FX/main" worktree add -q --detach "$FX/third" main; git -C "$FX/main" config core.hooksPath "$FX/third/.githooks"
echo '# a change' >>"$FX/int/.githooks/pre-push"; commit int hook; new; land
want "a run that changes a hook kept in another worktree" 2 "this run changes .githooks/" old old 0 0
# The relative setting setup-clone.sh writes: git runs the tree's own copy.
fixture; git -C "$FX/main" config core.hooksPath .githooks; land
want "a relative hooks path" 0 "DONE" new new 1 1
fixture; cp -R "$FX/main/.githooks" "$FX/hooks"; git -C "$FX/main" config core.hooksPath "$FX/hooks"
echo '# a change' >>"$FX/int/.githooks/pre-push"; commit int hook; new; land
want "a hook outside the repository" 0 "DONE" new new 1 1
fixture; mkdir -p "$FX/main/.git/hooks"; cp "$FX/main/.githooks/pre-push" "$FX/main/.git/hooks/pre-push"; git -C "$FX/main" config --unset core.hooksPath
echo '# a change' >>"$FX/int/.githooks/pre-push"; commit int hook; new; land
want "a hook in .git/hooks" 0 "DONE" new new 1 1
fixture; echo x >"$FX/int/.githooks/helper"; commit int helper; new; land
want "a run that adds a file beside the hook" 2 "this run changes .githooks/" old old 0 0
fixture; git -C "$FX/int" rm -q .githooks/pre-push; commit int nohook; new; land
want "a run that deletes the hook" 2 "this run changes .githooks/" old old 0 0
fixture; echo '# a peer' >>"$FX/main/.githooks/pre-push"; land
want "a hook edited in the main checkout" 2 "differs from the commit's .githooks/pre-push" old old 0 0

}

dirties() {
fixture; echo peer >"$FX/main/f.txt"; land
want "a main checkout dirty where the commit writes" 2 "holds uncommitted work where" old old 0 0
[ "$(cat "$FX/main/f.txt")" = peer ] || fail "a dirty main checkout: the peer's file was written"
# The control: a peer's work elsewhere is normal in a shared checkout.
fixture; echo peer >"$FX/main/peer.txt"; echo '#' >>"$FX/main/scripts/check.sh"; land
want "a main checkout dirty elsewhere" 0 "The main checkout holds uncommitted changes" new new 1 1
[ "$(cat "$FX/main/peer.txt")" = peer ] || fail "dirty elsewhere: the peer's file is gone"
# An untracked file where the commit adds one.
fixture; echo a >"$FX/int/new.txt"; commit int adds; new; echo peer >"$FX/main/new.txt"; land
want "an untracked file in the way" 2 "holds uncommitted work where" old old 0 0

}

# ---------------------------------------------------------------- the hook does not pass
notgreen() {
# The tier prints another hook run's GREEN first, as the check that drives the
# hook can: the LAST verdict decides.
fixture; TIER_DO='echo "pre-push: hermetic gate GREEN on every pushed tip"; echo "--- FAIL: TestSlow (2.00s)"; exit 1'; export TIER_DO; land
want "a red tier" 1 "HOOK RED: the pre-push hook refused $NEW" old old 1 0
has "a red tier" "--- FAIL: TestSlow (2.00s)"
has "a red tier" "pre-push: BLOCKED"
# A memory gate that refuses, its path holding the word looked for.
fixture; printf '#!/bin/sh\nexit 1\n' >"$FX/GREEN"; chmod +x "$FX/GREEN"; BUDDY_PREPUSH_MEMGATE=$FX/GREEN; export BUDDY_PREPUSH_MEMGATE; land; unset BUDDY_PREPUSH_MEMGATE
want "a memory gate that refuses" 1 "HOOK RED" old old 0 0
fixture; git -C "$FX/main" remote set-url --push origin "$FX/gone.git"; land
want "a push that fails before the hook" 1 "NO TIER: the push failed and the hook gave no verdict" old old 0 0

# A push that is no fast-forward is refused, never forced over the peer's.
fixture; WRAP=1; PUSH_RACE=1; export PUSH_RACE; land
want "origin moved before the push" 3 "TRANSFER FAILED: the hook was GREEN" other old 1 0
fixture; WRAP=1; FETCH_FAILS=2; export FETCH_FAILS; git -C "$FX/main" remote set-url --push origin "$FX/gone.git"; land
want "no verdict and no answer from origin" 3 "TRANSFER UNKNOWN" old old 0 0

# ---------------------------------------------------------------- green, not transferred
fixture; printf '#!/bin/sh\necho "pre-push: BLOCKED by the server"\nexit 1\n' >"$FX/origin.git/hooks/pre-receive"; chmod +x "$FX/origin.git/hooks/pre-receive"; land
want "the server refuses" 3 "TRANSFER FAILED: the hook was GREEN on $NEW" old old 1 0
has "the server refuses" "A retry runs the whole tier again"
# The connection drops after the server took the ref: it arrived.
fixture; WRAP=1; PUSH_LOST=1; export PUSH_LOST; land
want "a push that arrived and exited non-zero" 0 "DONE" new new 1 1
has "a push that arrived" "it arrived"
fixture; WRAP=1; PUSH_LOST=1; FETCH_FAILS=2; export PUSH_LOST FETCH_FAILS; land
want "a failed push that cannot be read back" 3 "origin could not be read back" new old 1 0

}

# ---------------------------------------------------------------- pushed, not landed
later() { # the server puts a commit on top of whatever it is sent
	printf '#!/bin/sh\nc=$(git -c user.name=t -c user.email=t@t commit-tree -p main -m later "main^{tree}") && git update-ref refs/heads/main "$c"\n' >"$FX/origin.git/hooks/post-receive"
	chmod +x "$FX/origin.git/hooks/post-receive"
}
quiet() { # main and the run on it have a hook that names GREEN and tests nothing
	fixture; printf '#!/bin/sh\necho "pre-push: no GREEN verdict"\n# pre-push: hermetic gate GREEN is never said\nexit 0\n' >"$FX/main/.githooks/pre-push"; commit main quiet
	git -C "$FX/main" push -q --no-verify origin main; OLD=$(git -C "$FX/main" rev-parse HEAD)
	git -C "$FX/int" rebase -q main; new
}
untested() {
quiet; land
want "a hook that tested nothing" 4 "PUSHED UNTESTED, NOT LANDED: git push exited 0" new old 0 0
# The same, and the connection drops after the server took it.
quiet; WRAP=1; PUSH_LOST=1; export PUSH_LOST; land
want "an untested push that exited non-zero" 4 "PUSHED UNTESTED, NOT LANDED: git push exited 128" new old 0 0
quiet; WRAP=1; PUSH_LOST=1; FETCH_FAILS=2; export PUSH_LOST FETCH_FAILS; land
want "an untested push that cannot be read back" 3 "it is there UNTESTED" new old 0 0
hasnt "an untested push that cannot be read back" "Nothing was pushed"
quiet; later; WRAP=1; PUSH_LOST=1; export PUSH_LOST; land
want "an untested push under somebody's later one" 4 "PUSHED UNTESTED, NOT LANDED" other old 0 0
fixture; WRAP=1; FETCH_FAILS=2; export FETCH_FAILS; land
want "origin not read back" 4 "PUSHED, NOT LANDED: the push succeeded, but origin could not be read back" new old 1 0
# Somebody pushes on top between the push and the fetch (the server's hook).
fixture; later; land
want "origin moved past the commit" 4 "somebody pushed after this run" other old 1 0

}

notlanded() {
fixture; TIER_DO='git -C "$FX/main" -c core.hooksPath=/dev/null commit -q --allow-empty -m meanwhile'; export TIER_DO; land
want "local main moved during the tier" 4 "PUSHED, NOT LANDED: origin/main is $NEW, but local main moved to" new other 1 0
has "local main moved" "Do not reset it, push it or install"
# It moves inside the fast-forward itself: only the last comparison sees it.
fixture; printf '#!/bin/sh\ngit commit -q --allow-empty -m after\n' >"$FX/main/.githooks/post-merge"; chmod +x "$FX/main/.githooks/post-merge"; land
want "local main moved past the commit" 4 "local main moved to" new other 1 0
fixture; TIER_DO='git -C "$FX/main" checkout -q -b side'; export TIER_DO; land
want "the main checkout switched during the tier" 4 "is no longer on branch main" new old 1 0
[ "$(git -C "$FX/main" rev-parse side)" = "$OLD" ] || fail "switched during the tier: the peer's branch was moved"
# The same switch inside the fast-forward: local main is right, the files are not.
fixture; printf '#!/bin/sh\ngit checkout -q -b side %s\n' "$OLD" >"$FX/main/.githooks/post-merge"; chmod +x "$FX/main/.githooks/post-merge"; land
want "the main checkout switched by the fast-forward" 4 "is no longer on branch main" new new 1 0
# What the stop says to run, run: refused on the peer's branch, then lands. The
# checkout's path holds a space and an apostrophe.
fixture; mv "$FX/main" "$FX/it's main"; git -C "$FX/it's main" worktree repair "$FX/int" >/dev/null 2>&1; git -C "$FX/it's main" config core.hooksPath "$FX/it's main/.githooks"; ln -s "it's main" "$FX/main"
TIER_DO='git -C "$FX/main" checkout -q -b side'; export TIER_DO; land; unset TIER_DO
want "a switch, in a path with an apostrophe" 4 "is no longer on branch main" new old 1 0
cmd=${LAST#*put it back: }
! sh -c "$cmd" >/dev/null 2>&1 || fail "the by-hand command ran on a peer's branch: $cmd"
[ "$(git -C "$FX/main" rev-parse side)" = "$OLD" ] || fail "the by-hand command moved a peer's branch: $cmd"
git -C "$FX/main" checkout -q main
sh -c "$cmd" >/dev/null 2>&1 || fail "the by-hand command failed on main: $cmd"
[ "$(git -C "$FX/main" rev-parse main) $(count "$FX/installs")" = "$NEW 1" ] || fail "the by-hand command did not land and install: $cmd"
# A peer's IGNORED file where the commit adds one: merge writes over it by default.
fixture; echo a >"$FX/int/new.txt"; commit int adds; new; echo new.txt >>"$FX/main/.git/info/exclude"; TIER_DO='echo peer >"$FX/main/new.txt"'; export TIER_DO; land
want "an ignored file made during the tier" 4 "git would not fast-forward the main checkout" new old 1 0
[ "$(cat "$FX/main/new.txt")" = peer ] || fail "an ignored file made during the tier: it was written over"
# Dirty where the commit writes, with the stash that would hide it turned on.
fixture; git -C "$FX/main" config merge.autoStash true; TIER_DO='echo peer >"$FX/main/f.txt"'; export TIER_DO; land
want "the main checkout made dirty during the tier" 4 "git would not fast-forward the main checkout" new old 1 0
has "dirty during the tier" "never stash or discard them yourself"
[ "$(cat "$FX/main/f.txt")" = peer ] || fail "dirty during the tier: the peer's file was written"

}

# ---------------------------------------------------------------- landed, not installed
notinstalled() {
fixture; INSTALL_RC=1; INSTALL_SAYS="FAILED"; export INSTALL_RC INSTALL_SAYS; land
want "a failed install" 5 "NOT INSTALLED: $NEW is pushed and landed, but scripts/install.sh exited 1" new new 1 1
hasnt "a failed install" "DONE"
# The fast-forward keeps a peer's edit, or removal, of a file it does not change.
fixture; echo 'exit 0' >"$FX/main/scripts/install.sh"; land
want "an installer edited in the main checkout" 5 "is not the commit's" new new 1 0
fixture; rm "$FX/main/scripts/install.sh"; land
want "an installer removed from the main checkout" 5 "is not the commit's" new new 1 0

}

groups="lands refuses hooks dirties notgreen untested notlanded notinstalled"
pids=
for G in $groups; do
	( n=0; "$G" ) >"$WORK/$G.out" 2>&1 &
	pids="$pids $!"
done
bad=
for G in $groups; do
	pid=${pids# }; pid=${pid%% *}; pids=${pids# }; pids=${pids#"$pid"}
	wait "$pid" || { bad="$bad $G"; cat "$WORK/$G.out" >&2; }
done
[ -z "$bad" ] || fail "in:$bad (above)"
cases=$(cat "$WORK"/*.cases | wc -l | tr -d ' ')
# A group that ended early without failing would be a silent hole.
all=$(grep -c '^want "' "$ROOT/scripts/check-land-by-push.sh")
[ "$cases" = "$all" ] || fail "$cases of $all cases ran: a group ended early"

# No case may write outside its fixture: the temp HOME is as it was made.
[ -z "$(ls -A "$HOME")" ] || fail "something wrote in HOME: $(ls -A "$HOME")"
echo "check-land-by-push: GREEN ($cases cases on throwaway repositories, the real pre-push hook over a stub tier: lands with one tier; refuses before it; hook red, transfer failed, pushed not landed and not installed each stop with their own words)"
