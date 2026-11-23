package cli

import (
	"github.com/intentd/jig"
	"github.com/intentd/tools/cluster"
	"github.com/spf13/cobra"
)

// Command returns the jig command: init, validate, plan, render, run, up,
// down, ui, clean and version.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:           binary,
		Short:         "Declare a Kubernetes environment and the checks that prove it correct",
		SilenceUsage:  true,
		SilenceErrors: true,
		// kubectl, helm and kind that jig installed earlier are found by
		// name, whichever command runs.
		PersistentPreRun: func(*cobra.Command, []string) { cluster.UseInstalledTools() },
	}
	cmd.AddCommand(
		initCmd(), validateCmd(),
		planCmd(), renderCmd(),
		runCmd(), upCmd(), downCmd(), psCmd(), logsCmd(), uiCmd(), cleanCmd(),
		versionCmd(),
	)
	return cmd
}

const (
	binary = jig.BinaryName
)
