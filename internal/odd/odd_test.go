package odd

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func parseFixture(t *testing.T, name string) Feature {
	t.Helper()
	path := filepath.Join("testdata", name)
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	feat, err := Parse(f, path)
	if err != nil {
		t.Fatalf("Parse(%s): %v", path, err)
	}
	return feat
}

func TestParseFixtures(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		want    Feature
	}{
		{
			name:    "flat tasks with progress-line evidence",
			fixture: "flat.md",
			want: Feature{
				ID:    "flat",
				Title: "Garden irrigation timers",
				Path:  "testdata/flat.md",
				Tasks: []Task{
					{ID: "C1", Title: "Mount the valve box; record the wiring in `docs/valves.md`. Verify the box at `abc1234`.", Done: true, Commits: []string{"abc1234"}},
					{ID: "C2", Title: "Swap the controller: the old unit moves to the shed.", Done: true, Commits: []string{"bcd2345", "abc1234", "ccccccc"}},
					{ID: "P2.1", Title: "Calibrate the flow sensor"},
					{ID: "#4", Title: "Label every zone by hand"},
					{ID: "C4", Title: "Remove the manual tap.", Done: true, Commits: []string{"d594c4c"}},
				},
			},
		},
		{
			name:    "sectioned tasks grouping sub-items",
			fixture: "sectioned.md",
			want: Feature{
				ID:    "bakery-orders",
				Title: "Bakery ordering rework",
				Path:  "testdata/sectioned.md",
				Tasks: []Task{
					{ID: "T1", Title: "Durable carts", Done: true, Commits: []string{"2e49fbbb", "1111111"}},
					{ID: "T2", Title: "Pickup slots", Commits: []string{"0ed9e5a1"}},
					{ID: "T2b", Title: "Record the paid amount", Done: true, Commits: []string{"7ba15695"}},
					{ID: "T3", Title: "Loyalty stamps"},
				},
			},
		},
		{
			name:    "bold ids across slices",
			fixture: "slices.md",
			want: Feature{
				ID:    "slices",
				Title: "pastry-catalog",
				Path:  "testdata/slices.md",
				Tasks: []Task{
					{ID: "T1", Title: "RED for the search. Write tests for `find_pastry`", Done: true},
					{ID: "T2", Title: "GREEN: implement `find_pastry` on `Catalog`, with", Done: true, Commits: []string{"67f4ccf"}},
					{ID: "T3", Title: "Prompt wording."},
					{ID: "S2-T1", Title: "RED: tests for `loadIndex`.", Done: true, Commits: []string{"4a4a37d"}},
					{ID: "S2-T2", Title: "GREEN: implement `index.ts`."},
				},
			},
		},
		{
			name:    "multi-line items with indented continuation",
			fixture: "multiline.md",
			want: Feature{
				ID:    "kite-shop",
				Title: "kite-shop",
				Path:  "testdata/multiline.md",
				Tasks: []Task{
					{ID: "T1", Title: "Kite parser (`internal/kite`): frames and tails. Route: delegated", Done: true},
					{ID: "T2", Title: "Kite sync: idempotent writes. Route: delegated"},
					{ID: "T3", Title: "Kite board."},
				},
			},
		},
		{
			name:    "empty document",
			fixture: "empty.md",
			want:    Feature{ID: "empty", Path: "testdata/empty.md"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseFixture(t, tt.fixture)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Parse(%s)\n got  %#v\n want %#v", tt.fixture, got, tt.want)
			}
		})
	}
}

func TestProgressAndActive(t *testing.T) {
	tests := []struct {
		fixture    string
		done       int
		total      int
		activeID   string
		wantActive bool
	}{
		{fixture: "flat.md", done: 3, total: 5, activeID: "P2.1", wantActive: true},
		{fixture: "sectioned.md", done: 2, total: 4, activeID: "T2", wantActive: true},
		{fixture: "slices.md", done: 3, total: 5, activeID: "T3", wantActive: true},
		{fixture: "multiline.md", done: 1, total: 3, activeID: "T2", wantActive: true},
		{fixture: "empty.md", done: 0, total: 0},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			feat := parseFixture(t, tt.fixture)
			done, total := feat.Progress()
			if done != tt.done || total != tt.total {
				t.Errorf("Progress() = %d/%d, want %d/%d", done, total, tt.done, tt.total)
			}
			active, ok := feat.Active()
			if ok != tt.wantActive || active.ID != tt.activeID {
				t.Errorf("Active() = (%q, %v), want (%q, %v)", active.ID, ok, tt.activeID, tt.wantActive)
			}
		})
	}
}

func TestActiveEdgeCases(t *testing.T) {
	tests := []struct {
		name  string
		tasks []Task
		want  bool
	}{
		{name: "no tasks", tasks: nil},
		{name: "nothing started", tasks: []Task{{ID: "T1"}, {ID: "T2"}}},
		{name: "all done", tasks: []Task{{ID: "T1", Done: true}, {ID: "T2", Done: true}}},
		{name: "started", tasks: []Task{{ID: "T1", Done: true}, {ID: "T2"}}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, ok := (Feature{Tasks: tt.tasks}).Active(); ok != tt.want {
				t.Errorf("Active() ok = %v, want %v", ok, tt.want)
			}
		})
	}
}

func TestParseMalformedNeverPanics(t *testing.T) {
	inputs := []string{
		"- [x]",
		"- [ ] ",
		"## Tasks\n- [x]\n- [",
		"## Tasks\n### \n- [x] **\n",
		"## Tasks\n```\n- [x] T1 unclosed fence",
		"#\n##\n###\nFeature id:\n## Progress\n- T1 `abc1234`",
		"\x00\xff\xfe## Tasks\n- [x] T1 \xff",
		strings.Repeat("#", 5000) + " Tasks\n- [x] T1 deep",
		"## Tasks\n" + strings.Repeat("x", 200000) + "\n- [x] T1 after a long line",
	}
	for i, in := range inputs {
		if _, err := Parse(strings.NewReader(in), "x.md"); err != nil {
			t.Errorf("input %d: unexpected error %v", i, err)
		}
	}
}

func TestParseFeatureIDFallsBackToStem(t *testing.T) {
	feat, err := Parse(strings.NewReader("# Title\n\nFeature id: `quoted-id` · more\n"), "a/b/c.md")
	if err != nil {
		t.Fatal(err)
	}
	if feat.ID != "quoted-id" {
		t.Errorf("ID = %q, want quoted-id", feat.ID)
	}
	feat, _ = Parse(strings.NewReader("# Title\n"), "a/b/some-feature.md")
	if feat.ID != "some-feature" {
		t.Errorf("ID = %q, want some-feature", feat.ID)
	}
}

func TestProgressEntriesAttachSHAsOnlyToASingleTask(t *testing.T) {
	doc := "# F\n\n## Tasks\n\n" +
		"- [x] T1 first (commit `aaaaaaa`)\n" +
		"- [x] T2 second\n" +
		"- [ ] T3 third\n" +
		"  - Evidence: `ccccccc`\n\n" +
		"## Progress\n\n" +
		"- T1 and T2 landed together in `bbbbbbb`.\n" +
		"- T2 follow-up in `ddddddd`.\n" +
		"- Shared fix across T1, T3 in `eeeeeee`.\n"
	feat, err := Parse(strings.NewReader(doc), "odd/tasks/f.md")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"T1": {"aaaaaaa"},
		"T2": {"ddddddd"},
		"T3": {"ccccccc"},
	}
	for _, task := range feat.Tasks {
		if !reflect.DeepEqual(task.Commits, want[task.ID]) {
			t.Errorf("%s commits = %v, want %v", task.ID, task.Commits, want[task.ID])
		}
	}
}
