package render

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/resolver/env"
	"github.com/intentd/tools/structured"
)

// checks adds a step for each check: the commands that look at what it
// checks, the check as declared (what to look for), and what only jig can
// check. Checks run in order, each retried until it passes or its
// timeout.
func (b *builder) checks(p *phase, exps spec.Checks) {
	for _, e := range exps {
		vars := spec.Contexts{spec.DataContext: b.eco.Context()}.Apply(e.ResolveEnv(b.env()))
		e = env.ExpandAll(vars, e)
		cmds, jigOnly := b.checkCommands(e)
		info := "Retried until it passes"
		if e.Timeout != "" {
			info += ", for up to " + e.Timeout
		}
		info += "."
		if e.Wait != "" {
			info = "Wait " + e.Wait + " first. " + info
		}
		if len(jigOnly) > 0 {
			info += " Checked by jig only: " + strings.Join(jigOnly, "; ") + "."
		}
		p.add(step{
			title:    "Check: " + e.Name,
			info:     info,
			commands: commands(cmds...),
			detail:   declared(e),
		})
	}
}

// checksAt are the declaration's checksAt that run after at.
func (b *builder) checksAt(at spec.After) spec.Checks {
	if b.d.Empty() {
		return spec.Checks{}
	}
	return b.d.Checks.After(at)
}

// checksPhase is the phase of the checks after the steps, the default, with
// the guards and what runs at the end.
func (b *builder) checksPhase() (*phase, error) {
	p := &phase{name: "checks", title: "Checks"}
	b.checks(p, b.checksAt(spec.AfterSteps))
	if len(b.d.Guards) > 0 {
		var names []string
		for _, g := range b.d.Guards {
			names = append(names, g.Name)
		}
		p.add(step{
			title:  "Guards",
			info:   "Checked by jig only, over the whole run: " + strings.Join(names, "; ") + ".",
			detail: marshal(b.d.Guards),
		})
	}
	if b.d.Finally != nil {
		cmds, _ := b.sideEffectCommands(b.d.Finally.SideEffects)
		p.add(step{title: "Finally", info: "Runs at the end, pass or fail.", commands: commands(cmds...), detail: marshal(b.d.Finally)})
	}
	if b.d.OnFailure != nil {
		cmds, _ := b.sideEffectCommands(b.d.OnFailure.SideEffects)
		p.add(step{title: "On failure", info: "Runs when a check fails, to collect what explains it.", commands: commands(cmds...), detail: marshal(b.d.OnFailure)})
	}
	return p, nil
}

// checkCommands are the commands for one check's checks, and what of
// it only jig checks.
func (b *builder) checkCommands(e spec.Check) (cmds, jigOnly []string) {
	if e.Stays != "" {
		jigOnly = append(jigOnly, "that it keeps passing for "+e.Stays)
	}
	if len(e.Order) > 0 {
		jigOnly = append(jigOnly, "the order of the objects' timestamps")
	}
	if len(e.When) > 0 || len(e.Or) > 0 {
		jigOnly = append(jigOnly, "its when/or conditions")
	}
	for _, r := range e.Resources {
		args := []string{"kubectl", "get", strings.ToLower(r.Kind)}
		if r.Name != "" {
			args = append(args, r.Name)
		}
		cmds = append(cmds, shell(append(args, ns(r.Namespace)...)...))
	}
	for _, c := range e.Commands {
		cmds = append(cmds, b.runCommand(c))
	}
	if k := e.Kubectl; k != nil {
		kc, kj := b.kubectlCommands(*k)
		cmds, jigOnly = append(cmds, kc...), append(jigOnly, kj...)
	}
	for _, x := range e.External {
		cmd, only := externalCommand(x)
		if cmd != "" {
			cmds = append(cmds, cmd)
		}
		jigOnly = append(jigOnly, only...)
	}
	return slices.Compact(cmds), jigOnly
}

// sideEffectCommands are the commands of an onFailure or finally.
func (b *builder) sideEffectCommands(s spec.SideEffects) ([]string, []string) {
	var cmds, only []string
	for _, c := range s.Commands {
		cmds = append(cmds, b.runCommand(c))
	}
	if s.Kubectl != nil {
		kc, kj := b.kubectlCommands(*s.Kubectl)
		cmds, only = append(cmds, kc...), append(only, kj...)
	}
	for _, x := range s.External {
		if cmd, _ := externalCommand(x); cmd != "" {
			cmds = append(cmds, cmd)
		}
	}
	return cmds, only
}

// runCommand is a command run from the jig's directory.
func (b *builder) runCommand(c spec.Command) string {
	cmd := "(cd \"$JIG_DIR\" && " + c.Run + ")"
	if c.ExitCode != 0 {
		cmd += fmt.Sprintf("  # expect exit code %d", c.ExitCode)
	}
	return cmd
}

// kubectlCommands are the kubectl commands of a kubectl block.
func (b *builder) kubectlCommands(k spec.Kubectl) (cmds, jigOnly []string) {
	for _, g := range k.Get {
		args := append([]string{"kubectl", "get", strings.ToLower(g.Kind)}, target(g.Name, g.LabelSelector)...)
		cmds = append(cmds, shell(append(append(args, ns(g.Namespace)...), "-o", "yaml")...))
		if g.Settles != "" {
			jigOnly = append(jigOnly, "that "+g.Kind+" "+g.Name+" stops changing for "+g.Settles)
		}
		if g.Snapshot != nil {
			jigOnly = append(jigOnly, "that "+g.Kind+" "+g.Name+" matches its snapshot "+b.jigPath(g.Snapshot.File))
		}
	}
	for _, l := range k.Logs {
		args := append([]string{"kubectl", "logs"}, target(l.Name, l.LabelSelector)...)
		args = append(args, ns(l.Namespace)...)
		if l.Container != "" {
			args = append(args, "-c", l.Container)
		}
		if l.Since != "" {
			args = append(args, "--since", l.Since)
		}
		cmds = append(cmds, shell(args...))
	}
	for _, d := range k.Describe {
		args := append([]string{"kubectl", "describe", strings.ToLower(d.Kind)}, target(d.Name, d.LabelSelector)...)
		cmds = append(cmds, shell(append(args, ns(d.Namespace)...)...))
	}
	for _, x := range k.Exec {
		pod := x.Name
		if pod == "" && x.LabelSelector != "" {
			pod = "$(kubectl get pod -l " + x.LabelSelector + " -o name" + strings.Join(prefixed(" ", ns(x.Namespace)), "") + " | head -1)"
		}
		args := append([]string{"kubectl", "exec", pod}, ns(x.Namespace)...)
		if x.Container != "" {
			args = append(args, "-c", x.Container)
		}
		cmds = append(cmds, shell(append(append(args, "--"), x.Command...)...))
	}
	for _, f := range k.PortForward {
		target := "svc/" + f.Service
		if f.Pod != "" {
			target = "pod/" + f.Pod
		}
		port := strconv.Itoa(f.Port)
		cmds = append(cmds, shell(append([]string{"kubectl", "port-forward", target, port + ":" + port}, ns(f.Namespace)...)...)+" &")
		cmds = append(cmds, "sleep 2", curl(f.Method, "http://localhost:"+port+f.Path, f.Headers, f.Body), "kill %1")
	}
	for _, a := range k.Apply {
		switch {
		case a.File != "":
			cmds = append(cmds, shell(append([]string{"kubectl", "apply", "-f", b.jigPath(a.File)}, ns(a.Namespace)...)...))
		case a.Inline != "":
			cmds = append(cmds, "kubectl apply"+strings.Join(prefixed(" ", ns(a.Namespace)), "")+" -f - <<'EOF'\n"+strings.TrimRight(a.Inline, "\n")+"\nEOF")
		}
	}
	for _, d := range k.Delete {
		args := []string{"kubectl", "delete"}
		if d.File != "" {
			args = append(args, "-f", b.jigPath(d.File))
		} else {
			args = append(args, strings.ToLower(d.Kind), d.Name)
		}
		args = append(args, ns(d.Namespace)...)
		if d.IgnoreNotFound {
			args = append(args, "--ignore-not-found")
		}
		cmds = append(cmds, shell(args...))
	}
	for _, pt := range k.Patch {
		args := []string{"kubectl", "patch"}
		if pt.File != "" {
			args = append(args, "-f", b.jigPath(pt.File))
		} else {
			args = append(args, strings.ToLower(pt.Kind), pt.Name)
		}
		args = append(args, ns(pt.Namespace)...)
		if pt.Type != "" {
			args = append(args, "--type", pt.Type)
		}
		switch {
		case pt.PatchFile != "":
			args = append(args, "--patch-file", b.jigPath(pt.PatchFile))
		case pt.Patch != "":
			args = append(args, "-p", pt.Patch)
		}
		cmds = append(cmds, shell(args...))
	}
	for _, ev := range k.Events {
		cmds = append(cmds, shell(append([]string{"kubectl", "events", "--for", strings.ToLower(ev.Kind) + "/" + ev.Name}, ns(ev.Namespace)...)...))
	}
	for _, a := range k.Auth {
		args := append([]string{"kubectl", "auth", "can-i", a.Verb, a.Resource}, ns(a.Namespace)...)
		if a.As != "" {
			args = append(args, "--as", a.As)
		}
		cmds = append(cmds, shell(args...))
	}
	for _, c := range k.Cp {
		pod := c.Name
		if pod == "" {
			pod = "<pod matching " + c.LabelSelector + ">"
		}
		src := pod + ":" + c.Src
		if c.Namespace != "" {
			src = c.Namespace + "/" + src
		}
		args := []string{"kubectl", "cp", src, "./copied"}
		if c.Container != "" {
			args = append(args, "-c", c.Container)
		}
		cmds = append(cmds, shell(args...))
	}
	for _, t := range k.Top {
		args := append([]string{"kubectl", "top", strings.ToLower(t.Kind)}, target(t.Name, t.LabelSelector)...)
		args = append(args, ns(t.Namespace)...)
		if t.Containers {
			args = append(args, "--containers")
		}
		cmds = append(cmds, shell(args...))
	}
	for _, r := range k.Restart {
		target := strings.ToLower(r.Kind) + "/" + r.Name
		cmds = append(cmds, shell(append([]string{"kubectl", "rollout", "restart", target}, ns(r.Namespace)...)...))
		if r.Ready == nil || *r.Ready {
			cmds = append(cmds, shell(append([]string{"kubectl", "rollout", "status", target}, ns(r.Namespace)...)...))
		}
	}
	for _, s := range k.Scale {
		target := strings.ToLower(s.Kind) + "/" + s.Name
		cmds = append(cmds, shell(append([]string{"kubectl", "scale", target, "--replicas=" + strconv.Itoa(s.Replicas)}, ns(s.Namespace)...)...))
		if s.Ready == nil || *s.Ready {
			cmds = append(cmds, shell(append([]string{"kubectl", "rollout", "status", target}, ns(s.Namespace)...)...))
		}
	}
	return cmds, jigOnly
}

// externalCommand is the curl for an HTTP call; another protocol (a query
// to a database, Prometheus) is jig's.
func externalCommand(x spec.ExternalCheck) (string, []string) {
	var only []string
	if x.Repeat > 0 {
		only = append(only, fmt.Sprintf("%s called %d times, its latencies summed up", x.Name, x.Repeat))
	}
	if x.Protocol != "" && !strings.EqualFold(string(x.Protocol), "http") && !strings.EqualFold(string(x.Protocol), "https") {
		return "", append(only, fmt.Sprintf("%s, a %s call", x.Name, x.Protocol))
	}
	return curl(x.Method, x.URL, x.Headers, x.Body), only
}

// curl is the curl command for an HTTP request, printing the status code.
func curl(method, url string, headers map[string]string, body string) string {
	args := []string{"curl", "-s", "-w", `\n%{http_code}\n`}
	if method != "" && !strings.EqualFold(method, "GET") {
		args = append(args, "-X", strings.ToUpper(method))
	}
	for _, k := range structured.SortedKeys(headers) {
		args = append(args, "-H", k+": "+headers[k])
	}
	if body != "" {
		args = append(args, "-d", body)
	}
	return shell(append(args, url)...)
}

// target is a name, or a label selector.
func target(name, selector string) []string {
	if name != "" {
		return []string{name}
	}
	if selector != "" {
		return []string{"-l", selector}
	}
	return nil
}

// ns is -n namespace, when there is one.
func ns(namespace string) []string {
	if namespace == "" {
		return nil
	}
	return []string{"-n", namespace}
}

func prefixed(prefix string, words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = prefix + w
	}
	return out
}

// declared is the check's checks as declared: its name, after,
// timeout, wait and env are in the step already.
func declared(e spec.Check) string {
	return marshal(e, "name", "after", "timeout", "wait", "env")
}

// marshal is v as YAML, as a jig file writes it (2-space indent, its
// fields in order), without the top-level keys drop; "" when it can't be
// or nothing is left.
func marshal(v any, drop ...string) string {
	var doc yaml.Node
	if err := doc.Encode(v); err != nil {
		return ""
	}
	if doc.Kind == yaml.MappingNode {
		var kept []*yaml.Node
		for i := 0; i+1 < len(doc.Content); i += 2 {
			if !slices.Contains(drop, doc.Content[i].Value) {
				kept = append(kept, doc.Content[i], doc.Content[i+1])
			}
		}
		if len(kept) == 0 {
			return ""
		}
		doc.Content = kept
	}
	var buf strings.Builder
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return ""
	}
	return buf.String()
}
