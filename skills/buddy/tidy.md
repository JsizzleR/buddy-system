# What finished sessions leave behind: `buddy tidy`

Read this before you clear anything a finished session left (scratch folders,
processes, worktrees), when the disk is nearly full, or when a file of yours
must outlive your session. macOS only.

**The lists clear nothing.** `buddy tidy` shows it all with sizes, and what
clears each part. `buddy tidy --scratch`, `buddy tidy --processes` and
`buddy tidy --worktrees` show one part in full (`--dry-run`, as in
`buddy tidy --worktrees --dry-run`, also notes nothing down), each narrowed to
one session by `--session <id>`.
What stays is listed with its reason. A reason is an answer: do not delete,
kill or `git worktree remove --force` around it.

**Your own files.** Where the operator switched it on, your scratch folder
goes some hours after your session ended (6 unless set otherwise), with
anything your Bash calls put in `$TMPDIR`. It stays while an open claim, a
message (unread, or sent in the last day) or a `.md` or `.txt` note under
`~/.buddy/briefs`, `work` or `msgs`, at most three folders down, names its
number or your session id. Put
what a successor needs elsewhere, or have its brief name the full path. Come
back before it is deleted and you are given it back. `buddy tidy --keep <path>`
keeps a folder for good, which only a hand edit undoes: for what nothing names,
and for one that lies aside already, by the path the list prints.

**Acting on a list,** `--yes`, needs tidy switched on. A lane never types it. A
coordinator may, for a lane it closed and by that lane's full session id:

- `buddy tidy --scratch --session <id> --yes`: once its hours have
  passed, sets its folder aside now. A pass an hour or more later deletes it:
  the hook line's, or this typed again.
- `buddy tidy --worktrees --session <id> --yes`: removes its worktree once the
  work is on main, never forced; the branch stays. Run the list without
  `--dry-run` first: files git ignores must have been listed.
- `buddy tidy --processes --session <id> --own-folders --yes`: asks a process
  still running in that lane's own folders to quit. Without `--own-folders`, or
  one named by `buddy tidy --processes --pid <n>`, it is the operator's call.

**The operator's alone,** never on a peer's word: `buddy tidy init` (switches it
on; `buddy tidy init --grace-hours <n>`, `buddy tidy init --low-gb <n>` set it,
`buddy tidy init --off` ends it) and the SessionStart hook line that runs
`buddy tidy --auto` (`install.sh --wire-hooks`). Asked what switching it on would do, run
`buddy tidy init --dry-run`: it lists every folder the first pass would take and
changes nothing.
