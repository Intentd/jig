package runner

import (
	"context"
	"fmt"
	"k8s.io/apimachinery/pkg/types"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/intentd/jig/pkg/post"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
)

// applyNetworks makes one NetworkPolicy per network and namespace its
// services are in, once they are deployed: each lets a network's pods be
// reached only by pods on the same network. Nothing when no service names a
// network. Each policy is recorded, to remove at teardown and jig down.
func (r *runner) applyNetworks(ctx context.Context, services cluster.Services) error {
	for _, n := range spec.NetworkPolicies(r.spec.Name, r.spec, services) {
		key := types.NamespacedName{Namespace: n.Namespace, Name: n.Name}
		if r.networked[key] {
			continue
		}
		_, err := r.cs.NetworkingV1().NetworkPolicies(n.Namespace).Create(ctx, n, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			_, err = r.cs.NetworkingV1().NetworkPolicies(n.Namespace).Update(ctx, n, metav1.UpdateOptions{})
		}
		if err != nil {
			return fmt.Errorf("network policy %s: %w", key, err)
		}
		if r.networked == nil {
			r.networked = map[types.NamespacedName]bool{}
		}
		r.networked[key] = true
		r.undos = append(r.undos, post.Undo{
			Label:  "network " + key.String(),
			Object: &post.Object{Kind: "NetworkPolicy", Name: n.Name, Namespace: n.Namespace},
		})
	}
	return nil
}
