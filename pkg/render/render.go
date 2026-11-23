// Package render writes what a jig run does as files and a README: the
// manifests, the Helm installs and their values, and the commands that
// apply them, in the order a run takes them. Following the README by hand
// reproduces the run without jig.
//
// Nothing secret is written. A password the data services would generate is a
// ${JIG_PASSWORD_N} placeholder, and a value from an env file is ${KEY}:
// the README generates or loads them, and applies those files through
// envsubst.
package render

import (
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/fileio"
	"github.com/intentd/tools/resolver/env"
)

var readlocal = fileio.ReadLocal

// builder renders one declaration: an import has its own.
type builder struct {
	d *spec.Declaration
	// dir is the jig's directory, absolute: paths in it become $JIG_DIR/….
	dir string
	// eco is the data services' plan, with placeholder passwords; its connection
	// details are in vars.
	eco  *data.Plan
	vars env.Resolver
	// passwords are the placeholders the plan's passwords are.
	passwords []string
	place     placement
	needs     requirements
	// claimed are the named volumes' claims rendered, by namespace/name.
	claimed map[string]bool
}

// placement is where a declaration runs, as its parent's run places it.
type placement struct {
	// cluster is the kind cluster's name; "" is the declaration's own.
	cluster string
	// existing is set when the cluster is there already: the parent's, or
	// the one an earlier import created.
	existing bool
	// context runs it in this kubectl context: a cluster jig neither
	// creates nor loads images into.
	context string
	// eco is the data services it shares (the same passwords); nil is its own.
	eco *builder
	// installed is set when those data services are on this cluster already.
	installed bool
	// env is the parent's env, under the declaration's own.
	env map[string]string
}

// clusterName is the kind cluster the declaration runs on.
func (b *builder) clusterName() string {
	if b.place.cluster != "" {
		return b.place.cluster
	}
	return b.d.ClusterName(spec.BinaryName)
}

// kind reports whether it runs on a kind cluster jig creates or shares.
func (b *builder) kind() bool {
	return b.place.context == "" && b.d.Provider() == spec.ProviderKind
}

// Build renders d: the files and README that reproduce its run. It reads
// the files d declares, and writes nothing.
func Build(d *spec.Declaration) (*spec.Render, error) {
	if d.Empty() {
		return nil, spec.ErrDeclarationEmpty
	}
	out, _, err := build(d, placement{})
	return out, err
}

// build renders d, placed as its parent's run places it, and returns its
// builder for the imports after it.
func build(d *spec.Declaration, place placement) (*spec.Render, *builder, error) {
	dir, err := filepath.Abs(d.Dir)
	if err != nil {
		return nil, nil, err
	}
	b := &builder{d: d, dir: dir, place: place}
	if err := b.planData(); err != nil {
		return nil, nil, err
	}

	var phases []*phase
	for _, render := range []func() (*phase, error){
		b.cluster, b.images, b.dataPhase, b.deploy, b.setupPhase, b.stepsPhase, b.checksPhase, b.imports, b.ui,
	} {
		p, err := render()
		if err != nil {
			return nil, nil, err
		}
		if p != nil && !p.empty() {
			phases = append(phases, p)
		}
	}

	out := &spec.Render{}
	for _, p := range phases {
		out.Phases = append(out.Phases, spec.RenderPhase{Name: p.name, Files: p.files})
	}
	out.Files = append(out.Files, spec.RenderFile{Path: "README.md", Content: b.readme(phases)})
	return out, b, nil
}

// planData works out the data services' plan with placeholder passwords,
// or takes the shared one, and the env and contexts the deploys expand
// through, as a run does.
func (b *builder) planData() error {
	var declared *data.Spec
	if b.d != nil {
		declared = b.d.Data
	}
	if shared := b.place.eco; shared != nil && shared.eco != nil {
		b.eco, b.passwords = shared.eco, shared.passwords
	} else {
		p, err := data.New(declared, b.password)
		if err != nil {
			return fmt.Errorf("render data services: %w", err)
		}
		b.eco = p
	}
	contexts := spec.Contexts{spec.DataContext: b.eco.Context()}
	b.vars = contexts.Apply(spec.Check{}.ResolveEnv(b.env()))
	return nil
}

// env is the declaration's env over its parent's, as an import runs.
func (b *builder) env() map[string]string {
	return env.Vars(b.d.Env).Inherit(b.place.env)
}

// password is the next placeholder, in place of a generated password.
func (b *builder) password() string {
	name := "JIG_PASSWORD_" + strconv.Itoa(len(b.passwords)+1)
	b.passwords = append(b.passwords, name)
	return "${" + name + "}"
}
