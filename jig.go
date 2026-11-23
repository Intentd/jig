// Package jig declares a Kubernetes environment and the checks that prove it
// correct. A jig is one YAML file: the cluster and its images and
// dependencies (services, data services, charts), the steps that deploy and act on the workload
// (steps), the checks (expect), and what to run on failure and at the end.
//
// A run goes in order: everything that stands, the steps, the checks, the
// report. Checks run at the start, after a named step, or after the last
// one.
//
//	decl, err := jig.FromFile("jig.yaml")
//	errs := jig.Validate(decl)
//	result, err := jig.Run(ctx, decl, jig.Options{})
package jig

import (
	"context"
	"io"
	"text/template"

	"github.com/intentd/jig/pkg/check"
	"github.com/intentd/jig/pkg/check/report"
	"github.com/intentd/jig/pkg/plan"
	"github.com/intentd/jig/pkg/render"
	"github.com/intentd/jig/pkg/runner"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/jig/pkg/validate"
	"github.com/intentd/tools/fileio"
)

type (
	// Declaration is a jig: a jig.yaml.
	Declaration = spec.Declaration
	// Options configure a run.
	Options = runner.Options
	// Result is a run's result, as the report shows it.
	Result = check.Result
	// DownOptions configure Down.
	DownOptions = runner.DownOptions
	// LogsOptions configure Logs.
	LogsOptions = runner.LogsOptions
	// PsOptions configure Ps; Status is what it returns.
	PsOptions = runner.PsOptions
	Status    = runner.Status
)

const (
	BinaryName             = spec.BinaryName
	DefaultFileName        = spec.DefaultFileName
	DefaultDirectory       = spec.DefaultDirectory
	DefaultRenderDirectory = spec.DefaultRenderDirectory
)

// Discover returns every jig.yaml under root, sorted, as absolute paths,
// leaving out the ones that only import (a suite runs its imports, which
// discovery finds on their own) and those whose path matches a skip
// pattern.
func Discover(root string, skip []string) ([]string, error) {
	return fileio.DiscoverFiles(root, DefaultFileName, skip, spec.IsAggregator)
}

// Suite is a jig that imports paths in order, sharing one cluster, with
// wait between them (not before the first): what jig run ./... runs.
func Suite(name string, paths []string, wait string) *Declaration {
	return spec.Suite(name, paths, wait)
}

// FromFile reads and checks the jig at path: includes expanded,
// relative paths resolved from its directory. An error lists every problem.
func FromFile(path string) (*Declaration, error) {
	return validate.FromFile(path)
}

// Plan builds a structured plan from a declaration without executing it.
func Plan(d *Declaration) (plan.Result, error) {
	return plan.Build(d)
}

// WritePlan builds and writes a declaration's plan in the requested format.
// Supported formats are "text" and "json". An empty format defaults to "text".
func WritePlan(w io.Writer, d *Declaration, format string) error {
	return plan.Write(w, d, plan.Format(format))
}

// Render builds the artifacts needed to reproduce a Jig run.
func Render(d *spec.Declaration) (*spec.Render, error) {
	return render.Build(d)
}

// Validate returns every problem with s.
func Validate(d *Declaration) []error {
	return validate.Jig(d)
}

// ValidateWith is Validate for a caller that runs with its own template
// functions (Options.Functions): templates are checked against funcs.
func ValidateWith(d *Declaration, funcs template.FuncMap) []error {
	return validate.JigWith(d, funcs)
}

// Run runs d: the cluster, its services and data services, the steps in
// order with the checks after each, the imports, teardown, and the
// report. The error is set when the run could not complete or an
// check failed.
func Run(ctx context.Context, d *Declaration, o Options) (*Result, error) {
	return runner.Run(ctx, d, o)
}

// Up stands d up and leaves it: the run up to the checks,
// recorded for Down. o.Up is set.
func Up(ctx context.Context, d *Declaration, o Options) error {
	o.Up = true
	_, err := Run(ctx, d, o)
	return err
}

// Standing is the record of d when it is up, "" when it is not.
func Standing(d *Declaration) string {
	return runner.Standing(d)
}

// Recorded is the record of d, up or down with its cluster kept; "" when
// there is none.
func Recorded(d *Declaration) string {
	return runner.Recorded(d)
}

// Down tears down what the record at path stood up, and removes it.
func Down(ctx context.Context, path string, o DownOptions) error {
	return runner.Down(ctx, path, o)
}

// Ps is the status of what d stood up: its record, and its services,
// data services, volumes and UI in the cluster.
func Ps(ctx context.Context, d *Declaration, o PsOptions) (*Status, error) {
	return runner.Ps(ctx, d, o)
}

// Logs prints the logs of what d stood up: its images' pods and its
// data services' instances, found by the labels jig stamps.
func Logs(ctx context.Context, d *Declaration, o LogsOptions) error {
	return runner.Logs(ctx, d, o)
}

// Report writes the result to the configured report file.
// The output format is determined by the file extension: JSON for .json,
// JUnit XML for .xml, Markdown otherwise.
func Report(ctx context.Context, file string, result check.Result) error {
	return report.Write(ctx, file, &result)
}
