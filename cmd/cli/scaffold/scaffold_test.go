package scaffold

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/jig/examples"
	"github.com/intentd/jig/pkg/validate"
	"github.com/intentd/tools/version"
)

// Every pack names a directory the CLI embeds, and its First entry is in it.
func TestPacks_AreEmbedded(t *testing.T) {
	for name, p := range Packs {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, name, p.Name, "the key is the pack's name")
			info, err := fs.Stat(examples.FS, p.Path)
			require.NoError(t, err, "examples/%s is not embedded", p.Path)
			assert.True(t, info.IsDir())
			if p.First != "" {
				_, err := fs.Stat(examples.FS, filepath.ToSlash(filepath.Join(p.Path, p.First)))
				assert.NoError(t, err, "start with: %s", p.First)
			}
		})
	}
}

// --list shows the packs in their order, each order once.
func TestListPacks_Order(t *testing.T) {
	list := listPacks()
	require.Len(t, list, len(Packs))
	for i := 1; i < len(list); i++ {
		assert.Less(t, list[i-1].Order, list[i].Order, "%s and %s", list[i-1].Name, list[i].Name)
	}
}

// A named pack is found; so is any embedded directory, named for its base;
// anything else is unknown.
func TestGetPack(t *testing.T) {
	p, ok := getPack("stack")
	require.True(t, ok)
	assert.Equal(t, Packs["stack"], p)

	p, ok = getPack("library/testdata")
	require.True(t, ok)
	assert.Equal(t, Pack{Name: "testdata", Path: "library/testdata"}, p)

	_, ok = getPack("nope")
	assert.False(t, ok)
}

// The directory to cd into: the pack's, or the one holding its First file.
func TestResolveExampleDir(t *testing.T) {
	for name, tc := range map[string]struct {
		pack Pack
		want string
	}{
		"no first":      {Pack{Path: "stack"}, "stack"},
		"suite's file":  {Pack{Path: ".", First: "jig.yaml"}, ""},
		"file in a dir": {Pack{Path: "library", First: "testdata/jig.yaml"}, "library/testdata"},
		"a directory":   {Pack{Path: "library", First: "testdata"}, "library/testdata"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resolveExampleDir(tc.pack)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	_, err := resolveExampleDir(Pack{Path: "stack", First: "missing.yaml"})
	assert.ErrorContains(t, err, "resolve example entry point")
}

// Each pack extracts into a new project, and every jig it writes is valid
// there: what jig init hands a user runs as it is.
func TestProject_EveryPackExtractsValidJigs(t *testing.T) {
	for name := range Packs {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "proj")
			require.NoError(t, Project(root, name, false))

			var jigs []string
			require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() && d.Name() == "jig.yaml" {
					jigs = append(jigs, path)
				}
				return err
			}))
			require.NotEmpty(t, jigs, "pack %s wrote no jig.yaml", name)
			for _, path := range jigs {
				_, err := validate.FromFile(path)
				assert.NoError(t, err, "%s", path)
			}
		})
	}
}

// The library pack is its own Go module once extracted: go.mod restored
// from go.mod.txt, requiring this binary's jig, without the replace that
// points into jig's repository.
func TestProject_LibraryGoMod(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	require.NoError(t, Project(root, "library", false))

	data, err := os.ReadFile(filepath.Join(root, "library", "go.mod"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "module github.com/intentd/jig/examples/library")
	assert.Contains(t, string(data), jigRequire(version.Short())+"\n")
	assert.NotContains(t, string(data), "replace")
	assert.NoFileExists(t, filepath.Join(root, "library", "go.mod.txt"))
}

// A release's jig is required by its version; a dev build's keeps
// v0.0.0, so the go.mod still parses.
func TestJigRequire(t *testing.T) {
	assert.Equal(t, "github.com/intentd/jig v0.4.0", jigRequire("v0.4.0"))
	assert.Equal(t, libraryJigRequire, jigRequire("dev"))
	assert.Equal(t, libraryJigRequire, jigRequire(""))
}

// An unknown pack is an error, and nothing is created.
func TestProject_UnknownPack(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	assert.ErrorContains(t, Project(root, "nope", false), "unknown pack: nope")
	assert.NoDirExists(t, root)
}

// jig init with no pack writes the app-image example, and it is valid.
func TestCanonical(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	require.NoError(t, Canonical(root))

	for _, f := range []string{"jig.yaml", "Dockerfile", "index.html"} {
		assert.FileExists(t, filepath.Join(root, f))
	}
	_, err := validate.FromFile(filepath.Join(root, "jig.yaml"))
	assert.NoError(t, err)
}

// jig init with no name initializes the current directory, labelled by
// its name.
func TestCanonical_CurrentDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "here")
	require.NoError(t, os.Mkdir(dir, 0o755))
	t.Chdir(dir)

	assert.Equal(t, "here", nameLabel("."))
	require.NoError(t, Canonical("."))
	assert.FileExists(t, filepath.Join(dir, "jig.yaml"))
}
