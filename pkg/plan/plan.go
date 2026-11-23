package plan

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/structured"
	"github.com/intentd/tools/term"
)

type (
	declaration = spec.Declaration
	Step        = spec.Step
	After       = spec.After
)

var (
	afterSteps          = spec.AfterSteps
	errDeclarationEmpty = spec.ErrDeclarationEmpty
	modeCluster         = spec.ModeCluster
)

// Build builds a plan from a declaration.
// It describes what a run of d does, in order: the cluster, services and
// images, steps, imports, checks and when they run, and
// environment variables that nothing sets. It resolves the same values as a
// run, using placeholders where necessary, and returns an error if a value
// cannot be resolved.
func Build(d *declaration) (Result, error) {
	return buildPlan(d)
}

// Write builds the plan of a declaration and writes it in the requested
// format.
func Write(w io.Writer, d *declaration, format Format) error {
	result, err := Build(d)
	if err != nil {
		return err
	}
	return result.Write(w, format.String())
}

// Write renders the plan in the requested format.
func (r Result) Write(w io.Writer, format string) error {
	f := Format(format)
	if f == "" {
		f = "text"
	}

	if !f.IsValid() {
		return fmt.Errorf("unsupported plan format %q", format)
	}

	switch f {
	case FormatText:
		return r.Text(w)
	case FormatJSON:
		return r.JSON(w)
	default:
		return fmt.Errorf("unsupported plan format %q", format)
	}
}

// WriteToFile writes the plan to a file in the requested format.
func (r Result) WriteToFile(path string, format string) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create plan file %q: %w", path, err)
	}

	if err := r.Write(f, format); err != nil {
		_ = f.Close()
		return err
	}

	if err := f.Close(); err != nil {
		return fmt.Errorf("close plan file %q: %w", path, err)
	}

	return nil
}

// JSON writes the machine-readable plan.
func (r Result) JSON(w io.Writer) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(r); err != nil {
		return fmt.Errorf("write plan JSON: %w", err)
	}

	return nil
}

// Text writes a human-readable representation of the plan.
func (r Result) Text(w io.Writer) error {
	gray := func(format string, a ...any) {
		fmt.Fprintf(w, "    %s\n", term.Gray(fmt.Sprintf(format, a...)))
	}

	fmt.Fprintf(w, "%s %s\n",
		term.HealthIcon("ready"),
		term.Bold(r.Name),
	)

	if r.Description != "" {
		gray("%s", r.Description)
	}

	switch r.Mode {
	case "commands":
		gray("mode    : no cluster (provider: none — commands only)")
	default:
		gray("cluster : kind %q", r.Cluster)
	}

	if e := r.Setup; e != nil {
		if len(e.Apply) > 0 {
			gray("apply :")
			printApplies(w, "      ", e.Apply)
		}
		if len(e.Helm) > 0 {
			gray("helm :")
			for _, h := range e.Helm {
				printHelm(w, "      ", h)
			}
		}
		if len(e.Wait) > 0 {
			gray("wait :")
			printWaits(w, "      ", e.Wait)
		}

		if len(e.Volumes) > 0 {
			var vs []string
			for _, name := range structured.SortedKeys(e.Volumes) {
				v := e.Volumes[name]
				s := name + " (" + v.Size
				if v.StorageClass != "" {
					s += ", " + v.StorageClass
				}
				vs = append(vs, s+")")
			}
			gray("volumes : %s", strings.Join(vs, ", "))
		}
		if len(e.Networks) > 0 {
			var ns []string
			for _, name := range structured.SortedKeys(e.Networks) {
				ns = append(ns, name+" ("+strings.Join(e.Networks[name], ", ")+")")
			}
			gray("networks : %s", strings.Join(ns, ", "))
		}
		printServicePlans(w, e.Services)
		printDataPlan(w, e.Data)
		printUIPlan(w, e.UI)
	}

	if len(r.Steps) > 0 {
		gray("steps :")
		printSteps(w, "      ", r.Steps)
	}

	if len(r.Imports) > 0 {
		gray("imports :")
		for _, imp := range r.Imports {
			where := "on " + imp.Cluster + ", shared with the other imports"
			switch imp.Runs {
			case "fresh":
				where = "on a fresh cluster, " + imp.Cluster
			case "context":
				where = "in the context " + imp.Context
			}
			if imp.Wait != "" {
				where += ", after " + imp.Wait
			}
			fmt.Fprintf(w, "      %s %s %s\n", term.HealthIcon("ready"), imp.Name, term.Gray("("+imp.Path+"; "+where+")"))
			printSteps(w, "          ", imp.Steps)
			for _, x := range imp.Checks {
				fmt.Fprintf(w, "          %s\n", term.Gray(fmt.Sprintf("• %s (after: %s, timeout: %s)", x.Name, x.After, x.Timeout)))
			}
		}
	}

	if len(r.Checks) > 0 {
		fmt.Fprintln(w)
		for _, x := range r.Checks {
			gray("%-40s after: %-12s timeout: %s", x.Name, x.After, x.Timeout)
			for _, c := range x.Checks {
				fmt.Fprintf(w, "        %s %s\n", term.Gray(c.Kind+" :"), c.Target)
			}
			if len(x.JigOnly) > 0 {
				fmt.Fprintf(w, "        %s %s\n", term.Gray("jig only :"), strings.Join(x.JigOnly, "; "))
			}
		}
	}

	if len(r.Guards) > 0 {
		fmt.Fprintln(w)
		gray("guards (at the end of the run):")
		for i, guard := range r.Guards {
			fmt.Fprintf(w, "      [%d] %s\n", i, guard)
		}
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, strings.Repeat("─", 60))

	if r.Summary.Aggregator {
		fmt.Fprintf(w, "%d import(s) valid\n", r.Summary.Imports)
	} else {
		fmt.Fprintf(w, "%d step(s), %d check(s) valid",
			r.Summary.Steps,
			r.Summary.Checks,
		)
		if r.Summary.Imports > 0 {
			fmt.Fprintf(w, ", %d import(s) valid", r.Summary.Imports)
		}
		fmt.Fprintln(w)
	}

	for _, warning := range r.Warnings {
		fmt.Fprintf(w, "\n%s  %s\n",
			term.Yellow("⚠"),
			warning.Message,
		)
	}

	return nil
}
