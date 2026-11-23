package spec

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	networkingv1 "k8s.io/api/networking/v1"

	"github.com/intentd/tools/cluster"
)

// NetworkPolicies are the policies that keep services apart, one per
// network and namespace its services are in, in order: each lets the
// network's pods be reached only by pods on the same network. None when no
// service names a network.
func NetworkPolicies(name string, d *Declaration, services cluster.Services) []*networkingv1.NetworkPolicy {
	if !d.NetworksInUse() {
		return nil
	}
	type at struct{ network, namespace string }
	seen := map[at]bool{}
	var keys []at
	for _, svc := range services {
		if svc.Deploy == nil {
			continue
		}
		ns := svc.Deploy.Namespace
		if ns == "" {
			ns = "default"
		}
		for _, n := range d.ServiceNetworks(svc) {
			k := at{n, ns}
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	// By namespace, then network.
	slices.SortFunc(keys, func(a, b at) int {
		return cmp.Or(cmp.Compare(a.namespace, b.namespace), cmp.Compare(a.network, b.network))
	})
	out := make([]*networkingv1.NetworkPolicy, 0, len(keys))
	for _, k := range keys {
		lk, lv := NetworkLabel(name, k.network)
		out = append(out, cluster.NetworkPolicy(policyName(name, k.network), k.namespace,
			map[string]string{lk: lv}, Labels(name, PartNetwork)))
	}
	return out
}

// policyName is the policy's name for the jig name's network: both,
// joined, lowercased, at most 63 characters, as Kubernetes names go.
func policyName(name, network string) string {
	n := strings.ToLower(name + "-" + network)
	n = nonPolicyName.ReplaceAllString(n, "-")
	n = strings.Trim(n, "-")
	if len(n) > 63 {
		n = strings.TrimRight(n[:63], "-")
	}
	return n
}

// nonPolicyName is a run of characters a policy's name can't hold.
var nonPolicyName = regexp.MustCompile(`[^a-z0-9-]+`)
