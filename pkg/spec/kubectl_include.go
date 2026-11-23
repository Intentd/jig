package spec

import (
	"fmt"
	"reflect"
)

// KubectlInclude is the file an include: entry in one of kubectl's lists
// names: a kubectl block's body. The entry is replaced by the file's list
// under the same key (an include in get takes the file's get:), so one file
// can serve several lists.
type KubectlInclude = Kubectl

// ExpandIncludes is k with the include: entries of each of its lists
// expanded, resolved against dir; the paths in the entries (apply, delete
// and patch files, a get's snapshot) resolved from the file that holds them.
// A nil k stays nil.
func (k *Kubectl) ExpandIncludes(dir string) (*Kubectl, error) {
	if k == nil {
		return nil, nil
	}
	c := *k
	var err error
	if c.Get, err = expandKubectl(c.Get, dir, "get", func(f Kubectl) []KubectlGet { return f.Get }, resolveGet); err != nil {
		return nil, err
	}
	if c.Logs, err = expandKubectl(c.Logs, dir, "logs", func(f Kubectl) []KubectlLogs { return f.Logs }, nil); err != nil {
		return nil, err
	}
	if c.Describe, err = expandKubectl(c.Describe, dir, "describe", func(f Kubectl) []KubectlDescribe { return f.Describe }, nil); err != nil {
		return nil, err
	}
	if c.Exec, err = expandKubectl(c.Exec, dir, "exec", func(f Kubectl) []KubectlExec { return f.Exec }, nil); err != nil {
		return nil, err
	}
	if c.PortForward, err = expandKubectl(c.PortForward, dir, "port-forward", func(f Kubectl) []KubectlPortForward { return f.PortForward }, nil); err != nil {
		return nil, err
	}
	if c.Apply, err = expandKubectl(c.Apply, dir, "apply", func(f Kubectl) []KubectlApply { return f.Apply }, func(a KubectlApply, d string) KubectlApply {
		a.File = resolvePath(d, a.File)
		return a
	}); err != nil {
		return nil, err
	}
	if c.Delete, err = expandKubectl(c.Delete, dir, "delete", func(f Kubectl) []KubectlDelete { return f.Delete }, func(x KubectlDelete, d string) KubectlDelete {
		x.File = resolvePath(d, x.File)
		return x
	}); err != nil {
		return nil, err
	}
	if c.Patch, err = expandKubectl(c.Patch, dir, "patch", func(f Kubectl) []KubectlPatch { return f.Patch }, func(p KubectlPatch, d string) KubectlPatch {
		p.File = resolvePath(d, p.File)
		p.PatchFile = resolvePath(d, p.PatchFile)
		return p
	}); err != nil {
		return nil, err
	}
	if c.Events, err = expandKubectl(c.Events, dir, "events", func(f Kubectl) []KubectlEvents { return f.Events }, nil); err != nil {
		return nil, err
	}
	if c.Auth, err = expandKubectl(c.Auth, dir, "auth", func(f Kubectl) []KubectlAuth { return f.Auth }, nil); err != nil {
		return nil, err
	}
	if c.Cp, err = expandKubectl(c.Cp, dir, "cp", func(f Kubectl) []KubectlCp { return f.Cp }, nil); err != nil {
		return nil, err
	}
	if c.Top, err = expandKubectl(c.Top, dir, "top", func(f Kubectl) []KubectlTop { return f.Top }, nil); err != nil {
		return nil, err
	}
	if c.Restart, err = expandKubectl(c.Restart, dir, "restart", func(f Kubectl) []KubectlRestart { return f.Restart }, nil); err != nil {
		return nil, err
	}
	if c.Scale, err = expandKubectl(c.Scale, dir, "scale", func(f Kubectl) []KubectlScale { return f.Scale }, nil); err != nil {
		return nil, err
	}
	return &c, nil
}

// expandKubectl expands the include: entries of one kubectl list: each file
// is read as a kubectl block, and pick takes its list under the same key.
// resolve, when set, resolves an entry's paths from its file's directory.
func expandKubectl[T any](items []T, dir, key string, pick func(Kubectl) []T, resolve func(T, string) T) ([]T, error) {
	out, err := expandEntries(items, dir, nil, includeKind[T]{
		include: includeOf[T],
		alone:   aloneWithInclude[T],
		read: func(data []byte) ([]T, error) {
			var f KubectlInclude
			if err := strictUnmarshal(data, &f); err != nil {
				return nil, err
			}
			list := pick(f)
			if len(list) == 0 {
				return nil, fmt.Errorf("the file has no %s: entries", key)
			}
			return list, nil
		},
		resolve: func(t T, d string) T {
			if resolve == nil {
				return t
			}
			return resolve(t, d)
		},
	})
	if err != nil {
		return nil, fmt.Errorf("kubectl.%s: %w", key, err)
	}
	return out, nil
}

// resolveGet resolves a get's snapshot file from d.
func resolveGet(g KubectlGet, d string) KubectlGet {
	if g.Snapshot != nil {
		s := *g.Snapshot
		s.File = resolvePath(d, s.File)
		g.Snapshot = &s
	}
	return g
}

// includeOf is a kubectl entry's Include field.
func includeOf[T any](t T) string {
	return reflect.ValueOf(t).FieldByName("Include").String()
}

// aloneWithInclude reports whether t sets nothing but its Include.
func aloneWithInclude[T any](t T) bool {
	var zero T
	reflect.ValueOf(&zero).Elem().FieldByName("Include").SetString(includeOf(t))
	return reflect.DeepEqual(t, zero)
}

// expandIncludes expands the kubectl block of an onFailure: or finally:.
func (s *SideEffects) expandIncludes(dir string) error {
	if s == nil {
		return nil
	}
	k, err := s.Kubectl.ExpandIncludes(dir)
	if err != nil {
		return err
	}
	s.Kubectl = k
	return nil
}

// expandIncludes expands an onFailure:'s kubectl block; nil is nothing.
func (o *OnFailure) expandIncludes(dir string) error {
	if o == nil {
		return nil
	}
	return o.SideEffects.expandIncludes(dir)
}

// expandIncludes expands a finally:'s kubectl block; nil is nothing.
func (f *Finally) expandIncludes(dir string) error {
	if f == nil {
		return nil
	}
	return f.SideEffects.expandIncludes(dir)
}
