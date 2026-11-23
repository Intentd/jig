package ui

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/intentd/tools/term"
)

// Describe is what the UI sees and has a shell into, in words.
func (s Seen) Describe() (views, shell string) {
	views = "the whole cluster (no Secrets)"
	if s.Views != nil {
		views = list(s.Views)
	}
	return views, list(s.Shell)
}

func list(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// Print says where the UI is, what it sees, and the token to sign in with:
// to the terminal only, never to a report. A scoped UI also needs its
// namespaces in Headlamp's settings.
func Print(w io.Writer, port int, s Seen, token string, expires time.Time) {
	views, shell := s.Describe()
	fmt.Fprintf(w, "\n  %s %s   %s\n", term.Bold("UI   "), term.Cyan(fmt.Sprintf("http://localhost:%d", port)), term.Dim("seeing: "+views+"; shell: "+shell))
	fmt.Fprintf(w, "  %s %s\n", term.Bold("token"), token)
	fmt.Fprintf(w, "        %s\n", term.Dim("expires "+expires.Local().Format(time.Kitchen)+"; jig ui --token mints another"))
	if hint := Hint(s); hint != "" {
		fmt.Fprintf(w, "  %s %s\n", term.Yellow("note "), hint)
	}
	fmt.Fprintln(w)
}

// Hint is what a scoped UI needs in Headlamp: its namespaces, which
// Headlamp keeps in the browser. "" for the whole cluster.
func Hint(s Seen) string {
	if s.Views == nil {
		return ""
	}
	return "in Headlamp, Settings → Cluster → Allowed namespaces: " + list(s.Views) +
		" (it asks across namespaces otherwise; the cluster overview and events stay empty)"
}
