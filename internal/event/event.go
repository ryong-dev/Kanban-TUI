package event

import (
	"database/sql"
	"fmt"
	"time"
)

type Type string

const (
	TaskNew     Type = "task.new"
	TaskDone    Type = "task.done"
	TaskUpdate  Type = "task.update"
	ScopeShift  Type = "scope.shift"
	ScopeExpand Type = "scope.expand"
	// Note records something that already happened. It has no status and never
	// enters the board, so it cannot rot in backlog the way a task can.
	Note Type = "note"
)

func ValidType(t string) bool {
	switch Type(t) {
	case TaskNew, TaskDone, TaskUpdate, ScopeShift, ScopeExpand, Note:
		return true
	}
	return false
}

// Valid status values for tasks.
const (
	StatusBacklog    = "backlog"
	StatusInProgress = "in_progress"
	StatusTesting    = "testing"
	StatusDone       = "done"
)

var validStatuses = map[string]bool{
	StatusBacklog:    true,
	StatusInProgress: true,
	StatusTesting:    true,
	StatusDone:       true,
	StatusSomeday:    true,
}

func ValidStatus(s string) bool {
	return validStatuses[s]
}

// AllStatuses returns the ordered list of kanban columns. StatusSomeday is a
// valid status but deliberately not a column: parked tasks stay off the board.
func AllStatuses() []string {
	return []string{StatusBacklog, StatusInProgress, StatusTesting, StatusDone}
}

type Event struct {
	ID        int64
	TS        int64
	Type      Type
	Project   string
	Scope     sql.NullString
	Title     string
	Body      sql.NullString
	RefID     sql.NullInt64
	SessionID sql.NullString
	Source    string
	MetaJSON  sql.NullString
	Status    sql.NullString
}

type Insert struct {
	Type      Type
	Project   string
	Scope     string
	Title     string
	Body      string
	RefID     int64
	SessionID string
	Source    string
	MetaJSON  string
	Status    string
}

// Execer is satisfied by *sql.DB and *sql.Tx, so callers can append several
// events inside one transaction.
type Execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func Add(d *sql.DB, in Insert) (int64, error) {
	return AddTx(d, in)
}

// AddTx appends one event through x, which may be a transaction.
func AddTx(x Execer, in Insert) (int64, error) {
	if !ValidType(string(in.Type)) {
		return 0, fmt.Errorf("invalid event type: %q", in.Type)
	}
	if in.Project == "" {
		return 0, fmt.Errorf("project is required")
	}
	if in.Title == "" {
		return 0, fmt.Errorf("title is required")
	}
	if in.Source == "" {
		in.Source = "manual"
	}
	// Default status for new tasks
	if in.Status == "" && in.Type == TaskNew {
		in.Status = StatusBacklog
	}
	res, err := x.Exec(`
        INSERT INTO events (ts, type, project, scope, title, body, ref_id, session_id, source, meta_json, status)
        VALUES (?,  ?,    ?,       ?,     ?,     ?,    ?,      ?,          ?,      ?,     ?)
    `,
		time.Now().Unix(),
		string(in.Type),
		in.Project,
		nullStr(in.Scope),
		in.Title,
		nullStr(in.Body),
		nullInt(in.RefID),
		nullStr(in.SessionID),
		in.Source,
		nullStr(in.MetaJSON),
		nullStr(in.Status),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(i int64) any {
	if i == 0 {
		return nil
	}
	return i
}
