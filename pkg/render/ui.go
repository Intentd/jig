package render

import (
	"fmt"
	"strings"

	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/jig/pkg/ui"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/structured"
)

// ui is the last phase: Headlamp with metrics-server, what it may see and
// have a shell into, and how to open it, as pkg/ui installs it. Not
// configured, it says how to have one.
func (b *builder) ui() (*phase, error) {
	if b.d.Mode() != spec.ModeCluster {
		return nil, nil
	}
	p := &phase{name: "ui", title: "UI"}
	if b.d.UI == nil || !b.d.UI.Enabled {
		p.add(step{
			title: "Optional: a UI",
			info:  "None is configured. With `ui: true`, `jig up` and `jig run --keep` install Headlamp, viewing the cluster with a shell into its containers; `jig ui` opens it.",
		})
		return p, nil
	}
	b.needs.helm = true
	a := ui.AccessOf(b.d.UI)
	n := a.Namespaces

	values, err := yaml.Marshal(ui.Values())
	if err != nil {
		return nil, err
	}
	head := "# Headlamp. What it may see is RBAC (rbac.yaml and the bindings), not\n# the chart's cluster-wide role.\n"
	valuesFile := p.file(spec.RenderFile{Path: "values.yaml", Content: append([]byte(head), values...), YAML: true})
	var objs []any
	for _, r := range ui.Roles() {
		objs = append(objs, r)
	}
	for _, c := range ui.ClusterBindings(a) {
		objs = append(objs, c)
	}
	rbac, err := documents(objs)
	if err != nil {
		return nil, err
	}
	rbacFile := p.file(spec.RenderFile{Path: "rbac.yaml", Content: rbac, YAML: true})

	ms := cluster.MetricsServerRelease(b.kind())
	metrics := []string{"helm", "upgrade", "--install", ms.Release, ms.Chart, "--repo", ms.Repo,
		"--namespace", ms.Namespace, "--wait", "--timeout", helmTimeout}
	for _, k := range structured.SortedKeys(ms.Values) {
		metrics = append(metrics, "--set", fmt.Sprintf("%s=%v", k, ms.Values[k]))
	}
	p.add(step{
		title: "Install Headlamp and metrics-server",
		info:  "metrics-server gives the UI each pod's CPU and memory.",
		commands: func(dir string) []string {
			return []string{
				shell("helm", "upgrade", "--install", ui.Release, ui.Chart, "--repo", ui.ChartRepo, "--version", ui.ChartVersion,
					"--namespace", ui.Namespace, "--create-namespace", "--values", join(dir, valuesFile), "--wait", "--timeout", helmTimeout),
				shell(metrics...),
				shell("kubectl", "apply", "-f", join(dir, rbacFile)),
			}
		},
	})

	switch v := n.Visible(); {
	case len(v) > 0:
		var files []string
		var docs []any
		for _, ns := range v {
			docs = append(docs[:0], ui.View(ns))
			if a.Exec {
				docs = append(docs, ui.Exec(ns))
			}
			data, err := documents(docs)
			if err != nil {
				return nil, err
			}
			files = append(files, p.file(spec.RenderFile{Path: "namespaces/" + ns + ".yaml", Content: data, YAML: true}))
		}
		what := "view"
		if a.Exec {
			what += " and a shell"
		}
		p.addApply("Scope it", "In each namespace it sees: "+what+". Apply one after its namespace exists.", files, nil)
	default:
		var bind []string
		if n.Scoped() {
			bind = append(bind, rolebinding(ui.View("NS")))
		}
		if a.Exec {
			bind = append(bind, rolebinding(ui.Exec("NS")))
		}
		if len(bind) > 0 {
			info := "A shell into every namespace but the cluster's own; it views the whole cluster (rbac.yaml)."
			if n.Scoped() {
				info = "In every namespace but " + strings.Join(n.Hidden(), ", ") + ": view"
				if a.Exec {
					info += " and a shell"
				}
				info += "."
			}
			cmds := []string{
				"for ns in $(kubectl get namespaces -o jsonpath='{.items[*].metadata.name}'); do",
				"  case \"$ns\" in " + strings.Join(n.Hidden(), "|") + ") continue ;; esac",
			}
			for _, c := range bind {
				cmds = append(cmds, "  "+c)
			}
			cmds = append(cmds, "done")
			p.add(step{title: "Scope it", info: info + " The namespaces are the cluster's when this runs: run it again after one is created.", commands: commands(cmds...)})
		}
	}

	open := fmt.Sprintf("Sign in with the token, then open http://localhost:%d.", ui.LocalPort)
	if n.Scoped() {
		seen := ui.Seen{Views: n.Visible()}
		if seen.Views == nil {
			seen.Views = []string{"the namespaces it sees"}
		}
		open += " Then " + ui.Hint(seen) + "."
	}
	p.add(step{
		title: "Open it",
		info:  open,
		commands: commands(
			shell("kubectl", "create", "token", ui.Account, "-n", ui.Namespace),
			shell("kubectl", "port-forward", "svc/"+ui.Service, fmt.Sprintf("%d:%d", ui.LocalPort, ui.ServicePort), "-n", ui.Namespace),
		),
	})
	return p, nil
}

// rolebinding is the kubectl command making rb in each $ns of the loop.
func rolebinding(rb *rbacv1.RoleBinding) string {
	return "kubectl create rolebinding " + rb.Name + " -n \"$ns\" --clusterrole=" + rb.RoleRef.Name +
		" --serviceaccount=" + ui.Namespace + ":" + ui.Account + " --dry-run=client -o yaml | kubectl apply -f -"
}

// documents are objs as one YAML file, one document each.
func documents(objs []any) ([]byte, error) {
	var out []byte
	for i, obj := range objs {
		data, err := manifest(obj)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			out = append(out, []byte("---\n")...)
		}
		out = append(out, data...)
	}
	return out, nil
}
