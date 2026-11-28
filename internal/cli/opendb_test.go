package cli_test

import (
	"strconv"
	"testing"

	"github.com/Ryong256/kanban/internal/cli"
	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/event"
	"github.com/Ryong256/kanban/internal/project"
)

// TestCommandsUseTheInjectedDatabase proves commands write to the database the
// test injects rather than opening the one at the default path, and leave it
// open for the test that owns it.
func TestCommandsUseTheInjectedDatabase(t *testing.T) {
	t.Setenv("KB_DB", t.TempDir()+"/default.sqlite")
	d := db.OpenTest(t)

	dir := t.TempDir()
	root := cli.NewTestRoot(d)
	root.SetArgs([]string{"project", "add", "injected", dir})
	if err := root.Execute(); err != nil {
		t.Fatalf("project add: %v", err)
	}
	projects, err := project.List(d)
	if err != nil {
		t.Fatalf("list projects on the injected DB: %v", err)
	}
	if len(projects) != 1 || projects[0].Name != "injected" {
		t.Fatalf("injected DB projects = %+v, want one named injected", projects)
	}

	id, err := event.Add(d, event.Insert{Type: event.TaskNew, Project: "injected", Title: "never real", Source: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	root = cli.NewTestRoot(d)
	root.SetArgs([]string{"rm", strconv.FormatInt(id, 10)})
	if err := root.Execute(); err != nil {
		t.Fatalf("rm: %v", err)
	}
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM events WHERE id = ? OR ref_id = ?`, id, id).Scan(&n); err != nil {
		t.Fatalf("query the injected DB after rm: %v", err)
	}
	if n != 0 {
		t.Errorf("task %d still has %d events in the injected DB", id, n)
	}
}
