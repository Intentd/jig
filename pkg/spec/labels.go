package spec

import (
	"fmt"

	"github.com/intentd/tools/cluster"
)

// The labels jig stamps on every resource it makes (a service's Deployment,
// pods, Service and Secrets, a volume's claim, the data services' Secrets and
// the namespaces it creates, the UI), so what jig manages can be found in
// the cluster itself: by jig, by name, by part. Charts and manifests the
// jig applies are the user's: jig doesn't stamp them.
const (
	// LabelManagedBy is Kubernetes' managed-by label; its value is jig.
	LabelManagedBy = "app.kubernetes.io/managed-by"
	// LabelManaged is LabelManagedBy's value.
	LabelManaged = BinaryName
	// LabelName is the jig that made it.
	LabelName = "jig.intentd.dev/name"
	// LabelPart is what of the jig it is: PartService, PartVolume,
	// PartEcosystem or PartUI.
	LabelPart = "jig.intentd.dev/part"
	// LabelService is the service it is for.
	LabelService = "jig.intentd.dev/service"
	// LabelNetworkPrefix starts a network's pod label:
	// jig.intentd.dev/network.<name>, its value the jig's name, so two jigs
	// with a network of the same name don't share it.
	LabelNetworkPrefix = "jig.intentd.dev/network."
)

// The parts of a jig.
const (
	PartService = "service"
	PartVolume  = "volume"
	PartData    = "data"
	PartUI      = "ui"
	PartNetwork = "network"
)

// Labels are the labels of part of the jig name: managed by jig, its name
// (when there is one) and part.
func Labels(name, part string) map[string]string {
	m := map[string]string{LabelManagedBy: LabelManaged, LabelPart: part}
	if name != "" {
		m[LabelName] = name
	}
	return m
}

// ServiceLabels are the labels of what deploying service of the jig name
// makes.
func ServiceLabels(name, service string) map[string]string {
	m := Labels(name, PartService)
	m[LabelService] = service
	return m
}

// LabelSelector selects what the jig name made.
func LabelSelector(name string) string {
	return fmt.Sprintf("%s=%s,%s=%s", LabelManagedBy, LabelManaged, LabelName, name)
}

// NetworkLabel is the pod label that puts a service of the jig name on
// network, and its value.
func NetworkLabel(name, network string) (key, value string) {
	return LabelNetworkPrefix + network, name
}

// DeployLabels are the labels of what deploying svc makes: jig's own, the
// networks it is on, then the service's own labels, which never replace
// jig's.
func DeployLabels(name string, d *Declaration, svc cluster.Service) map[string]string {
	own := ServiceLabels(name, svc.Name)
	for _, n := range d.ServiceNetworks(svc) {
		k, v := NetworkLabel(name, n)
		own[k] = v
	}
	return cluster.WithLabels(own, svc.Labels)
}
