package cli

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Ryong256/kanban/internal/event"
	"github.com/spf13/cobra"
)

func newCountCmd() *cobra.Command {
	var (
		project string
		all     bool
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   "count",
		Short: "Print open task count (waybar-friendly)",
		RunE: func(cmd *cobra.Command, args []string) error {
			d, closeDB, err := openDB()
			if err != nil {
				return err
			}
			defer closeDB()
			p := ""
			if !all {
				p = DetectProjectDB(d, project)
			}
			n, err := event.CountOpen(d, p)
			if err != nil {
				return err
			}
			if !jsonOut {
				fmt.Fprintln(cmd.OutOrStdout(), n)
				return nil
			}
			top, err := event.ListOpen(d, p, 3)
			if err != nil {
				return err
			}
			lines := make([]string, 0, len(top))
			for _, t := range top {
				lines = append(lines, "• "+t.Title)
			}
			tooltip := "no open tasks"
			if len(lines) > 0 {
				tooltip = strings.Join(lines, "\n")
			}
			active, err := activeFeatures(d, p)
			if err != nil {
				return err
			}
			// text/alt/tooltip/class keep waybar's open-task shape; features
			// and active_features are additive for readers that know them.
			out := map[string]any{
				"text":            fmt.Sprintf("%d", n),
				"alt":             fmt.Sprintf("%d", n),
				"tooltip":         tooltip,
				"class":           classFor(n),
				"features":        active,
				"active_features": len(active),
			}
			b, err := json.Marshal(out)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), string(b))
			return nil
		},
	}
	cmd.Flags().StringVarP(&project, "project", "p", "", "project (auto-detected)")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "count across all projects")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "waybar JSON output")
	return cmd
}

// countFeature is one active feature in kb count --json.
type countFeature struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project string `json:"project"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Active  string `json:"active"`
}

// activeFeatures lists the features with a task in progress, most recently
// active first. Never nil, so the JSON carries [] rather than null.
func activeFeatures(d *sql.DB, project string) ([]countFeature, error) {
	feats, err := event.ListFeatures(d, project, 0)
	if err != nil {
		return nil, err
	}
	out := []countFeature{}
	for _, f := range feats {
		if f.ActiveID == 0 || f.Complete() {
			continue
		}
		out = append(out, countFeature{ID: f.ID, Title: f.Title, Project: f.Project,
			Done: f.Done, Total: f.Total, Active: f.Active})
	}
	return out, nil
}

func classFor(n int) string {
	switch {
	case n == 0:
		return "empty"
	case n < 5:
		return "low"
	case n < 10:
		return "medium"
	default:
		return "high"
	}
}
