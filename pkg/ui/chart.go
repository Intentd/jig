package ui

import (
	"time"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
)

// The chart, and what it runs as.
const (
	ChartRepo    = "https://kubernetes-sigs.github.io/headlamp/"
	Chart        = "headlamp"
	ChartVersion = "0.46.0"
	Release      = "headlamp"
	Account      = "headlamp"
	// Service and ServicePort are what the chart serves the UI on.
	Service     = "headlamp"
	ServicePort = 80
	// LocalPort is where it is forwarded, or the next free port.
	LocalPort = 8080
	// TokenTTL is how long a token lasts.
	TokenTTL = time.Hour
	// Namespace is where the UI runs.
	Namespace = spec.UINamespace

	// The RBAC jig makes for it: view (a binding to Kubernetes' role, the
	// whole cluster or per namespace), exec (a role, bound per namespace),
	// and lister (listing namespaces, for a scoped UI).
	viewName   = "headlamp-view"
	execName   = "headlamp-exec"
	listerName = "headlamp-namespaces"
)

// Values are the chart's values: its ServiceAccount, and none of the
// chart's own cluster-wide role (jig binds what it may do).
func Values() map[string]any {
	return map[string]any{
		"serviceAccount":     map[string]any{"create": true, "name": Account},
		"clusterRoleBinding": map[string]any{"create": false},
	}
}

// HelmRelease is the chart as a run installs it.
func HelmRelease() cluster.HelmRelease {
	return cluster.HelmRelease{
		Repo: ChartRepo, Chart: Chart, Release: Release, Namespace: Namespace, Version: ChartVersion,
		CreateNamespace: true,
		Values: map[string]any{
			"serviceAccount.create":     true,
			"serviceAccount.name":       Account,
			"clusterRoleBinding.create": false,
		},
	}
}
