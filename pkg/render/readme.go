package render

import (
	"fmt"
	"sort"
	"strings"

	"github.com/intentd/jig/pkg/spec"
)

// readme is the README: what is needed, the setup, then each phase's steps
// in the order a run takes them, its paths under the phases' folders.
func (b *builder) readme(phases []*phase) []byte {
	var w strings.Builder
	name := b.d.Name
	if name == "" {
		name = spec.BinaryName
	}
	fmt.Fprintf(&w, "# %s\n\n", name)
	if b.d.Description != "" {
		fmt.Fprintf(&w, "%s\n\n", strings.TrimSpace(b.d.Description))
	}
	w.WriteString("Rendered by `jig render`: the files and commands that reproduce this jig's run by hand, in the order a run takes them. Run the commands from this folder.\n\n")

	// The steps first: Setup sets only what they use.
	var body strings.Builder
	b.steps(&body, phases)

	b.requirements(&w)
	b.setup(&w, strings.Contains(body.String(), "$JIG_DIR"))
	w.WriteString(body.String())

	w.WriteString("## Notes\n\n")
	w.WriteString("- Nothing secret is written: passwords and env-file values are placeholders the setup fills in.\n")
	w.WriteString("- The manifests are copied as declared; review them before applying.\n")
	w.WriteString("- Rendering creates and changes nothing in a cluster.\n")
	return []byte(w.String())
}

// steps writes each phase's steps, its paths under the phases' folders.
func (b *builder) steps(w *strings.Builder, phases []*phase) {
	for i, p := range phases {
		dir := spec.PhaseDir(i, p.name)
		fmt.Fprintf(w, "## %d. %s\n\n", i+1, p.title)
		for _, s := range p.steps {
			fmt.Fprintf(w, "### %s\n\n", s.title)
			if s.info != "" {
				fmt.Fprintf(w, "%s\n\n", strings.TrimSpace(s.info))
			}
			if s.commands != nil {
				if cmds := s.commands(dir); len(cmds) > 0 {
					w.WriteString("```sh\n")
					for _, c := range cmds {
						w.WriteString(c)
						w.WriteString("\n")
					}
					w.WriteString("```\n\n")
				}
			}
			if s.detail != "" {
				w.WriteString("As declared:\n\n```yaml\n")
				w.WriteString(strings.TrimRight(s.detail, "\n"))
				w.WriteString("\n```\n\n")
			}
			// A command names its files already: links only for a step
			// without one (an import's README).
			if len(s.links) > 0 && s.commands == nil {
				for _, l := range s.links {
					f := join(dir, l)
					fmt.Fprintf(w, "- [%s](./%s)\n", f, f)
				}
				w.WriteString("\n")
			}
		}
	}

}

// requirements lists the tools the commands use.
func (b *builder) requirements(w *strings.Builder) {
	n := b.needs
	if n == (requirements{}) {
		return
	}
	w.WriteString("## Requirements\n\n")
	if n.kind {
		w.WriteString("- A cluster: [kind](https://kind.sigs.k8s.io), which needs Docker (or Podman), or your own cluster as the current kubectl context.\n")
	} else if n.kubectl {
		w.WriteString("- A cluster, as the current kubectl context.\n")
	}
	if n.kubectl {
		w.WriteString("- `kubectl`.\n")
	}
	if n.helm {
		w.WriteString("- `helm` 3.\n")
	}
	if n.runtime && !n.kind {
		w.WriteString("- Docker (or Podman), to build and pull the images.\n")
	}
	if n.git {
		w.WriteString("- `git`, to clone the images' repositories.\n")
	}
	if n.envsubst {
		w.WriteString("- `envsubst` (GNU gettext), to fill in the placeholders.\n")
	}
	if n.openssl {
		w.WriteString("- `openssl`, to generate the passwords.\n")
	}
	switch {
	case n.kubectl && n.helm:
		w.WriteString("\n`jig run` installs kubectl and helm itself when they are missing; to follow this README, install them first.\n")
	case n.kubectl:
		w.WriteString("\n`jig run` installs kubectl itself when it is missing; to follow this README, install it first.\n")
	}
	w.WriteString("\n")
}

// setup is what the commands expect before the first one, and only that:
// $JIG_DIR when a command reads from the jig's folder, the jig's env, the
// generated passwords. Nothing to set, no section.
func (b *builder) setup(w *strings.Builder, jigDir bool) {
	env := b.env()
	generate := len(b.passwords) > 0 && !b.place.installed && (b.place.eco == nil || b.place.eco == b)
	if !jigDir && len(env) == 0 && !generate && len(b.passwords) == 0 {
		return
	}
	w.WriteString("## Setup\n\n")
	if jigDir {
		w.WriteString("`JIG_DIR` is the folder holding the jig file: the commands that build, install or run from it read it.\n\n")
	}
	if len(b.passwords) > 0 {
		if generate {
			w.WriteString("A run generates each password; here they are `JIG_PASSWORD_N`, generated once and used by the Secrets and the Deployments that read them.\n\n")
		} else {
			w.WriteString("The `JIG_PASSWORD_N` values are the ones exported for the data services this jig shares: keep them set.\n\n")
		}
	}
	if !jigDir && len(env) == 0 && !generate {
		return
	}
	w.WriteString("```sh\n")
	if jigDir {
		w.WriteString("export JIG_DIR=/path/to/the/jig\n")
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "export %s=%s\n", k, sh(env[k]))
	}
	if generate {
		for _, p := range b.passwords {
			fmt.Fprintf(w, "export %s=\"$(openssl rand -hex 12)\"\n", p)
		}
	}
	w.WriteString("```\n\n")
}
