package data

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/kube"
)

// Undo is one thing an action did, to undo later.
// One of Release, Manifest (applied server-side, a file or a URL) and
// Object, as data: a run's teardown and jig down undo it the same way.
type Undo struct {
	// Label names it, such as "Secret shop/shop-deps".
	Label    string
	Release  *cluster.HelmRelease
	Manifest string
	Object   *Object
}

// Object is one object the data services made, by kind and name.
type Object struct {
	Kind, Name, Namespace string
}

// Undos are things an action did, and how to undo each.
type Undos []Undo

// WriteSecrets writes the plan's Secrets: the credentials the chart's
// entries name, then the export and define Secrets, each created or its
// keys updated. A namespace they or the instances need is created when it
// is missing. It returns what it did, in order, for the caller to undo in
// reverse: a namespace only when it created it, so one that was there stays.
func (p *Plan) WriteSecrets(ctx context.Context, cs kubernetes.Interface, labels map[string]string) (Undos, error) {
	m, err := p.Manifests()
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, nil
	}

	var done Undos
	for _, ns := range m.Namespaces {
		created, err := ensureNamespace(ctx, cs, ns, labels)
		if err != nil {
			return done, err
		}
		if created {
			done = append(done, Undo{Label: "namespace " + ns, Object: &Object{Kind: "Namespace", Name: ns}})
		}
	}

	for _, sec := range m.Secrets() {
		opts := []kube.SecretOption{kube.WithSecretLabels(cluster.WithLabels(sec.Labels, labels))}
		if sec.Type != "" {
			opts = append(opts, kube.WithSecretType(corev1.SecretType(sec.Type)))
		}
		if err := kube.WriteSecretKeys(ctx, cs, sec.Namespace, sec.Name, sec.Data, opts...); err != nil {
			return done, fmt.Errorf("Secret %s/%s: %w", sec.Namespace, sec.Name, err)
		}
		done = append(done, Undo{Label: "Secret " + sec.Namespace + "/" + sec.Name, Object: &Object{Kind: "Secret", Name: sec.Name, Namespace: sec.Namespace}})
	}
	return done, nil
}

// ensureNamespace creates ns with labels when it is missing, and reports
// whether it did; one already there is left as it is.
func ensureNamespace(ctx context.Context, cs kubernetes.Interface, ns string, labels map[string]string) (bool, error) {
	_, err := cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns, Labels: labels}}, metav1.CreateOptions{})
	switch {
	case err == nil:
		return true, nil
	case apierrors.IsAlreadyExists(err):
		return false, nil
	}
	return false, fmt.Errorf("namespace %s: %w", ns, err)
}
