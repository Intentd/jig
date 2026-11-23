package runner

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/intentd/jig/pkg/gitsource"
	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/post"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/resolver/env"
	"github.com/intentd/tools/structured"
	"github.com/intentd/tools/term"
)

// deployReadyTimeout is how long a wave's Deployments have to become ready
// before the images that need them are deployed.
const deployReadyTimeout = "180s"

// loadImages builds the selected images and loads them into the kind
// cluster. Deploying them is a later phase, after the Secrets they read.
func (r *runner) loadImages(ctx context.Context) error {
	load, err := r.spec.EffectiveLoadImages(r.spec.Name, r.o.Services)
	if err != nil {
		return err
	}
	pull, err := r.spec.EffectivePullImages(r.spec.Name, r.o.Services)
	if err != nil || len(load)+len(pull) == 0 {
		return err
	}
	name, kind := r.kindClusterName(ctx)
	if !kind {
		if len(load) > 0 {
			return fmt.Errorf("loading images needs a kind cluster; context %q is not kind", r.effectiveContext(ctx))
		}
		// The cluster pulls them: a word now when one can't be found from
		// here, which it may not find either.
		warnUnreachable(ctx, pull)
		return nil
	}
	// A declared entry brings its build; an image only --services names is
	// loaded as it is. Build paths resolve like Compose: context against
	// the jig's directory, dockerfile against the context; an image from
	// git builds inside its checkout, and the checkouts made for this run
	// go once the images are loaded.
	declared := map[string]cluster.Service{}
	vars := r.vars()
	var services cluster.Services
	for _, svc := range r.spec.Services.ResolveDefaultNames(r.spec.Name) {
		if slices.Contains(load, svc.Image) {
			services = append(services, svc)
		}
	}
	dirs, cleanup, err := r.checkouts(ctx, vars, services)
	defer cleanup()
	if err != nil {
		return err
	}
	for i, svc := range services {
		if svc.Build != nil {
			b, err := expandBuild(vars, svc)
			if err != nil {
				return err
			}
			b = b.ResolvePaths(or(dirs[i], r.spec.Dir))
			svc.Build = &b
		}
		// The entry that builds a reference is the one that counts; one
		// that only uses it doesn't replace it.
		if prev, ok := declared[svc.Image]; ok && prev.Build != nil {
			continue
		}
		declared[svc.Image] = svc
	}
	var selected cluster.Services
	for _, ref := range load {
		svc, ok := declared[ref]
		if !ok {
			svc = cluster.Service{Image: ref}
		}
		selected = append(selected, svc)
	}
	// Registry images, each once: pulled when missing, as Compose pulls them.
	for _, svc := range pull {
		if !slices.ContainsFunc(selected, func(s cluster.Service) bool { return s.Image == svc.Image }) {
			selected = append(selected, cluster.Service{Name: svc.Name, Image: svc.Image})
		}
	}
	return cluster.LoadImages(ctx, name, selected, cluster.WithBuildWorkers(r.o.Parallel))
}

// warnUnreachable warns for each service whose image its registry doesn't
// show from here. A warning, not an error: the cluster's registry access may
// not be this machine's.
func warnUnreachable(ctx context.Context, services cluster.Services) {
	for _, svc := range services {
		if err := cluster.RemoteImageExists(ctx, svc.Image); err != nil {
			fmt.Printf("  %s service %s: image %s was not found from here (%v); the cluster may not find it either\n",
				term.WarningMark(), svc.Name, svc.Image, firstLine(err.Error()))
		}
	}
}

// firstLine is s up to its first newline.
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// deployServices applies the Deployments and Services declared for the
// selected images, after the Secrets they read, in dependsOn order: a wave
// of services whose dependencies are all deployed is applied, and those a
// service depends on healthy are waited on until ready, before the next
// (started needs no wait: the Deployment is there once applied). A
// dependency outside the services --services selects is taken as met. env is expanded through the run's env and contexts,
// so ${{ data.postgres.url }} is the plan's value.
func (r *runner) deployServices(ctx context.Context) error {
	deploy, err := r.spec.EffectiveDeployServices(r.spec.Name, r.o.Services)
	if err != nil || len(deploy) == 0 {
		return err
	}
	byName := map[string]cluster.Service{}
	names := make([]string, 0, len(deploy))
	for _, svc := range deploy {
		byName[svc.Name] = svc
		names = append(names, svc.Name)
	}
	// healthy are the images something depends on healthy: waited on.
	healthy := map[string]bool{}
	deps := func(name string) []string {
		var in []string
		on := deploy.DependsOn(byName[name])
		for _, n := range on.Names() {
			if _, ok := byName[n]; ok {
				in = append(in, n)
				if on.ConditionHealthy(n) {
					healthy[n] = true
				}
			}
		}
		return in
	}
	waves, err := structured.WavesByNeeds(names, deps)
	if err != nil {
		return fmt.Errorf("services: %w", err)
	}

	vars := r.vars()
	for i, wave := range waves {
		var services cluster.Services
		for _, name := range wave {
			svc, err := spec.ExpandDeploy(vars, byName[name], r.spec.Dir)
			if err != nil {
				return err
			}
			svc.Deploy.Labels = spec.DeployLabels(r.spec.Name, r.spec, svc)
			svc.Deploy.Annotations = svc.Annotations
			services = append(services, svc)
		}
		if err := r.claimVolumes(ctx, services); err != nil {
			return err
		}
		err := cluster.DeployServices(ctx, r.cs, services, cluster.WithFieldManager(r.o.FieldManager), cluster.WithForceOwnership())
		r.undoDeployed(services)
		if err != nil {
			return err
		}
		// The last wave is waited on by whatever needs it: wait,
		// a step, a check.
		if i == len(waves)-1 {
			continue
		}
		for _, svc := range services {
			if !healthy[svc.Name] {
				continue
			}
			w := spec.Wait{Kind: "Deployment", Name: svc.Deploy.Name, Namespace: svc.Deploy.Namespace, Ready: true, Timeout: deployReadyTimeout}
			if w.Namespace == "" {
				w.Namespace = "default"
			}
			if err := runWait(ctx, w); err != nil {
				return fmt.Errorf("service %s, which the next services depend on healthy: %w", svc.Name, err)
			}
		}
	}
	if err := r.applyNetworks(ctx, deploy); err != nil {
		return err
	}
	// Up again: the images were rebuilt under the same tags, so restarting
	// is what runs them.
	if r.o.again != nil {
		for _, svc := range deploy {
			ns := svc.Deploy.Namespace
			if ns == "" {
				ns = "default"
			}
			target := "deployment/" + svc.Deploy.Name
			if out, err := kubectl.Restart(ctx, kubectl.RestartOptions{Target: target, Namespace: ns}); err != nil {
				return fmt.Errorf("service %s: restarting: %w\n%s", svc.Name, err, out)
			}
			if err := runWait(ctx, spec.Wait{Kind: "Deployment", Name: svc.Deploy.Name, Namespace: ns, Ready: true, Timeout: deployReadyTimeout}); err != nil {
				return fmt.Errorf("service %s: %w", svc.Name, err)
			}
		}
	}
	return nil
}

// checkoutWorkers bounds how many repositories are checked out at once.
const checkoutWorkers = 4

// checkouts checks out the repository of each image built from git, its
// git values expanded through vars first, and returns the directory of
// each (by index; "" for an image not from git) with what removes them.
// Different repositories are checked out together; the images of one
// repository one after another, since they share its clone and its
// worktree list.
func (r *runner) checkouts(ctx context.Context, vars env.Resolver, services cluster.Services) ([]string, func(), error) {
	dirs := make([]string, len(services))
	groups := map[string][]int{}
	var keys []string
	for i, svc := range services {
		if svc.Git == nil || svc.Build == nil {
			continue
		}
		if err := spec.Unresolved(vars, *svc.Git); err != nil {
			return dirs, func() {}, fmt.Errorf("service %s: git: %w", svc.Name, err)
		}
		g := env.ExpandAll(vars, *svc.Git)
		services[i].Git = &g
		key := gitsource.LocalPath(r.spec.Dir, g.URL)
		if gitsource.IsRemote(g.URL) {
			key = g.URL
		}
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], i)
	}

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		cleanups []func()
		firstErr error
	)
	sem := make(chan struct{}, checkoutWorkers)
	for _, key := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			for _, i := range groups[key] {
				dir, cleanup, err := gitsource.Checkout(ctx, *services[i].Git, r.spec.Dir)
				mu.Lock()
				if err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("service %s: %w", services[i].Name, err)
					}
					mu.Unlock()
					return
				}
				dirs[i] = dir
				cleanups = append(cleanups, cleanup)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return dirs, func() {
		for _, c := range cleanups {
			c()
		}
	}, firstErr
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// expandBuild returns svc's build with its values (args, context,
// dockerfile, target) expanded through vars: ${{ env.VERSION }} as a build
// arg. An unknown reference is an error naming the image.
func expandBuild(vars env.Resolver, svc cluster.Service) (cluster.Build, error) {
	if err := spec.Unresolved(vars, *svc.Build); err != nil {
		return cluster.Build{}, fmt.Errorf("service %s: build: %w", svc.Name, err)
	}
	return env.ExpandAll(vars, *svc.Build), nil
}

// undoDeployed records what deploying services made, to undo at teardown and
// jig down: each Secret from an env file, the Deployment, the Service. A
// namespace that was there before keeps nothing of them.
func (r *runner) undoDeployed(services cluster.Services) {
	for _, svc := range services {
		m, err := svc.Deploy.Manifests(svc.Image)
		if err != nil || m == nil {
			continue
		}
		add := func(kind, name, ns string) {
			r.undos = append(r.undos, post.Undo{Label: "service " + svc.Name + " " + kind, Object: &post.Object{Kind: kind, Name: name, Namespace: ns}})
		}
		for _, s := range m.Secrets {
			add("Secret", s.Name, s.Namespace)
		}
		if d := m.Deployment; d != nil {
			add("Deployment", d.Name, d.Namespace)
		}
		if svc := m.Service; svc != nil {
			add("Service", svc.Name, svc.Namespace)
		}
	}
}
