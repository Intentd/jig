package render

import (
	"fmt"
	"path"
)

// imports renders each import as a render of its own, under its folder,
// with its own README, placed as a run places it (after this jig's checks):
//
//   - freshCluster: a cluster of its own;
//   - context: that context;
//   - otherwise it shares a cluster with the other such imports: this
//     jig's when it only imports, else a second one, <name>-imports, so
//     they don't run beside it. They share one data services, this jig's or
//     the first import's to declare one, installed there once.
func (b *builder) imports() (*phase, error) {
	if len(b.d.Imports) == 0 {
		return nil, nil
	}
	p := &phase{name: "imports", title: "Imports"}

	aggregator := b.d.IsAggregator()
	shared := placement{cluster: b.clusterName(), existing: true, eco: b, installed: b.eco != nil, env: b.env()}
	if !aggregator || b.place.context != "" {
		shared = placement{cluster: b.clusterName() + "-imports", eco: b, env: b.env()}
		if b.place.context != "" {
			shared = placement{context: b.place.context, eco: b, env: b.env()}
		}
	}

	for i, imp := range b.d.Imports {
		decl, err := imp.Read(b.dir)
		if err != nil {
			return nil, fmt.Errorf("import %s: %w", imp.Path, err)
		}
		place := placement{env: b.env()}
		where := "on a fresh cluster of its own"
		onShared := false
		switch {
		case imp.Context != "":
			place.context = imp.Context
			where = "in the context " + imp.Context
		case !imp.FreshCluster:
			place, onShared = shared, true
			where = "on the cluster " + shared.cluster + ", shared with the other imports"
			if shared.context != "" {
				where = "in the context " + shared.context + ", shared with the other imports"
			}
		}
		sub, sb, err := build(decl, place)
		if err != nil {
			return nil, fmt.Errorf("import %s: %w", imp.Path, err)
		}
		b.needs.merge(sb.needs)
		if onShared {
			// After the first shared import the cluster exists, and the
			// data services, once rendered, is on it.
			shared.existing = true
			if shared.eco.eco == nil && sb.eco != nil {
				shared.eco = sb
			}
			if shared.eco.eco != nil {
				shared.installed = true
			}
		}

		dir := fmt.Sprintf("%02d-%s", i+1, slug(decl.Name))
		for _, f := range sub.All() {
			f.Path = path.Join(dir, filepathToSlash(f.Path))
			p.files = append(p.files, f)
		}
		s := step{
			title: "Import " + decl.Name,
			info:  fmt.Sprintf("Runs %s. Follow its README, from its folder.", where),
			links: []string{path.Join(dir, "README.md")},
		}
		if imp.Wait != "" {
			s.info = fmt.Sprintf("Wait %s first, as a run does. ", imp.Wait) + s.info
		}
		p.add(s)
	}
	return p, nil
}
