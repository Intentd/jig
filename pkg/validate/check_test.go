package validate

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/structured/structuredtest"
)

func read(t *testing.T, doc string) *spec.Declaration {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jig.yaml")
	structuredtest.WriteFile(t, path, doc)
	s, err := spec.Read(path)
	// if err != nil {
	// 	t.Logf("input YAML:\n%s", doc)
	// }
	require.NoError(t, err)
	return s
}

func TestDeclaration(t *testing.T) {
	for name, tc := range map[string]struct{ doc, want string }{
		"missing apply file":                   {"name: x\nsteps: [{name: a, apply: ./nope.yaml}]\n", `steps[0].apply[0] "./nope.yaml"`},
		"missing delete file":                  {"name: x\nsteps: [{name: d, delete: ./gone.yaml}]\n", `steps[0].delete[0] "./gone.yaml"`},
		"network not declared":                 {"name: x\nservices: {a: {image: 'a:dev', networks: [backend]}}\n", `network "backend" is not in networks`},
		"network on run: false":                {"name: x\nnetworks: {backend: {}}\nservices: {a: {image: 'a:dev', run: false, networks: [backend]}}\n", "joins no network"},
		"bad network name":                     {"name: x\nnetworks: {Back_End: {}}\nservices: {a: {image: 'a:dev', networks: [Back_End]}}\n", "not a network name"},
		"no cluster, kubectl":                  {"name: x\ncluster: {provider: none}\nchecks: [{name: e, kubectl: {get: [{kind: Pod, name: p}]}}]\n", "kubectl needs a cluster"},
		"no cluster, apply":                    {"name: x\ncluster: {provider: none}\nsteps: [{name: a, apply: ./x.yaml}]\n", "only commands run without a cluster"},
		"no cluster, resources":                {"name: x\ncluster: {provider: none}\nchecks: [{name: e, resources: [{kind: Pod}]}]\n", "resources need a cluster"},
		"no cluster, external":                 {"name: x\ncluster: {provider: none}\nchecks: [{name: e, external: [{name: c, url: http://x}]}]\n", "external needs a cluster"},
		"unknown provider":                     {"name: x\ncluster: {provider: eks}\n", `provider "eks"`},
		"external no url":                      {"name: x\nchecks: [{name: e, external: [{name: c}]}]\n", "url is required"},
		"external no name":                     {"name: x\nchecks: [{name: e, external: [{url: http://x}]}]\n", "name is required"},
		"bad image":                            {"name: x\nservices: {x: 'Not An Image'}\n", "is invalid"},
		"empty finally":                        {"name: x\nfinally: {}\n", "finally: block is empty"},
		"data services bad ref":                {"name: x\ndata:\n  kafka: {}\n  secrets: {define: {s: {keys: {K: kafka.url}}}}\n", "data.secrets.define.s.keys.K"},
		"the shape too":                        {"name: x\nchecks: [{name: e, after: nowhere}]\n", `after "nowhere"`},
		"data services unknown field":          {"name: x\ndata: {postgres: {}}\nchecks: [{name: e, commands: [{run: 'psql ${{ data.postgres.uri }}'}]}]\n", "unknown ${{ data.postgres.uri }}: it has postgres.database"},
		"data services not declared":           {"name: x\nchecks: [{name: e, commands: [{run: 'redis-cli -u ${{ data.redis.url }}'}]}]\n", "unknown ${{ data.redis.url }}: nothing is declared there"},
		"dependsOn unknown":                    {"name: x\nservices: {a: {image: 'a:dev', ports: [80], dependsOn: [b]}}\n", `depends on "b", which is not a service here`},
		"dependsOn not deployed":               {"name: x\nservices: {a: {image: 'a:dev', ports: [80], dependsOn: [b]}, b: {image: 'b:dev', run: false}}\n", `depends on "b", which is not deployed`},
		"dependsOn cycle":                      {"name: x\nservices: {a: {image: 'a:dev', ports: [80], dependsOn: [b]}, b: {image: 'b:dev', ports: [80], dependsOn: [a]}}\n", "a cycle: a → b → a"},
		"volume not declared":                  {"name: x\nservices: {a: {image: 'a:dev', volumes: ['data:/data']}}\n", `volume "data" is not in volumes`},
		"volume bind":                          {"name: x\nservices: {a: {image: 'a:dev', volumes: ['./src:/app']}}\n", "bind mounts aren't built yet"},
		"volume target":                        {"name: x\nvolumes: {data: {}}\nservices: {a: {image: 'a:dev', volumes: ['data:data']}}\n", "an absolute path in the container"},
		"volume size":                          {"name: x\nvolumes: {data: {size: lots}}\n", "volumes.data.size"},
		"dependsOn completed":                  {"name: x\nservices: {a: {image: 'a:dev', ports: [80], dependsOn: {b: completed}}, b: {image: 'b:dev', ports: [80]}}\n", "never completes"},
		"built twice":                          {"name: x\nservices: {api: {image: 'api:dev', build: {context: .}}, other: {image: 'api:dev', build: {context: ./other}}}\n", `services.other builds "api:dev", which services.api builds too`},
		"dependsOn a base, a row not deployed": {"name: x\nservices: {api: {name: 'api-{{ .item }}', forEach: {items: [a, b]}, image: 'api:{{ .item }}', run: false}, web: {image: 'web:dev', ports: [80], dependsOn: [api]}}\n", `depends on "api-a", which is not deployed`},
		"service declared twice":               {"name: x\nservices: {web-a: 'web:dev', web: {name: 'web-{{ .item }}', forEach: {items: [a]}, image: 'web:dev'}}\n", "services.web-a is declared twice"},
		"bad containerName":                    {"name: x\nservices: {a: {image: 'a:dev', ports: [80], containerName: Bad_Name}}\n", "containerName \"Bad_Name\" is invalid"},
		"containerName an init's":              {"name: x\nservices: {a: {image: 'a:dev', ports: [80], containerName: migrate, init: [{name: migrate, command: [x]}]}}\n", "is init[0]'s name too"},
		"bad label":                            {"name: x\nservices: {a: {image: 'a:dev', labels: {'bad key!': x}}}\n", "services.a.labels"},
		"jig's label":                          {"name: x\nservices: {a: {image: 'a:dev', labels: [jig.intentd.dev/part=x]}}\n", "jig sets this label itself"},
		"bad annotation":                       {"name: x\nservices: {a: {image: 'a:dev', annotations: {'bad key!': x}}}\n", "services.a.annotations"},
		"match with field":                     {"name: x\nchecks: [{name: e, kubectl: {get: [{kind: Pod, name: p, field: .x, match: {spec: {a: 1}}}]}}]\n", "match checks the whole object"},
		"match bad cel":                        {"name: x\nchecks: [{name: e, kubectl: {get: [{kind: Pod, name: p, match: {spec: {replicas: '${ value >= }'}}}]}}]\n", "match .spec.replicas"},
		"objects without sel":                  {"name: x\nchecks: [{name: e, kubectl: {get: [{kind: Pod, name: p, objects: any, match: {spec: {a: 1}}}]}}]\n", "objects goes with a labelSelector"},
		"bad expr assertion":                   {"name: x\nchecks: [{name: e, commands: [{run: 'echo 3', expr: '${ value > }'}]}]\n", "expr ${ value > }"},
		"bare expr":                            {"name: x\nchecks: [{name: e, commands: [{run: 'echo 3', expr: 'value > 2'}]}]\n", "write ${ … } (CEL) or {{ … }}"},
		"bad stays":                            {"name: x\nchecks: [{name: e, stays: soon, commands: [{run: 'true'}]}]\n", `stays "soon"`},
		"order of one":                         {"name: x\nchecks: [{name: e, order: [{kind: Job, name: a, at: .status.completionTime}]}]\n", "order needs two objects"},
		"guard of two kinds":                   {"name: x\nguards: [{name: g, events: {namespaces: [a]}, restarts: {namespaces: [a]}}]\n", "set one of events, restarts and logs"},
		"guard logs":                           {"name: x\nguards: [{name: g, logs: {labelSelector: app=a}}]\n", "logs.labelSelector and logs.notContains are required"},
		"snapshot by selector":                 {"name: x\nchecks: [{name: e, kubectl: {get: [{kind: Pod, labelSelector: app=a, snapshot: ./s.yaml}]}}]\n", "snapshot needs one object"},
		"git without build":                    {"name: x\nservices: {a: {image: 'a:dev', git: {url: 'https://github.com/acme/a.git'}}}\n", "an image from git is built there; set build"},
		"git pull on local":                    {"name: x\nservices: {a: {image: 'a:dev', build: {context: .}, git: {url: ./a, pull: Always}}}\n", "nothing is cloned or pulled"},
		"git bad pull":                         {"name: x\nservices: {a: {image: 'a:dev', build: {context: .}, git: {url: 'https://github.com/acme/a.git', pull: Never}}}\n", `want Always or IfNotPresent`},
		"template unknown func":                {"name: x\nchecks: [{name: e, when: [{field: '{{ nope .spec }}', equals: x}], commands: [{run: 'true'}]}]\n", `function "nope" not defined`},
	} {
		t.Run(name, func(t *testing.T) {
			errs := Jig(read(t, tc.doc))
			require.NotEmpty(t, errs)
			var msgs []string
			for _, e := range errs {
				msgs = append(msgs, e.Error())
			}
			assert.Contains(t, msgs[0]+"\n"+joined(msgs), tc.want)
		})
	}
}

// ServicesEnv names each service whose deploy, build or git reads a
// ${NAME} nothing sets; the jig's env and the environment both set one, and
// --services narrows what is checked. Validate leaves it alone.
func TestServicesEnv(t *testing.T) {
	t.Setenv("JIG_TEST_FROM_SHELL", "x")
	d := read(t, `name: x
env: { DECLARED: y }
services:
  api: { image: 'api:dev', ports: [80], env: [JIG_TEST_UNSET_A, DECLARED, JIG_TEST_FROM_SHELL] }
  web: { image: 'web:dev', build: { context: ., args: { V: '${JIG_TEST_UNSET_B}' } } }
  ok: { image: 'ok:dev', ports: [80], env: { A: '${DECLARED}' } }
`)
	structuredtest.WriteFile(t, filepath.Join(d.Dir, "Dockerfile"), "FROM scratch\n")
	assert.Empty(t, Jig(d))
	vars := spec.Check{}.ResolveEnv(d.Env)

	err := ServicesEnv(vars, d, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "services.api: unknown env ${JIG_TEST_UNSET_A}")
	assert.Contains(t, err.Error(), "services.web: unknown env ${JIG_TEST_UNSET_B}")
	assert.NotContains(t, err.Error(), "services.ok")

	assert.NoError(t, ServicesEnv(vars, d, []string{"ok"}))
}

// Without a cluster, every check that needs one is reported, each once.
func TestDeclaration_NoClusterReportsEveryViolation(t *testing.T) {
	errs := Jig(read(t, `name: x
cluster: {provider: none}
checks:
  - {name: a, kubectl: {get: [{kind: Pod, name: p}]}}
  - {name: b, resources: [{kind: Pod}]}
  - {name: c, external: [{name: x, url: http://x}]}
`))
	text := joined(messages(errs))
	for _, want := range []string{`checks[0] "a": kubectl`, `checks[1] "b": resources`, `checks[2] "c": external`} {
		assert.Contains(t, text, want)
	}
}

func messages(errs []error) []string {
	out := make([]string, len(errs))
	for i, e := range errs {
		out[i] = e.Error()
	}
	return out
}

// A file the caller generates at run time is not looked for offline.
func TestDeclaration_SkipsGenerated(t *testing.T) {
	s := read(t, "name: x\nsteps: [{name: bundle, apply: ./bundle.yaml}]\n")
	require.NotEmpty(t, Jig(s))
	s.Steps[0].Apply[0].Generated = true
	assert.Empty(t, Jig(s))
}

func joined(msgs []string) string {
	out := ""
	for _, m := range msgs {
		out += m + "\n"
	}
	return out
}

// Build paths are checked as Compose resolves them: the context against the
// test's directory, the dockerfile against the context.
func TestDeclaration_ImageBuildPaths(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"app/Dockerfile", "app/docker/Dockerfile.dev", "Dockerfile.root"} {
		structuredtest.WriteFile(t, filepath.Join(dir, f), "")
	}
	for _, tc := range []struct {
		name  string
		build cluster.Build
		want  string // substring of the single error; "" means valid
	}{
		{"default dockerfile in the context", cluster.Build{Context: "./app"}, ""},
		{"dockerfile relative to the context", cluster.Build{Context: "./app", Dockerfile: "docker/Dockerfile.dev"}, ""},
		{"dockerfile outside the context", cluster.Build{Context: "./app", Dockerfile: "../Dockerfile.root"}, ""},
		{"absolute dockerfile", cluster.Build{Context: "./app", Dockerfile: filepath.Join(dir, "Dockerfile.root")}, ""},
		{
			// Relative to the test's directory it exists, relative to the context it does not.
			"dockerfile is not resolved against the test's directory",
			cluster.Build{Context: "./app", Dockerfile: "Dockerfile.root"},
			`services.app.build.dockerfile "` + filepath.Join(dir, "app", "Dockerfile.root") + `"`,
		},
		{
			"missing context names the field and the path as written",
			cluster.Build{Context: "./nope", Dockerfile: filepath.Join(dir, "Dockerfile.root")},
			`services.app.build.context "./nope"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.build
			s := &spec.Declaration{Name: "x", Dir: dir, Services: cluster.Services{{Name: "app", Image: "app:1", Build: &b}}}
			errs := paths(s)
			if tc.want == "" {
				assert.Empty(t, errs)
				return
			}
			require.Len(t, errs, 1)
			assert.Contains(t, errs[0].Error(), tc.want)
		})
	}
}

// exists: false asks for an absent field: a get with only that is checked,
// as the relocation example's gets are.
func TestDeclaration_ExistsFalseIsAnAssertion(t *testing.T) {
	s := read(t, `name: x
checks:
  - name: the old field is gone
    kubectl:
      get:
        - kind: AppConfig
          name: api-server
          field: .spec.replicas
          exists: false
`)
	assert.Empty(t, Jig(s))
}
