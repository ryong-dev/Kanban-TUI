package tui

import (
	"fmt"
	"strings"

	"github.com/Ryong256/kanban/internal/event"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The features screen answers the question kb exists for: which features are
// moving and how far along they are. Each row is one ODD feature doc; the
// 4-column board is one enter away, scoped to that feature.

type featuresLoadedMsg struct {
	features []event.Feature
	other    int
	someday  int
}

var (
	barDone     = lipgloss.NewStyle().Foreground(dim)
	barComplete = lipgloss.NewStyle().Foreground(good)
	barTodo     = lipgloss.NewStyle().Foreground(faint)
)

func (m *Model) loadFeatures() tea.Cmd {
	return func() tea.Msg {
		proj := m.activeProject()
		feats, err := event.ListFeatures(m.db, proj, doneWindow)
		if err != nil {
			return errMsg{err}
		}
		other, err := event.CountOtherOpen(m.db, proj)
		if err != nil {
			return errMsg{err}
		}
		// The someday count is a footer hint; losing it must not cost the
		// screen.
		someday, _ := event.CountSomeday(m.db, proj)
		return featuresLoadedMsg{features: feats, other: other, someday: someday}
	}
}

// reload refreshes whatever the current home screen shows.
func (m *Model) reload() tea.Cmd {
	if m.screen == ScreenFeatures {
		return m.loadFeatures()
	}
	return m.loadBoard()
}

// featureRows is the selectable row count: every feature plus "Other tasks".
func (m *Model) featureRows() int { return len(m.features) + 1 }

func (m *Model) clampFeatureCursor() {
	if m.featIdx >= m.featureRows() {
		m.featIdx = m.featureRows() - 1
	}
	if m.featIdx < 0 {
		m.featIdx = 0
	}
}

func (m *Model) updateFeatures(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.flash = ""
	switch msg.String() {
	case "ctrl+c", "q":
		return m, tea.Quit

	case "?":
		m.prevScreen = ScreenFeatures
		m.screen = ScreenHelp
		return m, nil

	case "tab":
		m.activeTab = (m.activeTab + 1) % len(m.tabs)
		m.featIdx, m.featScroll = 0, 0
		return m, m.loadFeatures()

	case "shift+tab":
		m.activeTab = (m.activeTab - 1 + len(m.tabs)) % len(m.tabs)
		m.featIdx, m.featScroll = 0, 0
		return m, m.loadFeatures()

	case "j", "down":
		if m.featIdx < m.featureRows()-1 {
			m.featIdx++
		}

	case "k", "up":
		if m.featIdx > 0 {
			m.featIdx--
		}

	case "g", "home":
		m.featIdx = 0

	case "G", "end":
		m.featIdx = m.featureRows() - 1

	case "enter", "l", "right":
		if m.featIdx < len(m.features) {
			f := m.features[m.featIdx]
			return m.openBoard(&boardScope{project: f.Project, feature: f.ID, title: f.Title})
		}
		return m.openBoard(&boardScope{other: true})

	// The unscoped board: every task of the tab, ODD or not.
	case "b":
		return m.openBoard(nil)

	case "a":
		m.prevScreen = ScreenFeatures
		return m.startAdd()

	case "D":
		proj := m.activeProject()
		if proj == "" {
			m.flash = "select a project tab first"
			return m, nil
		}
		m.prevScreen = ScreenFeatures
		m.deleteProject = proj
		m.deleteProjectCount = m.projectEventCount(proj)
		m.screen = ScreenConfirmDeleteProject
		return m, nil
	}
	return m, nil
}

// openBoard shows the 4-column board narrowed to scope. A feature opens with
// IN PROGRESS focused: its active task is what the user came to see.
func (m *Model) openBoard(scope *boardScope) (tea.Model, tea.Cmd) {
	m.scope = scope
	m.screen = ScreenBoard
	m.filter = ""
	m.filtering = false
	m.board = make(map[string][]event.OpenTask)
	m.colIdx = 0
	if scope != nil && scope.feature != "" {
		m.colIdx = 1
	}
	m.resetScroll()
	return m, m.loadBoard()
}

// closeBoard returns from the board to the features screen.
func (m *Model) closeBoard() (tea.Model, tea.Cmd) {
	m.scope = nil
	m.screen = ScreenFeatures
	m.filter = ""
	return m, m.loadFeatures()
}

// boardQuery maps the scope onto the event query: the project to read and the
// slice of it. A feature shows all of its done tasks — a feature is small and
// its done work is its progress — so the done window does not apply there.
func (m *Model) boardQuery() (string, event.BoardFilter, int, bool) {
	proj := m.activeProject()
	switch {
	case m.scope == nil:
		return proj, event.BoardFilter{}, doneLimit, true
	case m.scope.other:
		return proj, event.BoardFilter{ExcludeSource: event.SourceODD}, doneLimit, true
	default:
		if m.scope.project != "" {
			proj = m.scope.project
		}
		return proj, event.BoardFilter{Scope: m.scope.feature, Source: event.SourceODD}, 0, false
	}
}

// doneWindowed reports whether the DONE column is the recent-work window.
func (m *Model) doneWindowed() bool {
	_, _, _, windowed := m.boardQuery()
	return windowed
}

// scopeLabel names what the board is showing, for its status line.
func (m *Model) scopeLabel() string {
	switch {
	case m.scope == nil:
		return ""
	case m.scope.other:
		return "other tasks"
	case m.scope.title != "":
		return m.scope.title
	default:
		return m.scope.feature
	}
}

func (m *Model) viewFeatures() string {
	var b strings.Builder
	width := m.width
	if width <= 0 {
		width = 80
	}

	// Chrome: header, rule, blank, other row, preview, tabs, status.
	maxRows := m.height - 7
	if maxRows < 3 {
		maxRows = 3
	}
	m.clampFeatureCursor()

	b.WriteString(m.renderFeaturesHeader(width))
	b.WriteString(faintStyle.Render(strings.Repeat("─", maxInt(1, width-2))) + "\n")

	if len(m.features) == 0 {
		b.WriteString(faintStyle.Render(truncate("  (no features — kb source add <path> && kb sync)", width)) + "\n")
	} else {
		start, end := m.featureViewport(maxRows)
		layout := m.featureLayout(width)
		for i := start; i < end; i++ {
			b.WriteString(m.renderFeatureRow(m.features[i], layout, i == m.featIdx))
		}
	}
	b.WriteString("\n")
	b.WriteString(m.renderOtherRow(width))
	b.WriteString(m.renderFeaturePreview(width))
	b.WriteString(m.renderTabs())
	b.WriteString(m.renderFeaturesStatus(width))
	return b.String()
}

func (m *Model) renderFeaturesHeader(width int) string {
	var active, open, complete int
	for _, f := range m.features {
		switch featureState(f) {
		case 0:
			active++
		case 1:
			open++
		default:
			complete++
		}
	}
	for _, s := range []string{
		fmt.Sprintf("FEATURES  %d active · %d open · %d done this week", active, open, complete),
		fmt.Sprintf("FEATURES  %d active · %d open", active, open),
		"FEATURES",
	} {
		if len([]rune(s))+2 <= width {
			return "  " + titleStyle.Render(s) + "\n"
		}
	}
	return titleStyle.Render(truncate("FEATURES", width)) + "\n"
}

// featureState mirrors event's grouping: 0 active, 1 open, 2 complete.
func featureState(f event.Feature) int {
	switch {
	case f.Complete():
		return 2
	case f.ActiveID != 0:
		return 0
	default:
		return 1
	}
}

// featureViewport scrolls the feature list so the cursor stays visible. The
// "Other tasks" row lives outside the list, so a cursor on it pins the list.
func (m *Model) featureViewport(maxRows int) (int, int) {
	n := len(m.features)
	start := m.featScroll
	if max := n - maxRows; start > max {
		start = max
	}
	if start < 0 {
		start = 0
	}
	if m.featIdx < n {
		if m.featIdx < start {
			start = m.featIdx
		}
		if m.featIdx >= start+maxRows {
			start = m.featIdx - maxRows + 1
		}
	}
	m.featScroll = start
	end := start + maxRows
	if end > n {
		end = n
	}
	return start, end
}

// featureLayout is the column plan for one render. Widths are shared by every
// row so bars and counts line up; narrow terminals lose the active-task column
// first, then bar width, never the count.
type featureLayout struct {
	accent    bool
	titleW    int
	barW      int
	countW    int
	unverW    int
	activeW   int // 0 = no active-task column
	rowWidth  int
	maxTitleW int
}

func (m *Model) featureLayout(width int) featureLayout {
	l := featureLayout{accent: m.activeProject() == "", rowWidth: width}
	for _, f := range m.features {
		if w := len([]rune(fmt.Sprintf("%d/%d", f.Done, f.Total))); w > l.countW {
			l.countW = w
		}
		if f.Unverified > 0 {
			if w := len([]rune(fmt.Sprintf("!%d", f.Unverified))); w > l.unverW {
				l.unverW = w
			}
		}
		if w := len([]rune(f.Title)); w > l.maxTitleW {
			l.maxTitleW = w
		}
	}

	l.barW = 10
	if width < 70 {
		l.barW = 5
	}
	fixed := 2 // left margin
	if l.accent {
		fixed += 2
	}
	fixed += 1 + l.barW + 1 + l.countW // " [bar] n/m"
	if l.unverW > 0 {
		fixed += 1 + l.unverW
	}
	rest := width - fixed
	if rest < 4 {
		rest = 4
	}

	// The title takes what it needs, then the active task takes the rest. When
	// both cannot fit, a wide terminal splits the room; a narrow one keeps the
	// title and leaves the active task to the preview line.
	l.titleW = minInt(l.maxTitleW, rest)
	l.activeW = rest - l.titleW - 4 // "  ▸ "
	if l.activeW < 12 && width >= 70 {
		l.titleW = maxInt(12, rest*45/100)
		l.activeW = rest - l.titleW - 4
	}
	if l.activeW < 12 {
		l.activeW = 0
	}
	if l.titleW < 4 {
		l.titleW = 4
	}
	return l
}

func progressBar(done, total, width int) (filled, empty int) {
	if total <= 0 || width <= 0 {
		return 0, width
	}
	filled = done * width / total
	if done > 0 && filled == 0 {
		filled = 1 // started work must never read as untouched
	}
	if done < total && filled == width {
		filled = width - 1 // and unfinished work never as finished
	}
	return filled, width - filled
}

func (m *Model) renderFeatureRow(f event.Feature, l featureLayout, selected bool) string {
	title := truncate(f.Title, l.titleW)
	title += strings.Repeat(" ", maxInt(0, l.titleW-len([]rune(title))))
	filled, empty := progressBar(f.Done, f.Total, l.barW)
	count := fmt.Sprintf("%d/%d", f.Done, f.Total)
	count += strings.Repeat(" ", maxInt(0, l.countW-len([]rune(count))))
	unver := ""
	if l.unverW > 0 {
		if f.Unverified > 0 {
			unver = fmt.Sprintf("!%d", f.Unverified)
		}
		unver += strings.Repeat(" ", l.unverW-len([]rune(unver)))
	}
	active := ""
	if l.activeW > 0 && f.Active != "" {
		active = truncate(f.Active, l.activeW)
	}

	if selected {
		var p strings.Builder
		p.WriteString("  ")
		if l.accent {
			p.WriteString("▌ ")
		}
		p.WriteString(title + " " + strings.Repeat("█", filled) + strings.Repeat("░", empty) + " " + count)
		if unver != "" {
			p.WriteString(" " + unver)
		}
		if active != "" {
			p.WriteString("  ▸ " + active)
		}
		line := p.String()
		if pad := l.rowWidth - visibleLen(line); pad > 0 {
			line += strings.Repeat(" ", pad)
		}
		return rowSelected.Render(truncate(line, l.rowWidth)) + "\n"
	}

	bar := barDone
	if f.Complete() {
		bar = barComplete
	}
	textStyle := rowNormal
	if f.Complete() {
		textStyle = rowUnfocused // finished work recedes; moving work leads
	}

	var b strings.Builder
	b.WriteString("  ")
	if l.accent {
		b.WriteString(lipgloss.NewStyle().Foreground(badgeColor(f.Project)).Render("▌") + " ")
	}
	b.WriteString(textStyle.Render(title) + " ")
	b.WriteString(bar.Render(strings.Repeat("█", filled)) + barTodo.Render(strings.Repeat("░", empty)))
	b.WriteString(" " + dimStyle.Render(count))
	if unver != "" {
		b.WriteString(" " + warnStyle.Render(unver))
	}
	if active != "" {
		b.WriteString(faintStyle.Render("  ▸ ") + rowNormal.Render(active))
	}
	b.WriteString("\n")
	return b.String()
}

func (m *Model) renderOtherRow(width int) string {
	label := fmt.Sprintf("Other tasks (%d)", m.otherOpen)
	if m.featIdx == len(m.features) {
		line := "  " + label
		line += strings.Repeat(" ", maxInt(0, width-visibleLen(line)))
		return rowSelected.Render(truncate(line, width)) + "\n"
	}
	return "  " + dimStyle.Render(truncate(label, width-2)) + "\n"
}

// renderFeaturePreview shows the selected feature at full width: the row
// truncates titles, this line never hides what the cursor is on.
func (m *Model) renderFeaturePreview(width int) string {
	if m.featIdx >= len(m.features) {
		return faintStyle.Render(truncate("  manual tasks and anything not synced from an ODD doc", width)) + "\n"
	}
	f := m.features[m.featIdx]
	line := fmt.Sprintf("[%s/%s] %s", f.Project, f.ID, f.Title)
	if f.Active != "" {
		if m.featureLayout(width).activeW == 0 {
			// The rows had no room for it, so it leads here.
			line = "▸ " + f.Active + " · " + line
		} else {
			line += " · ▸ " + f.Active
		}
	}
	if f.Unverified > 0 {
		line += fmt.Sprintf(" · %d unverified", f.Unverified)
	}
	return "  " + lipgloss.NewStyle().Bold(true).Foreground(fg).Render(truncate(line, width-2)) + "\n"
}

func (m *Model) renderFeaturesStatus(width int) string {
	switch {
	case m.err != nil:
		return errStyle.Render(truncate("Error: "+m.err.Error(), width)) + "\n"
	case m.flash != "":
		return flashStyle.Render(truncate("  "+m.flash, width)) + "\n"
	default:
		hint := "  ?: keys • enter: open • b: full board • tab: project • q: quit"
		if m.someday > 0 {
			// Parked tasks are off the board on purpose; one unobtrusive
			// count says they still exist and where to find them.
			hint += fmt.Sprintf(" • %d someday", m.someday)
		}
		return helpStyle.Render(truncate(hint, width)) + "\n"
	}
}
