package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ryong256/kanban/internal/cli"
	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/project"
)

func TestSyncCmd_reports_features_and_totals(t *testing.T) {
	d := db.OpenTest(t)
	repo := t.TempDir()
	if err := project.Add(d, "repo", repo); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "odd", "tasks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "# F\n\nFeature id: feat-a\n\n## Tasks\n\n- [x] T1 one (`abc1234`)\n- [ ] T2 two\n"
	if err := os.WriteFile(filepath.Join(dir, "feat-a.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "source", "add", repo); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runKB(t, root, "sync"); err != nil {
		t.Fatalf("sync: %v", err)
	}
	got := out.String()
	for _, want := range []string{"repo feat-a 1/2", "new 2", "updated 0", "done 1", "skipped 0"} {
		if !strings.Contains(got, want) {
			t.Errorf("sync output missing %q:\n%s", want, got)
		}
	}

	out.Reset()
	if err := runKB(t, root, "sync", "--json"); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Features []struct {
			Project, Feature string
			Done, Total      int
		}
		New, Updated, Done, Skipped int
	}
	if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
		t.Fatalf("sync --json is not JSON: %v\n%s", err, out.String())
	}
	if len(res.Features) != 1 || res.Features[0].Feature != "feat-a" || res.New+res.Updated+res.Done != 0 {
		t.Errorf("second sync --json = %+v, want one feature and no changes", res)
	}
}

func TestSyncCmd_dry_run_appends_nothing(t *testing.T) {
	d := db.OpenTest(t)
	repo := t.TempDir()
	if err := project.Add(d, "repo", repo); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "odd", "tasks")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "f.md"), []byte("# F\n\n## Tasks\n\n- [ ] T1 one\n"), 0o644)

	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "source", "add", repo); err != nil {
		t.Fatal(err)
	}
	if err := runKB(t, root, "sync", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = d.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n)
	if n != 0 {
		t.Errorf("dry run appended %d events", n)
	}
	if !strings.Contains(out.String(), "dry run") {
		t.Errorf("dry run output does not say so:\n%s", out.String())
	}
}

func TestSyncCmd_project_flag_limits_the_run(t *testing.T) {
	d := db.OpenTest(t)
	doc := "# F\n\nFeature id: feat-%s\n\n## Tasks\n\n- [ ] T1 one\n"
	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	for _, name := range []string{"alpha", "beta"} {
		repo := t.TempDir()
		if err := project.Add(d, name, repo); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(repo, "odd", "tasks")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		body := strings.Replace(doc, "%s", name, 1)
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := runKB(t, root, "source", "add", repo, "--project", name); err != nil {
			t.Fatal(err)
		}
	}
	out.Reset()
	if err := runKB(t, root, "sync", "--project", "alpha"); err != nil {
		t.Fatalf("sync --project: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "alpha feat-alpha 0/1") || strings.Contains(got, "beta") {
		t.Errorf("sync --project alpha output:\n%s", got)
	}
}

func TestSyncCmd_fails_when_a_source_cannot_be_read(t *testing.T) {
	d := db.OpenTest(t)
	good, gone := t.TempDir(), t.TempDir()
	if err := project.Add(d, "good", good); err != nil {
		t.Fatal(err)
	}
	if err := project.Add(d, "gone", gone); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(good, "odd", "tasks")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "f.md"), []byte("# F\n\n## Tasks\n\n- [ ] T1 one\n"), 0o644)

	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	for _, src := range []struct{ path, project string }{{good, "good"}, {gone, "gone"}} {
		if err := runKB(t, root, "source", "add", src.path, "--project", src.project); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	err := runKB(t, root, "sync")
	if err == nil {
		t.Fatalf("sync with a missing source succeeded:\n%s", out.String())
	}
	got := out.String()
	for _, want := range []string{"good f 0/1", "new 1", "errors 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("sync output missing %q:\n%s", want, got)
		}
	}
}

func TestSyncCmd_counts_unreadable_docs_as_warnings(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads files regardless of permissions")
	}
	d := db.OpenTest(t)
	repo := t.TempDir()
	if err := project.Add(d, "repo", repo); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "odd", "tasks")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "ok.md"), []byte("# F\n\n## Tasks\n\n- [ ] T1 one\n"), 0o644)
	locked := filepath.Join(dir, "locked.md")
	_ = os.WriteFile(locked, []byte("# L\n\n## Tasks\n\n- [ ] T1 one\n"), 0o000)

	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "source", "add", repo); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runKB(t, root, "sync"); err != nil {
		t.Fatalf("an unreadable doc must stay a warning, got %v:\n%s", err, out.String())
	}
	got := out.String()
	for _, want := range []string{"warning: " + locked, "errors 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("sync output missing %q:\n%s", want, got)
		}
	}
}
