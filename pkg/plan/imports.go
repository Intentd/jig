package plan

import (
	"fmt"

	"github.com/intentd/jig/pkg/spec"
)

// importPlans are the declaration's imports, each placed as a run places
// it: a fresh one on its own cluster, one with a context there, the others
// sharing a cluster: this jig's when it only imports, else <cluster>-imports.
func importPlans(d *declaration, cluster string) ([]importPlan, error) {
	shared := cluster + "-imports"
	if d.IsAggregator() {
		shared = cluster
	}
	var out []importPlan
	for _, imp := range d.Imports {
		decl, err := imp.Read(d.Dir)
		if err != nil {
			return out, fmt.Errorf("reading import %q: %w", imp.Path, err)
		}
		p := importPlan{
			Path: imp.Path, Name: decl.Name, Wait: imp.Wait,
			Steps: resolveSteps(decl), Checks: resolveChecks(decl),
		}
		switch {
		case imp.FreshCluster:
			p.Runs, p.Cluster = "fresh", decl.ClusterName(spec.BinaryName)
		case imp.Context != "":
			p.Runs, p.Context = "context", imp.Context
		default:
			p.Runs, p.Cluster = "shared", shared
		}
		out = append(out, p)
	}
	return out, nil
}
