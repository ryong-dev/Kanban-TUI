package cli_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/Ryong256/kanban/internal/db"
	"github.com/Ryong256/kanban/internal/event"
)

type listJSON struct {
	SchemaVersion int `json:"schema_version"`
	Tasks         []struct {
		ID          int64  `json:"id"`
		Project     string `json:"project"`
		Scope       string `json:"scope"`
		Title       string `json:"title"`
		Body        string `json:"body"`
		Status      string `json:"status"`
		Flag        string `json:"flag"`
		Created     int64  `json:"created"`
		Updated     int64  `json:"updated"`
		StatusSince int64  `json:"status_since"`
	} `json:"tasks"`
}

func decodeList(t *testing.T, out string) listJSON {
	t.Helper()
	var got listJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	return got
}

func TestListCmd_json_emits_every_task_field(t *testing.T) {
	d := db.OpenTest(t)
	id, _ := event.Add(d, event.Insert{
		Type: event.TaskNew, Project: "proj", Scope: "auth", Title: "Rotate keys", Body: "before friday",
		Source: "test", Status: event.StatusInProgress,
	})
	_, _ = event.Add(d, event.Insert{Type: event.TaskNew, Project: "elsewhere", Title: "Other", Source: "test"})

	out, err := runList(t, d, "--project", "proj", "--json")
	if err != nil {
		t.Fatalf("list --json: %v", err)
	}
	got := decodeList(t, out)
	if got.SchemaVersion != 1 || len(got.Tasks) != 1 {
		t.Fatalf("want schema 1 with one task, got %+v", got)
	}
	task := got.Tasks[0]
	if task.ID != id || task.Project != "proj" || task.Scope != "auth" || task.Title != "Rotate keys" ||
		task.Body != "before friday" || task.Status != event.StatusInProgress || task.Flag != "" {
		t.Errorf("unexpected task: %+v", task)
	}
	if task.Created == 0 || task.Updated < task.Created || task.StatusSince == 0 {
		t.Errorf("timestamps missing: %+v", task)
	}
}

func TestListCmd_json_with_no_tasks_is_an_empty_list(t *testing.T) {
	d := db.OpenTest(t)
	out, err := runList(t, d, "--project", "proj", "--json")
	if err != nil {
		t.Fatalf("list --json: %v", err)
	}
	if out != "{\"schema_version\":1,\"tasks\":[]}\n" {
		t.Errorf("want an empty task list, got %q", out)
	}
}

func TestListCmd_json_composes_with_filters(t *testing.T) {
	d, cache, _ := seedFindable(t)
	out, err := runList(t, d, "--all", "--search", "cache", "--limit", "1", "--json")
	if err != nil {
		t.Fatalf("list --json: %v", err)
	}
	if got := decodeList(t, out); len(got.Tasks) != 1 {
		t.Errorf("limit not applied: %+v", got)
	}
	out, err = runList(t, d, "--project", "proj", "--json", strconv.FormatInt(cache, 10))
	if err != nil {
		t.Fatalf("list --json <id>: %v", err)
	}
	if got := decodeList(t, out); len(got.Tasks) != 1 || got.Tasks[0].ID != cache {
		t.Errorf("id lookup not applied: %+v", got)
	}
	if _, err := runList(t, d, "--all", "--json", "999999"); err == nil {
		t.Error("an unknown id must still fail with --json")
	}
}
