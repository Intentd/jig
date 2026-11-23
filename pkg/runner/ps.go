package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/jig/pkg/ui"
	kelkube "github.com/intentd/kel/kube"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/kubeclient"
	"github.com/intentd/tools/term"
)

// PsOptions configure Ps.
type PsOptions struct {
	// Services narrows the services listed, by name; none is every one.
	Services []string
	// Namespace narrows the services, data services and volumes to one
	// namespace; empty is every one.
	Namespace string
	// Selector narrows the services to those whose labels (
	// services.<name>.labels) match it, as kubectl -l; the data services and
	// volumes, which don't carry them, are left out.
	Selector string
	// Context is the kubectl context; empty, the record's, else the
	// current one.
	Context string
}

// Status is what jig ps shows: the record, then what of it is in the
// cluster, found by the labels jig stamps.
type Status struct {
	Name string `json:"name"`
	// State is up, down (its cluster kept), failed (stopped at Failed),
	// gone (its context is no longer in the kubeconfig) or none.
	State          string          `json:"state"`
	Failed         string          `json:"failed,omitempty"`
	Context        string          `json:"context,omitempty"`
	Cluster        string          `json:"cluster,omitempty"`
	CreatedCluster bool            `json:"createdCluster,omitempty"`
	At             *time.Time      `json:"at,omitempty"`
	Services       []ServiceStatus `json:"services,omitempty"`
	Data           []DataNS        `json:"data,omitempty"`
	Volumes        []VolumeStatus  `json:"volumes,omitempty"`
	UI             bool            `json:"ui,omitempty"`
	// empty is what the text says when nothing is listed, by how the
	// listing was narrowed.
	empty string
}

// The states of a Status.
const (
	StateUp     = "up"
	StateDown   = "down"
	StateFailed = "failed"
	StateGone   = "gone"
	StateNone   = "none"
)

// ServiceStatus is one service's Deployment. Missing is a service the jig
// deploys that isn't in the cluster while it is up.
type ServiceStatus struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	Ready     int32  `json:"ready"`
	Desired   int32  `json:"desired"`
	// Updated are the pods on the current template, ready or not.
	Updated  int32    `json:"updated"`
	Restarts int64    `json:"restarts"`
	Image    string   `json:"image,omitempty"`
	Ports    []string `json:"ports,omitempty"`
	// Reason is why a pod isn't running: CrashLoopBackOff, OOMKilled,
	// ImagePullBackOff, Pending. Restarts are the most of any one pod's.
	Reason string `json:"reason,omitempty"`
	// Failing is a pod failing now, as KEL's hasCrashingPod reads it; a
	// Reason without it is on its way (ContainerCreating, Pending).
	Failing bool `json:"failing,omitempty"`
	Missing bool `json:"missing,omitempty"`
}

// DataNS is one namespace of the data services' instances.
type DataNS struct {
	Namespace string `json:"namespace"`
	Ready     int    `json:"ready"`
	Pods      int    `json:"pods"`
}

// VolumeStatus is one named volume's claim.
type VolumeStatus struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Phase     string `json:"phase"`
	Size      string `json:"size,omitempty"`
}

// Ps is the status of what d stood up: its record, and its services,
// data services, volumes and UI in the cluster.
func Ps(ctx context.Context, d *spec.Declaration, o PsOptions) (*Status, error) {
	st := &Status{Name: d.Name, State: StateNone}
	cs, rec, err := recordedClient(d, o.Context)
	if rec != nil {
		st.Context, st.Cluster, st.CreatedCluster, st.UI = rec.Context, rec.Cluster, rec.CreatedCluster, rec.UI
		at := rec.At
		st.At = &at
		switch {
		case rec.Down:
			st.State = StateDown
		case rec.Failed != "":
			st.State, st.Failed = StateFailed, rec.Failed
		default:
			st.State = StateUp
		}
	}
	if errors.Is(err, kubeclient.ErrNoContext) {
		st.State = StateGone
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	sel := spec.LabelSelector(d.Name)
	if st.Services, err = servicesStatus(ctx, cs, d, sel, o.Services, o.Selector, st.State == StateUp); err != nil {
		return nil, err
	}
	if o.Selector != "" {
		st.empty = "no service has labels matching " + o.Selector
		return st, nil
	}
	if st.Data, err = dataStatus(ctx, cs, sel); err != nil {
		return nil, err
	}
	if st.Volumes, err = volumesStatus(ctx, cs, sel); err != nil {
		return nil, err
	}
	if ns := o.Namespace; ns != "" {
		st.empty = "nothing of it is in namespace " + ns
		st.Services = slices.DeleteFunc(st.Services, func(s ServiceStatus) bool { return s.Namespace != ns })
		st.Data = slices.DeleteFunc(st.Data, func(e DataNS) bool { return e.Namespace != ns })
		st.Volumes = slices.DeleteFunc(st.Volumes, func(v VolumeStatus) bool { return v.Namespace != ns })
	}
	if !st.UI {
		_, err := cs.AppsV1().Deployments(ui.Namespace).Get(ctx, ui.Service, metav1.GetOptions{})
		st.UI = err == nil && rec != nil
	}
	return st, nil
}

// servicesStatus is each service's Deployment, by its label, in the jig's
// order; a service the jig deploys and the cluster hasn't is Missing when
// it is up.
func servicesStatus(ctx context.Context, cs kubernetes.Interface, d *spec.Declaration, sel string, only []string, selector string, up bool) ([]ServiceStatus, error) {
	matches, err := serviceSelector(selector)
	if err != nil {
		return nil, err
	}
	deps, err := cs.AppsV1().Deployments("").List(ctx, metav1.ListOptions{LabelSelector: withSelector(sel+","+spec.LabelPart+"="+spec.PartService, selector)})
	if err != nil {
		return nil, err
	}
	byName := map[string]*appsv1.Deployment{}
	for i := range deps.Items {
		byName[deps.Items[i].Labels[spec.LabelService]] = &deps.Items[i]
	}
	declared, _ := d.EffectiveDeployServices(d.Name, nil)
	var names []string
	ports := map[string][]string{}
	namespaces := map[string]string{}
	for _, svc := range declared {
		if !matches(cluster.WithLabels(spec.ServiceLabels(d.Name, svc.Name), svc.Labels)) {
			continue
		}
		names = append(names, svc.Name)
		namespaces[svc.Name] = svc.Deploy.Namespace
		if namespaces[svc.Name] == "" {
			namespaces[svc.Name] = "default"
		}
		for _, p := range svc.Deploy.Ports {
			if p.Forwarded() {
				ports[svc.Name] = append(ports[svc.Name], fmt.Sprintf("%d→%d", p.Host, p.Port))
			}
		}
	}
	for n := range byName {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	for _, s := range only {
		if !slices.Contains(names, s) {
			return nil, fmt.Errorf("%s has no service %q: it has %s", d.Name, s, orNone(names))
		}
	}
	var out []ServiceStatus
	for _, n := range names {
		if len(only) > 0 && !slices.Contains(only, n) {
			continue
		}
		dep, ok := byName[n]
		if !ok {
			if up {
				out = append(out, ServiceStatus{Name: n, Namespace: namespaces[n], Ports: ports[n], Missing: true})
			}
			continue
		}
		s := ServiceStatus{Name: n, Namespace: dep.Namespace, Ready: dep.Status.ReadyReplicas, Desired: 1, Ports: ports[n]}
		if dep.Spec.Replicas != nil {
			s.Desired = *dep.Spec.Replicas
		}
		s.Updated = dep.Status.UpdatedReplicas
		if c := dep.Spec.Template.Spec.Containers; len(c) > 0 {
			s.Image = c[0].Image
		}
		if dep.Spec.Selector != nil {
			// KEL's reading of pods, as a check's would be.
			pods, err := cs.CoreV1().Pods(dep.Namespace).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(dep.Spec.Selector)})
			if err == nil {
				// A pod on its way out (a rollout's old one) isn't how it is.
				pods.Items = slices.DeleteFunc(pods.Items, func(p corev1.Pod) bool { return p.DeletionTimestamp != nil })
				s.Restarts = kelkube.PodMaxRestarts(pods)
				s.Failing = kelkube.HasCrashingPod(pods)
				if reasons := kelkube.PodContainerReasons(pods); len(reasons) > 0 {
					s.Reason = strings.Join(reasons, ", ")
				} else if slices.Contains(kelkube.PodPhases(pods), string(corev1.PodPending)) {
					s.Reason = string(corev1.PodPending)
				}
			}
		}
		// A rollout under way, as kubectl rollout status reads it: pods of
		// the old template still there (a stuck new pod counts as updated).
		// READY counts the old pods that serve, and the reason is the new
		// pods'. KEL reads the Deployment's conditions: failed once its
		// progress deadline has passed.
		if s.Updated < s.Desired || dep.Status.Replicas > dep.Status.UpdatedReplicas || dep.Status.ObservedGeneration < dep.Generation {
			rollout := "rolling out"
			if kelkube.ConditionsState(dep) == kelkube.StateFailed {
				rollout = "rollout failed"
				s.Failing = true
			}
			switch {
			case s.Reason != "" && s.Ready > 0:
				s.Reason = rollout + ": " + s.Reason + " (the old pods serve)"
			case s.Reason != "":
				s.Reason = rollout + ": " + s.Reason
			default:
				s.Reason = rollout
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// dataStatus is each namespace of the data services' Secrets, and how
// many of its pods are ready.
func dataStatus(ctx context.Context, cs kubernetes.Interface, sel string) ([]DataNS, error) {
	secrets, err := cs.CoreV1().Secrets("").List(ctx, metav1.ListOptions{LabelSelector: sel + "," + spec.LabelPart + "=" + spec.PartData})
	if err != nil {
		return nil, err
	}
	var namespaces []string
	for _, s := range secrets.Items {
		if !slices.Contains(namespaces, s.Namespace) {
			namespaces = append(namespaces, s.Namespace)
		}
	}
	sort.Strings(namespaces)
	var out []DataNS
	for _, ns := range namespaces {
		e := DataNS{Namespace: ns}
		if pods, err := cs.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{}); err == nil {
			// A Job's pod that finished isn't one to be ready.
			pods.Items = slices.DeleteFunc(pods.Items, func(p corev1.Pod) bool { return p.Status.Phase == corev1.PodSucceeded })
			e.Pods, e.Ready = len(pods.Items), kelkube.ReadyPodCount(pods)
		}
		out = append(out, e)
	}
	return out, nil
}

// volumesStatus is each named volume's claim.
func volumesStatus(ctx context.Context, cs kubernetes.Interface, sel string) ([]VolumeStatus, error) {
	pvcs, err := cs.CoreV1().PersistentVolumeClaims("").List(ctx, metav1.ListOptions{LabelSelector: sel + "," + spec.LabelPart + "=" + spec.PartVolume})
	if err != nil {
		return nil, err
	}
	var out []VolumeStatus
	for _, c := range pvcs.Items {
		v := VolumeStatus{Name: c.Name, Namespace: c.Namespace, Phase: string(c.Status.Phase)}
		if q, ok := c.Status.Capacity[corev1.ResourceStorage]; ok {
			v.Size = q.String()
		} else if q, ok := c.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
			v.Size = q.String()
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Namespace+"/"+out[i].Name < out[j].Namespace+"/"+out[j].Name
	})
	return out, nil
}

// Write writes st as format: "json", or text (the default).
func (st *Status) Write(w io.Writer, format string) error {
	if format == "json" {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(st)
	}
	if format != "" && format != "text" {
		return fmt.Errorf("format %q: want text or json", format)
	}
	st.writeText(w)
	return nil
}

func (st *Status) writeText(w io.Writer) {
	head := term.Bold(st.Name) + "  "
	switch st.State {
	case StateNone:
		fmt.Fprintf(w, "%snot up: jig up stands it up\n", head)
		return
	case StateGone:
		fmt.Fprintf(w, "%s%s: its context %s is no longer in the kubeconfig (the cluster was deleted outside jig); jig down --clean forgets it\n", head, term.Yellow("gone"), st.Context)
		return
	case StateUp:
		head += term.Green("up")
	case StateDown:
		head += term.Dim("down")
	case StateFailed:
		head += term.Red("failed at " + st.Failed)
	}
	if st.At != nil {
		head += term.Dim(fmt.Sprintf(" since %s (%s)", st.At.Local().Format("Jan 2 15:04"), age(time.Since(*st.At))))
	}
	if st.Context != "" {
		head += "   " + term.Dim("context ") + st.Context
	}
	if st.Cluster != "" {
		head += "   " + term.Dim("cluster ") + st.Cluster
		if st.CreatedCluster {
			head += term.Dim(" (created by jig)")
		}
	}
	fmt.Fprintln(w, head)
	if st.State == StateDown {
		fmt.Fprintln(w, term.Dim("its cluster is kept: jig up stands it up there; jig down --clean deletes it when jig created it"))
	}

	if st.State != StateDown && len(st.Services)+len(st.Data)+len(st.Volumes) == 0 {
		empty := st.empty
		if empty == "" {
			empty = "nothing of it is in the cluster"
		}
		fmt.Fprintln(w, term.Dim("\n"+empty))
	}
	if len(st.Services) > 0 {
		t := table{header: []string{"SERVICE", "NAMESPACE", "READY", "RESTARTS", "IMAGE", "PORTS", ""}}
		for _, s := range st.Services {
			ports := strings.Join(s.Ports, " ")
			if s.Missing {
				t.add([]string{s.Name, s.Namespace, "", "", "", ports, "missing: jig up deploys it again"}, term.Red)
				continue
			}
			ready := fmt.Sprintf("%d/%d", s.Ready, s.Desired)
			color := term.Green
			if s.Ready < s.Desired {
				color = term.Yellow
			}
			if s.Failing {
				color = term.Red
			}
			t.add([]string{s.Name, s.Namespace, ready, fmt.Sprint(s.Restarts), s.Image, ports, s.Reason}, color)
		}
		fmt.Fprintln(w)
		t.write(w)
	}
	if len(st.Data) > 0 {
		t := table{header: []string{"DATA SERVICES", "READY"}}
		for _, e := range st.Data {
			color := term.Green
			if e.Ready < e.Pods || e.Pods == 0 {
				color = term.Yellow
			}
			t.add([]string{e.Namespace, fmt.Sprintf("%d/%d", e.Ready, e.Pods)}, color)
		}
		fmt.Fprintln(w)
		t.write(w)
	}
	if len(st.Volumes) > 0 {
		t := table{header: []string{"VOLUME", "NAMESPACE", "STATUS", "SIZE"}}
		for _, v := range st.Volumes {
			color := term.Green
			if v.Phase != string(corev1.ClaimBound) {
				color = term.Yellow
			}
			t.add([]string{v.Name, v.Namespace, v.Phase, v.Size}, color)
		}
		fmt.Fprintln(w)
		t.write(w)
	}
	if st.UI {
		fmt.Fprintf(w, "\n%s  installed: jig ui opens it\n", term.Bold("UI"))
	}
}

// age is d as ps shows it: just now, then minutes, hours, days.
func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// table pads its columns by their plain text, then colors a row's status
// cells, so color codes don't throw the columns off.
type table struct {
	header []string
	rows   [][]string
	colors []func(string) string
}

func (t *table) add(row []string, color func(string) string) {
	t.rows = append(t.rows, row)
	t.colors = append(t.colors, color)
}

func (t *table) write(w io.Writer) {
	widths := make([]int, len(t.header))
	for _, r := range append([][]string{t.header}, t.rows...) {
		for i, c := range r {
			widths[i] = max(widths[i], len([]rune(c)))
		}
	}
	line := func(r []string, style func(int, string) string) {
		var b strings.Builder
		for i, c := range r {
			if i == len(r)-1 {
				b.WriteString(style(i, c))
				break
			}
			b.WriteString(style(i, c+strings.Repeat(" ", widths[i]-len([]rune(c))+3)))
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
	line(t.header, func(_ int, s string) string { return term.Dim(s) })
	for k, r := range t.rows {
		color := t.colors[k]
		line(r, func(i int, s string) string {
			switch {
			case i == 0:
				return term.Bold(s)
			case t.header[i] == "READY" || t.header[i] == "STATUS" || t.header[i] == "":
				return color(s)
			}
			return s
		})
	}
}
