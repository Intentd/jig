package runner

import (
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/kubeclient"
)

// recordedClient is a client for what d stood up: in kubeContext, else the
// context its record names, else the current one. The record is returned
// when there is one; a context the kubeconfig no longer has is
// kubeclient.ErrNoContext.
func recordedClient(d *spec.Declaration, kubeContext string) (kubernetes.Interface, *Record, error) {
	var rec *Record
	if path := Recorded(d); path != "" {
		if r, err := ReadRecord(path); err == nil {
			rec = r
		}
	}
	if kubeContext == "" && rec != nil {
		kubeContext = rec.Context
	}
	_, cs, err := kubeclient.Clientset(kubeContext)
	return cs, rec, err
}
