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

// claimVolumes makes the claim of each named volume services mount, in the
// image's namespace, before the images: one already there is used as it is
// (jig up again, or a jig down that kept it). Each is recorded as a volume:
// a run's teardown deletes it, jig down keeps it unless --volumes.
func (r *runner) claimVolumes(ctx context.Context, services cluster.Services) error {
	for _, svc := range services {
		ns := svc.Deploy.Namespace
		if ns == "" {
			ns = "default"
		}
		for _, v := range svc.Deploy.Volumes {
			if !v.Named() {
				continue
			}
			key := types.NamespacedName{Namespace: ns, Name: v.Source}
			if r.claimed[key] {
				continue
			}
			nv := r.spec.Volumes[v.Source]
			pvc, err := cluster.VolumeClaim(v.Source, ns, nv.Size, nv.StorageClass, spec.Labels(r.spec.Name, spec.PartVolume))
			if err != nil {
				return err
			}
			if _, err := r.cs.CoreV1().PersistentVolumeClaims(ns).Create(ctx, pvc, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
				return fmt.Errorf("service %s: volume %s: %w", svc.Name, v.Source, err)
			}
			if r.claimed == nil {
				r.claimed = map[types.NamespacedName]bool{}
			}
			r.claimed[key] = true
			r.undos = append(r.undos, post.Undo{
				Label:  "volume " + key.String(),
				Object: &post.Object{Kind: "PersistentVolumeClaim", Name: v.Source, Namespace: ns},
				Volume: true,
			})
		}
	}
	return nil
}
