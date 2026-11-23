package spec

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/tools/structured/structuredtest"
)

// One file of kubectl entries serves several lists: each include takes the
// file's list under its own key. Paths resolve from the file that holds
// them, files can include files, and onFailure and finally expand too.
func TestKubectlInclude(t *testing.T) {
	dir := t.TempDir()
	structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), `name: x
checks:
  - name: checks
    kubectl:
      get:
        - include: ./checks/api.yaml
        - { kind: Service, name: api }
      logs:
        - include: ./checks/api.yaml
onFailure:
  kubectl:
    describe:
      - include: ./checks/api.yaml
finally:
  kubectl:
    apply:
      - include: ./checks/api.yaml
`)
	structuredtest.WriteFile(t, filepath.Join(dir, "checks", "api.yaml"), `get:
  - { kind: Deployment, name: api, snapshot: ./api.snap.yaml }
  - include: ./more.yaml
logs:
  - { labelSelector: app=api, contains: listening }
describe:
  - { kind: Deployment, name: api }
apply:
  - { file: ./fix.yaml }
`)
	structuredtest.WriteFile(t, filepath.Join(dir, "checks", "more.yaml"), "get:\n  - { kind: Secret, name: api-env }\n")

	d, err := Read(filepath.Join(dir, "jig.yaml"))
	require.NoError(t, err)

	k := d.Checks[0].Kubectl
	require.Len(t, k.Get, 3)
	assert.Equal(t, []string{"Deployment", "Secret", "Service"}, []string{k.Get[0].Kind, k.Get[1].Kind, k.Get[2].Kind})
	assert.Equal(t, filepath.Join(dir, "checks", "api.snap.yaml"), k.Get[0].Snapshot.File)
	require.Len(t, k.Logs, 1)
	assert.Equal(t, "app=api", k.Logs[0].LabelSelector)
	require.Len(t, d.OnFailure.Kubectl.Describe, 1)
	require.Len(t, d.Finally.Kubectl.Apply, 1)
	assert.Equal(t, filepath.Join(dir, "checks", "fix.yaml"), d.Finally.Kubectl.Apply[0].File)
}

// An include stands alone, its file must hold the list it is in, and a
// file that includes itself is an error naming the chain.
func TestKubectlInclude_Errors(t *testing.T) {
	for name, tc := range map[string]struct{ jig, file, want string }{
		"not alone": {
			jig:  "      get:\n        - { include: ./c.yaml, kind: Pod }\n",
			file: "get:\n  - { kind: Pod, name: p }\n",
			want: "an entry with include sets nothing else",
		},
		"wrong list": {
			jig:  "      logs:\n        - include: ./c.yaml\n",
			file: "get:\n  - { kind: Pod, name: p }\n",
			want: "kubectl.logs: include ./c.yaml: the file has no logs: entries",
		},
		"itself": {
			jig:  "      get:\n        - include: ./c.yaml\n",
			file: "get:\n  - include: ./c.yaml\n",
			want: "includes itself",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			structuredtest.WriteFile(t, filepath.Join(dir, "jig.yaml"), "name: x\nchecks:\n  - name: e\n    kubectl:\n"+tc.jig)
			structuredtest.WriteFile(t, filepath.Join(dir, "c.yaml"), tc.file)
			_, err := Read(filepath.Join(dir, "jig.yaml"))
			assert.ErrorContains(t, err, tc.want)
		})
	}
}
