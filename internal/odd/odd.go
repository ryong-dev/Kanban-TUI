// Package odd parses Organic Driven Development feature documents
// (odd/tasks/<feature>.md) into features and tasks.
//
// Two layouts are understood, and may be mixed within one document:
//
//   - flat: checkbox items directly under a "Tasks" heading, one task per
//     item ("- [x] C1 text"), with indented continuation lines whose prose
//     joins the title until a metadata label (Route:, Check:, Evidence:,
//     RDD:) or a nested bullet;
//   - sectioned: one sub-heading per task under a "Tasks" heading
//     ("### T1 · title — branch ..."), whose checkbox sub-items must all be
//     checked for the task to be done.
//
// Checkboxes outside task sections (acceptance criteria, notes) are ignored.
// A task without a recognizable ID gets a fallback ID derived from its title
// ("#" plus a short hash), so inserting or reordering tasks does not re-key it.
// Commit SHAs are hex strings of 7 to 40 characters in backticks, taken from
// a task's own lines and from "Progress" entries that mention exactly one
// task ID; an entry naming several tasks attributes its SHAs to none of them.
package odd

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Feature is one ODD feature document.
type Feature struct {
	ID, Title, Path string
	Tasks           []Task
}

// Task is one tracked unit of work inside a feature.
type Task struct {
	ID, Title string
	Done      bool
	Commits   []string
}

// Progress reports how many tasks are done out of the total.
func (f Feature) Progress() (done, total int) {
	for _, t := range f.Tasks {
		if t.Done {
			done++
		}
	}
	return done, len(f.Tasks)
}

// Active returns the first unfinished task of a feature that has started
// (at least one task done) and is not complete. It reports false otherwise.
func (f Feature) Active() (Task, bool) {
	done, total := f.Progress()
	if done == 0 || done == total {
		return Task{}, false
	}
	for _, t := range f.Tasks {
		if !t.Done {
			return t, true
		}
	}
	return Task{}, false
}

var (
	headingRe   = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	checkboxRe  = regexp.MustCompile(`^(\s*)[-*+]\s+\[([ xX])\]\s*(.*)$`)
	bulletRe    = regexp.MustCompile(`^\s*[-*+]\s`)
	featureIDRe = regexp.MustCompile(`(?i)^\s*feature id:\s*(.*)$`)
	shaRe       = regexp.MustCompile("`([0-9a-f]{7,40})`")
	// taskIDRe matches IDs such as C1, P2.1, T2b, T1.1 and S2-T1.
	taskIDRe = regexp.MustCompile(`^([A-Z]+[0-9]+[a-z]?(?:[.\-][A-Z]*[0-9]+[a-z]?)*)(?:$|[^A-Za-z0-9.\-])`)
	// idSepRe strips separators between an ID and its title.
	idSepRe = regexp.MustCompile(`^[\s·—–:\-.]+`)
	// labelRe finds a metadata label (Route:, Check:, Evidence:, RDD:) that
	// starts a word; a flat task's title ends where the first one begins.
	labelRe = regexp.MustCompile(`(?:^|\s)(?:Route|Check|Evidence|RDD):`)
)

// Parse reads one feature document. path names the document on disk and
// supplies the feature ID when the document declares none.
func Parse(r io.Reader, path string) (Feature, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return Feature{}, err
	}
	p := &parser{feat: Feature{Path: path}}
	for _, line := range strings.Split(string(data), "\n") {
		p.line(strings.TrimRight(line, "\r"))
	}
	p.closeGroup()
	p.attachProgress()
	if p.feat.ID == "" && path != "" {
		p.feat.ID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	used := map[string]int{}
	for _, t := range p.tasks {
		if t.ID == "" {
			t.ID = fallbackID(t.Title, used)
		}
		if t.group {
			t.Done = t.items > 0 && t.checked == t.items
		}
		p.feat.Tasks = append(p.feat.Tasks, Task{ID: t.ID, Title: t.Title, Done: t.Done, Commits: t.Commits})
	}
	return p.feat, nil
}

type section int

const (
	sectionOther section = iota
	sectionTasks
	sectionProgress
)

type draft struct {
	Task
	group          bool // sectioned task built from a sub-heading
	items, checked int
	titleDone      bool // flat task whose title reached a metadata label
}

type parser struct {
	feat     Feature
	tasks    []*draft
	inFence  bool
	section  section
	level    int    // heading level that opened the current section
	group    *draft // open sectioned task, if any
	item     *draft // open flat task receiving continuation lines
	progress []string
}

func (p *parser) line(line string) {
	if strings.HasPrefix(strings.TrimSpace(line), "```") {
		p.inFence = !p.inFence
		p.item = nil
		return
	}
	if p.inFence {
		return
	}
	if m := headingRe.FindStringSubmatch(line); m != nil {
		p.heading(len(m[1]), m[2])
		return
	}
	if p.feat.ID == "" {
		if m := featureIDRe.FindStringSubmatch(line); m != nil {
			p.feat.ID = featureID(m[1])
		}
	}
	switch p.section {
	case sectionTasks:
		p.taskLine(line)
	case sectionProgress:
		p.progressLine(line)
	}
}

func (p *parser) heading(level int, text string) {
	if p.feat.Title == "" && level == 1 {
		p.feat.Title = text
	}
	p.item = nil
	if p.section != sectionOther && level > p.level {
		if p.section == sectionTasks {
			p.closeGroup()
			id, title := splitID(text)
			if i := strings.Index(title, " — "); i >= 0 {
				title = title[:i]
			}
			p.group = &draft{Task: Task{ID: id, Title: strings.TrimSpace(title)}, group: true}
		}
		return
	}
	p.closeGroup()
	name := strings.ToLower(text)
	switch {
	case strings.HasPrefix(name, "tasks"):
		p.section, p.level = sectionTasks, level
	case strings.HasPrefix(name, "progress"):
		p.section, p.level = sectionProgress, level
	default:
		p.section = sectionOther
	}
}

// closeGroup keeps an open sectioned task when it looks like one: it has an
// ID or at least one checkbox. Prose sub-headings are dropped.
func (p *parser) closeGroup() {
	if g := p.group; g != nil && (g.ID != "" || g.items > 0) {
		p.tasks = append(p.tasks, g)
	}
	p.group = nil
}

func (p *parser) taskLine(line string) {
	if g := p.group; g != nil {
		if m := checkboxRe.FindStringSubmatch(line); m != nil {
			g.items++
			if m[2] != " " {
				g.checked++
			}
		}
		addCommits(&g.Task, line)
		return
	}
	if m := checkboxRe.FindStringSubmatch(line); m != nil && len(m[1]) < 2 {
		id, title := splitID(strings.ReplaceAll(m[3], "**", ""))
		p.item = &draft{Task: Task{ID: id, Done: m[2] != " "}}
		p.item.addTitle(title)
		addCommits(&p.item.Task, m[3])
		p.tasks = append(p.tasks, p.item)
		return
	}
	if strings.TrimSpace(line) == "" || p.item == nil {
		p.item = nil
		return
	}
	if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
		p.item = nil // an unindented line ends the item
		return
	}
	if !bulletRe.MatchString(line) {
		p.item.addTitle(strings.ReplaceAll(line, "**", ""))
	} else {
		p.item.titleDone = true // nested bullets are details, not title prose
	}
	addCommits(&p.item.Task, line)
}

// addTitle joins one line of prose to a flat task's title, stopping for good
// at the first metadata label.
func (d *draft) addTitle(text string) {
	if d.titleDone {
		return
	}
	if loc := labelRe.FindStringIndex(text); loc != nil {
		text = text[:loc[0]]
		d.titleDone = true
	}
	if text = strings.TrimSpace(text); text != "" {
		d.Title = strings.TrimSpace(d.Title + " " + text)
	}
}

// progressLine groups progress lines into entries: a bullet starts one,
// indented lines continue it, and a blank line ends it.
func (p *parser) progressLine(line string) {
	switch {
	case strings.TrimSpace(line) == "":
		p.progress = append(p.progress, "")
	case bulletRe.MatchString(line) || len(p.progress) == 0 || p.progress[len(p.progress)-1] == "":
		p.progress = append(p.progress, line)
	default:
		p.progress[len(p.progress)-1] += "\n" + line
	}
}

// attachProgress gives each Progress entry's SHAs to the task it is about.
// An entry that mentions more than one task ID is about several tasks at once,
// so its SHAs cannot be attributed to any single one of them and are dropped.
func (p *parser) attachProgress() {
	res := make([]*regexp.Regexp, len(p.tasks))
	for i, t := range p.tasks {
		if t.ID != "" {
			res[i] = regexp.MustCompile(`(?:^|[^A-Za-z0-9.\-])` + regexp.QuoteMeta(t.ID) + `(?:$|[^A-Za-z0-9.\-]|[.\-](?:$|[^A-Za-z0-9]))`)
		}
	}
	for _, entry := range p.progress {
		if entry == "" {
			continue
		}
		var mentioned *draft
		count := 0
		for i, re := range res {
			if re != nil && re.MatchString(entry) {
				mentioned = p.tasks[i]
				count++
			}
		}
		if count == 1 {
			addCommits(&mentioned.Task, entry)
		}
	}
}

// splitID separates a leading task ID from the title text.
func splitID(text string) (id, title string) {
	text = strings.TrimSpace(text)
	if m := taskIDRe.FindStringSubmatch(text); m != nil {
		id = m[1]
		text = idSepRe.ReplaceAllString(text[len(id):], "")
	}
	return id, strings.TrimSpace(text)
}

// fallbackID derives an ID for a task that declares none from its title, so
// the ID survives inserting or reordering tasks: "#" plus the first 8 hex
// digits of the SHA-256 of the lowercased, whitespace-collapsed title.
// Repeated titles get "-2", "-3", ... in document order. Editing the title
// itself still changes the ID; only an explicit task ID is fully stable.
func fallbackID(title string, used map[string]int) string {
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(strings.ToLower(title)), " ")))
	id := "#" + hex.EncodeToString(sum[:])[:8]
	used[id]++
	if n := used[id]; n > 1 {
		id += "-" + strconv.Itoa(n)
	}
	return id
}

func featureID(value string) string {
	if i := strings.Index(value, "·"); i >= 0 {
		value = value[:i]
	}
	return strings.Trim(strings.TrimSpace(value), "`")
}

func addCommits(t *Task, text string) {
	for _, m := range shaRe.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(t.Commits, m[1]) {
			t.Commits = append(t.Commits, m[1])
		}
	}
}
