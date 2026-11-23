package runner

import (
	"context"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/kubeclient/kubefake"
)

// A jig's images and its data services' namespaces, and another jig's image.
func stoodUp() []runtime.Object {
	dep := func(jigName, svc, ns string) *appsv1.Deployment {
		labels := spec.ServiceLabels(jigName, svc)
		if svc == "api" {
			labels["tier"] = "backend" // the service's own, as declared
		}
		return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: svc, Namespace: ns, Labels: labels}}
	}
	sec := func(name, ns string) *corev1.Secret {
		return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: spec.Labels("shop", spec.PartData)}}
	}
	return []runtime.Object{
		dep("shop", "worker", "default"), dep("shop", "api", "apps"), dep("other", "web", "default"),
		sec("pg-app", "postgres"), sec("pg-admin", "postgres"), sec("redis-auth", "redis"),
	}
}

func TestLogSourcesOf_ServicesThenDataNamespaces(t *testing.T) {
	got, err := logSourcesOf(context.Background(), kubefake.NewClientset(stoodUp()...), "shop", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got {
		names = append(names, s.Name+"@"+s.Namespace)
	}
	if want := "api@ worker@ @postgres @redis"; strings.Join(names, " ") != want {
		t.Fatalf("sources = %q, want %q", strings.Join(names, " "), want)
	}
	if !strings.Contains(got[0].Selector, spec.LabelService+"=api") || !strings.Contains(got[0].Selector, spec.LabelName+"=shop") {
		t.Fatalf("api selector = %q", got[0].Selector)
	}
}

func TestLogSourcesOf_PicksServices(t *testing.T) {
	got, err := logSourcesOf(context.Background(), kubefake.NewClientset(stoodUp()...), "shop", []string{"redis", "api"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "api" || got[1].Namespace != "redis" {
		t.Fatalf("sources = %+v", got)
	}
}

func TestLogSourcesOf_UnknownServiceNamesWhatThereIs(t *testing.T) {
	_, err := logSourcesOf(context.Background(), kubefake.NewClientset(stoodUp()...), "shop", []string{"web"}, "")
	if err == nil || !strings.Contains(err.Error(), "api, worker, postgres, redis") {
		t.Fatalf("err = %v", err)
	}
}

func TestLogSourcesOf_NothingUp(t *testing.T) {
	if _, err := logSourcesOf(context.Background(), kubefake.NewClientset(), "shop", nil, ""); err == nil || !strings.Contains(err.Error(), "is it up?") {
		t.Fatalf("err = %v", err)
	}
}

// -l picks the services whose labels match, and leaves the data services out:
// it doesn't carry them.
func TestLogSourcesOf_Selector(t *testing.T) {
	got, err := logSourcesOf(context.Background(), kubefake.NewClientset(stoodUp()...), "shop", nil, "tier=backend")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "api" || !strings.HasSuffix(got[0].Selector, ",tier=backend") {
		t.Fatalf("sources = %+v", got)
	}
	if _, err := logSourcesOf(context.Background(), kubefake.NewClientset(stoodUp()...), "shop", nil, "tier=frontend"); err == nil || !strings.Contains(err.Error(), "match tier=frontend") {
		t.Errorf("err = %v", err)
	}
	if _, err := logSourcesOf(context.Background(), kubefake.NewClientset(), "shop", nil, "tier in ("); err == nil || !strings.Contains(err.Error(), "-l tier in (") {
		t.Errorf("err = %v", err)
	}
}
