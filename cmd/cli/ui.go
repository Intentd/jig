package cli

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/intentd/tools/kubeclient"
	"github.com/spf13/cobra"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/jig/pkg/ui"
	"github.com/intentd/tools/term"
)

func uiCmd() *cobra.Command {
	var file, kubeContext string
	var allowed, restricted []string
	var port int
	var token, uninstall, exec bool
	cmd := &cobra.Command{
		Use:   "ui [file]",
		Short: "Open a UI on the cluster, with a shell into its containers",
		Long: `Install or update Headlamp (and metrics-server, for CPU and memory) on the
current cluster, or --context (which becomes the current one), and forward it
to localhost. The URL and a token to sign in are printed; it stays in the
foreground until interrupted.

By default it views the whole cluster (no Secrets), with a shell into every
namespace but the cluster's own (kube-system, kube-public, kube-node-lease,
local-path-storage) and its own. The jig's ui:, or --namespaces
(only those) or --restricted (all but those), narrows both; Headlamp then
needs those namespaces in its Allowed namespaces setting, which is printed.
--exec=false is views and logs only.

--token prints a fresh token only (one lasts an hour); --uninstall removes
the UI and what jig made for it.`,
		Example: `  jig ui
  jig ui --namespaces shop,data
  jig ui --token`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			ctx, cancel := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer cancel()

			if kubeContext != "" {
				// Helm and metrics-server install into the current context.
				if out, err := kubectl.UseContext(ctx, kubeContext); err != nil {
					return fmt.Errorf("switching to context %s: %w\n%s", kubeContext, err, out)
				}
			}
			cfg, cs, err := clients(kubeContext)
			if err != nil {
				return err
			}
			switch {
			case uninstall:
				if err := ui.Uninstall(ctx, cs); err != nil {
					return err
				}
				fmt.Fprintf(out, "%s UI removed\n", term.SuccessMark())
				return nil
			case token:
				t, expires, err := ui.Token(ctx, cs)
				if err != nil {
					return fmt.Errorf("%w (is the UI installed? jig ui)", err)
				}
				fmt.Fprintf(out, "%s\n", t)
				fmt.Fprintln(cmd.ErrOrStderr(), term.Dim("expires "+expires.Local().Format(time.Kitchen)))
				return nil
			}

			access, err := uiAccess(args, file, allowed, restricted)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("exec") {
				access.Exec = exec
			}
			fmt.Fprintf(out, "%s Installing Headlamp...\n", term.InfoMark())
			seen, err := ui.Install(ctx, cs, access)
			if err != nil {
				return err
			}
			local, stop, err := kubectl.Forward(ctx, cs, cfg, ui.Namespace, ui.Service, ui.ServicePort, port)
			if err != nil {
				return err
			}
			defer stop()
			t, expires, err := ui.Token(ctx, cs)
			if err != nil {
				return err
			}
			ui.Print(out, local, seen, t, expires)
			fmt.Fprintln(out, term.Dim("Ctrl-C stops the forward; the UI stays installed (jig ui --uninstall removes it)."))
			<-ctx.Done()
			return nil
		},
	}
	fileFlag(cmd, &file)
	cmd.Flags().StringVarP(&kubeContext, "context", "c", "", "the kubeconfig context to use (default: the current one)")
	cmd.Flags().StringSliceVarP(&allowed, "namespaces", "n", nil, "the only namespaces the UI sees")
	cmd.Flags().StringSliceVarP(&restricted, "restricted", "r", nil, "namespaces the UI does not see")
	cmd.Flags().IntVarP(&port, "port", "p", ui.LocalPort, "the localhost port, or the next free one")
	cmd.Flags().BoolVarP(&exec, "exec", "e", true, "a shell into the containers of the namespaces it sees")
	cmd.Flags().BoolVarP(&token, "token", "t", false, "print a fresh token to sign in with, and nothing else")
	cmd.Flags().BoolVar(&uninstall, "uninstall", false, "remove the UI and what jig made for it")
	cmd.MarkFlagsMutuallyExclusive("namespaces", "restricted")
	cmd.MarkFlagsMutuallyExclusive("token", "uninstall")
	return cmd
}

// uiAccess is what the UI may do: the jig's ui: when there is a
// jig (none in the folder is the default), with --namespaces or
// --restricted in place of its namespaces.
func uiAccess(args []string, file string, allowed, restricted []string) (ui.Access, error) {
	access := ui.AccessOf(nil)
	path := target(args, file)
	_, err := os.Stat(path)
	switch {
	case err == nil || len(args) > 0 || file != "":
		d, _, err := load(path)
		if err != nil {
			return access, err
		}
		if d.UI != nil {
			access = ui.AccessOf(d.UI)
		}
	case !errors.Is(err, os.ErrNotExist):
		return access, err
	}
	if len(allowed) > 0 || len(restricted) > 0 {
		access.Namespaces = spec.UINamespaces{Allowed: allowed, Restricted: restricted}
	}
	return access, nil
}

// clients are the Kubernetes clients for kubeContext, the current one when
// empty. The kubeconfig is read, not changed.
func clients(kubeContext string) (*rest.Config, kubernetes.Interface, error) {
	return kubeclient.Clientset(kubeContext)
}
