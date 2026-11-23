package runner

import (
	"bytes"
	"context"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/kubeclient/kubefake"
)

// A service ready, one crash-looping, one the jig declares but the cluster
// hasn't: missing, when up.
func TestServicesStatus(t *testing.T) {
	sel := &metav1.LabelSelector{MatchLabels: map[string]string{"app": "worker"}}
	one := int32(1)
	dep := func(name string, ready int32, selector *metav1.LabelSelector) *appsv1.Deployment {
		return &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "dev", Labels: spec.ServiceLabels("shop", name)},
			Spec: appsv1.DeploymentSpec{Replicas: &one, Selector: selector, Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: name, Image: name + ":dev"}}},
			}},
			Status: appsv1.DeploymentStatus{ReadyReplicas: ready, UpdatedReplicas: one},
		}
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "worker-1", Namespace: "dev", Labels: map[string]string{"app": "worker"}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{
			RestartCount: 3, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
		}}},
	}
	cs := kubefake.NewClientset(dep("api", 1, nil), dep("worker", 0, sel), pod)
	deploy := &cluster.ServiceDeploy{Ports: cluster.Ports{{Port: 8080, Host: 8081}}}
	d := &spec.Declaration{Name: "shop", Services: cluster.Services{
		{Name: "api", Image: "api:dev", Deploy: deploy, Labels: cluster.KeyValues{"tier": "backend"}},
		{Name: "worker", Image: "worker:dev", Deploy: &cluster.ServiceDeploy{Ports: cluster.Ports{{Port: 9000, Host: 9000}}}},
		{Name: "web", Image: "web:dev", Deploy: &cluster.ServiceDeploy{Ports: cluster.Ports{{Port: 80, Host: 80}}}},
	}}

	got, err := servicesStatus(context.Background(), cs, d, spec.LabelSelector("shop"), nil, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("services = %+v", got)
	}
	if a := got[0]; a.Name != "api" || a.Ready != 1 || a.Desired != 1 || a.Image != "api:dev" || strings.Join(a.Ports, " ") != "8081→8080" {
		t.Errorf("api = %+v", a)
	}
	if w := got[1]; w.Restarts != 3 || w.Reason != "CrashLoopBackOff" || !w.Failing {
		t.Errorf("worker = %+v", w)
	}
	if !got[2].Missing {
		t.Errorf("web = %+v, want missing", got[2])
	}

	// -l: the services whose declared labels match; web, missing, doesn't.
	cs2 := kubefake.NewClientset()
	picked, err := servicesStatus(context.Background(), cs2, d, spec.LabelSelector("shop"), nil, "tier=backend", true)
	if err != nil || len(picked) != 1 || picked[0].Name != "api" || !picked[0].Missing {
		t.Errorf("-l tier=backend: services = %+v, %v; want api, missing in an empty cluster", picked, err)
	}

	down, _ := servicesStatus(context.Background(), cs, d, spec.LabelSelector("shop"), nil, "", false)
	if len(down) != 2 {
		t.Errorf("down: services = %+v, want the two in the cluster", down)
	}
	if _, err := servicesStatus(context.Background(), cs, d, spec.LabelSelector("shop"), []string{"nope"}, "", true); err == nil || !strings.Contains(err.Error(), "api, worker, web") {
		t.Errorf("err = %v", err)
	}

	var out bytes.Buffer
	st := &Status{Name: "shop", State: StateUp, Services: got}
	if err := st.Write(&out, "text"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SERVICE", "CrashLoopBackOff", "missing: jig up deploys it again"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("text lacks %q:\n%s", want, out.String())
		}
	}
}

// A rollout stuck on its new pod while the old one serves: READY is the
// old pod's, the reason the new one's, said as a rollout's.
func TestServicesStatus_Rollout(t *testing.T) {
	one := int32(1)
	sel := &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api"}}
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "dev", Generation: 2, Labels: spec.ServiceLabels("shop", "api")},
		Spec:       appsv1.DeploymentSpec{Replicas: &one, Selector: sel},
		// The new pod counts as updated though it can't pull: two pods, one
		// of each template.
		Status: appsv1.DeploymentStatus{ObservedGeneration: 2, Replicas: 2, ReadyReplicas: 1, UpdatedReplicas: 1},
	}
	pod := func(name string, state corev1.ContainerState) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "dev", Labels: map[string]string{"app": "api"}},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{State: state}}},
		}
	}
	cs := kubefake.NewClientset(dep,
		pod("api-old", corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}),
		pod("api-new", corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff"}}))
	d := &spec.Declaration{Name: "shop"}
	got, err := servicesStatus(context.Background(), cs, d, spec.LabelSelector("shop"), nil, "", true)
	if err != nil || len(got) != 1 {
		t.Fatalf("services = %+v, %v", got, err)
	}
	if want := "rolling out: ImagePullBackOff (the old pods serve)"; got[0].Reason != want || got[0].Ready != 1 {
		t.Errorf("api = %+v, want ready 1 and reason %q", got[0], want)
	}
}

func TestStatusText_GoneAndNone(t *testing.T) {
	var out bytes.Buffer
	_ = (&Status{Name: "shop", State: StateGone, Context: "kind-x"}).Write(&out, "")
	_ = (&Status{Name: "shop", State: StateNone}).Write(&out, "")
	for _, want := range []string{"kind-x is no longer in the kubeconfig", "not up"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("lacks %q:\n%s", want, out.String())
		}
	}
}
