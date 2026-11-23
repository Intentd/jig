package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"k8s.io/client-go/kubernetes"

	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/post"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/jig/pkg/ui"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/fileio"
	"github.com/intentd/tools/kubeclient"
	"github.com/intentd/tools/term"
)

// Record is what jig up stood up, written beside the jig: jig down reads it
// back and undoes it, and jig run refuses while it is there.
type Record struct {
	Name string `json:"name"`
	// Context is the kubectl context it was stood up in.
	Context string `json:"context"`
	// Cluster is the kind cluster, and CreatedCluster whether jig created
	// it: only then does jig down --clean delete it.
	Cluster        string `json:"cluster,omitempty"`
	CreatedCluster bool   `json:"createdCluster,omitempty"`
	// UI is set when the UI was installed with it.
	UI bool `json:"ui,omitempty"`
	// Undos are what it did, in order: jig down undoes them in reverse.
	Undos post.Undos `json:"undos"`
	// Failed is where it stopped, when a step failed: what ran is recorded.
	Failed string `json:"failed,omitempty"`
	// Down is set once jig down tore it down and kept the cluster: the
	// record stays for the cluster, which jig up reuses and jig down
	// --clean deletes when jig created it. Down, it is not up.
	Down bool      `json:"down,omitempty"`
	At   time.Time `json:"at"`
}

// RecordPath is where jig up records d: .jig/up/<name>.json in its folder.
func RecordPath(d *spec.Declaration) string {
	name := d.Name
	if name == "" {
		name = spec.BinaryName
	}
	return filepath.Join(d.Dir, spec.DefaultDirectory, "up", name+".json")
}

// Standing is the record of d when it is up, "" when it is not (none, or
// torn down with its cluster kept).
func Standing(d *spec.Declaration) string {
	path := Recorded(d)
	if path == "" {
		return ""
	}
	if rec, err := ReadRecord(path); err == nil && rec.Down {
		return ""
	}
	return path
}

// Recorded is the record of d, up or down with its cluster kept; "" when
// there is none.
func Recorded(d *spec.Declaration) string {
	path := RecordPath(d)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	return ""
}

// ReadRecord reads the record at path.
func ReadRecord(path string) (*Record, error) {
	data, err := fileio.ReadLocal(path)
	if err != nil {
		return nil, err
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &rec, nil
}

// write writes the record at path.
func (rec *Record) write(path string) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// DownOptions configure jig down.
type DownOptions struct {
	// Clean deletes the cluster too, when jig created it.
	Clean bool
	// Volumes deletes the named volumes and the data services too:
	// without, they are kept, with the namespaces they are in and the data
	// services' passwords, for the next jig up.
	Volumes bool
	// KindBinDir is where the kind binary is kept ("" is kind's default).
	KindBinDir string
}

// Down tears down what the record at path stood up, newest first, in the
// context it was stood up in, then removes the record. The cluster stays
// unless o.Clean and jig created it.
func Down(ctx context.Context, path string, o DownOptions) error {
	rec, err := ReadRecord(path)
	if err != nil {
		return err
	}
	// A context the kubeconfig no longer has: its cluster was deleted
	// outside jig, and there is nothing left to tear down.
	if rec.Context != "" {
		if _, err := kubeclient.RESTConfig(rec.Context); errors.Is(err, kubeclient.ErrNoContext) {
			if !o.Clean {
				return fmt.Errorf("%s's context %s is gone, and what it stood up with it: jig down --clean forgets it", rec.Name, rec.Context)
			}
			fmt.Printf("→ Context %s is gone, and its cluster with it: forgetting %s\n", rec.Context, rec.Name)
			return os.Remove(path)
		}
	}
	deleteCluster := o.Clean && rec.CreatedCluster && rec.Cluster != ""
	if o.Clean && !deleteCluster {
		fmt.Printf("%s --clean: keeping the cluster of %s, which jig didn't create; tearing down what it stood up\n", term.WarningMark(), or(rec.Context, "the current context"))
		if name, ok := strings.CutPrefix(rec.Context, "kind-"); ok {
			fmt.Printf("  to delete it yourself: kind delete cluster --name %s\n", name)
		}
	}
	if rec.Context != "" {
		if out, err := kubectl.UseContext(ctx, rec.Context); err != nil {
			return fmt.Errorf("switching to context %s: %w\n%s", rec.Context, err, out)
		}
	}
	var errs []error
	if rec.UI {
		sp := startSpinner("Removing the UI...")
		cs, err := clientset()
		if err == nil {
			err = ui.Uninstall(ctx, cs)
		}
		if err != nil {
			sp.Failure()
			errs = append(errs, err)
		} else {
			sp.Success()
		}
	}
	undo, kept := rec.Undos, post.Undos(nil)
	// Volumes and data services go with --volumes, or with the cluster.
	if !o.Volumes && !deleteCluster {
		undo, kept = keepData(rec.Undos)
		if n := countVolumes(kept); n > 0 {
			fmt.Printf("→ Keeping %d volume(s) (jig down --volumes deletes them)\n", n)
		}
		if keepsData(kept) {
			fmt.Println("→ Keeping the data services, still running, with their data (jig down --volumes deletes them)")
		}
	}
	post.Teardown(ctx, undo)
	if deleteCluster {
		fmt.Printf("→ Deleting cluster '%s'...\n", rec.Cluster)
		if err := cluster.DeleteKind(ctx, rec.Cluster, cluster.KindOptions{BinDir: o.KindBinDir}); err != nil {
			errs = append(errs, fmt.Errorf("deleting cluster: %w", err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if !deleteCluster && (rec.CreatedCluster && rec.Cluster != "" || len(kept) > 0) {
		// The cluster stays, and the record with it while it holds
		// something: the cluster jig created (which jig up reuses and jig
		// down --clean deletes), or the volumes kept (which jig down
		// --volumes deletes).
		down := &Record{Name: rec.Name, Context: rec.Context, Cluster: rec.Cluster, CreatedCluster: rec.CreatedCluster, Undos: kept, Down: true, At: time.Now()}
		return down.write(path)
	}
	return os.Remove(path)
}

// finishUp writes the record of what up stood up, failed or not, and says
// where it stands.
func (r *runner) finishUp(ctx context.Context, createdCluster bool, at string, stepErr error) error {
	r.upRecorded = true
	rec := &Record{
		Name: r.spec.Name, Context: r.effectiveContext(ctx),
		CreatedCluster: createdCluster, UI: r.uiOn, Undos: r.undos, Failed: at, At: time.Now(),
	}
	if r.needsCluster && r.o.Context == "" && !r.o.UseCurrent {
		rec.Cluster = r.clusterName()
	}
	if k := r.o.kept; k != nil {
		// Down with its cluster kept: what it kept (volumes, their
		// namespaces) is this jig's still.
		rec.Cluster, rec.CreatedCluster = k.Cluster, k.CreatedCluster
		rec.Undos = merge(k.Undos, r.undos)
	}
	if old := r.o.again; old != nil {
		// Up again: the cluster is the one stood up first, and what to undo
		// is what was there and what is new.
		rec.Cluster, rec.CreatedCluster = old.Cluster, old.CreatedCluster
		rec.UI = rec.UI || old.UI
		rec.Undos = merge(old.Undos, r.undos)
	}
	path := RecordPath(r.spec)
	if err := rec.write(path); err != nil {
		return errors.Join(stepErr, fmt.Errorf("writing %s: %w", path, err))
	}
	rel := path
	if wd, err := os.Getwd(); err == nil {
		if p, err := filepath.Rel(wd, path); err == nil {
			rel = p
		}
	}
	if stepErr != nil {
		fmt.Printf("\n→ Up stopped at %s; what ran is recorded in %s: jig down tears it down\n", at, rel)
		return stepErr
	}
	// fmt.Printf("\n→ %s is up (recorded in %s)\n", r.spec.Name, rel)
	fmt.Printf("\n→ %s is up\n", r.spec.Name)
	if r.o.Detach || !r.needsCluster {
		// In the foreground, hold says where the UI is with the forwards.
		fmt.Println("  jig down tears it down")
		r.uiSummary()
	}
	return nil
}

// clientset is a client for the current context.
func clientset() (kubernetes.Interface, error) {
	_, cs, err := kubeclient.Clientset("")
	return cs, err
}

// merge is old and then what of done isn't in it already, in order.
func merge(old, done post.Undos) post.Undos {
	out := append(post.Undos(nil), old...)
	seen := map[string]bool{}
	for _, u := range old {
		seen[key(u)] = true
	}
	for _, u := range done {
		if k := key(u); !seen[k] {
			seen[k] = true
			out = append(out, u)
		}
	}
	return out
}

// key is what makes two undos the same.
func key(u post.Undo) string {
	data, _ := json.Marshal(u)
	return string(data)
}

// keepData splits undos into what jig down undoes and what it keeps: the
// named volumes and the namespaces holding them, and every part of the data
// services, so the next jig up finds their data with the same passwords.
func keepData(undos post.Undos) (undo, kept post.Undos) {
	holds := map[string]bool{}
	for _, u := range undos {
		if u.Volume && u.Object != nil {
			holds[u.Object.Namespace] = true
		}
	}
	for _, u := range undos {
		o := u.Object
		switch {
		case u.Volume, u.Data, o != nil && o.Kind == "Namespace" && holds[o.Name]:
			kept = append(kept, u)
		default:
			undo = append(undo, u)
		}
	}
	return undo, kept
}

// keepsData reports whether kept holds the data services.
func keepsData(kept post.Undos) bool {
	for _, u := range kept {
		if u.Data {
			return true
		}
	}
	return false
}

// countVolumes is how many of undos are volumes.
func countVolumes(undos post.Undos) int {
	n := 0
	for _, u := range undos {
		if u.Volume {
			n++
		}
	}
	return n
}
