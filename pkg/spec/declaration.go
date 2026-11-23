// Package spec is the jig document: the services, helm/apply,
// steps, the checks and what runs on failure and at the end, as a
// jig.yaml declares them, with FromFile to read one and Validate to check it.
package spec

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/kel/core"
	"github.com/intentd/tools/assert"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/resolver"
	"github.com/intentd/tools/resolver/env"
	"github.com/intentd/tools/schemagen"
	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"
)

// Declaration is a jig: a jig.yaml. It has no apiVersion or kind; the keys are
// the document.
type Declaration struct {
	// Name is the jig's name, shown in the report.
	Name string `yaml:"name"`
	// Description says what the test checks; shown in the report.
	Description string `yaml:"description,omitempty"`

	// Env are variables for the run: ${NAME} in values expands to them, then
	// to the process environment.
	Env env.Vars `yaml:"env,omitempty" env:"-"`
	// Functions are named template expressions, callable from every template.
	Functions Functions `yaml:"functions,omitempty"`

	// Cluster controls which cluster to use and how it is provisioned.
	Cluster Cluster `yaml:"cluster,omitempty"`

	// Services are the jig's services, keyed by name: each an image to
	// pull, or build and load into the cluster (kind), and deploy when it
	// declares deploy. See cluster.Services.
	//
	// Manifests that reference a loaded image must set imagePullPolicy to
	// IfNotPresent or Never. A manifest with imagePullPolicy: Always ignores
	// the loaded image and pulls from the registry instead.
	//
	// The CLI flag --services narrows them, by name or image reference; it
	// cannot add a service the jig does not declare. When there are none,
	// the flag's values are image references to load — the CI case, where
	// the just-built image is the point.
	Services cluster.Services `yaml:"services,omitempty"`

	// Data is the data services (data:) the workload uses (Postgres,
	// MariaDB, RabbitMQ, Redis, Kafka) and the Secrets with their connection
	// details, installed after the images and before apply, helm and wait.
	Data *data.Spec `yaml:"data,omitempty"`

	// UI is a web UI on the cluster, scoped to the namespaces it may see.
	UI *UI `yaml:"ui,omitempty"`

	// Volumes are the named volumes services mount (volumes:), as
	// Docker Compose's top-level volumes: each a PersistentVolumeClaim in
	// the namespace of the image that mounts it, kept by jig down unless
	// --volumes.
	Volumes map[string]NamedVolume `yaml:"volumes,omitempty"`

	// Networks are the networks services join (services.<name>.networks),
	// as Docker Compose's top-level networks: services reach each other only
	// on a network they share. Once a service names one, those that name
	// none are on DefaultNetwork. None at all: every service reaches every
	// other, as Kubernetes has it.
	Networks map[string]Network `yaml:"networks,omitempty"`

	Provision `yaml:",inline"`
	// Steps are the steps (steps:), run in order once everything is up.
	Steps Steps `yaml:"steps,omitempty"`
	// Checks are the checks (checks:), each run at the start, after a named
	// step, or after the last step.
	Checks Checks `yaml:"checks,omitempty"`

	// OnFailure runs once when the run fails; Stop there ends the run at the
	// first failing check that doesn't set its own.
	OnFailure *OnFailure `yaml:"onFailure,omitempty"`
	// Finally runs once at the end of every run.
	Finally *Finally `yaml:"finally,omitempty"`

	// Imports are other jigs run after this one.
	Imports []Import `yaml:"imports,omitempty"`

	// Guards are checks on the whole run, made at its end and reported
	// like checks: no Warning events, no restarts, no errors in logs.
	Guards []Guard `yaml:"guards,omitempty"`

	// Dir is the directory the file was read from: relative paths resolve
	// against it. Set by FromFile.
	Dir string `yaml:"-"`
	// WhenData is what checks' when:/or: conditions read, such as the
	// object under test. Set by the caller, not read from the file.
	WhenData map[string]any `yaml:"-"`
}

// IsAggregator reports whether the jig at path only imports: it has imports
// and no steps and no checks. A suite is an aggregator: it
// lends its cluster to the jigs it imports rather than running anything
// itself.
//
// It reads the file, so it returns false when the file cannot be read or has
// a shape problem. The caller that runs the import reports the error; this
// is a query about a jig that is expected to be readable, not a validator.
func IsAggregator(path string) bool {
	d, err := Read(path)
	if err != nil {
		return false // run reports it
	}
	return d.IsAggregator()
}

// IsAggregator reports whether d only imports: imports present, and no
// steps and no checks. An aggregator is a suite — it lends its
// cluster to the jigs it imports rather than running anything itself.
func (d *Declaration) IsAggregator() bool {
	return len(d.Imports) > 0 && len(d.Steps) == 0 && len(d.Checks) == 0
}

// Functions are named template expressions.
type Functions struct {
	Definitions []Function `yaml:"definitions,omitempty"`
}

// Functions returns the definitions as the template resolver calls them.
func (f Functions) Functions() []resolver.Function {
	out := make([]resolver.Function, 0, len(f.Definitions))
	for _, d := range f.Definitions {
		out = append(out, resolver.Function{Name: d.Name, Expression: d.Expression})
	}
	return out
}

// Function is one named expression: {{ name }} in any template evaluates it.
type Function struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
	Expression  string `yaml:"expression"`
}

// Steps are steps, run in order.
type Steps []Step

// Step is one step: exactly one action, then its waits and restarts.
type Step struct {
	// Name is how checks refer to the step (after: <name>).
	Name string `yaml:"name,omitempty"`

	// Apply server-side applies manifests, in order: a path, a list of
	// paths, or entries with their own waits.
	Apply ApplyEntries `yaml:"apply,omitempty"`
	// Helm runs helm upgrade --install: a first run installs, a later one
	// upgrades.
	Helm *HelmInstall `yaml:"helm,omitempty"`
	// Delete deletes what manifests declare: a path or a list of paths. It
	// doesn't wait for finalizers; the checks after the step wait for
	// what the deletion brings about.
	Delete Paths `yaml:"delete,omitempty"`
	// Commands run in order; a non-zero exit fails the step.
	Commands Commands `yaml:"commands,omitempty"`

	// Wait waits for resources after the action.
	Wait Waits `yaml:"wait,omitempty"`
	// Restart rolls out workloads after the action and waits for the
	// rollout: for a workload reading a ConfigMap or Secret the step changed,
	// which neither apply nor helm upgrade restarts.
	Restart Restarts `yaml:"restart,omitempty"`

	// Keep leaves what the step applied, and the Helm release it installed,
	// for the imports after this test when it runs as an import on its
	// parent's cluster: later imports upgrade the release, and the parent
	// removes it all after its last import. Run on its own, the test tears
	// the step down as usual. Default false: an import undoes everything it
	// did.
	Keep bool `yaml:"keep,omitempty"`
}

// Restarts are workloads to roll out.
type Restarts []Restart

// Paths are manifest paths: written as one path or a list.
type Paths []string

// UnmarshalYAML accepts one path as well as a list.
func (p *Paths) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		*p = Paths{value.Value}
		return nil
	}
	raw, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	var list []string
	if err := strictUnmarshal(raw, &list); err != nil {
		return err
	}
	*p = list
	return nil
}

// JSONSchemaExtend accepts one path beside the list, as UnmarshalYAML does.
func (Paths) JSONSchemaExtend(s *jsonschema.Schema) {
	schemagen.Accept(s, schemagen.Str("Path to a manifest"))
}

// Restart is a workload to roll out.
type Restart struct {
	// Kind is Deployment, StatefulSet or DaemonSet.
	Kind string `yaml:"kind"`
	Name string `yaml:"name"`
	// Namespace defaults to "default".
	Namespace string `yaml:"namespace,omitempty"`
}

// Where a check runs, besides after a named step.
const (
	// AfterStart (after: start) runs once everything is up, before
	// any step.
	AfterStart After = "start"
	// AfterSteps (after: steps) runs once every step has run: the default.
	AfterSteps After = "steps"
)

// actions are the step's set actions, by key.
func (s Step) actions() []string {
	var set []string
	if len(s.Apply) > 0 {
		set = append(set, "apply")
	}
	if s.Helm != nil {
		set = append(set, "helm")
	}
	if len(s.Delete) > 0 {
		set = append(set, "delete")
	}
	if len(s.Commands) > 0 {
		set = append(set, "commands")
	}
	return set
}

// Read parses the jig at path, strictly, with its includes expanded and
// its directory recorded for relative paths. It does not validate: FromFile
// adds the shape checks, and the check package the whole check.
func Read(path string) (*Declaration, error) {
	data, err := readLocal(path)
	if err != nil {
		return nil, err
	}
	var s Declaration
	if err := strictUnmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.Dir = filepath.Dir(path)
	if err := s.ExpandIncludes(s.Dir); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := s.ExpandForEach(s.Functions.Functions()); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := s.Steps.ExpandIncludes(s.Dir); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.Checks, err = s.Checks.ExpandIncludes(s.Dir); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := s.OnFailure.expandIncludes(s.Dir); err != nil {
		return nil, fmt.Errorf("%s: onFailure: %w", path, err)
	}
	if err := s.Finally.expandIncludes(s.Dir); err != nil {
		return nil, fmt.Errorf("%s: finally: %w", path, err)
	}
	return &s, nil
}

// FromFile reads the jig at path and checks its shape (Validate). An
// error lists every problem.
func FromFile(path string) (*Declaration, error) {
	s, err := Read(path)
	if err != nil {
		return nil, err
	}
	if problems := Validate(s); len(problems) > 0 {
		return nil, Problems(path, problems)
	}
	return s, nil
}

// Problems is the error for a test's problems: one per line, under its path.
func Problems(path string, problems []error) error {
	return fmt.Errorf("%s: %w", path, joinErrors(problems))
}

// Captures returns the names capture: saves values under, anywhere in d.
func (d *Declaration) Captures() map[string]bool {
	out := map[string]bool{}

	if d.Empty() {
		return out
	}

	add := func(assertions assert.JSONAssertions) {
		for _, assertion := range assertions {
			if assertion.Capture != "" {
				out[assertion.Capture] = true
			}
		}
	}

	for _, check := range d.Checks {
		for _, command := range check.Commands {
			add(command.JSON)
		}

		if check.Kubectl != nil {
			for _, get := range check.Kubectl.Get {
				add(get.JSON)
			}
		}
	}

	return out
}

var (
	ErrDeclarationEmpty  = errors.New("declaration is empty")
	ErrsDeclarationEmpty = []error{ErrDeclarationEmpty}
)

// Empty reports whether the declaration is nil.
func (d *Declaration) Empty() bool {
	return d == nil
}

// Validate orchestrates declaration validation.
// A nil declaration is the only case handled directly here.
func Validate(d *Declaration) []error {
	if d.Empty() {
		return ErrsDeclarationEmpty
	}

	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}

	// Run each validation independently.
	validateSetup(d, add)
	steps := validateSteps(d, add)
	validateChecks(d, steps, add)
	validateImports(d, add)

	return errs
}

// addError collects validation errors.
type addError func(format string, args ...any)

// validateSetup checks the top-level settings: the cluster, the UI.
func validateSetup(d *Declaration, add addError) {
	if d == nil {
		return
	}

	if p := d.Cluster.Provider; p != "" && !p.IsValid() {
		add("cluster.provider %q: one of %v", p, ValidClusterProviders())
	}
	d.UI.validate(add)
}

// validateSteps checks steps and returns their names
// so check validation can verify its dependencies.
func validateSteps(d *Declaration, add addError) map[string]bool {
	steps := map[string]bool{}

	for i, st := range d.Steps {
		at := fmt.Sprintf("steps[%d]", i)

		if st.Name != "" {
			at = fmt.Sprintf("steps[%d] (%s)", i, st.Name)

			if st.Name == string(AfterStart) || st.Name == string(AfterSteps) {
				add("%s: %q is reserved for after:", at, st.Name)
			}

			if steps[st.Name] {
				add("%s: the name is used by an earlier step", at)
			}

			steps[st.Name] = true
		}

		// Every step must contain exactly one action.
		switch acts := st.actions(); len(acts) {
		case 0:
			add("%s: set one of apply, helm, delete or commands", at)
		case 1:
			// Exactly one action is valid.
		default:
			add("%s: one action per step, got %v", at, acts)
		}

		// Validate Helm configuration when present.
		if st.Helm != nil {
			if err := st.Helm.Validate(); err != nil {
				add("%s.helm: %v", at, err)
			}
		}

		// Keep requires apply or helm to preserve resources.
		if st.Keep && len(st.Apply) == 0 && st.Helm == nil {
			add("%s: keep leaves what apply or helm did for later imports; this step has neither", at)
		}

		// Validate restart targets.
		for j, r := range st.Restart {
			switch r.Kind {
			case "Deployment", "StatefulSet", "DaemonSet":
			default:
				add("%s.restart[%d]: kind %q: Deployment, StatefulSet or DaemonSet", at, j, r.Kind)
			}

			if r.Name == "" {
				add("%s.restart[%d]: name is required", at, j)
			}
		}
	}

	return steps
}

// validateChecks checks check names, dependencies and durations.
func validateChecks(d *Declaration, steps map[string]bool, add addError) {
	names := map[string]bool{}

	for i, e := range d.Checks {
		at := fmt.Sprintf("checks[%d]", i)

		// Check names are required and must be unique.
		if e.Name == "" {
			add("%s: name is required", at)
		} else {
			at = fmt.Sprintf("checks[%d] (%s)", i, e.Name)

			if names[e.Name] {
				add("%s: the name is used by an earlier check", at)
			}

			names[e.Name] = true
		}

		// Checks can run at the start, after the steps,
		// or a specifically named step.
		switch a := string(e.After); {
		case a == "",
			a == string(AfterStart),
			a == string(AfterSteps),
			steps[a]:
		default:
			add("%s: after %q: start, steps or the name of a step", at, a)
		}

		// Validate check timeout and wait durations.
		for field, duration := range map[string]string{
			"timeout": e.Timeout,
			"wait":    e.Wait,
		} {
			if duration == "" {
				continue
			}

			if _, err := core.ParseTimeDuration(duration); err != nil {
				add("%s: %s %q is not a duration: %v", at, field, duration, err)
			}
		}
	}
}

// validateImports checks import paths, cluster configuration and wait durations.
func validateImports(d *Declaration, add addError) {
	for i, imp := range d.Imports {
		if imp.Path == "" {
			add("imports[%d]: path is required", i)
		}

		if imp.FreshCluster && imp.Context != "" {
			add("imports[%d]: set freshCluster or context, not both", i)
		}

		if imp.Wait != "" {
			if _, err := core.ParseTimeDuration(imp.Wait); err != nil {
				add("imports[%d]: wait %q is not a duration: %v", i, imp.Wait, err)
			}
		}
	}
}

// joinErrors joins problems one per line.
func joinErrors(problems []error) error {
	msg := ""
	for i, p := range problems {
		if i > 0 {
			msg += "\n"
		}
		msg += "  - " + p.Error()
	}
	return fmt.Errorf("invalid jig:\n%s", msg)
}
