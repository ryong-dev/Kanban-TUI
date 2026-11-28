package event_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/event"
)

// backdate moves every event of a task (its task.new and all updates) to ts,
// so its last activity is ts.
func backdate(t *testing.T, d *sql.DB, id int64, ts time.Time) {
	t.Helper()
	if _, err := d.Exec(`UPDATE events SET ts = ? WHERE id = ? OR ref_id = ?`, ts.Unix(), id, id); err != nil {
		t.Fatalf("backdate: %v", err)
	}
}

func addTask(t *testing.T, d *sql.DB, in event.Insert) int64 {
	t.Helper()
	if in.Type == "" {
		in.Type = event.TaskNew
	}
	id, err := event.Add(d, in)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	return id
}

func ids(tasks []event.OpenTask) map[int64]bool {
	out := map[int64]bool{}
	for _, t := range tasks {
		out[t.ID] = true
	}
	return out
}

func TestSomeday_is_a_valid_status_but_not_a_board_column(t *testing.T) {
	if !event.ValidStatus(event.StatusSomeday) {
		t.Errorf("ValidStatus(%q) = false, want true", event.StatusSomeday)
	}
	for _, s := range event.AllStatuses() {
		if s == event.StatusSomeday {
			t.Errorf("AllStatuses() includes %q; someday must stay off the board", s)
		}
	}
}

// A someday task is parked, not open: every surface that answers "what is on
// my plate" must leave it out, and only ListSomeday shows it.
func TestSomeday_tasks_leave_every_open_surface(t *testing.T) {
	d := db.OpenTest(t)
	now := time.Now()
	parked := addTask(t, d, event.Insert{Project: "p", Title: "parked", Source: "manual", SessionID: "ses"})
	open := addTask(t, d, event.Insert{Project: "p", Title: "open", Source: "manual", SessionID: "ses"})
	if _, err := event.MoveTask(d, parked, event.StatusSomeday, "test"); err != nil {
		t.Fatalf("MoveTask someday: %v", err)
	}
	backdate(t, d, parked, now.Add(-90*24*time.Hour))
	backdate(t, d, open, now.Add(-90*24*time.Hour))

	list, err := event.ListOpen(d, "p", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(list); got[parked] || !got[open] {
		t.Errorf("ListOpen ids = %v, want only #%d", got, open)
	}
	if n, err := event.CountOpen(d, "p"); err != nil || n != 1 {
		t.Errorf("CountOpen = %d, %v; want 1", n, err)
	}
	if byProj, err := event.CountOpenByProject(d); err != nil || byProj["p"] != 1 {
		t.Errorf("CountOpenByProject = %v, %v; want p=1", byProj, err)
	}
	if n, err := event.CountOtherOpen(d, "p"); err != nil || n != 1 {
		t.Errorf("CountOtherOpen = %d, %v; want 1", n, err)
	}
	board, err := event.ListByStatus(d, "p", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for status, tasks := range board.Board {
		if ids(tasks)[parked] {
			t.Errorf("someday task #%d is on the board in %s", parked, status)
		}
	}
	stale, err := event.ListStale(d, "p", now.Unix(), 7*24*3600, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stale {
		if s.ID == parked {
			t.Errorf("someday task #%d is in the stale review", parked)
		}
	}
	owned, err := event.ListBySession(d, "p", "ses")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range owned {
		if s.ID == parked {
			t.Errorf("someday task #%d is still session-owned work", parked)
		}
	}

	some, err := event.ListSomeday(d, "p")
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(some); len(got) != 1 || !got[parked] {
		t.Errorf("ListSomeday ids = %v, want only #%d", got, parked)
	}
	if n, err := event.CountSomeday(d, ""); err != nil || n != 1 {
		t.Errorf("CountSomeday = %d, %v; want 1", n, err)
	}

	// Moving it back puts it on the board again.
	if _, err := event.MoveTask(d, parked, event.StatusBacklog, "test"); err != nil {
		t.Fatal(err)
	}
	if n, _ := event.CountOpen(d, "p"); n != 2 {
		t.Errorf("CountOpen after move back = %d, want 2", n)
	}
	if some, _ := event.ListSomeday(d, "p"); len(some) != 0 {
		t.Errorf("ListSomeday after move back = %d rows, want 0", len(some))
	}
}

func TestSweepSomeday_moves_only_stale_non_odd_open_tasks(t *testing.T) {
	d := db.OpenTest(t)
	now := time.Now()
	old := now.Add(-60 * 24 * time.Hour)

	staleBacklog := addTask(t, d, event.Insert{Project: "p", Title: "stale backlog", Source: "manual"})
	staleWIP := addTask(t, d, event.Insert{Project: "p", Title: "stale wip", Source: "agent", Status: event.StatusInProgress})
	fresh := addTask(t, d, event.Insert{Project: "p", Title: "fresh", Source: "manual"})
	oddTask := addTask(t, d, event.Insert{Project: "p", Title: "T1 odd", Source: event.SourceODD, Scope: "feat"})
	otherProject := addTask(t, d, event.Insert{Project: "q", Title: "other project", Source: "manual"})
	doneTask := addTask(t, d, event.Insert{Project: "p", Title: "done", Source: "manual"})
	if _, err := event.MoveTask(d, doneTask, event.StatusDone, "test"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{staleBacklog, staleWIP, oddTask, otherProject, doneTask} {
		backdate(t, d, id, old)
	}

	cutoff := now.Add(-30 * 24 * time.Hour).Unix()

	dry, err := event.SweepSomeday(d, "p", cutoff, true, "test")
	if err != nil {
		t.Fatalf("dry sweep: %v", err)
	}
	if got := ids(dry); len(got) != 2 || !got[staleBacklog] || !got[staleWIP] {
		t.Errorf("dry sweep ids = %v, want #%d and #%d", got, staleBacklog, staleWIP)
	}
	if some, _ := event.ListSomeday(d, ""); len(some) != 0 {
		t.Errorf("dry run moved %d tasks, want 0", len(some))
	}

	moved, err := event.SweepSomeday(d, "p", cutoff, false, "test")
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(moved) != 2 {
		t.Errorf("sweep moved %d tasks, want 2", len(moved))
	}
	some, err := event.ListSomeday(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(some); len(got) != 2 || !got[staleBacklog] || !got[staleWIP] {
		t.Errorf("someday ids = %v, want #%d and #%d", got, staleBacklog, staleWIP)
	}
	open, _ := event.ListOpen(d, "", 0)
	if got := ids(open); !got[fresh] || !got[oddTask] || !got[otherProject] {
		t.Errorf("open ids = %v; fresh, odd and other-project tasks must stay", got)
	}

	// A second sweep finds nothing: someday tasks are not swept again.
	again, err := event.SweepSomeday(d, "p", cutoff, false, "test")
	if err != nil || len(again) != 0 {
		t.Errorf("second sweep = %d tasks, %v; want 0", len(again), err)
	}

	// An empty project sweeps every project.
	all, err := event.SweepSomeday(d, "", cutoff, false, "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(all); len(got) != 1 || !got[otherProject] {
		t.Errorf("all-project sweep ids = %v, want only #%d", got, otherProject)
	}
}
