package spec

import (
	"fmt"
	"slices"

	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/intentd/tools/schemagen"
)

// UI is a web UI on the cluster for developing in it: Headlamp, installed
// with everything else, with a shell into the containers.
//
//	ui:
//	  enabled: true
//	  namespaces: [shop, data]   # short for allowed
type UI struct {
	// Enabled installs the UI.
	Enabled bool `yaml:"enabled"`

	// Namespaces scope what the UI sees. By default it sees the whole
	// cluster (no Secrets), with a shell into every namespace but the
	// cluster's own (HiddenNamespaces) and its own.
	Namespaces UINamespaces `yaml:"namespaces,omitempty"`

	// Exec gives the UI a shell into the containers of the namespaces it
	// sees. Default true; false is logs and views only.
	Exec *bool `yaml:"exec,omitempty"`
}

// UnmarshalYAML reads ui: true (or false) as the UI switched on (or off)
// with its defaults, and a map as the full form.
func (u *UI) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		var on bool
		if err := value.Decode(&on); err != nil {
			return fmt.Errorf("line %d: ui: true, false, or a map", value.Line)
		}
		*u = UI{Enabled: on}
		return nil
	}
	type plain UI
	raw, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	return strictUnmarshal(raw, (*plain)(u))
}

// ExecEnabled reports whether the UI has a shell into containers: unless
// exec is false.
func (u *UI) ExecEnabled() bool { return u == nil || u.Exec == nil || *u.Exec }

// UINamespaces scope the UI: only the allowed namespaces, or every namespace
// but the restricted ones; one or the other. A list is short for allowed.
type UINamespaces struct {
	// Allowed are the only namespaces the UI sees, the cluster's own
	// included when listed.
	Allowed []string `yaml:"allowed,omitempty"`

	// Restricted are namespaces the UI does not see.
	Restricted []string `yaml:"restricted,omitempty"`
}

// UINamespace is where the UI is installed.
const UINamespace = "headlamp"

// HiddenNamespaces are the cluster's own (Kubernetes' and kind's): the UI
// does not see them unless they are allowed.
var HiddenNamespaces = []string{"kube-system", "kube-public", "kube-node-lease", "local-path-storage"}

// UnmarshalYAML reads a list as allowed.
func (n *UINamespaces) UnmarshalYAML(value *yaml.Node) error {
	raw, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	if value.Kind == yaml.SequenceNode {
		return strictUnmarshal(raw, &n.Allowed)
	}
	type plain UINamespaces
	return strictUnmarshal(raw, (*plain)(n))
}

// JSONSchemaExtend accepts a list (allowed) beside the object, as
// UnmarshalYAML does.
func (UINamespaces) JSONSchemaExtend(s *jsonschema.Schema) {
	schemagen.Accept(s, &jsonschema.Schema{
		Type: "array", Items: schemagen.Str("A namespace"), Description: "The only namespaces the UI sees (short for allowed)",
	})
}

// Scoped reports whether namespaces narrow the UI: allowed or restricted.
func (n UINamespaces) Scoped() bool { return len(n.Allowed) > 0 || len(n.Restricted) > 0 }

// Hidden are the namespaces it gets no shell into, nor sees when restricted:
// the cluster's own, its own, and the restricted ones.
func (n UINamespaces) Hidden() []string {
	out := append(append([]string(nil), HiddenNamespaces...), UINamespace)
	return append(out, n.Restricted...)
}

// Visible are the allowed namespaces, once each; nil when none are (every
// namespace but Hidden).
func (n UINamespaces) Visible() []string {
	var out []string
	for _, ns := range n.Allowed {
		if !slices.Contains(out, ns) {
			out = append(out, ns)
		}
	}
	return out
}

// validate reports a namespace that is not a valid name, and allowed set
// beside restricted.
func (u *UI) validate(add addError) {
	if u == nil {
		return
	}
	for _, list := range []struct {
		field string
		names []string
	}{{"allowed", u.Namespaces.Allowed}, {"restricted", u.Namespaces.Restricted}} {
		for i, ns := range list.names {
			if errs := validation.IsDNS1123Label(ns); len(errs) > 0 {
				add("ui.namespaces.%s[%d] %q: not a namespace name", list.field, i, ns)
			}
		}
	}
	if len(u.Namespaces.Allowed) > 0 && len(u.Namespaces.Restricted) > 0 {
		add("ui.namespaces: set allowed or restricted, not both")
	}
}
