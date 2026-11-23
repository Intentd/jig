package ui

import (
	"context"
	"fmt"
	"slices"

	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/cluster"
)

// Install installs or upgrades the UI and metrics-server, defines its
// roles, and binds what a allows.
func Install(ctx context.Context, cs kubernetes.Interface, a Access) (Seen, error) {
	if err := cluster.HelmInstall(ctx, HelmRelease()); err != nil {
		return Seen{}, fmt.Errorf("ui: %w", err)
	}
	// CPU and memory in the UI. Without it the UI still works: it says
	// what failed and returns no error.
	_ = cluster.EnsureMetricsServer()
	for _, role := range Roles() {
		if err := upsert(func() error {
			_, err := cs.RbacV1().ClusterRoles().Create(ctx, role, metav1.CreateOptions{})
			return err
		}, func() error {
			_, err := cs.RbacV1().ClusterRoles().Update(ctx, role, metav1.UpdateOptions{})
			return err
		}); err != nil {
			return Seen{}, fmt.Errorf("ui: ClusterRole %s: %w", role.Name, err)
		}
	}
	return Scope(ctx, cs, a)
}

// Scope binds what a allows, as the cluster's namespaces are now, and
// unbinds what it no longer does. An allowed namespace that doesn't exist
// yet is skipped: scoping again binds it.
func Scope(ctx context.Context, cs kubernetes.Interface, a Access) (Seen, error) {
	for _, b := range ClusterBindings(a) {
		if err := upsert(func() error {
			_, err := cs.RbacV1().ClusterRoleBindings().Create(ctx, b, metav1.CreateOptions{})
			return err
		}, func() error {
			_, err := cs.RbacV1().ClusterRoleBindings().Update(ctx, b, metav1.UpdateOptions{})
			return err
		}); err != nil {
			return Seen{}, fmt.Errorf("ui: ClusterRoleBinding %s: %w", b.Name, err)
		}
	}
	if a.Namespaces.Scoped() {
		if err := ignoreNotFound(cs.RbacV1().ClusterRoleBindings().Delete(ctx, viewName, metav1.DeleteOptions{})); err != nil {
			return Seen{}, fmt.Errorf("ui: ClusterRoleBinding %s: %w", viewName, err)
		}
	}

	list, err := cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return Seen{}, fmt.Errorf("ui: namespaces: %w", err)
	}
	var existing []string
	for _, ns := range list.Items {
		existing = append(existing, ns.Name)
	}
	var seen Seen
	if a.Namespaces.Scoped() {
		// Not nil when none is there yet: nil is the whole cluster.
		seen.Views = append([]string{}, Sees(a.Namespaces, existing)...)
		if a.Exec {
			seen.Shell = seen.Views
		}
	} else if a.Exec {
		seen.Shell = Sees(spec.UINamespaces{}, existing)
	}
	for _, ns := range existing {
		for _, rb := range []struct {
			obj  *rbacv1.RoleBinding
			want bool
		}{{View(ns), slices.Contains(seen.Views, ns)}, {Exec(ns), slices.Contains(seen.Shell, ns)}} {
			if err := place(ctx, cs, rb.obj, rb.want); err != nil {
				return Seen{}, fmt.Errorf("ui: RoleBinding %s in %s: %w", rb.obj.Name, ns, err)
			}
		}
	}
	return seen, nil
}

// place makes rb when wanted, removes it when not.
func place(ctx context.Context, cs kubernetes.Interface, rb *rbacv1.RoleBinding, want bool) error {
	rbs := cs.RbacV1().RoleBindings(rb.Namespace)
	if !want {
		return ignoreNotFound(rbs.Delete(ctx, rb.Name, metav1.DeleteOptions{}))
	}
	return upsert(func() error {
		_, err := rbs.Create(ctx, rb, metav1.CreateOptions{})
		return err
	}, func() error {
		_, err := rbs.Update(ctx, rb, metav1.UpdateOptions{})
		return err
	})
}

// Sees are the namespaces of existing that n lets the UI into: the allowed
// ones there, or every one but the hidden.
func Sees(n spec.UINamespaces, existing []string) []string {
	var out []string
	if allowed := n.Visible(); len(allowed) > 0 {
		for _, ns := range allowed {
			if slices.Contains(existing, ns) {
				out = append(out, ns)
			}
		}
		return out
	}
	hidden := n.Hidden()
	for _, ns := range existing {
		if !slices.Contains(hidden, ns) {
			out = append(out, ns)
		}
	}
	return out
}

// Uninstall removes the UI, the RBAC jig made for it, and its namespace.
// metrics-server stays: it may have been there before, and kubectl top
// uses it.
func Uninstall(ctx context.Context, cs kubernetes.Interface) error {
	if err := cluster.HelmUninstall(ctx, HelmRelease()); err != nil {
		return fmt.Errorf("ui: %w", err)
	}
	list, err := cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("ui: namespaces: %w", err)
	}
	for _, ns := range list.Items {
		for _, name := range []string{viewName, execName} {
			if err := ignoreNotFound(cs.RbacV1().RoleBindings(ns.Name).Delete(ctx, name, metav1.DeleteOptions{})); err != nil {
				return fmt.Errorf("ui: RoleBinding %s in %s: %w", name, ns.Name, err)
			}
		}
	}
	for _, name := range []string{viewName, listerName} {
		if err := ignoreNotFound(cs.RbacV1().ClusterRoleBindings().Delete(ctx, name, metav1.DeleteOptions{})); err != nil {
			return fmt.Errorf("ui: %w", err)
		}
	}
	for _, name := range []string{listerName, execName} {
		if err := ignoreNotFound(cs.RbacV1().ClusterRoles().Delete(ctx, name, metav1.DeleteOptions{})); err != nil {
			return fmt.Errorf("ui: %w", err)
		}
	}
	// Its namespace is the UI's alone; helm uninstall leaves it.
	if err := ignoreNotFound(cs.CoreV1().Namespaces().Delete(ctx, Namespace, metav1.DeleteOptions{})); err != nil {
		return fmt.Errorf("ui: namespace %s: %w", Namespace, err)
	}
	return nil
}

// upsert creates, or updates what is there already.
func upsert(create, update func() error) error {
	err := create()
	if apierrors.IsAlreadyExists(err) {
		return update()
	}
	return err
}

func ignoreNotFound(err error) error {
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}
