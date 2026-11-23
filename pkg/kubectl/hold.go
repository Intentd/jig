package kubectl

import (
	"context"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// retryWait is how long a held forward waits before trying again to reach
// a ready pod, while there is none.
var retryWait = 2 * time.Second

// Hold forwards localhost to the Service, port to port, until ctx ends, and
// survives its pods: when the pod it forwards to is replaced (a rollout, a
// restart, jig up again), it reconnects to a ready one, on the same local
// port. It listens on local, or the next free port after it, and returns
// that port once the first forward is open; onChange, when set, is told
// each reconnect.
func Hold(ctx context.Context, cs kubernetes.Interface, cfg *rest.Config, ns, service string, port, local int, onChange func(pod string)) (int, error) {
	listen := freePortFrom(local)
	f, err := forwardService(ctx, cs, cfg, ns, service, port, listen)
	if err != nil {
		return 0, err
	}
	go func() {
		for {
			watchPod(ctx, cs, ns, f)
			f.stop()
			<-f.ended
			if ctx.Err() != nil {
				return
			}
			for {
				next, err := forwardService(ctx, cs, cfg, ns, service, port, listen)
				if err == nil {
					f = next
					if onChange != nil {
						onChange(f.pod)
					}
					break
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(retryWait):
				}
			}
		}
	}()
	return listen, nil
}

// watchPod returns once f's pod can no longer serve it (deleted,
// terminating, not ready), its forward ended, or ctx ended, as the cluster
// reports it: a watch on the pod, watched again when the watch ends.
func watchPod(ctx context.Context, cs kubernetes.Interface, ns string, f *forward) {
	pods := cs.CoreV1().Pods(ns)
	for {
		w, err := pods.Watch(ctx, metav1.ListOptions{FieldSelector: "metadata.name=" + f.pod})
		if err != nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				w.Stop()
				return
			case <-f.ended:
				w.Stop()
				return
			case ev, open := <-w.ResultChan():
				if !open {
					goto again
				}
				p, ok := ev.Object.(*corev1.Pod)
				if ev.Type == watch.Deleted || (ok && (p.DeletionTimestamp != nil || p.Status.Phase != corev1.PodRunning || !podReady(*p))) {
					w.Stop()
					return
				}
			}
		}
	again:
	}
}
