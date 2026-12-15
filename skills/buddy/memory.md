# Which memory kind to admit

Read this when you write a `buddy mem admit` yourself, or when a MEMORY GATE
refusal says your admit does not cover the call. `buddy mem status` says
whether the slot is on.

**Not refused yet? Send the command bare.** The gate books what it starts, and
a refusal names the kinds to admit. An admit guessed too small is refused even
where the memory is free, and nothing in that call runs.

An admit covers the commands chained after it when its GB are at least theirs.
The kind follows from the words of the command, not from what it turns out to
do:

| The call | Admit | GB |
|---|---|---|
| `go test ./pkg`, `go test -run TestX -count=1 ./pkg` | gotest | 3 |
| `go build ./cmd/tool`, `go vet ./pkg`, `go run ./cmd/tool` | gotest | 3 |
| `go test ./...`, `go build ./...`, `go vet ./...` | goall | 6 |
| `go test ./a ./b` (two packages named) | goall | 6 |
| `go test -race ./pkg` | race | 5 |
| `go test -race -c ./pkg` (only compiles, booked the same) | race | 5 |
| `go test -race ./...` | goall | 6 |
| `sh scripts/check-docs.sh` (any `check-<name>.sh` but `check-all.sh`) | check | 3 |
| `sh scripts/check.sh`, `sh scripts/check.sh hermetic`, `sh scripts/check-all.sh` | tier | 8 |
| `sh scripts/install.sh` (builds every binary) | gotest | 3 |
| `sh scripts/codex-review.sh prompt.md out.md` (two steps: `review.md`) | codex | 0.5 |
| `claude --bg --resume abc`, `herdr agent start lane-a` | lane | 1 |
| `podman machine start` | vm | 4 |
| `go vet ./... && go test -race ./pkg` (one after the other: the heaviest) | goall | 6 |
| `go test ./pkg && go test -race ./pkg` | race | 5 |
| `go test ./a & go test ./b & wait` (at once: name each) | gotest gotest | 6 |

A heavier kind covers a lighter call, but books more and waits longer. On a
machine under 24 GB a heavy start may book less than the figure here; the kinds
are the same. What a script file runs is not read (the script names in the table
are the ones known), so a script of yours that starts heavy work asks
`buddy mem admit <kind> --wait 900` itself, before each heavy step.
