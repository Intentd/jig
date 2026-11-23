package render

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/structured/structuredtest"
)

// stack is a jig using every phase: an image built here with an env file,
// data services, manifests and a local chart, a step with checks
// tied to it, and checks after the steps.
const stack = `name: shop
description: The shop, end to end
data:
  postgres: { user: shop, database: shop }
  secrets:
    export: { name: shop-deps, namespace: shop }
services:
  api:
    build: { context: ./api }
    image: api:dev
    namespace: shop
    ports: [8080]
    envFile: ./api.env
    env: { DATABASE_URL: "${{ data.postgres.url }}" }
apply:
  - path: ./namespace.yaml
    description: The shop's namespace
    wait: [{ kind: Namespace, name: shop }]
helm:
  - chart: ./chart
    release: web
    namespace: shop
    values: { replicas: 2 }
steps:
  - name: migrate
    apply: ./job.yaml
    commands:
      - run: echo migrated
    restart:
      - { kind: Deployment, name: api, namespace: shop }
checks:
  - name: the migration ran
    after: migrate
    kubectl:
      get:
        - { kind: Job, name: migrate, namespace: shop, settles: 5s }
  - name: the api answers
    timeout: 60s
    kubectl:
      port-forward:
        - { service: api, namespace: shop, port: 8080, contains: ok }
guards:
  - name: no restarts
    restarts: { namespaces: [shop] }
`

func writeStack(t *testing.T, dir string) string {
	t.Helper()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), stack)
	structuredtest.WriteFile(t, filepath.Join(dir, "api", "Dockerfile"), "FROM scratch\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "api.env"), "API_TOKEN=s3cret-token\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "namespace.yaml"), "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: shop\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "job.yaml"), "apiVersion: batch/v1\nkind: Job\nmetadata:\n  name: migrate\n  namespace: shop\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "chart", "Chart.yaml"), "apiVersion: v2\nname: web\nversion: 0.1.0\n")
	return filepath.Join(dir, "jig.yaml")
}

func render(t *testing.T, file string) *spec.Render {
	t.Helper()
	d, err := spec.Read(file)
	require.NoError(t, err)
	r, err := Build(d)
	require.NoError(t, err)
	return r
}

func readme(t *testing.T, r *spec.Render, at string) string {
	t.Helper()
	for _, f := range r.All() {
		if filepath.ToSlash(f.Path) == at {
			return string(f.Content)
		}
	}
	t.Fatalf("no %s in the render", at)
	return ""
}

// The phases come in the order a run takes them.
func TestBuild_RunOrder(t *testing.T) {
	r := render(t, writeStack(t, t.TempDir()))
	var names []string
	for _, p := range r.Phases {
		names = append(names, p.Name)
	}
	assert.Equal(t, []string{"cluster", "images", "data", "deploy", "setup", "steps", "checks", "ui"}, names)

	md := readme(t, r, "README.md")
	order := []string{"## 1. Cluster", "## 2. Images", "## 3. Data services", "## 4. Deploy", "## 5. Charts and manifests", "## 6. Steps", "## 7. Checks", "## 8. UI"}
	last := -1
	for _, h := range order {
		i := strings.Index(md, h)
		require.Greater(t, i, last, "%s comes after the one before", h)
		last = i
	}
	assert.Less(t, strings.Index(md, "migrate: restart"), strings.Index(md, "migrate: check: the migration ran"), "a step's checks follow it")
}

// fileRef matches a rendered file the README names: a link, or a file a
// command reads.
var fileRef = regexp.MustCompile(`\]\(\./([^)]+)\)|(?:-f|<|--values) '?([0-9]{2}-[^\s'|]+)`)

// Every file the README names is in the render, with the path it names,
// imports' READMEs included (from their own folder).
func checkRefs(t *testing.T, r *spec.Render) {
	t.Helper()
	files := map[string]bool{}
	for _, f := range r.All() {
		files[filepath.ToSlash(f.Path)] = true
	}
	for name := range files {
		if path.Base(name) != "README.md" {
			continue
		}
		dir := path.Dir(name)
		md := readme(t, r, name)
		for _, m := range fileRef.FindAllStringSubmatch(md, -1) {
			ref := m[1] + m[2]
			assert.True(t, files[path.Join(dir, ref)], "%s names %s, not in the render", name, ref)
		}
	}
}

func TestBuild_PathsExist(t *testing.T) {
	checkRefs(t, render(t, writeStack(t, t.TempDir())))
}

// Nothing secret is written: generated passwords and env-file values are
// placeholders, filled in through envsubst with the names single-quoted.
func TestBuild_NoSecrets(t *testing.T) {
	r := render(t, writeStack(t, t.TempDir()))
	for _, f := range r.All() {
		assert.NotContains(t, string(f.Content), "s3cret-token", f.Path)
	}
	md := readme(t, r, "README.md")
	assert.Contains(t, md, `export JIG_PASSWORD_1="$(openssl rand -hex 12)"`)
	assert.Contains(t, md, "envsubst '$JIG_PASSWORD_1' <")
	assert.Contains(t, md, ". \"$JIG_DIR/api.env\"", "the env file is loaded, not copied")
	assert.Contains(t, md, "envsubst '$API_TOKEN' <")
	assert.NotContains(t, md, "/tmp", "no path from the machine that rendered")
}

// A step is written as a run does it.
func TestBuild_Commands(t *testing.T) {
	md := readme(t, render(t, writeStack(t, t.TempDir())), "README.md")
	for _, want := range []string{
		`docker build -f "$JIG_DIR/api/Dockerfile" -t api:dev "$JIG_DIR/api"`,
		"kind load docker-image api:dev --name jig",
		`helm upgrade --install web "$JIG_DIR/chart" --namespace shop`,
		"--wait --timeout 5m",
		"The shop's namespace",
		"kubectl wait --for=create namespace/shop --timeout=30s",
		`(cd "$JIG_DIR" && echo migrated)`,
		"kubectl rollout restart deployment/api -n shop",
		"kubectl rollout status deployment/api -n shop",
		"kubectl port-forward svc/api 8080:8080 -n shop &",
		"Checked by jig only: that Job migrate stops changing for 5s",
		"Checked by jig only, over the whole run: no restarts",
		"helm upgrade --install data-services oci://",
	} {
		assert.Contains(t, md, want)
	}
	assert.NotContains(t, md, "helm install ", "a run upgrades or installs")
	assert.Contains(t, md, "export JIG_DIR=", "the builds and commands read the jig's folder")
}

// A suite's imports are placed as a run places them: an aggregator lends
// its cluster, a fresh one gets its own, and the shared data services are
// rendered once, by the first import to declare one.
func TestBuild_Imports(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), `name: suite
cluster: { name: suite }
imports:
  - ./a/jig.yaml
  - path: ./b/jig.yaml
    wait: 5s
  - { path: ./c/jig.yaml, freshCluster: true }
`)
	eco := "data: { redis: {} }\n"
	structuredtest.WriteFile(t, filepath.Join(dir, "a", "jig.yaml"), "name: a\n"+eco)
	structuredtest.WriteFile(t, filepath.Join(dir, "b", "jig.yaml"), "name: b\n"+eco)
	structuredtest.WriteFile(t, filepath.Join(dir, "c", "jig.yaml"), "name: c\n"+eco)
	r := render(t, filepath.Join(dir, "jig.yaml"))
	checkRefs(t, r)

	md := readme(t, r, "README.md")
	assert.Contains(t, md, "Runs on the cluster suite, shared with the other imports")
	assert.Contains(t, md, "Wait 5s first")
	assert.Contains(t, md, "Runs on a fresh cluster of its own")

	a := readme(t, r, "02-imports/01-a/README.md")
	b := readme(t, r, "02-imports/02-b/README.md")
	c := readme(t, r, "02-imports/03-c/README.md")
	assert.Contains(t, a, "kubectl config use-context kind-suite")
	assert.Contains(t, a, "helm upgrade --install data-services", "the first import installs the shared data services")
	assert.Contains(t, b, "Shared data services")
	assert.NotContains(t, b, "helm upgrade --install data-services")
	assert.Contains(t, c, "kind create cluster --name jig", "a fresh import creates its own")
	assert.Contains(t, c, "helm upgrade --install data-services")
}

// A jig that runs its own checks gives its shared imports a second
// cluster, <name>-imports.
func TestBuild_ImportsCluster(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), `name: parent
cluster: { name: parent }
checks:
  - name: up
    commands: [{ run: "true" }]
imports: [./a/jig.yaml, ./b/jig.yaml]
`)
	structuredtest.WriteFile(t, filepath.Join(dir, "a", "jig.yaml"), "name: a\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "b", "jig.yaml"), "name: b\n")
	r := render(t, filepath.Join(dir, "jig.yaml"))
	assert.Contains(t, readme(t, r, "03-imports/01-a/README.md"), "kind create cluster --name parent-imports")
	assert.Contains(t, readme(t, r, "03-imports/02-b/README.md"), "kubectl config use-context kind-parent-imports")
}

func TestBuild_UI(t *testing.T) {
	dir := t.TempDir()

	structuredtest.WriteFile(t, filepath.Join(dir, "none.yaml"), "name: none\n")
	md := readme(t, render(t, filepath.Join(dir, "none.yaml")), "README.md")
	assert.Contains(t, md, "Optional: a UI")
	assert.NotContains(t, md, "## Setup", "nothing to set: no command reads the jig's folder, no env, no password")

	structuredtest.WriteFile(t, filepath.Join(dir, "allowed.yaml"), "name: allowed\nui: { enabled: true, namespaces: [shop, data] }\n")
	r := render(t, filepath.Join(dir, "allowed.yaml"))
	md = readme(t, r, "README.md")
	assert.Contains(t, md, "In each namespace it sees: view and a shell.")
	assert.Contains(t, md, "kubectl apply -f 02-ui/namespaces/shop.yaml")
	assert.Contains(t, md, "Allowed namespaces: shop, data")
	assert.Contains(t, readme(t, r, "02-ui/namespaces/shop.yaml"), "name: headlamp-exec", "a shell by default")
	assert.Contains(t, readme(t, r, "02-ui/values.yaml"), "clusterRoleBinding:\n  create: false")
	assert.Contains(t, md, "helm upgrade --install metrics-server metrics-server --repo")

	structuredtest.WriteFile(t, filepath.Join(dir, "default.yaml"), "name: default\nui: { enabled: true, namespaces: { restricted: [monitoring] } }\n")
	md = readme(t, render(t, filepath.Join(dir, "default.yaml")), "README.md")
	assert.Contains(t, md, "kube-system|kube-public|kube-node-lease|local-path-storage|headlamp|monitoring) continue")
	assert.Contains(t, md, "kubectl create rolebinding headlamp-view -n \"$ns\" --clusterrole=view")

	structuredtest.WriteFile(t, filepath.Join(dir, "whole.yaml"), "name: whole\nui: { enabled: true }\n")
	r = render(t, filepath.Join(dir, "whole.yaml"))
	md = readme(t, r, "README.md")
	assert.Contains(t, md, "kubectl create rolebinding headlamp-exec -n \"$ns\" --clusterrole=headlamp-exec")
	assert.NotContains(t, md, "rolebinding headlamp-view", "the whole cluster: view is cluster-wide")
	assert.Contains(t, readme(t, r, "02-ui/rbac.yaml"), "name: view", "bound in rbac.yaml")
	assert.NotContains(t, md, "Allowed namespaces")
}

func TestShellQuoting(t *testing.T) {
	assert.Equal(t, "kubectl apply -f 01-x/a.yaml", shell("kubectl", "apply", "-f", "01-x/a.yaml"))
	assert.Equal(t, `"$JIG_DIR/a b"`, sh("$JIG_DIR/a b"))
	assert.Equal(t, `'it'\''s'`, sh("it's"))
	assert.Equal(t, "kubectl apply -f f.yaml", apply("f.yaml", []byte("data: ${{ not.a.placeholder }}")))
	assert.Equal(t, "envsubst '$A $B' < f.yaml | kubectl apply -f -", apply("f.yaml", []byte("x: ${B}\ny: ${A}\n")))
}

// A named volume's claim is rendered once, and applied before the
// Deployment that mounts it.
func TestBuild_Volumes(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), `name: v
volumes: { data: { size: 2Gi } }
services:
  api: { image: "api:dev", namespace: shop, volumes: ["data:/data"] }
  worker: { image: "worker:dev", namespace: shop, volumes: ["data:/data"] }
`)
	r := render(t, filepath.Join(dir, "jig.yaml"))
	md := readme(t, r, "README.md")
	claim := readme(t, r, "03-deploy/api/volume-data.yaml")
	assert.Contains(t, claim, "kind: PersistentVolumeClaim")
	assert.Contains(t, claim, "storage: 2Gi")
	assert.Less(t, strings.Index(md, "api/volume-data.yaml"), strings.Index(md, "api/deployment.yaml"))
	assert.NotContains(t, md, "worker/volume-data.yaml", "one claim per namespace")
}

// A chart's values are expanded as a run expands them: the render shows
// what is installed.
func TestBuild_HelmValuesExpanded(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "chart", "Chart.yaml"), "apiVersion: v2\nname: web\nversion: 0.1.0\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), `name: x
env: { GREETING: hello }
steps:
  - name: chart
    helm: { chart: ./chart, release: web, namespace: shop, values: { greeting: "${GREETING} from helm" } }
`)
	r := render(t, filepath.Join(dir, "jig.yaml"))
	var values string
	for _, f := range r.All() {
		if filepath.Base(f.Path) == "values.yaml" && strings.Contains(filepath.ToSlash(f.Path), "steps") {
			values = string(f.Content)
		}
	}
	assert.Contains(t, values, "greeting: hello from helm")
}
