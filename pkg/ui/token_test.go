package ui

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	authv1 "k8s.io/api/authentication/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/intentd/tools/kubeclient/kubefake"
)

// A token is asked for the UI's ServiceAccount, lasting TokenTTL.
func TestToken(t *testing.T) {
	cs := kubefake.NewClientset()
	var asked *authv1.TokenRequest
	cs.PrependReactor("create", "serviceaccounts", func(a k8stesting.Action) (bool, runtime.Object, error) {
		c := a.(k8stesting.CreateAction)
		if c.GetSubresource() != "token" {
			return false, nil, nil
		}
		asked = c.GetObject().(*authv1.TokenRequest)
		return true, &authv1.TokenRequest{Status: authv1.TokenRequestStatus{Token: "t0ken"}}, nil
	})
	tok, _, err := Token(context.Background(), cs)
	require.NoError(t, err)
	assert.Equal(t, "t0ken", tok)
	require.NotNil(t, asked)
	assert.Equal(t, int64(TokenTTL.Seconds()), *asked.Spec.ExpirationSeconds)
}
