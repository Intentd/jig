package runner

import (
	"context"
	"fmt"

	"github.com/intentd/jig/pkg/kubectl"
)

// up is jig up: what a run does before its checks, left standing and
// recorded for jig down; no checks, no imports. Whatever stops it after the
// cluster is there leaves something standing: that is recorded too. In the
// foreground (not Detach) it then holds the forwards until interrupted, and
// takes it down, keeping the cluster.
func (r *runner) up(ctx context.Context) (retErr error) {
	o := r.o
	r.header()
	ownsCluster, err := r.setup()
	if o.DryRun {
		defer kubectl.SetDryRun(false)
	}
	if err != nil {
		return err
	}

	createdCluster := false
	if r.needsCluster {
		created, err := r.provideCluster(ctx, ownsCluster)
		if err != nil {
			return err
		}
		createdCluster = created
		defer func() {
			if !r.upRecorded {
				retErr = r.finishUp(ctx, createdCluster, setupPhase, retErr)
			}
		}()
		if err := r.install(ctx); err != nil {
			return err
		}
	}

	at, err := r.standUp(ctx)
	if err == nil {
		at, err = r.steps(ctx, nil)
	}
	if len(r.spec.Imports) > 0 {
		fmt.Println("→ Imports: not stood up by jig up; jig up each one")
	}
	if err := r.finishUp(ctx, createdCluster, at, err); err != nil {
		return err
	}
	if r.needsCluster {
		fmt.Printf("→ kubectl context left on %q\n", r.effectiveContext(context.Background()))
	}
	if o.Detach || !r.needsCluster {
		return nil
	}
	return r.hold(ctx)
}
