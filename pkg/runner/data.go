package runner

import (
	"context"
	"fmt"

	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/post"
	"github.com/intentd/jig/pkg/spec"
)

// planData works out the data services' plan, first: its connection
// details are known before anything is installed, so every resolver reads
// them (${{ data.postgres.url }}, {{ .data.postgres.url }}), and
// the Secrets and the chart's values come from the same plan, with the same
// passwords. The context is there even with no data services declared, so a
// reference into it fails as unknown instead of staying as written.
func (r *runner) planData() error {
	var declared *data.Spec
	if r.spec != nil {
		declared = r.spec.Data
	}

	var p *data.Plan
	var err error

	switch {
	case r.o.suiteData != nil:
		p, err = r.o.suiteData.planner.Plan(declared, r.o.shared)
	case r.dataStanding():
		// Up again: the passwords are the installed ones, read back once
		// there is a client (restorePasswords).
		r.marks = &data.Marks{}
		p, err = data.New(declared, r.marks.Password)
	default:
		p, err = data.New(declared, data.Password)
	}
	if err != nil {
		return err
	}
	r.dataPlan = p
	r.contexts = spec.Contexts{spec.DataContext: p.Context()}
	r.templateData = map[string]any{spec.DataContext: p.Data()}
	return nil
}

// installData installs the plan, after the images load and before
// anything is deployed: the operators, the Secrets, the data-services
// chart, then each instance's readiness, so a Deployment comes after the
// Secrets it reads and finds its services there. Each step is undone at
// teardown, in reverse; a namespace or an operator only when jig made it.
// Under --dry-run=server nothing is installed: helm and the client would
// write for real.
func (r *runner) installData(ctx context.Context) error {
	if r.dataPlan == nil {
		return nil
	}
	if kubectl.DryRun() {
		fmt.Println("→ Data services: skipped under --dry-run=server")
		return nil
	}
	if r.marks != nil {
		fmt.Println("→ Data services: kept as it is (up again)")
		return nil
	}
	// On a shared cluster the suite's data services are installed once, and
	// lasts until the parent's last import.
	undos := &r.undos
	if eco := r.o.suiteData; eco != nil && r.o.shared {
		where := r.effectiveContext(ctx)
		if eco.installedOn[where] {
			fmt.Println("→ Data services: installed for the suite already")
			return nil
		}
		eco.installedOn[where] = true
		if r.o.parentUndos != nil {
			undos = r.o.parentUndos
		}
	}
	fmt.Println("→ Installing the data services...")
	done, err := r.dataPlan.Install(ctx, r.cs, data.InstallOptions{
		Chart:  r.o.DataChart,
		Labels: spec.Labels(r.spec.Name, spec.PartData),
	})
	for _, u := range done {
		pu := post.Undo{Label: u.Label, Release: u.Release, Manifest: u.Manifest, Data: true}
		if o := u.Object; o != nil {
			pu.Object = &post.Object{Kind: o.Kind, Name: o.Name, Namespace: o.Namespace}
		}
		*undos = append(*undos, pu)
	}
	if err != nil {
		return fmt.Errorf("data services: %w", err)
	}
	return nil
}

// dataStanding reports whether jig up runs again on a jig
// whose data services it installed: that one is kept as it is.
func (r *runner) dataStanding() bool {
	for _, rec := range []*Record{r.o.again, r.o.kept} {
		if rec == nil {
			continue
		}
		for _, u := range rec.Undos {
			if u.Release != nil && u.Release.Release == data.DataServicesChartRelease {
				return true
			}
		}
	}
	return false
}

// restorePasswords puts the installed data services' passwords in the plan, up
// again, and the contexts and template data read from it with them.
func (r *runner) restorePasswords(ctx context.Context) error {
	if r.marks == nil {
		return nil
	}
	if err := r.dataPlan.Restore(ctx, r.cs, r.marks); err != nil {
		return fmt.Errorf("%w; jig up --replace stands it up anew", err)
	}
	r.contexts = spec.Contexts{spec.DataContext: r.dataPlan.Context()}
	r.templateData = map[string]any{spec.DataContext: r.dataPlan.Data()}
	return nil
}
