package data

import (
	"context"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/jig/pkg/data/operator"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/command"
	"github.com/intentd/tools/term"
)

// The data-services chart jig installs by default, pinned per jig release.
const (
	DataServicesChart        = "oci://ghcr.io/intentd/charts/data-services"
	DataServicesChartVersion = "0.1.0"
	DataServicesChartRelease = "data-services"

	DataServicesChartDescription = "This chart provides the Custom Resources (CRs) for all data services. " +
		"It assumes the operators are already running. Install after the requested data service is ready."
)

// ReadyTimeout is how long an operator or an instance has to become ready:
// an operator pulls its image, an instance its own and sets up storage.
const ReadyTimeout = "10m"

// InstallOptions are where the data-services chart comes from.
type InstallOptions struct {
	// Chart is an oci:// reference or a local chart directory (for chart
	// work); DefaultChart when empty.
	Chart string
	// Version pins an oci:// chart; DefaultChartVersion with DefaultChart,
	// ignored for a local directory.
	Version string
	// Labels are stamped on the Secrets it writes and the namespaces it
	// creates.
	Labels map[string]string
}

// Install installs what the plan declares, in order: the operators the
// services need (one already running is used as it is, and left alone),
// the Secrets (credentials, then export and define), the data-services
// chart with the plan's values, then each instance's readiness. It returns
// what it did, in order, for the caller to undo in reverse, including what
// it did before an error.
func (p *Plan) Install(ctx context.Context, cs kubernetes.Interface, o InstallOptions) (Undos, error) {
	if p == nil {
		return nil, nil
	}
	var done Undos
	for _, op := range p.Operators {
		u, err := installOperator(ctx, cs, op)
		if err != nil {
			return done, fmt.Errorf("operator %s: %w", op.Name, err)
		}
		done = append(done, u...)
	}

	var secrets Undos
	n := len(p.Credentials) + len(p.Outputs)
	err := step(fmt.Sprintf("Writing %d Secret(s)...", n), fmt.Sprintf("%d Secret(s) written", n), func() error {
		var err error
		secrets, err = p.WriteSecrets(ctx, cs, o.Labels)
		return err
	})
	done = append(done, secrets...)
	if err != nil {
		return done, err
	}

	release, err := p.chartRelease(o)
	if err != nil {
		return done, err
	}
	err = step(fmt.Sprintf("Installing data-services (%s)...", chartLabel(release)), "data-services installed", func() error {
		return cluster.HelmInstall(ctx, release)
	})
	os.Remove(release.ValueFiles[0])
	if err != nil {
		return done, err
	}
	uninstall := release
	uninstall.ValueFiles = nil // removed above; an uninstall reads none
	done = append(done, Undo{Label: "release data-services", Release: &uninstall})

	for _, w := range p.Ready {
		what := fmt.Sprintf("%s %s/%s", w.Kind, w.Namespace, w.Name)
		until := w.Condition
		if w.JSONPath != "" {
			until = w.JSONPath
		}
		if err := step(fmt.Sprintf("Waiting for %s (%s)...", what, until), what+" ready", func() error {
			return cluster.WaitForResource(ctx, cluster.Wait{
				Kind: w.Kind, Name: w.Name, Namespace: w.Namespace, Ready: true, Condition: w.Condition, JSONPath: w.JSONPath, Timeout: ReadyTimeout,
			})
		}); err != nil {
			return done, err
		}
	}
	return done, nil
}

// chartRelease is the data-services release, its values written to a file.
func (p *Plan) chartRelease(o InstallOptions) (cluster.HelmRelease, error) {
	chart, version := o.Chart, o.Version
	if chart == "" {
		chart, version = DataServicesChart, DataServicesChartVersion
	}
	rel := cluster.HelmRelease{Chart: chart, Version: version, Release: DataServicesChartRelease, Namespace: p.Namespace(), CreateNamespace: true}
	if rel.IsLocalChart() {
		rel.Version = ""
	}
	values, err := yaml.Marshal(p.Values)
	if err != nil {
		return rel, err
	}
	f, err := os.CreateTemp("", "jig-data-services-*.yaml")
	if err != nil {
		return rel, err
	}
	defer f.Close()
	if _, err := f.Write(values); err != nil {
		return rel, err
	}
	rel.ValueFiles = []string{f.Name()}
	return rel, nil
}

// Namespace is where the instances live: the first of the plan's
// namespaces an instance waits in, else the default.
func (p *Plan) Namespace() string {
	for _, w := range p.Ready {
		return w.Namespace
	}
	return DefaultNamespace
}

// installOperator installs op unless it is already running, then waits for
// its Deployments; what it installed is undone with the run.
func installOperator(ctx context.Context, cs kubernetes.Interface, op operator.Operator) (Undos, error) {
	present, err := operatorPresent(ctx, cs, op)
	if err != nil {
		return nil, err
	}
	if present {
		fmt.Printf("  %s %s already running, used as it is\n", term.SuccessMark(), op.Name)
		return nil, nil
	}
	// Its namespace, when jig makes it (a chart's --create-namespace), goes
	// with it: first in the list, so the reverse teardown uninstalls the
	// operator, then deletes the namespace.
	var done Undos
	if op.Namespace != "" {
		_, err := cs.CoreV1().Namespaces().Get(ctx, op.Namespace, metav1.GetOptions{})
		switch {
		case apierrors.IsNotFound(err):
			done = append(done, Undo{Label: "namespace " + op.Namespace, Object: &Object{Kind: "Namespace", Name: op.Namespace}})
		case err != nil:
			return nil, fmt.Errorf("namespace %s: %w", op.Namespace, err)
		}
	}
	err = step(fmt.Sprintf("Installing %s...", op.Name), op.Name+" installed and ready", func() error {
		u, err := applyOperator(ctx, op)
		done = append(done, u...)
		return err
	})
	return done, err
}

// applyOperator installs op's chart or manifest, then waits for its
// Deployments.
func applyOperator(ctx context.Context, op operator.Operator) (Undos, error) {
	var done Undos
	switch {
	case op.Chart != nil:
		rel := *op.Chart
		if err := cluster.HelmInstall(ctx, rel); err != nil {
			return nil, err
		}
		done = append(done, Undo{Label: "operator " + op.Name, Release: &rel})
	case op.Manifest != "":
		if out, err := kubectl(ctx, "apply", "--server-side", "-f", op.Manifest); err != nil {
			return nil, fmt.Errorf("%w\n%s", err, out)
		}
		done = append(done, Undo{Label: "operator " + op.Name, Manifest: op.Manifest})
	}
	for _, d := range op.Deployments {
		if err := cluster.WaitForResource(ctx, cluster.Wait{Kind: "Deployment", Name: d, Namespace: op.Namespace, Ready: true, Timeout: ReadyTimeout}); err != nil {
			return done, err
		}
	}
	return done, nil
}

// operatorPresent reports whether op runs in the cluster already: its
// controller Deployment, in any namespace (a platform may run it elsewhere,
// and a second one beside it would fight it). Its CRD alone is not enough:
// helm uninstall leaves the CRDs, with no controller behind them.
func operatorPresent(ctx context.Context, cs kubernetes.Interface, op operator.Operator) (bool, error) {
	if op.CRD != "" {
		out, err := kubectl(ctx, "get", "crd", op.CRD, "--ignore-not-found", "-o", "name")
		if err != nil {
			return false, fmt.Errorf("looking for CRD %s: %w", op.CRD, err)
		}
		if strings.TrimSpace(out) == "" {
			return false, nil
		}
		if len(op.Deployments) == 0 {
			return true, nil
		}
	}
	if len(op.Deployments) == 0 {
		return false, nil
	}
	deps, err := cs.AppsV1().Deployments(metav1.NamespaceAll).List(ctx, metav1.ListOptions{FieldSelector: "metadata.name=" + op.Deployments[0]})
	if err != nil {
		return false, fmt.Errorf("looking for %s: %w", op.Deployments[0], err)
	}
	return len(deps.Items) > 0, nil
}

// kubectl runs kubectl with args, returning its combined output.
func kubectl(ctx context.Context, args ...string) (string, error) {
	r, err := command.Run(ctx, command.Args("kubectl", args...))
	if err == nil {
		err = r.Err()
	}
	return r.Output, err
}

// step runs fn under a spinner showing msg, then marks it: ok on success,
// msg failed otherwise.
func step(msg, ok string, fn func() error) error {
	sp := term.StartSpinner(msg)
	if err := fn(); err != nil {
		sp.FailureWithUpdate(strings.TrimSuffix(msg, "...") + " failed")
		return err
	}
	sp.SuccessWithUpdate(ok)
	return nil
}

// chartLabel names the chart a release installs, short: its version when it
// is pulled, "local chart" for a directory (its path is the user's, and
// long).
func chartLabel(r cluster.HelmRelease) string {
	if r.IsLocalChart() {
		return "local chart"
	}
	if r.Version != "" {
		return r.Version
	}
	return r.Chart
}
