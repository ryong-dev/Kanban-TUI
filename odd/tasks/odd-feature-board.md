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

- [x] T1 ODD doc parser (`internal/odd`): formats A and B, task IDs, checked
      state, commit SHAs. Route: delegated writer. Check: `go test ./internal/odd/...`
      with fixtures from both formats (RED first).
- [ ] T2 Sources and sync: `sources` migration, `kb source add|list|rm`,
      `kb sync`, `commit` evidence type, idempotent event writes. Route: delegated
      writer. Check: `go test ./...`, sync twice yields no new events.
- [ ] T3 Feature board: TUI grouped by feature with n/m and active task;
      `kb count --json` reports active features; bar widget reads it. Route:
      delegated writer. Check: `go test ./internal/tui/... ./internal/cli/...`.
- [ ] T4 Cleanup: `kb someday` (move stale manual tasks off the board, list
      them), `kb notes` hides `[engram]` by default (`--all-sources` shows them).
      Route: delegated writer. Check: `go test ./...`.
- [ ] T5 Hooks: session-start shows active features; sync runs on session start.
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

## Next step

T2 sources and sync.
