package tui

import (
	"strings"
	"testing"

	"github.com/Ryong256/kanban/internal/event"
	tea "github.com/charmbracelet/bubbletea"
)

func sampleFeatures() []event.Feature {
	return []event.Feature{
		{Project: "infra", ID: "chat-context-hardening", Title: "Chat context hardening",
			Done: 4, Total: 5, ActiveID: 41, Active: "T5 Trim the prompt cache"},
		{Project: "kanban", ID: "odd-feature-board", Title: "ODD feature board",
			Done: 2, Total: 5, Unverified: 1},
		{Project: "infra", ID: "fck-nat-runners", Title: "fck-nat runners",
			Done: 5, Total: 5, Unverified: 3},
	}
}

func newFeaturesModel(width int) *Model {
	m := newTestModel()
	m.screen = ScreenFeatures
	m.width = width
	m.height = 20
	m.tabs = []string{"All", "infra", "kanban"}
	m.features = sampleFeatures()
	m.otherOpen = 7
	return m
}

func TestNewModel_opens_on_features(t *testing.T) {
	if m := NewModel(nil, ""); m.screen != ScreenFeatures {
		t.Errorf("default screen = %v, want ScreenFeatures", m.screen)
	}
}

func TestViewFeatures_rows_show_progress_active_task_and_unverified(t *testing.T) {
	m := newFeaturesModel(100)
	plain := stripANSI(m.View())
	t.Logf("features screen (width=100):\n%s", plain)

	for _, want := range []string{
		"Chat context hardening", "4/5", "T5 Trim the prompt cache",
		"ODD feature board", "2/5", "!1",
		"fck-nat runners", "5/5", "!3",
		"Other tasks (7)", "█", "░",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("features screen missing %q:\n%s", want, plain)
		}
	}
	// The All tab marks each row with its project accent.
	if !strings.Contains(plain, "▌") {
		t.Errorf("All tab rows carry no project accent:\n%s", plain)
	}
	// The active feature is listed with its active task on the same row.
	for _, line := range strings.Split(plain, "\n") {
		if strings.Contains(line, "▌ Chat context hardening") && !strings.Contains(line, "T5 Trim") {
			t.Errorf("active task not on the feature row: %q", line)
		}
	}
}

func TestViewFeatures_fits_narrow_terminals(t *testing.T) {
	for _, width := range []int{100, 60, 40} {
		m := newFeaturesModel(width)
		plain := stripANSI(m.View())
		t.Logf("width %d:\n%s", width, plain)
		for i, line := range strings.Split(plain, "\n") {
			if n := len([]rune(line)); n > width {
				t.Errorf("width %d: line %d is %d wide: %q", width, i, n, line)
			}
		}
		for _, want := range []string{"4/5", "Other tasks (7)"} {
			if !strings.Contains(plain, want) {
				t.Errorf("width %d: missing %q:\n%s", width, want, plain)
			}
		}
	}
}

func TestViewFeatures_project_tab_drops_accent(t *testing.T) {
	m := newFeaturesModel(100)
	m.activeTab = 1
	m.features = m.features[:1]
	plain := stripANSI(m.View())
	if strings.Contains(plain, "▌") {
		t.Errorf("project tab rows carry an accent:\n%s", plain)
	}
}

func TestViewFeatures_empty_explains_sync(t *testing.T) {
	m := newFeaturesModel(100)
	m.features = nil
	plain := stripANSI(m.View())
	if !strings.Contains(plain, "kb sync") || !strings.Contains(plain, "Other tasks (7)") {
		t.Errorf("empty features screen should point at kb sync and keep other tasks:\n%s", plain)
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestUpdateFeatures_enter_opens_feature_board_and_esc_returns(t *testing.T) {
	m := newFeaturesModel(100)
	m.Update(key("j"))
	if m.featIdx != 1 {
		t.Fatalf("j: featIdx = %d, want 1", m.featIdx)
	}
	m.Update(key("enter"))
	if m.screen != ScreenBoard {
		t.Fatalf("enter: screen = %v, want ScreenBoard", m.screen)
	}
	if m.scope == nil || m.scope.feature != "odd-feature-board" || m.scope.project != "kanban" {
		t.Fatalf("enter: scope = %+v, want kanban/odd-feature-board", m.scope)
	}
	m.board = boardWith(map[string][]event.OpenTask{
		event.StatusInProgress: {{ID: 9, Title: "T3 Feature board", Project: "kanban"}},
		event.StatusDone:       {{ID: 7, Title: "T1 ODD doc parser", Project: "kanban"}},
	})
	plain := stripANSI(m.View())
	t.Logf("feature board (width=100):\n%s", plain)
	if !strings.Contains(plain, "ODD feature board") || !strings.Contains(plain, "DONE 1") {
		t.Errorf("feature board should name its feature and count all its done tasks:\n%s", plain)
	}

	m.Update(key("esc"))
	if m.screen != ScreenFeatures || m.scope != nil {
		t.Errorf("esc: screen = %v scope = %+v, want features with no scope", m.screen, m.scope)
	}
}

func TestUpdateFeatures_last_row_opens_other_tasks(t *testing.T) {
	m := newFeaturesModel(100)
	m.Update(key("G"))
	if m.featIdx != len(m.features) {
		t.Fatalf("G: featIdx = %d, want the other row (%d)", m.featIdx, len(m.features))
	}
	m.Update(key("enter"))
	if m.screen != ScreenBoard || m.scope == nil || !m.scope.other {
		t.Errorf("enter on other row: screen = %v scope = %+v", m.screen, m.scope)
	}
}

func TestUpdateBoard_esc_clears_filter_before_leaving(t *testing.T) {
	m := newTestModel()
	m.scope = &boardScope{other: true}
	m.filter = "x"
	m.Update(key("esc"))
	if m.screen != ScreenBoard || m.filter != "" {
		t.Fatalf("first esc: screen = %v filter = %q, want board with filter cleared", m.screen, m.filter)
	}
	m.Update(key("esc"))
	if m.screen != ScreenFeatures {
		t.Errorf("second esc: screen = %v, want ScreenFeatures", m.screen)
	}
}

func TestViewFeatures_footer_shows_someday_count_only_when_nonzero(t *testing.T) {
	m := newFeaturesModel(100)
	if plain := stripANSI(m.View()); strings.Contains(plain, "someday") {
		t.Errorf("footer mentions someday with none parked:\n%s", plain)
	}
	m.Update(featuresLoadedMsg{features: sampleFeatures(), other: 7, someday: 12})
	plain := stripANSI(m.View())
	if !strings.Contains(plain, "12 someday") {
		t.Errorf("footer missing the someday count:\n%s", plain)
	}
}

func TestUpdateFeatures_add_from_All_tab_keeps_the_tab(t *testing.T) {
	tests := []struct {
		name   string
		finish func(m *Model)
	}{
		{"esc cancels", func(m *Model) { m.Update(key("esc")) }},
		{"task added", func(m *Model) { m.Update(taskAddedMsg{}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newFeaturesModel(100)
			m.Update(key("a"))
			if m.screen != ScreenAddTask {
				t.Fatalf("a: screen = %v, want ScreenAddTask", m.screen)
			}
			if m.activeTab != 0 {
				t.Errorf("a switched the tab to %d, want the All tab kept", m.activeTab)
			}
			if m.addProject != "infra" {
				t.Errorf("addProject = %q, want the first project", m.addProject)
			}
			tt.finish(m)
			if m.screen != ScreenFeatures || m.activeTab != 0 {
				t.Errorf("after %s: screen %v tab %d, want features on the All tab", tt.name, m.screen, m.activeTab)
			}
		})
	}
}
