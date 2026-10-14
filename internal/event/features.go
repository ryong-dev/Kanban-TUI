package event

import (
	"database/sql"
	"encoding/json"
	"sort"
	"time"
)

// SourceODD is the events.source value kb sync writes for tasks it ingests
// from ODD feature docs. It mirrors sync.EventSource; event cannot import sync.
const SourceODD = "odd"

// Feature is one ODD feature doc as the board sees it: the tasks sync created
// for a (project, scope) pair, rolled up into progress.
type Feature struct {
	Project string
	ID      string // the scope: the doc's feature ID
	Title   string // feature_title from the newest task metadata

	Done  int
	Total int

	// ActiveID and Active name the task in progress, when there is one. Zero
	// and empty mean the feature is idle.
	ActiveID int64
	Active   string

	// Unverified counts done tasks flagged completion-unverified: checked in
	// the doc without any commit proving them.
	Unverified int

	// LastTS is the most recent event touching any of the feature's tasks.
	LastTS int64

	// titleTS is the activity of the task the title was read from, so the
	// newest task wins when a doc was renamed between syncs.
	titleTS int64
}

// Complete reports whether every task of the feature is done.
func (f Feature) Complete() bool { return f.Total > 0 && f.Done == f.Total }

// ListFeatures rolls the synced ODD tasks of a project ("" = every project) up
// into features.
//
// The order answers "what is being worked on": features with a task in
// progress first, then started-or-not features still open, then complete ones.
// Each group runs most recent activity first. Complete features outside
// doneWindow are dropped, the same way the DONE column forgets old work; a
// zero window keeps them all.
func ListFeatures(d *sql.DB, project string, doneWindow time.Duration) ([]Feature, error) {
	q := `
        SELECT t.id, t.project, t.scope, t.title, t.status,
               COALESCE((SELECT MAX(e.ts) FROM events e
                         WHERE e.id = t.id OR e.ref_id = t.id), t.created_ts) AS last_ts,
               COALESCE(base.meta_json, ''),
` + flagMetaSelect + `
        FROM   v_task_latest t
        JOIN   events base ON base.id = t.id
        WHERE  t.source = ? AND t.scope IS NOT NULL AND t.scope != ''`
	args := []any{SourceODD}
	if project != "" {
		q += " AND t.project = ? "
		args = append(args, project)
	}
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byKey := map[string]*Feature{}
	var order []string
	activeTS := map[string]int64{}
	for rows.Next() {
		var (
			id                   int64
			proj, scope, title   string
			status               string
			lastTS               int64
			baseMeta, newestMeta string
		)
		if err := rows.Scan(&id, &proj, &scope, &title, &status, &lastTS, &baseMeta, &newestMeta); err != nil {
			return nil, err
		}
		key := ScopeKey(proj, scope)
		f, ok := byKey[key]
		if !ok {
			f = &Feature{Project: proj, ID: scope}
			byKey[key] = f
			order = append(order, key)
		}
		f.Total++
		if lastTS > f.LastTS {
			f.LastTS = lastTS
		}
		if t := featureTitle(newestMeta, baseMeta); t != "" && (f.Title == "" || lastTS >= f.titleTS) {
			f.Title, f.titleTS = t, lastTS
		}
		switch status {
		case StatusDone:
			f.Done++
			if flagFrom(newestMeta) == FlagCompletionUnverified {
				f.Unverified++
			}
		case StatusInProgress, StatusTesting:
			// Sync keeps one task in progress per feature; a hand-moved second
			// one must not flip the active task back and forth, so the most
			// recently touched one wins.
			if f.ActiveID == 0 || lastTS > activeTS[key] {
				f.ActiveID, f.Active = id, title
				activeTS[key] = lastTS
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	cutoff := int64(0)
	if doneWindow > 0 {
		cutoff = time.Now().Add(-doneWindow).Unix()
	}
	out := make([]Feature, 0, len(order))
	for _, key := range order {
		f := *byKey[key]
		if f.Title == "" {
			f.Title = f.ID
		}
		if f.Complete() && cutoff > 0 && f.LastTS < cutoff {
			continue
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool {
		gi, gj := featureGroup(out[i]), featureGroup(out[j])
		if gi != gj {
			return gi < gj
		}
		if out[i].LastTS != out[j].LastTS {
			return out[i].LastTS > out[j].LastTS
		}
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// featureGroup ranks a feature for ListFeatures: active, open, complete.
func featureGroup(f Feature) int {
	switch {
	case f.ActiveID != 0 && !f.Complete():
		return 0
	case !f.Complete():
		return 1
	default:
		return 2
	}
}

// featureTitle reads feature_title from the newest task.update metadata, then
// from the task.new metadata. Malformed metadata yields "".
func featureTitle(metas ...string) string {
	for _, m := range metas {
		if m == "" {
			continue
		}
		var v struct {
			FeatureTitle string `json:"feature_title"`
		}
		if json.Unmarshal([]byte(m), &v) == nil && v.FeatureTitle != "" {
			return v.FeatureTitle
		}
	}
	return ""
}

// CountOtherOpen counts the open tasks of a project ("" = every project) that
// did not come from an ODD doc: the board's "other tasks" bucket.
func CountOtherOpen(d *sql.DB, project string) (int, error) {
	q := `SELECT COUNT(*) FROM v_task_latest t
	      WHERE ` + openStatusSQL + ` AND COALESCE(t.source, '') != ?`
	args := []any{SourceODD}
	if project != "" {
		q += " AND t.project = ? "
		args = append(args, project)
	}
	var n int
	err := d.QueryRow(q, args...).Scan(&n)
	return n, err
}

// BoardFilter narrows ListByStatusFiltered to one slice of the board.
type BoardFilter struct {
	// Scope keeps only tasks with this scope (with Source, one feature).
	Scope string
	// Source keeps only tasks written by this source.
	Source string
	// ExcludeSource drops tasks written by this source.
	ExcludeSource string
}

// clause renders the filter as SQL ANDed onto a query over v_task_latest t.
func (f BoardFilter) clause() (string, []any) {
	q := ""
	var args []any
	if f.Scope != "" {
		q += " AND t.scope = ? "
		args = append(args, f.Scope)
	}
	if f.Source != "" {
		q += " AND t.source = ? "
		args = append(args, f.Source)
	}
	if f.ExcludeSource != "" {
		q += " AND COALESCE(t.source, '') != ? "
		args = append(args, f.ExcludeSource)
	}
	return q, args
}
