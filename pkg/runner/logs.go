package runner

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/spec"
)

// LogsOptions configure Logs.
type LogsOptions struct {
	// Services are the services and data services namespaces to print; none is
	// every one.
	Services []string
	// Selector narrows them to the services whose labels match it, as
	// kubectl -l; the data services, which doesn't carry them, is left out.
	Selector string
	// Follow streams the logs until ctx ends; without, each running pod's
	// log so far.
	Follow bool
	// Tail is how many lines from the end of each (0: all); Since how far
	// back.
	Tail  int64
	Since time.Duration
	// Context is the kubectl context; empty, the record's, else the
	// current one.
	Context string
	Out     io.Writer
}

// Logs prints the logs of what d stood up, as jig up prints them: each
// image's pods, then the data services' instances (every pod in the
// namespaces of its Secrets), found by the labels jig stamps.
func Logs(ctx context.Context, d *spec.Declaration, o LogsOptions) error {
	cs, rec, err := recordedClient(d, o.Context)
	if err != nil {
		return err
	}
	if rec != nil && rec.Down && o.Context == "" {
		return fmt.Errorf("%s is down: jig up stands it up", d.Name)
	}
	sources, err := logSourcesOf(ctx, cs, d.Name, o.Services, o.Selector)
	if err != nil {
		return err
	}
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	kubectl.StreamLogs(ctx, cs, sources, kubectl.StreamOptions{Follow: o.Follow, Tail: o.Tail, Since: int64(o.Since.Seconds())}, out)
	return nil
}

// logSourcesOf are the log sources of the jig name in the cluster: an
// image's Deployments by its label, data services namespace whole. services
// picks some of them by name.
func logSourcesOf(ctx context.Context, cs kubernetes.Interface, name string, services []string, selector string) (kubectl.LogSources, error) {
	if _, err := serviceSelector(selector); err != nil {
		return nil, err
	}
	sel := spec.LabelSelector(name)
	deps, err := cs.AppsV1().Deployments("").List(ctx, metav1.ListOptions{LabelSelector: withSelector(sel+","+spec.LabelPart+"="+spec.PartService, selector)})
	if err != nil {
		return nil, err
	}
	var running []string
	for _, d := range deps.Items {
		if svc := d.Labels[spec.LabelService]; svc != "" && !slices.Contains(running, svc) {
			running = append(running, svc)
		}
	}
	secrets, err := cs.CoreV1().Secrets("").List(ctx, metav1.ListOptions{LabelSelector: sel + "," + spec.LabelPart + "=" + spec.PartData})
	if err != nil {
		return nil, err
	}
	var namespaces []string
	for _, s := range secrets.Items {
		// The data services don't carry the services' labels.
		if selector == "" && !slices.Contains(namespaces, s.Namespace) {
			namespaces = append(namespaces, s.Namespace)
		}
	}
	sort.Strings(running)
	sort.Strings(namespaces)

	wanted := func(n string) bool { return len(services) == 0 || slices.Contains(services, n) }
	for _, s := range services {
		if !slices.Contains(running, s) && !slices.Contains(namespaces, s) {
			return nil, fmt.Errorf("%s has no service %q running: it has %s", name, s, orNone(append(running, namespaces...)))
		}
	}
	var out kubectl.LogSources
	for _, svc := range running {
		if wanted(svc) {
			out = append(out, kubectl.LogSource{Name: svc, Selector: withSelector(sel+","+spec.LabelPart+"="+spec.PartService+","+spec.LabelService+"="+svc, selector)})
		}
	}
	for _, ns := range namespaces {
		if wanted(ns) {
			out = append(out, kubectl.LogSource{Namespace: ns})
		}
	}
	if len(out) == 0 && selector != "" {
		return nil, fmt.Errorf("%s has no service running whose labels match %s", name, selector)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s has nothing running to print the logs of: is it up?", name)
	}
	return out, nil
}

// serviceSelector is the matcher of a -l selector, matching everything
// when it is empty.
func serviceSelector(selector string) (func(map[string]string) bool, error) {
	if selector == "" {
		return func(map[string]string) bool { return true }, nil
	}
	s, err := labels.Parse(selector)
	if err != nil {
		return nil, fmt.Errorf("-l %s: %w", selector, err)
	}
	return func(m map[string]string) bool { return s.Matches(labels.Set(m)) }, nil
}

// withSelector is jig's selector with the user's -l added.
func withSelector(jig, selector string) string {
	if selector == "" {
		return jig
	}
	return jig + "," + selector
}

func orNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}
