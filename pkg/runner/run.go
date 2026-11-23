// Package runner runs a jig: it provides the cluster, loads the images,
// applies the charts and manifests, runs the steps in order with the
// checks that follow each, runs the imports, tears down what it did,
// and writes the report.
package runner

import (
	"context"
	"errors"
	"fmt"
	"k8s.io/apimachinery/pkg/types"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"github.com/intentd/jig/pkg/check"
	"github.com/intentd/jig/pkg/check/report"
	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/post"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/jig/pkg/ui"
	"github.com/intentd/jig/pkg/validate"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/term"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

var (
	startSpinner = term.StartSpinner
	successMark  = term.SuccessMark
	failureMark  = term.FailureMark
)

// Options configure a run.
type Options struct {
	// Context runs against this kubectl context instead of creating a cluster.
	Context string
	// UseCurrent runs against the current context instead of creating a cluster.
	UseCurrent bool
	// KeepCluster (--keep=cluster) keeps a cluster the run creates; what the
	// run did is still torn down.
	KeepCluster bool
	// Keep (--keep) leaves everything as the run left it: no teardown, the
	// cluster kept.
	Keep bool
	// Up stands it all up and leaves it (jig up): the run up to
	// the checks, everything kept and recorded for jig down (RecordPath).
	// No checks, no imports. In the foreground it then holds the forwards
	// until interrupted, and takes it down keeping the cluster; Detach
	// returns once it is up.
	Up     bool
	Detach bool

	// Workers and KindVersion shape a cluster the run creates; KindBinDir is
	// where the kind binary is kept ("" is kind's default).
	Workers     int
	KindVersion string
	KindBinDir  string
	// DefaultClusterName names the cluster when the test names none; "" is
	// "jig".
	DefaultClusterName string

	// Services narrows services, by name or image; with none
	// declared, it is the images to load.
	Services []string
	// Parallel is how many images build at once; 0 is the default
	// (min(4, CPUs/2)) and 1 builds them one after another.
	Parallel int
	// DataChart is the data-services chart to install the data services
	// with: an oci:// reference or a local directory, for chart work.
	// Empty is the chart jig pins.
	DataChart string
	// Functions are the template functions checks start from; nil is
	// KEL's. The jig's functions are added to them.
	Functions template.FuncMap
	// Env is a parent's env, inherited as defaults by an import.
	Env         map[string]string
	MaxFailures int
	// DryRun sends every write to the cluster as a server dry run.
	DryRun bool

	// ReportFile writes the report there too: JSON for .json, else Markdown.
	ReportFile string
	// Caller names who ran the test in the report ("jig" by default).
	Caller string
	// Command and SpecPath are shown in the report.
	Command, SpecPath string
	// FieldManager owns what the run applies server-side; "" is "jig".
	FieldManager string

	// Load reads an import; nil is check.FromFile. A caller whose imports are
	// its own format maps them here.
	Load func(path string) (*spec.Declaration, error)

	// shared marks an import on its parent's cluster: what its steps with
	// keep did is added to parentUndos, for the parent to undo after its
	// last import.
	// suppressReport leaves the report to the parent.
	shared         bool
	parentUndos    *[]post.Undo
	suppressReport bool
	// suiteData is the data services the imports on a shared cluster
	// share: one plan, installed once per cluster.
	suiteData *suiteData
	// again is the record of what is up, when jig up runs on it again: it
	// updates what stands instead of starting over. kept is the record of
	// one jig down tore down, keeping its cluster: jig up uses that cluster.
	again, kept *Record
}

// runner is one run's state.
type runner struct {
	spec  *spec.Declaration
	o     Options
	undos []post.Undo

	// claimed are the named volumes' claims made.
	claimed map[types.NamespacedName]bool
	// networked are the network policies applied.
	networked map[types.NamespacedName]bool
	// upRecorded is set once jig up wrote its record.
	upRecorded bool
	// uiOn is set once the UI is installed; uiSeen is what it got.
	uiOn   bool
	uiSeen ui.Seen

	// The dataPlan's plan, and what the resolvers read from it.
	dataPlan *data.Plan
	// marks stand for the passwords up again, until restorePasswords.
	marks        *data.Marks
	planner      *data.Session
	contexts     spec.Contexts
	templateData map[string]any

	needsCluster bool
	cs           kubernetes.Interface
	cfg          *rest.Config
	dyn          dynamic.Interface
	mapper       apimeta.RESTMapper
}

// suiteData is the data services a suite's imports share on a shared
// cluster: the declaration it was planned from, the plan (one set of
// passwords), and the contexts it is installed on.
type suiteData struct {
	planner     *data.Session
	installedOn map[string]bool
}

// Run runs s and returns its result. The error is set when the run could
// not complete or a check failed.
func Run(ctx context.Context, s *spec.Declaration, o Options) (*check.Result, error) {
	if o.Load == nil {
		o.Load = validate.FromFile
	}
	if o.DefaultClusterName == "" {
		o.DefaultClusterName = spec.BinaryName
	}
	if o.FieldManager == "" {
		o.FieldManager = spec.BinaryName
	}
	if o.Keep {
		o.KeepCluster = true
	}
	if len(o.Env) > 0 {
		c := *s
		c.Env = s.Env.Inherit(o.Env)
		s = &c
	}
	if o.Up {
		o.Keep, o.KeepCluster = true, true
		if path := Recorded(s); path != "" {
			rec, err := ReadRecord(path)
			if err != nil {
				return nil, err
			}
			switch {
			case !rec.Down:
				// Up: updated where it stands, nothing recreated.
				o.again, o.Context, o.UseCurrent = rec, rec.Context, false
			case rec.Cluster != "" && cluster.KindExists(ctx, rec.Cluster):
				// Down with its cluster kept: stood up on it again.
				o.kept, o.Context, o.UseCurrent = rec, rec.Context, false
			}
		}
	}
	r := &runner{spec: s, o: o}
	if o.Up {
		return nil, r.up(ctx)
	}
	return r.run(ctx)
}

// header says what runs.
func (r *runner) header() {
	if s := r.spec; s.Description != "" {
		fmt.Printf("\nRunning %s — %s\n\n", s.Name, s.Description)
	} else {
		fmt.Printf("\nRunning %s\n\n", s.Name)
	}
}

// setup plans the data services and works out what the run needs: a cluster,
// and whether it owns it. A server dry run is switched on here; the caller
// switches it off.
func (r *runner) setup() (ownsCluster bool, err error) {
	s, o := r.spec, r.o
	// Before any cluster or build: else a missing ${NAME} stops the run
	// part way, with services deployed.
	if err := validate.ServicesEnv(r.vars(), s, o.Services); err != nil {
		return false, err
	}
	if err := r.planData(); err != nil {
		return false, fmt.Errorf("data services: %w", err)
	}
	r.needsCluster = s.RequiresCluster()
	ownsCluster = o.Context == "" && !o.UseCurrent
	if o.DryRun {
		switch {
		case !r.needsCluster:
			return false, fmt.Errorf("--dry-run=server sends writes to a cluster, but this test runs without one (cluster.provider: none)")
		case ownsCluster:
			return false, fmt.Errorf("--dry-run=server needs an existing cluster: use --use-current or --context")
		}
		kubectl.SetDryRun(true)
		fmt.Println("→ Dry run (server): writes are checked by the API server, not applied; commands and assertions are skipped")
	}
	return ownsCluster, nil
}

// provideCluster creates the cluster, or selects the context, and reports
// whether jig created it: jig down --clean deletes only a cluster jig
// created, not one it reused.
func (r *runner) provideCluster(ctx context.Context, ownsCluster bool) (created bool, err error) {
	created = ownsCluster && !(r.spec.Reuse() && cluster.KindExists(ctx, r.clusterName()))
	if err := r.ensureCluster(ctx); err != nil {
		return created, fmt.Errorf("cluster: %w", err)
	}
	return created, nil
}

// install connects to the cluster and puts the workload's world in it: the
// tools the run needs, the images (built and loaded first: slow, and
// independent of the rest), the data services, then the images' deployments,
// after the Secrets they read.
func (r *runner) install(ctx context.Context) error {
	if err := r.buildClient(); err != nil {
		return fmt.Errorf("kubernetes client: %w", err)
	}
	if err := r.restorePasswords(ctx); err != nil {
		return fmt.Errorf("data services: %w", err)
	}
	if err := ensureTools(r.spec); err != nil {
		return err
	}
	if err := r.loadImages(ctx); err != nil {
		return err
	}
	if err := r.installData(ctx); err != nil {
		return err
	}
	return r.deployServices(ctx)
}

// standUp applies the top-level apply, helm and wait, and the UI.
func (r *runner) standUp(ctx context.Context) (at string, err error) {
	s := r.spec
	if err := ensureTools(s); err != nil {
		return setupPhase, err
	}
	if r.needsCluster && !r.o.DryRun {
		fmt.Println("→ Ensuring dependencies...")
		if err := cluster.EnsureDependencies(); err != nil {
			return setupPhase, fmt.Errorf("dependencies: %w", err)
		}
		if err := r.provision(ctx, "setup", s.Provision); err != nil {
			return setupPhase, err
		}
	}
	if err := r.startUI(ctx); err != nil {
		return setupPhase, err
	}
	return "", nil
}

// steps runs the steps in order. check runs the checks after the
// start, after each named step and after the steps; it reports whether
// the run stops there. nil checks nothing: jig up.
func (r *runner) steps(ctx context.Context, check func(spec.After) bool) (at string, err error) {
	if check == nil {
		check = func(spec.After) bool { return false }
	}
	if check(spec.AfterStart) {
		return "", nil
	}
	for i, st := range r.spec.Steps {
		if r.needsCluster || len(st.Commands) > 0 {
			if err := r.step(ctx, i, st); err != nil {
				return stepLabel(i, st), err
			}
			r.rescopeUI(ctx)
		}
		if st.Name != "" && check(spec.After(st.Name)) {
			return "", nil
		}
	}
	check(spec.AfterSteps)
	return "", nil
}

// groups are the declaration's checks by when they run.
func (r *runner) groups() map[spec.After]spec.Checks {
	groups := map[spec.After]spec.Checks{}
	for _, e := range r.spec.Checks {
		after := e.After
		if after == "" {
			after = spec.AfterSteps
		}
		groups[after] = append(groups[after], e)
	}
	return groups
}

// run is jig run: the cluster, the install, the charts and manifests, the steps
// with the checks after each, the guards, the imports, finally, teardown,
// and the report.
func (r *runner) run(ctx context.Context) (*check.Result, error) {
	s, o := r.spec, r.o
	start := time.Now()
	r.header()
	ownsCluster, err := r.setup()
	if o.DryRun {
		defer kubectl.SetDryRun(false)
	}
	if err != nil {
		return nil, err
	}
	deleteCluster := ownsCluster && !o.KeepCluster && r.needsCluster

	clusterDeleted := false
	if r.needsCluster {
		gone := ""
		if deleteCluster {
			gone = "kind-" + r.clusterName()
		}
		if restore := preserveKubectlContext(ctx, gone); restore != nil {
			// A kept cluster is there to be looked at: the context stays on
			// it. An import always gives its parent's context back.
			defer func() {
				if o.KeepCluster && !o.suppressReport {
					fmt.Printf("\n→ kubectl context left on %q, the kept cluster\n", r.effectiveContext(context.Background()))
					return
				}
				restore()
			}()
		}
		// What the run did is undone unless the cluster goes with it, or
		// everything is kept.
		if !o.Keep && !deleteCluster {
			defer func() { post.Teardown(context.Background(), r.undos) }()
		}
		if deleteCluster {
			defer func() {
				if !clusterDeleted {
					fmt.Printf("\n→ Deleting cluster '%s' (run stopped early)...\n", r.clusterName())
					if err := r.deleteCluster(ctx); err != nil {
						fmt.Printf("  ! Could not delete cluster: %v\n", err)
					}
				}
			}()
		}
		if _, err := r.provideCluster(ctx, ownsCluster); err != nil {
			return nil, err
		}
		if err := r.install(ctx); err != nil {
			return nil, err
		}
	}

	finallyRan := false
	runFinally := func() []string {
		if finallyRan || s.Finally == nil || kubectl.DryRun() {
			return nil
		}
		finallyRan = true
		return check.SuitePost(ctx, "finally", &s.Finally.SideEffects, r.postOptions())
	}
	defer runFinally()

	aggregator := len(s.Steps) == 0 && len(s.Checks) == 0 && len(s.Imports) > 0
	exp := check.NewRunner(check.Options{
		WorkDir: s.Dir, MaxFailures: o.MaxFailures,
		CS: r.cs, Cfg: r.cfg, Dynamic: r.dyn, Mapper: r.mapper,
		Env: s.Env, Functions: o.Functions, SpecFunctions: s.Functions.Functions(),
		OnFailure: s.OnFailure, Data: s.WhenData,
		Contexts: r.contexts, TemplateData: r.templateData,
	})

	newResult := func() *check.Result {
		return &check.Result{
			Caller:    o.Caller,
			Name:      s.Name,
			Cases:     exp.Cases(),
			StartedAt: start,
			Elapsed:   time.Since(start),
			Command:   o.Command,
			Planned:   len(s.Checks),
			SpecPath:  o.SpecPath,
			Context:   o.Context,
			Cluster:   r.clusterName(),
		}
	}

	// Setting it up or a step failed: the report still says where and
	// why, with the checks that ran before it.
	at, err := r.standUp(ctx)
	if err == nil {
		groups := r.groups()
		at, err = r.steps(ctx, func(a spec.After) bool { return exp.Run(ctx, groups[a]) })
	}
	// Guards look at the whole run, after the steps, failed or not: what
	// went wrong that no check asked about.
	r.runGuards(ctx, exp, start)
	if err != nil {
		result := newResult()
		result.SetupFailure = &check.SetupFailure{At: at, Err: err.Error()}
		result.Warnings = r.suiteOnFailure(ctx, aggregator)
		result.Warnings = append(result.Warnings, runFinally()...)
		if !o.suppressReport {
			if werr := report.Write(ctx, o.ReportFile, result); werr != nil {
				err = errors.Join(err, fmt.Errorf("writing report: %w", werr))
			}
		}
		return result, err
	}

	result := newResult()
	failures := exp.Failures()
	stopped, stopReason := exp.Stopped()
	if stopped != nil {
		result.StoppedAfter, result.StopReason = failures, stopReason
		fmt.Printf("\n  ! stopped after %d failure(s) (%s): %d of %d checks run\n",
			failures, stopReason, result.Total(), result.Planned)
	}
	if !aggregator {
		r.printReport(result)
	}
	if !result.AllPassed() {
		result.Warnings = r.suiteOnFailure(ctx, aggregator)
	}

	var runErr error
	switch {
	case stopped != nil:
		runErr = fmt.Errorf("%d of %d checks failed (%d of %d run): %w",
			result.Failed(), result.Total(), result.Total(), result.Planned, stopped)
	case !result.AllPassed():
		runErr = fmt.Errorf("%d of %d checks failed", result.Failed(), result.Total())
	}

	if n := len(s.Imports); n > 0 {
		fmt.Printf("\n─── Running %d import(s) ───\n", n)
		result.Imports = r.runImports(ctx, aggregator)
		if err := result.Imports.PrintImportSummary(s.Name); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}

	result.Warnings = append(result.Warnings, runFinally()...)

	if deleteCluster {
		clusterDeleted = true
		fmt.Printf("\n→ Deleting cluster '%s'...\n", r.clusterName())
		if err := r.deleteCluster(ctx); err != nil {
			fmt.Printf("  ! Could not delete cluster: %v\n", err)
			runErr = errors.Join(runErr, fmt.Errorf("deleting cluster: %w", err))
		} else {
			fmt.Printf("  %s Cluster deleted\n", successMark())
		}
	}
	switch {
	case o.Keep:
		fmt.Println("\n→ Keeping everything (--keep)")
		r.uiSummary()
	case o.KeepCluster && ownsCluster && r.needsCluster:
		fmt.Println("\n→ Keeping cluster (--keep=cluster)")
	}

	if !o.suppressReport {
		if err := report.Write(ctx, o.ReportFile, result); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("writing report: %w", err))
		}
	}
	return result, runErr
}

// postOptions are what the jig's onFailure and finally run with.
func (r *runner) postOptions() check.SuitePostOptions {
	return check.SuitePostOptions{
		Env: r.spec.Env, WorkDir: r.spec.Dir, CS: r.cs, Cfg: r.cfg,
		Functions: r.o.Functions, SpecFunctions: r.spec.Functions.Functions(),
		Contexts: r.contexts, TemplateData: r.templateData,
	}
}

// suiteOnFailure runs the jig's onFailure once: not for an aggregator,
// whose imports run their own, nor under a server dry run.
func (r *runner) suiteOnFailure(ctx context.Context, aggregator bool) []string {
	if aggregator || kubectl.DryRun() || r.spec.OnFailure == nil {
		return nil
	}
	return check.SuitePost(ctx, "onFailure", &r.spec.OnFailure.SideEffects, r.postOptions())
}

// abs resolves path against the jig's directory; a URL stays as it is.
func (r *runner) abs(path string) string {
	if path == "" || filepath.IsAbs(path) || strings.Contains(path, "://") {
		return path
	}
	// Absolute, so a local chart still reads as one (a relative test
	// directory would make ./chart into dir/chart, which Helm takes for a
	// repository chart).
	if abs, err := filepath.Abs(filepath.Join(r.spec.Dir, path)); err == nil {
		return abs
	}
	return filepath.Join(r.spec.Dir, path)
}
