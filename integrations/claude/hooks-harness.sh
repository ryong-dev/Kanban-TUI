#!/usr/bin/env bash
# Runtime harness for the session-start and posttool-memsave hooks.
#
# Both are best-effort and must never break a session, so every failure mode is
# checked here: missing project, wrong tool, unknown observation type, and the
# kill switch.
set -euo pipefail
DIR="$(dirname "$0")"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
LOG="$TMP/kb.log"

# Fake kb: records its argv and answers the two subcommands the hooks call.
cat > "$TMP/kb" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$KB_HARNESS_LOG"
case "$1" in
  detect-project) [[ "${KB_HARNESS_NO_PROJECT:-}" == "1" ]] && exit 1; echo "proj" ;;
  list) printf '%s\n' "${KB_HARNESS_LIST:-#1  a task}" ;;
  note) : ;;
  sync) [[ "${KB_HARNESS_SYNC_FAIL:-}" == "1" ]] && { echo "sync exploded" >&2; exit 1; }
        echo "proj feat-a 2/5"; echo "new 0, updated 0, done 0, skipped 0" ;;
  count) if [[ -n "${KB_HARNESS_COUNT:-}" ]]; then printf '%s\n' "$KB_HARNESS_COUNT"
         else echo '{"active_features":1,"features":[{"id":"feat-a","title":"Feature A","project":"proj","done":2,"total":5,"active":"T3 Build it"}]}'; fi ;;
esac
exit 0
EOF
chmod +x "$TMP/kb"
export PATH="$TMP:$PATH" KB_HARNESS_LOG="$LOG"
fail() { echo "FAIL: $1" >&2; exit 1; }

# --- session-start -------------------------------------------------------
ctx() { printf '{"cwd":"%s"}' "$PWD" | bash "$DIR/session-start.sh" | jq -r '.hookSpecificOutput.additionalContext // ""'; }

# The briefing is built with an unquoted heredoc, so a stray backtick or $( in
# the prose runs as a command and silently truncates what the agent receives.
# Nothing downstream fails, which is why this has to be checked here.
stderr=$(printf '{"cwd":"%s"}' "$PWD" | bash "$DIR/session-start.sh" 2>&1 >/dev/null)
[[ -z "$stderr" ]] || fail "session-start wrote to stderr (shell expansion in the briefing?): $stderr"

out=$(ctx)
[[ -n "$out" ]] || fail "session-start produced no context"
grep -q '#1  a task' <<<"$out" || fail "context omits the open task list"
grep -q -- '--closure' <<<"$out" || fail "context teaches kb add without --closure, which now fails"
grep -q -- '--evidence' <<<"$out" || fail "context teaches kb done without --evidence"

# Every command the briefing teaches must be one kb actually accepts.
grep -qF 'kb note "..."' <<<"$out" || fail "context lost the note command"
grep -qF 'kb move <id>' <<<"$out" || fail "context lost the move command"

# Session start syncs ODD docs for this project only, and never prints the
# sync report into the briefing.
: > "$LOG"; out=$(ctx)
grep -qx 'sync --project proj' "$LOG" || fail "session-start did not run kb sync --project proj: $(cat "$LOG")"
grep -q 'new 0, updated 0' <<<"$out" && fail "sync output leaked into the briefing"

# Active features come before the open task list.
grep -qF 'Feature A (feat-a) 2/5' <<<"$out" || fail "context omits the active feature"
grep -qF 'T3 Build it' <<<"$out" || fail "context omits the feature's active task"
feat_line=$(grep -nF 'Feature A (feat-a)' <<<"$out" | cut -d: -f1)
task_line=$(grep -nF '#1  a task' <<<"$out" | cut -d: -f1)
(( feat_line < task_line )) || fail "active features are not listed before the open tasks"

# Agents must learn that ODD tasks are tracked for them.
grep -q 'ODD' <<<"$out" || fail "context does not explain ODD feature tracking"
grep -qi 'duplicat.*ODD\|ODD.*duplicat' <<<"$out" || fail "context does not forbid duplicating ODD tasks"

# A failing sync must neither break the hook nor write to stderr.
stderr=$(printf '{"cwd":"%s"}' "$PWD" | KB_HARNESS_SYNC_FAIL=1 bash "$DIR/session-start.sh" 2>&1 >/dev/null)
[[ -z "$stderr" ]] || fail "a failing kb sync wrote to stderr: $stderr"
out=$(KB_HARNESS_SYNC_FAIL=1 ctx)
grep -q '#1  a task' <<<"$out" || fail "a failing kb sync dropped the briefing"

# No active features: no features block, the open list still shows.
out=$(KB_HARNESS_COUNT='{"active_features":0,"features":[]}' ctx)
grep -q 'Active features' <<<"$out" && fail "empty feature list still printed a features block"
grep -q '#1  a task' <<<"$out" || fail "no active features dropped the open task list"

# Without a resolvable project nothing is synced.
: > "$LOG"; KB_HARNESS_NO_PROJECT=1 ctx >/dev/null
grep -q '^sync' "$LOG" && fail "session-start synced without a project"

# The task-vs-note rule has to survive even when the board is empty: that is
# exactly when the agent is about to file its first row.
out=$(KB_HARNESS_LIST="no open tasks" ctx)
grep -q 'A TASK is future work' <<<"$out" || fail "empty board dropped the task-vs-note rule"

[[ -z "$(printf '{"cwd":"%s"}' "$PWD" | KB_HOOKS_DISABLED=1 bash "$DIR/session-start.sh")" ]] \
  || fail "KB_HOOKS_DISABLED did not silence session-start"

# --- posttool-memsave ----------------------------------------------------
memsave() {
  printf '{"tool_name":"%s","cwd":"%s","tool_input":{"title":"%s","type":"%s","topic_key":"t"}}' \
    "$1" "$PWD" "${3:-a title}" "$2" | bash "$DIR/posttool-memsave.sh"
}
notes() { grep -c '^note ' "$LOG" 2>/dev/null || true; }

: > "$LOG"; memsave "mcp__engram__mem_save" "bugfix"
[[ "$(notes)" == "1" ]] || fail "a bugfix observation was not mirrored as a note"
grep -q 'note \[engram\]' "$LOG" || fail "mirrored row is not a note"

# mem_save_prompt matches the regex but must never be mirrored.
: > "$LOG"; memsave "mcp__engram__mem_save_prompt" "bugfix"
[[ "$(notes)" == "0" ]] || fail "mem_save_prompt was mirrored"

# Observation types that carry no work are skipped.
: > "$LOG"; memsave "mcp__engram__mem_save" "manual"
[[ "$(notes)" == "0" ]] || fail "an unlisted observation type was mirrored"

# Without a resolvable project, writing would land under the wrong name.
: > "$LOG"; KB_HARNESS_NO_PROJECT=1 memsave "mcp__engram__mem_save" "decision"
[[ "$(notes)" == "0" ]] || fail "wrote a note despite an unresolvable project"

: > "$LOG"; KB_HOOKS_DISABLED=1 memsave "mcp__engram__mem_save" "bugfix"
[[ "$(notes)" == "0" ]] || fail "KB_HOOKS_DISABLED did not silence posttool-memsave"

echo "OK"
