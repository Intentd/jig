package spec

import (
	"strings"
	"testing"
)

// A path names a file whole or by its ending, or a folder anywhere in its
// path; each file once, in render order, YAML formatted.
func TestRenderView(t *testing.T) {
	r := &Render{
		Files: []RenderFile{{Path: "README.md", Content: []byte("# x\n")}},
		Phases: []RenderPhase{{Name: "deploy", Files: []RenderFile{
			{Path: "api/deployment.yaml", Content: []byte("kind:    Deployment\n"), YAML: true},
			{Path: "api/service.yaml", Content: []byte("kind: Service\n"), YAML: true},
			{Path: "web/deployment.yaml", Content: []byte("kind: Deployment\n"), YAML: true},
		}}},
	}
	paths := func(views ...string) string {
		files, err := r.View(views)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range files {
			out = append(out, f.Path)
		}
		return strings.Join(out, " ")
	}
	for views, want := range map[string]string{
		"deployment.yaml":            "01-deploy/api/deployment.yaml 01-deploy/web/deployment.yaml",
		"api/deployment.yaml":        "01-deploy/api/deployment.yaml",
		"api":                        "01-deploy/api/deployment.yaml 01-deploy/api/service.yaml",
		"01-deploy/":                 "01-deploy/api/deployment.yaml 01-deploy/api/service.yaml 01-deploy/web/deployment.yaml",
		"README.md,api,service.yaml": "README.md 01-deploy/api/deployment.yaml 01-deploy/api/service.yaml",
	} {
		if got := paths(strings.Split(views, ",")...); got != want {
			t.Errorf("View(%s) = %s, want %s", views, got, want)
		}
	}
	files, _ := r.View([]string{"api/deployment.yaml"})
	if string(files[0].Content) != "kind: Deployment\n" {
		t.Errorf("not formatted: %q", files[0].Content)
	}
	if _, err := r.View([]string{"pi/deployment.yaml"}); err == nil || !strings.Contains(err.Error(), "01-deploy/web/deployment.yaml") {
		t.Errorf("err = %v, want the files listed", err)
	}
}
