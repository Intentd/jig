package render

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/data/operator"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/resolver/env"
)

// helmTimeout is how long a run waits for a release.
const helmTimeout = "5m"

// helm renders one install in dir, under the phase: its local values files
// and inline values, and the step that installs it as a run does (upgrade
// --install, waiting for it), then its waits.
func (b *builder) helm(p *phase, dir string, install spec.HelmInstall, info string) error {
	b.needs.helm = true
	// As a run expands it.
	install = env.ExpandAll(b.vars, install)
	var values []string
	for i, f := range install.ValueFiles {
		if f == "" {
			continue
		}
		if u, err := url.Parse(f); err == nil && u.IsAbs() && u.Host != "" {
			values = append(values, f)
			continue
		}
		source := f
		if !filepath.IsAbs(source) {
			source = filepath.Join(b.dir, source)
		}
		data, err := readlocal(source)
		if err != nil {
			return fmt.Errorf("helm %s: values file %q: %w", install.ReleaseName(), f, err)
		}
		values = append(values, p.file(spec.RenderFile{Path: filepath.Join(dir, fmt.Sprintf("values-%02d.yaml", i+1)), Content: data, YAML: true}))
	}
	if len(install.Values) > 0 {
		data, err := yaml.Marshal(install.Values)
		if err != nil {
			return fmt.Errorf("helm %s: values: %w", install.ReleaseName(), err)
		}
		values = append(values, p.file(spec.RenderFile{Path: filepath.Join(dir, "values.yaml"), Content: data, YAML: true}))
	}

	release := install.ReleaseName()
	chart := install.Chart
	var pre []string
	switch {
	case install.IsLocalChart():
		chart = b.jigPath(chart)
	case install.Repo != "" && !strings.HasPrefix(chart, "oci://"):
		pre = append(pre, shell("helm", "repo", "add", release, install.Repo), shell("helm", "repo", "update", release))
		chart = release + "/" + chart
	}
	if info == "" {
		info = install.Description
	}
	p.add(step{
		title: "Install " + release,
		info:  info,
		links: localFiles(values),
		commands: func(dir string) []string {
			args := []string{"helm", "upgrade", "--install", release, chart, "--namespace", install.EffectiveNamespace()}
			if install.CreateNamespace {
				args = append(args, "--create-namespace")
			}
			if install.Version != "" {
				args = append(args, "--version", install.Version)
			}
			for _, f := range values {
				if !strings.Contains(f, "://") {
					f = join(dir, f)
				}
				args = append(args, "--values", f)
			}
			args = append(args, "--wait", "--timeout", helmTimeout)
			return append(append([]string(nil), pre...), shell(args...))
		},
	})
	b.waits(p, "Wait after "+release, install.Wait)
	return nil
}

// localFiles are the values files written in the phase, not URLs.
func localFiles(values []string) []string {
	var out []string
	for _, f := range values {
		if !strings.Contains(f, "://") {
			out = append(out, f)
		}
	}
	return out
}

// operator installs one operator the data services need: a manifest, applied
// server-side as a run does (a URL as it is, a file copied), or a chart,
// then waits for its Deployments.
func (b *builder) operator(p *phase, op operator.Operator) error {
	name, info, manifest, chart := op.Name, op.Description, op.Manifest, op.Chart
	defer func() {
		var cmds []string
		for _, d := range op.Deployments {
			cmds = append(cmds, waitCommand("Deployment", d, op.Namespace, "", true, data.ReadyTimeout))
		}
		if len(cmds) > 0 {
			p.add(step{title: "Wait for " + name, commands: commands(cmds...)})
		}
	}()
	dir := filepath.Join("operators", name)
	if manifest != "" {
		if strings.Contains(manifest, "://") {
			p.add(step{title: "Operator " + name, info: info,
				commands: commands(shell("kubectl", "apply", "--server-side", "-f", manifest))})
		} else {
			source := manifest
			if !filepath.IsAbs(source) {
				source = filepath.Join(b.dir, source)
			}
			data, err := readlocal(source)
			if err != nil {
				return fmt.Errorf("operator %s: manifest %q: %w", name, manifest, err)
			}
			file := p.file(spec.RenderFile{Path: filepath.Join(dir, "manifest.yaml"), Content: data, YAML: true})
			p.add(step{title: "Operator " + name, info: info, links: []string{file},
				commands: func(d string) []string {
					return []string{shell("kubectl", "apply", "--server-side", "-f", join(d, file))}
				}})
		}
	}
	if chart == nil {
		return nil
	}
	return b.helm(p, dir, spec.HelmInstall{
		Repo: chart.Repo, Chart: chart.Chart, Release: chart.Release, Namespace: chart.Namespace,
		Version: chart.Version, ValueFiles: chart.ValueFiles, Values: chart.Values,
		CreateNamespace: chart.CreateNamespace,
	}, info)
}
