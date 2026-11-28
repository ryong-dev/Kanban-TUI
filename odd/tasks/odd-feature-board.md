# odd-feature-board

Feature id: odd-feature-board · branch `feat/odd-feature-board` · base `c1c589f`

## Objective

Make kb show which features are being worked on and how far along they are, by
ingesting ODD feature docs (`odd/tasks/*.md`) from disk instead of relying on
manually filed tasks.

## Problem

Real work moved to ODD feature docs in October 2026. kb only receives manual
tasks (8 new / 2 done in October vs 261 / 217 in July) and mirrored engram notes
(847 `[engram]` notes). The board holds 178 stale open tasks (131 created more
than 60 days ago) and shows none of the work actually in flight or finished.

## Why

kb was built to show, at a glance, what is in progress and what got finished.
The data that answers that already exists in ODD docs; kb just does not read it.

## Scope

- Parse ODD feature docs (flat format A and sectioned format B) into features
  and tasks, including commit SHAs recorded as evidence.
- Register scan roots (`kb source add <path> [--project <name>]`) and sync docs
  found under them into the event log idempotently (`source = odd`,
  `scope = feature id`).
- Derive status: checked → done (commit as evidence), first unchecked task of a
  feature with progress → in_progress, remaining unchecked → backlog.
- Add a `commit` evidence type.
- Board grouped by feature with progress (n/m) and the active task; `kb count`
  and the bar widget report active features.
- Move stale manual tasks off the board into a someday list; hide `[engram]`
  notes from the default notes view.
- Session-start hook shows active features.

## Constraints

- Files on disk are the source of truth (user decision, 2026-10-14); kb does not
  read engram storage.
- kb stays local-only; repos never reference kb.
- Sync never writes into ODD docs; it is read-only over them.
- Events stay append-only; sync appends only on observed change.
- Adapters must not auto-register projects.

## Delivery

- Strategy: ask-on-risk. Forecast ~1,500 authored changed lines, above the
  ~400 budget; chain strategy stacked-to-main (user, 2026-10-14). Slices: PR1 = T1+T2, PR2 = T3, PR3 = T4+T5.
- RDD: off (clone-local), ordinary checks only.

## Tasks

- [x] T1 ODD doc parser (commit `8070b2f`) (`internal/odd`): formats A and B, task IDs, checked
      state, commit SHAs. Route: delegated writer. Check: `go test ./internal/odd/...`
      with fixtures from both formats (RED first).
- [x] T2 Sources and sync (commits `bcff7dc`, `a9846a5`, `fa7bacc`): `sources` migration, `kb source add|list|rm`,
      `kb sync`, `commit` evidence type, idempotent event writes. Route: delegated
      writer. Check: `go test ./...`, sync twice yields no new events.
- [x] T3 Feature board (commits `a9b17a3`, `146bfd8`, `de141ee`, `14d371d`, `900e635`): TUI grouped by feature with n/m and active task;
      `kb count --json` reports active features; bar widget reads it. Route:
      delegated writer. Check: `go test ./internal/tui/... ./internal/cli/...`.
- [x] T4 Cleanup (commits `599bb2b`, `d18da85`, `25d414d`): `kb someday` (move stale manual tasks off the board, list
      them), `kb notes` hides `[engram]` by default (`--engram` shows them).
      Route: delegated writer. Check: `go test ./...`.
- [x] T5 Hooks (commits `67ade95`, `f1b9c1a`): session-start shows active features; sync runs on session start.
      Route: delegated writer. Check: hook tests plus a manual `kb sync && kb view`.

## Acceptance criteria

- After `kb source add` for the LAYA worktrees, infra and 1ld-review roots plus
  `kb sync`, the board shows the 8 existing features with correct n/m.
- Re-running `kb sync` with no doc changes appends zero events.
- Checking a box in a doc and re-syncing moves that task to done with its commit
  as evidence.
- Stale manual tasks no longer appear on the default board.

## Progress

- 2026-10-14: feature doc created after exploration; branch created.
- 2026-10-14: T1 done (delegated writer). RED: stub Parse returned an empty Feature, `TestParseFixtures/flat` failed with `got odd.Feature{ID:"", ...}`. GREEN: `go test ./internal/odd/...` ok (19 subtests), `go vet` clean, `go test ./...` ok. Real docs: fck-nat-runners 5/5, split-review-phase1 9/9, split-review-phase2 7/7, chat-harness-rework 8/8, chat-context-hardening 4/5 (active T5), reviewer-code-memory 11/11, reviewer-metrics-baseline 2/2, reviewer-remove-query-index 5/5. Known limitation: progress entries that mention several task IDs attach their SHAs to each of them.

- 2026-10-14: T2 done (delegated writer). RED: `ValidateEvidence(commit, "8070b2f")` returned `unknown evidence_type`; progress rule test got `T1 commits = [aaaaaaa bbbbbbb eeeeeee]`; sync stub tests failed (`counts new=0 ... want 4/2/0/0`, `Discover = []`). GREEN: `go test ./...` ok, `go vet ./...` clean. Manual scratch DB (`KB_DB`), source infra: run 1 `fck-nat-runners 5/5`, `split-review-phase1 9/9`, `split-review-phase2 7/7`, new 21 done 21; run 2 new 0 updated 0 done 0 skipped 0; events 63 before and after run 2. Decision: a checked task without commits is closed (task.done) and flagged completion-unverified on its task.update meta (11 of 21 in infra); duplicate feature IDs within a project (worktree copies) resolve to the most advanced copy. Progress entries naming several task IDs no longer attach SHAs (T1 limitation fixed). Size: ~1,300 lines with tests, above the ~400 heuristic because sources, sync, evidence and CLI land together as planned for PR1.
- 2026-10-14: T3 done (delegated writer). RED: `ListFeatures` stub `got 0 features [], want 4`, `CountOtherOpen = 0, want 2`, `alpha backlog = 3, want 0`; TUI `unknown screen` for the features view and `j: featIdx = 0, want 1`; count `active_features = <nil>, want 1`. GREEN: `go test ./...` 259 passed, `go vet ./...` clean, `install-harness.sh` OK. Manual scratch DB (`KB_DB`): infra only → `{"active_features":0,...,"features":[],"text":"0"}` (all 3 infra features complete); plus LAYA-IA-SDK-worktrees → `{"active_features":1,"features":[{"id":"chat-context-hardening","title":"Chat context hardening","project":"laya-sdk","done":4,"total":5,"active":"T5 Measure"}],"text":"1",...}`. Decisions: `kb view` opens on a features screen (active, open, then complete features inside the 7-day done window); enter scopes the 4-column board to a feature (all its done tasks, no window) or to non-ODD tasks, `b` opens the unscoped board, esc returns; `!n` marks unverified done tasks; the bar widget shows icon plus active-feature count (the open-task total stays off the bar) and falls back to icon-only for an older kb. Size: ~1,480 lines with tests, above the ~400 heuristic; it is one PR slice (PR2) as planned.
- 2026-10-14: T4 done (delegated writer). RED: `ValidStatus("someday") = false`, `MoveTask someday: invalid status`, `dry sweep ids = map[], want #1 and #2`; CLI `dry run output missing the stale task`, `--older-than "soon" accepted`, `ParseAge("30d") = 0s`; TUI `footer missing the someday count`; notes `kb notes lost "shipped the someday list"` (output went to os.Stdout, fixed with the filter). GREEN: `go test ./...` 272 passed, `go vet ./...` clean, omarchy `install-harness.sh` OK. Manual scratch DB (`KB_DB`): 2 manual tasks backdated 60d, 1 fresh, 1 ODD task 90d old → `kb someday sweep --dry-run --all` "would park 2" (only the two old manual ones), real sweep "parked 2", `kb list --all` shows fresh + ODD only, `kb someday --all` lists both, `kb count --all` 2, `kb move 1 backlog` brings #1 back. Decision: someday is a real status (valid for `kb move`, not in `AllStatuses`, so never a column); every open query shares one `NOT IN ('done','someday')` clause and migration 0009 rebuilds `v_open_tasks` on `v_task_latest` so `kb count` and the tab counts exclude it; sweep runs in one transaction and never touches `source = odd`. The TUI shows no notes, so only `kb notes` changed; OpenCode-mirrored notes carry no `[engram]` prefix and stay visible.
- 2026-10-14: T5 done (delegated writer). Added `kb sync --project <name>` (RED: `unknown flag: --project`; sync package RED listed the other project's feature). Claude session-start: detect project, `kb sync --project` bounded by `timeout 10`, output discarded, then active features (from `kb count --json --project`) before the open tasks; rules gained an "ODD features are tracked for you" section. RED: harness `session-start did not run kb sync --project proj`; GREEN: `hooks-harness.sh`, `harness.sh`, `stop-hook-harness.sh` OK. OpenCode: first top-level transform per session runs `kb sync --project` once, every transform injects active features before open tasks; procedure gained the ODD rule. RED: 3 new bun tests failed; GREEN: 17 pass. Pre-existing on master, not caused here: `threat.test.ts` fails because the Makefile's omarchy install lines are outside its allowlist (since `c03410d`). Manual: hook against the scratch DB printed `Demo feature (demo-feat) 1/3 · active: T2 Second` above the open tasks. Contract: `integrations/codex/CONTRACT.md` gained a Session Start section (integrations/shared holds only the reconcile schema).

## Next step

User installs (`make install-all`), pushes the PRs, and runs the real sweep (`kb someday sweep --all --dry-run`, then without `--dry-run`).
