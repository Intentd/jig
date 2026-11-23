package kubectl

import (
	"bufio"
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/tools/term"
)

// LogSource is pods whose logs are followed: by label selector, in
// Namespace or every namespace when it is empty, or every pod in
// Namespace. Lines are prefixed by Name, or by the pod's name when Name is
// empty.
type LogSource struct {
	Name      string
	Namespace string
	Selector  string
}
type LogSources []LogSource

// colorOf is name's color from term's palette: the same on every run,
// whatever else runs.
func colorOf(name string) func(string) string {
	palette := term.Palette()
	h := fnv.New32a()
	h.Write([]byte(name))
	c := palette[h.Sum32()%uint32(len(palette))]
	return func(s string) string { return term.Colorize(c, s) }
}

// StreamOptions shape what StreamLogs prints: Follow streams until ctx ends (and
// follows pods that come later); without, each running pod's log so far,
// then return. Tail is how many lines from the end (0: all); Since how far
// back, in seconds (0: from the start).
type StreamOptions struct {
	Follow bool
	Tail   int64
	Since  int64
}

// follower prints the lines of the pods it follows, each once.
type follower struct {
	cs   kubernetes.Interface
	w    io.Writer
	opts StreamOptions
	// copies are the copies under way, when not following: StreamLogs waits.
	copies sync.WaitGroup
	mu     sync.Mutex
	pad    int
	// followed are the containers being followed, by pod UID.
	followed map[string]bool
}

// FollowLogs follows the logs of the sources' pods to w until ctx ends,
// each line prefixed and colored by its name: every container of a running
// pod, from its start, and the pods that come later (a rollout, a restart),
// as the cluster reports them. A pod a selector source has is left out of
// a namespace-wide one.
func FollowLogs(ctx context.Context, cs kubernetes.Interface, sources LogSources, w io.Writer) {
	StreamLogs(ctx, cs, sources, StreamOptions{Follow: true}, w)
}

// StreamLogs prints the logs of the sources' pods to w, prefixed and
// colored as FollowLogs does, shaped by o: following them until ctx ends,
// or each running pod's log so far. (Logs reads one pod's log for a check.)
func StreamLogs(ctx context.Context, cs kubernetes.Interface, sources LogSources, o StreamOptions, w io.Writer) {
	f := &follower{cs: cs, w: w, opts: o, followed: map[string]bool{}}
	for _, s := range sources {
		f.pad = max(f.pad, len(s.Name))
	}
	var wg sync.WaitGroup
	for _, s := range sources {
		var others []labels.Selector
		if s.Selector == "" {
			for _, o := range sources {
				if o.Selector != "" && (o.Namespace == s.Namespace || o.Namespace == "") {
					if sel, err := labels.Parse(o.Selector); err == nil {
						others = append(others, sel)
					}
				}
			}
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if o.Follow {
				f.watch(ctx, s, others)
				return
			}
			f.once(ctx, s, others)
		}()
	}
	wg.Wait()
	f.copies.Wait()
}

// once prints the logs of s's running pods so far.
func (f *follower) once(ctx context.Context, s LogSource, others []labels.Selector) {
	list, err := f.cs.CoreV1().Pods(s.Namespace).List(ctx, metav1.ListOptions{LabelSelector: s.Selector})
	if err != nil {
		return
	}
	for i := range list.Items {
		f.start(ctx, s, &list.Items[i], others)
	}
}

// watch follows s's pods as they come, watching again when the watch ends,
// until ctx ends. Pods others match are left to them.
func (f *follower) watch(ctx context.Context, s LogSource, others []labels.Selector) {
	pods := f.cs.CoreV1().Pods(s.Namespace)
	for ctx.Err() == nil {
		list, err := pods.List(ctx, metav1.ListOptions{LabelSelector: s.Selector})
		if err != nil {
			return
		}
		for i := range list.Items {
			f.start(ctx, s, &list.Items[i], others)
		}
		wt, err := pods.Watch(ctx, metav1.ListOptions{LabelSelector: s.Selector, ResourceVersion: list.ResourceVersion})
		if err != nil {
			return
		}
		for ev := range wt.ResultChan() {
			if p, ok := ev.Object.(*corev1.Pod); ok && (ev.Type == watch.Added || ev.Type == watch.Modified) {
				f.start(ctx, s, p, others)
			}
		}
		wt.Stop()
	}
}

// start follows each container of p once it runs, unless another source
// has it.
func (f *follower) start(ctx context.Context, s LogSource, p *corev1.Pod, others []labels.Selector) {
	if p.Status.Phase != corev1.PodRunning || p.DeletionTimestamp != nil {
		return
	}
	for _, sel := range others {
		if sel.Matches(labels.Set(p.Labels)) {
			return
		}
	}
	for _, c := range p.Spec.Containers {
		name := s.Name
		if name == "" {
			name = p.Name
		}
		if len(p.Spec.Containers) > 1 {
			name += "/" + c.Name
		}
		f.mu.Lock()
		key := string(p.UID) + "/" + c.Name
		if f.followed[key] {
			f.mu.Unlock()
			continue
		}
		f.followed[key] = true
		f.pad = max(f.pad, len(name))
		f.mu.Unlock()
		f.copies.Add(1)
		go func() {
			defer f.copies.Done()
			f.copy(ctx, p.Namespace, p.Name, c.Name, name)
		}()
	}
}

// copy copies one container's log, line by line, prefixed.
func (f *follower) copy(ctx context.Context, ns, pod, container, name string) {
	opts := &corev1.PodLogOptions{Container: container, Follow: f.opts.Follow}
	if f.opts.Tail > 0 {
		opts.TailLines = &f.opts.Tail
	}
	if f.opts.Since > 0 {
		opts.SinceSeconds = &f.opts.Since
	}
	stream, err := f.cs.CoreV1().Pods(ns).GetLogs(pod, opts).Stream(ctx)
	if err != nil {
		return
	}
	defer stream.Close()
	color := colorOf(name)
	sc := bufio.NewScanner(stream)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		f.mu.Lock()
		prefix := name + strings.Repeat(" ", max(0, f.pad-len(name)))
		fmt.Fprintf(f.w, "%s %s %s\n", color(prefix), color("|"), sc.Text())
		f.mu.Unlock()
	}
}
