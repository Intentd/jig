package spec

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/tools/cluster"
)

// A service that deploys an image it doesn't build is pulled; one that
// builds, or is only loaded, is loaded; an image some entry builds is never
// pulled, even for another entry that only deploys it. --services narrows
// both.
func TestEffectivePullAndLoadImages(t *testing.T) {
	deploy := &cluster.ServiceDeploy{Ports: cluster.Ports{{Port: 80}}}
	e := &Declaration{Services: cluster.Services{
		{Name: "api", Image: "api:dev", Build: &cluster.Build{Context: "."}, Deploy: deploy},
		{Name: "api-again", Image: "api:dev", Deploy: deploy},
		{Name: "web", Image: "nginx:1.27", Deploy: deploy},
		{Name: "tools", Image: "busybox:1.37"},
	}}

	load, err := e.EffectiveLoadImages("x", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"api:dev", "busybox:1.37"}, load)

	pull, err := e.EffectivePullImages("x", nil)
	require.NoError(t, err)
	require.Len(t, pull, 1)
	assert.Equal(t, "nginx:1.27", pull[0].Image)
	assert.Equal(t, "web", pull[0].Name)

	pull, err = e.EffectivePullImages("x", []string{"api"})
	require.NoError(t, err)
	assert.Empty(t, pull)
}
