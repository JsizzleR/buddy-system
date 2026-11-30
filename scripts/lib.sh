#!/bin/sh
# lib.sh — the two recipes every done-check re-spells, in one place.
#
# Not a general-purpose shell library, and deliberately small: it holds only the
# things that were written out by hand in three or more scripts, where a copy
# that drifts is a check that quietly measures something else.
#
#   repo_root <$0>   the repo root, discovered the SAFE way (see below).
#   mkrepo <dir>     a throwaway git repo a fixture can commit into.
#
# WHY repo_root EXISTS AT ALL, given it is one line. The obvious spelling,
#   cd "$(dirname "$0")/.."
# resolves its operand through the CALLER's $CDPATH first — a variable an
# operator sets for their own interactive convenience and exports without
# thinking about it. With `CDPATH=$HOME/src` set, `cd scripts/..` can land in
# `$HOME/src/scripts/..`, and then a done-check builds, seeds and greps a
# DIFFERENT checkout while reporting GREEN for this one. Counted at the commit
# before this one: SIX scripts here had the unsafe spelling and three had the
# safe one. This is the safe one, and check.sh now gates it.
# `CDPATH=` empties it for the one command, and `--` stops a path that begins
# with `-` from being read as an option.
#
# Measured, not assumed: two identical trees `decoy/scripts` and `real/scripts`,
# `sh scripts/probe.sh` run from `real` with `CDPATH=…/decoy` exported. The bare
# `cd` printed `…/decoy`; `CDPATH= cd --` printed `…/real`. Note the second tell
# in that run — a cd resolved through CDPATH echoes the directory it landed in on
# STDOUT, so `root=$(cd "$(dirname "$0")/.." && pwd)` captures TWO lines, and
# every path built from it is malformed rather than merely wrong.
#
# WHY mkrepo EXISTS. `git init` alone is not enough to commit in: an operator
# with commit.gpgsign on, or with no usable identity, gets a fixture that fails
# for reasons that have nothing to do with what is being checked. The recipe was
# written out three times before this, and the third copy is the one that would
# have been forgotten when a fourth setting became necessary.
#
# Measured on git 2.50.1 here, because the two settings are NOT equally load
# bearing. Deleting `commit.gpgsign false` and running a done-check under a
# global `gpgsign = true` fails the fixture's commit outright (rc=128, "gpg
# failed to sign the data") — and with a real gpg installed it fails by
# PROMPTING, which under an agent harness is indistinguishable from a hang.
# Deleting the identity lines changes nothing on THIS machine: with no config at
# all, git guesses `user@host` from the OS and commits happily. They are there
# for the machine that cannot guess or sets `user.useConfigOnly`, and a mutation
# of them is expected to survive here.
#
# Sourced, never executed: `. "$(dirname -- "$0")/lib.sh"`. Sourcing is done on
# a path with a slash in it on purpose — `.` searches $PATH for an operand with
# no slash, which is the same class of bug as the $CDPATH one above.

# A done-check's temporary ledger must not inherit the Codex driver thread.
# Fixtures set their own identity after sourcing this file. Otherwise a command
# intended to exercise an anonymous caller instead looks up the driver's id.
unset CODEX_THREAD_ID CODEX_SESSION_ID

# repo_root <script-path> — absolute path of the repo root, given the calling
# script's "$0". Prints nothing and fails if the directory does not exist.
repo_root() {
	CDPATH= cd -- "$(dirname -- "$1")/.." && pwd
}

# mkrepo <dir> — create <dir> as a git repo that a fixture can commit into,
# independent of the operator's global git config.
mkrepo() {
	git init -q "$1"
	git -C "$1" config user.email t@t
	git -C "$1" config user.name t
	# Otherwise the fixture depends on the developer's signing setup, and a
	# missing key fails by prompting rather than by failing.
	git -C "$1" config commit.gpgsign false
}

# SOURCING THIS CLEARS GIT'S LOCAL ENVIRONMENT (#49). Every done-check builds
# throwaway repositories with `git init`/`git -C <dir> config`, and an
# inherited absolute GIT_DIR — what git hands a hook run from a linked
# worktree — sends those into the real repository instead (measured
# 2026-09-27: it came out bare, repositoryformatversion=99). check.sh unsets
# the same list before it runs any of them; this covers a done-check run on
# its own from inside some other hook.
for _v in $(git rev-parse --local-env-vars 2>/dev/null || true) \
	GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_CONFIG GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT \
	GIT_OBJECT_DIRECTORY GIT_DIR GIT_WORK_TREE GIT_IMPLICIT_WORK_TREE GIT_GRAFT_FILE \
	GIT_INDEX_FILE GIT_NO_REPLACE_OBJECTS GIT_REPLACE_REF_BASE GIT_PREFIX GIT_SHALLOW_FILE \
	GIT_COMMON_DIR; do
	unset "$_v"
done
unset _v

# AND THE USER-LEVEL COMMIT GATE IS OFF IN EVERY FIXTURE (D-246). With the
# operator's install.sh --global-commit-gate on, every fixture's `git commit`
# would run PATH's buddy commit-gate against the fixture's ledger: a buddy a
# schema behind the tree refused them all (exit 2, the Fable cross-check,
# measured), and a gate test would be answered by the config hook instead of
# .githooks/pre-commit. Not through GIT_CONFIG_COUNT/_PARAMETERS: those are
# git's LOCAL variables, cleared just above (D-057). GIT_CONFIG_GLOBAL is not,
# so it names a file that INCLUDES the caller's own global config (identity,
# signing, everything) and then turns that one hook off; a fixture that needs
# its own global sets GIT_CONFIG_GLOBAL itself. Content-addressed in TMPDIR,
# so a re-source rewrites nothing and nothing accumulates. No git, no temp
# dir, or no hook.buddy-commit-gate key in the global config changes nothing
# (wrapping every machine changed what `git config --global --get` read: it
# follows no include; the orchestrator's ruling).
isolate_user_git_hooks() {
	command -v git >/dev/null 2>&1 || return 0
	# Already one of these (a done-check sourced from check.sh, which sourced
	# this too): including it again would nest a wrapper per level.
	case ${GIT_CONFIG_GLOBAL:-} in */buddy-test-gitconfig-*) return 0 ;; esac
	# Only where the hook is (includes followed): elsewhere nothing changes,
	# so a machine without the flag runs every done-check as before D-246.
	# Every scope, not --global: that reads ~/.gitconfig alone when it exists,
	# and git's own commit reads XDG's file beside it (the Codex code pass).
	[ -n "$(git config --includes --get-regexp '^hook\.buddy-commit-gate\.[^.]*$' 2>/dev/null || true)" ] || return 0
	if [ -n "${GIT_CONFIG_GLOBAL:-}" ]; then
		# Absolute: an include resolves a relative path against the file
		# holding it, the wrapper in TMPDIR, not this cwd (the Codex code pass).
		case $GIT_CONFIG_GLOBAL in /*) _ig_inc=$GIT_CONFIG_GLOBAL ;; *) _ig_inc=$PWD/$GIT_CONFIG_GLOBAL ;; esac
	else
		_ig_inc="${XDG_CONFIG_HOME:-${HOME:-/nonexistent}/.config}/git/config
${HOME:-/nonexistent}/.gitconfig"
	fi
	_ig_t=$(mktemp "${TMPDIR:-/tmp}/buddy-test-gitconfig.XXXXXX" 2>/dev/null) || return 0
	_ig_ok=1
	_ig_ifs=$IFS
	IFS='
'
	for _ig_p in $_ig_inc; do
		git config --file "$_ig_t" --add include.path "$_ig_p" 2>/dev/null || _ig_ok=""
	done
	IFS=$_ig_ifs
	git config --file "$_ig_t" hook.buddy-commit-gate.enabled false 2>/dev/null || _ig_ok=""
	if [ -z "$_ig_ok" ]; then
		rm -f "$_ig_t"
		return 0
	fi
	_ig_f="${TMPDIR:-/tmp}/buddy-test-gitconfig-$(id -u)-$(cksum < "$_ig_t" | tr ' ' -)"
	if [ -f "$_ig_f" ] && cmp -s "$_ig_t" "$_ig_f"; then
		rm -f "$_ig_t"
	else
		mv -f "$_ig_t" "$_ig_f" || { rm -f "$_ig_t"; return 0; }
	fi
	GIT_CONFIG_GLOBAL=$_ig_f
	export GIT_CONFIG_GLOBAL
	unset _ig_inc _ig_t _ig_ok _ig_ifs _ig_p _ig_f
}
isolate_user_git_hooks
