package data

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/intentd/jig/pkg/data/operator"
	"github.com/intentd/tools/kubeclient/kubefake"
	appsv1 "k8s.io/api/apps/v1"
)

// The credentials and the export Secret are written, a missing namespace is
// created and undone, one already there is left; undoing removes it all.
func TestPlan_WriteSecrets(t *testing.T) {
	ctx := context.Background()
	cs := kubefake.NewClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "shop"}})
	p, err := New(&Spec{
		Postgres: &PostgresSpec{},
		Secrets:  &SecretsSpec{Export: &ExportSpec{Name: "shop-deps", Namespace: "shop"}},
	}, fixed)
	require.NoError(t, err)

	done, err := p.WriteSecrets(ctx, cs, map[string]string{"app.kubernetes.io/managed-by": "jig"})
	require.NoError(t, err)

	deps, err := cs.CoreV1().Secrets("shop").Get(ctx, "shop-deps", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, p.Conns[Postgres]["url"], string(deps.Data["POSTGRES_URL"]))
	for _, c := range p.Credentials {
		_, err := cs.CoreV1().Secrets(c.Namespace).Get(ctx, c.Name, metav1.GetOptions{})
		assert.NoError(t, err, "credentials %s/%s", c.Namespace, c.Name)
	}

	var labels []string
	for _, u := range done {
		labels = append(labels, u.Label)
	}
	assert.Contains(t, labels, "namespace "+DefaultNamespace, "the data namespace was created")
	created, err := cs.CoreV1().Namespaces().Get(ctx, DefaultNamespace, metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, "jig", created.Labels["app.kubernetes.io/managed-by"], "a namespace jig creates is stamped")
	written, err := cs.CoreV1().Secrets("shop").Get(ctx, "shop-deps", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, "jig", written.Labels["app.kubernetes.io/managed-by"], "a Secret jig writes is stamped")
	assert.NotContains(t, labels, "namespace shop", "shop was there already")
	assert.Equal(t, "Secret shop/shop-deps", labels[len(labels)-1], "the outputs come last")

	// What to undo is data: the namespace jig created, each Secret it wrote.
	assert.Equal(t, &Object{Kind: "Secret", Name: "shop-deps", Namespace: "shop"}, done[len(done)-1].Object)
	for _, u := range done {
		if u.Label == "namespace "+DefaultNamespace {
			assert.Equal(t, &Object{Kind: "Namespace", Name: DefaultNamespace}, u.Object)
		}
	}
}

// The context and the data views are the plan's connection details.
func TestPlan_ContextAndData(t *testing.T) {
	p, err := New(&Spec{Postgres: &PostgresSpec{}}, fixed)
	require.NoError(t, err)
	url := p.Conns[Postgres]["url"]
	assert.Equal(t, url, p.Context()["postgres.url"])
	assert.Equal(t, url, p.Data()[Postgres].(map[string]any)["url"])
	assert.Empty(t, (*Plan)(nil).Context())
}

// An operator is present when its controller runs, in any namespace: a
// platform may run it elsewhere.
func TestOperatorPresent(t *testing.T) {
	ctx := context.Background()
	op := operator.Operator{Name: "redis-operator", Namespace: "redis-system", Deployments: []string{"redis-operator"}}

	ok, err := operatorPresent(ctx, kubefake.NewClientset(), op)
	require.NoError(t, err)
	assert.False(t, ok)

	elsewhere := kubefake.NewClientset(&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "redis-operator", Namespace: "platform"}})
	ok, err = operatorPresent(ctx, elsewhere, op)
	require.NoError(t, err)
	assert.True(t, ok, "running in another namespace counts")
}
