package render

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// What only the server writes is left out: an empty status, a null
// creationTimestamp.
func TestManifest_NoServerFields(t *testing.T) {
	data, err := manifest(&corev1.Service{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Service"},
		ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "shop"},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 80}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"status", "creationTimestamp", "loadBalancer"} {
		if strings.Contains(string(data), unwanted) {
			t.Errorf("%s in:\n%s", unwanted, data)
		}
	}
	if !strings.Contains(string(data), "name: api") || !strings.Contains(string(data), "port: 80") {
		t.Errorf("the object is lost:\n%s", data)
	}
}
