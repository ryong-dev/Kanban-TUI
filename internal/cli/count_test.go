package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Ryong256/kanban/internal/cli"
	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/event"
)

func TestCountJSON_reports_active_features_and_keeps_waybar_fields(t *testing.T) {
	d := db.OpenTest(t)
	add := func(in event.Insert) int64 {
		t.Helper()
		id, err := event.Add(d, in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	meta := func(title string) string { return `{"odd_key":"x","feature_title":"` + title + `"}` }

	// Active feature: one done, one in progress, one backlog.
	done := add(event.Insert{Type: event.TaskNew, Project: "infra", Scope: "chat", Source: event.SourceODD,
		Title: "T1 one", MetaJSON: meta("Chat harness"), Status: event.StatusBacklog})
	if _, err := event.MoveTask(d, done, event.StatusDone, "test"); err != nil {
		t.Fatal(err)
	}
	add(event.Insert{Type: event.TaskNew, Project: "infra", Scope: "chat", Source: event.SourceODD,
		Title: "T2 two", MetaJSON: meta("Chat harness"), Status: event.StatusInProgress})
	add(event.Insert{Type: event.TaskNew, Project: "infra", Scope: "chat", Source: event.SourceODD,
		Title: "T3 three", MetaJSON: meta("Chat harness"), Status: event.StatusBacklog})
	// Idle feature: not reported.
	add(event.Insert{Type: event.TaskNew, Project: "infra", Scope: "idle", Source: event.SourceODD,
		Title: "T1 later", MetaJSON: meta("Idle"), Status: event.StatusBacklog})
	add(event.Insert{Type: event.TaskNew, Project: "infra", Title: "manual", Source: "cli"})

	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "count", "--json", "--all"); err != nil {
		t.Fatalf("count: %v", err)
	}
	var got struct {
		Text, Alt, Tooltip, Class string
		ActiveFeatures            *int `json:"active_features"`
		Features                  []struct {
			ID, Title, Project, Active string
			Done, Total                int
		} `json:"features"`
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatalf("count --json is not JSON: %v\n%s", err, out.String())
	}

	// Existing fields keep their meaning: the open-task count.
	if got.Text != "4" || got.Alt != "4" || got.Class != "low" || got.Tooltip == "" {
		t.Errorf("waybar fields changed: %+v", got)
	}
	if got.ActiveFeatures == nil || *got.ActiveFeatures != 1 {
		t.Fatalf("active_features = %v, want 1\n%s", got.ActiveFeatures, out.String())
	}
	if len(got.Features) != 1 {
		t.Fatalf("features = %+v, want only the active one", got.Features)
	}
	f := got.Features[0]
	if f.ID != "chat" || f.Title != "Chat harness" || f.Project != "infra" ||
		f.Done != 1 || f.Total != 3 || f.Active != "T2 two" {
		t.Errorf("feature = %+v", f)
	}
}

func TestCountJSON_without_features_reports_empty_list(t *testing.T) {
	d := db.OpenTest(t)
	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "count", "--json", "--all"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"features":[]`) || !strings.Contains(out.String(), `"active_features":0`) {
		t.Errorf("want an empty features list and zero active_features:\n%s", out.String())
	}
}

func TestCount_text_is_unchanged(t *testing.T) {
	d := db.OpenTest(t)
	if _, err := event.Add(d, event.Insert{Type: event.TaskNew, Project: "p", Title: "x", Source: "cli"}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	root := cli.NewTestRootWithOutput(d, &out, &out)
	if err := runKB(t, root, "count", "--all"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n" {
		t.Errorf("kb count = %q, want %q", out.String(), "1\n")
	}
}
