package spec

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/tools/cluster"
)

func running(name, namespace string, networks ...string) cluster.Service {
	return cluster.Service{Name: name, Image: name + ":dev", Networks: networks, Deploy: &cluster.ServiceDeploy{Namespace: namespace}}
}

// No service names a network: no policies, and no network labels.
func TestNetworkPolicies_NoneInUse(t *testing.T) {
	services := cluster.Services{running("api", ""), running("web", "")}
	e := &Declaration{Services: services}
	assert.Empty(t, NetworkPolicies("shop", e, services))
	assert.NotContains(t, DeployLabels("shop", e, services[0]), LabelNetworkPrefix+DefaultNetwork)
}

// Once one service names a network, the others are on default, as in
// Compose; each network gets one policy per namespace its services are in,
// selecting pods by the network's label, its value the jig's name.
func TestNetworkPolicies(t *testing.T) {
	services := cluster.Services{
		running("api", "", "backend"),
		running("db", "data", "backend"),
		running("web", ""),
		{Name: "tools", Image: "tools:dev"}, // run: false: on no network
	}
	e := &Declaration{Services: services, Networks: map[string]Network{"backend": {}}}

	assert.Equal(t, []string{"backend"}, e.ServiceNetworks(services[0]))
	assert.Equal(t, []string{DefaultNetwork}, e.ServiceNetworks(services[2]))

	policies := NetworkPolicies("shop", e, services)
	require.Len(t, policies, 3)
	var got []string
	for _, p := range policies {
		got = append(got, p.Namespace+"/"+p.Name)
	}
	assert.Equal(t, []string{"data/shop-backend", "default/shop-backend", "default/shop-default"}, got)

	key, value := NetworkLabel("shop", "backend")
	assert.Equal(t, "jig.intentd.dev/network.backend", key)
	assert.Equal(t, map[string]string{key: value}, policies[0].Spec.PodSelector.MatchLabels)
	// jig's labels, as on everything jig makes.
	for _, p := range policies {
		assert.Equal(t, Labels("shop", PartNetwork), p.Labels, p.Name)
	}

	labels := DeployLabels("shop", e, services[0])
	assert.Equal(t, "shop", labels[key])
	assert.Equal(t, "api", labels[LabelService])
}

// A policy's name is a Kubernetes name, however the jig is named.
func TestPolicyName(t *testing.T) {
	assert.Equal(t, "my-shop-backend", policyName("My_Shop", "backend"))
	assert.Len(t, policyName(strings.Repeat("a", 80), "n"), 63)
}
