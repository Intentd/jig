package kubectl

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/assert"
	"github.com/intentd/tools/resolver/env"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
)

const portForwardTimeout = 15 * time.Second

func readPortForward(ctx context.Context, cs kubernetes.Interface, cfg *rest.Config, e spec.KubectlPortForward, env env.Resolver, workDir string) (string, error) {
	e.Path = e.RequestPath()
	ns := defaultOr(e.Namespace)

	// Resolve to a pod — the k8s portforward API operates on pods, not services.
	var pod, podNs string
	if e.LeaderElection != nil {
		p, ln, err := resolveLeaderHolder(ctx, cs, e.LeaderElection, ns)
		if err != nil {
			return "", fmt.Errorf("port-forward: %w", err)
		}
		pod, podNs = p, ln
	} else if e.Service != "" {
		p, err := resolveServicePod(ctx, cs, ns, e.Service)
		if err != nil {
			return "", fmt.Errorf("port-forward svc/%s: %w", e.Service, err)
		}
		pod, podNs = p, ns
	} else {
		pod, podNs = e.Pod, ns
	}

	raw, err := doPortForwardGoRaw(ctx, cfg, workDir, podNs, pod, e, env)
	if err != nil {
		return raw, err
	}
	if e.StatusCode != 0 {
		got, _ := strconv.Atoi(strings.TrimSpace(raw))
		if got != e.StatusCode {
			return raw, fmt.Errorf("port-forward pod/%s%s: expected HTTP %d, got %s", pod, e.Path, e.StatusCode, raw)
		}
		return raw, nil
	}
	return raw, assertPortForwardOutput(ctx, workDir, raw, e, "pod/"+pod)
}

// resolveServicePod returns a pod the service would send traffic to: running,
// ready, and not being deleted. Right after a rollout the old pods still run
// while they terminate; forwarding to one would see the old workload.
func resolveServicePod(ctx context.Context, cs kubernetes.Interface, ns, svcName string) (string, error) {
	svc, err := cs.CoreV1().Services(ns).Get(ctx, svcName, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("get service %s: %w", svcName, err)
	}
	if len(svc.Spec.Selector) == 0 {
		return "", fmt.Errorf("service %s has no selector", svcName)
	}
	var parts []string
	for k, v := range svc.Spec.Selector {
		parts = append(parts, k+"="+v)
	}
	pods, err := cs.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: strings.Join(parts, ",")})
	if err != nil {
		return "", fmt.Errorf("list pods for %s: %w", svcName, err)
	}
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodRunning && p.DeletionTimestamp == nil && podReady(p) {
			return p.Name, nil
		}
	}
	return "", fmt.Errorf("no ready pod for service %s", svcName)
}

// podReady reports whether p's Ready condition is true.
func podReady(p corev1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// doPortForwardGoRaw opens a Go port-forward to a pod, makes an HTTP request,
// and returns the raw response body (or status code string when e.StatusCode != 0).
func doPortForwardGoRaw(ctx context.Context, cfg *rest.Config, workDir, ns, pod string, e spec.KubectlPortForward, env env.Resolver) (string, error) {
	localPort, err := freeLocalPort()
	if err != nil {
		return "", fmt.Errorf("port-forward: free port: %w", err)
	}

	pfURL := fmt.Sprintf("%s/api/v1/namespaces/%s/pods/%s/portforward", cfg.Host, ns, pod)
	req, err := http.NewRequest(http.MethodPost, pfURL, nil)
	if err != nil {
		return "", fmt.Errorf("port-forward url: %w", err)
	}
	transport, upgrader, err := spdy.RoundTripperFor(cfg)
	if err != nil {
		return "", fmt.Errorf("port-forward transport: %w", err)
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req.URL)

	stopChan := make(chan struct{})
	readyChan := make(chan struct{}, 1)
	fw, err := portforward.New(dialer,
		[]string{fmt.Sprintf("%s:%d", localPort, e.Port)},
		stopChan, readyChan, io.Discard, io.Discard,
	)
	if err != nil {
		return "", fmt.Errorf("port-forward: %w", err)
	}

	fwErrCh := make(chan error, 1)
	go func() { fwErrCh <- fw.ForwardPorts() }()
	defer close(stopChan)

	select {
	case <-readyChan:
	case err := <-fwErrCh:
		return "", fmt.Errorf("port-forward pod/%s: %w", pod, err)
	case <-time.After(portForwardTimeout):
		return "", fmt.Errorf("port-forward pod/%s: timed out waiting for ready", pod)
	case <-ctx.Done():
		return "", ctx.Err()
	}

	if e.Path == "" {
		return "", nil
	}

	if e.Wait != "" {
		if d, err := parseTimeDuration(e.Wait); err == nil && d > 0 {
			select {
			case <-time.After(d):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
	}

	method := e.Method
	if method == "" {
		method = "GET"
	}
	reqURL := fmt.Sprintf("http://localhost:%s%s", localPort, e.Path)
	sp := startSpinner(fmt.Sprintf("%s %s (→ pod/%s)", method, reqURL, pod))

	var reqBody io.Reader
	switch {
	case e.Body != "" && e.BodyFile != "":
		sp.Stop()
		return "", fmt.Errorf("port-forward %s: body and bodyFile are mutually exclusive", e.Path)
	case e.Body != "":
		reqBody = strings.NewReader(e.Body)
	case e.BodyFile != "":
		p, err := toAbs(e.BodyFile, workDir)
		if err != nil {
			sp.Stop()
			return "", err
		}
		raw, err := readLocal(p)
		if err != nil {
			sp.Stop()
			return "", fmt.Errorf("port-forward %s: bodyFile %q: %w", e.Path, e.BodyFile, err)
		}
		// A file is read now, so its ${NAME} is expanded here; the rest of
		// the check was resolved before it ran.
		reqBody = strings.NewReader(env.Expand(string(raw)))
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, reqURL, reqBody)
	if err != nil {
		sp.Stop()
		return "", fmt.Errorf("port-forward request: %w", err)
	}
	for k, v := range e.Headers {
		httpReq.Header.Set(k, v)
	}
	// Header names are case-insensitive: a declared content-type, in any
	// case, wins over the one the file's extension suggests.
	if e.BodyFile != "" && httpReq.Header.Get("Content-Type") == "" {
		if ct := guessContentType(e.BodyFile); ct != "" {
			httpReq.Header.Set("Content-Type", ct)
		}
	}
	resp, err := http.DefaultClient.Do(httpReq)
	sp.Stop()
	if err != nil {
		return "", fmt.Errorf("port-forward %s: %w", reqURL, err)
	}
	defer resp.Body.Close()

	if e.StatusCode != 0 {
		return strconv.Itoa(resp.StatusCode), nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("port-forward %s: reading response: %w", reqURL, err)
	}
	return strings.TrimSpace(string(body)), nil
}

// assertPortForwardOutput applies json/jq/yq extraction and assertions to raw curl output.
func assertPortForwardOutput(ctx context.Context, workDir, raw string, e spec.KubectlPortForward, target string) error {
	out, err := applyExtract(ctx, assert.ExtractRequest{
		WorkDir:   workDir,
		Output:    raw,
		Extractor: e.Extractor,
	})

	if err != nil {
		return fmt.Errorf("kubectl port-forward %s%s: %w", target, e.Path, err)
	}

	if err := assertOutput(out, e.TextAssertion, e.Assert, fmt.Sprintf("kubectl port-forward %s%s", target, e.Path)); err != nil {
		return err
	}
	return nil
}

func guessContentType(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".json":
		return "application/json"
	case ".yaml", ".yml":
		return "application/yaml"
	default:
		return "" // let the server guess; or default to json
	}
}

// freeLocalPort finds an available local TCP port by binding to :0 and releasing it.
func freeLocalPort() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer l.Close()
	_, port, err := net.SplitHostPort(l.Addr().String())
	return port, err
}

// Forward forwards localhost to a ready pod of the Service, on the pod port
// the Service's port targets, until stop is called or ctx ends: the UI's
// forward, which stays open. It listens on local, or the next free port
// after it when that one is taken, and returns the port it listens on.
func Forward(ctx context.Context, cs kubernetes.Interface, cfg *rest.Config, ns, service string, port, local int) (int, func(), error) {
	listen := freePortFrom(local)
	f, err := forwardService(ctx, cs, cfg, ns, service, port, listen)
	if err != nil {
		return 0, nil, err
	}
	return listen, f.stop, nil
}

// forward is one open forward to a pod.
type forward struct {
	pod  string
	stop func()
	// ended is closed when the forward ends: stopped, or its connection lost.
	ended chan struct{}
}

// forwardService opens a forward from listen to a ready pod of the Service.
func forwardService(ctx context.Context, cs kubernetes.Interface, cfg *rest.Config, ns, service string, port, listen int) (*forward, error) {
	pod, err := resolveServicePod(ctx, cs, ns, service)
	if err != nil {
		return nil, fmt.Errorf("port-forward svc/%s: %w", service, err)
	}
	target, err := targetPort(ctx, cs, ns, service, pod, port)
	if err != nil {
		return nil, fmt.Errorf("port-forward svc/%s: %w", service, err)
	}
	f, err := openForward(ctx, cfg, ns, pod, listen, target)
	if err != nil {
		return nil, fmt.Errorf("port-forward svc/%s: %w", service, err)
	}
	return f, nil
}

// openForward forwards localhost:listen to pod's port.
func openForward(ctx context.Context, cfg *rest.Config, ns, pod string, listen, port int) (*forward, error) {
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/v1/namespaces/%s/pods/%s/portforward", cfg.Host, ns, pod), nil)
	if err != nil {
		return nil, fmt.Errorf("url: %w", err)
	}
	transport, upgrader, err := spdy.RoundTripperFor(cfg)
	if err != nil {
		return nil, fmt.Errorf("transport: %w", err)
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req.URL)
	stopChan, readyChan := make(chan struct{}), make(chan struct{}, 1)
	fw, err := portforward.New(dialer, []string{fmt.Sprintf("%d:%d", listen, port)}, stopChan, readyChan, io.Discard, io.Discard)
	if err != nil {
		return nil, err
	}
	f := &forward{pod: pod, ended: make(chan struct{})}
	var once sync.Once
	f.stop = func() { once.Do(func() { close(stopChan) }) }
	errCh := make(chan error, 1)
	go func() {
		errCh <- fw.ForwardPorts()
		close(f.ended)
	}()
	select {
	case <-readyChan:
		return f, nil
	case err := <-errCh:
		return nil, err
	case <-time.After(portForwardTimeout):
		f.stop()
		return nil, fmt.Errorf("timed out waiting for ready")
	case <-ctx.Done():
		f.stop()
		return nil, ctx.Err()
	}
}

// targetPort is the pod's port that the Service's port sends to: the
// targetPort as a number, or the container port it names, or the port
// itself when none is set.
func targetPort(ctx context.Context, cs kubernetes.Interface, ns, service, pod string, port int) (int, error) {
	svc, err := cs.CoreV1().Services(ns).Get(ctx, service, metav1.GetOptions{})
	if err != nil {
		return 0, err
	}
	for _, p := range svc.Spec.Ports {
		if int(p.Port) != port {
			continue
		}
		switch {
		case p.TargetPort.IntValue() > 0:
			return p.TargetPort.IntValue(), nil
		case p.TargetPort.StrVal != "":
			po, err := cs.CoreV1().Pods(ns).Get(ctx, pod, metav1.GetOptions{})
			if err != nil {
				return 0, err
			}
			for _, c := range po.Spec.Containers {
				for _, cp := range c.Ports {
					if cp.Name == p.TargetPort.StrVal {
						return int(cp.ContainerPort), nil
					}
				}
			}
			return 0, fmt.Errorf("port %d targets %q, which pod %s has no port named", port, p.TargetPort.StrVal, pod)
		}
		return port, nil
	}
	return 0, fmt.Errorf("no port %d", port)
}

// freePortFrom is port when it is free on localhost, else the next free one.
func freePortFrom(port int) int {
	for p := port; p < port+100; p++ {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			l.Close()
			return p
		}
	}
	free, _ := freeLocalPort()
	n, _ := strconv.Atoi(free)
	return n
}
