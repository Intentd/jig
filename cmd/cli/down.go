package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/intentd/jig"
	"github.com/intentd/tools/term"
)

func downCmd() *cobra.Command {
	var file string
	var clean, volumes bool
	cmd := &cobra.Command{
		Use:   "down [file]",
		Short: "Tear down what jig up stood up",
		Long: `Read the record jig up wrote (.jig/up/<name>.json beside the jig) and tear
down what it stood up, newest first, in the context it was stood up in: the
UI, the releases, the manifests, the data services' Secrets and namespaces. The
cluster stays, and the next jig up uses it; --clean deletes it too, only when
jig created it (after a jig down as well): on one it didn't, it says so before
tearing down, and for a kind cluster how to delete it yourself. Named volumes
stay too, with the namespaces they are in, as docker compose down keeps them:
--volumes deletes them, as deleting the cluster does. A record whose context
is gone (the cluster deleted outside jig) has nothing to tear down: --clean
forgets it.`,
		Example: `  jig down
  jig down --clean      # the cluster too, when jig created it`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, _, err := load(target(args, file))
			if err != nil {
				return err
			}
			path := jig.Recorded(d)
			switch {
			case path == "":
				return fmt.Errorf("%s is not up: no %s", d.Name, ".jig/up/"+d.Name+".json")
			case jig.Standing(d) == "" && !clean && !volumes:
				fmt.Fprintf(cmd.OutOrStdout(), "%s is down already; its cluster and volumes are kept (--volumes deletes the volumes, --clean the cluster when jig created it)\n", d.Name)
				return nil
			}
			if err := jig.Down(cmd.Context(), path, jig.DownOptions{Clean: clean, Volumes: volumes}); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s is down\n", term.SuccessMark(), d.Name)
			return nil
		},
	}
	fileFlag(cmd, &file)
	cmd.Flags().BoolVar(&clean, "clean", false, "delete the cluster too, when jig created it")
	cmd.Flags().BoolVarP(&volumes, "volumes", "v", false, "delete the named volumes and the data services too, with their data")
	return cmd
}
