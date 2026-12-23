# Starting a batch of lanes

Read this when you start two or more lanes and `buddy mem status` says ON
(D-276). One lane: SKILL.md's Opening lanes recipe. Slot OFF: one at a time
as "Admit lanes" says, no script.

**Why one script.** Every wake re-reads your whole context. A launch used to
cost about three: the lane's start report, the exit-4 notice of a mail wait
re-armed over a running one, and a hand-on. A lane now sends no start report
(its claim is the report), and this script waits for each claim itself, so
its ONE notice is the batch's report.

Not for a resume (a resumed lane already holds its claims: `resume.md`),
and a lane whose brief has it claim nothing is started alone by Opening
lanes' recipe: the script reads a claim as the lane's report.

Write each lane's brief file first, then a list file, one lane a line:
`<label> <brief file> [<handoff size>]` (a label as Opening lanes says; no
spaces in the path). Fill the placeholders, save the script in your
scratchpad, and run `sh <script>` in ONE Bash call under run_in_background:

    ws=<workspace>; repo=<checkout>; list=<list file>
    opts='--model <model> --effort <effort> --permission-mode <mode>'
    out=$list.started; : > "$out"; prev=; plabel=; ppane=
    rows() { while read -r l i p; do buddy who "$i" 2>&1 | grep -F -m 1 "$i" || echo "$l $i: no row"; done < "$out"; }
    stop() { echo "STOP: $1"; [ -n "$2" ] && herdr pane get "$2"; rows; exit 1; }
    claimed() { # $1 holds a claim within 300 s
      n=0; until buddy who "$1" 2>/dev/null | grep -q '^CLAIMS HELD  *[1-9]'; do
        [ $n -ge 300 ] && return 1; sleep 5; n=$((n+5)); done; }
    while read -r label brief size || [ -n "$label" ]; do
      [ -n "$label" ] || continue
      [ -z "$prev" ] || claimed "$prev" || stop "$plabel holds no claim after 300 s" "$ppane"
      buddy mem admit lane --wait 600 || stop "admit refused before $label"
      pane=$(herdr tab create --workspace "$ws" --cwd "$repo" --label "$label" \
        --env BUDDY_LABEL="$label" ${size:+--env BUDDY_HANDOFF_AT=$size} --no-focus |
        python3 -I -c 'import json,sys; print(json.load(sys.stdin)["result"]["root_pane"]["pane_id"])') ||
        stop "no tab for $label"
      lean=$(python3 -I ~/.claude/skills/buddy-fleet/lean-lane.py claude --in "$repo")
      id=$(uuidgen); echo "$label $id $pane" >> "$out"
      for try in 1 2; do
        herdr agent start "$label" --kind claude --pane "$pane" --timeout 10000 -- -n "$label" \
          --session-id "$id" $lean $opts "You are $label. Read $brief in full and follow it as your brief." \
          > "$list.$label.log" 2>&1
        n=0; until buddy who "$id" >/dev/null 2>&1 || [ $n -ge 30 ]; do sleep 1; n=$((n+1)); done
        buddy who "$id" >/dev/null 2>&1 && break
        [ $try = 1 ] && grep -q agent_pane_busy "$list.$label.log" || stop "$label not registered in 30 s" "$pane"
      done
      prev=$id; plabel=$label; ppane=$pane
    done < "$list"
    [ -z "$prev" ] || claimed "$prev" || stop "$plabel holds no claim after 300 s" "$ppane"
    rows

`$lean` leaves out what no lane uses, for these launches only (D-296); its line in
the output says what. Lanes that need some of it (a browser, a connector) go in a
list and a run of their own, that line reading `lean-lane.py claude --keep <item> --in "$repo"`.

Per lane it waits (300 s at most) until the previous lane's `buddy who` lists
a claim, takes `buddy mem admit lane --wait 600` (the slot books a lane 1 GB,
fading over 90 s, so the next admit counts it), opens the tab, starts the
lane, and waits 30 s for its `hello`; a start whose log says
`agent_pane_busy` is retried once (D-082), nothing else is (D-144). The last
lane's claim is waited for too. It STOPS at the first lane that does not
register or claim in time, or a refused admit, prints that lane's `herdr pane
get` (`blocked`: a dialog in its pane, the operator's), and starts nothing
after it. Its last lines, either way, are each started lane's `buddy who`
row; `<list>.started` keeps label, session id and pane.

**On its notice**, read the tail. Every row live with its pid and every lane
claimed: rest on your one mail wait (Assigning, waiting, ending). A STOP: the
lane it names is never started again (D-144); say what its pane shows to the
operator, and start the lanes after it with the script again, the list cut to
them, once that is settled. Never a second copy of the script while one runs.
