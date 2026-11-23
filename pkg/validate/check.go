// Package check is the whole check of a jig, offline: its shape (spec),
// what a test without a cluster can't do, the files it names, its kubectl
// blocks and external calls, its side effects, and its images. jig.Validate,
// jig.FromFile and the runner's import loader use it.
package validate

import (
	"errors"
	"fmt"
	"k8s.io/apimachinery/pkg/types"
	"path/filepath"
	"strings"
	"text/template"

	apivalidation "k8s.io/apimachinery/pkg/api/validation"
	metav1validation "k8s.io/apimachinery/pkg/apis/meta/v1/validation"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/intentd/jig/pkg/check"
	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/gitsource"
	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/spec"
	kelecosystem "github.com/intentd/kel/ecosystem"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/fileio"
	"github.com/intentd/tools/resolver/env"
	"github.com/intentd/tools/structured"
	"k8s.io/apimachinery/pkg/api/resource"
)

// FromFile reads the jig at path and checks it. An error lists every
// problem.
func FromFile(path string) (*spec.Declaration, error) {
	d, err := spec.Read(path)
	if err != nil {
		return nil, err
	}
	if problems := Jig(d); len(problems) > 0 {
		return nil, spec.Problems(path, problems)
	}
	return d, nil
}

// ServicesEnv reports the ${NAME}s the services a run takes (only, as
// --services; every one when empty) read in their deploy, build and git
// that vars cannot resolve: one error per service. Not part of Validate:
// the values come from the environment a command runs in, so jig up and
// jig run check it before anything is created, and jig validate warns.
func ServicesEnv(vars env.Resolver, d *spec.Declaration, only []string) error {
	services, err := d.SelectedServices(d.Name, only)
	if err != nil {
		return err
	}
	var errs []error
	for _, svc := range services {
		if names := spec.UnknownServiceEnv(vars, svc); len(names) > 0 {
			errs = append(errs, fmt.Errorf("services.%s: unknown env %s: declare it in env: or set it in the environment",
				svc.Name, "${"+strings.Join(names, "}, ${")+"}"))
		}
	}
	return errors.Join(errs...)
}

// Jig returns every problem with the jig t declares. Relative paths
// resolve against t.Dir. Templates are checked against KEL's functions and
// the jig's own.
func Jig(d *spec.Declaration) []error { return JigWith(d, nil) }

// JigWith is Jig for a caller that runs with its own template
// functions (Options.Functions): templates are checked against funcs (KEL's
// when nil) and the jig's own.
func JigWith(d *spec.Declaration, funcs template.FuncMap) []error {
	if d.Empty() {
		return spec.ErrsDeclarationEmpty
	}
	errs := spec.Validate(d)
	errs = append(errs, noCluster(d)...)
	errs = append(errs, paths(d)...)
	errs = append(errs, kubectl.Validate(d.Checks, d.Dir)...)
	errs = append(errs, check.ValidateExternal(d.Checks)...)
	if f := d.OnFailure; f != nil {
		errs = append(errs, block("onFailure", &f.SideEffects, f.Empty(), d.Dir)...)
	}
	if f := d.Finally; f != nil {
		errs = append(errs, block("finally", &f.SideEffects, f.Empty(), d.Dir)...)
	}
	errs = append(errs, images(d)...)
	errs = append(errs, dataServices(d)...)
	errs = append(errs, contextRefs(d)...)
	errs = append(errs, expressions(d, funcs)...)
	errs = append(errs, extras(d)...)
	errs = append(errs, extractors(d)...)
	return errs
}

// block checks the jig's onFailure or finally.
func block(name string, f *spec.SideEffects, empty bool, dir string) []error {
	var errs []error
	if empty {
		errs = append(errs, fmt.Errorf("%s: block is empty", name))
	}
	errs = append(errs, kubectl.ValidateBlock(name, f.Kubectl, dir, true)...)
	return append(errs, check.ValidateExternalCalls(name, f.External)...)
}

// noCluster reports what a test without a cluster declares but can't do.
func noCluster(d *spec.Declaration) []error {
	if d.Empty() {
		return spec.ErrsDeclarationEmpty
	}

	if d.RequiresCluster() {
		return nil
	}
	var errs []error
	if len(d.Apply) > 0 || len(d.Helm) > 0 || len(d.Wait) > 0 || len(d.Services) > 0 {
		errs = append(errs, fmt.Errorf("apply, helm, wait and services need a cluster; cluster.provider is none"))
	}
	for i, st := range d.Steps {
		if len(st.Apply) > 0 || st.Helm != nil || len(st.Delete) > 0 || len(st.Wait) > 0 || len(st.Restart) > 0 {
			errs = append(errs, fmt.Errorf("steps[%d] %q: only commands run without a cluster; cluster.provider is none", i, st.Name))
		}
	}
	for i, e := range d.Checks {
		switch {
		case e.Kubectl != nil:
			errs = append(errs, fmt.Errorf("checks[%d] %q: kubectl needs a cluster; cluster.provider is none", i, e.Name))
		case len(e.Resources) > 0:
			errs = append(errs, fmt.Errorf("checks[%d] %q: resources need a cluster; cluster.provider is none", i, e.Name))
		case len(e.External) > 0:
			errs = append(errs, fmt.Errorf("checks[%d] %q: external needs a cluster; cluster.provider is none", i, e.Name))
		}
	}
	return errs
}

// paths reports every local file the test names that is not there, resolved
// as the run resolves it. URLs, templated paths, repository charts and
// generated files are left to the run.
func paths(d *spec.Declaration) []error {
	var errs []error
	check := func(field, ref string) {
		path, ok := fileio.LocalRef(d.Dir, ref)
		if !ok {
			return
		}
		if err := fileio.CheckLocal(path); err != nil {
			errs = append(errs, fmt.Errorf("%s %q: %w", field, ref, err))
		}
	}
	applies := func(at string, entries spec.ApplyEntries) {
		for i, a := range entries {
			if !a.Generated {
				check(strings.TrimPrefix(fmt.Sprintf("%s.apply[%d]", at, i), "."), a.Path)
			}
		}
	}
	helm := func(at string, h spec.HelmInstall) {
		if h.IsLocalChart() {
			check(at+".chart", h.Chart)
		}
		for j, f := range h.ValueFiles {
			check(fmt.Sprintf("%s.valueFiles[%d]", at, j), f)
		}
	}

	// Resolved once, against the absolute directory: check resolves
	// relative paths against t.Dir again.
	absDir, err := filepath.Abs(d.Dir)
	if err != nil {
		absDir = d.Dir
	}
	for _, svc := range d.Services {
		if svc.Build == nil {
			continue
		}
		base := absDir
		if g := svc.Git; g != nil {
			// A remote checkout isn't there offline, nor is a local
			// one at another branch or ref: only the working tree as
			// it is can be looked at.
			if gitsource.IsRemote(g.URL) || g.Branch != "" || g.Ref != "" {
				continue
			}
			base = gitsource.LocalPath(absDir, g.URL)
		}
		// The dockerfile is relative to the context, as in Compose. The
		// context is shown as written, unless it is inside a repository.
		b := svc.Build.ResolvePaths(base)
		context := svc.Build.Context
		if svc.Git != nil {
			context = b.Context
		}
		check(serviceAt(svc)+".build.context", context)
		check(serviceAt(svc)+".build.dockerfile", b.Dockerfile)
	}
	applies("", d.Apply)
	for i, h := range d.Helm {
		helm(fmt.Sprintf("helm[%d]", i), h)
	}
	for i, st := range d.Steps {
		at := fmt.Sprintf("steps[%d]", i)
		applies(at, st.Apply)
		if st.Helm != nil {
			helm(at+".helm", *st.Helm)
		}
		for j, p := range st.Delete {
			check(fmt.Sprintf("%s.delete[%d]", at, j), p)
		}
	}
	return errs
}

// dataServices reports what the data services declares but can't provide: a
// service export or define names that isn't declared, a reference that isn't
// service.field or names a field the service doesn't have. The plan is worked
// out as a run would, with a placeholder for the passwords.
func dataServices(d *spec.Declaration) []error {
	if d == nil || d.Data == nil {
		return nil
	}
	if _, err := data.New(d.Data, func() string { return "" }); err != nil {
		return []error{fmt.Errorf("data.%w", err)}
	}
	return nil
}

// contextRefs reports each ${{ data.… }} reference, anywhere in the
// test, that the data services can't resolve: a service not declared, or a field
// it doesn't have. The plan is worked out as a run would, with placeholder
// passwords, so every reference resolves the way it will.
func contextRefs(d *spec.Declaration) []error {
	var declared *data.Spec
	if d != nil {
		declared = d.Data
	}
	p, err := data.New(declared, data.Placeholder)
	if err != nil {
		return nil // dataServices reports it
	}
	vars := spec.Contexts{spec.DataContext: p.Context()}.Apply(env.New(nil))
	if err := spec.UnresolvedContexts(vars, *d); err != nil {
		return []error{err}
	}
	return nil
}

// images reports image references and generated Deployments that would fail
// at run time.
func images(decl *spec.Declaration) []error {
	if decl == nil {
		return nil
	}
	var errs []error
	deployments := map[types.NamespacedName]string{}
	builds := map[string]string{}
	for _, svc := range decl.Services.ResolveDefaultNames(decl.Name) {
		if svc.Build == nil {
			continue
		}
		if prev, dup := builds[svc.Image]; dup {
			errs = append(errs, fmt.Errorf("%s builds %q, which services.%s builds too: build it once and use the reference in the other", serviceAt(svc), svc.Image, prev))
			continue
		}
		builds[svc.Image] = svc.Name
	}
	for _, svc := range decl.Services {
		at := serviceAt(svc)
		if svc.Image != "" {
			if !kelecosystem.IsValidImageRef(svc.Image) {
				errs = append(errs, fmt.Errorf("%s.image %q is invalid", at, svc.Image))
			}
		} else if svc.Build == nil {
			errs = append(errs, fmt.Errorf("%s: set image or build", at))
		}
		errs = append(errs, gitSource(at, svc, decl.Dir)...)
		errs = append(errs, serviceMetadata(at, svc)...)
		for j, n := range svc.Networks {
			if _, ok := decl.Networks[n]; !ok && n != spec.DefaultNetwork {
				errs = append(errs, fmt.Errorf("%s.networks[%d]: network %q is not in networks", at, j, n))
			}
		}
		d := svc.Deploy
		if d == nil {
			if len(svc.Networks) > 0 {
				errs = append(errs, fmt.Errorf("%s.networks: run: false doesn't run it, so it joins no network", at))
			}
			continue
		}
		name := d.Name
		if name == "" {
			name = svc.Name
		}
		if name == "" {
			name = svc.DefaultDeployName()
		}
		for j, s := range d.EnvFrom {
			if problems := validation.IsDNS1123Subdomain(s); len(problems) > 0 && !strings.Contains(s, "${") {
				errs = append(errs, fmt.Errorf("%s.envFrom[%d] %q is not a Secret name: %s", at, j, s, strings.Join(problems, ", ")))
			}
		}
		namespace := d.Namespace
		if namespace == "" {
			namespace = "default"
		}
		if name != "" {
			if problems := validation.IsDNS1123Label(name); len(problems) > 0 {
				errs = append(errs, fmt.Errorf("%s.name %q is invalid: %s", at, name, strings.Join(problems, ", ")))
			}
			key := types.NamespacedName{Namespace: namespace, Name: name}
			if prev, dup := deployments[key]; dup {
				errs = append(errs, fmt.Errorf("%s: its Deployment %s is also services.%s's", at, key, prev))
			} else {
				deployments[key] = svc.Name
			}
		}
		if c := d.ContainerName; c != "" {
			if problems := validation.IsDNS1123Label(c); len(problems) > 0 {
				errs = append(errs, fmt.Errorf("%s.containerName %q is invalid: %s", at, c, strings.Join(problems, ", ")))
			}
			for j, in := range d.Init {
				if in.Name == c {
					errs = append(errs, fmt.Errorf("%s.containerName %q is init[%d]'s name too: a pod's containers have names of their own", at, c, j))
				}
			}
		}
		if problems := validation.IsDNS1123Label(namespace); len(problems) > 0 {
			errs = append(errs, fmt.Errorf("%s.namespace %q is invalid: %s", at, namespace, strings.Join(problems, ", ")))
		}
		hosts := map[int32]int{}
		for j, p := range d.Ports {
			if err := p.Validate(); err != nil {
				errs = append(errs, fmt.Errorf("%s.ports[%d]: %w", at, j, err))
			}
			if p.Forwarded() {
				if prev, dup := hosts[p.Host]; dup {
					errs = append(errs, fmt.Errorf("%s.ports[%d]: localhost:%d is also ports[%d]'s", at, j, p.Host, prev))
				}
				hosts[p.Host] = j
			}
		}
		if err := d.Healthcheck.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s.%w", at, err))
		}
		for j, c := range d.Init {
			if err := c.Validate(); err != nil {
				errs = append(errs, fmt.Errorf("%s.init[%d]: %w", at, j, err))
			}
			for _, f := range c.EnvFile.ResolvePaths(decl.Dir) {
				if err := fileio.CheckLocal(f); err != nil {
					errs = append(errs, fmt.Errorf("%s.init[%d].envFile: %w", at, j, err))
				}
			}
		}
		for _, f := range d.EnvFile.ResolvePaths(decl.Dir) {
			if err := fileio.CheckLocal(f); err != nil {
				errs = append(errs, fmt.Errorf("%s.envFile: %w", at, err))
			}
		}
		if d.Replicas != nil && *d.Replicas < 0 {
			errs = append(errs, fmt.Errorf("%s.replicas cannot be negative", at))
		}
		for j, v := range d.Volumes {
			loc := fmt.Sprintf("%s.volumes[%d]", at, j)
			if err := v.Validate(); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", loc, err))
				continue
			}
			switch {
			case v.Type == cluster.VolumeTypeBind:
				errs = append(errs, fmt.Errorf("%s: %s: bind mounts aren't built yet (kind needs the folder when it creates the cluster); a named volume keeps data", loc, v.Source))
			case v.Named() && !declared(decl, v.Source):
				errs = append(errs, fmt.Errorf("%s: volume %q is not in volumes", loc, v.Source))
			}
		}
	}
	for name := range decl.Networks {
		if problems := validation.IsDNS1123Label(name); len(problems) > 0 {
			errs = append(errs, fmt.Errorf("networks.%s: not a network name: %s", name, strings.Join(problems, ", ")))
		} else if len(name) > maxNetworkName {
			errs = append(errs, fmt.Errorf("networks.%s: at most %d characters (it names a pod label)", name, maxNetworkName))
		}
	}
	for name, v := range decl.Volumes {
		if v.Size != "" {
			if _, err := resource.ParseQuantity(v.Size); err != nil {
				errs = append(errs, fmt.Errorf("volumes.%s.size %q: %w", name, v.Size, err))
			}
		}
	}
	return append(errs, imageDependsOn(decl)...)
}

// maxNetworkName is how long a network's name can be: it ends a pod
// label's name, network.<name>, which holds 63 characters.
const maxNetworkName = 63 - len("network.")

// declared reports whether volumes declares name.
func declared(d *spec.Declaration, name string) bool {
	_, ok := d.Volumes[name]
	return ok
}

// gitSource reports what keeps an image's git from being checked out: no
// build to run in it, a branch and a ref both, a pull policy that isn't one,
// pull on a local repository (nothing is cloned), a local path that isn't a
// git repository.
func gitSource(at string, svc cluster.Service, dir string) []error {
	g := svc.Git
	if g == nil {
		return nil
	}
	var errs []error
	if svc.Build == nil {
		errs = append(errs, fmt.Errorf("%s.git: an image from git is built there; set build", at))
	}
	if g.URL == "" {
		return append(errs, fmt.Errorf("%s.git.url is required", at))
	}
	if g.Branch != "" && g.Ref != "" {
		errs = append(errs, fmt.Errorf("%s.git: set branch or ref, not both", at))
	}
	remote := gitsource.IsRemote(g.URL)
	switch {
	case g.Pull != "" && !remote:
		errs = append(errs, fmt.Errorf("%s.git.pull: %s is a local repository; nothing is cloned or pulled", at, g.URL))
	case g.Pull != "" && g.Pull != cluster.PullAlways && g.Pull != cluster.PullIfNotPresent:
		errs = append(errs, fmt.Errorf("%s.git.pull %q: want %s or %s", at, g.Pull, cluster.PullAlways, cluster.PullIfNotPresent))
	}
	if !remote {
		path := gitsource.LocalPath(dir, g.URL)
		if err := fileio.CheckLocal(filepath.Join(path, ".git")); err != nil {
			errs = append(errs, fmt.Errorf("%s.git.url %s: not a git repository (no .git there)", at, path))
		}
	}
	return errs
}

// imageDependsOn reports what keeps the images' dependsOn from ordering
// their deployments: two images with one name, a dependency that names no
// image or one that isn't deployed, an image with dependencies but nothing
// to deploy, one on itself, a condition an image can't be in, a cycle.
func imageDependsOn(d *spec.Declaration) []error {
	services := d.Services.ResolveDefaultNames(d.Name)
	byName := map[string]int{}
	var names []string
	var errs []error
	for i, svc := range services {
		if _, dup := byName[svc.Name]; dup && svc.Name != "" {
			errs = append(errs, fmt.Errorf("%s is declared twice: an include declares it too, or a forEach row is named so", serviceAt(svc)))
			continue
		}
		byName[svc.Name] = i
		names = append(names, svc.Name)
	}
	depends := false
	for _, svc := range services {
		if len(svc.DependsOn) == 0 {
			continue
		}
		depends = true
		at := serviceAt(svc)
		if svc.Deploy == nil {
			errs = append(errs, fmt.Errorf("%s: dependsOn orders deployments; this service has no deploy", at))
		}
		for _, err := range svc.DependsOn.Validate(structured.DependencyConditionStarted, structured.DependencyConditionHealthy) {
			errs = append(errs, fmt.Errorf("%s: %w (a service runs as a Deployment, which never completes: a one-off before it is init)", at, err))
		}
		for _, n := range services.DependsOn(svc).Names() {
			j, ok := byName[n]
			switch {
			case n == svc.Name:
				errs = append(errs, fmt.Errorf("%s: depends on itself", at))
			case !ok:
				errs = append(errs, fmt.Errorf("%s: depends on %q, which is not a service here", at, n))
			case services[j].Deploy == nil:
				errs = append(errs, fmt.Errorf("%s: depends on %q, which is not deployed: there is nothing to start", at, n))
			}
		}
	}
	if !depends || len(errs) > 0 {
		return errs
	}
	if _, err := structured.OrderByNeeds(names, func(n string) []string { return services.DependsOn(services[byName[n]]).Names() }); err != nil {
		errs = append(errs, fmt.Errorf("services: %w", err))
	}
	return errs
}

// serviceMetadata reports a service's labels and annotations that
// Kubernetes would refuse, and labels jig manages itself.
func serviceMetadata(at string, svc cluster.Service) []error {
	var errs []error
	for _, e := range metav1validation.ValidateLabels(svc.Labels, field.NewPath(at+".labels")) {
		errs = append(errs, e)
	}
	for k := range svc.Labels {
		if k == spec.LabelManagedBy || k == "app.kubernetes.io/name" || strings.HasPrefix(k, "jig.intentd.dev/") {
			errs = append(errs, fmt.Errorf("%s.labels.%s: jig sets this label itself", at, k))
		}
	}
	for _, e := range apivalidation.ValidateAnnotations(svc.Annotations, field.NewPath(at+".annotations")) {
		errs = append(errs, e)
	}
	return errs
}

// serviceAt is where svc is declared, for a message.
func serviceAt(svc cluster.Service) string {
	return "services." + svc.Name
}
