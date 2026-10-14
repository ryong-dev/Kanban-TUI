package sync

import (
	"database/sql"
	"fmt"
	"time"
)

// Source is a directory walked by Run for ODD feature docs. Every doc found
// under it belongs to Project.
type Source struct {
	Path      string `json:"path"`
	Project   string `json:"project"`
	CreatedTS int64  `json:"created_ts"`
}

// AddSource registers path as a scan root for project. The caller resolves
// path to an absolute directory and checks that project is registered.
func AddSource(d *sql.DB, path, project string) error {
	if path == "" {
		return fmt.Errorf("source path is required")
	}
	if project == "" {
		return fmt.Errorf("source project is required")
	}
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM sources WHERE path = ?`, path).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("source %s is already registered", path)
	}
	_, err := d.Exec(`INSERT INTO sources (path, project, created_ts) VALUES (?, ?, ?)`,
		path, project, time.Now().Unix())
	return err
}

// ListSources returns every registered source ordered by path.
func ListSources(d *sql.DB) ([]Source, error) {
	rows, err := d.Query(`SELECT path, project, created_ts FROM sources ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		var s Source
		if err := rows.Scan(&s.Path, &s.Project, &s.CreatedTS); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RemoveSource unregisters a source. Tasks already synced from it stay.
func RemoveSource(d *sql.DB, path string) error {
	res, err := d.Exec(`DELETE FROM sources WHERE path = ?`, path)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("source %s not found", path)
	}
	return nil
}
