package ui

import (
	"github.com/intentd/jig/pkg/spec"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// managed labels what jig made for the UI, so it can find it again.
var managed = spec.Labels("", spec.PartUI)

var rbacMeta = func(kind string) metav1.TypeMeta {
	return metav1.TypeMeta{APIVersion: "rbac.authorization.k8s.io/v1", Kind: kind}
}

func subject() []rbacv1.Subject {
	return []rbacv1.Subject{{Kind: "ServiceAccount", Name: Account, Namespace: Namespace}}
}

// Roles are the ClusterRoles jig defines: listing namespaces, and the shell.
func Roles() []*rbacv1.ClusterRole {
	return []*rbacv1.ClusterRole{
		{
			TypeMeta: rbacMeta("ClusterRole"), ObjectMeta: metav1.ObjectMeta{Name: listerName, Labels: managed},
			Rules: []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"namespaces"}, Verbs: []string{"get", "list", "watch"}}},
		},
		{
			TypeMeta: rbacMeta("ClusterRole"), ObjectMeta: metav1.ObjectMeta{Name: execName, Labels: managed},
			Rules: []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"pods/exec", "pods/attach"}, Verbs: []string{"create", "get"}}},
		},
	}
}

// ClusterBindings are the cluster-wide bindings for a: listing namespaces,
// and viewing the whole cluster when nothing narrows it.
func ClusterBindings(a Access) []*rbacv1.ClusterRoleBinding {
	out := []*rbacv1.ClusterRoleBinding{{
		TypeMeta: rbacMeta("ClusterRoleBinding"), ObjectMeta: metav1.ObjectMeta{Name: listerName, Labels: managed},
		RoleRef: rbacv1.RoleRef{APIGroup: "rbac.authorization.k8s.io", Kind: "ClusterRole", Name: listerName}, Subjects: subject(),
	}}
	if !a.Namespaces.Scoped() {
		out = append(out, &rbacv1.ClusterRoleBinding{
			TypeMeta: rbacMeta("ClusterRoleBinding"), ObjectMeta: metav1.ObjectMeta{Name: viewName, Labels: managed},
			RoleRef: rbacv1.RoleRef{APIGroup: "rbac.authorization.k8s.io", Kind: "ClusterRole", Name: "view"}, Subjects: subject(),
		})
	}
	return out
}

// View is the RoleBinding to view in ns.
func View(ns string) *rbacv1.RoleBinding { return binding(viewName, "view", ns) }

// Exec is the RoleBinding to the shell in ns.
func Exec(ns string) *rbacv1.RoleBinding { return binding(execName, execName, ns) }

func binding(name, role, ns string) *rbacv1.RoleBinding {
	return &rbacv1.RoleBinding{
		TypeMeta: rbacMeta("RoleBinding"), ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: managed},
		RoleRef: rbacv1.RoleRef{APIGroup: "rbac.authorization.k8s.io", Kind: "ClusterRole", Name: role}, Subjects: subject(),
	}
}
