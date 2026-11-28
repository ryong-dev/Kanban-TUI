package cli

import (
	"github.com/spf13/cobra"
)

func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "kb",
		Short:         "Personal kanban — event-sourced task and scope tracker",
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.AddCommand(
		newInitCmd(),
		newAddCmd(),
		newListCmd(),
		newNoteCmd(),
		newNotesCmd(),
		newDoneCmd(),
		newMoveCmd(),
		newRmCmd(),
		newDemoteCmd(),
		newEventCmd(),
		newCountCmd(),
		newScopeCmd(),
		newViewCmd(),
		newProjectCmd(),
		newDetectProjectCmd(),
		newReconcileCmd(),
		newVersionCmd(),
		newUpdateCmd(),
		newSourceCmd(),
		newSyncCmd(),
		newSomedayCmd(),
	)
	return root
}
