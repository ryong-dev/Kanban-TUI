package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Ryong256/kanban/internal/event"
	"github.com/spf13/cobra"
)

// defaultSomedayAge is how long a task may sit untouched before a sweep parks it.
const defaultSomedayAge = "30d"

func newSomedayCmd() *cobra.Command {
	var (
		project string
		all     bool
	)
	cmd := &cobra.Command{
		Use:   "someday",
		Short: "List tasks parked off the board (defaults to current project)",
		Long: `List tasks parked in someday.

A someday task is neither open nor done: it stays off the board, kb list,
kb count and the reconcile stale review, but keeps its history. Bring one back
with ` + "`kb move <id> backlog`" + `. Park stale tasks in bulk with kb someday sweep.`,
		Args: cobra.NoArgs,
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
			tasks, err := event.ListSomeday(d, p)
			if err != nil {
				return err
			}
			if len(tasks) == 0 {
				outln(cmd, "no someday tasks")
				return nil
			}
			printSomeday(cmd, tasks, all, true)
			return nil
		},
	}
	cmd.Flags().StringVarP(&project, "project", "p", "", "project name (auto-detected)")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "list across all projects")
	cmd.AddCommand(newSomedaySweepCmd())
	return cmd
}

func newSomedaySweepCmd() *cobra.Command {
	var (
		project   string
		all       bool
		olderThan string
		dryRun    bool
	)
	cmd := &cobra.Command{
		Use:   "sweep",
		Short: "Park open tasks untouched for longer than a threshold",
		Long: `Move every open task whose last activity is older than --older-than into
someday. Tasks synced from ODD feature docs are never swept: their doc decides
their state. Use --dry-run to see what would move.

Outside a project (no --project, KB_PROJECT, registered path or git root)
sweep refuses to run unless --all asks for every project.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			age, err := ParseAge(olderThan)
			if err != nil {
				return fmt.Errorf("--older-than: %w", err)
			}
			d, closeDB, err := openDB()
			if err != nil {
				return err
			}
			defer closeDB()
			p := ""
			if !all {
				// An empty project means every project to SweepSomeday, so a
				// sweep run outside any project must not fall through to it.
				if p = DetectProjectDB(d, project); p == "" {
					return fmt.Errorf("no project detected here: pass --project <name>, or --all to sweep every project")
				}
			}
			cutoff := time.Now().Add(-age).Unix()
			tasks, err := event.SweepSomeday(d, p, cutoff, dryRun, "manual")
			if err != nil {
				return err
			}
			printSomeday(cmd, tasks, all, false)
			if dryRun {
				outf(cmd, "dry run: would park %d task(s) untouched for %s%s\n", len(tasks), olderThan, projectSuffix(p))
				return nil
			}
			outf(cmd, "parked %d task(s) untouched for %s%s\n", len(tasks), olderThan, projectSuffix(p))
			return nil
		},
	}
	cmd.Flags().StringVarP(&project, "project", "p", "", "project name (auto-detected)")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "sweep every project")
	cmd.Flags().StringVar(&olderThan, "older-than", defaultSomedayAge, "minimum time since last activity (e.g. 30d, 2w, 72h)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what would move without moving it")
	return cmd
}

// printSomeday lists tasks one per line. Parked tasks show how long ago they
// were parked; sweep candidates show how long they have been idle.
func printSomeday(cmd *cobra.Command, tasks []event.OpenTask, all, parked bool) {
	now := time.Now().Unix()
	for _, t := range tasks {
		scope := ""
		if t.Scope.Valid && t.Scope.String != "" {
			scope = " [" + t.Scope.String + "]"
		}
		proj := ""
		if all {
			proj = " (" + t.Project + ")"
		}
		idle := fmt.Sprintf(" %dd idle", (now-t.LastTS)/(24*60*60))
		if parked {
			idle = fmt.Sprintf(" parked %dd ago", (now-t.StatusSince)/(24*60*60))
		}
		outf(cmd, "#%-4d  %s%s%s%s  %s\n", t.ID, time.Unix(t.TS, 0).Format("Jan 02 15:04"), proj, scope, idle, t.Title)
	}
}

// ParseAge reads a positive age: a whole number of days (30d) or weeks (2w),
// or any Go duration (72h, 90m).
func ParseAge(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	var d time.Duration
	if n := len(s); n > 1 && (s[n-1] == 'd' || s[n-1] == 'w') {
		v, err := strconv.Atoi(s[:n-1])
		if err != nil {
			return 0, fmt.Errorf("invalid age %q (want e.g. 30d, 2w or 72h)", s)
		}
		unit := 24 * time.Hour
		if s[n-1] == 'w' {
			unit *= 7
		}
		d = time.Duration(v) * unit
	} else {
		var err error
		if d, err = time.ParseDuration(s); err != nil {
			return 0, fmt.Errorf("invalid age %q (want e.g. 30d, 2w or 72h)", s)
		}
	}
	if d <= 0 {
		return 0, fmt.Errorf("age %q must be positive", s)
	}
	return d, nil
}
