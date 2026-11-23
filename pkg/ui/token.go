package ui

import (
	"context"
	"fmt"
	"time"

	authv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// Token mints a token to sign in with, lasting TokenTTL.
func Token(ctx context.Context, cs kubernetes.Interface) (string, time.Time, error) {
	ttl := int64(TokenTTL.Seconds())
	tr, err := cs.CoreV1().ServiceAccounts(Namespace).CreateToken(ctx, Account,
		&authv1.TokenRequest{Spec: authv1.TokenRequestSpec{ExpirationSeconds: &ttl}}, metav1.CreateOptions{})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("ui: token: %w", err)
	}
	return tr.Status.Token, tr.Status.ExpirationTimestamp.Time, nil
}
