package plan

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/gitsource"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/resolver/env"
)

// buildPlan resolves the information needed to describe a declaration's plan.
//
// A non-nil error means the plan could not be constructed. Warnings are
// non-fatal and are returned in Result.
func buildPlan(d *declaration) (Result, error) {
	if d == nil || d.Empty() {
		return Result{}, errDeclarationEmpty
	}

	result := Result{
		Name:        d.Name,
		Description: strings.TrimSpace(d.Description),
		Summary: summary{
			Steps:      len(d.Steps),
			Checks:     len(d.Checks),
			Imports:    len(d.Imports),
			Aggregator: d.IsAggregator(),
		},
	}

	mode := d.Mode()
	result.Mode = mode.String()
	if mode == modeCluster {
		result.Cluster = d.ClusterName(spec.BinaryName)
	}

	setup := &setupPlan{
		Apply: applyPlans(d.Apply),
		Helm:  helmPlans(d.Helm),
		Wait:  waitPlans(d.Wait),
	}

	secretNames, err := dataSecretNames(d.Data)
	if err != nil {
		return Result{}, fmt.Errorf("plan: %w", err)
	}

	setup.Services = buildServicePlans(d.Name, d.Dir, d.Services, secretNames)

	setup.Data, err = buildDataPlan(d.Data)
	if err != nil {
		return Result{}, err
	}
	setup.UI = buildUIPlan(d.UI)
	for name, v := range d.Volumes {
		if setup.Volumes == nil {
			setup.Volumes = map[string]namedVolumePlan{}
		}
		setup.Volumes[name] = namedVolumePlan{Size: or(v.Size, cluster.DefaultVolumeSize), StorageClass: v.StorageClass}
	}
	for _, svc := range d.Services {
		if svc.Deploy == nil {
			continue
		}
		for _, n := range d.ServiceNetworks(svc) {
			if setup.Networks == nil {
				setup.Networks = map[string][]string{}
			}
			setup.Networks[n] = append(setup.Networks[n], svc.Name)
		}
	}

	result.Setup = setup
	result.Steps = resolveSteps(d)
	result.Checks = resolveChecks(d)

	imports, err := importPlans(d, d.ClusterName(spec.BinaryName))
	if err != nil {
		return result, err
	}
	result.Imports = imports
	if d.IsAggregator() {
		result.Summary.Steps, result.Summary.Checks = 0, 0
	}
	for _, imp := range imports {
		result.Summary.Steps += len(imp.Steps)
		result.Summary.Checks += len(imp.Checks)
	}

	for _, guard := range d.Guards {
		result.Guards = append(result.Guards, guard.Name)
	}

	result.Warnings = append(result.Warnings, planSetupWarnings(d)...)

	return result, nil
}

func buildServicePlans(testName, dir string, services cluster.Services, secretNames map[string]bool) []servicePlan {
	var result []servicePlan

	for _, svc := range services.ResolveDefaultNames(testName) {
		plan := servicePlan{
			Name:  svc.Name,
			Image: svc.Image,
			// An image it doesn't build is pulled when missing, as Compose
			// pulls it (on kind; another cluster pulls it itself).
			Operations: []string{"pull", "load"},
		}

		if svc.Build != nil {
			plan.Build = &serviceBuildPlan{
				Context:    relTo(dir, svc.Build.Context),
				Dockerfile: relTo(dir, svc.Build.DockerfilePath()),
			}
			plan.Operations = []string{"build", "load"}
		}

		if svc.Deploy != nil {
			plan.Operations = append(plan.Operations, "deploy")
		}

		if row := svc.Row; row != nil {
			plan.Row = &serviceRowPlan{
				Entry: row.Entry,
				Index: row.Index,
				Name:  svc.Name,
				Base:  row.Base,
			}
		}

		if git := svc.Git; git != nil {
			at := "the working tree"

			switch {
			case git.Ref != "":
				at = "ref " + git.Ref
			case git.Branch != "":
				at = "branch " + git.Branch
			case gitsource.IsRemote(git.URL):
				at = "the default branch"
			}

			gitPlan := &serviceGitPlan{
				URL: git.URL,
				At:  at,
			}

			if gitsource.IsRemote(git.URL) {
				gitPlan.Pull = or(git.Pull, cluster.PullAlways)
			}

			plan.Git = gitPlan
		}

		if deploy := svc.Deploy; deploy != nil {
			namespace := or(deploy.Namespace, "default")

			deployPlan := &serviceDeployPlan{
				Name:      deploy.Name,
				Namespace: namespace,
			}
			for _, v := range deploy.Volumes {
				kind := string(v.Type)
				switch {
				case v.Named():
					kind = "named"
				case v.Type == cluster.VolumeTypeVolume:
					kind = "anonymous"
				}
				deployPlan.Volumes = append(deployPlan.Volumes, volumePlan{Type: kind, Source: v.Source, Target: v.Target, ReadOnly: v.ReadOnly})
			}
			for name, c := range svc.DependsOn {
				if deployPlan.DependsOn == nil {
					deployPlan.DependsOn = map[string]string{}
				}
				deployPlan.DependsOn[name] = string(c.Condition)
			}

			for _, port := range deploy.Ports {
				deployPlan.Ports = append(deployPlan.Ports, imagePortPlan{
					Port:      port.Port,
					Exposed:   port.Exposed(),
					Forwarded: port.Forwarded(),
					Host:      port.Host,
				})
			}

			for i, init := range deploy.Init {
				deployPlan.Init = append(deployPlan.Init, imageInitPlan{
					Name:    or(init.Name, fmt.Sprintf("init-%d", i)),
					Command: init.Command,
					Image:   or(init.Image, "the app's image"),
				})
			}

			for name := range deploy.Env {
				deployPlan.Env = append(deployPlan.Env, name)
			}
			sort.Strings(deployPlan.Env)

			for _, name := range deploy.EnvFrom {
				deployPlan.EnvFrom = append(deployPlan.EnvFrom, imageEnvFromPlan{
					Name:          name,
					Namespace:     namespace,
					WrittenByData: secretNames[namespace+"/"+name],
				})
			}

			plan.Deploy = deployPlan
		}

		result = append(result, plan)
	}

	return result
}

func buildDataPlan(e *data.Spec) (*dataPlan, error) {
	if e == nil {
		return nil, nil
	}

	p, err := data.New(e, data.Placeholder)
	if err != nil {
		return nil, fmt.Errorf("build data services plan: %w", err)
	}
	if p == nil {
		return nil, nil
	}

	namespace := e.Namespace
	if namespace == "" {
		namespace = data.DefaultNamespace
	}

	result := &dataPlan{
		Namespace: namespace,
	}

	for _, service := range data.Services {
		connection, ok := p.Conns[service]
		if !ok {
			continue
		}

		address := connection["bootstrap"]
		if address == "" {
			address = connection["host"] + ":" + connection["port"]
		}

		result.Services = append(result.Services, dataServicePlan{
			Name:    service,
			Address: address,
		})
	}

	for _, operator := range p.Operators {
		name := operator.Name
		if operator.Chart != nil && operator.Chart.Version != "" {
			name += " " + operator.Chart.Version
		}
		result.Operators = append(result.Operators, name)
	}

	for _, secret := range p.Outputs {
		keys := make([]string, 0, len(secret.Data))
		for key := range secret.Data {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		result.Secrets = append(result.Secrets, dataSecretPlan{
			Name:      secret.Name,
			Namespace: secret.Namespace,
			Keys:      keys,
		})
	}

	return result, nil
}

func planSetupWarnings(d *declaration) warnings {
	var warnings warnings

	declared := make(map[string]string)
	for key, value := range d.Env {
		declared[key] = value
	}

	for name := range d.Captures() {
		declared[name] = "(captured)"
	}

	services, _ := d.SelectedServices(d.Name, nil)
	for _, svc := range services {
		unknown := spec.UnknownServiceEnv(spec.Check{}.ResolveEnv(declared), svc)
		if len(unknown) == 0 {
			continue
		}
		warnings = append(warnings, warning{
			Code: "undeclared-environment-variable",
			Message: fmt.Sprintf(
				"service %q uses %s: not declared in env and not set here; jig up and jig run stop on it",
				svc.Name,
				strings.Join(unknown, ", "),
			),
		})
	}

	for _, c := range d.Checks {
		unknown := env.Unknown(c.ResolveEnv(declared), c)
		if len(unknown) == 0 {
			continue
		}

		warnings = append(warnings, warning{
			Code: "undeclared-environment-variable",
			Message: fmt.Sprintf(
				"%q uses %s: not declared in env and not set here",
				c.Name,
				strings.Join(unknown, ", "),
			),
		})
	}

	for _, c := range d.Checks {
		if c.Kubectl == nil {
			continue
		}

		for _, get := range c.Kubectl.Get {
			if get.Snapshot == nil || !get.Snapshot.Update {
				continue
			}

			warnings = append(warnings, warning{
				Code: "snapshot-update-enabled",
				Message: fmt.Sprintf(
					"%q: snapshot %s has update: true, so it rewrites itself instead of failing",
					c.Name,
					get.Snapshot.File,
				),
			})
		}
	}

	return warnings
}

// buildUIPlan is what the UI may do, when it is enabled.
func buildUIPlan(u *spec.UI) *uiPlan {
	if u == nil || !u.Enabled {
		return nil
	}
	n := u.Namespaces
	p := &uiPlan{Scope: "cluster", Exec: u.ExecEnabled()}
	switch {
	case len(n.Allowed) > 0:
		p.Scope, p.Views = "allowed", n.Visible()
		if p.Exec {
			p.Shell = p.Views
		}
	case len(n.Restricted) > 0:
		p.Scope, p.Restricted = "restricted", n.Restricted
	}
	if p.Exec && p.Shell == nil {
		p.ShellExcept = n.Hidden()
	}
	return p
}

// relTo is path as the plan shows it: relative to dir, the jig's folder,
// when it is under it, so a plan reads the same on every machine (an
// include file's paths come resolved, absolute). Others stay as written.
func relTo(dir, path string) string {
	if !filepath.IsAbs(path) || dir == "" {
		return path
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(abs, path)
	switch {
	case err != nil || strings.HasPrefix(rel, ".."):
		return path
	case rel == ".":
		return "."
	}
	return "./" + filepath.ToSlash(rel)
}
