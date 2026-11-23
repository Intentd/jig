package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/intentd/tools/structured"
)

// Render represents the complete set of artifacts needed to reproduce a Jig run.
// Root-level files are stored in Files; ordered stages are stored in Phases.
type Render struct {
	Files  []RenderFile
	Phases []RenderPhase
}

// RenderPhase represents one ordered stage of a rendered run.
// Its name is used to create the phase directory.
type RenderPhase struct {
	Name  string
	Files []RenderFile
}

// RenderFile represents a rendered file.
// For root-level files, Path is relative to the render root.
// For phase files, Path is relative to the phase directory.
type RenderFile struct {
	Path    string
	Content []byte
	YAML    bool
}

// RenderFiles are files in a rendered phase.
type RenderFiles []RenderFile

// PhaseDir is the folder of the i-th phase (from 0): 01-cluster. Write and
// the README name it the same way.
func PhaseDir(i int, name string) string { return fmt.Sprintf("%02d-%s", i+1, name) }

// All is every file with its path from the render root: the root files,
// then each phase's under its folder.
func (r *Render) All() RenderFiles {
	if r == nil {
		return nil
	}
	out := append(RenderFiles(nil), r.Files...)
	for i, phase := range r.Phases {
		for _, f := range phase.Files {
			f.Path = filepath.Join(PhaseDir(i, phase.Name), f.Path)
			out = append(out, f)
		}
	}
	return out
}

// View is the files the paths name, in render order, each once, the YAML
// ones formatted as Write writes them. A path names a file by the whole of
// its path from the render root or its ending (hello-web/deployment.yaml,
// deployment.yaml), or a folder by its name anywhere in it (hello-web,
// 03-deploy): every file under it. A path naming nothing is an error
// listing the files.
func (r *Render) View(paths []string) (RenderFiles, error) {
	all := r.All()
	matches := func(file, p string) bool {
		file, p = "/"+filepath.ToSlash(file), "/"+strings.Trim(filepath.ToSlash(filepath.Clean(p)), "/")
		return strings.HasSuffix(file, p) || strings.Contains(file, p+"/")
	}
	var out RenderFiles
	taken := map[string]bool{}
	for _, p := range paths {
		found := false
		for _, f := range all {
			if !matches(f.Path, p) {
				continue
			}
			found = true
			if taken[f.Path] {
				continue
			}
			taken[f.Path] = true
			if f.YAML {
				formatted, err := structured.FormatYAML(f.Content)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", f.Path, err)
				}
				f.Content = formatted
			}
			out = append(out, f)
		}
		if !found {
			var names []string
			for _, f := range all {
				names = append(names, f.Path)
			}
			return nil, fmt.Errorf("--view %s: no rendered file is that or under it; there are:\n  %s", p, strings.Join(names, "\n  "))
		}
	}
	return out, nil
}

// Write writes every file under root, formatting the YAML ones.
func (r *Render) Write(root string) error {
	files := r.All()
	if len(files) == 0 {
		return fmt.Errorf("write render: nothing to render")
	}
	for _, f := range files {
		if err := writeRenderFile(filepath.Join(root, f.Path), f); err != nil {
			return err
		}
	}
	return nil
}

func writeRenderFile(path string, file RenderFile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create directory for %s: %w", path, err)
	}

	if file.YAML {
		if err := structured.WriteFileAndFormat(path, file.Content, 0644); err != nil {
			return fmt.Errorf("write YAML %s: %w", path, err)
		}
		return nil
	}

	if err := os.WriteFile(path, file.Content, 0644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}
