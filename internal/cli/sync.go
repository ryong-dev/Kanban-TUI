package cli

import (
	"encoding/json"
	"fmt"

	kbsync "github.com/Ryong256/kanban/internal/sync"
	"github.com/spf13/cobra"
)

func newSyncCmd() *cobra.Command {
	var (
		dryRun, jsonOut bool
		project         string
	)
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Ingest ODD feature docs from registered sources",
		Long: `Ingest ODD feature docs (odd/tasks/*.md) found under every registered source
(kb source add) into the event log. Docs are only read, never written.

Each task becomes a kb task with source odd and the feature ID as scope:
checked tasks are done (their commits as evidence; none recorded flags them
completion-unverified), the first open task of a started feature is
in_progress and the rest are backlog. Events are appended only when a task's
title or status changed, so re-running sync over unchanged docs appends
nothing. Tasks removed from a doc, or unchecked after done, are left as they
are and counted as skipped.

--project limits the run to the sources registered for one project, which is
what the session-start hooks use to stay fast.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			d, closeDB, err := openDB()
			if err != nil {
				return err
			}
			defer closeDB()
			res, err := kbsync.Run(d, kbsync.Options{DryRun: dryRun, Project: project})
			if err != nil {
				return err
			}
			if jsonOut {
				b, err := json.Marshal(res)
				if err != nil {
					return err
				}
				outln(cmd, string(b))
				return nil
			}
			for _, f := range res.Features {
				outf(cmd, "%s %s %d/%d\n", f.Project, f.ID, f.Done, f.Total)
			}
			for _, e := range res.Errors {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", e)
			}
			prefix := ""
			if res.DryRun {
				prefix = "dry run: "
			}
			outf(cmd, "%snew %d, updated %d, done %d, skipped %d\n", prefix, res.New, res.Updated, res.Done, res.Skipped)
			return nil
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would change without appending events")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "JSON output")
	cmd.Flags().StringVarP(&project, "project", "p", "", "only sync this project's sources")
	return cmd
}
