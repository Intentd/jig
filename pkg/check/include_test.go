package check

import (
	"github.com/intentd/jig/pkg/spec"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── ExpandIncludes ──────────────────────────────────────────────────────

func TestExpandIncludes_NoIncludes(t *testing.T) {
	checks := spec.Checks{
		{Name: "a"},
		{Name: "b"},
	}
	got, err := checks.ExpandIncludes(t.TempDir())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0].Name != "a" || got[1].Name != "b" {
		t.Errorf("unexpected result: %v", got)
	}
}

func TestExpandIncludes_ExpandsInPlace(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "extra.yaml"), `
checks:
  - name: x
  - name: y
`)
	checks := spec.Checks{
		{Name: "before"},
		{Include: "./extra.yaml"},
		{Name: "after"},
	}
	got, err := checks.ExpandIncludes(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("expected 4 entries, got %d: %v", len(got), got)
	}
	names := []string{got[0].Name, got[1].Name, got[2].Name, got[3].Name}
	want := []string{"before", "x", "y", "after"}
	for i, n := range names {
		if n != want[i] {
			t.Errorf("index %d: got %q, want %q", i, n, want[i])
		}
	}
}

func TestExpandIncludes_MultipleIncludes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.yaml"), `
checks:
  - name: a1
  - name: a2
`)
	writeFile(t, filepath.Join(dir, "b.yaml"), `
checks:
  - name: b1
`)
	checks := spec.Checks{
		{Include: "./a.yaml"},
		{Name: "mid"},
		{Include: "./b.yaml"},
	}
	got, err := checks.ExpandIncludes(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := got.Names()
	want := []string{"a1", "a2", "mid", "b1"}
	if !stringSliceEqual(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

func TestExpandIncludes_MissingChecksKeyYieldsEmpty(t *testing.T) {
	dir := t.TempDir()
	// File exists but lists no checks: expands to nothing, no error.
	writeFile(t, filepath.Join(dir, "empty.yaml"), "# nothing to run yet\nchecks: []\n")
	checks := spec.Checks{{Include: "./empty.yaml"}}
	got, err := checks.ExpandIncludes(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty expansion, got %v", got)
	}
}

// An include file is read strictly, like every other include: a key it
// doesn't know (a typo, or a field at the wrong level) is an error, never
// silently dropped.
func TestExpandIncludes_UnknownKeyIsAnError(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"top.yaml":  "metadata:\n  name: something\n",
		"step.yaml": "checks:\n  - name: wait\n    resources:\n      - kind: Deployment\n        name: app\n        condition: Available\n",
	} {
		writeFile(t, filepath.Join(dir, name), body)
		_, err := spec.Checks{{Include: "./" + name}}.ExpandIncludes(dir)
		want := map[string]string{"top.yaml": "metadata", "step.yaml": "condition"}[name]
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to name %q", name, err, want)
		}
	}
}

func TestExpandIncludes_MissingFile(t *testing.T) {
	dir := t.TempDir()
	checks := spec.Checks{{Include: "./nonexistent.yaml"}}
	_, err := checks.ExpandIncludes(dir)
	if err == nil {
		t.Fatal("expected error for missing include file, got nil")
	}
	if !strings.Contains(err.Error(), "nonexistent.yaml") {
		t.Errorf("error should mention the file name, got: %v", err)
	}
}

func TestExpandIncludes_InvalidYAML(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "bad.yaml"), `{{{not yaml`)
	checks := spec.Checks{{Include: "./bad.yaml"}}
	_, err := checks.ExpandIncludes(dir)
	if err == nil {
		t.Fatal("expected error for invalid YAML, got nil")
	}
}

func TestExpandIncludes_AbsoluteIncludePath(t *testing.T) {
	dir := t.TempDir()
	absFile := filepath.Join(dir, "abs.yaml")
	writeFile(t, absFile, `
checks:
  - name: abs-entry
`)
	checks := spec.Checks{{Include: absFile}}
	got, err := checks.ExpandIncludes("/unrelated/dir")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].Name != "abs-entry" {
		t.Errorf("unexpected result: %v", got)
	}
}

func TestExpandIncludes_WorkDirIsIncludeFileDir(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "subdir")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(sub, "steps.yaml"), `
checks:
  - name: step-a
  - name: step-b
`)
	checks := spec.Checks{{Include: filepath.Join(sub, "steps.yaml")}}
	got, err := checks.ExpandIncludes(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 checks, got %d", len(got))
	}
	for _, exp := range got {
		if exp.WorkDir != sub {
			t.Errorf("expected WorkDir %q, got %q", sub, exp.WorkDir)
		}
	}
}
