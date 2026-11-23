package plan

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/structured"
)

// waitTimeout is how long a wait lasts when none is set, as a run waits.
const waitTimeout = "30s"

// applyPlans are apply entries as the plan shows them.
func applyPlans(entries spec.ApplyEntries) []applyPlan {
	var out []applyPlan
	for _, e := range entries {
		out = append(out, applyPlan{Path: e.Path, Description: e.Description, Generated: e.Generated, Wait: waitPlans(e.Wait)})
	}
	return out
}

// helmPlanOf is a chart install as the plan shows it: its values by key.
func helmPlanOf(h spec.HelmInstall) helmPlan {
	return helmPlan{
		Release: h.ReleaseName(), Chart: h.Chart, Repo: h.Repo, Version: h.Version,
		Namespace: h.EffectiveNamespace(), CreateNamespace: h.CreateNamespace, Description: h.Description,
		ValueFiles: h.ValueFiles, Values: structured.SortedKeys(h.Values), Wait: waitPlans(h.Wait),
	}
}

func helmPlans(hs spec.HelmInstalls) []helmPlan {
	var out []helmPlan
	for _, h := range hs {
		out = append(out, helmPlanOf(h))
	}
	return out
}

// waitPlans are waits as the plan shows them, with the timeout a run uses.
func waitPlans(ws spec.Waits) []waitPlan {
	var out []waitPlan
	for _, w := range ws {
		out = append(out, waitPlan{Kind: w.Kind, Name: w.Name, Namespace: w.Namespace, Ready: w.Ready, Timeout: or(w.Timeout, waitTimeout)})
	}
	return out
}

// resolveSteps is the declaration's steps as the plan shows them.
func resolveSteps(d *declaration) []stepPlan {
	var out []stepPlan
	for i, st := range d.Steps {
		p := stepPlan{
			Index: i, Name: or(st.Name, fmt.Sprintf("steps[%d]", i)),
			Apply: applyPlans(st.Apply), Delete: st.Delete, Wait: waitPlans(st.Wait), Keep: st.Keep,
		}
		if st.Helm != nil {
			h := helmPlanOf(*st.Helm)
			p.Helm = &h
		}
		for _, c := range st.Commands {
			p.Commands = append(p.Commands, commandPlan{Run: c.Run, ExitCode: c.ExitCode})
		}
		for _, r := range st.Restart {
			p.Restart = append(p.Restart, targetPlan{Kind: r.Kind, Name: r.Name, Namespace: r.Namespace})
		}
		out = append(out, p)
	}
	return out
}

// resolveChecks is the declaration's checks as the plan shows them,
// with the defaults a run applies.
func resolveChecks(d *declaration) []checkPlan {
	var out []checkPlan
	for _, e := range d.Checks {
		after := e.After
		if after == "" {
			after = afterSteps
		}
		checks, only := checksOf(e)
		out = append(out, checkPlan{
			Name: e.Name, After: after, Timeout: or(e.Timeout, "60s"), Wait: e.Wait,
			Checks: checks, JigOnly: only,
		})
	}
	return out
}

// checksOf is what a check checks, kind and target, and what of it
// only jig checks.
func checksOf(e spec.Check) (checks []assertionPlan, only []string) {
	add := func(kind, target string) { checks = append(checks, assertionPlan{Kind: kind, Target: target}) }
	obj := func(kind, name, selector, ns string) string {
		t := kind
		switch {
		case name != "":
			t += " " + name
		case selector != "":
			t += " -l " + selector
		}
		if ns != "" {
			t += " in " + ns
		}
		return t
	}
	if e.Stays != "" {
		only = append(only, "stays "+e.Stays)
	}
	if len(e.Order) > 0 {
		only = append(only, "order of "+strconv.Itoa(len(e.Order))+" objects")
	}
	if len(e.When) > 0 || len(e.Or) > 0 {
		only = append(only, "when/or conditions")
	}
	for _, r := range e.Resources {
		add("resources", obj(r.Kind, r.Name, "", r.Namespace))
	}
	for _, c := range e.Commands {
		add("command", c.Run)
	}
	if k := e.Kubectl; k != nil {
		for _, g := range k.Get {
			add("kubectl.get", obj(g.Kind, g.Name, g.LabelSelector, g.Namespace))
			if g.Settles != "" {
				only = append(only, g.Kind+" "+g.Name+" settles "+g.Settles)
			}
			if g.Snapshot != nil {
				only = append(only, g.Kind+" "+g.Name+" matches "+g.Snapshot.File)
			}
		}
		for _, l := range k.Logs {
			add("kubectl.logs", obj("pod", l.Name, l.LabelSelector, l.Namespace))
		}
		for _, x := range k.Describe {
			add("kubectl.describe", obj(x.Kind, x.Name, x.LabelSelector, x.Namespace))
		}
		for _, x := range k.Exec {
			add("kubectl.exec", obj("pod", x.Name, x.LabelSelector, x.Namespace)+": "+strings.Join(x.Command, " "))
		}
		for _, f := range k.PortForward {
			target := "service " + f.Service
			if f.Pod != "" {
				target = "pod " + f.Pod
			}
			add("kubectl.port-forward", obj(fmt.Sprintf("%s:%d%s", target, f.Port, f.Path), "", "", f.Namespace))
		}
		for _, a := range k.Apply {
			add("kubectl.apply", or(a.File, "inline manifest"))
		}
		for _, x := range k.Delete {
			add("kubectl.delete", or(x.File, obj(x.Kind, x.Name, "", x.Namespace)))
		}
		for _, x := range k.Patch {
			add("kubectl.patch", or(x.File, obj(x.Kind, x.Name, "", x.Namespace)))
		}
		for _, x := range k.Events {
			add("kubectl.events", obj(x.Kind, x.Name, "", x.Namespace))
		}
		for _, x := range k.Auth {
			add("kubectl.auth", x.Verb+" "+x.Resource)
		}
		for _, x := range k.Cp {
			add("kubectl.cp", obj("pod", x.Name, x.LabelSelector, x.Namespace)+":"+x.Src)
		}
		for _, x := range k.Top {
			add("kubectl.top", obj(x.Kind, x.Name, x.LabelSelector, x.Namespace))
		}
		for _, x := range k.Restart {
			add("kubectl.restart", obj(x.Kind, x.Name, "", x.Namespace))
		}
		for _, x := range k.Scale {
			add("kubectl.scale", obj(x.Kind, x.Name, "", x.Namespace)+" to "+strconv.Itoa(x.Replicas))
		}
	}
	for _, x := range e.External {
		add("external", or(string(x.Protocol), "http")+" "+x.URL)
		if x.Repeat > 0 {
			only = append(only, fmt.Sprintf("%s called %d times", x.Name, x.Repeat))
		}
	}
	return checks, only
}
