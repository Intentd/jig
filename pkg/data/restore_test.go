package data

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/intentd/tools/kubeclient/kubefake"
)

// Up again: the plan's passwords are the ones in the Secrets installed, in
// its connection details and output Secrets too, not new ones.
func TestRestore(t *testing.T) {
	m := &Marks{}
	p, err := New(&Spec{Postgres: &PostgresSpec{}, Secrets: &SecretsSpec{Export: &ExportSpec{Name: "deps", Namespace: "shop"}}}, m.Password)
	require.NoError(t, err)
	cred := p.Credentials[0]
	cs := kubefake.NewClientset(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: cred.Name, Namespace: cred.Namespace},
		Data:       map[string][]byte{"username": []byte("app"), "password": []byte("installed-pw")},
	})
	require.NoError(t, p.Restore(context.Background(), cs, m))
	assert.Equal(t, "installed-pw", p.Conns[Postgres]["password"])
	assert.Contains(t, p.Conns[Postgres]["url"], ":installed-pw@")
	assert.Contains(t, p.Outputs[0].Data["POSTGRES_URL"], ":installed-pw@")

	other := &Marks{}
	q, err := New(&Spec{Postgres: &PostgresSpec{}}, other.Password)
	require.NoError(t, err)
	assert.Error(t, q.Restore(context.Background(), kubefake.NewClientset(), other), "nothing installed: an error")
}
