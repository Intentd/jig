package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/tools/resolver/env"
	"github.com/intentd/tools/structured/structuredtest"
)

const example = `name: shop-api
description: the shop API against its chart
env:
  NS: shop
cluster: { name: shop-e2e }
services: { api: shop-api:dev }
steps:
  - name: chart
    helm: { chart: ./charts/shop, namespace: shop }
    wait:
      - { kind: Deployment, name: shop-api, namespace: shop, ready: true }
  - name: order
    apply: ./e2e/order.yaml
    restart:
      - { kind: Deployment, name: shop-api, namespace: shop }
checks:
  - name: infrastructure
    after: start
    timeout: 30s
  - name: deployed
    after: chart
    timeout: 60s
  - name: the order is accepted
    timeout: 30s
    commands:
      - run: echo accepted
        contains: accepted
`

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "jig.yaml")
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	return p
}

func TestFromFile(t *testing.T) {
	s, err := FromFile(write(t, example))
	require.NoError(t, err)
	assert.Equal(t, "shop-api", s.Name)
	assert.Equal(t, "shop-e2e", s.ClusterName("jig"))
	require.Len(t, s.Steps, 2)
	assert.Equal(t, "./charts/shop", s.Steps[0].Helm.Chart)
	assert.Equal(t, "Deployment", s.Steps[1].Restart[0].Kind)
	assert.Equal(t, After("chart"), s.Checks[1].After)
	assert.Equal(t, filepath.Dir(s.Dir+"/x"), s.Dir)
}

func TestFromFile_UnknownKey(t *testing.T) {
	_, err := FromFile(write(t, "name: x\napiVersion: v1\n"))
	assert.Error(t, err, "no apiVersion: the parser is strict")
}

func TestFromFile_UnknownImportKey(t *testing.T) {
	_, err := FromFile(write(t, "name: x\nimports:\n  - path: ./a.yaml\n    freshCluter: true\n"))
	assert.ErrorContains(t, err, "freshCluter", "an import's keys are checked like the rest")
}

func TestValidate(t *testing.T) {
	for name, tc := range map[string]struct{ doc, want string }{
		"no action":           {"name: x\nsteps: [{name: a}]\n", "set one of apply, helm, delete or commands"},
		"two actions":         {"name: x\nsteps: [{apply: a.yaml, delete: b.yaml}]\n", "one action per step"},
		"duplicate step":      {"name: x\nsteps: [{name: a, apply: a.yaml}, {name: a, apply: b.yaml}]\n", "used by an earlier step"},
		"reserved name":       {"name: x\nsteps: [{name: steps, apply: a.yaml}]\n", "reserved for after:"},
		"unknown after":       {"name: x\nchecks: [{name: e, after: nope}]\n", `after "nope"`},
		"duplicate expect":    {"name: x\nchecks: [{name: e}, {name: e}]\n", "used by an earlier check"},
		"unnamed expect":      {"name: x\nchecks: [{timeout: 5s}]\n", "name is required"},
		"bad timeout":         {"name: x\nchecks: [{name: e, timeout: soon}]\n", "is not a duration"},
		"restart kind":        {"name: x\nsteps: [{apply: a.yaml, restart: [{kind: Pod, name: p}]}]\n", "Deployment, StatefulSet or DaemonSet"},
		"bad provider":        {"name: x\ncluster: {provider: minikube}\n", "cluster.provider"},
		"import without path": {"name: x\nimports: [{freshCluster: true}]\n", "path is required"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := FromFile(write(t, tc.doc))
			require.Error(t, err)
			assert.True(t, strings.Contains(err.Error(), tc.want), "%v\nwant %q", err, tc.want)
		})
	}
}

// keep leaves what apply or helm did for later imports: a step with neither
// has nothing to keep.
func TestValidate_KeepNeedsApplyOrHelm(t *testing.T) {
	_, err := FromFile(write(t, "name: x\nsteps:\n  - name: c\n    commands: [{run: \"true\"}]\n    keep: true\n"))
	assert.ErrorContains(t, err, "keep leaves what apply or helm did")
	_, err = FromFile(write(t, "name: x\nsteps:\n  - name: a\n    apply: ./a.yaml\n    keep: true\n"))
	assert.NoError(t, err)
}

// An include file can include others, each path resolved from the file that
// names it, and each check run from its own file's directory.
func TestExpandIncludes_Nested(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "include", "admission.yaml"),
		"checks:\n  - include: ./admission/deny.yaml\n  - name: own check\n    commands: [{run: \"true\"}]\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "include", "admission", "deny.yaml"),
		"checks:\n  - name: deny when\n    commands: [{run: \"true\"}]\n")
	got, err := Checks{{Include: "./include/admission.yaml"}, {Name: "top"}}.ExpandIncludes(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"deny when", "own check", "top"}, got.Names())
	assert.Equal(t, filepath.Join(dir, "include", "admission"), got[0].WorkDir)
	assert.Equal(t, filepath.Join(dir, "include"), got[1].WorkDir)
	assert.Empty(t, got[2].WorkDir)
}

// A file that includes itself, through others or directly, is an error
// naming the chain.
func TestExpandIncludes_Loop(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "a.yaml"), "checks:\n  - include: ./b.yaml\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "b.yaml"), "checks:\n  - include: ./a.yaml\n")
	_, err := Checks{{Include: "./a.yaml"}}.ExpandIncludes(dir)
	assert.ErrorContains(t, err, "includes itself")
	assert.ErrorContains(t, err, "a.yaml → "+filepath.Join(dir, "b.yaml")+" → "+filepath.Join(dir, "a.yaml"))
}

// An import runs on a fresh cluster or in a context, not both.
func TestValidate_ImportFreshClusterOrContext(t *testing.T) {
	_, err := FromFile(write(t, "name: x\nimports:\n  - { path: ./a.yaml, freshCluster: true, context: kind-dev }\n"))
	assert.ErrorContains(t, err, "set freshCluster or context, not both")
}

// A check's env is the jig's, with the check's own winning.
func TestCheck_ResolveEnv(t *testing.T) {
	exp := Check{Env: map[string]string{"B": "exp", "C": "exp"}}
	got := exp.ResolveEnv(map[string]string{"A": "jig", "B": "jig"}).Vars()
	assert.Equal(t, env.Vars{"A": "jig", "B": "exp", "C": "exp"}, got)

	assert.Empty(t, Check{}.ResolveEnv(nil).Vars())
}

// ui.namespaces: a list is allowed; allowed or restricted, not both; each a
// namespace name.
func TestUI_Namespaces(t *testing.T) {
	d, err := FromFile(write(t, "name: x\nui: { enabled: true, namespaces: [shop, data] }\n"))
	require.NoError(t, err)
	assert.Equal(t, []string{"shop", "data"}, d.UI.Namespaces.Allowed)
	assert.Equal(t, []string{"shop", "data"}, d.UI.Namespaces.Visible())

	_, err = FromFile(write(t, "name: x\nui: { enabled: true, namespaces: { allowed: [shop], restricted: [data] } }\n"))
	assert.ErrorContains(t, err, "set allowed or restricted, not both")

	_, err = FromFile(write(t, "name: x\nui: { enabled: true, namespaces: [Not_A_Name] }\n"))
	assert.ErrorContains(t, err, `ui.namespaces.allowed[0] "Not_A_Name": not a namespace name`)

	n := UINamespaces{Restricted: []string{"monitoring"}}
	assert.Nil(t, n.Visible())
	assert.Equal(t, append(append([]string{}, HiddenNamespaces...), UINamespace, "monitoring"), n.Hidden())
}

// What jig makes is stamped: managed by jig, the jig's name, the part, and
// for an image its name; the selector finds the jig's own.
func TestLabels(t *testing.T) {
	assert.Equal(t, map[string]string{LabelManagedBy: "jig", LabelName: "shop", LabelPart: PartVolume}, Labels("shop", PartVolume))
	assert.Equal(t, map[string]string{LabelManagedBy: "jig", LabelPart: PartUI}, Labels("", PartUI), "no name: the UI of any cluster")
	assert.Equal(t, "api", ServiceLabels("shop", "api")[LabelService])
	assert.Equal(t, "app.kubernetes.io/managed-by=jig,jig.intentd.dev/name=shop", LabelSelector("shop"))
}

// Services, data, ui and the
// rest are top-level keys; ui: true switches the UI on with its defaults;
// a file with none of them has none of them.
func TestRead_TopLevelShape(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), `name: shop
services:
  web: nginx:1.27
data:
  redis: {}
ui: true
steps:
  - name: s
    commands: [{run: "true"}]
checks:
  - name: at the start
    after: start
  - name: after the steps
    after: steps
`)
	d, err := Read(filepath.Join(dir, "jig.yaml"))
	require.NoError(t, err)
	assert.Len(t, d.Services, 1)
	assert.NotNil(t, d.Data.Redis)
	assert.True(t, d.UI.Enabled)
	assert.Len(t, d.Steps, 1)
	assert.Equal(t, "at the start", d.Checks.After(AfterStart)[0].Name)
	assert.Equal(t, "after the steps", d.Checks.After(AfterSteps)[0].Name)

	structuredtest.WriteFile(t, filepath.Join(dir, "bare.yaml"), "name: bare\nchecks: [{name: c, commands: [{run: 'true'}]}]\n")
	d, err = Read(filepath.Join(dir, "bare.yaml"))
	require.NoError(t, err)
	assert.Empty(t, d.Services)
}
