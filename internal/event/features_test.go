package event_test

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/event"
)

// oddTask files one task the way kb sync does: source odd, the feature ID as
// scope, feature_title in the task.new metadata.
type oddTask struct {
	status     string
	unverified bool
}

func addFeature(t *testing.T, d *sql.DB, project, id, title string, ts time.Time, tasks ...oddTask) {
	t.Helper()
	meta, _ := json.Marshal(map[string]any{"odd_key": id, "feature_title": title})
	for i, task := range tasks {
		taskTitle := id + " task " + string(rune('A'+i))
		taskID, err := event.Add(d, event.Insert{
			Type: event.TaskNew, Project: project, Scope: id, Source: event.SourceODD,
			Title: taskTitle, MetaJSON: string(meta), Status: task.status,
		})
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		if task.status == event.StatusDone {
			updMeta := map[string]any{"odd_key": id, "feature_title": title}
			if task.unverified {
				updMeta["flag"] = event.FlagCompletionUnverified
			}
			b, _ := json.Marshal(updMeta)
			for _, typ := range []event.Type{event.TaskUpdate, event.TaskDone} {
				if _, err := event.Add(d, event.Insert{
					Type: typ, Project: project, Scope: id, Source: event.SourceODD,
					Title: taskTitle, RefID: taskID, MetaJSON: string(b), Status: event.StatusDone,
				}); err != nil {
					t.Fatalf("Add %s: %v", typ, err)
				}
			}
		}
	}
	if _, err := d.Exec(`UPDATE events SET ts = ? WHERE project = ? AND scope = ?`,
		ts.Unix(), project, id); err != nil {
		t.Fatalf("backdate: %v", err)
	}
}

func TestListFeatures_orders_active_then_idle_then_recent_complete(t *testing.T) {
	d := db.OpenTest(t)
	now := time.Now()
	done := oddTask{status: event.StatusDone}
	unverified := oddTask{status: event.StatusDone, unverified: true}
	active := oddTask{status: event.StatusInProgress}
	backlog := oddTask{status: event.StatusBacklog}

	addFeature(t, d, "p", "zeta", "Zeta older active", now.Add(-48*time.Hour), done, active)
	addFeature(t, d, "p", "alpha", "Alpha newest active", now.Add(-time.Hour), done, active, backlog)
	addFeature(t, d, "p", "beta", "Beta idle", now.Add(-2*time.Hour), unverified, backlog)
	addFeature(t, d, "p", "gamma", "Gamma complete", now.Add(-3*time.Hour), done, unverified)
	addFeature(t, d, "p", "delta", "Delta complete long ago", now.Add(-30*24*time.Hour), done)
	addFeature(t, d, "q", "other", "Other project", now, active)
	if _, err := event.Add(d, event.Insert{
		Type: event.TaskNew, Project: "p", Title: "manual", Source: "cli",
	}); err != nil {
		t.Fatal(err)
	}

	got, err := event.ListFeatures(d, "p", 7*24*time.Hour)
	if err != nil {
		t.Fatalf("ListFeatures: %v", err)
	}

	type row struct {
		id, title, active   string
		done, total, unverf int
	}
	want := []row{
		{"alpha", "Alpha newest active", "alpha task B", 1, 3, 0},
		{"zeta", "Zeta older active", "zeta task B", 1, 2, 0},
		{"beta", "Beta idle", "", 1, 2, 1},
		{"gamma", "Gamma complete", "", 2, 2, 1},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d features %+v, want %d", len(got), got, len(want))
	}
	for i, w := range want {
		g := got[i]
		r := row{g.ID, g.Title, g.Active, g.Done, g.Total, g.Unverified}
		if r != w {
			t.Errorf("feature %d = %+v, want %+v", i, r, w)
		}
		if g.Project != "p" {
			t.Errorf("feature %d project = %q, want p", i, g.Project)
		}
	}
	if got[0].ActiveID == 0 {
		t.Error("active feature carries no ActiveID")
	}
	if got[0].LastTS != now.Add(-time.Hour).Unix() {
		t.Errorf("alpha LastTS = %d, want %d", got[0].LastTS, now.Add(-time.Hour).Unix())
	}

	all, err := event.ListFeatures(d, "", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 5 || all[0].ID != "other" || all[0].Project != "q" {
		t.Errorf("all projects: got %+v, want 5 features led by q/other", all)
	}
}

func TestListFeatures_title_follows_newest_metadata(t *testing.T) {
	d := db.OpenTest(t)
	addFeature(t, d, "p", "f", "Old title", time.Now().Add(-time.Hour), oddTask{status: event.StatusBacklog})
	var id int64
	if err := d.QueryRow(`SELECT id FROM events WHERE type = 'task.new' AND scope = 'f'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := event.Add(d, event.Insert{
		Type: event.TaskUpdate, Project: "p", Scope: "f", Source: event.SourceODD, RefID: id, Title: "f task A",
		MetaJSON: `{"odd_key":"f/T1","feature_title":"New title"}`, Status: event.StatusBacklog,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := event.ListFeatures(d, "p", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "New title" {
		t.Errorf("got %+v, want one feature titled %q", got, "New title")
	}
}

func TestCountOtherOpen_and_filtered_board(t *testing.T) {
	d := db.OpenTest(t)
	now := time.Now()
	addFeature(t, d, "p", "alpha", "Alpha", now, oddTask{status: event.StatusDone},
		oddTask{status: event.StatusInProgress})
	addFeature(t, d, "p", "beta", "Beta", now, oddTask{status: event.StatusBacklog})
	for _, title := range []string{"manual one", "manual two"} {
		if _, err := event.Add(d, event.Insert{
			Type: event.TaskNew, Project: "p", Title: title, Source: "cli",
		}); err != nil {
			t.Fatal(err)
		}
	}

	n, err := event.CountOtherOpen(d, "p")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("CountOtherOpen = %d, want 2", n)
	}

	feat, err := event.ListByStatusFiltered(d, "p",
		event.BoardFilter{Scope: "alpha", Source: event.SourceODD}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(feat.Board[event.StatusInProgress]); got != 1 {
		t.Errorf("alpha in progress = %d, want 1", got)
	}
	if got := len(feat.Board[event.StatusDone]); got != 1 || feat.DoneTotal != 1 {
		t.Errorf("alpha done = %d (total %d), want 1", got, feat.DoneTotal)
	}
	if got := len(feat.Board[event.StatusBacklog]); got != 0 {
		t.Errorf("alpha backlog = %d, want 0 (beta must not leak in)", got)
	}

	other, err := event.ListByStatusFiltered(d, "p",
		event.BoardFilter{ExcludeSource: event.SourceODD}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(other.Board[event.StatusBacklog]); got != 2 {
		t.Errorf("other backlog = %d, want the 2 manual tasks", got)
	}
	if got := len(other.Board[event.StatusInProgress]) + other.DoneTotal; got != 0 {
		t.Errorf("other board holds %d odd tasks, want 0", got)
	}
}
