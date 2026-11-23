package runner

import (
	"context"
	"fmt"

	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/jig/pkg/ui"
	"github.com/intentd/tools/term"
)

// startUI installs the UI the jig declares, once everything else is up,
// so it is scoped as the steps make namespaces. Only for a run that leaves
// it all (--keep): one torn down at the end has nothing to look at
// after, so it is skipped, saying so. Nothing to undo: --keep tears nothing
// down. Where it is comes last (uiSummary), not under the steps' output; a
// run opens no forward and mints no token: jig exits with it, and jig ui
// does both.
func (r *runner) startUI(ctx context.Context) error {
	u := r.declaredUI()
	if u == nil || !r.needsCluster || r.o.DryRun || kubectl.DryRun() {
		return nil
	}
	if !r.o.Keep {
		fmt.Println("→ UI: skipped, everything is torn down at the end (jig run --keep, then jig ui, to look at it)")
		return nil
	}
	sp := startSpinner("UI: installing Headlamp...")
	seen, err := ui.Install(ctx, r.cs, ui.AccessOf(u))
	if err != nil {
		sp.FailureWithUpdate("UI: Headlamp failed")
		return err
	}
	sp.SuccessWithUpdate("UI: Headlamp installed")
	r.uiOn, r.uiSeen = true, seen
	return nil
}

// rescopeUI binds the UI to the namespaces there now: a step may have made
// some.
func (r *runner) rescopeUI(ctx context.Context) {
	u := r.declaredUI()
	if u == nil || !r.uiOn {
		return
	}
	seen, err := ui.Scope(ctx, r.cs, ui.AccessOf(u))
	if err != nil {
		fmt.Printf("  ! %v\n", err)
		return
	}
	r.uiSeen = seen
}

// uiSummary is the run's last word on the UI: what it sees, and how to open
// it.
func (r *runner) uiSummary() {
	if !r.uiOn {
		return
	}
	views, shell := r.uiSeen.Describe()
	fmt.Printf("\n  %s installed   %s\n", term.Bold("UI"), term.Dim("seeing: "+views+"; shell: "+shell))
	fmt.Printf("  open it: %s   %s\n", term.Cyan("jig ui"), term.Dim("forwards it to localhost and prints a token"))
	if hint := ui.Hint(r.uiSeen); hint != "" {
		fmt.Printf("  %s %s\n", term.Yellow("note"), hint)
	}
}

// declaredUI is the jig's UI when it is on.
func (r *runner) declaredUI() *spec.UI {
	if r.spec.UI != nil && r.spec.UI.Enabled {
		return r.spec.UI
	}
	return nil
}
