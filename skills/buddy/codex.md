# Codex sessions and adapter workers

Read this when you are a Codex session, a session started from another
harness's shell, or a worker `buddy-adapter` launched. SKILL.md keeps the
rules that refuse.

A Codex session uses its native `CODEX_THREAD_ID`, consistently with the hook's
`session_id`; never invent `CLAUDE_CODE_SESSION_ID`. A session started from
another harness's shell must clear the identity it inherited: wherever a ledger
governs, the gate refuses a call whose identities disagree, and so does every
verb. Under Codex run `env -u CLAUDE_CODE_SESSION_ID buddy status`; under Claude
Code, `env -u CODEX_THREAD_ID buddy status`. `buddy wait check` speaks only for
the native caller. A Codex session has no buddy heartbeat: the roster's `seen`
moves when it runs a buddy verb as itself, so it runs `buddy inbox` at each
milestone (that is also how it reads mail), or it reads as stale.

Under Codex's workspace-write sandbox, request escalation up front for every
buddy command (`sandbox_permissions: "require_escalated"`). The ledger is in
the git common directory, which that sandbox keeps read-only, and every verb
writes it, reads included; a sandboxed call fails and its retry costs a review.

The gate reads every path of an `apply_patch`, both ends of a move, and refuses
the whole call on one conflict. Use the apply_patch TOOL: `apply_patch` or
`applypatch` run from a shell command is refused wherever a ledger governs,
because the gate cannot place that patch's paths. Other shell side effects are
not checked. Never wire Codex hooks to `buddy hello`, `buddy beat`, `buddy busy`,
`buddy idle` or `buddy bye`; unfenced Codex lifecycle hooks are refused.

A worker that the opt-in `buddy-adapter` launched has its claims renewed from
its COMPLETED file writes (a Claude Edit/Write/NotebookEdit or a Codex patch).
A write made from Bash renews nothing, so a lane that only writes from a shell
refreshes its claim by claiming it again. Its mail from the adapter is its
own channel: `buddy inbox` never shows it, and `buddy who` prints it on an
`ADAPTER` line. Adapters, logical sessions and recovery are implementer
surface: `docs/USAGE.md` ("Structured adapters").
