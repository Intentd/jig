package render

import (
	"fmt"
	"path/filepath"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"github.com/intentd/jig/pkg/gitsource"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/structured"
)

// cluster is the cluster the run creates: a kind cluster, or the reader's
// own. A jig that runs only commands has none.
func (b *builder) cluster() (*phase, error) {
	if b.d.Mode() != spec.ModeCluster {
		return nil, nil
	}
	b.needs.kubectl = true
	name := b.clusterName()
	p := &phase{name: "cluster", title: "Cluster"}
	switch {
	case b.place.context != "":
		p.add(step{
			title:    "Use the context " + b.place.context,
			info:     "A cluster jig neither creates nor deletes.",
			commands: commands(shell("kubectl", "config", "use-context", b.place.context)),
		})
	case b.place.existing:
		p.add(step{
			title:    "Use the cluster " + name,
			info:     "Created before this jig: it shares it.",
			commands: commands(shell("kubectl", "config", "use-context", "kind-"+name)),
		})
	case b.kind():
		b.needs.kind, b.needs.runtime = true, true
		p.add(step{
			title:    "Create the cluster",
			info:     "A kind cluster, as a run creates it. To use your own cluster instead, switch to its context (`kubectl config use-context <name>`) and skip the kind commands.",
			commands: commands(shell("kind", "create", "cluster", "--name", name)),
		})
	}
	return p, nil
}

// images builds, pulls and loads the images, in the order declared.
func (b *builder) images() (*phase, error) {
	if len(b.d.Services) == 0 {
		return nil, nil
	}
	p := &phase{name: "images", title: "Images"}
	kind := b.kind()
	clusterName := b.clusterName()
	b.needs.runtime = true

	for _, svc := range b.d.Services.ResolveDefaultNames(b.d.Name) {
		var cmds []string
		switch {
		case svc.Build != nil:
			context, dockerfile, clone, err := b.buildPaths(svc)
			if err != nil {
				return nil, err
			}
			cmds = append(cmds, clone...)
			build := *svc.Build
			build.Context, build.Dockerfile = context, dockerfile
			cmds = append(cmds, shell(append([]string{"docker"}, cluster.BuildArgs(build, svc.Image)...)...))
		default:
			cmds = append(cmds, shell("docker", "pull", svc.Image))
		}
		if kind {
			cmds = append(cmds, shell("kind", "load", "docker-image", svc.Image, "--name", clusterName))
		}
		p.add(step{title: "Image " + svc.Image, commands: commands(cmds...)})
	}
	if !kind {
		p.add(step{
			title: "On your own cluster",
			info:  "Push the images where the cluster can pull them, and use those references in the Deployments.",
		})
	}
	return p, nil
}

// buildPaths are an image's build context and Dockerfile as the README
// writes them: under $JIG_DIR, the directory of the jig file, or under the
// repository's clone for an image from git, with the commands that clone it.
func (b *builder) buildPaths(svc cluster.Service) (context, dockerfile string, clone []string, err error) {
	if g := svc.Git; g != nil {
		b.needs.git = true
		src := "src/" + svc.Name
		url := g.URL
		if !gitsource.IsRemote(url) {
			url = b.jigPath(gitsource.LocalPath(b.dir, url))
		}
		args := []string{"git", "clone"}
		if g.Branch != "" {
			args = append(args, "--branch", g.Branch)
		}
		clone = append(clone, shell(append(args, url, src)...))
		if g.Ref != "" {
			clone = append(clone, shell("git", "-C", src, "checkout", g.Ref))
		}
		resolved := svc.Build.ResolvePaths(src)
		return resolved.Context, resolved.Dockerfile, clone, nil
	}
	resolved := svc.Build.ResolvePaths(b.dir)
	return b.jigPath(resolved.Context), b.jigPath(resolved.Dockerfile), nil, nil
}

// jigPath is path as the README writes it: under $JIG_DIR when it is in
// the jig's directory, as written otherwise.
func (b *builder) jigPath(path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(b.dir, path)
	}
	rel, err := filepath.Rel(b.dir, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepathToSlash(path)
	}
	if rel == "." {
		return "$JIG_DIR"
	}
	return "$JIG_DIR/" + filepathToSlash(rel)
}

// deploy applies the images' Deployments, Services and env-file Secrets, in
// the waves their dependsOn makes, each rolled out before the next.
func (b *builder) deploy() (*phase, error) {
	services, err := b.d.EffectiveDeployServices(b.d.Name, nil)
	if err != nil || len(services) == 0 {
		return nil, err
	}
	byName := map[string]cluster.Service{}
	names := make([]string, 0, len(services))
	for _, svc := range services {
		byName[svc.Name] = svc
		names = append(names, svc.Name)
	}
	waves, err := structured.WavesByNeeds(names, func(name string) []string {
		var in []string
		for _, n := range services.DependsOn(byName[name]).Names() {
			if _, ok := byName[n]; ok {
				in = append(in, n)
			}
		}
		return in
	})
	if err != nil {
		return nil, fmt.Errorf("services: %w", err)
	}

	p := &phase{name: "deploy", title: "Deploy the images"}
	for _, wave := range waves {
		for _, name := range wave {
			if err := b.deployService(p, byName[name]); err != nil {
				return nil, err
			}
		}
	}
	// The networks, once the services are there: one policy per network
	// and namespace, each letting in only pods on the same network.
	var files []string
	for _, n := range spec.NetworkPolicies(b.d.Name, b.d, services) {
		data, err := manifest(n)
		if err != nil {
			return nil, fmt.Errorf("network policy %s: %w", n.Name, err)
		}
		files = append(files, p.file(spec.RenderFile{Path: filepath.Join("networks", n.Namespace+"-"+n.Name+".yaml"), Content: data, YAML: true}))
	}
	p.addApply("Keep the services apart: their networks",
		"Each network's pods can be reached only by pods on the same network, as in Compose.", files, nil)
	return p, nil
}

// deployService renders one image's manifests, its env expanded as a run
// expands it, and the step that applies them and waits for the rollout.
func (b *builder) deployService(p *phase, svc cluster.Service) error {
	svc, err := spec.ExpandDeploy(b.vars, svc, b.dir)
	if err != nil {
		return err
	}
	svc.Deploy.Labels = spec.DeployLabels(b.d.Name, b.d, svc)
	svc.Deploy.Annotations = svc.Annotations
	d := *svc.Deploy
	m, err := d.Manifests(svc.Image)
	if err != nil {
		return fmt.Errorf("service %s: %w", svc.Name, err)
	}

	var files []string
	var contents [][]byte
	add := func(file string, obj any) error {
		data, err := manifest(obj)
		if err != nil {
			return fmt.Errorf("service %s: %s: %w", svc.Name, file, err)
		}
		files = append(files, p.file(spec.RenderFile{Path: filepath.Join(svc.Name, file), Content: data, YAML: true}))
		contents = append(contents, data)
		return nil
	}

	var envFiles []string
	for _, f := range d.EnvFile {
		envFiles = append(envFiles, b.jigPath(f))
	}
	for _, c := range d.Init {
		for _, f := range c.EnvFile {
			envFiles = append(envFiles, b.jigPath(f))
		}
	}
	for _, s := range m.Secrets {
		if err := add("secret-"+s.Name+".yaml", placeholders(s)); err != nil {
			return err
		}
	}
	for _, v := range d.Volumes {
		key := or(d.Namespace, "default") + "/" + v.Source
		if !v.Named() || b.claimed[key] {
			continue
		}
		if b.claimed == nil {
			b.claimed = map[string]bool{}
		}
		b.claimed[key] = true
		nv := b.d.Volumes[v.Source]
		pvc, err := cluster.VolumeClaim(v.Source, or(d.Namespace, "default"), nv.Size, nv.StorageClass, spec.Labels(b.d.Name, spec.PartVolume))
		if err != nil {
			return err
		}
		if err := add("volume-"+v.Source+".yaml", pvc); err != nil {
			return err
		}
	}
	if m.Deployment != nil {
		if err := add("deployment.yaml", m.Deployment); err != nil {
			return err
		}
	}
	if m.Service != nil {
		if err := add("service.yaml", m.Service); err != nil {
			return err
		}
	}

	ns := d.Namespace
	if ns == "" {
		ns = "default"
	}
	var load []string
	if len(envFiles) > 0 {
		b.needs.envsubst = true
		load = append(load, "set -a")
		for _, f := range envFiles {
			load = append(load, ". "+sh(f))
		}
		load = append(load, "set +a")
	}
	info := ""
	if len(envFiles) > 0 {
		info = "The Secrets hold the env files' keys, not their values: the commands load the files, and envsubst fills them in."
	}
	p.add(step{
		title: "Deploy " + svc.Name,
		info:  info,
		links: files,
		commands: func(dir string) []string {
			cmds := append([]string(nil), load...)
			for i, f := range files {
				cmds = append(cmds, apply(join(dir, f), contents[i]))
			}
			return append(cmds, shell("kubectl", "rollout", "status", "deployment/"+d.Name, "-n", ns))
		},
	})
	return nil
}

// placeholders is s with each value replaced by ${KEY}: the README loads
// the env files and fills them in, so no value is written.
func placeholders(s *corev1.Secret) *corev1.Secret {
	c := s.DeepCopy()
	data := map[string]string{}
	for k := range c.StringData {
		data[k] = "${" + k + "}"
	}
	for k := range c.Data {
		data[k] = "${" + k + "}"
	}
	c.Data, c.StringData = nil, data
	return c
}

// or is v, or def when v is empty.
func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
