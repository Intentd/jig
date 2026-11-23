package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/intentd/jig"
	"github.com/intentd/tools/cluster"
)

func upCmd() *cobra.Command {
	var file, context, kindVersion, dataChart string
	var useCurrent, replace, detach bool
	var workers, parallel int
	var services []string
	cmd := &cobra.Command{
		Use:   "up [file]",
		Short: "Stand it all up to develop in: in the foreground, or -d",
		Long: `In the foreground, as docker compose up: stand it up, forward every port the
images forward (and the UI) to localhost, and hold them, reconnecting when a
pod is replaced, until Ctrl-C, which takes it down and keeps the cluster.
-d (--detach) stands it up and returns; jig down takes it down.

Standing it up does what a run does before its checks: the cluster, the images, the
data services, the deployments, apply and helm, the steps, and
the UI when ui: is on. Then leave it all standing, recorded in
.jig/up/<name>.json beside the jig: jig down tears it down, and jig run
refuses while it is up. If a step fails, what ran is recorded all the same.

Run again on what is up, it updates it: the same cluster, the images rebuilt,
loaded and their Deployments restarted, the manifests and charts applied
again, the steps run again; the data services are kept as it is, with its
passwords. --replace tears it down and stands it up anew.

No checks and no imports: jig run is for those.`,
		Example: `  jig up                # in the foreground: Ctrl-C takes it down
  jig up -d             # detached
  jig up ./e2e/jig.yaml --context kind-dev
  jig up                # again: update what is up
  jig up --replace      # tear down what is up, then stand it up anew`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, path, err := load(target(args, file))
			if err != nil {
				return err
			}
			if useCurrent && !cluster.ClusterReachable() {
				return fmt.Errorf("cannot reach a Kubernetes cluster: check your kubeconfig, or run without --use-current")
			}
			if context != "" && !cluster.CheckContext(context) {
				return fmt.Errorf("Kubernetes context %q does not exist in the current kubeconfig", context)
			}
			if replace {
				if err := notStanding(cmd, d, true); err != nil {
					return err
				}
			}
			return jig.Up(cmd.Context(), d, jig.Options{
				Context: context, UseCurrent: useCurrent,
				Workers: workers, KindVersion: kindVersion,
				Services: services, DataChart: dataChart,
				Parallel: parallel, SpecPath: path, Detach: detach,
			})
		},
	}
	fileFlag(cmd, &file)
	f := cmd.Flags()
	f.BoolVar(&useCurrent, "use-current", false, "stand it up in the current kubeconfig context; no cluster is created")
	f.StringVarP(&context, "context", "c", "", "stand it up in this kubeconfig context; no cluster is created")
	f.BoolVarP(&detach, "detach", "d", false, "stand it up and return: no forwards, jig down takes it down")
	f.BoolVarP(&replace, "replace", "r", false, "when it is up, tear that down and stand it up anew (without: update it)")
	f.IntVarP(&workers, "workers", "w", 0, "kind worker nodes for a cluster it creates (0: control plane only)")
	f.StringVar(&kindVersion, "kind-version", "", "kind version to use (default: kind's own)")
	f.StringSliceVarP(&services, "services", "s", nil, "the services to stand up, by name or image: narrows services, never adds to it")
	f.StringVar(&dataChart, "data-chart", "", "the data-services chart for data (default: the chart jig pins)")
	f.IntVarP(&parallel, "parallel", "p", 0, "how many images build at once (default: min(4, CPUs/2))")
	return cmd
}

// notStanding is nil when d is not up. When it is, --replace tears it down
// first; without, it is an error naming the record, so a run's teardown
// never removes what jig up left.
func notStanding(cmd *cobra.Command, d *jig.Declaration, replace bool) error {
	path := jig.Standing(d)
	if path == "" {
		return nil
	}
	if !replace {
		return fmt.Errorf("%s is up (%s): jig down first, or --replace", d.Name, path)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "→ %s is up: tearing it down first (--replace)\n", d.Name)
	return jig.Down(cmd.Context(), path, jig.DownOptions{})
}
