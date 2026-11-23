package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/jig/pkg/post"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
	"github.com/intentd/tools/structured/structuredtest"
)

// The record is data: every kind of undo reads back as it was written, so
// jig down undoes what jig up did; Standing finds it beside the jig.
func TestRecord(t *testing.T) {
	d := &spec.Declaration{Name: "shop", Dir: t.TempDir()}
	path := RecordPath(d)
	assert.Equal(t, filepath.Join(d.Dir, ".jig", "up", "shop.json"), path)
	assert.Empty(t, Standing(d))

	rec := &Record{
		Name: "shop", Context: "kind-shop", Cluster: "shop", CreatedCluster: true, UI: true,
		Undos: post.Undos{
			{Label: "setup shop.yaml", Path: "/jig/shop.yaml"},
			{Label: "release data-services", Release: &cluster.HelmRelease{Chart: "oci://x/data-services", Release: "data-services", Namespace: "data"}},
			{Label: "operator rabbitmq", Manifest: "https://example.com/operator.yaml"},
			{Label: "Secret shop/shop-deps", Object: &post.Object{Kind: "Secret", Name: "shop-deps", Namespace: "shop"}},
		},
		At: time.Now().UTC().Truncate(time.Second),
	}
	require.NoError(t, rec.write(path))
	assert.Equal(t, path, Standing(d))

	back, err := ReadRecord(path)
	require.NoError(t, err)
	assert.Equal(t, rec, back)
}

// Up again: what to undo is what was there, then what is new.
func TestMerge(t *testing.T) {
	a := post.Undo{Label: "a", Path: "/a.yaml"}
	b := post.Undo{Label: "b", Path: "/b.yaml"}
	c := post.Undo{Label: "c", Object: &post.Object{Kind: "Secret", Name: "c"}}
	assert.Equal(t, post.Undos{a, b, c}, merge(post.Undos{a, b}, post.Undos{b, c, a}))
}

// What deploying an image made is undone: its Deployment, and its Service
// when a port is exposed, so a namespace that was there before keeps none.
func TestUndoDeployed(t *testing.T) {
	no := false
	r := &runner{}
	r.undoDeployed(cluster.Services{
		{Name: "api", Image: "api:dev", Deploy: &cluster.ServiceDeploy{Name: "api", Namespace: "shop", Ports: cluster.Ports{{Port: 8080, Host: 8080}}}},
		{Name: "worker", Image: "worker:dev", Deploy: &cluster.ServiceDeploy{Name: "worker", Namespace: "shop", Ports: cluster.Ports{{Port: 9090, Expose: &no}}}},
	})
	var got []string
	for _, u := range r.undos {
		got = append(got, u.Object.Kind+" "+u.Object.Namespace+"/"+u.Object.Name)
	}
	// worker exposes no port: it still gets a Service (headless), so it has a name.
	assert.Equal(t, []string{"Deployment shop/api", "Service shop/api", "Deployment shop/worker", "Service shop/worker"}, got)
}

// Down with its cluster kept, the record stays for the cluster, but it is
// not up: jig run doesn't refuse, jig up reuses the cluster.
func TestRecord_Down(t *testing.T) {
	d := &spec.Declaration{Name: "shop", Dir: t.TempDir()}
	rec := &Record{Name: "shop", Context: "kind-shop", Cluster: "shop", CreatedCluster: true, Down: true}
	require.NoError(t, rec.write(RecordPath(d)))
	assert.Empty(t, Standing(d), "down is not up")
	assert.Equal(t, RecordPath(d), Recorded(d))
}

// jig down keeps the named volumes and the namespaces they are in (deleting
// one deletes its claims), and every part of the data services; everything
// else is undone.
func TestKeepData(t *testing.T) {
	ns := func(name string) post.Undo {
		return post.Undo{Label: "namespace " + name, Object: &post.Object{Kind: "Namespace", Name: name}}
	}
	vol := post.Undo{Label: "volume shop/data", Object: &post.Object{Kind: "PersistentVolumeClaim", Name: "data", Namespace: "shop"}, Volume: true}
	dep := post.Undo{Label: "image api Deployment", Object: &post.Object{Kind: "Deployment", Name: "api", Namespace: "shop"}}
	undo, kept := keepData(post.Undos{ns("shop"), ns("data"), vol, dep})
	assert.Equal(t, post.Undos{ns("data"), dep}, undo)
	assert.Equal(t, post.Undos{ns("shop"), vol}, kept)
	assert.False(t, keepsData(kept))

	// The data services: their namespace, Secret and chart are kept too.
	ecoNS := ns("data")
	ecoNS.Data = true
	secret := post.Undo{Label: "Secret shop/shop-db", Object: &post.Object{Kind: "Secret", Name: "shop-db", Namespace: "shop"}, Data: true}
	chart := post.Undo{Label: "release data-services", Data: true}
	undo, kept = keepData(post.Undos{ecoNS, secret, chart, dep})
	assert.Equal(t, post.Undos{dep}, undo)
	assert.Equal(t, post.Undos{ecoNS, secret, chart}, kept)
	assert.True(t, keepsData(kept))
}

// A record whose context the kubeconfig no longer has: jig down says so,
// and --clean forgets it, touching no cluster.
func TestDown_ContextGone(t *testing.T) {
	dir := t.TempDir()
	kubeconfig := filepath.Join(dir, "config")
	structuredtest.WriteFile(t, kubeconfig, "apiVersion: v1\nkind: Config\nclusters: []\ncontexts: []\nusers: []\n")
	t.Setenv("KUBECONFIG", kubeconfig)
	path := filepath.Join(dir, "shop.json")
	rec := &Record{Name: "shop", Context: "kind-jig-shop", Cluster: "jig-shop", CreatedCluster: true}
	if err := rec.write(path); err != nil {
		t.Fatal(err)
	}

	err := Down(context.Background(), path, DownOptions{})
	if err == nil || !strings.Contains(err.Error(), "jig down --clean forgets it") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the record went without --clean")
	}
	if err := Down(context.Background(), path, DownOptions{Clean: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("--clean kept the record")
	}
}
