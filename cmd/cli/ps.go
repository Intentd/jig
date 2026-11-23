package cli

import (
	"github.com/spf13/cobra"

	"github.com/intentd/jig"
)

func psCmd() *cobra.Command {
	var file, kubeContext, namespace, selector, format string
	var o jig.PsOptions
	cmd := &cobra.Command{
		Use:   "ps [service...]",
		Short: "Show what jig up stood up, and how it is doing",
		Long: `Show a jig's status, as docker compose ps does: whether it is up (or down
with its cluster kept, or stopped at a failed step), the context and cluster,
then each service's Deployment (ready, restarts, image, ports, and why a pod
isn't running), the data services' namespaces, the named volumes and the UI. A
service the jig deploys that is missing from the cluster while it is up is
shown as missing. They are found by the labels jig stamps, in the context
jig up recorded, else the current one. Name services to show only them,
--namespace to show only what is in one namespace, or -l to show only the
services whose labels (services.<name>.labels) match.`,
		Example: `  jig ps
  jig ps api
  jig ps -n dev
  jig ps -l tier=backend
  jig ps --format json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			d, _, err := load(target(nil, file))
			if err != nil {
				return err
			}
			o.Services, o.Context, o.Namespace, o.Selector = args, kubeContext, namespace, selector
			st, err := jig.Ps(cmd.Context(), d, o)
			if err != nil {
				return err
			}
			return st.Write(cmd.OutOrStdout(), format)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "the jig to read, or a directory with a "+defaultFile+" (default "+defaultFile+")")
	cmd.Flags().StringVarP(&kubeContext, "context", "c", "", "the kubeconfig context (default: the one jig up recorded, else the current one)")
	cmd.Flags().StringVarP(&namespace, "namespace", "n", "", "only what is in this namespace")
	cmd.Flags().StringVarP(&selector, "selector", "l", "", "only the services whose labels match, as kubectl -l (tier=backend)")
	cmd.Flags().StringVarP(&format, "format", "o", "text", "text or json")
	return cmd
}
