package ui

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/kubeclient/kubefake"
)

// By default every namespace but the cluster's own and the UI's; allowed is
// those there of the list; restricted takes its own out of the default.
func TestSees(t *testing.T) {
	there := []string{"default", "kube-system", "kube-public", "kube-node-lease", "local-path-storage", "headlamp", "shop", "data", "monitoring"}
	assert.Equal(t, []string{"default", "shop", "data", "monitoring"}, Sees(spec.UINamespaces{}, there))
	assert.Equal(t, []string{"default", "shop", "data"}, Sees(spec.UINamespaces{Restricted: []string{"monitoring"}}, there))
	assert.Equal(t, []string{"shop", "kube-system"}, Sees(spec.UINamespaces{Allowed: []string{"shop", "kube-system", "later"}}, there),
		"an allowed namespace that isn't there yet is skipped; the cluster's own when listed")
}

func withNamespaces(names ...string) kubernetes.Interface {
	cs := kubefake.NewClientset()
	for _, n := range names {
		_, _ = cs.CoreV1().Namespaces().Create(context.Background(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: n}}, metav1.CreateOptions{})
	}
	return cs
}

func hasBinding(t *testing.T, cs kubernetes.Interface, ns, name string) bool {
	t.Helper()
	_, err := cs.RbacV1().RoleBindings(ns).Get(context.Background(), name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false
	}
	require.NoError(t, err)
	return true
}

func hasClusterView(t *testing.T, cs kubernetes.Interface) bool {
	t.Helper()
	_, err := cs.RbacV1().ClusterRoleBindings().Get(context.Background(), viewName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false
	}
	require.NoError(t, err)
	return true
}

// By default the UI views the whole cluster and has a shell into every
// namespace but the cluster's own.
func TestScope_Default(t *testing.T) {
	cs := withNamespaces("default", "kube-system", "shop")
	seen, err := Scope(context.Background(), cs, Access{Exec: true})
	require.NoError(t, err)
	assert.Nil(t, seen.Views, "the whole cluster")
	assert.ElementsMatch(t, []string{"default", "shop"}, seen.Shell)
	assert.True(t, hasClusterView(t, cs))
	assert.True(t, hasBinding(t, cs, "shop", execName))
	assert.False(t, hasBinding(t, cs, "kube-system", execName), "no shell into the cluster's own")
	assert.False(t, hasBinding(t, cs, "shop", viewName), "viewing is cluster-wide, not per namespace")
}

// Scoped, it views and has a shell into those namespaces only, and what it
// no longer sees is unbound; exec false is no shell.
func TestScope_Scoped(t *testing.T) {
	ctx := context.Background()
	cs := withNamespaces("default", "shop", "data")
	_, err := Scope(ctx, cs, Access{Exec: true})
	require.NoError(t, err)

	seen, err := Scope(ctx, cs, Access{Namespaces: spec.UINamespaces{Allowed: []string{"shop"}}, Exec: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"shop"}, seen.Views)
	assert.Equal(t, []string{"shop"}, seen.Shell)
	assert.False(t, hasClusterView(t, cs), "scoped: no cluster-wide view")
	assert.True(t, hasBinding(t, cs, "shop", viewName))
	assert.False(t, hasBinding(t, cs, "data", execName), "no longer seen, unbound")

	seen, err = Scope(ctx, cs, Access{Namespaces: spec.UINamespaces{Allowed: []string{"shop"}}})
	require.NoError(t, err)
	assert.Empty(t, seen.Shell)
	assert.False(t, hasBinding(t, cs, "shop", execName), "exec false: no shell")

	seen, err = Scope(ctx, cs, Access{Namespaces: spec.UINamespaces{Allowed: []string{"later"}}})
	require.NoError(t, err)
	assert.NotNil(t, seen.Views, "scoped to none there yet is not the whole cluster")
}
