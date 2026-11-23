package runner

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/ui"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/term"
)

// hold is jig up in the foreground: every port the images forward, and the
// UI, on localhost, held (reconnected when a pod is replaced) until it is
// interrupted. Then it takes down what it stood up, keeping the cluster, as
// jig down does. A second interrupt leaves it up, recorded: jig down
// finishes it.
func (r *runner) hold(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Println()
	services, err := r.spec.EffectiveDeployServices(r.spec.Name, r.o.Services)
	if err != nil {
		return err
	}
	changed := func(service string) func(string) {
		return func(pod string) { fmt.Printf("  %s %s: forwarding to %s\n", term.InfoMark(), service, pod) }
	}
	for _, svc := range services {
		ns := svc.Deploy.Namespace
		if ns == "" {
			ns = "default"
		}
		for _, p := range svc.Deploy.Ports {
			if !p.Forwarded() {
				continue
			}
			local, err := kubectl.Hold(ctx, r.cs, r.cfg, ns, svc.Deploy.Name, int(p.Port), int(p.Host), changed(svc.Deploy.Name))
			if err != nil {
				fmt.Printf("  %s %s:%d: %v\n", term.WarningMark(), svc.Deploy.Name, p.Port, err)
				continue
			}
			fmt.Printf("  %-14s %s %s\n", svc.Deploy.Name, term.Cyan(fmt.Sprintf("http://localhost:%d", local)), term.Dim(fmt.Sprintf("→ %d", p.Port)))
		}
	}
	if r.uiOn {
		local, err := kubectl.Hold(ctx, r.cs, r.cfg, ui.Namespace, ui.Service, ui.ServicePort, ui.LocalPort, changed("ui"))
		if err != nil {
			fmt.Printf("  %s UI: %v\n", term.WarningMark(), err)
		} else if token, expires, err := ui.Token(ctx, r.cs); err == nil {
			ui.Print(os.Stdout, local, r.uiSeen, token, expires)
		}
	}
	fmt.Printf("\n%s\n\n", term.Dim("Ctrl-C takes it down, keeping the cluster; jig up -d leaves it up instead."))
	go kubectl.FollowLogs(ctx, r.cs, r.logSources(ctx, services), os.Stdout)

	<-ctx.Done()
	stop()

	// A second interrupt, while it comes down, leaves it as it is.
	again := make(chan os.Signal, 1)
	signal.Notify(again, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(again)
	go func() {
		<-again
		fmt.Printf("\n%s left up, recorded: jig down takes it down\n", r.spec.Name)
		os.Exit(130)
	}()

	fmt.Printf("\n→ Taking %s down...\n", r.spec.Name)
	return Down(context.Background(), RecordPath(r.spec), DownOptions{KindBinDir: r.o.KindBinDir})
}

// logSources are what jig up follows the logs of: each image's Deployment,
// by its selector, then the data services' instances (every pod in their
// namespaces). Not operators, the UI, or charts and manifests: jig can't
// tell their app from their infrastructure.
func (r *runner) logSources(ctx context.Context, services cluster.Services) kubectl.LogSources {
	var out []kubectl.LogSource
	for _, svc := range services {
		ns := svc.Deploy.Namespace
		if ns == "" {
			ns = "default"
		}
		d, err := r.cs.AppsV1().Deployments(ns).Get(ctx, svc.Deploy.Name, metav1.GetOptions{})
		if err != nil || d.Spec.Selector == nil {
			continue
		}
		out = append(out, kubectl.LogSource{Name: svc.Deploy.Name, Namespace: ns, Selector: metav1.FormatLabelSelector(d.Spec.Selector)})
	}
	if r.dataPlan != nil {
		seen := map[string]bool{}
		for _, w := range r.dataPlan.Ready {
			if !seen[w.Namespace] {
				seen[w.Namespace] = true
				out = append(out, kubectl.LogSource{Namespace: w.Namespace})
			}
		}
	}
	return out
}
