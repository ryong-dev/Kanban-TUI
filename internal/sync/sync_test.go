package sync

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/event"
)

const featureDoc = `# Feature board

Feature id: feature-board

## Tasks

- [x] T1 Parser (commit ` + "`aaaaaaa`" + `)
- [x] T2 Sources
- [ ] T3 Sync
- [ ] T4 Board
`

// writeDoc writes an ODD feature doc under root/odd/tasks and returns its path.
func writeDoc(t *testing.T, root, name, content string) string {
	t.Helper()
	dir := filepath.Join(root, "odd", "tasks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func newSyncDB(t *testing.T, root string) *sql.DB {
	t.Helper()
	d := db.OpenTest(t)
	if err := AddSource(d, root, "proj"); err != nil {
		t.Fatalf("AddSource: %v", err)
	}
	return d
}

func countEvents(t *testing.T, d *sql.DB) int {
	t.Helper()
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type syncedTask struct {
	ID                    int64
	Project, Scope, Title string
	Status, Source        string
	OddKey                string
	Evidence, Flag        string
}

// syncedTasks returns every task sync created, keyed by odd_key.
func syncedTasks(t *testing.T, d *sql.DB) map[string]syncedTask {
	t.Helper()
	rows, err := d.Query(`
		SELECT t.id, t.project, COALESCE(t.scope, ''), t.title, t.status, base.source,
		       COALESCE(base.meta_json, ''),
		       COALESCE((SELECT u.meta_json FROM events u
		                 WHERE u.ref_id = t.id AND u.type = 'task.update'
		                   AND u.meta_json IS NOT NULL AND u.meta_json != ''
		                 ORDER BY u.ts DESC, u.id DESC LIMIT 1), '')
		FROM v_task_latest t JOIN events base ON base.id = t.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]syncedTask{}
	for rows.Next() {
		var s syncedTask
		var baseMeta, updMeta string
		if err := rows.Scan(&s.ID, &s.Project, &s.Scope, &s.Title, &s.Status, &s.Source, &baseMeta, &updMeta); err != nil {
			t.Fatal(err)
		}
		var bm struct {
			OddKey string `json:"odd_key"`
		}
		_ = json.Unmarshal([]byte(baseMeta), &bm)
		s.OddKey = bm.OddKey
		if updMeta != "" {
			var um struct {
				Value string `json:"value"`
				Flag  string `json:"flag"`
			}
			_ = json.Unmarshal([]byte(updMeta), &um)
			s.Evidence, s.Flag = um.Value, um.Flag
		}
		out[s.OddKey] = s
	}
	return out
}

func TestRunMapsDocStateToTaskStatus(t *testing.T) {
	root := t.TempDir()
	writeDoc(t, root, "feature-board.md", featureDoc)
	d := newSyncDB(t, root)

	res, err := Run(d, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.New != 4 || res.Done != 2 || res.Updated != 0 || res.Skipped != 0 {
		t.Errorf("counts new=%d done=%d updated=%d skipped=%d, want 4/2/0/0", res.New, res.Done, res.Updated, res.Skipped)
	}
	if len(res.Features) != 1 || res.Features[0].Done != 2 || res.Features[0].Total != 4 {
		t.Fatalf("features = %+v, want one feature at 2/4", res.Features)
	}

	tasks := syncedTasks(t, d)
	tests := []struct {
		key, status, evidence, flag string
	}{
		{"feature-board/T1", event.StatusDone, "aaaaaaa", ""},
		{"feature-board/T2", event.StatusDone, "", event.FlagCompletionUnverified},
		{"feature-board/T3", event.StatusInProgress, "", ""},
		{"feature-board/T4", event.StatusBacklog, "", ""},
	}
	for _, tt := range tests {
		got, ok := tasks[tt.key]
		if !ok {
			t.Errorf("%s: not synced", tt.key)
			continue
		}
		if got.Status != tt.status || got.Evidence != tt.evidence || got.Flag != tt.flag {
			t.Errorf("%s: status=%q evidence=%q flag=%q, want %q %q %q",
				tt.key, got.Status, got.Evidence, got.Flag, tt.status, tt.evidence, tt.flag)
		}
		if got.Source != "odd" || got.Project != "proj" || got.Scope != "feature-board" {
			t.Errorf("%s: source=%q project=%q scope=%q, want odd proj feature-board", tt.key, got.Source, got.Project, got.Scope)
		}
	}
}

func TestRunTwiceAppendsNothing(t *testing.T) {
	root := t.TempDir()
	writeDoc(t, root, "feature-board.md", featureDoc)
	d := newSyncDB(t, root)

	if _, err := Run(d, Options{}); err != nil {
		t.Fatal(err)
	}
	before := countEvents(t, d)
	res, err := Run(d, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if after := countEvents(t, d); after != before {
		t.Errorf("second run appended %d events, want 0", after-before)
	}
	if res.New+res.Updated+res.Done+res.Skipped != 0 {
		t.Errorf("second run counts = %+v, want all zero", res)
	}
}

func TestRunAppendsOnlyObservedChanges(t *testing.T) {
	root := t.TempDir()
	path := writeDoc(t, root, "feature-board.md", featureDoc)
	d := newSyncDB(t, root)
	if _, err := Run(d, Options{}); err != nil {
		t.Fatal(err)
	}

	// T2 gains its commit, T3 is checked with a commit, T4 is renamed.
	changed := `# Feature board

Feature id: feature-board

## Tasks

- [x] T1 Parser (commit ` + "`aaaaaaa`" + `)
- [x] T2 Sources (commit ` + "`bbbbbbb`" + `)
- [x] T3 Sync (commit ` + "`ccccccc`" + `)
- [ ] T4 Feature board
`
	if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	before := countEvents(t, d)
	res, err := Run(d, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.New != 0 || res.Done != 1 || res.Updated != 2 || res.Skipped != 0 {
		t.Errorf("counts new=%d done=%d updated=%d skipped=%d, want 0/1/2/0", res.New, res.Done, res.Updated, res.Skipped)
	}
	// T2: one update clearing the flag. T3: update + done. T4: one title update.
	if got := countEvents(t, d) - before; got != 4 {
		t.Errorf("appended %d events, want 4", got)
	}
	tasks := syncedTasks(t, d)
	if got := tasks["feature-board/T2"]; got.Flag != "" || got.Evidence != "bbbbbbb" {
		t.Errorf("T2 flag=%q evidence=%q, want no flag and bbbbbbb", got.Flag, got.Evidence)
	}
	if got := tasks["feature-board/T3"]; got.Status != event.StatusDone || got.Evidence != "ccccccc" {
		t.Errorf("T3 status=%q evidence=%q, want done with ccccccc", got.Status, got.Evidence)
	}
	if got := tasks["feature-board/T4"]; got.Title != "T4 Feature board" || got.Status != event.StatusInProgress {
		t.Errorf("T4 title=%q status=%q, want renamed and in_progress", got.Title, got.Status)
	}
}

func TestRunSkipsRemovedAndReopenedTasks(t *testing.T) {
	root := t.TempDir()
	path := writeDoc(t, root, "feature-board.md", featureDoc)
	d := newSyncDB(t, root)
	if _, err := Run(d, Options{}); err != nil {
		t.Fatal(err)
	}

	// T1 is unchecked after being done and T4 disappears.
	changed := `# Feature board

Feature id: feature-board

## Tasks

- [ ] T1 Parser
- [x] T2 Sources
- [ ] T3 Sync
`
	if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	before := countEvents(t, d)
	res, err := Run(d, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped != 2 {
		t.Errorf("skipped = %d, want 2", res.Skipped)
	}
	// The unchecked T1 is now the doc's first open task, so T3 is no longer
	// the active one and moves back to backlog: that single update is the
	// only event. T1 and T4 get none.
	if res.Updated != 1 {
		t.Errorf("updated = %d, want 1", res.Updated)
	}
	if got := countEvents(t, d) - before; got != 1 {
		t.Errorf("appended %d events, want 1", got)
	}
	tasks := syncedTasks(t, d)
	if got := tasks["feature-board/T3"].Status; got != event.StatusBacklog {
		t.Errorf("T3 status = %q, want backlog", got)
	}
	if tasks["feature-board/T1"].Status != event.StatusDone {
		t.Errorf("T1 reopened: status %q", tasks["feature-board/T1"].Status)
	}
	if tasks["feature-board/T4"].Status != event.StatusBacklog {
		t.Errorf("T4 changed: status %q", tasks["feature-board/T4"].Status)
	}
}

func TestRunDryRunWritesNothing(t *testing.T) {
	root := t.TempDir()
	writeDoc(t, root, "feature-board.md", featureDoc)
	d := newSyncDB(t, root)

	res, err := Run(d, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.New != 4 {
		t.Errorf("dry run new = %d, want 4", res.New)
	}
	if n := countEvents(t, d); n != 0 {
		t.Errorf("dry run wrote %d events", n)
	}
}

func TestRunNeverWritesDocs(t *testing.T) {
	root := t.TempDir()
	path := writeDoc(t, root, "feature-board.md", featureDoc)
	info, _ := os.Stat(path)
	d := newSyncDB(t, root)
	if _, err := Run(d, Options{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	after, _ := os.Stat(path)
	if string(b) != featureDoc || !after.ModTime().Equal(info.ModTime()) {
		t.Error("sync modified the feature doc")
	}
}

func TestDiscoverSkipsIgnoredDirsAndSymlinks(t *testing.T) {
	root := t.TempDir()
	want := writeDoc(t, filepath.Join(root, "repo"), "a.md", featureDoc)
	writeDoc(t, filepath.Join(root, "repo", "node_modules", "dep"), "b.md", featureDoc)
	writeDoc(t, filepath.Join(root, "repo", "vendor"), "c.md", featureDoc)
	writeDoc(t, filepath.Join(root, ".git"), "d.md", featureDoc)
	writeDoc(t, filepath.Join(root, ".worktrees", "x"), "e.md", featureDoc)
	other := t.TempDir()
	writeDoc(t, other, "f.md", featureDoc)
	if err := os.Symlink(other, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	// A doc outside odd/tasks is not a feature doc.
	if err := os.WriteFile(filepath.Join(root, "repo", "README.md"), []byte(featureDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != want {
		t.Errorf("Discover = %v, want [%s]", got, want)
	}
}

func TestDiscoverFollowsASymlinkedRootOnly(t *testing.T) {
	real := t.TempDir()
	writeDoc(t, real, "a.md", featureDoc)
	elsewhere := t.TempDir()
	writeDoc(t, elsewhere, "b.md", featureDoc)
	if err := os.Symlink(elsewhere, filepath.Join(real, "linked")); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "source")
	if err := os.Symlink(real, root); err != nil {
		t.Fatal(err)
	}

	got, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "odd", "tasks", "a.md")
	if len(got) != 1 || got[0] != want {
		t.Errorf("Discover(symlinked root) = %v, want [%s]", got, want)
	}
}

func TestRunPicksMostAdvancedCopyOfAFeature(t *testing.T) {
	root := t.TempDir()
	writeDoc(t, filepath.Join(root, "a"), "feature-board.md", featureDoc)
	ahead := `# Feature board

Feature id: feature-board

## Tasks

- [x] T1 Parser (commit ` + "`aaaaaaa`" + `)
- [x] T2 Sources
- [x] T3 Sync
- [ ] T4 Board
`
	writeDoc(t, filepath.Join(root, "b"), "feature-board.md", ahead)
	d := newSyncDB(t, root)

	res, err := Run(d, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Features) != 1 || res.Features[0].Done != 3 {
		t.Fatalf("features = %+v, want the 3/4 copy only", res.Features)
	}
	before := countEvents(t, d)
	if _, err := Run(d, Options{}); err != nil {
		t.Fatal(err)
	}
	if after := countEvents(t, d); after != before {
		t.Errorf("worktree copies flip-flop: second run appended %d events", after-before)
	}
}

func TestSourcesRegistry(t *testing.T) {
	d := db.OpenTest(t)
	if err := AddSource(d, "/src/a", "proj"); err != nil {
		t.Fatal(err)
	}
	if err := AddSource(d, "/src/a", "proj"); err == nil {
		t.Error("duplicate source accepted")
	}
	srcs, err := ListSources(d)
	if err != nil || len(srcs) != 1 || srcs[0].Path != "/src/a" || srcs[0].Project != "proj" {
		t.Fatalf("ListSources = %+v, %v", srcs, err)
	}
	if err := RemoveSource(d, "/src/a"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveSource(d, "/src/a"); err == nil {
		t.Error("removing a missing source succeeded")
	}
}

func TestRunWithProjectSyncsOnlyThatProjectsSources(t *testing.T) {
	mine, theirs := t.TempDir(), t.TempDir()
	writeDoc(t, mine, "feature-board.md", featureDoc)
	writeDoc(t, theirs, "feature-board.md", featureDoc)
	d := newSyncDB(t, mine)
	if err := AddSource(d, theirs, "other"); err != nil {
		t.Fatalf("AddSource: %v", err)
	}

	res, err := Run(d, Options{Project: "proj"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Features) != 1 || res.Features[0].Project != "proj" {
		t.Errorf("features = %+v, want only proj's", res.Features)
	}
	for _, task := range syncedTasks(t, d) {
		if task.Project != "proj" {
			t.Errorf("synced a task of project %q: %+v", task.Project, task)
		}
	}
}

func TestRunAdoptsTaskSyncedUnderPositionalID(t *testing.T) {
	root := t.TempDir()
	writeDoc(t, root, "legacy.md", "# Legacy\n\nFeature id: legacy\n\n## Tasks\n\n- [ ] Write the parser\n")
	d := newSyncDB(t, root)
	// A task an older kb synced when ID-less tasks were keyed by position.
	id, err := event.Add(d, event.Insert{
		Type: event.TaskNew, Project: "proj", Scope: "legacy", Title: "Write the parser",
		Source: EventSource, MetaJSON: `{"odd_key":"legacy/#1"}`, Status: event.StatusBacklog,
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := Run(d, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.New != 0 {
		t.Fatalf("New = %d, want 0: the positional task must be adopted", res.New)
	}
	var tasks int
	var key string
	if err := d.QueryRow(`SELECT COUNT(*) FROM events WHERE type = 'task.new'`).Scan(&tasks); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT json_extract(meta_json, '$.odd_key') FROM events
		WHERE ref_id = ? AND type = 'task.update' ORDER BY id DESC LIMIT 1`, id).Scan(&key); err != nil {
		t.Fatalf("adopted task has no update carrying its new key: %v", err)
	}
	if tasks != 1 || key == "legacy/#1" || !strings.HasPrefix(key, "legacy/#") {
		t.Fatalf("tasks = %d, key = %q; want 1 task re-keyed to the title hash", tasks, key)
	}

	before := countEvents(t, d)
	if _, err := Run(d, Options{}); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if after := countEvents(t, d); after != before {
		t.Fatalf("second sync appended %d events, want 0", after-before)
	}
}
