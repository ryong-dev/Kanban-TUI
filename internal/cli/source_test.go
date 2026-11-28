package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ryong256/kanban/internal/cli"
	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/project"
)

func runKB(t *testing.T, root interface {
	SetArgs([]string)
	Execute() error
}, args ...string) error {
	t.Helper()
	root.SetArgs(args)
	return root.Execute()
}

func TestSourceAdd_defaults_project_from_registry(t *testing.T) {
	d := db.OpenTest(t)
	repo := t.TempDir()
	if err := project.Add(d, "repo", repo); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "source", "add", filepath.Join(repo, "sub")); err != nil {
		t.Fatalf("source add: %v", err)
	}
	out.Reset()
	if err := runKB(t, root, "source", "list"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), filepath.Join(repo, "sub")) || !strings.Contains(out.String(), "repo") {
		t.Errorf("source list = %q, want the path and its project", out.String())
	}
}

func TestSourceAdd_makes_path_absolute(t *testing.T) {
	d := db.OpenTest(t)
	repo := t.TempDir()
	if err := project.Add(d, "repo", repo); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "source", "add", "."); err != nil {
		t.Fatalf("source add .: %v", err)
	}
	var path string
	if err := d.QueryRow(`SELECT path FROM sources`).Scan(&path); err != nil {
		t.Fatal(err)
	}
	if path != repo {
		t.Errorf("stored path = %q, want %q", path, repo)
	}
}

func TestSourceAdd_requires_a_registered_project(t *testing.T) {
	d := db.OpenTest(t)
	dir := t.TempDir()
	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)

	err := runKB(t, root, "source", "add", dir)
	if err == nil || !strings.Contains(err.Error(), "--project") {
		t.Errorf("unregistered path: err = %v, want a hint to pass --project", err)
	}
	err = runKB(t, root, "source", "add", dir, "--project", "ghost")
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("unknown project: err = %v, want it rejected", err)
	}
	if names, _ := project.Names(d); len(names) != 0 {
		t.Errorf("source add registered projects %v; adapters must not auto-register", names)
	}
}

func TestSourceAdd_rejects_a_missing_directory(t *testing.T) {
	d := db.OpenTest(t)
	repo := t.TempDir()
	if err := project.Add(d, "repo", repo); err != nil {
		t.Fatal(err)
	}
	root := cli.NewTestRoot(d)
	if err := runKB(t, root, "source", "add", filepath.Join(repo, "missing")); err == nil {
		t.Error("source add accepted a directory that does not exist")
	}
}

func TestSourceRm(t *testing.T) {
	d := db.OpenTest(t)
	dir := t.TempDir()
	if err := project.Add(d, "p", dir); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "source", "add", dir); err != nil {
		t.Fatal(err)
	}
	if err := runKB(t, root, "source", "rm", dir); err != nil {
		t.Fatalf("source rm: %v", err)
	}
	if err := runKB(t, root, "source", "rm", dir); err == nil {
		t.Error("removing a missing source succeeded")
	}
}
