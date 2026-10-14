package cli_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ryong256/kanban/internal/cli"
	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/event"
)

func TestSomedaySweep_parks_stale_manual_tasks_and_move_brings_them_back(t *testing.T) {
	d := db.OpenTest(t)
	add := func(in event.Insert) int64 {
		t.Helper()
		in.Type = event.TaskNew
		id, err := event.Add(d, in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	stale := add(event.Insert{Project: "p", Title: "forgotten idea", Source: "manual"})
	fresh := add(event.Insert{Project: "p", Title: "current work", Source: "manual"})
	odd := add(event.Insert{Project: "p", Title: "T1 odd task", Source: event.SourceODD, Scope: "feat"})
	old := time.Now().Add(-45 * 24 * time.Hour).Unix()
	for _, id := range []int64{stale, odd} {
		if _, err := d.Exec(`UPDATE events SET ts = ? WHERE id = ? OR ref_id = ?`, old, id, id); err != nil {
			t.Fatal(err)
		}
	}

	run := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		root := cli.NewTestRootWithOutput(d, &out, &out)
		if err := runKB(t, root, args...); err != nil {
			t.Fatalf("kb %s: %v\n%s", strings.Join(args, " "), err, out.String())
		}
		return out.String()
	}

	dry := run("someday", "sweep", "--older-than", "30d", "--dry-run", "--all")
	t.Logf("dry run:\n%s", dry)
	if !strings.Contains(dry, "forgotten idea") || !strings.Contains(dry, "dry run: would park 1") {
		t.Errorf("dry run output missing the stale task or its summary:\n%s", dry)
	}
	if strings.Contains(dry, "current work") || strings.Contains(dry, "T1 odd task") {
		t.Errorf("dry run lists a fresh or ODD task:\n%s", dry)
	}
	if n, _ := event.CountSomeday(d, ""); n != 0 {
		t.Fatalf("dry run parked %d tasks", n)
	}

	swept := run("someday", "sweep", "--all")
	if !strings.Contains(swept, "parked 1") {
		t.Errorf("sweep summary = %q, want parked 1", swept)
	}
	list := run("list", "--all")
	if strings.Contains(list, "forgotten idea") {
		t.Errorf("kb list still shows the parked task:\n%s", list)
	}
	if !strings.Contains(list, "current work") || !strings.Contains(list, "T1 odd task") {
		t.Errorf("kb list lost a task that must stay:\n%s", list)
	}
	some := run("someday", "--all")
	if !strings.Contains(some, fmt.Sprintf("#%d", stale)) || !strings.Contains(some, "forgotten idea") {
		t.Errorf("kb someday does not list the parked task:\n%s", some)
	}

	run("move", fmt.Sprint(stale), "backlog")
	if !strings.Contains(run("list", "--all"), "forgotten idea") {
		t.Errorf("kb move <id> backlog did not bring the task back")
	}
	if got := run("someday", "--all"); !strings.Contains(got, "no someday tasks") {
		t.Errorf("kb someday after move back = %q, want no someday tasks", got)
	}
	_ = fresh
}

func TestSomedaySweep_rejects_a_bad_threshold(t *testing.T) {
	d := db.OpenTest(t)
	for _, bad := range []string{"soon", "-3d", "0d"} {
		var out strings.Builder
		root := cli.NewTestRootWithOutput(d, &out, &out)
		if err := runKB(t, root, "someday", "sweep", "--all", "--older-than", bad); err == nil {
			t.Errorf("--older-than %q accepted, want an error", bad)
		}
	}
}

func TestParseAge(t *testing.T) {
	tests := []struct {
		in   string
		want time.Duration
	}{
		{"30d", 30 * 24 * time.Hour},
		{"2w", 14 * 24 * time.Hour},
		{"36h", 36 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := cli.ParseAge(tt.in)
			if err != nil || got != tt.want {
				t.Errorf("ParseAge(%q) = %v, %v; want %v", tt.in, got, err, tt.want)
			}
		})
	}
}

func TestSomedaySweep_requires_a_project_or_all(t *testing.T) {
	d := db.OpenTest(t)
	stale, err := event.Add(d, event.Insert{Type: event.TaskNew, Project: "p", Title: "forgotten idea", Source: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-45 * 24 * time.Hour).Unix()
	if _, err := d.Exec(`UPDATE events SET ts = ? WHERE id = ? OR ref_id = ?`, old, stale, stale); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KB_PROJECT", "")
	t.Chdir(t.TempDir()) // no registered project, no git root

	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	err = runKB(t, root, "someday", "sweep")
	if err == nil {
		t.Fatalf("sweep outside a project succeeded:\n%s", out.String())
	}
	if !strings.Contains(err.Error(), "--all") || !strings.Contains(err.Error(), "--project") {
		t.Errorf("error %q should hint at --project and --all", err)
	}
	someday, err := event.ListSomeday(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(someday) != 0 {
		t.Errorf("a refused sweep parked %d task(s)", len(someday))
	}
}
