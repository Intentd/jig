package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/intentd/jig/pkg/spec"
)

// The shell is exec and attach, nothing more; listing namespaces is all the
// lister does; the whole-cluster view is bound only when nothing narrows it.
func TestRoles(t *testing.T) {
	roles := Roles()
	assert.Equal(t, []string{"namespaces"}, roles[0].Rules[0].Resources)
	assert.Equal(t, []string{"pods/exec", "pods/attach"}, roles[1].Rules[0].Resources)

	assert.Len(t, ClusterBindings(Access{}), 2, "lister and the whole-cluster view")
	assert.Len(t, ClusterBindings(Access{Namespaces: spec.UINamespaces{Allowed: []string{"shop"}}}), 1, "lister only")
	assert.Equal(t, "view", View("shop").RoleRef.Name)
	assert.Equal(t, execName, Exec("shop").RoleRef.Name)
}
