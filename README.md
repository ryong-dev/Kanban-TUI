# kb — personal kanban

Event-sourced personal kanban with optional automation adapters for Claude Code and OpenCode.

## Why

Per-project `TODO.md` files lose tasks that emerge mid-session and the *evolution* of how scope changed. `kb` centralizes this across all projects and surfaces it passively in waybar so you don't have to go looking.

## Model

Append-only event log, not a mutable task list. State is reconstructed from events.

| Event type     | Meaning                                        |
| -------------- | ---------------------------------------------- |
| `task.new`     | Task discovered                                 |
| `task.done`    | Task completed (refs the `task.new` id)         |
| `task.update`  | Task updated (refs the `task.new` id)           |
| `scope.shift`  | Pivoted from one direction to another           |
| `scope.expand` | Initial scope grew to cover something new       |
| `note`         | Something that happened; no status, never on the board |

A task is future work with a checkable done condition. A note is a record of
something already finished — a merged PR, a confirmed root cause, a decision.
Notes stay out of `kb list`, `kb count`, and the board, so recording history
never inflates the backlog.

A task nobody will touch soon can be parked with status `someday`. It keeps its
history but leaves the board, `kb list`, `kb count` and the reconcile stale
review; `kb someday` lists parked tasks, `kb someday sweep` parks every manual
task idle past a threshold, and `kb move <id> backlog` brings one back. Tasks
synced from ODD docs are never swept.

## Install

```
go install github.com/Ryong256/kanban/cmd/kb@latest
kb init
```

Requires Go 1.26+. Binary lands in `$GOBIN` (usually `~/go/bin` or `~/.local/bin` if you set `GOBIN`).

## Architecture

`kb` core is host-neutral. The CLI, event store, project detection, and TUI do
not depend on an AI host. Automation lives at the host boundary and invokes the
same public CLI commands a person can run.

| Layer | Responsibility |
| ----- | -------------- |
| `kb` core | Project-scoped tasks, notes, events, storage, and TUI |
| Claude Code adapter | Existing `PostToolUse` passive capture and `Stop` audit lifecycle |
| OpenCode adapter | System guidance, idle audit turn, and Engram memory mirroring |

The adapters are independent. Installing OpenCode support does not remove or
modify Claude Code behavior, and the OpenCode adapter does not modify the
Engram plugin.

## Automation adapters

### Claude Code

Existing Claude Code hooks remain compatible. `SessionStart` runs
`kb sync --project <name>` for the session's project (silent, best-effort) and
briefs the agent with its active ODD features, then its open tasks and the
task-versus-note rules; it tells the agent that ODD tasks are tracked
automatically and must not be duplicated as kb tasks. `PostToolUse` mirrors
supported Engram `mem_save` calls into `kb`, while `Stop` asks the agent to
audit tasks and scope before ending. Claude Code owns that hook lifecycle and configuration;
the OpenCode installer below does not touch it.

### OpenCode

The repository-owned plugin source is
[`integrations/opencode/kanban.ts`](integrations/opencode/kanban.ts). Install it
for the current user with:

```sh
make install-opencode
```

The target copies the plugin to
`${XDG_CONFIG_HOME:-$HOME/.config}/opencode/plugins/kanban.ts`, creating only
the plugin directory it needs. OpenCode 1.18.16 discovers TypeScript files in
that directory automatically, so no `opencode.json` edit is required.

Quit and restart OpenCode after installation. Plugins are loaded at startup and
an already-running process will not see the new file.

OpenCode has a different lifecycle from Claude Code:

- The first top-level system transform of a session runs
  `kb sync --project <name>` once, quietly and best-effort, bounded to 10
  seconds like the Claude hook.
- Every top-level system transform receives the project's active ODD features
  (from `kb count --json`), its open tasks and the task-versus-note procedure,
  including after later turns or compaction. The procedure says ODD tasks are
  tracked automatically and must not be duplicated as kb tasks.
- The first top-level `session.idle` refreshes tasks and dispatches one synthetic
  audit turn. Child sessions are ignored and a failed dispatch may retry on the
  next idle event.
- Successful `engram_mem_save` calls for bug fixes, decisions, architecture,
  discoveries, patterns, and configuration are mirrored as `kb note` entries.
  Prompt saves, preferences, and unknown types are not mirrored.
- Project detection is explicit. If `kb detect-project` returns no project, the
  adapter stops and never runs an unscoped `kb list`.

Set `KB_HOOKS_DISABLED=1` before starting OpenCode to disable the adapter. A
missing `kb` binary, failed project detection, or adapter subprocess error is a
best-effort no-op and does not interrupt OpenCode.

## Commands

```
kb init                     create db at ~/.local/share/kanban/db.sqlite
kb add <title>              add a task manually
kb note <title>             record something that happened (never hits the board)
kb list | kb today          show open tasks
kb list --json              same tasks as schema-v1 JSON, for tools ({"schema_version":1,"tasks":[...]})
kb notes                    show recent notes ([engram] mirrors hidden; --engram shows them)
kb done <id>                mark a task done
kb rm <id...>               delete a task or note permanently
kb demote <id...>           reclassify a task as a note
kb move <id> <status>       move task between columns (backlog, in_progress, testing, done, someday)
kb someday                  list tasks parked off the board
kb someday sweep            park open tasks idle for 30d (--older-than, --dry-run; ODD tasks never move;
                            needs a project or --all)
kb event --type=... ...     generic event (used by hooks)
kb count                    print open count (--json adds active features, for bars)
kb scope <name>             timeline for a scope
kb project add|list|rm      manage project registry (rm --purge deletes its events)
kb source add|list|rm       manage the directories kb sync scans
kb sync [--project <name>] [--dry-run] [--json]
                            ingest ODD feature docs from registered sources
```

## ODD feature docs

`kb sync` reads Organic Driven Development feature docs (`odd/tasks/*.md`)
instead of waiting for tasks to be filed by hand. Register a scan root once,
for a project that is already in the registry:

```
kb source add ~/Projects/Work/infra --project infra   # --project defaults to the project containing the path
kb sync
```

Every doc under a source (skipping `.git`, `node_modules`, `vendor`, hidden
directories and symlinks below the source; a source that is itself a symlink is
followed) becomes a feature: its tasks land as kb tasks with source `odd` and
the feature ID as scope. A checked task is done, with the
commit SHAs the doc records as `commit` evidence; a checked task with no commit
is closed but flagged `completion-unverified`. The first open task of a started
feature is in progress and the rest are backlog. Sync appends events only on an
observed change, so running it twice appends nothing; it never writes to the
docs, and it never deletes or reopens a task that left its doc or was
unchecked after done (those count as `skipped`).

A doc that cannot be read is reported as a warning and counted under `errors`
in the summary. A registered source that is missing or unreadable is also
counted, and makes `kb sync` exit non-zero once the other sources are synced.

`kb done <id> --evidence 8070b2f,c1c589f` closes a task that declared the
`commit` evidence type.

## TUI

Run `kb view` (alias `kb v`) to open the board. It starts on **features**: one
row per synced ODD feature with its progress bar and `done/total`, the task in
progress, and `!n` when n of its done tasks are `completion-unverified`.
Features with an active task come first, then open ones, then those completed
in the last 7 days, each most recent first. The selected feature's ID and full
title sit under the list. A last row, `Other tasks (n)`, holds everything that
did not come from an ODD doc.

`enter` opens the 4-column board scoped to the selected feature (all of its done
tasks shown) or to the other tasks; `esc` goes back. `b` opens the unscoped
board. Project tabs sit at the bottom (`tab`/`shift+tab`), and on the All tab a
colored bar marks each row's project.

On the board: vim-style navigation (`h/j/k/l`), `1-4` to send the selected task
to a column, `H/L` to move it one column over, `/` to filter, `d` to delete a
task, `n` to turn it into a note, `D` to delete the active project. Press `?`
for the full keymap. Use `-a` to view across all projects, `-p <name>` to scope
to a specific project.

The focused column takes about half the width so its titles stay readable, and
the rest render as a preview. `IN PROGRESS` and `TESTING` carry WIP limits and
turn red when breached; tasks in them show how long they have sat there. `DONE`
shows the last 7 days — the all-time count lives in the header as `N older`.
A `~` marks a task whose scope has `scope.shift`/`scope.expand` events.

`kb count --json` keeps waybar's `text`/`alt`/`tooltip`/`class` open-task
fields and adds `active_features` plus a `features` array (`id`, `title`,
`project`, `done`, `total`, `active`) for features with a task in progress. The
Omarchy bar widget in `integrations/omarchy` shows that number.

## Storage

`~/.local/share/kanban/db.sqlite` — SQLite, append-only events table with materialized views for current state.

## License

MIT — see [LICENSE](LICENSE).
