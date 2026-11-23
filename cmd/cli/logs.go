package cli

import (
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/intentd/jig"
)

func logsCmd() *cobra.Command {
	var file, kubeContext string
	var o jig.LogsOptions
	cmd := &cobra.Command{
		Use:   "logs [service...]",
		Short: "Print the logs of what jig up stood up",
		Long: `Print the logs of a jig's services as jig up does, each line prefixed and
colored by its name: each image's pods, and the data services' instances (every
pod in their namespaces). Name services to print only them: an image, or an
data services namespace. They are found by the labels jig stamps, in the context
jig up recorded, else the current one.

Without --follow, each running pod's log so far; with it, streamed until
interrupted, following the pods that come later (a rollout, a restart).`,
		Example: `  jig logs
  jig logs -f api worker
  jig logs -f -l tier=backend
  jig logs --tail 50 --since 10m`,
		RunE: func(cmd *cobra.Command, args []string) error {
			d, _, err := load(target(nil, file))
			if err != nil {
				return err
			}
			ctx, cancel := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer cancel()
			o.Services, o.Context, o.Out = args, kubeContext, cmd.OutOrStdout()
			return jig.Logs(ctx, d, o)
		},
	}
	// -f is --follow here, as in docker compose logs: the file is --file.
	cmd.Flags().StringVar(&file, "file", "", "the jig to read, or a directory with a "+defaultFile+" (default "+defaultFile+")")
	cmd.Flags().BoolVarP(&o.Follow, "follow", "f", false, "stream the logs until interrupted")
	cmd.Flags().Int64Var(&o.Tail, "tail", 0, "lines from the end of each log (0: all)")
	cmd.Flags().DurationVar(&o.Since, "since", 0, "only lines newer than this, e.g. 10m")
	cmd.Flags().StringVarP(&o.Selector, "selector", "l", "", "only the services whose labels match, as kubectl -l (tier=backend)")
	cmd.Flags().StringVarP(&kubeContext, "context", "c", "", "the kubeconfig context (default: the one jig up recorded, else the current one)")
	return cmd
}
