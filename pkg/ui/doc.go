// Package ui is the UI on a jig's cluster for developing in it: Headlamp,
// with metrics-server for CPU and memory, and a shell into the containers.
//
// What it may do is RBAC, through Kubernetes' view role (no Secrets) and an
// exec role:
//
//   - by default it views the whole cluster, so every page works, with a
//     shell into every namespace but the cluster's own;
//   - with namespaces allowed or restricted it views, and has a shell into,
//     those namespaces only. Headlamp then has to be told them (its Allowed
//     namespaces setting, kept in the browser): Print says so.
//
// Signing in takes a token: Token mints one, short-lived and stored nowhere.
package ui
