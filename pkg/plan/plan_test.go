package plan

import (
	"bytes"
	"testing"

	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/structured/structuredtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"path/filepath"
	"regexp"
)

// The plan lists the data services with their addresses, the operators, and
// the Secrets with their key names, never a value.
func TestPlan_Data(t *testing.T) {
	decl := &declaration{
		Name: "shop",
		Data: &data.Spec{
			Postgres: &data.PostgresSpec{
				DataService: data.DataService{
					User:     "shop",
					Password: "secret-value",
				},
			},
			Kafka: &data.KafkaSpec{
				Topics: []string{"orders"},
			},
			Secrets: &data.SecretsSpec{
				Export: &data.ExportSpec{
					Tools:     []string{"postgres"},
					Name:      "shop-db",
					Namespace: "shop",
				},
			},
		},
	}

	result, err := Build(decl)
	require.NoError(t, err)

	var b bytes.Buffer
	require.NoError(t, result.Write(&b, "text"))

	require.Error(t, result.Write(&b, "unknown"))

	out := b.String()
	for _, want := range []string{
		"data services (namespace data)",
		"postgres-rw.data:5432",
		"kafka-kafka-bootstrap.data:9092",
		"cloudnative-pg 0.29.1, strimzi 1.3.1",
		"secret shop-db (shop): POSTGRES_DATABASE, POSTGRES_HOST",
	} {
		assert.Contains(t, out, want)
	}

	assert.NotContains(t, out, "secret-value", "the plan never prints a value")
}

// The UI is in the plan: what it views and where it has a shell, in text
// and JSON.
func TestPlan_UI(t *testing.T) {
	decl := &declaration{Name: "dev", UI: &spec.UI{Enabled: true}}
	result, err := Build(decl)
	require.NoError(t, err)
	var b bytes.Buffer
	require.NoError(t, result.Write(&b, "text"))
	assert.Contains(t, b.String(), "views : the whole cluster (no Secrets)")
	assert.Contains(t, b.String(), "shell : every namespace but kube-system")

	no := false
	decl.UI = &spec.UI{Enabled: true, Exec: &no, Namespaces: spec.UINamespaces{Allowed: []string{"shop"}}}
	result, err = Build(decl)
	require.NoError(t, err)
	b.Reset()
	require.NoError(t, result.Write(&b, "json"))
	assert.Contains(t, b.String(), `"views": [`)
	assert.Contains(t, b.String(), `"exec": false`)
	assert.NotContains(t, b.String(), `"shell"`)

	decl.UI = nil
	result, err = Build(decl)
	require.NoError(t, err)
	assert.Nil(t, result.Setup.UI)
}

// A full plan says everything a run does: apply with its description and
// waits, charts with their value keys (never values), each step's parts,
// each check's kind and target and what only jig checks, the imports with
// where each runs (a jig with its own checks too), the UI's scope.
func TestPlan_Full(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), `name: full
cluster: { name: full }
apply:
  - path: ./ns.yaml
    description: The namespace
    wait: [{ kind: Namespace, name: shop }]
helm:
  - { chart: ./chart, release: web, namespace: shop, values: { password: s3cret, replicas: 2 } }
ui: { enabled: true, namespaces: { restricted: [monitoring] } }
steps:
  - name: migrate
    apply: ./job.yaml
    commands: [{ run: make migrate, exitCode: 2 }]
    restart: [{ kind: Deployment, name: api, namespace: shop }]
checks:
  - name: the api answers
    stays: 30s
    kubectl:
      port-forward: [{ service: api, namespace: shop, port: 8080, path: /health, contains: ok }]
      get: [{ kind: Deployment, name: api, namespace: shop, settles: 5s }]
imports:
  - ./a/jig.yaml
  - { path: ./b/jig.yaml, freshCluster: true }
`)
	structuredtest.WriteFile(t, filepath.Join(dir, "a", "jig.yaml"), "name: a\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "b", "jig.yaml"), "name: b\ncluster: { name: b }\n")
	d, err := spec.Read(filepath.Join(dir, "jig.yaml"))
	require.NoError(t, err)
	result, err := Build(d)
	require.NoError(t, err)

	e := result.Setup
	assert.Equal(t, []applyPlan{{Path: "./ns.yaml", Description: "The namespace", Wait: []waitPlan{{Kind: "Namespace", Name: "shop", Timeout: "30s"}}}}, e.Apply)
	assert.Equal(t, []string{"password", "replicas"}, e.Helm[0].Values, "value keys only")
	assert.Equal(t, "restricted", e.UI.Scope)
	assert.Equal(t, []string{"monitoring"}, e.UI.Restricted)

	step := result.Steps[0]
	assert.Equal(t, []commandPlan{{Run: "make migrate", ExitCode: 2}}, step.Commands)
	assert.Equal(t, []targetPlan{{Kind: "Deployment", Name: "api", Namespace: "shop"}}, step.Restart)

	x := result.Checks[0]
	assert.Equal(t, []assertionPlan{
		{Kind: "kubectl.get", Target: "Deployment api in shop"},
		{Kind: "kubectl.port-forward", Target: "service api:8080/health in shop"},
	}, x.Checks)
	assert.Equal(t, []string{"stays 30s", "Deployment api settles 5s"}, x.JigOnly)

	require.Len(t, result.Imports, 2, "a jig with its own checks lists its imports too")
	assert.Equal(t, importPlan{Path: "./a/jig.yaml", Name: "a", Runs: "shared", Cluster: "full-imports"}, result.Imports[0])
	assert.Equal(t, "fresh", result.Imports[1].Runs)
	assert.Equal(t, "b", result.Imports[1].Cluster)

	var b bytes.Buffer
	require.NoError(t, result.Write(&b, "json"))
	assert.NotContains(t, b.String(), "s3cret", "a value is never in the plan")
	for _, key := range []string{`"helm": [`, `"release": "web"`, `"checks": [`, `"jigOnly": [`, `"runs": "shared"`, `"scope": "restricted"`} {
		assert.Contains(t, b.String(), key)
	}

	b.Reset()
	require.NoError(t, result.Write(&b, "text"))
	text := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(b.String(), "")
	for _, want := range []string{
		"./ns.yaml — The namespace", "web ← ./chart (namespace shop)", "values : password, replicas",
		"run : make migrate (exit 2)", "restart : deployment/api (shop)",
		"kubectl.port-forward : service api:8080/health in shop", "jig only : stays 30s; Deployment api settles 5s",
		"a (./a/jig.yaml; on full-imports, shared with the other imports)", "views : every namespace but monitoring",
	} {
		assert.Contains(t, text, want)
	}
	assert.NotContains(t, text, "s3cret")
}

// An image from an include file shows its build paths relative to the jig,
// as an inline one does: the plan reads the same on every machine.
func TestPlan_IncludePathsRelative(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), "name: x\nservices:\n  include: ./images/images.yaml\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "images", "images.yaml"), "services:\n  api:\n    image: api:dev\n    build: { context: ../api }\n")
	d, err := spec.Read(filepath.Join(dir, "jig.yaml"))
	require.NoError(t, err)
	result, err := Build(d)
	require.NoError(t, err)
	b := result.Setup.Services[0].Build
	assert.Equal(t, "./api", b.Context)
	assert.Equal(t, "./api/Dockerfile", b.Dockerfile)

	var out bytes.Buffer
	require.NoError(t, result.Write(&out, "json"))
	assert.NotContains(t, out.String(), dir, "no path from the machine")
}

// The plan shows each image's mounts and the named volumes' claims.
func TestPlan_Volumes(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), `name: x
volumes:
  data: { size: 5Gi }
services:
  api:
    image: api:dev
    volumes: ["data:/var/lib/data", "/tmp"]
`)
	d, err := spec.Read(filepath.Join(dir, "jig.yaml"))
	require.NoError(t, err)
	result, err := Build(d)
	require.NoError(t, err)
	assert.Equal(t, map[string]namedVolumePlan{"data": {Size: "5Gi"}}, result.Setup.Volumes)
	assert.Equal(t, []volumePlan{{Type: "named", Source: "data", Target: "/var/lib/data"}, {Type: "anonymous", Target: "/tmp"}},
		result.Setup.Services[0].Deploy.Volumes)
}
