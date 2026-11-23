package render

import (
	"fmt"
	"path/filepath"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/spec"
)

// dataPhase installs the data services as a run does: the namespaces, the
// operators, the Secrets, the data-services chart, then each instance's
// readiness. An import on a shared cluster uses the one rendered before it.
func (b *builder) dataPhase() (*phase, error) {
	if b.eco == nil {
		return nil, nil
	}
	p := &phase{name: "data", title: "Data services"}
	if b.place.installed {
		p.add(step{
			title: "Shared data services",
			info:  "Installed on this cluster already, by the jig or the import before this one: a run installs it once.",
		})
		return p, nil
	}
	m, err := b.eco.Manifests()
	if err != nil {
		return nil, fmt.Errorf("render data services: %w", err)
	}

	var nsFiles []string
	for _, ns := range m.Namespaces {
		data, err := manifest(&corev1.Namespace{
			TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"},
			ObjectMeta: metav1.ObjectMeta{Name: ns},
		})
		if err != nil {
			return nil, err
		}
		nsFiles = append(nsFiles, p.file(spec.RenderFile{Path: filepath.Join("namespaces", ns+".yaml"), Content: data, YAML: true}))
	}
	p.addApply("Namespaces", "The namespaces the data services and their Secrets go in.", nsFiles, nil)

	for _, op := range m.Operators {
		if err := b.operator(p, op); err != nil {
			return nil, err
		}
	}

	var secretFiles []string
	var secretData [][]byte
	for _, s := range m.Secrets() {
		obj := &corev1.Secret{
			TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
			ObjectMeta: metav1.ObjectMeta{Name: s.Name, Namespace: s.Namespace, Labels: s.Labels},
			Type:       corev1.SecretTypeOpaque,
			StringData: s.Data,
		}
		if s.Type != "" {
			obj.Type = corev1.SecretType(s.Type)
		}
		data, err := manifest(obj)
		if err != nil {
			return nil, err
		}
		secretFiles = append(secretFiles, p.file(spec.RenderFile{Path: filepath.Join("secrets", s.Namespace+"-"+s.Name+".yaml"), Content: data, YAML: true}))
		secretData = append(secretData, data)
	}
	if len(b.passwords) > 0 {
		b.needs.envsubst, b.needs.openssl = true, true
	}
	p.addApply("Secrets", "The credentials and connection details. Passwords are ${JIG_PASSWORD_N}: the Setup section generates them.", secretFiles, secretData)

	if len(m.Values) > 0 {
		install := spec.HelmInstall{
			Chart:           data.DataServicesChart,
			Release:         data.DataServicesChartRelease,
			Version:         data.DataServicesChartVersion,
			Namespace:       b.eco.Namespace(),
			CreateNamespace: true,
			Values:          m.Values,
		}
		if err := b.helm(p, filepath.Join("data-services"), install, data.DataServicesChartDescription); err != nil {
			return nil, err
		}
	}

	if len(b.eco.Ready) > 0 {
		var cmds []string
		for _, w := range b.eco.Ready {
			cmds = append(cmds, waitCommand(w.Kind, w.Name, w.Namespace, w.Condition, true, data.ReadyTimeout))
		}
		p.add(step{title: "Wait for the data services", commands: commands(cmds...)})
	}
	return p, nil
}

// addApply adds a step applying files, with each file's content when it
// may hold placeholders (nil when none can). No files, no step.
func (p *phase) addApply(title, info string, files []string, contents [][]byte) {
	if len(files) == 0 {
		return
	}
	p.add(step{
		title: title, info: info, links: files,
		commands: func(dir string) []string {
			var cmds []string
			for i, f := range files {
				var data []byte
				if i < len(contents) {
					data = contents[i]
				}
				cmds = append(cmds, apply(join(dir, f), data))
			}
			return cmds
		},
	})
}
