package event

import (
	"database/sql"
	"time"
)

// StatusSomeday parks a task off the board without closing it. It is a real
// status — the task keeps its history and `kb move <id> backlog` brings it
// back — but no column shows it and it is not counted as open. Closing stale
// rows as done would be a lie and deleting them would lose the idea; parking
// them is the honest middle.
const StatusSomeday = "someday"

// openStatusSQL selects the tasks that are on someone's plate: not done and
// not parked. Every "open" query over v_task_latest t shares it, so a new
// parking status cannot leak back onto one surface.
const openStatusSQL = ` t.status NOT IN ('done', 'someday') `

// ListSomeday returns the parked tasks of a project ("" = every project),
// most recently parked first.
func ListSomeday(d *sql.DB, project string) ([]OpenTask, error) {
	q := taskSelect + ` WHERE t.status = 'someday' `
	args := []any{}
	if project != "" {
		q += " AND t.project = ? "
		args = append(args, project)
	}
	q += " ORDER BY last_ts DESC, t.id DESC "
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	return scanTasks(rows)
}

// CountSomeday counts the parked tasks of a project ("" = every project).
func CountSomeday(d *sql.DB, project string) (int, error) {
	q := `SELECT COUNT(*) FROM v_task_latest t WHERE t.status = 'someday'`
	args := []any{}
	if project != "" {
		q += " AND t.project = ? "
		args = append(args, project)
	}
	var n int
	err := d.QueryRow(q, args...).Scan(&n)
	return n, err
}

// SweepSomeday parks every open task of a project ("" = every project) whose
// last activity is older than cutoff (unix seconds) and that did not come from
// an ODD doc. ODD tasks are never swept: their doc, not their age, decides
// their state, and kb sync would only fight the move.
//
// It returns the tasks it parked, or would park when dryRun is set. All moves
// land in one transaction, so a failed sweep leaves the board untouched.
func SweepSomeday(d *sql.DB, project string, cutoff int64, dryRun bool, source string) ([]OpenTask, error) {
	q := `SELECT * FROM (` + taskSelect + ` WHERE ` + openStatusSQL + `
	        AND COALESCE(t.source, '') != ? `
	args := []any{SourceODD}
	if project != "" {
		q += " AND t.project = ? "
		args = append(args, project)
	}
	q += `) WHERE last_ts < ? ORDER BY last_ts ASC, id ASC`
	args = append(args, cutoff)
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	tasks, err := scanTasks(rows)
	if err != nil || dryRun || len(tasks) == 0 {
		return tasks, err
	}

	if source == "" {
		source = "manual"
	}
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for _, t := range tasks {
		// The title is the current one (v_task_latest), as MoveTask would
		// otherwise write the original: a rename must survive being parked.
		if _, err := tx.Exec(`
            INSERT INTO events (ts, type, project, title, ref_id, source, status)
            VALUES (?, 'task.update', ?, ?, ?, ?, ?)
        `, now, t.Project, t.Title, t.ID, source, StatusSomeday); err != nil {
			return nil, err
		}
	}
	return tasks, tx.Commit()
}
