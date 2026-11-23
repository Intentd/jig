package render

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/intentd/jig/pkg/spec"
)

// phase is one stage of a run, in the order a run takes them: its files,
// relative to the phase's folder, and the README steps that use them.
type phase struct {
	// name is the folder's name, after its number: 03-data services.
	name string
	// title is the README heading.
	title string
	files spec.RenderFiles
	steps []step
	// prefix names the step the steps added belong to.
	prefix string
}

// step is one README step. Its commands are built once the phase's folder
// is known, so a path in them is relative to the render root.
type step struct {
	title string
	// info explains the step: a declared description, or what it is for.
	info string
	// commands are the shell commands, given the phase's folder.
	commands func(dir string) []string
	// links are the phase's files the step uses, relative to its folder:
	// shown when no command names them.
	links []string
	// detail is YAML shown as it is: a check as declared.
	detail string
}

func (p *phase) add(s step) {
	if p.prefix != "" {
		s.title = p.prefix + ": " + lowerFirst(s.title)
	}
	p.steps = append(p.steps, s)
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// file adds a file to the phase and returns its path.
func (p *phase) file(f spec.RenderFile) string {
	p.files = append(p.files, f)
	return f.Path
}

func (p *phase) empty() bool { return len(p.files) == 0 && len(p.steps) == 0 }

// commands is a step's commands when they don't depend on the folder.
func commands(c ...string) func(string) []string {
	return func(string) []string { return c }
}

// join is a file in the phase's folder, as a README command names it.
func join(dir, file string) string { return path.Join(dir, filepathToSlash(file)) }

func filepathToSlash(p string) string { return strings.ReplaceAll(p, "\\", "/") }

// plain matches a shell word that needs no quotes.
var plain = regexp.MustCompile(`^[A-Za-z0-9_./:=@%+,-]+$`)

// sh quotes a word for the shell: as it is when it needs nothing, in double
// quotes when it reads a variable ($JIG_DIR), in single quotes otherwise.
func sh(word string) string {
	switch {
	case plain.MatchString(word):
		return word
	case strings.Contains(word, "$") && !strings.ContainsAny(word, "\"`\\"):
		return `"` + word + `"`
	default:
		return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
	}
}

// shell is a command line from words, each quoted as it needs.
func shell(words ...string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = sh(w)
	}
	return strings.Join(out, " ")
}

// placeholder matches a ${NAME} the README fills in before applying a file.
var placeholder = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// apply is the command that applies a rendered file: through envsubst, with
// only the file's own placeholders, when it has any.
func apply(file string, content []byte) string {
	names := map[string]bool{}
	for _, m := range placeholder.FindAllSubmatch(content, -1) {
		names[string(m[1])] = true
	}
	if len(names) == 0 {
		return shell("kubectl", "apply", "-f", file)
	}
	vars := make([]string, 0, len(names))
	for n := range names {
		vars = append(vars, "$"+n)
	}
	sort.Strings(vars)
	// Single quotes: envsubst reads the names, the shell must not expand them.
	return "envsubst '" + strings.Join(vars, " ") + "' < " + sh(file) + " | kubectl apply -f -"
}

// requirements are the tools the README's commands use.
type requirements struct {
	kubectl, helm, runtime, kind, git, envsubst, openssl bool
}

func (r *requirements) merge(o requirements) {
	r.kubectl = r.kubectl || o.kubectl
	r.helm = r.helm || o.helm
	r.runtime = r.runtime || o.runtime
	r.kind = r.kind || o.kind
	r.git = r.git || o.git
	r.envsubst = r.envsubst || o.envsubst
	r.openssl = r.openssl || o.openssl
}
