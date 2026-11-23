package ui

import (
	"github.com/intentd/jig/pkg/spec"
)

// Access is what the UI may do: the namespaces it sees, and whether it has a
// shell into their containers.
type Access struct {
	Namespaces spec.UINamespaces
	Exec       bool
}

// AccessOf is the access a declared UI asks for.
func AccessOf(u *spec.UI) Access {
	a := Access{Exec: u.ExecEnabled()}
	if u != nil {
		a.Namespaces = u.Namespaces
	}
	return a
}

// Seen is what the UI got: the namespaces it views (nil is the whole
// cluster) and those it has a shell into.
type Seen struct {
	Views []string
	Shell []string
}
