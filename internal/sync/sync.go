// Package sync ingests ODD feature documents (odd/tasks/*.md) found under
// registered source directories into the event log.
//
// The docs are the source of truth and sync only reads them. Each ODD task
// becomes one kb task with source "odd", the source's project and the feature
// ID as scope; its task.new meta_json carries the stable odd_key
// "<featureID>/<taskID>" that later runs match on. Events are appended only
// when a task's title or status actually changed, so running sync again over
// unchanged docs appends nothing.
package sync

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Ryong256/kanban/internal/event"
	"github.com/Ryong256/kanban/internal/odd"
)

// EventSource is the value sync writes to the events.source column.
const EventSource = "odd"

// Options controls a sync run.
type Options struct {
	// DryRun computes the same result without appending any event.
	DryRun bool
	// Project limits the run to the sources registered for this project; ""
	// syncs every source.
	Project string
}

// FeatureResult is the state of one synced feature.
type FeatureResult struct {
	Project string `json:"project"`
	ID      string `json:"feature"`
	Title   string `json:"title"`
	Path    string `json:"path"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Active  string `json:"active,omitempty"`
}

// Result summarizes a sync run. New counts created tasks, Done tasks that
// became done (a task created already done counts in both), Updated title or
// status changes of tasks that stay open or stay done, and Skipped tasks sync
// deliberately left alone: tasks gone from their doc and tasks unchecked
// after they were done. Errors lists every source root and doc that could not
// be read; SourceErrors counts the source roots among them.
type Result struct {
	DryRun   bool            `json:"dry_run"`
	Features []FeatureResult `json:"features"`
	New      int             `json:"new"`
	Updated  int             `json:"updated"`
	Done     int             `json:"done"`
	Skipped  int             `json:"skipped"`
	Errors   []string        `json:"errors"`

	SourceErrors int `json:"source_errors"`
}

// skipDirs are never descended into; hidden directories are skipped too.
var skipDirs = map[string]bool{"node_modules": true, "vendor": true}

// Discover returns every ODD feature doc (…/odd/tasks/*.md) under root in
// lexical order. It skips .git, node_modules, vendor and hidden directories,
// and ignores directories it cannot read. A root that is itself a symlink is
// resolved first; symlinks below the root are never followed. Returned paths
// keep root as their prefix.
func Discover(root string) ([]string, error) {
	walkRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	var out []string
	err = filepath.WalkDir(walkRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == walkRoot {
				return err
			}
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != walkRoot && (strings.HasPrefix(name, ".") || skipDirs[name]) {
				return fs.SkipDir
			}
			return nil
		}
		// WalkDir reports symlinks as non-directories without following
		// them; only regular files are docs.
		if !d.Type().IsRegular() || filepath.Ext(path) != ".md" {
			return nil
		}
		dir := filepath.Dir(path)
		if filepath.Base(dir) == "tasks" && filepath.Base(filepath.Dir(dir)) == "odd" {
			rel, err := filepath.Rel(walkRoot, path)
			if err != nil {
				return err
			}
			out = append(out, filepath.Join(root, rel))
		}
		return nil
	})
	return out, err
}

// Run syncs every registered source (or only opts.Project's) into the event
// log.
func Run(d *sql.DB, opts Options) (Result, error) {
	res := Result{DryRun: opts.DryRun, Features: []FeatureResult{}, Errors: []string{}}
	sources, err := ListSources(d)
	if err != nil {
		return res, err
	}
	if opts.Project != "" {
		kept := sources[:0]
		for _, s := range sources {
			if s.Project == opts.Project {
				kept = append(kept, s)
			}
		}
		sources = kept
	}
	features := collect(sources, &res)

	tx, err := d.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	current, err := loadSynced(tx)
	if err != nil {
		return res, err
	}
	seen := map[string]bool{}
	synced := map[string]bool{} // project\x00featureID
	for _, f := range features {
		synced[f.project+"\x00"+f.feat.ID] = true
		if err := syncFeature(tx, f.project, f.feat, current, seen, &res); err != nil {
			return res, err
		}
	}
	// Tasks gone from a doc that was synced stay as they are.
	for key, t := range current {
		if !seen[key] && synced[t.project+"\x00"+t.scope] {
			res.Skipped++
		}
	}
	if opts.DryRun {
		return res, nil
	}
	return res, tx.Commit()
}

type projectFeature struct {
	project string
	feat    odd.Feature
}

// collect parses every doc under the sources. When several docs in one
// project declare the same feature — worktrees of one repo each carry a copy —
// the most advanced copy wins, so the copies never fight over the same tasks.
func collect(sources []Source, res *Result) []projectFeature {
	best := map[string]projectFeature{}
	for _, src := range sources {
		paths, err := Discover(src.Path)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("source %s: %v", src.Path, err))
			res.SourceErrors++
			continue
		}
		for _, path := range paths {
			feat, err := parseFile(path)
			if err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
				continue
			}
			if len(feat.Tasks) == 0 {
				continue
			}
			key := src.Project + "\x00" + feat.ID
			if prev, ok := best[key]; !ok || ahead(feat, prev.feat) {
				best[key] = projectFeature{project: src.Project, feat: feat}
			}
		}
	}
	out := make([]projectFeature, 0, len(best))
	for _, f := range best {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].project != out[j].project {
			return out[i].project < out[j].project
		}
		return out[i].feat.ID < out[j].feat.ID
	})
	return out
}

func ahead(a, b odd.Feature) bool {
	ad, at := a.Progress()
	bd, bt := b.Progress()
	if ad != bd {
		return ad > bd
	}
	if at != bt {
		return at > bt
	}
	return a.Path < b.Path
}

func parseFile(path string) (odd.Feature, error) {
	f, err := os.Open(path)
	if err != nil {
		return odd.Feature{}, err
	}
	defer f.Close()
	return odd.Parse(f, path)
}

// synced is the current state of one task sync created earlier.
type synced struct {
	id                    int64
	project, scope, title string
	status                string
	evidence, flag        string
}

// loadSynced reads every task sync created, keyed by project and odd_key:
// the newest one a task.update recorded, else the task.new one. Evidence and flag come from the newest task.update carrying metadata, the
// same row the board reads its flag from.
func loadSynced(tx *sql.Tx) (map[string]synced, error) {
	rows, err := tx.Query(`
		SELECT t.id, t.project, COALESCE(t.scope, ''), t.title, t.status,
		       COALESCE(base.meta_json, ''),
		       COALESCE((SELECT u.meta_json FROM events u
		                 WHERE u.ref_id = t.id AND u.type = 'task.update'
		                   AND u.meta_json IS NOT NULL AND u.meta_json != ''
		                 ORDER BY u.ts DESC, u.id DESC LIMIT 1), ''),
		       COALESCE((SELECT json_extract(u.meta_json, '$.odd_key') FROM events u
		                 WHERE u.ref_id = t.id AND u.type = 'task.update' AND json_valid(u.meta_json)
		                   AND json_extract(u.meta_json, '$.odd_key') IS NOT NULL
		                 ORDER BY u.ts DESC, u.id DESC LIMIT 1), '')
		FROM   v_task_latest t
		JOIN   events base ON base.id = t.id
		WHERE  base.source = ?`, EventSource)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]synced{}
	for rows.Next() {
		var s synced
		var baseMeta, updMeta, updKey string
		if err := rows.Scan(&s.id, &s.project, &s.scope, &s.title, &s.status, &baseMeta, &updMeta, &updKey); err != nil {
			return nil, err
		}
		var bm struct {
			OddKey string `json:"odd_key"`
		}
		if json.Unmarshal([]byte(baseMeta), &bm) != nil || bm.OddKey == "" {
			continue
		}
		if updKey != "" {
			bm.OddKey = updKey
		}
		var um struct {
			Value string `json:"value"`
			Flag  string `json:"flag"`
		}
		_ = json.Unmarshal([]byte(updMeta), &um)
		s.evidence, s.flag = um.Value, um.Flag
		out[s.project+"\x00"+bm.OddKey] = s
	}
	return out, rows.Err()
}

// desired is the state a doc asks for.
type desired struct {
	title, status, evidence, flag string
}

func want(feat odd.Feature, t odd.Task) desired {
	w := desired{title: taskTitle(t), status: event.StatusBacklog}
	if active, ok := feat.Active(); ok && active.ID == t.ID {
		w.status = event.StatusInProgress
	}
	if t.Done {
		w.status = event.StatusDone
		w.evidence = strings.Join(t.Commits, ",")
		if w.evidence == "" {
			// Checked, but the doc names no commit proving it: closed, and
			// flagged the same way an unproved kb done is.
			w.flag = event.FlagCompletionUnverified
		}
	}
	return w
}

func taskTitle(t odd.Task) string {
	if strings.HasPrefix(t.ID, "#") {
		if t.Title == "" {
			return t.ID
		}
		return t.Title
	}
	return strings.TrimSpace(t.ID + " " + t.Title)
}

func syncFeature(tx *sql.Tx, project string, feat odd.Feature, current map[string]synced, seen map[string]bool, res *Result) error {
	done, total := feat.Progress()
	fr := FeatureResult{Project: project, ID: feat.ID, Title: feat.Title, Path: feat.Path, Done: done, Total: total}
	if a, ok := feat.Active(); ok {
		fr.Active = a.ID
	}
	res.Features = append(res.Features, fr)

	for _, t := range feat.Tasks {
		oddKey := feat.ID + "/" + t.ID
		key := project + "\x00" + oddKey
		if seen[key] {
			continue // a doc repeating a task ID: the first item wins
		}
		seen[key] = true
		w := want(feat, t)
		cur, exists := current[key]
		if !exists && strings.HasPrefix(t.ID, "#") {
			if legacy, ok := positional(project, feat.ID, w.title, current, seen); ok {
				// Re-key a task synced before fallback IDs came from titles,
				// keeping its state; the switch below applies any change.
				cur, exists = current[legacy], true
				seen[legacy] = true
				if _, err := update(tx, project, feat, oddKey, cur.id, desired{cur.title, cur.status, cur.evidence, cur.flag}); err != nil {
					return err
				}
				res.Updated++
			}
		}
		switch {
		case !exists:
			if err := create(tx, project, feat, oddKey, w); err != nil {
				return err
			}
			res.New++
			if w.status == event.StatusDone {
				res.Done++
			}
		case cur.status == event.StatusDone && w.status != event.StatusDone:
			res.Skipped++ // unchecked after done: never reopened
		case cur.status == event.StatusDone:
			if w.evidence == "" && cur.evidence != "" {
				// Evidence recorded earlier (by the doc or by kb done) is
				// not dropped because the doc no longer names it.
				w.evidence, w.flag = cur.evidence, ""
			}
			if w.title != cur.title || w.evidence != cur.evidence || w.flag != cur.flag {
				if _, err := update(tx, project, feat, oddKey, cur.id, w); err != nil {
					return err
				}
				res.Updated++
			}
		case w.status == event.StatusDone:
			if err := closeTask(tx, project, feat, oddKey, cur.id, w); err != nil {
				return err
			}
			res.Done++
		case w.title != cur.title || w.status != cur.status:
			if _, err := update(tx, project, feat, oddKey, cur.id, w); err != nil {
				return err
			}
			res.Updated++
		}
	}
	return nil
}

var positionalID = regexp.MustCompile(`^#[0-9]+$`)

// positional returns the key of the one unclaimed task of the feature synced
// under a positional fallback ID ("#1", "#2", ...) whose title is title.
func positional(project, featureID, title string, current map[string]synced, seen map[string]bool) (string, bool) {
	prefix := project + "\x00" + featureID + "/"
	match := ""
	for key, s := range current {
		if seen[key] || s.title != title || !strings.HasPrefix(key, prefix) || !positionalID.MatchString(key[len(prefix):]) {
			continue
		}
		if match != "" {
			return "", false
		}
		match = key
	}
	return match, match != ""
}

func create(tx *sql.Tx, project string, feat odd.Feature, oddKey string, w desired) error {
	meta, err := json.Marshal(map[string]any{
		"schema_version":    1,
		"closure_condition": "checked in the ODD feature doc",
		"evidence_type":     "commit",
		"odd_key":           oddKey,
		"path":              feat.Path,
		"feature_title":     feat.Title,
	})
	if err != nil {
		return err
	}
	id, err := event.AddTx(tx, event.Insert{
		Type: event.TaskNew, Project: project, Scope: feat.ID, Title: w.title,
		Source: EventSource, MetaJSON: string(meta), Status: w.status,
	})
	if err != nil {
		return err
	}
	if w.status == event.StatusDone {
		return closeTask(tx, project, feat, oddKey, id, w)
	}
	return nil
}

// closeTask records the evidence (or the unverified flag) on a task.update
// and then appends task.done, the pair kb done writes.
func closeTask(tx *sql.Tx, project string, feat odd.Feature, oddKey string, id int64, w desired) error {
	meta, err := update(tx, project, feat, oddKey, id, w)
	if err != nil {
		return err
	}
	_, err = event.AddTx(tx, event.Insert{
		Type: event.TaskDone, Project: project, Scope: feat.ID, Title: w.title,
		RefID: id, Source: EventSource, MetaJSON: meta, Status: event.StatusDone,
	})
	return err
}

// update appends a task.update carrying the desired title and status. Its
// meta always names the odd_key, and carries the evidence and flag of a done
// task, so the newest update is the one the board reads its flag from.
func update(tx *sql.Tx, project string, feat odd.Feature, oddKey string, id int64, w desired) (string, error) {
	m := map[string]any{
		"schema_version": 1,
		"odd_key":        oddKey,
		"path":           feat.Path,
		"feature_title":  feat.Title,
	}
	if w.evidence != "" {
		m["evidence_type"] = "commit"
		m["value"] = w.evidence
	}
	if w.flag != "" {
		m["flag"] = w.flag
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	_, err = event.AddTx(tx, event.Insert{
		Type: event.TaskUpdate, Project: project, Scope: feat.ID, Title: w.title,
		RefID: id, Source: EventSource, MetaJSON: string(b), Status: w.status,
	})
	return string(b), err
}
