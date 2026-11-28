package cli

import (
	"github.com/Ryong256/kanban/internal/tui"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
)

func newViewCmd() *cobra.Command {
	var (
		project string
		all     bool
	)
	cmd := &cobra.Command{
		Use:     "view",
		Aliases: []string{"v", "tui"},
		Short:   "Interactive kanban board TUI",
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

			m := tui.NewModel(d, p)
			program := tea.NewProgram(m, tea.WithAltScreen())
			_, err = program.Run()
			return err
		},
	}
	cmd.Flags().StringVarP(&project, "project", "p", "", "project name (auto-detected)")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "show tasks across all projects")
	return cmd
}
