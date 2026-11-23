package plan

import (
	"fmt"
	"io"
	"strings"

	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/tools/structured"
	"github.com/intentd/tools/term"
)

// printServicePlans renders the resolved image plans.
func printServicePlans(w io.Writer, services []servicePlan) {
	if len(services) == 0 {
		return
	}

	line := func(format string, a ...any) {
		fmt.Fprintf(w, "          %s\n", term.Gray(fmt.Sprintf(format, a...)))
	}

	fmt.Fprintf(w, "    %s\n", term.Gray("services :"))

	for i, svc := range services {
		description := svc.Image
		if svc.Build != nil {
			description = fmt.Sprintf(
				"build %s (%s) → %s",
				svc.Build.Context,
				svc.Build.Dockerfile,
				svc.Image,
			)
		}

		fmt.Fprintf(w, "      [%d] %s %s\n",
			i,
			description,
			term.Gray("("+strings.Join(svc.Operations, ", ")+")"),
		)

		if row := svc.Row; row != nil {
			line("from    : services.%s forEach, row %d (%s; dependsOn: [%s] means every row)",
				row.Base, row.Index, svc.Name, row.Base)
		}

		if git := svc.Git; git != nil {
			pull := ""
			if git.Pull != "" {
				pull = ", pull " + git.Pull
			}
			line("git     : %s at %s%s", git.URL, git.At, pull)
		}

		deploy := svc.Deploy
		if deploy == nil {
			continue
		}

		line("deploy  : %s (namespace: %s)", deploy.Name, deploy.Namespace)

		for _, port := range deploy.Ports {
			if !port.Exposed {
				line("port    : %d (container only: no Service, no forward)", port.Port)
				continue
			}

			line("service : %s.%s.svc.cluster.local:%d",
				deploy.Name, deploy.Namespace, port.Port)

			if port.Forwarded {
				line("forward : localhost:%d → %d", port.Host, port.Port)
			}
		}

		for _, init := range deploy.Init {
			line("init    : %s: %s (%s)",
				init.Name,
				strings.Join(init.Command, " "),
				init.Image,
			)
		}

		if len(deploy.Volumes) > 0 {
			var vs []string
			for _, v := range deploy.Volumes {
				s := v.Target + " (" + v.Type + ")"
				if v.Source != "" {
					s = v.Source + " → " + s
				}
				if v.ReadOnly {
					s += ", read-only"
				}
				vs = append(vs, s)
			}
			line("volumes : %s", strings.Join(vs, "; "))
		}
		if len(deploy.DependsOn) > 0 {
			var on []string
			for _, name := range structured.SortedKeys(deploy.DependsOn) {
				on = append(on, name+" ("+deploy.DependsOn[name]+")")
			}
			line("depends on : %s", strings.Join(on, ", "))
		}

		if len(deploy.Env) > 0 {
			line("env     : %s", strings.Join(deploy.Env, ", "))
		}

		for _, secret := range deploy.EnvFrom {
			if secret.WrittenByData {
				line("envFrom : %s (jig writes it for the data services)", secret.Name)
				continue
			}

			fmt.Fprintf(w,
				"          %s envFrom %s: jig doesn't write it in %s; a manifest must, before the deployment starts\n",
				term.Yellow("⚠"),
				secret.Name,
				secret.Namespace,
			)
		}
	}
}

// printDataPlan renders the resolved data services plan.
func printDataPlan(w io.Writer, e *dataPlan) {
	if e == nil {
		return
	}

	gray := func(format string, a ...any) {
		fmt.Fprintf(w, "    %s\n", term.Gray(fmt.Sprintf(format, a...)))
	}

	gray("data services (namespace %s):", e.Namespace)

	for i, service := range e.Services {
		fmt.Fprintf(w, "      [%d] %-9s %s\n",
			i,
			service.Name,
			term.Gray(service.Address),
		)
	}

	if len(e.Operators) > 0 {
		gray("operators (pinned; one already running is left alone): %s",
			strings.Join(e.Operators, ", "))
	}

	for _, secret := range e.Secrets {
		gray("secret %s (%s): %s",
			secret.Name,
			secret.Namespace,
			strings.Join(secret.Keys, ", "),
		)
	}
}

// dataSecretNames are the export and define Secrets the data services
// writes, as namespace/name.
func dataSecretNames(e *data.Spec) (map[string]bool, error) {
	out := map[string]bool{}
	p, err := data.New(e, data.Placeholder)
	if err != nil {
		return out, fmt.Errorf("data services: %w", err)
	}
	if p == nil {
		return out, nil
	}
	for _, sec := range p.Outputs {
		out[sec.Namespace+"/"+sec.Name] = true
	}
	return out, nil
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// printApplies prints apply entries, each with its description and waits.
func printApplies(w io.Writer, indent string, as []applyPlan) {
	for _, a := range as {
		line := a.Path
		if a.Generated {
			line += term.Gray(" (generated at run time)")
		}
		if a.Description != "" {
			line += term.Gray(" — " + a.Description)
		}
		fmt.Fprintf(w, "%s%s\n", indent, line)
		printWaits(w, indent+"    ", a.Wait)
	}
}

// printHelm prints one chart install: release, chart, where, its value keys
// and waits.
func printHelm(w io.Writer, indent string, h helmPlan) {
	where := "namespace " + h.Namespace
	if h.Version != "" {
		where += ", version " + h.Version
	}
	line := h.Release + " ← " + h.Chart + term.Gray(" ("+where+")")
	if h.Description != "" {
		line += term.Gray(" — " + h.Description)
	}
	fmt.Fprintf(w, "%s%s\n", indent, line)
	if len(h.ValueFiles) > 0 {
		fmt.Fprintf(w, "%s    %s %s\n", indent, term.Gray("values files :"), strings.Join(h.ValueFiles, ", "))
	}
	if len(h.Values) > 0 {
		fmt.Fprintf(w, "%s    %s %s\n", indent, term.Gray("values :"), strings.Join(h.Values, ", "))
	}
	printWaits(w, indent+"    ", h.Wait)
}

// printWaits prints waits: what, and until when.
func printWaits(w io.Writer, indent string, ws []waitPlan) {
	for _, x := range ws {
		until := "exists"
		if x.Ready {
			until = "ready"
		}
		target := x.Kind + " " + x.Name
		if x.Namespace != "" {
			target += " (" + x.Namespace + ")"
		}
		fmt.Fprintf(w, "%s%s %s %s\n", indent, term.Gray("wait :"), target, term.Gray(until+", "+x.Timeout))
	}
}

// printSteps prints steps, each part on its line, in run order.
func printSteps(w io.Writer, indent string, steps []stepPlan) {
	sub := indent + "    "
	for _, s := range steps {
		label := s.Name
		if s.Keep {
			label += term.Gray(" (kept for the imports after it)")
		}
		fmt.Fprintf(w, "%s[%d] %s\n", indent, s.Index, label)
		for _, a := range s.Apply {
			line := a.Path
			if a.Generated {
				line += term.Gray(" (generated at run time)")
			}
			if a.Description != "" {
				line += term.Gray(" — " + a.Description)
			}
			fmt.Fprintf(w, "%s%s %s\n", sub, term.Gray("apply :"), line)
			printWaits(w, sub+"    ", a.Wait)
		}
		if s.Helm != nil {
			fmt.Fprintf(w, "%s%s ", sub, term.Gray("helm :"))
			printHelm(w, "", *s.Helm)
		}
		for _, p := range s.Delete {
			fmt.Fprintf(w, "%s%s %s\n", sub, term.Gray("delete :"), p)
		}
		for _, c := range s.Commands {
			line := c.Run
			if c.ExitCode != 0 {
				line += term.Gray(fmt.Sprintf(" (exit %d)", c.ExitCode))
			}
			fmt.Fprintf(w, "%s%s %s\n", sub, term.Gray("run :"), line)
		}
		printWaits(w, sub, s.Wait)
		for _, t := range s.Restart {
			target := strings.ToLower(t.Kind) + "/" + t.Name
			if t.Namespace != "" {
				target += " (" + t.Namespace + ")"
			}
			fmt.Fprintf(w, "%s%s %s\n", sub, term.Gray("restart :"), target)
		}
	}
}

// printUIPlan says what the UI views and where it has a shell.
func printUIPlan(w io.Writer, u *uiPlan) {
	if u == nil {
		return
	}
	views := "the whole cluster (no Secrets)"
	switch u.Scope {
	case "allowed":
		views = strings.Join(u.Views, ", ")
	case "restricted":
		views = "every namespace but " + strings.Join(u.Restricted, ", ")
	}
	shell := "none"
	switch {
	case len(u.Shell) > 0:
		shell = strings.Join(u.Shell, ", ")
	case len(u.ShellExcept) > 0:
		shell = "every namespace but " + strings.Join(u.ShellExcept, ", ")
	}
	fmt.Fprintf(w, "    %s\n", term.Gray("ui (Headlamp, with jig up and jig run --keep):"))
	fmt.Fprintf(w, "      views : %s\n      shell : %s\n", views, shell)
}
