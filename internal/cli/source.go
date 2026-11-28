package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/Ryong256/kanban/internal/project"
	kbsync "github.com/Ryong256/kanban/internal/sync"
	"github.com/spf13/cobra"
)

func newSourceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "source",
		Short: "Manage the directories kb sync scans for ODD feature docs",
	}
	cmd.AddCommand(newSourceAddCmd(), newSourceListCmd(), newSourceRmCmd())
	return cmd
}

func newSourceAddCmd() *cobra.Command {
	var proj string
	cmd := &cobra.Command{
		Use:   "add <path>",
		Short: "Register a directory to scan for odd/tasks/*.md",
		Long: `Register a directory to scan for ODD feature docs (odd/tasks/*.md).

Every doc found under it is synced into --project, which must already be
registered (kb project add). Without --project, the registered project whose
path contains <path> is used.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			if info, err := os.Stat(path); err != nil {
				return err
			} else if !info.IsDir() {
				return fmt.Errorf("%s is not a directory", path)
			}
			d, closeDB, err := openDB()
			if err != nil {
				return err
			}
			defer closeDB()

			if proj == "" {
				p, found, err := project.FindByPath(d, path)
				if err != nil {
					return err
				}
				if !found {
					return fmt.Errorf("no registered project contains %s: pass --project <name>", path)
				}
				proj = p.Name
			} else {
				names, err := project.Names(d)
				if err != nil {
					return err
				}
				if !slices.Contains(names, proj) {
					return fmt.Errorf("project %q is not registered: add it with kb project add first", proj)
				}
			}
			if err := kbsync.AddSource(d, path, proj); err != nil {
				return err
			}
			outf(cmd, "source %s added (project %s)\n", path, proj)
			return nil
		},
	}
	cmd.Flags().StringVarP(&proj, "project", "p", "", "registered project the docs belong to (default: project containing <path>)")
	return cmd
}

func newSourceListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List registered sources",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			d, closeDB, err := openDB()
			if err != nil {
				return err
			}
			defer closeDB()
			srcs, err := kbsync.ListSources(d)
			if err != nil {
				return err
			}
			if len(srcs) == 0 {
				outln(cmd, "no sources registered")
				return nil
			}
			for _, s := range srcs {
				outf(cmd, "%-20s  %s\n", s.Project, s.Path)
			}
			return nil
		},
	}
}

func newSourceRmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm <path>",
		Short: "Unregister a source; tasks already synced from it stay",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			d, closeDB, err := openDB()
			if err != nil {
				return err
			}
			defer closeDB()
			if err := kbsync.RemoveSource(d, path); err != nil {
				return err
			}
			outf(cmd, "source %s removed\n", path)
			return nil
		},
	}
}
