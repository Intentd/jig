package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/intentd/jig/pkg/spec"
)

// The chart's values as a run sets them are the ones a render writes: its
// ServiceAccount, and none of the chart's cluster-wide role.
func TestValues(t *testing.T) {
	v := HelmRelease().Values
	nested := Values()
	assert.Equal(t, nested["serviceAccount"].(map[string]any)["name"], v["serviceAccount.name"])
	assert.Equal(t, nested["clusterRoleBinding"].(map[string]any)["create"], v["clusterRoleBinding.create"])
	assert.Equal(t, false, v["clusterRoleBinding.create"])
}

// exec is on unless it is false.
func TestAccessOf(t *testing.T) {
	no := false
	assert.True(t, AccessOf(nil).Exec)
	assert.True(t, AccessOf(&spec.UI{Enabled: true}).Exec)
	assert.False(t, AccessOf(&spec.UI{Enabled: true, Exec: &no}).Exec)
}
